package localfiles

import (
	"cmp"
	"context"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// HomeVideos builds the directory index once per scan from the database.
// No listing, including one after a restart, needs to walk a share.
func (s *Service) HomeVideos(ctx context.Context, source accounts.ID) (*library.HomeTree, error) {
	s.homeMu.Lock()
	defer s.homeMu.Unlock()
	if changes := s.Changes(); s.homeTrees == nil || s.homeChanges != changes {
		s.homeTrees = map[accounts.ID]*library.HomeTree{}
		s.homeChanges = changes
	}
	if tree := s.homeTrees[source]; tree != nil {
		return tree, nil
	}
	tree, err := s.readHomeTree(ctx, source)
	if err == nil {
		s.homeTrees[source] = tree
	}
	return tree, err
}

func (s *Service) readHomeTree(ctx context.Context, source accounts.ID) (*library.HomeTree, error) {
	rows, err := s.db.Query(ctx, "SELECT path, stremio_id FROM local_files WHERE addon_id = $1 AND stremio_id IS NOT NULL", source)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	var rel, id string
	if _, err = pgx.ForEachRow(rows, []any{&rel, &id}, func() error { files[rel] = id; return nil }); err != nil {
		return nil, err
	}
	rows, err = s.db.Query(ctx, `SELECT path, title, plot, year, details FROM local_side_files WHERE addon_id = $1`, source)
	if err != nil {
		return nil, err
	}
	infos := map[string]nfoInfo{}
	for rows.Next() {
		var n nfoInfo
		if err := rows.Scan(&rel, &n.title, &n.plot, &n.year, &n.details); err != nil {
			rows.Close()
			return nil, err
		}
		infos[rel] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.Query(ctx, `SELECT unit, id, image_type, path, size, modified FROM local_artwork a WHERE addon_id = $1
		AND NOT EXISTS (SELECT 1 FROM local_files f WHERE f.addon_id = a.addon_id AND f.path = a.unit)`, source)
	if err != nil {
		return nil, err
	}
	art := map[string]library.Images{}
	var dir, kind string
	var image accounts.ID
	var size int64
	var modified time.Time
	_, err = pgx.ForEachRow(rows, []any{&dir, &image, &kind, &rel, &size, &modified}, func() error {
		images := art[dir]
		setArtwork(&images, kind, artworkURL(image, rel, size, modified))
		art[dir] = images
		return nil
	})
	if err != nil {
		return nil, err
	}
	return homeTree(source, files, infos, art), nil
}

// homeLayout groups only paths leading to videos. A single video keeps
// its own folder's name unless the directory is a show, a season or the
// parent of other directories. It takes the same side file on a scan and
// on a read of the index, including on case-sensitive shares.
func homeLayout[T, U any](files map[string]T, sides map[string]U) (dirs, own map[string]bool, places map[string]string) {
	names := nfoNames(sides)
	dirs = map[string]bool{}
	own = videoFolders(files)
	places = map[string]string{}
	for file := range files {
		for dir := path.Dir(file); dir != "." && !dirs[dir]; dir = path.Dir(dir) {
			dirs[dir] = true
			delete(own, path.Dir(dir))
			key := strings.ToLower(dir) + "/"
			if nfo := cmp.Or(names[key+"season.nfo"], names[key+"tvshow.nfo"]); nfo != "" {
				places[dir] = nfo
				delete(own, dir)
			}
		}
	}
	if len(names) > 0 {
		for file := range files {
			nfo := names[strings.ToLower(strings.TrimSuffix(file, path.Ext(file)))+".nfo"]
			if dir := path.Dir(file); nfo == "" && own[dir] {
				nfo = names[strings.ToLower(dir)+"/movie.nfo"]
			}
			if nfo != "" {
				places[file] = nfo
			}
		}
	}
	return dirs, own, places
}

func homeTree(source accounts.ID, files map[string]string, infos map[string]nfoInfo, art map[string]library.Images) *library.HomeTree {
	tree := &library.HomeTree{
		Folders:  map[accounts.ID]library.Item{},
		Videos:   make(map[accounts.ID]library.HomeVideo, len(files)),
		Children: map[accounts.ID][]accounts.ID{},
	}
	all, own, places := homeLayout(files, infos)
	dirs := map[string]accounts.ID{}
	for dir := range all {
		if !own[dir] {
			dirs[dir] = library.HomeFolderID(source, dir)
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(dirs)) {
		id := dirs[dir]
		parent := dirs[path.Dir(dir)]
		n := infos[places[dir]]
		item := library.Item{ID: id, Kind: library.KindFolder, ParentID: parent, Name: cmp.Or(n.title, path.Base(dir)),
			Overview: n.plot, ProductionYear: n.year, Images: art[dir], Contents: &library.Contents{}}
		if d := n.details; d != nil {
			item.IndexNumber = d.Season
			item.Genres = d.Genres
			item.OriginalTitle = d.Original
		}
		tree.Folders[id] = item
		tree.Children[parent] = append(tree.Children[parent], id)
	}
	for _, file := range slices.Sorted(maps.Keys(files)) {
		video := files[file]
		dir := path.Dir(file)
		if own[dir] {
			dir = path.Dir(dir)
		}
		parent := dirs[dir]
		id := library.TitleItemID(library.KindVideo, video)
		link := library.HomeVideo{Parent: parent, StremioID: video}
		if d := infos[places[file]].details; d != nil {
			link.Season, link.Episode = d.Season, d.Episode
		}
		for folder := parent; folder != (accounts.ID{}); {
			item := tree.Folders[folder]
			item.Contents.Released++
			item.Contents.Videos = append(item.Contents.Videos, id)
			if link.Season == 0 {
				link.Season = item.IndexNumber
			}
			folder = item.ParentID
		}
		tree.Videos[id] = link
		tree.Children[parent] = append(tree.Children[parent], id)
	}
	for id, item := range tree.Folders {
		item.Contents.Children = len(tree.Children[id])
	}
	return tree
}
