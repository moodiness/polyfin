package admin

import (
	"net/http"
	"strconv"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/plays"
)

// musicStatisticsJSON sums the listens of a period: since when (null for
// all), and the unit of its buckets, "day", or "month" for all the
// history. Times are played times in seconds, pauses and skips left out.
// Users, in everyone's statistics, are those who listened, the one who
// listened longest first; their plays are their listens. Hours are the 168
// hours of the week, from Monday 0:00, by the time zone asked, each
// listen counting in the hour it started. HistoryEnabled and HistoryDays
// tell whether the history is kept, and for how many days.
type musicStatisticsJSON struct {
	Period         string           `json:"period"`
	Since          *time.Time       `json:"since"`
	Unit           string           `json:"unit"`
	Listens        int              `json:"listens"`
	Played         int64            `json:"played"`
	Users          []statUserJSON   `json:"users"`
	Buckets        []statBucketJSON `json:"buckets"`
	Songs          []statMusicJSON  `json:"songs"`
	Albums         []statMusicJSON  `json:"albums"`
	Artists        []statMusicJSON  `json:"artists"`
	Hours          []int64          `json:"hours"`
	HistoryEnabled bool             `json:"historyEnabled"`
	HistoryDays    int              `json:"historyDays"`
}

// statMusicJSON is a song, an album or an artist, by its latest name, with
// a detail (a song's artists, an album's artist, empty for an artist), how
// many times and by how many users it was listened to, and how long.
type statMusicJSON struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Detail  string `json:"detail"`
	Listens int    `json:"listens"`
	Users   int    `json:"users"`
	Played  int64  `json:"played"`
}

// listenJSON is a listen of the history, as its song was called then.
// Album is null for a song on none. Linked is true when the song's page
// opens in the web player for the user reading (see historyEntryJSON).
type listenJSON struct {
	ID        int64           `json:"id"`
	User      historyUserJSON `json:"user"`
	Song      musicNameJSON   `json:"song"`
	Album     *musicNameJSON  `json:"album"`
	Artists   []musicNameJSON `json:"artists"`
	App       string          `json:"app"`
	Device    string          `json:"device"`
	StartedAt time.Time       `json:"startedAt"`
	EndedAt   time.Time       `json:"endedAt"`
	Played    int64           `json:"played"`
	Linked    bool            `json:"linked"`
}

// musicNameJSON is a song, an album or an artist by its item and name; an
// artist the library knows no item of has an empty id.
type musicNameJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// musicStatistics sums the listens of a period, by the time zone a request
// names (see timeZone).
func (s statisticsRoutes) musicStatistics(w http.ResponseWriter, r *http.Request) {
	if s.h.Plays == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	f, period, ok := s.filter(w, r)
	if !ok {
		return
	}
	zone, ok := timeZone(w, r)
	if !ok {
		return
	}
	unit := plays.Day
	if period == "all" {
		unit = plays.Month
	}
	st, err := s.h.Plays.MusicStatistics(r.Context(), f, unit, zone)
	if err != nil {
		s.h.internalError(w, r, err)
		return
	}
	settings := s.h.Accounts.Settings()
	result := musicStatisticsJSON{Period: period, Unit: unit, Listens: st.Listens, Played: secondsOf(st.Played), Users: []statUserJSON{},
		Buckets: []statBucketJSON{}, Songs: rankedMusic(st.Songs), Albums: rankedMusic(st.Albums), Artists: rankedMusic(st.Artists),
		Hours: make([]int64, len(st.Hours)), HistoryEnabled: settings.PlaybackHistory, HistoryDays: settings.PlaybackHistoryDays}
	if !f.Since.IsZero() {
		result.Since = new(f.Since.UTC().Truncate(time.Second))
	}
	for _, u := range st.Users {
		result.Users = append(result.Users, statUserJSON{ID: u.User.String(), Name: u.Name, Plays: u.Plays, Played: secondsOf(u.Played)})
	}
	for _, b := range st.Buckets {
		bucket := statBucketJSON{Start: b.Start, Played: secondsOf(b.Played), Users: []statUserTimeJSON{}}
		// In the order of the users, the one who listened longest first.
		for _, u := range st.Users {
			if played, ok := b.Users[u.User]; ok {
				bucket.Users = append(bucket.Users, statUserTimeJSON{ID: u.User.String(), Played: secondsOf(played)})
			}
		}
		result.Buckets = append(result.Buckets, bucket)
	}
	for i, played := range st.Hours {
		result.Hours[i] = secondsOf(played)
	}
	writeJSON(w, http.StatusOK, result)
}

func rankedMusic(list []plays.RankedMusic) []statMusicJSON {
	result := make([]statMusicJSON, 0, len(list))
	for _, r := range list {
		result = append(result, statMusicJSON{ID: r.ID.String(), Name: r.Name, Detail: r.Detail, Listens: r.Listens, Users: r.Users,
			Played: secondsOf(r.Played)})
	}
	return result
}

// listens lists the listens of a period, the latest first: limit of them
// (1 to 100, 20 by default) from start.
func (s statisticsRoutes) listens(w http.ResponseWriter, r *http.Request) {
	if s.h.Plays == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	f, _, ok := s.filter(w, r)
	if !ok {
		return
	}
	start, limit, ok := historyPage(w, r)
	if !ok {
		return
	}
	entries, total, err := s.h.Plays.Listens(r.Context(), f, start, limit)
	if err != nil {
		s.h.internalError(w, r, err)
		return
	}
	ids := make([]accounts.ID, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.Song)
	}
	reached := s.h.reachedItems(r.Context(), sessionFrom(r.Context()).User, ids, "The songs of the music history could not be found")
	items := make([]listenJSON, 0, len(entries))
	for _, e := range entries {
		listen := listenJSON{ID: e.ID, User: historyUserJSON{ID: e.User.String(), Name: e.UserName}, Song: musicNameJSON{ID: e.Song.String(),
			Name: e.Name}, Artists: []musicNameJSON{}, App: e.App, Device: e.Device, StartedAt: e.Started.UTC(), EndedAt: e.Ended.UTC(),
			Played: secondsOf(e.Played), Linked: reached[e.Song]}
		if e.AlbumID != (accounts.ID{}) {
			listen.Album = &musicNameJSON{ID: e.AlbumID.String(), Name: e.Album}
		}
		for _, a := range e.Artists {
			artist := musicNameJSON{Name: a.Name}
			if a.ID != (accounts.ID{}) {
				artist.ID = a.ID.String()
			}
			listen.Artists = append(listen.Artists, artist)
		}
		items = append(items, listen)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// historyPage reads the page a history listing asks for: limit (1 to
// 100, 20 by default) from start, answering 400 and false when either is
// invalid.
func historyPage(w http.ResponseWriter, r *http.Request) (start, limit int, ok bool) {
	query := r.URL.Query()
	limit = defaultHistoryLimit
	if raw := query.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > maxHistoryLimit {
			writeError(w, http.StatusBadRequest, "invalid_limit")
			return 0, 0, false
		}
		limit = value
	}
	if raw := query.Get("start"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			writeError(w, http.StatusBadRequest, "invalid_request")
			return 0, 0, false
		}
		start = value
	}
	return start, limit, true
}
