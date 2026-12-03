package jellyfin

import (
	"encoding/binary"
	"encoding/xml"
	"math"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/userdata"
)

// The answers of the Subsonic API, written as XML, their values as
// attributes and their lists as elements, or as JSON (see
// subsonicCall.write). The OpenSubsonic fields Polyfin fills are always
// written, empty when it knows nothing of them, as OpenSubsonic asks.

// subsonicResponse is an answer: its status, then the payload of its
// method, or its error.
type subsonicResponse struct {
	XMLName       xml.Name `xml:"subsonic-response" json:"-"`
	Namespace     string   `xml:"xmlns,attr" json:"-"`
	Status        string   `xml:"status,attr" json:"status"`
	Version       string   `xml:"version,attr" json:"version"`
	Type          string   `xml:"type,attr" json:"type"`
	ServerVersion string   `xml:"serverVersion,attr" json:"serverVersion"`
	OpenSubsonic  bool     `xml:"openSubsonic,attr" json:"openSubsonic"`

	Error         *ssError        `xml:"error,omitempty" json:"error,omitempty"`
	License       *ssLicense      `xml:"license,omitempty" json:"license,omitempty"`
	Extensions    []ssExtension   `xml:"openSubsonicExtensions,omitempty" json:"openSubsonicExtensions,omitempty"`
	User          *ssUser         `xml:"user,omitempty" json:"user,omitempty"`
	MusicFolders  *ssMusicFolders `xml:"musicFolders,omitempty" json:"musicFolders,omitempty"`
	Indexes       *ssIndexes      `xml:"indexes,omitempty" json:"indexes,omitempty"`
	Artists       *ssIndexes      `xml:"artists,omitempty" json:"artists,omitempty"`
	Artist        *ssArtist       `xml:"artist,omitempty" json:"artist,omitempty"`
	Album         *ssAlbum        `xml:"album,omitempty" json:"album,omitempty"`
	Song          *ssChild        `xml:"song,omitempty" json:"song,omitempty"`
	Directory     *ssDirectory    `xml:"directory,omitempty" json:"directory,omitempty"`
	Genres        *ssGenres       `xml:"genres,omitempty" json:"genres,omitempty"`
	AlbumList     *ssChildren     `xml:"albumList,omitempty" json:"albumList,omitempty"`
	AlbumList2    *ssAlbums       `xml:"albumList2,omitempty" json:"albumList2,omitempty"`
	RandomSongs   *ssSongs        `xml:"randomSongs,omitempty" json:"randomSongs,omitempty"`
	SongsByGenre  *ssSongs        `xml:"songsByGenre,omitempty" json:"songsByGenre,omitempty"`
	Starred       *ssFound        `xml:"starred,omitempty" json:"starred,omitempty"`
	Starred2      *ssFound3       `xml:"starred2,omitempty" json:"starred2,omitempty"`
	NowPlaying    *ssNowPlaying   `xml:"nowPlaying,omitempty" json:"nowPlaying,omitempty"`
	SearchResult2 *ssFound        `xml:"searchResult2,omitempty" json:"searchResult2,omitempty"`
	SearchResult3 *ssFound3       `xml:"searchResult3,omitempty" json:"searchResult3,omitempty"`
	Playlists     *ssPlaylists    `xml:"playlists,omitempty" json:"playlists,omitempty"`
	Playlist      *ssPlaylist     `xml:"playlist,omitempty" json:"playlist,omitempty"`
	Lyrics        *ssLyrics       `xml:"lyrics,omitempty" json:"lyrics,omitempty"`
	LyricsList    *ssLyricsList   `xml:"lyricsList,omitempty" json:"lyricsList,omitempty"`
	PlayQueue     *ssPlayQueue    `xml:"playQueue,omitempty" json:"playQueue,omitempty"`
	TokenInfo     *ssTokenInfo    `xml:"tokenInfo,omitempty" json:"tokenInfo,omitempty"`
	ArtistInfo2   *ssInfo         `xml:"artistInfo2,omitempty" json:"artistInfo2,omitempty"`
	AlbumInfo     *ssInfo         `xml:"albumInfo,omitempty" json:"albumInfo,omitempty"`
	TopSongs      *ssSongs        `xml:"topSongs,omitempty" json:"topSongs,omitempty"`
	SimilarSongs2 *ssSongs        `xml:"similarSongs2,omitempty" json:"similarSongs2,omitempty"`
	ScanStatus    *ssScanStatus   `xml:"scanStatus,omitempty" json:"scanStatus,omitempty"`

	InternetRadioStations *ssRadioStations `xml:"internetRadioStations,omitempty" json:"internetRadioStations,omitempty"`
	Podcasts              *ssPodcasts      `xml:"podcasts,omitempty" json:"podcasts,omitempty"`
	Bookmarks             *ssBookmarks     `xml:"bookmarks,omitempty" json:"bookmarks,omitempty"`
}

