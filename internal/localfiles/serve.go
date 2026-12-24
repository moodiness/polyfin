package localfiles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playback"
	"github.com/moodiness/polyfin/internal/source"
	"github.com/moodiness/polyfin/internal/stremio"
)

// catalogPage is how many titles a catalog page lists.
const catalogPage = 100

// episodeVideo is an episode's video identifier, "<series>:<season>:<episode>".
var episodeVideo = regexp.MustCompile(`^(.+):(\d{1,4}):(\d{1,5})$`)

// episodeVideoID is the video identifier of a series' episode (see
// episodeVideo).
func episodeVideoID(series string, season, episode int) string {
	return fmt.Sprintf("%s:%d:%d", series, season, episode)
}

// Catalog answers a folder's catalog: its titles and its plain videos (see
// plainvideos.go), the latest found first, those whose name holds search
// when given, from skip; a home videos folder's the latest recorded first
// (see homeCatalog). A title's date added is its latest file's date, the
// one the catalog sorts by.
func (s *Service) Catalog(ctx context.Context, source accounts.ID, catalogType, id string, skip int, search string) ([]stremio.Meta, error) {
	return s.catalogWindow(ctx, source, catalogType, id, skip, catalogPage, search)
}

// CatalogWindow lists the titles [start, start+count) of a folder's
// catalog, those whose name holds search when given, as Catalog orders
// them, in one query: smart lists read a folder's titles whole so, and
// Stremio apps page its search so.
func (s *Service) CatalogWindow(ctx context.Context, source accounts.ID, catalogType, id string, start, count int, search string) ([]stremio.Meta, error) {
	return s.catalogWindow(ctx, source, catalogType, id, start, count, search)
}

func (s *Service) catalogWindow(ctx context.Context, source accounts.ID, catalogType, id string, skip, limit int, search string) ([]stremio.Meta, error) {
	var kind string
	err := s.db.QueryRow(ctx, "SELECT kind FROM local_folders WHERE addon_id = $1", source).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (id != catalogID || catalogType != metaType(kind)) {
		return nil, stremio.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if kind == KindHomeVideos {
		return s.homeCatalog(ctx, source, skip, limit, search)
	}
	rows, err := s.db.Query(ctx, `SELECT id, name, poster, year, modified FROM (
			SELECT stremio_id AS id, max(name) AS name, max(poster) AS poster, max(title_year) AS year, max(modified) AS modified
			FROM local_files WHERE addon_id = $1 AND stremio_id IS NOT NULL GROUP BY stremio_id
			UNION ALL
			SELECT f.plain_id, max(`+plainName+`), '', max(f.year), max(f.modified)
			FROM local_files f JOIN local_folders l ON l.addon_id = f.addon_id WHERE f.addon_id = $1 AND `+plainListed+`
			GROUP BY f.plain_id) t
		WHERE $2 = '' OR strpos(lower(name), lower($2)) > 0
		ORDER BY modified DESC, id OFFSET $3 LIMIT $4`, source, strings.TrimSpace(search), max(skip, 0), max(limit, 0))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (stremio.Meta, error) {
		meta := stremio.Meta{Type: catalogType}
		var year *int
		var modified time.Time
		if err := row.Scan(&meta.ID, &meta.Name, &meta.Poster, &year, &modified); err != nil {
			return stremio.Meta{}, err
		}
		meta.Added = &modified
		if year != nil {
			meta.Year = stremio.Text(strconv.Itoa(*year))
		}
		return meta, nil
	})
}

