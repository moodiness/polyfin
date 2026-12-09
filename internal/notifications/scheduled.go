package notifications

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/i18n"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/recordings"
)

// A target receives one message for each recording scheduled or cancelled
// at once up to maxTold of them; above, one summary of them all, which
// lists the first summaryLines.
const (
	maxTold      = 10
	summaryLines = 5
)

// TimerJSON is a recording scheduled or cancelled: a programme's timer, or
// a series timer when Series is set, which records every airing of Name.
// ID is the timer's or the series timer's as Jellyfin apps know it,
// SeriesTimerID the series timer a programme's timer belongs to, null for
// none, and ProgrammeID the programme's item, null for a timer made for a
// time. ChannelID and ChannelName are its channel's, AnyChannel set for a
// series timer that records on any channel. Start and End are when the
// programme airs, for a series timer the one it was made from. Automatic
// is set for a timer its series timer made by itself. CancelledBy is the
// user who cancelled it, null while it is scheduled and for one cancelled
// without a user's request, whose Reason is "user_deleted" or
// "channel_removed"; Reason is null otherwise. User is set in a
// summary's Timers only: the user each one is about, as an event's User.
type TimerJSON struct {
	ID            string    `json:"id"`
	Series        bool      `json:"series"`
	SeriesTimerID *string   `json:"seriesTimerId"`
	ProgrammeID   *string   `json:"programmeId"`
	Name          string    `json:"name"`
	ChannelID     string    `json:"channelId"`
	ChannelName   string    `json:"channelName"`
	AnyChannel    bool      `json:"anyChannel"`
	Start         time.Time `json:"start"`
	End           time.Time `json:"end"`
	Automatic     bool      `json:"automatic"`
	CancelledBy   *UserJSON `json:"cancelledBy"`
	Reason        *string   `json:"reason"`
	User          *UserJSON `json:"user,omitempty"`
}

// deletedUser names a user deleted since.
var deletedUser = i18n.Text{"a deleted user", "un utilisateur supprimé", "einen gelöschten Benutzer", "un usuario eliminado", "un utente eliminato",
	"um usuário excluído"}

// cancelReasons say why a recording was cancelled without a user's
// request, by its reason: briefly for a summary's title, and in full.
var cancelReasons = map[string]struct{ brief, full i18n.Text }{
	recordings.ReasonUserDeleted: {
		i18n.Text{"a user deleted", "un utilisateur supprimé", "ein Benutzer gelöscht", "un usuario eliminado", "un utente eliminato", "um usuário excluído"},
		i18n.Text{"Cancelled as a user was deleted.", "Annulé car un utilisateur a été supprimé.", "Abgebrochen, da ein Benutzer gelöscht wurde.",
			"Cancelado porque se eliminó un usuario.", "Annullato perché è stato eliminato un utente.", "Cancelado porque um usuário foi excluído."},
	},
	recordings.ReasonChannelRemoved: {
		i18n.Text{"a source removed", "une source retirée", "eine Quelle entfernt", "una fuente quitada", "una fonte rimossa", "uma fonte removida"},
		i18n.Text{"Cancelled as a source was removed.", "Annulé car une source a été retirée.", "Abgebrochen, da eine Quelle entfernt wurde.",
			"Cancelado porque se quitó una fuente.", "Annullato perché è stata rimossa una fonte.", "Cancelado porque uma fonte foi removida."},
	},
}

// scheduled describes the recording change tells of: the user who
// scheduled it, its programme, and whether it records on any channel.
func scheduled(change recordings.Change) (accounts.ID, recordings.Programme, bool) {
	if t := change.Timer; t != nil {
		return t.User, t.Programme, false
	}
	return change.Series.User, change.Series.Programme, change.Series.RecordAnyChannel
}

// told is a recording scheduled or cancelled as its event, the user whose
// targets receive it with the server's, nil for the server's only, and
// its line in a summary.
type told struct {
	ev   Event
	to   *accounts.ID
	line string
}

// TimerChanged tells change as TimersChanged does.
func (s *Service) TimerChanged(ctx context.Context, change recordings.Change) {
	s.TimersChanged(ctx, []recordings.Change{change})
}