type ssError struct {
	Code    int    `xml:"code,attr" json:"code"`
	Message string `xml:"message,attr" json:"message"`
}

type ssLicense struct {
	Valid bool `xml:"valid,attr" json:"valid"`
}

type ssExtension struct {
	Name     string `xml:"name,attr" json:"name"`
	Versions []int  `xml:"versions" json:"versions"`
}

// ssTokenInfo names the user an API key signs in.
type ssTokenInfo struct {
	Username string `xml:"username,attr" json:"username"`
}

// ssInfo is the information on an artist or an album Polyfin does not
// keep: none.
type ssInfo struct{}

// ssScanStatus tells that no scan of the Subsonic API's runs: Polyfin
// scans its folders on its own.
type ssScanStatus struct {
	Scanning bool `xml:"scanning,attr" json:"scanning"`
	Count    int  `xml:"count,attr" json:"count"`
}

// ssRadioStations, ssPodcasts and ssBookmarks are lists Polyfin keeps
// nothing of, always empty.
type ssRadioStations struct {
	Stations []struct{} `xml:"internetRadioStation" json:"internetRadioStation"`
}

type ssPodcasts struct {
	Channels []struct{} `xml:"channel" json:"channel"`
}

type ssBookmarks struct {
	Bookmarks []struct{} `xml:"bookmark" json:"bookmark"`
}

// ssUser is the user signed in and what they may do. Their folders are
// their music folders.
type ssUser struct {
	Username            string `xml:"username,attr" json:"username"`
	ScrobblingEnabled   bool   `xml:"scrobblingEnabled,attr" json:"scrobblingEnabled"`
	AdminRole           bool   `xml:"adminRole,attr" json:"adminRole"`
	SettingsRole        bool   `xml:"settingsRole,attr" json:"settingsRole"`
	DownloadRole        bool   `xml:"downloadRole,attr" json:"downloadRole"`
	UploadRole          bool   `xml:"uploadRole,attr" json:"uploadRole"`
	PlaylistRole        bool   `xml:"playlistRole,attr" json:"playlistRole"`
	CoverArtRole        bool   `xml:"coverArtRole,attr" json:"coverArtRole"`
	CommentRole         bool   `xml:"commentRole,attr" json:"commentRole"`
	PodcastRole         bool   `xml:"podcastRole,attr" json:"podcastRole"`
	StreamRole          bool   `xml:"streamRole,attr" json:"streamRole"`
	JukeboxRole         bool   `xml:"jukeboxRole,attr" json:"jukeboxRole"`
	ShareRole           bool   `xml:"shareRole,attr" json:"shareRole"`
	VideoConversionRole bool   `xml:"videoConversionRole,attr" json:"videoConversionRole"`
	MaxBitRate          int    `xml:"maxBitRate,attr,omitempty" json:"maxBitRate,omitempty"`
	Folders             []int  `xml:"folder" json:"folder"`
}

type ssMusicFolders struct {
	Folders []ssMusicFolder `xml:"musicFolder" json:"musicFolder"`
}

type ssMusicFolder struct {
	ID   int    `xml:"id,attr" json:"id"`
	Name string `xml:"name,attr" json:"name"`
}

// ssIndexes are the artists of getIndexes and getArtists, by their first
// letter.
type ssIndexes struct {
	LastModified    int64     `xml:"lastModified,attr,omitempty" json:"lastModified,omitempty"`
	IgnoredArticles string    `xml:"ignoredArticles,attr" json:"ignoredArticles"`
	Index           []ssIndex `xml:"index" json:"index"`
}

type ssIndex struct {
	Name    string     `xml:"name,attr" json:"name"`
	Artists []ssArtist `xml:"artist" json:"artist"`
}

