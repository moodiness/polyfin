package jellyfin

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/playlists"
	"github.com/moodiness/polyfin/internal/userdata"
)

// The Subsonic API's playlists are the user's playlists of Polyfin, those
// shared with them and open to all, their songs only, and the playlists
// of the local music folders, which no app changes. A user changes the
// playlists they own or may edit, and deletes their own; the others are
// not found, as to Jellyfin apps.

// subsonicLists are the playlists of the user, their songs read, and the
// playlists of their local music folders.
type subsonicLists struct {
	own    []playlists.Playlist
	songs  map[accounts.ID]library.Item
	folder []library.Item
}

// lists reads the playlists the user sees, their entries and those of
// their songs the user reaches.
func (h *Handler) lists(c *subsonicCall) (subsonicLists, error) {
	visible, err := h.Playlists.Visible(c.context(), c.user.ID)
	if err != nil {
		return subsonicLists{}, err
	}
	visible = slices.DeleteFunc(visible, func(p playlists.Playlist) bool { return p.Watchlist })
	if err := h.Playlists.LoadEntries(c.context(), visible); err != nil {
		return subsonicLists{}, err
	}
	lists := subsonicLists{own: visible, songs: map[accounts.ID]library.Item{}}
	var ids []accounts.ID
	for _, p := range visible {
		for _, e := range p.Entries {
			ids = append(ids, e.Item)
		}
	}
	if err := h.songsOf(c, ids, lists.songs); err != nil {
		return subsonicLists{}, err
	}
	folder, err := h.Library.FolderPlaylists(c.context(), c.user)
	if err != nil {
		return subsonicLists{}, err
	}
	lists.folder = folder
	return lists, nil
}

// songsOf adds to songs the songs of ids the user reaches.
func (h *Handler) songsOf(c *subsonicCall, ids []accounts.ID, songs map[accounts.ID]library.Item) error {
	slices.SortFunc(ids, func(a, b accounts.ID) int { return strings.Compare(a.String(), b.String()) })
	items, err := h.Library.MusicItems(c.context(), c.user, slices.Compact(ids))
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Kind == library.KindTrack {
			songs[item.ID] = item
		}
	}
	return nil
}

// playlistSongs are the songs of p's entries the user reaches, in order,
// with the entries they are.
func playlistSongs(p playlists.Playlist, songs map[accounts.ID]library.Item) ([]library.Item, []playlists.Entry) {
	var items []library.Item
	var entries []playlists.Entry
	for _, e := range p.Entries {
		if song, ok := songs[e.Item]; ok {
			items, entries = append(items, song), append(entries, e)
		}
	}
	return items, entries
}

// describePlaylist describes p and its songs, with its entries when
// entries is set. Its cover is its own, as the user is shown it (see
// subsonicPlaylistCover).
func (h *Handler) describePlaylist(c *subsonicCall, p playlists.Playlist, songs []library.Item, entries bool) ssPlaylist {
	owner := c.user.Name
	if p.Owner != c.user.ID {
		if user, err := h.Accounts.User(c.context(), p.Owner); err == nil {
			owner = user.Name
		}
	}
	changed := p.Created
	if p.LastAdded != nil && p.LastAdded.After(changed) {
		changed = *p.LastAdded
	}
	list := ssPlaylist{ID: p.ID.String(), Name: p.Name, Owner: owner, Public: p.OpenAccess, SongCount: len(songs),
		Duration: songsLength(songs), Created: subsonicTime(p.Created), Changed: subsonicTime(changed), Readonly: !p.Editable(c.user.ID)}
	if len(songs) > 0 {
		list.CoverArt = p.ID.String()
	}
	if entries {
		list.Entries = c.songs(songs)
	}
	return list
}

// describeFolderPlaylist describes a local music folder's playlist, which
// no app changes, and its songs, with its entries when entries is set: its
// cover is its first song's.
func (h *Handler) describeFolderPlaylist(c *subsonicCall, item library.Item, songs []library.Item, entries bool) ssPlaylist {
	created := subsonicTime(time.Unix(0, 0))
	if since, err := h.Library.KeptSince(c.context(), []accounts.ID{item.ID}); err == nil {
		if at, ok := since[item.ID]; ok {
			created = subsonicTime(at)
		}
	}
	list := ssPlaylist{ID: item.ID.String(), Name: item.Name, Owner: c.user.Name, Public: true, SongCount: len(songs),
		Duration: songsLength(songs), Created: created, Changed: created, Readonly: true}
	if len(songs) > 0 {
		list.CoverArt = songs[0].ID.String()
	}
	if entries {
		list.Entries = c.songs(songs)
	}
	return list
}