// TimersChanged tells that recordings were scheduled, or cancelled, all
// at once. A scheduled recording is told to the targets of the user who
// scheduled it, a cancelled one to those of the user who had scheduled it,
// and both to the server's; a target that would receive more than maxTold
// recordings scheduled, or cancelled, receives one summary of them
// instead. It returns at once: the messages are prepared and sent in the
// background, once the targets are loaded.
func (s *Service) TimersChanged(_ context.Context, changes []recordings.Change) {
	if len(changes) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spawn(func() {
		select {
		case <-s.loaded:
		case <-s.ctx.Done():
			return
		}
		ctx := s.ctx
		users := map[accounts.ID]*accounts.User{}
		user := func(id accounts.ID) *accounts.User {
			if found, ok := users[id]; ok {
				return found
			}
			var found *accounts.User
			if u, err := s.accounts.User(ctx, id); err == nil {
				found = &u
			} else if ctx.Err() == nil {
				s.logger.Debug("The user of a scheduled recording could not be read", "user_id", id.String(), "error", err)
			}
			users[id] = found
			return found
		}
		var made, cancelled []told
		for _, change := range changes {
			owner, p, anyChannel := scheduled(change)
			var by *accounts.User
			if change.By != nil {
				by = user(*change.By)
			}
			viewer := user(owner)
			if viewer == nil {
				viewer = by
			}
			channel := ""
			if !anyChannel && viewer != nil {
				if item, err := s.library.Item(library.ForRecordings(ctx), *viewer, p.Channel); err == nil {
					channel = item.Name
				}
			}
			t := s.timerTold(change, user(owner), by, channel)
			if change.Cancelled {
				cancelled = append(cancelled, t)
			} else {
				made = append(made, t)
			}
		}
		s.dispatchTold(made)
		s.dispatchTold(cancelled)
	})
}

// timerTold tells of change, whose recording owner, nil once deleted, had
// scheduled, on channel, empty when unknown: by is who scheduled or
// cancelled it, nil for none. A recording scheduled is about whoever
// scheduled it, a cancelled one about its owner.
func (s *Service) timerTold(change recordings.Change, owner, by *accounts.User, channel string) told {
	kind := RecordingScheduled
	if change.Cancelled {
		kind = RecordingCancelled
	}
	ev := s.newEvent(kind)
	subject := owner
	if !change.Cancelled && by != nil {
		subject = by
	}
	who := s.phrase(deletedUser)
	if subject != nil {
		ev.User = &UserJSON{ID: subject.ID.String(), Name: subject.Name}
		who = subject.Name
	}
	ownerName := s.phrase(deletedUser)
	if owner != nil {
		ownerName = owner.Name
	}
	_, p, anyChannel := scheduled(change)
	timer := &TimerJSON{Name: p.Name, ChannelID: p.Channel.String(), ChannelName: channel, AnyChannel: anyChannel, Start: p.Start.UTC(),
		End: p.End.UTC()}
	if p.Program != nil {
		timer.ProgrammeID = new(p.Program.String())
	}
	if t := change.Timer; t != nil {
		timer.ID, timer.Automatic = t.ID.String(), !t.Manual
		if t.SeriesTimer != nil {
			timer.SeriesTimerID = new(t.SeriesTimer.String())
		}
	} else {
		timer.ID, timer.Series = change.Series.ID.String(), true
	}
	if change.Cancelled && by != nil {
		timer.CancelledBy = &UserJSON{ID: by.ID.String(), Name: by.Name}
	}
	if change.Reason != "" {
		timer.Reason = new(change.Reason)
	}
	ev.Timer = timer

	where := channel
	switch {
	case anyChannel:
		where = s.phrase(i18n.Text{"any channel", "n’importe quelle chaîne", "jedem Kanal", "cualquier canal", "qualsiasi canale", "qualquer canal"})
	case where == "":
		where = s.phrase(i18n.Text{"its channel", "sa chaîne", "seinem Kanal", "su canal", "un canale", "seu canal"})
	}
	at := p.Start.In(s.zone).Format("2006-01-02 15:04")
	if timer.Series {
		ev.Message = s.phrase(i18n.Text{"Every airing on %s, from %s.", "Chaque diffusion sur %s, à partir du %s.", "Jede Ausstrahlung auf %s, ab %s.",
			"Cada emisión en %s, desde el %s.", "Ogni messa in onda su %s, dal %s.", "Cada exibição em %s, a partir de %s."}, where, at)
	} else {
		ev.Message = s.phrase(i18n.Text{"Airs %s on %s.", "Diffusé le %s sur %s.", "Läuft am %s auf %s.", "Se emite el %s en %s.",
			"In onda il %s su %s.", "Exibido em %s, em %s."}, at, where)
	}
	if timer.Automatic {
		ev.Message += " " + s.phrase(i18n.Text{"Scheduled by the series timer of %s.", "Programmé par l’enregistrement de série de %s.",
			"Geplant von der Serienaufnahme von %s.", "Programado por la grabación de serie de %s.",
			"Pianificato dalla registrazione della serie di %s.", "Agendado pela gravação de série de %s."}, ownerName)
	} else {
		ev.Message += " " + s.phrase(i18n.Text{"Scheduled by %s.", "Programmé par %s.", "Geplant von %s.", "Programado por %s.", "Pianificato da %s.",
			"Agendado por %s."}, who)
	}
	if change.Cancelled {
		ev.Title = s.phrase(i18n.Text{"Scheduled recording cancelled: %s", "Enregistrement programmé annulé\u202f: %s",
			"Geplante Aufnahme abgebrochen: %s", "Grabación programada cancelada: %s", "Registrazione pianificata annullata: %s",
			"Gravação agendada cancelada: %s"}, p.Name)
		if reason, ok := cancelReasons[change.Reason]; ok {
			ev.Message += " " + s.phrase(reason.full)
		} else if by != nil {
			ev.Message += " " + s.phrase(i18n.Text{"Cancelled by %s.", "Annulé par %s.", "Abgebrochen von %s.", "Cancelado por %s.", "Annullato da %s.",
				"Cancelado por %s."}, by.Name)
		}
	} else {
		ev.Title = s.phrase(i18n.Text{"Recording scheduled: %s", "Enregistrement programmé\u202f: %s", "Aufnahme geplant: %s",
			"Grabación programada: %s", "Registrazione pianificata: %s", "Gravação agendada: %s"}, p.Name)
	}
	if !anyChannel {
		ev.URL = s.webLink(p.Channel)
	}
	var to *accounts.ID
	if subject != nil {
		to = &subject.ID
	}
	return told{ev: ev, to: to, line: p.Name + " · " + at + " · " + where}
}