// ssArtist is an artist, of getIndexes, or as ArtistID3 with its albums
// for getArtist.
type ssArtist struct {
	ID            string    `xml:"id,attr" json:"id"`
	Name          string    `xml:"name,attr" json:"name"`
	CoverArt      string    `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	AlbumCount    int       `xml:"albumCount,attr,omitempty" json:"albumCount,omitempty"`
	Starred       string    `xml:"starred,attr,omitempty" json:"starred,omitempty"`
	UserRating    int       `xml:"userRating,attr,omitempty" json:"userRating,omitempty"`
	MusicBrainzID string    `xml:"musicBrainzId,attr" json:"musicBrainzId"`
	SortName      string    `xml:"sortName,attr" json:"sortName"`
	Albums        []ssAlbum `xml:"album" json:"album,omitempty"`
}

// ssArtistRef is an artist an album or a song names.
type ssArtistRef struct {
	ID   string `xml:"id,attr" json:"id"`
	Name string `xml:"name,attr" json:"name"`
}

type ssItemGenre struct {
	Name string `xml:"name,attr" json:"name"`
}

// ssAlbum is an album as AlbumID3, with its songs for getAlbum.
type ssAlbum struct {
	ID             string        `xml:"id,attr" json:"id"`
	Name           string        `xml:"name,attr" json:"name"`
	Artist         string        `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	ArtistID       string        `xml:"artistId,attr,omitempty" json:"artistId,omitempty"`
	CoverArt       string        `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	SongCount      int           `xml:"songCount,attr" json:"songCount"`
	Duration       int           `xml:"duration,attr" json:"duration"`
	PlayCount      int           `xml:"playCount,attr,omitempty" json:"playCount,omitempty"`
	Created        string        `xml:"created,attr" json:"created"`
	Starred        string        `xml:"starred,attr,omitempty" json:"starred,omitempty"`
	Year           int           `xml:"year,attr,omitempty" json:"year,omitempty"`
	Genre          string        `xml:"genre,attr,omitempty" json:"genre,omitempty"`
	Played         string        `xml:"played,attr,omitempty" json:"played,omitempty"`
	UserRating     int           `xml:"userRating,attr,omitempty" json:"userRating,omitempty"`
	MusicBrainzID  string        `xml:"musicBrainzId,attr" json:"musicBrainzId"`
	DisplayArtist  string        `xml:"displayArtist,attr" json:"displayArtist"`
	SortName       string        `xml:"sortName,attr" json:"sortName"`
	IsCompilation  bool          `xml:"isCompilation,attr" json:"isCompilation"`
	ExplicitStatus string        `xml:"explicitStatus,attr" json:"explicitStatus"`
	Genres         []ssItemGenre `xml:"genres" json:"genres"`
	Artists        []ssArtistRef `xml:"artists" json:"artists"`
	Songs          []ssChild     `xml:"song" json:"song,omitempty"`
}

// ssChild is a song, or an album or an artist as a folder (IsDir).
type ssChild struct {
	ID                 string        `xml:"id,attr" json:"id"`
	Parent             string        `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	IsDir              bool          `xml:"isDir,attr" json:"isDir"`
	Title              string        `xml:"title,attr" json:"title"`
	Name               string        `xml:"name,attr,omitempty" json:"name,omitempty"`
	Album              string        `xml:"album,attr,omitempty" json:"album,omitempty"`
	Artist             string        `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	Track              int           `xml:"track,attr,omitempty" json:"track,omitempty"`
	Year               int           `xml:"year,attr,omitempty" json:"year,omitempty"`
	Genre              string        `xml:"genre,attr,omitempty" json:"genre,omitempty"`
	CoverArt           string        `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	ContentType        string        `xml:"contentType,attr,omitempty" json:"contentType,omitempty"`
	Suffix             string        `xml:"suffix,attr,omitempty" json:"suffix,omitempty"`
	Duration           int           `xml:"duration,attr,omitempty" json:"duration,omitempty"`
	IsVideo            bool          `xml:"isVideo,attr" json:"isVideo"`
	UserRating         int           `xml:"userRating,attr,omitempty" json:"userRating,omitempty"`
	PlayCount          int           `xml:"playCount,attr,omitempty" json:"playCount,omitempty"`
	DiscNumber         int           `xml:"discNumber,attr,omitempty" json:"discNumber,omitempty"`
	Created            string        `xml:"created,attr,omitempty" json:"created,omitempty"`
	Starred            string        `xml:"starred,attr,omitempty" json:"starred,omitempty"`
	AlbumID            string        `xml:"albumId,attr,omitempty" json:"albumId,omitempty"`
	ArtistID           string        `xml:"artistId,attr,omitempty" json:"artistId,omitempty"`
	Type               string        `xml:"type,attr,omitempty" json:"type,omitempty"`
	MediaType          string        `xml:"mediaType,attr" json:"mediaType"`
	Played             string        `xml:"played,attr,omitempty" json:"played,omitempty"`
	SortName           string        `xml:"sortName,attr" json:"sortName"`
	MusicBrainzID      string        `xml:"musicBrainzId,attr" json:"musicBrainzId"`
	DisplayArtist      string        `xml:"displayArtist,attr" json:"displayArtist"`
	DisplayAlbumArtist string        `xml:"displayAlbumArtist,attr" json:"displayAlbumArtist"`
	ExplicitStatus     string        `xml:"explicitStatus,attr" json:"explicitStatus"`
	ISRC               []string      `xml:"isrc" json:"isrc"`
	Genres             []ssItemGenre `xml:"genres" json:"genres"`
	Artists            []ssArtistRef `xml:"artists" json:"artists"`
	AlbumArtists       []ssArtistRef `xml:"albumArtists" json:"albumArtists"`
	ReplayGain         ssReplayGain  `xml:"replayGain" json:"replayGain"`
}