func songsLength(songs []library.Item) int {
	var length time.Duration
	for _, song := range songs {
		length += song.Runtime
	}
	return int(length.Round(time.Second) / time.Second)
}

// subsonicPlaylists answers getPlaylists: the user's, or, for an
// administrator, those another user (username) sees.
func (h *Handler) subsonicPlaylists(c *subsonicCall) {
	if name := c.param("username"); name != "" && !strings.EqualFold(name, c.user.Name) {
		if !c.user.IsAdministrator {
			c.fail(ssUnauthorized, "User is not authorized for the given operation")
			return
		}
		users, err := h.Accounts.Users(c.context())
		if err != nil {
			c.internalError(err)
			return
		}
		i := slices.IndexFunc(users, func(u accounts.User) bool { return strings.EqualFold(u.Name, name) })
		if i < 0 {
			c.fail(ssNotFound, "The requested data was not found")
			return
		}
		c.user = users[i]
	}
	lists, err := h.lists(c)
	if err != nil {
		c.internalError(err)
		return
	}
	answer := &ssPlaylists{Playlists: []ssPlaylist{}}
	for _, p := range lists.own {
		songs, _ := playlistSongs(p, lists.songs)
		answer.Playlists = append(answer.Playlists, h.describePlaylist(c, p, songs, false))
	}
	for _, item := range lists.folder {
		songs, err := h.Library.Music(c.context(), c.user, library.MusicQuery{Parent: item.ID, Kinds: []library.Kind{library.KindTrack}})
		if err != nil {
			c.internalError(err)
			return
		}
		answer.Playlists = append(answer.Playlists, h.describeFolderPlaylist(c, item, songs, false))
	}
	c.ok(&subsonicResponse{Playlists: answer})
}

// seenList reads the playlist of the identifier parameter name the
// user sees, with its songs and their entries; a local music folder's
// playlist is folder, with its songs. Another user's playlist that the
// user does not see is not found.
func (h *Handler) seenList(c *subsonicCall, name string) (p playlists.Playlist, folder *library.Item, songs []library.Item,
	entries []playlists.Entry, ok bool) {
	id, ok := c.id(name)
	if !ok {
		return p, nil, nil, nil, false
	}
	p, err := h.Playlists.Get(c.context(), id)
	if errors.Is(err, playlists.ErrNotFound) {
		items, err := h.Library.MusicItems(c.context(), c.user, []accounts.ID{id})
		if err != nil {
			c.internalError(err)
			return p, nil, nil, nil, false
		}
		if len(items) == 0 || items[0].Kind != library.KindMusicPlaylist {
			c.fail(ssNotFound, "The requested data was not found")
			return p, nil, nil, nil, false
		}
		songs, err := h.Library.Music(c.context(), c.user, library.MusicQuery{Parent: id, Kinds: []library.Kind{library.KindTrack}})
		if err != nil {
			c.failure(err)
			return p, nil, nil, nil, false
		}
		return p, &items[0], songs, nil, true
	}
	if err != nil {
		c.internalError(err)
		return p, nil, nil, nil, false
	}
	if p.Watchlist || !p.Visible(c.user.ID) {
		c.fail(ssNotFound, "The requested data was not found")
		return p, nil, nil, nil, false
	}
	found := map[accounts.ID]library.Item{}
	ids := make([]accounts.ID, len(p.Entries))
	for i, e := range p.Entries {
		ids[i] = e.Item
	}
	if err := h.songsOf(c, ids, found); err != nil {
		c.internalError(err)
		return p, nil, nil, nil, false
	}
	songs, entries = playlistSongs(p, found)
	return p, nil, songs, entries, true
}

// subsonicPlaylist answers getPlaylist: a playlist and its songs.
func (h *Handler) subsonicPlaylist(c *subsonicCall) {
	p, folder, songs, _, ok := h.seenList(c, "id")
	if !ok {
		return
	}
	var list ssPlaylist
	if folder != nil {
		list = h.describeFolderPlaylist(c, *folder, songs, true)
	} else {
		list = h.describePlaylist(c, p, songs, true)
	}
	c.ok(&subsonicResponse{Playlist: &list})
}

// changedList reads the playlist of the identifier parameter name the
// user may change, as seenList does; one they see without changing it is
// error 50.
func (h *Handler) changedList(c *subsonicCall, name string) (playlists.Playlist, []library.Item, []playlists.Entry, bool) {
	p, folder, songs, entries, ok := h.seenList(c, name)
	if !ok {
		return p, nil, nil, false
	}
	if folder != nil || !p.Editable(c.user.ID) {
		c.fail(ssUnauthorized, "User is not authorized for the given operation")
		return p, nil, nil, false
	}
	return p, songs, entries, true
}