// dispatchTold sends the recordings of batch, all scheduled or all
// cancelled at once, to each target that receives them: one message each,
// or one summary of them all for a target that would receive more than
// maxTold.
func (s *Service) dispatchTold(batch []told) {
	if len(batch) == 0 {
		return
	}
	summaries := map[string]Event{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, t := range s.targets {
		var got []int
		for i, b := range batch {
			if t.accepts(b.ev) && (t.owner == nil || b.to != nil && *t.owner == *b.to) {
				got = append(got, i)
			}
		}
		if len(got) <= maxTold {
			for _, i := range got {
				s.push(id, batch[i].ev)
			}
			continue
		}
		key := fmt.Sprint(got)
		summary, ok := summaries[key]
		if !ok {
			summary = s.timersSummary(batch, got)
			summaries[key] = summary
		}
		s.push(id, summary)
	}
}

// timersSummary is the summary of the recordings of batch at indexes: its
// title counts them, names the series or tells the reason they share, and
// its message lists the first summaryLines. Its user is the one they share,
// if any, and Timers lists them all, each with its user.
func (s *Service) timersSummary(batch []told, indexes []int) Event {
	first := batch[indexes[0]].ev
	ev := s.newEvent(first.Type)
	ev.User = first.User
	name, reason := first.Timer.Name, first.Timer.Reason
	ev.Timers = make([]TimerJSON, 0, len(indexes))
	lines := make([]string, 0, summaryLines+1)
	for n, i := range indexes {
		e := batch[i].ev
		entry := *e.Timer
		entry.User = e.User
		ev.Timers = append(ev.Timers, entry)
		if ev.User != nil && (e.User == nil || e.User.ID != ev.User.ID) {
			ev.User = nil
		}
		if e.Timer.Name != name {
			name = ""
		}
		if reason != nil && (e.Timer.Reason == nil || *e.Timer.Reason != *reason) {
			reason = nil
		}
		if n < summaryLines {
			lines = append(lines, batch[i].line)
		}
	}
	if more := len(indexes) - summaryLines; more > 0 {
		lines = append(lines, s.phrase(i18n.Text{"And %d more.", "Et %d autres.", "Und %d weitere.", "Y %d más.", "E altre %d.", "E mais %d."}, more))
	}
	ev.Message = strings.Join(lines, "\n")
	count := len(indexes)
	var cause struct{ brief, full i18n.Text }
	known := false
	if reason != nil {
		cause, known = cancelReasons[*reason]
	}
	switch {
	case first.Type == RecordingScheduled && name != "":
		ev.Title = s.phrase(i18n.Text{"%d recordings scheduled for %s", "%d enregistrements programmés pour %s", "%d Aufnahmen geplant für %s",
			"%d grabaciones programadas para %s", "%d registrazioni pianificate per %s", "%d gravações agendadas para %s"}, count, name)
	case first.Type == RecordingScheduled:
		ev.Title = s.phrase(i18n.Text{"%d recordings scheduled", "%d enregistrements programmés", "%d Aufnahmen geplant",
			"%d grabaciones programadas", "%d registrazioni pianificate", "%d gravações agendadas"}, count)
	case known:
		ev.Title = s.phrase(i18n.Text{"%d scheduled recordings cancelled: %s", "%d enregistrements programmés annulés\u202f: %s",
			"%d geplante Aufnahmen abgebrochen: %s", "%d grabaciones programadas canceladas: %s", "%d registrazioni pianificate annullate: %s",
			"%d gravações agendadas canceladas: %s"}, count, s.phrase(cause.brief))
	default:
		ev.Title = s.phrase(i18n.Text{"%d scheduled recordings cancelled", "%d enregistrements programmés annulés", "%d geplante Aufnahmen abgebrochen",
			"%d grabaciones programadas canceladas", "%d registrazioni pianificate annullate", "%d gravações agendadas canceladas"}, count)
	}
	return ev
}