// ssReplayGain is a song's gain, in dB, when Polyfin knows it.
type ssReplayGain struct {
	TrackGain *float64 `xml:"trackGain,attr,omitempty" json:"trackGain,omitempty"`
}

type ssDirectory struct {
	ID       string    `xml:"id,attr" json:"id"`
	Parent   string    `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	Name     string    `xml:"name,attr" json:"name"`
	Starred  string    `xml:"starred,attr,omitempty" json:"starred,omitempty"`
	Children []ssChild `xml:"child" json:"child"`
}

type ssGenres struct {
	Genres []ssGenre `xml:"genre" json:"genre"`
}

type ssGenre struct {
	SongCount  int    `xml:"songCount,attr" json:"songCount"`
	AlbumCount int    `xml:"albumCount,attr" json:"albumCount"`
	Value      string `xml:",chardata" json:"value"`
}

type ssChildren struct {
	Albums []ssChild `xml:"album" json:"album"`
}

type ssAlbums struct {
	Albums []ssAlbum `xml:"album" json:"album"`
}

type ssSongs struct {
	Songs []ssChild `xml:"song" json:"song"`
}

// ssFound are the artists, albums and songs of getStarred and search2.
type ssFound struct {
	Artists []ssArtist `xml:"artist" json:"artist"`
	Albums  []ssChild  `xml:"album" json:"album"`
	Songs   []ssChild  `xml:"song" json:"song"`
}

// ssFound3 are those of getStarred2 and search3.
type ssFound3 struct {
	Artists []ssArtist `xml:"artist" json:"artist"`
	Albums  []ssAlbum  `xml:"album" json:"album"`
	Songs   []ssChild  `xml:"song" json:"song"`
}

type ssNowPlaying struct {
	Entries []ssNowPlayingEntry `xml:"entry" json:"entry"`
}

type ssNowPlayingEntry struct {
	ssChild
	Username   string `xml:"username,attr" json:"username"`
	MinutesAgo int    `xml:"minutesAgo,attr" json:"minutesAgo"`
	PlayerID   int    `xml:"playerId,attr" json:"playerId"`
	PlayerName string `xml:"playerName,attr,omitempty" json:"playerName,omitempty"`
}

type ssPlaylists struct {
	Playlists []ssPlaylist `xml:"playlist" json:"playlist"`
}

type ssPlaylist struct {
	ID        string    `xml:"id,attr" json:"id"`
	Name      string    `xml:"name,attr" json:"name"`
	Owner     string    `xml:"owner,attr" json:"owner"`
	Public    bool      `xml:"public,attr" json:"public"`
	SongCount int       `xml:"songCount,attr" json:"songCount"`
	Duration  int       `xml:"duration,attr" json:"duration"`
	Created   string    `xml:"created,attr" json:"created"`
	Changed   string    `xml:"changed,attr" json:"changed"`
	CoverArt  string    `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	Readonly  bool      `xml:"readonly,attr" json:"readonly"`
	Entries   []ssChild `xml:"entry" json:"entry,omitempty"`
}