// reachedSongs are the songs of the identifier parameter name, given
// several times, that the user reaches, in order.
func (h *Handler) reachedSongs(c *subsonicCall, name string) ([]accounts.ID, error) {
	ids := c.ids(name)
	found := map[accounts.ID]library.Item{}
	if err := h.songsOf(c, slices.Clone(ids), found); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ids, func(id accounts.ID) bool { _, ok := found[id]; return !ok }), nil
}

// playlistFailed answers a playlist's change that failed.
func (c *subsonicCall) playlistFailed(err error) {
	switch {
	case errors.Is(err, playlists.ErrTooManyEntries), errors.Is(err, playlists.ErrNameTooLong), errors.Is(err, playlists.ErrTooMany):
		c.fail(ssGeneric, "The playlist cannot hold that")
	case errors.Is(err, playlists.ErrNotFound):
		c.fail(ssNotFound, "The requested data was not found")
	default:
		c.internalError(err)
	}
}

// subsonicCreatePlaylist answers createPlaylist: a new playlist of the
// user's, named name, of songs (songId); or, with playlistId, the songs of
// one they may change, replaced.
func (h *Handler) subsonicCreatePlaylist(c *subsonicCall) {
	songs, err := h.reachedSongs(c, "songId")
	if err != nil {
		c.internalError(err)
		return
	}
	var id accounts.ID
	if c.param("playlistId") != "" {
		p, _, _, ok := h.changedList(c, "playlistId")
		if !ok {
			return
		}
		// The entries that are no songs of the user's stay: the playlist
		// may hold videos too, which music apps do not show.
		kept := map[accounts.ID]library.Item{}
		ids := make([]accounts.ID, len(p.Entries))
		for i, e := range p.Entries {
			ids[i] = e.Item
		}
		if err := h.songsOf(c, ids, kept); err != nil {
			c.internalError(err)
			return
		}
		var items []accounts.ID
		for _, e := range p.Entries {
			if _, song := kept[e.Item]; !song {
				items = append(items, e.Item)
			}
		}
		items = append(items, songs...)
		changes := playlists.Changes{Items: &items, By: c.user.ID}
		if name := strings.TrimSpace(c.param("name")); name != "" {
			changes.Name = &name
		}
		if err := h.Playlists.Update(c.context(), p.ID, changes); err != nil {
			c.playlistFailed(err)
			return
		}
		id = p.ID
	} else {
		name, ok := c.required("name")
		if !ok {
			return
		}
		if id, err = h.Playlists.Create(c.context(), playlists.Draft{Owner: c.user.ID, Name: strings.TrimSpace(name), Items: songs}); err != nil {
			c.playlistFailed(err)
			return
		}
	}
	c.form.Set("id", id.String())
	h.subsonicPlaylist(c)
}

// subsonicUpdatePlaylist answers updatePlaylist: a playlist the user may
// change renamed, made public or not (by its owner), its songs at the
// indexes of songIndexToRemove, as the apps count them, removed, and
// songIdToAdd added at its end.
func (h *Handler) subsonicUpdatePlaylist(c *subsonicCall) {
	p, _, entries, ok := h.changedList(c, "playlistId")
	if !ok {
		return
	}
	changes := playlists.Changes{By: c.user.ID}
	if name := strings.TrimSpace(c.param("name")); name != "" {
		changes.Name = &name
	}
	if public := c.param("public"); public != "" {
		if p.Owner != c.user.ID {
			c.fail(ssUnauthorized, "User is not authorized for the given operation")
			return
		}
		changes.OpenAccess = new(public == "true")
	}
	if changes.Name != nil || changes.OpenAccess != nil {
		if err := h.Playlists.Update(c.context(), p.ID, changes); err != nil {
			c.playlistFailed(err)
			return
		}
	}
	var removed []accounts.ID
	for _, value := range c.form["songIndexToRemove"] {
		if i, err := strconv.Atoi(value); err == nil && i >= 0 && i < len(entries) {
			removed = append(removed, entries[i].ID)
		}
	}
	if len(removed) > 0 {
		if err := h.Playlists.Remove(c.context(), p.ID, removed); err != nil {
			c.playlistFailed(err)
			return
		}
	}
	added, err := h.reachedSongs(c, "songIdToAdd")
	if err != nil {
		c.internalError(err)
		return
	}
	if len(added) > 0 {
		if err := h.Playlists.Add(c.context(), p.ID, added, playlists.MaxEntries); err != nil {
			c.playlistFailed(err)
			return
		}
	}
	c.ok(&subsonicResponse{})
}