// HeldTitles reports which of the Stremio identifiers ids the catalogs of
// folders list as titles: those the folders' files are matched or linked
// to (see Catalog).
func (s *Service) HeldTitles(ctx context.Context, folders []accounts.ID, ids []string) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT stremio_id FROM local_files WHERE stremio_id = ANY($2) AND addon_id = ANY($1)`, folders, ids)
	if err != nil {
		return nil, err
	}
	held := map[string]bool{}
	var id string
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error {
		held[id] = true
		return nil
	})
	return held, err
}

// Meta describes a title of a folder as its files tell, for when no
// metadata addon describes it: its name, poster and year, and a show's
// episodes found, named after their files. A plain video is described so
// too (see plainvideos.go), without a poster.
func (s *Service) Meta(ctx context.Context, source accounts.ID, id string) (stremio.Meta, error) {
	kind, err := s.folderKind(ctx, source)
	if err != nil {
		return stremio.Meta{}, err
	}
	if kind == KindHomeVideos {
		return s.homeMeta(ctx, source, id)
	}
	metas, err := s.titleMetas(ctx, source, kind, []string{id})
	if err != nil {
		return stremio.Meta{}, err
	}
	meta, found := metas[id]
	if !found {
		return stremio.Meta{}, stremio.ErrNotFound
	}
	return meta, nil
}

// MetasAhead answers what Meta answers for many titles of a movies or
// shows folder at once, in one statement: the titles it does not hold are
// missing. A home videos folder's are left to Meta.
func (s *Service) MetasAhead(ctx context.Context, source accounts.ID, ids []string) (map[string]stremio.Meta, error) {
	kind, err := s.folderKind(ctx, source)
	if err != nil {
		return nil, err
	}
	if kind == KindHomeVideos {
		metas, err := s.homeMetas(ctx, source, 0, len(ids), "", ids)
		if err != nil {
			return nil, err
		}
		out := make(map[string]stremio.Meta, len(metas))
		for _, meta := range metas {
			out[meta.ID] = meta
		}
		return out, nil
	}
	return s.titleMetas(ctx, source, kind, ids)
}

// folderKind returns the kind of the folder source, stremio.ErrNotFound
// when there is none.
func (s *Service) folderKind(ctx context.Context, source accounts.ID) (string, error) {
	var kind string
	if err := s.db.QueryRow(ctx, "SELECT kind FROM local_folders WHERE addon_id = $1", source).Scan(&kind); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", stremio.ErrNotFound
		}
		return "", err
	}
	return kind, nil
}

// titleMetas describes the titles of ids of a movies or shows folder of
// kind as Meta does, from their files, read in one statement: plain
// videos by their plain identifiers, other titles by their Stremio ones.
func (s *Service) titleMetas(ctx context.Context, source accounts.ID, kind string, ids []string) (map[string]stremio.Meta, error) {
	var plain, matched []string
	for _, id := range ids {
		if strings.HasPrefix(id, library.PlainIDPrefix) {
			plain = append(plain, id)
		} else {
			matched = append(matched, id)
		}
	}
	rows, err := s.db.Query(ctx, `SELECT k.id, f.name, f.poster, coalesce(f.title_year, 0), f.season, f.episode, f.last_episode, f.path
			FROM unnest($2::text[]) AS k(id) JOIN local_files f ON f.addon_id = $1 AND f.stremio_id = k.id
		UNION ALL
		SELECT k.id, `+plainName+`, '', coalesce(f.year, 0), f.season, f.episode, f.last_episode, f.path
			FROM unnest($3::text[]) AS k(id) JOIN local_files f ON f.addon_id = $1 AND f.plain_id = k.id
			JOIN local_folders l ON l.addon_id = f.addon_id WHERE `+plainListed+`
		ORDER BY 1, 5, 6, 8`, source, matched, plain)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	metas := map[string]stremio.Meta{}
	var seen map[[2]int]bool
	var meta stremio.Meta
	for rows.Next() {
		var id, rel string
		var year int
		var season, episode, last *int
		if err := rows.Scan(&id, &meta.Name, &meta.Poster, &year, &season, &episode, &last, &rel); err != nil {
			return nil, err
		}
		if current, ok := metas[id]; ok {
			meta.ID, meta.Type, meta.Year, meta.Videos = current.ID, current.Type, current.Year, current.Videos
		} else {
			meta.ID, meta.Type, meta.Year, meta.Videos = id, metaType(kind), "", nil
			seen = map[[2]int]bool{}
		}
		if year > 0 {
			meta.Year = stremio.Text(strconv.Itoa(year))
		}
		if kind == KindShows && season != nil {
			for number := *episode; number <= *last; number++ {
				if seen[[2]int{*season, number}] {
					continue
				}
				seen[[2]int{*season, number}] = true
				// Named after its file, as Jellyfin names an episode its
				// provider does not know: no addon describes the show.
				title := plainEpisodeName(rel, number)
				meta.Videos = append(meta.Videos, stremio.Video{ID: episodeVideoID(id, *season, number),
					Title: title, Season: stremio.Number(*season), Episode: stremio.Number(number)})
			}
		}
		metas[id] = meta
	}
	return metas, rows.Err()
}

// Streams answers the streams of a folder for a title or an episode: its
// files, named after the folder, with their resolution and size, and the
// subtitle files beside them, which the loopback interface serves (see
// UseFiles). A disc's entry bears its disc's name as its file name (see
// discLabel), a title other than the disc's main one, as each title of a
// show's disc, its number too, as in "Box - DISC02 - title 2.m2ts", or for
// an image's, "Box - title 2.iso"; a Blu-ray disc's playlist, a DVD and a
// disc image have the address of their input as their URL, FFmpeg reading
// them itself (see Input). A .strm file's stream has the address the file
// names as its URL, and is remote (see strm.go).
func (s *Service) Streams(ctx context.Context, source accounts.ID, id string) ([]stremio.Stream, error) {
	if s.files == "" {
		return nil, nil
	}
	folder, err := s.folderOfStreams(ctx, source)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(id, library.ExtraIDPrefix) {
		return s.extraStreams(ctx, source, id, folder.name)
	}
	var rows pgx.Rows
	// A plain video's files are those of its unit while it is listed.
	which := func(title string) string {
		if strings.HasPrefix(title, library.PlainIDPrefix) {
			return "f.plain_id = $2 AND " + plainListed
		}
		return "f.stremio_id = $2"
	}
	const fileRows = `SELECT ` + fileColumns + ` FROM local_files f JOIN local_folders l ON l.addon_id = f.addon_id
		WHERE f.addon_id = $1 AND `
	if folder.kind == KindShows {
		m := episodeVideo.FindStringSubmatch(id)
		if m == nil {
			return nil, nil
		}
		season, _ := strconv.Atoi(m[2])
		episode, _ := strconv.Atoi(m[3])
		rows, err = s.db.Query(ctx, fileRows+which(m[1])+` AND f.season = $3 AND f.episode <= $4 AND f.last_episode >= $4
			ORDER BY f.size DESC, f.path`, source, m[1], season, episode)
	} else {
		rows, err = s.db.Query(ctx, fileRows+which(id)+" ORDER BY f.size DESC, f.path", source, id)
	}
	if err != nil {
		return nil, err
	}
	var files []accounts.ID
	streams, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stremio.Stream, error) {
		var f streamFile
		if err := row.Scan(f.fields()...); err != nil {
			return stremio.Stream{}, err
		}
		files = append(files, f.id)
		return s.fileStream(folder, f), nil
	})
	if err != nil {
		return nil, err
	}
	streams, files = playable(streams, files)
	if len(files) == 0 {
		return streams, nil
	}
	subtitles, err := s.fileSubtitles(ctx, files)
	if err != nil {
		return nil, err
	}
	for i := range streams {
		streams[i].Subtitles = subtitles[files[i]]
	}
	return streams, nil
}

// StreamsAhead answers, for the titles of ids of a movies or home videos
// folder, a listing's page, what Streams answers for each, in two
// statements whatever their number: the files of them all, with their
// folder, and their subtitle files. A shows folder lists none of them but
// its episodes', which are left out, for Streams to answer one by one, as
// are extras.
func (s *Service) StreamsAhead(ctx context.Context, source accounts.ID, ids []string) (map[string][]stremio.Stream, error) {
	if s.files == "" {
		return nil, nil
	}
	result := make(map[string][]stremio.Stream, len(ids))
	var plain, matched []string
	for _, id := range ids {
		switch {
		case strings.HasPrefix(id, library.ExtraIDPrefix) || episodeVideo.MatchString(id):
			continue
		case strings.HasPrefix(id, library.PlainIDPrefix):
			plain = append(plain, id)
		default:
			matched = append(matched, id)
		}
		result[id] = nil
	}
	if len(result) == 0 {
		return nil, nil
	}
	// As Streams reads each: a plain video's files are those of its unit
	// while it is listed.
	const folder = `JOIN local_folders l ON l.addon_id = f.addon_id AND l.kind <> '` + KindShows + `' JOIN addons a ON a.id = f.addon_id`
	rows, err := s.db.Query(ctx, `SELECT f.stremio_id, a.manifest->>'name', a.manifest_url, `+fileColumns+` FROM unnest($2::text[]) AS k(id)
			JOIN local_files f ON f.addon_id = $1 AND f.stremio_id = k.id `+folder+`
		UNION ALL
		SELECT f.plain_id, a.manifest->>'name', a.manifest_url, `+fileColumns+` FROM unnest($3::text[]) AS k(id)
			JOIN local_files f ON f.addon_id = $1 AND f.plain_id = k.id `+folder+`
			WHERE `+plainListed+`
		ORDER BY 1, 7 DESC, 5`, source, matched, plain)
	if err != nil {
		return nil, err
	}
	var (
		title string
		in    streamFolder
		f     streamFile
		files []accounts.ID
	)
	byTitle := map[string][]accounts.ID{}
	if _, err := pgx.ForEachRow(rows, append([]any{&title, &in.name, &in.location}, f.fields()...), func() error {
		if stream := s.fileStream(in, f); stream.URL != "" {
			result[title] = append(result[title], stream)
			byTitle[title] = append(byTitle[title], f.id)
			files = append(files, f.id)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return result, nil
	}
	subtitles, err := s.fileSubtitles(ctx, files)
	if err != nil {
		return nil, err
	}
	for title, streams := range result {
		for i := range streams {
			streams[i].Subtitles = subtitles[byTitle[title][i]]
		}
	}
	return result, nil
}

// streamFolder is what the streams of a folder are named after: its
// kind, its name and its location.
type streamFolder struct {
	kind, name, location string
}

// folderOfStreams reads the folder of source as its streams name it;
// pgx.ErrNoRows when there is none.
func (s *Service) folderOfStreams(ctx context.Context, source accounts.ID) (streamFolder, error) {
	var folder streamFolder
	err := s.db.QueryRow(ctx, `SELECT f.kind, a.manifest->>'name', a.manifest_url FROM local_folders f JOIN addons a ON a.id = f.addon_id
		WHERE f.addon_id = $1`, source).Scan(&folder.kind, &folder.name, &folder.location)
	return folder, err
}

// fileColumns are the columns of a file of alias f a stream is made of
// (see streamFile).
const fileColumns = `f.id, f.path, f.unit, f.size, f.height, f.stream_url, f.parts IS NOT NULL`

// streamFile is a file as fileColumns read it: its identifier, its path
// within its folder, its unit, its size, its height when known, the
// address a .strm file names, and whether it is a movie in parts.
type streamFile struct {
	id        accounts.ID
	rel, unit string
	size      int64
	height    *int
	address   *string
	parts     bool
}

// fields are where a row of fileColumns is scanned to.
func (f *streamFile) fields() []any {
	return []any{&f.id, &f.rel, &f.unit, &f.size, &f.height, &f.address, &f.parts}
}

// fileStream is the stream of file f of folder, as Streams describes it;
// without an address for a .strm file's the key cannot open.
func (s *Service) fileStream(folder streamFolder, f streamFile) stremio.Stream {
	if f.address != nil {
		// An address the key cannot open plays for no one, until a scan
		// reads it again from its file.
		opened := s.openStream(*f.address)
		if opened == "" {
			return stremio.Stream{}
		}
		var details string
		if f.height != nil {
			details = strconv.Itoa(*f.height) + "p"
		}
		return stremio.Stream{Name: folder.name, Description: details, URL: opened, Remote: true,
			BehaviorHints: stremio.StreamBehavior{Filename: strmFilename(f.rel, opened)}}
	}
	details := []string{formatSize(f.size)}
	if f.height != nil {
		details = append([]string{strconv.Itoa(*f.height) + "p"}, details...)
	}
	base, number, titled := titleOf(f.rel)
	if !titled {
		base = f.rel
	}
	filename := path.Base(f.rel)
	if _, disc, ok := discEntry(f.rel); ok {
		label := discLabel(disc, locationName(folder.location))
		if titled {
			label += " - title " + strconv.Itoa(number)
		}
		filename = label + path.Ext(base)
		if _, number, playlist := discPlaylist(f.rel); playlist {
			if f.unit != discUnit(disc) {
				label += " - title " + strconv.Itoa(number)
			}
			// The bluray protocol answers an MPEG-TS stream, as a disc's
			// streams are.
			filename = label + ".m2ts"
		}
	}
	if imageFile(base) && titled {
		ext := path.Ext(base)
		filename = strings.TrimSuffix(path.Base(base), ext) + " - title " + strconv.Itoa(number) + ext
	}
	if f.parts {
		filename = partsStem(f.rel, locationName(folder.location)) + path.Ext(f.rel)
	}
	return stremio.Stream{Name: folder.name, Description: strings.Join(details, " · "), URL: s.address(f.id, f.rel, f.parts),
		BehaviorHints: stremio.StreamBehavior{Filename: filename, VideoSize: stremio.Number64(f.size)}}
}

// playable keeps the streams that have an address, and their files.
func playable(streams []stremio.Stream, files []accounts.ID) ([]stremio.Stream, []accounts.ID) {
	kept := 0
	for i := range streams {
		if streams[i].URL != "" {
			streams[kept], files[kept] = streams[i], files[i]
			kept++
		}
	}
	return streams[:kept], files[:kept]
}

// formatSize writes a file's size in decimal units, as players show them.
func formatSize(size int64) string {
	switch {
	case size >= 1e9:
		return strconv.FormatFloat(float64(size)/1e9, 'f', 1, 64) + " GB"
	case size >= 1e6:
		return strconv.FormatFloat(float64(size)/1e6, 'f', 0, 64) + " MB"
	}
	return strconv.FormatFloat(float64(size)/1e3, 'f', 0, 64) + " KB"
}

// address is where a file of a folder is read: through the loopback
// interface as one file, but for a Blu-ray disc's playlist, a DVD, a disc
// image and a movie in parts, parts true, whose input FFmpeg reads them
// through (see Input).
func (s *Service) address(file accounts.ID, rel string, parts bool) string {
	if parts {
		return s.inputs + file.String()
	}
	base, _, titled := titleOf(rel)
	if !titled {
		base = rel
	}
	if disc, _, ok := discEntry(rel); ok {
		if _, _, playlist := discPlaylist(rel); playlist || disc == DiscDVD {
			return s.inputs + file.String()
		}
	}
	if imageFile(base) {
		return s.inputs + file.String()
	}
	return s.files + file.String() + strings.ToLower(path.Ext(rel))
}

// ErrGone reports a file a scan found that is no longer where it was, or
// that a symbolic link now leads out of its folder: playback.ErrGone, as
// Identity answers it.
var ErrGone = playback.ErrGone

// Open opens the file key names, its identifier and extension as Streams
// gives them, a video, a subtitle file, a track, an album's artwork or a
// title's (see Artwork), for reading, with its modification time: within
// its folder, through no symbolic link leading out of it, or from its
// share; a cover a track embeds or a home video's frame, from what its
// scan kept; an episode's frame, made from its file (see episodeFrame);
// the title of a disc on a share, as one file (see openTitle).
// A VobSub pair is named by its .idx file, whose key with the .sub
// extension opens its .sub file, as FFmpeg finds it. A share that cannot
// be read fails with why (see shareFailure).
func (s *Service) Open(ctx context.Context, key string) (io.ReadSeekCloser, time.Time, error) {
	if file, ok := frameKey(key); ok {
		return s.episodeFrame(ctx, file)
	}
	raw, extension, _ := strings.Cut(key, ".")
	id, err := accounts.ParseID(raw)
	if err != nil {
		return nil, time.Time{}, ErrGone
	}
	var folder accounts.ID
	var root, rel, user, sealed string
	var follow bool
	var data []byte
	var modified *time.Time
	err = s.db.QueryRow(ctx, `SELECT f.addon_id, a.manifest_url, f.path, f.data, f.modified, l.share_user, l.share_password, l.follow_links
		FROM (SELECT addon_id, path, NULL::bytea AS data, NULL::timestamptz AS modified FROM local_files WHERE id = $1
			UNION ALL SELECT addon_id, CASE WHEN $2 AND pair <> '' THEN pair ELSE path END, NULL, NULL FROM local_subtitles WHERE id = $1
			UNION ALL SELECT addon_id, path, NULL, NULL FROM local_tracks WHERE id = $1
			UNION ALL SELECT addon_id, path, data, modified FROM local_covers WHERE id = $1
			UNION ALL SELECT addon_id, path, NULL, NULL FROM local_artwork WHERE id = $1
			UNION ALL SELECT addon_id, path, NULL, NULL FROM local_extras WHERE id = $1
			UNION ALL SELECT addon_id, path, frame, modified FROM local_videos WHERE frame_id = $1 AND frame IS NOT NULL) f
		JOIN addons a ON a.id = f.addon_id JOIN local_folders l ON l.addon_id = f.addon_id`, id, strings.EqualFold(extension, "sub")).
		Scan(&folder, &root, &rel, &data, &modified, &user, &sealed, &follow)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, time.Time{}, ErrGone
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	if data != nil {
		return readSeekNopCloser{bytes.NewReader(data)}, *modified, nil
	}
	// A .strm file's address is played as it is, never read here: what
	// the file holds is the folder's alone.
	if strmFile(rel) {
		return nil, time.Time{}, ErrGone
	}
	if shareKind(root) != "" && shareTitle(rel) {
		return s.openTitle(ctx, id)
	}
	if shareKind(root) != "" {
		r, err := s.folderRemote(ctx, folder, root, user, sealed)
		if err != nil {
			return nil, time.Time{}, err
		}
		file, modified, err := r.open(ctx, rel)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, time.Time{}, ErrGone
		}
		return file, modified, err
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, time.Time{}, ErrGone
	}
	target, err := s.resolve(ctx, folder, follow, real, rel)
	if err != nil {
		return nil, time.Time{}, err
	}
	file, err := os.Open(target)
	if err != nil {
		return nil, time.Time{}, ErrGone
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, time.Time{}, ErrGone
	}
	return file, info.ModTime(), nil
}

// Source tells where the source cache reads the video key names, as
// Streams gives it, when its folder is an S3 bucket, an SFTP folder or an
// rclone remote: straight from the storage, by ranges, and how (see
// source.Location.Opener). ok is false for the videos of the other
// folders, read through the loopback (see Open), for the titles of discs,
// and for a folder that cannot be read now, which Open then answers with
// why.
func (s *Service) Source(ctx context.Context, key string) (location source.Location, ok bool) {
	raw, _, _ := strings.Cut(key, ".")
	id, err := accounts.ParseID(raw)
	if err != nil {
		return source.Location{}, false
	}
	var folder accounts.ID
	var root, rel, user, sealed string
	err = s.db.QueryRow(ctx, `SELECT f.addon_id, a.manifest_url, f.path, l.share_user, l.share_password
		FROM (SELECT addon_id, path FROM local_files WHERE id = $1 UNION ALL SELECT addon_id, path FROM local_extras WHERE id = $1) f
		JOIN addons a ON a.id = f.addon_id JOIN local_folders l ON l.addon_id = f.addon_id`, id).Scan(&folder, &root, &rel, &user, &sealed)
	if err != nil || !cachedKind(shareKind(root)) || shareTitle(rel) {
		return source.Location{}, false
	}
	r, err := s.folderRemote(ctx, folder, root, user, sealed)
	if err != nil {
		return source.Location{}, false
	}
	cached, ok := r.(cachedRemote)
	if !ok {
		return source.Location{}, false
	}
	return cached.location(rel), true
}

// Identity tells the file of a folder a video's key names, as Streams
// gives it (see Open and Input), or a subtitle file's, as the folder's
// last scan found it: path, the folder's identifier and the file's path
// within it, and state, its size and modification time, which change with
// what it holds.
func (s *Service) Identity(ctx context.Context, key string) (path, state string, err error) {
	raw, _, _ := strings.Cut(key, ".")
	id, err := accounts.ParseID(raw)
	if err != nil {
		return "", "", ErrGone
	}
	var folder accounts.ID
	var rel string
	var size int64
	var modified time.Time
	err = s.db.QueryRow(ctx, `SELECT addon_id, path, size, modified FROM local_files WHERE id = $1
		UNION ALL SELECT addon_id, path, size, modified FROM local_extras WHERE id = $1
		UNION ALL SELECT addon_id, path, size, modified FROM local_subtitles WHERE id = $1`, id).Scan(&folder, &rel, &size, &modified)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrGone
	}
	if err != nil {
		return "", "", err
	}
	return folder.String() + "/" + rel, strconv.FormatInt(size, 10) + " " + strconv.FormatInt(modified.UnixMicro(), 10), nil
}

// readSeekNopCloser closes nothing.
type readSeekNopCloser struct{ io.ReadSeeker }

func (readSeekNopCloser) Close() error { return nil }