type ssLyrics struct {
	Artist string `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	Title  string `xml:"title,attr,omitempty" json:"title,omitempty"`
	Value  string `xml:",chardata" json:"value"`
}

type ssLyricsList struct {
	StructuredLyrics []ssStructuredLyrics `xml:"structuredLyrics" json:"structuredLyrics"`
}

type ssStructuredLyrics struct {
	Lang          string   `xml:"lang,attr" json:"lang"`
	Synced        bool     `xml:"synced,attr" json:"synced"`
	DisplayArtist string   `xml:"displayArtist,attr,omitempty" json:"displayArtist,omitempty"`
	DisplayTitle  string   `xml:"displayTitle,attr,omitempty" json:"displayTitle,omitempty"`
	Lines         []ssLine `xml:"line" json:"line"`
}

type ssLine struct {
	Start *int64 `xml:"start,attr,omitempty" json:"start,omitempty"`
	Value string `xml:",chardata" json:"value"`
}

type ssPlayQueue struct {
	Current   string    `xml:"current,attr,omitempty" json:"current,omitempty"`
	Position  int64     `xml:"position,attr,omitempty" json:"position,omitempty"`
	Username  string    `xml:"username,attr" json:"username"`
	Changed   string    `xml:"changed,attr" json:"changed"`
	ChangedBy string    `xml:"changedBy,attr" json:"changedBy"`
	Entries   []ssChild `xml:"entry" json:"entry,omitempty"`
}

// subsonicTime is a time as the Subsonic API writes it.
func subsonicTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// starredAt is the date a favorite is told as starred: Polyfin keeps no
// date of favorites, so that every one tells the Unix epoch.
var starredAt = subsonicTime(time.Unix(0, 0))

// subsonicFolderID is the number of a music folder, which Subsonic apps
// read as an integer: the first 31 bits of its addon's identifier.
func subsonicFolderID(addon accounts.ID) int {
	return int(binary.BigEndian.Uint32(addon[:4]) & math.MaxInt32)
}

// ignoredArticles are the articles artists are not indexed by, as the
// Subsonic API's servers commonly leave out.
const ignoredArticles = "The El La Los Las Le Les"

// indexName is the letter an artist is indexed by: the first of their
// name, the articles left out, "#" for a digit or a sign.
func indexName(name string) string {
	name = strings.TrimSpace(name)
	for article := range strings.FieldsSeq(ignoredArticles) {
		if rest, ok := cutPrefixFold(name, article+" "); ok && strings.TrimSpace(rest) != "" {
			name = strings.TrimSpace(rest)
			break
		}
	}
	for _, r := range name {
		upper := []rune(strings.ToUpper(string(r)))[0]
		if upper >= 'A' && upper <= 'Z' || upper > 0x7f && strings.ToLower(string(r)) != string(upper) {
			return string(upper)
		}
		return "#"
	}
	return "#"
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return "", false
}

// userRating is a rating from 0 to 10 in the stars of Subsonic, from 1 to
// 5, 0 for none.
func userRating(d userdata.Data) int {
	if d.Rating == nil {
		return 0
	}
	return min(max(int(math.Round(*d.Rating/2)), 1), 5)
}

// subsonicData fills the user's data of an item into its starred mark,
// rating, play count and last play.
func subsonicData(d userdata.Data) (starred string, rating, plays int, played string) {
	if d.Favorite {
		starred = starredAt
	}
	if d.LastPlayed != nil {
		played = subsonicTime(*d.LastPlayed)
	}
	return starred, userRating(d), d.PlayCount, played
}

// songChild describes a song as a Child.
func songChild(item library.Item, d userdata.Data) ssChild {
	c := ssChild{ID: item.ID.String(), Title: item.Name, Album: item.Album, Year: item.ProductionYear, Track: item.IndexNumber,
		DiscNumber: item.ParentIndexNumber, Duration: int(item.Runtime.Round(time.Second) / time.Second), CoverArt: item.ID.String(),
		Type: "music", MediaType: "song", ISRC: []string{}, Genres: itemGenres(item.Genres), Artists: artistRefs(item.Artists),
		AlbumArtists: artistRefs(item.AlbumArtists), DisplayArtist: displayNames(item.Artists), DisplayAlbumArtist: displayNames(item.AlbumArtists)}
	if item.Podcast {
		c.Type = "podcast"
	}
	if item.ISRC != "" {
		c.ISRC = []string{item.ISRC}
	}
	if len(item.Genres) > 0 {
		c.Genre = item.Genres[0]
	}
	if item.AlbumID != (accounts.ID{}) {
		c.AlbumID, c.Parent = item.AlbumID.String(), item.AlbumID.String()
	}
	c.Artist = c.DisplayArtist
	if len(item.Artists) > 0 {
		c.ArtistID = item.Artists[0].ID.String()
	}
	if item.Explicit {
		c.ExplicitStatus = "explicit"
	}
	if container := audioContainer(item.Container, ""); container != "" {
		c.Suffix, c.ContentType = container, audioMimeTypes[container]
	}
	c.ReplayGain.TrackGain = item.NormalizationGain
	c.Starred, c.UserRating, c.PlayCount, c.Played = subsonicData(d)
	return c
}

// albumChild describes an album as a folder Child, of getAlbumList and
// of an artist's folder.
func albumChild(item library.Item, d userdata.Data) ssChild {
	c := ssChild{ID: item.ID.String(), IsDir: true, Title: item.Name, Name: item.Name, Album: item.Name, Year: item.ProductionYear,
		CoverArt: item.ID.String(), Duration: int(item.Runtime.Round(time.Second) / time.Second), MediaType: "album", ISRC: []string{},
		Genres: itemGenres(item.Genres), Artists: artistRefs(item.Artists), AlbumArtists: artistRefs(item.AlbumArtists),
		DisplayArtist: displayNames(item.AlbumArtists), DisplayAlbumArtist: displayNames(item.AlbumArtists)}
	c.Artist = c.DisplayArtist
	if len(item.AlbumArtists) > 0 {
		c.ArtistID, c.Parent = item.AlbumArtists[0].ID.String(), item.AlbumArtists[0].ID.String()
	}
	if len(item.Genres) > 0 {
		c.Genre = item.Genres[0]
	}
	if item.Explicit {
		c.ExplicitStatus = "explicit"
	}
	c.Starred, c.UserRating, _, c.Played = subsonicData(d)
	return c
}

// albumID3 describes an album as AlbumID3. created is when Polyfin keeps
// it from.
func albumID3(item library.Item, d userdata.Data, created time.Time) ssAlbum {
	a := ssAlbum{ID: item.ID.String(), Name: item.Name, Year: item.ProductionYear, CoverArt: item.ID.String(),
		Duration: int(item.Runtime.Round(time.Second) / time.Second), Created: subsonicTime(created), Genres: itemGenres(item.Genres),
		Artists: artistRefs(item.AlbumArtists), DisplayArtist: displayNames(item.AlbumArtists)}
	a.Artist = a.DisplayArtist
	if len(item.AlbumArtists) > 0 {
		a.ArtistID = item.AlbumArtists[0].ID.String()
	}
	if item.ChildCount != nil {
		a.SongCount = *item.ChildCount
	}
	if len(item.Genres) > 0 {
		a.Genre = item.Genres[0]
	}
	if item.Explicit {
		a.ExplicitStatus = "explicit"
	}
	a.IsCompilation = len(item.AlbumArtists) > 0 && strings.EqualFold(item.AlbumArtists[0].Name, "Various Artists")
	a.Starred, a.UserRating, _, a.Played = subsonicData(d)
	return a
}

// artistID3 describes an artist, with how many albums Polyfin knows of
// theirs, 0 when it does not count them.
func artistID3(item library.Item, albums int, d userdata.Data) ssArtist {
	a := ssArtist{ID: item.ID.String(), Name: item.Name, CoverArt: item.ID.String(), AlbumCount: albums}
	a.Starred, a.UserRating, _, _ = subsonicData(d)
	return a
}

func itemGenres(names []string) []ssItemGenre {
	genres := make([]ssItemGenre, 0, len(names))
	for _, name := range names {
		genres = append(genres, ssItemGenre{Name: name})
	}
	return genres
}

func artistRefs(credits []library.Credit) []ssArtistRef {
	refs := make([]ssArtistRef, 0, len(credits))
	for _, c := range credits {
		refs = append(refs, ssArtistRef{ID: c.ID.String(), Name: c.Name})
	}
	return refs
}

func displayNames(credits []library.Credit) string {
	names := make([]string, len(credits))
	for i, c := range credits {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}
