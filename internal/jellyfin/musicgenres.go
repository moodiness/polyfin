package jellyfin

import (
	"cmp"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// Genres of music.
//
// Jellyfin lists a music library's genres as MusicGenre items, the genres
// its songs and albums are tagged with, whether apps ask /MusicGenres or
// /Genres with the library as parent. Music apps list them in their
// genres tab, then the albums and songs of one by GenreIds.

// musicGenre is a genre of music, by the name its first song or album
// writes, with how many songs, albums and artists are of it.
type musicGenre struct {
	name                   string
	songs, albums, artists int
}

// musicGenres answers /MusicGenres: the genres of the music of the folder
// parentId names, a music library, album, artist or playlist, else of the
// music folders and the music Polyfin keeps of the user's music addons
// (see library.Service.KeptGenres). Other parents have none.
func (h *Handler) musicGenres(w http.ResponseWriter, r *http.Request) {
	b := bindErrors{}
	parent, hasParent := b.guid(r, "parentId")
	user, ok := h.viewer(w, r, b, unknownListingUser)
	if !ok || hasParent && h.hiddenLibrary(w, r, user, parent) {
		return
	}
	music := false
	var err error
	if hasParent {
		music, err = h.Library.MusicFolder(r.Context(), user, parent)
	}
	if err != nil {
		h.browseError(w, r, err)
		return
	}
	if hasParent && !music {
		h.writeMusicGenres(w, r, user, nil)
		return
	}
	h.answerMusicGenres(w, r, user, parent, hasParent)
}

// answerMusicGenres answers the genres of music of parent, a music folder,
// or without one those of the user's music.
func (h *Handler) answerMusicGenres(w http.ResponseWriter, r *http.Request, user accounts.User, parent accounts.ID, hasParent bool) {
	var genres []musicGenre
	var err error
	if hasParent {
		genres, err = h.folderMusicGenres(r, user, parent)
	} else {
		var kept []library.MusicGenre
		kept, err = h.Library.KeptGenres(r.Context(), user)
		for _, g := range kept {
			genres = append(genres, musicGenre{name: g.Name, songs: g.Songs, albums: g.Albums})
		}
	}
	if err != nil {
		h.browseError(w, r, err)
		return
	}
	h.writeMusicGenres(w, r, user, genres)
}

// musicLibraryGenres answers /Genres for a music folder as /MusicGenres
// does, as Jellyfin lists a music library's genres as genres of music. It
// reports whether it answered: parentId named one, or the request failed.
func (h *Handler) musicLibraryGenres(w http.ResponseWriter, r *http.Request) bool {
	b := bindErrors{}
	parent, hasParent := b.guid(r, "parentId")
	if !hasParent || len(b) > 0 {
		return false
	}
	user, ok := h.viewer(w, r, b, unknownListingUser)
	if !ok {
		return true
	}
	music, err := h.Library.MusicFolder(r.Context(), user, parent)
	if err != nil {
		h.browseError(w, r, err)
		return true
	}
	if !music {
		return false
	}
	if !h.hiddenLibrary(w, r, user, parent) {
		h.answerMusicGenres(w, r, user, parent, true)
	}
	return true
}

// folderMusicGenres gathers the genres of the songs and albums of a music
// folder: those of a music folder's tags, and those an addon gives the
// songs and albums its listing gives, reading no album, artist or
// playlist page of the addon (see library.MusicQuery.Shallow).
func (h *Handler) folderMusicGenres(r *http.Request, user accounts.User, parent accounts.ID) ([]musicGenre, error) {
	albums, err := h.Library.Music(r.Context(), user, library.MusicQuery{Parent: parent, Kinds: []library.Kind{library.KindAlbum},
		Recursive: true, Shallow: true})
	if err != nil {
		return nil, err
	}
	// A music folder's songs are read from its scan, not from pages.
	local := len(albums) > 0 && albums[0].LocalFolder
	songs, err := h.Library.Music(r.Context(), user, library.MusicQuery{Parent: parent, Kinds: []library.Kind{library.KindTrack},
		Recursive: true, Shallow: !local})
	if err != nil {
		return nil, err
	}
	items := append(albums, songs...)
	byName := map[string]int{}
	artists := map[string]map[string]bool{}
	var genres []musicGenre
	for _, item := range items {
		for _, name := range item.Genres {
			key := strings.ToLower(strings.TrimSpace(name))
			if key == "" {
				continue
			}
			i, known := byName[key]
			if !known {
				i = len(genres)
				byName[key] = i
				genres = append(genres, musicGenre{name: strings.TrimSpace(name)})
				artists[key] = map[string]bool{}
			}
			if item.Kind == library.KindAlbum {
				genres[i].albums++
			} else {
				genres[i].songs++
			}
			for _, artist := range append(slices.Clone(item.AlbumArtists), item.Artists...) {
				artists[key][strings.ToLower(artist.Name)] = true
			}
		}
	}
	for key, i := range byName {
		genres[i].artists = len(artists[key])
	}
	return genres, nil
}

// writeMusicGenres answers a page of genres of music, narrowed by
// searchTerm and the alphabet pickers' parameters, sorted by name unless
// Random is asked, descending when SortOrder says so, every genre without
// a Limit, as Jellyfin answers. With ItemCounts in Fields, or an item type
// asked, each tells how many songs, albums and artists are of it.
func (h *Handler) writeMusicGenres(w http.ResponseWriter, r *http.Request, user accounts.User, genres []musicGenre) {
	start, limit, ok := genreQuery(w, r, &genres, func(g musicGenre) string { return g.name })
	if !ok {
		return
	}
	counts := requestedFields(r).has("ItemCounts") || len(listQuery(r, "includeItemTypes")) > 0
	items := make([]BaseItemDto, 0, len(genres))
	for _, g := range genres {
		pair := h.namedPairs(user.ID, musicGenreNamed, []string{g.name})[0]
		dto := h.namedListDto(pair, musicGenreNamed)
		if counts {
			dto.SongCount, dto.AlbumCount, dto.ArtistCount = new(g.songs), new(g.albums), new(g.artists)
			dto.MovieCount, dto.SeriesCount, dto.EpisodeCount, dto.TrailerCount = new(0), new(0), new(0), new(0)
			dto.MusicVideoCount, dto.ProgramCount = new(0), new(0)
		}
		items = append(items, dto)
	}
	writeJSON(w, http.StatusOK, pageOf(items, start, limit, len(items)))
}

// genreQuery applies the same name filters, ordering and paging to
// /Genres and /MusicGenres.
func genreQuery[T any](w http.ResponseWriter, r *http.Request, genres *[]T, get func(T) string) (int, int, bool) {
	b := bindErrors{}
	start, limit := b.paging(r, math.MaxInt32)
	if len(b) > 0 {
		validationProblem(w, b)
		return 0, 0, false
	}
	term := strings.ToLower(strings.TrimSpace(query(r, "searchTerm")))
	inRange := letterRange(r)
	list := slices.DeleteFunc(*genres, func(g T) bool {
		name := strings.ToLower(get(g))
		return !inRange(name) || term != "" && !strings.Contains(name, term)
	})
	slices.SortStableFunc(list, func(a, b T) int { return cmp.Compare(strings.ToLower(get(a)), strings.ToLower(get(b))) })
	if sorts := listQuery(r, "sortBy"); len(sorts) > 0 && strings.EqualFold(sorts[0], "Random") {
		rand.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
	} else if descendingAt(listQuery(r, "sortOrder"), 0) {
		slices.Reverse(list)
	}

	*genres = list
	return start, limit, true
}
