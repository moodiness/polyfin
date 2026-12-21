package notifications

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/i18n"
	"github.com/moodiness/polyfin/internal/library"
)

// TitleJSON is the movie, series or episode of a user's watchlist that
// versions were found for: its item as Jellyfin apps know it, of Kind
// "movie", "series" or "episode", its name, its year, 0 when unknown, and
// its provider IDs.
type TitleJSON struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	Name        string            `json:"name"`
	Year        int               `json:"year"`
	ProviderIDs map[string]string `json:"providerIds"`
}

// titleAvailableEvent tells user that versions were found for title, of
// their watchlist. An episode is named after its series, with its season
// and number.
func (s *Service) titleAvailableEvent(user accounts.User, title library.Item) Event {
	ev := s.newEvent(TitleAvailable)
	ev.jellyfin = &jellyfinSource{viewer: user.ID, item: &title}
	ev.User = &UserJSON{ID: user.ID.String(), Name: user.Name}
	kind := "movie"
	switch title.Kind {
	case library.KindSeries:
		kind = "series"
	case library.KindEpisode:
		kind = "episode"
	}
	ev.WatchlistTitle = &TitleJSON{ID: title.ID.String(), Kind: kind, Name: title.Name, Year: title.ProductionYear, ProviderIDs: title.ProviderIDs}
	if ev.WatchlistTitle.ProviderIDs == nil {
		ev.WatchlistTitle.ProviderIDs = map[string]string{}
	}
	name := title.Name
	if title.Kind == library.KindEpisode && title.SeriesName != "" {
		name = fmt.Sprintf("%s S%02dE%02d", title.SeriesName, title.ParentIndexNumber, title.IndexNumber)
	} else if title.ProductionYear > 0 {
		name += " (" + strconv.Itoa(title.ProductionYear) + ")"
	}
	ev.Title = s.phrase(i18n.Text{"Versions found: %s", "Versions trouvées\u202f: %s", "Versionen gefunden: %s", "Versiones encontradas: %s",
		"Versioni trovate: %s", "Versões encontradas: %s"}, name)
	ev.Message = s.phrase(i18n.Text{"Versions of %s, on your watchlist, were found. They have not been tried yet.",
		"Des versions de %s, sur votre liste «\u202fÀ regarder\u202f», ont été trouvées. Elles n’ont pas encore été essayées.",
		"Versionen von %s auf deiner Merkliste wurden gefunden. Sie wurden noch nicht ausprobiert.",
		"Se encontraron versiones de %s, de tu lista «Para ver». Todavía no se han probado.",
		"Sono state trovate versioni di %s, nella tua lista «Da guardare». Non sono ancora state provate.",
		"Foram encontradas versões de %s, da sua lista “Para assistir”. Elas ainda não foram testadas."}, name)
	ev.URL = s.webLink(title.ID)
	return ev
}

// WatchlistTitleAvailable tells user, on their own targets only, that
// versions were found for title, a movie, series or episode of their
// watchlist (see watchlist.Checker): callers tell it once per title. A
// title the user may no longer see is not told of. The message is sent in
// the background.
func (s *Service) WatchlistTitleAvailable(ctx context.Context, user accounts.User, title accounts.ID) {
	s.tellAvailable(ctx, user, title, nil)
}

// RequestAvailable uses the requester's private availability targets. The
// optional description contains only episode numbers and version labels.
func (s *Service) RequestAvailable(ctx context.Context, user accounts.User, title accounts.ID, criteria string) {
	s.tellAvailable(ctx, user, title, &criteria)
}

func (s *Service) tellAvailable(ctx context.Context, user accounts.User, title accounts.ID, criteria *string) {
	item, err := s.library.Item(ctx, user, title)
	if err != nil {
		if !errors.Is(err, library.ErrNotFound) && ctx.Err() == nil {
			s.logger.Warn("A watchlist title found available could not be described", "item_id", title.String(), "error", err)
		}
		return
	}
	ev := s.titleAvailableEvent(user, item)
	if criteria != nil {
		name := item.Name
		if item.ProductionYear > 0 {
			name += " (" + strconv.Itoa(item.ProductionYear) + ")"
		}
		if *criteria != "" {
			name += " · " + *criteria
		}
		ev.Message = s.phrase(i18n.Text{
			"Your request for %s has a match. Playback has not been tested.",
			"Une version correspond à votre demande pour %s. La lecture reste à vérifier.",
			"Für deine Anfrage zu %s wurde eine passende Version gefunden. Die Wiedergabe wurde noch nicht getestet.",
			"Se encontró una versión para tu solicitud de %s. Aún no se ha probado la reproducción.",
			"È stata trovata una versione per la tua richiesta di %s. La riproduzione non è stata verificata.",
			"Encontramos uma versão para seu pedido de %s. A reprodução ainda não foi testada.",
		}, name)
	}
	s.dispatch(ev, func(t target) bool { return t.owner != nil && *t.owner == user.ID })
}