// subsonicDeletePlaylist answers deletePlaylist: a playlist of the user's
// own, deleted.
func (h *Handler) subsonicDeletePlaylist(c *subsonicCall) {
	p, folder, _, _, ok := h.seenList(c, "id")
	if !ok {
		return
	}
	if folder != nil || p.Owner != c.user.ID {
		c.fail(ssUnauthorized, "User is not authorized for the given operation")
		return
	}
	if err := h.Playlists.Delete(c.context(), p.ID); err != nil {
		c.playlistFailed(err)
		return
	}
	c.ok(&subsonicResponse{})
}

// rated changes the user's data of the songs (id), albums (albumId) and
// artists (artistId) the request names that they reach, as Jellyfin apps
// change them.
func (h *Handler) changeSubsonicData(c *subsonicCall, ids []accounts.ID, change func(*userdata.Data)) bool {
	items, err := h.Library.MusicItems(c.context(), c.user, ids)
	if err != nil {
		c.internalError(err)
		return false
	}
	if len(items) == 0 {
		return true
	}
	refs := make([]userdata.Item, len(items))
	for i, item := range items {
		refs[i] = stored(item)
	}
	saved, err := h.UserData.Change(c.context(), c.user.ID, refs, change)
	if err != nil {
		c.internalError(err)
		return false
	}
	h.userDataChanged(c.user, items)
	h.userDataSaved(c.user, items, saved, userdata.SavedUpdateUserRating)
	return true
}

// subsonicStar answers star, or unstar: the songs, albums and artists the
// request names made favorites of the user's, or no longer.
func (h *Handler) subsonicStar(c *subsonicCall, favorite bool) {
	ids := slices.Concat(c.ids("id"), c.ids("albumId"), c.ids("artistId"))
	if len(ids) == 0 {
		c.fail(ssMissing, "Required parameter is missing: id, albumId or artistId")
		return
	}
	if h.changeSubsonicData(c, ids, func(d *userdata.Data) { d.Favorite = favorite }) {
		c.ok(&subsonicResponse{})
	}
}

// subsonicSetRating answers setRating: a rating from 1 to 5 stars, as
// Polyfin's from 2 to 10, or none for 0.
func (h *Handler) subsonicSetRating(c *subsonicCall) {
	id, ok := c.id("id")
	if !ok {
		return
	}
	value, ok := c.required("rating")
	if !ok {
		return
	}
	stars, err := strconv.Atoi(value)
	if err != nil || stars < 0 || stars > 5 {
		c.fail(ssGeneric, "The rating must be from 0 to 5")
		return
	}
	if h.changeSubsonicData(c, []accounts.ID{id}, func(d *userdata.Data) {
		d.Rating = nil
		if stars > 0 {
			d.Rating = new(float64(stars * 2))
		}
	}) {
		c.ok(&subsonicResponse{})
	}
}

// subsonicPlayQueue answers getPlayQueue: the play queue the user's apps
// saved last, its songs they still reach; nothing when none is saved.
func (h *Handler) subsonicPlayQueue(c *subsonicCall) {
	q, err := h.Playlists.QueueOf(c.context(), c.user.ID)
	if errors.Is(err, playlists.ErrNotFound) {
		c.ok(&subsonicResponse{})
		return
	}
	if err != nil {
		c.internalError(err)
		return
	}
	songs := map[accounts.ID]library.Item{}
	if err := h.songsOf(c, slices.Clone(q.Songs), songs); err != nil {
		c.internalError(err)
		return
	}
	var items []library.Item
	for _, id := range q.Songs {
		if song, ok := songs[id]; ok {
			items = append(items, song)
		}
	}
	answer := &ssPlayQueue{Username: c.user.Name, Changed: subsonicTime(q.Changed), ChangedBy: q.ChangedBy, Entries: c.songs(items)}
	if q.Current != nil {
		if _, ok := songs[*q.Current]; ok {
			answer.Current, answer.Position = q.Current.String(), q.Position.Milliseconds()
		}
	}
	c.ok(&subsonicResponse{PlayQueue: answer})
}

// subsonicSavePlayQueue answers savePlayQueue: the songs (id) of the
// user's play queue, the one playing (current) and where (position, in
// milliseconds), saved for their other apps; none clears it.
func (h *Handler) subsonicSavePlayQueue(c *subsonicCall) {
	songs, err := h.reachedSongs(c, "id")
	if err != nil {
		c.internalError(err)
		return
	}
	q := playlists.Queue{Songs: songs, ChangedBy: c.client}
	if current, err := accounts.ParseID(c.param("current")); err == nil && slices.Contains(songs, current) {
		q.Current = &current
	}
	if position, err := strconv.ParseInt(c.param("position"), 10, 64); err == nil && position > 0 {
		q.Position = time.Duration(position) * time.Millisecond
	}
	if err := h.Playlists.SaveQueue(c.context(), c.user.ID, q); err != nil {
		c.internalError(err)
		return
	}
	c.ok(&subsonicResponse{})
}
