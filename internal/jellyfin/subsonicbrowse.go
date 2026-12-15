package jellyfin

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/plays"
	"github.com/moodiness/polyfin/internal/userdata"
)

// The Subsonic API's browsing, lists and searches. A list asks for at most
// subsonicMaxList entries.
const subsonicMaxList = 500

// folder reads the musicFolderId parameter as a music folder's addon, zero
// for none; one that is none of the user's music folders is error 70.
func (c *subsonicCall) folder() (accounts.ID, bool) {
	value := c.param("musicFolderId")
	if value == "" {
		return accounts.ID{}, true
	}
	number, err := strconv.Atoi(value)
	if err == nil {
		sources, err := c.h.Library.MusicSources(c.context(), c.user)
		if err != nil {
			c.internalError(err)
			return accounts.ID{}, false
		}
		for _, source := range sources {
			if subsonicFolderID(source.ID) == number {
				return source.ID, true
			}
		}
	}
	c.fail(ssNotFound, "The requested data was not found")
	return accounts.ID{}, false
}

// data reads the user's data of items.
func (c *subsonicCall) data(items []library.Item) map[accounts.ID]userdata.Data {
	ids := make([]accounts.ID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	found, err := c.h.UserData.Get(c.context(), c.user.ID, ids)
	if err != nil {
		c.h.Logger.Warn("The user data of a Subsonic app's list could not be read", "error", err)
		return map[accounts.ID]userdata.Data{}
	}
	return found
}

// music reads the music item of the identifier parameter name, of kind,
// or answers the request: an item the user does not reach through their
// music folders, or of another kind, is error 70.
func (c *subsonicCall) music(name string, kinds ...library.Kind) (library.Item, bool) {
	id, ok := c.id(name)
	if !ok {
		return library.Item{}, false
	}
	items, err := c.h.Library.MusicItems(c.context(), c.user, []accounts.ID{id})
	if err != nil {
		c.failure(err)
		return library.Item{}, false
	}
	if len(items) == 0 || !slices.Contains(kinds, items[0].Kind) {
		c.failure(errNotSubsonicMusic)
		return library.Item{}, false
	}
	return items[0], true
}

// songs describes songs as Children, with the user's data.
func (c *subsonicCall) songs(items []library.Item) []ssChild {
	data := c.data(items)
	songs := make([]ssChild, 0, len(items))
	for _, item := range items {
		if library.AudioKind(item.Kind) {
			songs = append(songs, songChild(item, data[item.ID]))
		}
	}
	return songs
}

// albumChildren describes albums as folder Children, with the user's
// data.
func (c *subsonicCall) albumChildren(items []library.Item) []ssChild {
	data := c.data(items)
	albums := make([]ssChild, 0, len(items))
	for _, item := range items {
		albums = append(albums, albumChild(item, data[item.ID]))
	}
	return albums
}

// albums describes albums as AlbumID3, with the user's data and when
// Polyfin keeps them from.
func (c *subsonicCall) albums(items []library.Item) []ssAlbum {
	data := c.data(items)
	ids := make([]accounts.ID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	since, err := c.h.Library.KeptSince(c.context(), ids)
	if err != nil {
		c.h.Logger.Warn("When a Subsonic app's albums were kept could not be read", "error", err)
	}
	albums := make([]ssAlbum, 0, len(items))
	for _, item := range items {
		albums = append(albums, albumID3(item, data[item.ID], since[item.ID]))
	}
	return albums
}

// artists describes artists, with the user's data.
func (c *subsonicCall) artists(items []library.Item) []ssArtist {
	data := c.data(items)
	artists := make([]ssArtist, 0, len(items))
	for _, item := range items {
		artists = append(artists, artistID3(item, 0, data[item.ID]))
	}
	return artists
}

// subsonicUser answers getUser: the user signed in, whom alone an app
// may ask about.
func (h *Handler) subsonicUser(c *subsonicCall) {
	name, ok := c.required("username")
	if !ok {
		return
	}
	if !strings.EqualFold(name, c.user.Name) {
		c.fail(ssUnauthorized, "User is not authorized for the given operation")
		return
	}
	sources, err := h.Library.MusicSources(c.context(), c.user)
	if err != nil {
		c.internalError(err)
		return
	}
	folders := make([]int, 0, len(sources))
	for _, source := range sources {
		folders = append(folders, subsonicFolderID(source.ID))
	}
	c.ok(&subsonicResponse{User: &ssUser{Username: c.user.Name, ScrobblingEnabled: true, AdminRole: c.user.IsAdministrator,
		DownloadRole: c.user.ContentDownloading, PlaylistRole: true, StreamRole: true, MaxBitRate: c.user.MaxBitrate / 1000, Folders: folders}})
}

// subsonicMusicFolders answers getMusicFolders: the music addons of the
// user's libraries, local music folders included.
func (h *Handler) subsonicMusicFolders(c *subsonicCall) {
	sources, err := h.Library.MusicSources(c.context(), c.user)
	if err != nil {
		c.internalError(err)
		return
	}
	folders := make([]ssMusicFolder, 0, len(sources))
	for _, source := range sources {
		folders = append(folders, ssMusicFolder{ID: subsonicFolderID(source.ID), Name: source.Name})
	}
	c.ok(&subsonicResponse{MusicFolders: &ssMusicFolders{Folders: folders}})
}

// indexed reads the artists of the music folder asked for, or of every
// one, by their first letter.
func (h *Handler) indexed(c *subsonicCall) (*ssIndexes, bool) {
	folder, ok := c.folder()
	if !ok {
		return nil, false
	}
	kept, err := h.Library.KeptArtists(c.context(), c.user, folder)
	if err != nil {
		c.failure(err)
		return nil, false
	}
	items := make([]library.Item, len(kept))
	for i, a := range kept {
		items[i] = a.Item
	}
	data := c.data(items)
	indexes := &ssIndexes{IgnoredArticles: ignoredArticles, Index: []ssIndex{}}
	byName := map[string]int{}
	for _, a := range kept {
		name := indexName(a.Name)
		i, ok := byName[name]
		if !ok {
			i = len(indexes.Index)
			byName[name] = i
			indexes.Index = append(indexes.Index, ssIndex{Name: name})
		}
		indexes.Index[i].Artists = append(indexes.Index[i].Artists, artistID3(a.Item, a.Albums, data[a.ID]))
	}
	slices.SortStableFunc(indexes.Index, func(a, b ssIndex) int {
		// "#" last, as apps list it.
		switch {
		case a.Name == "#" && b.Name != "#":
			return 1
		case b.Name == "#" && a.Name != "#":
			return -1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return indexes, true
}

// subsonicIndexes answers getIndexes, the artists to browse folders by.
// Polyfin tells no change since: every answer is whole.
func (h *Handler) subsonicIndexes(c *subsonicCall) {
	indexes, ok := h.indexed(c)
	if !ok {
		return
	}
	indexes.LastModified = h.now().UnixMilli()
	c.ok(&subsonicResponse{Indexes: indexes})
}

// subsonicArtists answers getArtists, the artists by their tags.
func (h *Handler) subsonicArtists(c *subsonicCall) {
	indexes, ok := h.indexed(c)
	if !ok {
		return
	}
	c.ok(&subsonicResponse{Artists: indexes})
}

// artistAlbums lists an artist's albums: those they are an album artist
// of in a music folder, those of their page of an addon.
func (h *Handler) artistAlbums(c *subsonicCall, artist library.Item) ([]library.Item, bool) {
	albums, err := h.Library.Music(c.context(), c.user, library.MusicQuery{ArtistIDs: []accounts.ID{artist.ID}, Kinds: []library.Kind{library.KindAlbum}})
	if err != nil {
		c.failure(err)
		return nil, false
	}
	return albums, true
}

// subsonicArtist answers getArtist: an artist and their albums.
func (h *Handler) subsonicArtist(c *subsonicCall) {
	artist, ok := c.music("id", library.KindArtist)
	if !ok {
		return
	}
	albums, ok := h.artistAlbums(c, artist)
	if !ok {
		return
	}
	a := artistID3(artist, len(albums), c.data([]library.Item{artist})[artist.ID])
	a.Albums = c.albums(albums)
	c.ok(&subsonicResponse{Artist: &a})
}

// albumSongs lists an album's songs, in its order.
func (h *Handler) albumSongs(c *subsonicCall, album library.Item) ([]library.Item, bool) {
	songs, err := h.Library.Music(c.context(), c.user, library.MusicQuery{AlbumIDs: []accounts.ID{album.ID}, Kinds: []library.Kind{library.KindTrack}})
	if err != nil {
		c.failure(err)
		return nil, false
	}
	return songs, true
}

// subsonicAlbum answers getAlbum: an album and its songs, which give its
// song count and length.
func (h *Handler) subsonicAlbum(c *subsonicCall) {
	album, ok := c.music("id", library.KindAlbum)
	if !ok {
		return
	}
	songs, ok := h.albumSongs(c, album)
	if !ok {
		return
	}
	var length time.Duration
	for _, song := range songs {
		length += song.Runtime
	}
	album.Runtime, album.ChildCount = length, new(len(songs))
	a := c.albums([]library.Item{album})[0]
	a.Songs = c.songs(songs)
	c.ok(&subsonicResponse{Album: &a})
}

// subsonicSong answers getSong.
func (h *Handler) subsonicSong(c *subsonicCall) {
	song, ok := c.music("id", library.KindTrack)
	if !ok {
		return
	}
	child := c.songs([]library.Item{song})[0]
	c.ok(&subsonicResponse{Song: &child})
}

// subsonicDirectory answers getMusicDirectory: an artist's folder lists
// their albums, an album's its songs.
func (h *Handler) subsonicDirectory(c *subsonicCall) {
	item, ok := c.music("id", library.KindArtist, library.KindAlbum)
	if !ok {
		return
	}
	starred, _, _, _ := subsonicData(c.data([]library.Item{item})[item.ID])
	directory := &ssDirectory{ID: item.ID.String(), Name: item.Name, Starred: starred}
	if item.Kind == library.KindArtist {
		albums, ok := h.artistAlbums(c, item)
		if !ok {
			return
		}
		directory.Children = c.albumChildren(albums)
	} else {
		songs, ok := h.albumSongs(c, item)
		if !ok {
			return
		}
		if len(item.AlbumArtists) > 0 {
			directory.Parent = item.AlbumArtists[0].ID.String()
		}
		directory.Children = c.songs(songs)
	}
	c.ok(&subsonicResponse{Directory: directory})
}

// subsonicGenres answers getGenres.
func (h *Handler) subsonicGenres(c *subsonicCall) {
	kept, err := h.Library.KeptGenres(c.context(), c.user)
	if err != nil {
		c.internalError(err)
		return
	}
	genres := make([]ssGenre, len(kept))
	for i, g := range kept {
		genres[i] = ssGenre{SongCount: g.Songs, AlbumCount: g.Albums, Value: g.Name}
	}
	c.ok(&subsonicResponse{Genres: &ssGenres{Genres: genres}})
}

// subsonicAlbumList answers getAlbumList, or getAlbumList2 (id3): a window
// of the albums of a type. Those of the user's own, starred, rated,
// listened to most or last, read the user's data and listens; the others
// are those of the music folders, in an order (see library.KeptAlbums).
func (h *Handler) subsonicAlbumList(c *subsonicCall, id3 bool) {
	kind, ok := c.required("type")
	if !ok {
		return
	}
	size, offset := c.number("size", 10, 0, subsonicMaxList), c.number("offset", 0, 0, 1<<20)
	folder, ok := c.folder()
	if !ok {
		return
	}
	release, ok := h.subsonicListSlot(c)
	if !ok {
		return
	}
	defer release()
	q := library.MusicWindow{Start: offset, Count: size}
	if folder != (accounts.ID{}) {
		q.Sources = []accounts.ID{folder}
	}
	var albums []library.Item
	var err error
	switch kind {
	case "random":
		q.Order = library.KeptRandom
	case "newest":
		q.Order = library.KeptNewest
	case "alphabeticalByName":
		q.Order = library.KeptByName
	case "alphabeticalByArtist":
		q.Order = library.KeptByArtist
	case "byYear":
		q.Order, q.FromYear, q.ToYear = library.KeptByYear, c.number("fromYear", 0, 0, 9999), c.number("toYear", 9999, 0, 9999)
	case "byGenre":
		genre, ok := c.required("genre")
		if !ok {
			return
		}
		q.Order, q.Genre = library.KeptByName, genre
	case "starred":
		albums, err = h.ownAlbums(c, folder, func() ([]userdata.Entry, error) { return h.UserData.Favorites(c.context(), c.user.ID) }, offset, size)
	case "highest":
		albums, err = h.ownAlbums(c, folder, func() ([]userdata.Entry, error) { return h.UserData.Rated(c.context(), c.user.ID) }, offset, size)
	case "frequent", "recent":
		albums, err = h.listenedAlbums(c, folder, kind == "recent", offset, size)
	default:
		c.fail(ssGeneric, "Unknown list type: "+kind)
		return
	}
	if q.Order != "" {
		albums, err = h.Library.KeptAlbums(c.context(), c.user, q)
	}
	if err != nil {
		c.failure(err)
		return
	}
	if id3 {
		c.ok(&subsonicResponse{AlbumList2: &ssAlbums{Albums: c.albums(albums)}})
		return
	}
	c.ok(&subsonicResponse{AlbumList: &ssChildren{Albums: c.albumChildren(albums)}})
}

// inFolder keeps the items of the music folder folder, every item when
// zero.
func (h *Handler) inFolder(c *subsonicCall, folder accounts.ID, items []library.Item) ([]library.Item, error) {
	if folder == (accounts.ID{}) || len(items) == 0 {
		return items, nil
	}
	ids := make([]accounts.ID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	sources, err := h.Library.ItemSources(c.context(), ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(item library.Item) bool { return sources[item.ID] != folder }), nil
}

// ownAlbums is the window from offset, size of them, of the albums of the
// user's data entries reads, in their order, of the music folder asked
// for.
func (h *Handler) ownAlbums(c *subsonicCall, folder accounts.ID, entries func() ([]userdata.Entry, error), offset, size int) ([]library.Item, error) {
	found, err := entries()
	if err != nil {
		return nil, err
	}
	ids := make([]accounts.ID, len(found))
	for i, e := range found {
		ids[i] = e.Item
	}
	items, err := h.Library.MusicItems(c.context(), c.user, ids)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(item library.Item) bool { return item.Kind != library.KindAlbum })
	if items, err = h.inFolder(c, folder, items); err != nil {
		return nil, err
	}
	return items[min(offset, len(items)):min(offset+size, len(items))], nil
}

// listenedAlbums is the window from offset of the albums the user
// listened to most, or last, of the music folder asked for.
func (h *Handler) listenedAlbums(c *subsonicCall, folder accounts.ID, recent bool, offset, size int) ([]library.Item, error) {
	// The list is read from its start, as a merged one is.
	if h.History == nil || offset > library.MaxMergedOffset {
		return nil, nil
	}
	var items []library.Item
	// The albums that are no longer the user's, or of another folder, are
	// skipped: the window reads on past them.
	for from := 0; len(items) < offset+size; from += subsonicMaxList {
		ids, err := h.History.Listened(c.context(), c.user.ID, plays.RankedAlbums, recent, from, subsonicMaxList)
		if err != nil {
			return nil, err
		}
		found, err := h.Library.MusicItems(c.context(), c.user, ids)
		if err != nil {
			return nil, err
		}
		if found, err = h.inFolder(c, folder, found); err != nil {
			return nil, err
		}
		items = append(items, found...)
		if len(ids) < subsonicMaxList {
			break
		}
	}
	return items[min(offset, len(items)):min(offset+size, len(items))], nil
}

// subsonicRandomSongs answers getRandomSongs.
func (h *Handler) subsonicRandomSongs(c *subsonicCall) {
	folder, ok := c.folder()
	if !ok {
		return
	}
	q := library.MusicWindow{Order: library.KeptRandom, Count: c.number("size", 10, 0, subsonicMaxList), Genre: c.param("genre"),
		FromYear: c.number("fromYear", 0, 0, 9999), ToYear: c.number("toYear", 0, 0, 9999)}
	if folder != (accounts.ID{}) {
		q.Sources = []accounts.ID{folder}
	}
	release, ok := h.subsonicListSlot(c)
	if !ok {
		return
	}
	defer release()
	songs, err := h.Library.KeptSongs(c.context(), c.user, q)
	if err != nil {
		c.failure(err)
		return
	}
	c.ok(&subsonicResponse{RandomSongs: &ssSongs{Songs: c.songs(songs)}})
}

// subsonicSongsByGenre answers getSongsByGenre.
func (h *Handler) subsonicSongsByGenre(c *subsonicCall) {
	genre, ok := c.required("genre")
	if !ok {
		return
	}
	folder, ok := c.folder()
	if !ok {
		return
	}
	q := library.MusicWindow{Genre: genre, Start: c.number("offset", 0, 0, 1<<20), Count: c.number("count", 10, 0, subsonicMaxList)}
	if folder != (accounts.ID{}) {
		q.Sources = []accounts.ID{folder}
	}
	release, ok := h.subsonicListSlot(c)
	if !ok {
		return
	}
	defer release()
	songs, err := h.Library.KeptSongs(c.context(), c.user, q)
	if err != nil {
		c.failure(err)
		return
	}
	c.ok(&subsonicResponse{SongsByGenre: &ssSongs{Songs: c.songs(songs)}})
}

// subsonicStarred answers getStarred, or getStarred2 (id3): the user's
// favorite artists, albums and songs.
func (h *Handler) subsonicStarred(c *subsonicCall, id3 bool) {
	folder, ok := c.folder()
	if !ok {
		return
	}
	favorites, err := h.UserData.Favorites(c.context(), c.user.ID)
	if err != nil {
		c.internalError(err)
		return
	}
	ids := make([]accounts.ID, len(favorites))
	for i, e := range favorites {
		ids[i] = e.Item
	}
	items, err := h.Library.MusicItems(c.context(), c.user, ids)
	if err == nil {
		items, err = h.inFolder(c, folder, items)
	}
	if err != nil {
		c.internalError(err)
		return
	}
	c.found(items, id3, true)
}

// found answers the artists, albums and songs of items, as getStarred or
// search2 (or getStarred2 and search3, for id3) answer them.
func (c *subsonicCall) found(items []library.Item, id3, starred bool) {
	var artists, albums, songs []library.Item
	for _, item := range items {
		switch item.Kind {
		case library.KindArtist:
			artists = append(artists, item)
		case library.KindAlbum:
			albums = append(albums, item)
		case library.KindTrack:
			songs = append(songs, item)
		}
	}
	if starred {
		// Search results keep their rank.
		slices.SortStableFunc(artists, func(a, b library.Item) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	}
	switch {
	case id3 && starred:
		c.ok(&subsonicResponse{Starred2: &ssFound3{Artists: c.artists(artists), Albums: c.albums(albums), Songs: c.songs(songs)}})
	case id3:
		c.ok(&subsonicResponse{SearchResult3: &ssFound3{Artists: c.artists(artists), Albums: c.albums(albums), Songs: c.songs(songs)}})
	case starred:
		c.ok(&subsonicResponse{Starred: &ssFound{Artists: c.artists(artists), Albums: c.albumChildren(albums), Songs: c.songs(songs)}})
	default:
		c.ok(&subsonicResponse{SearchResult2: &ssFound{Artists: c.artists(artists), Albums: c.albumChildren(albums), Songs: c.songs(songs)}})
	}
}

// subsonicSearch answers search2, or search3 (id3): the artists, albums
// and songs a search of the music addons finds, as the Jellyfin API's
// search finds them, each a window of its own. A search for nothing, as
// apps ask to read the whole library a window at a time, lists the
// artists, albums and songs Polyfin keeps, by name.
func (h *Handler) subsonicSearch(c *subsonicCall, id3 bool) {
	query := strings.TrimSpace(strings.Trim(strings.TrimSpace(c.param("query")), `"`))
	folder, ok := c.folder()
	if !ok {
		return
	}
	type window struct {
		kind          library.Kind
		count, offset int
	}
	windows := []window{
		{library.KindArtist, c.number("artistCount", 20, 0, subsonicMaxList), c.number("artistOffset", 0, 0, 1<<20)},
		{library.KindAlbum, c.number("albumCount", 20, 0, subsonicMaxList), c.number("albumOffset", 0, 0, 1<<20)},
		{library.KindTrack, c.number("songCount", 20, 0, subsonicMaxList), c.number("songOffset", 0, 0, 1<<20)},
	}
	release, ok := h.subsonicListSlot(c)
	if !ok {
		return
	}
	defer release()
	var items []library.Item
	for _, w := range windows {
		if w.count == 0 {
			continue
		}
		var found []library.Item
		var err error
		switch {
		case query != "":
			found, err = h.Library.SearchMusic(c.context(), c.user, query, []library.Kind{w.kind}, w.offset+w.count)
			if err == nil {
				found, err = h.musicOfUser(c, found)
			}
			if err == nil {
				found, err = h.inFolder(c, folder, found)
			}
			found = found[min(w.offset, len(found)):]
		case w.kind == library.KindArtist:
			var kept []library.KeptArtist
			kept, err = h.Library.KeptArtists(c.context(), c.user, folder)
			for _, a := range kept[min(w.offset, len(kept)):min(w.offset+w.count, len(kept))] {
				found = append(found, a.Item)
			}
		case w.kind == library.KindAlbum:
			found, err = h.Library.KeptAlbums(c.context(), c.user, library.MusicWindow{Sources: sourcesOf(folder), Order: library.KeptByName,
				Start: w.offset, Count: w.count})
		default:
			found, err = h.Library.KeptSongs(c.context(), c.user, library.MusicWindow{Sources: sourcesOf(folder), Order: library.KeptByName,
				Start: w.offset, Count: w.count})
		}
		if err != nil {
			c.failure(err)
			return
		}
		items = append(items, found[:min(w.count, len(found))]...)
	}
	c.found(items, id3, false)
}

// musicOfUser keeps the items the user reaches through their music
// folders, in order: a search reaches every music addon of the user.
func (h *Handler) musicOfUser(c *subsonicCall, items []library.Item) ([]library.Item, error) {
	ids := make([]accounts.ID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return h.Library.MusicItems(c.context(), c.user, ids)
}

func sourcesOf(folder accounts.ID) []accounts.ID {
	if folder == (accounts.ID{}) {
		return nil
	}
	return []accounts.ID{folder}
}
