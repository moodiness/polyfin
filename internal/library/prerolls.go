package library

import (
	"context"
	"errors"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/prerolls"
)

// Pre-rolls are the clips administrators upload, which apps that ask for
// a title's intros play before it (see package prerolls). A clip is an
// item of its own, KindPreroll, which no library, listing nor search
// holds: an app learns of it from a title's intros only, and plays it by
// its identifier, as any signed-in user may. Its one version is its file,
// served as Polyfin's own files are, as a recording's is.

// PrerollFile describes the file at path of the clip of item id, named
// name, as its version (see playback.Service.FileVersion).
type PrerollFile func(id accounts.ID, name, path string, size int64) Version

// UsePrerolls sets the clips played before titles, and how the file of
// one is played; it is called before the service is used. Without it,
// there are none.
func (s *Service) UsePrerolls(store *prerolls.Store, file PrerollFile) {
	s.prerolls, s.prerollFile = store, file
}

// PrerollItem describes a clip as an item.
func PrerollItem(clip prerolls.Clip) Item {
	return Item{ID: clip.ID, Kind: KindPreroll, Name: clip.Name, SortName: clip.Name, Runtime: clip.Runtime, Available: !clip.Missing}
}

// preroll finds the clip of item id, from memory; ok is false for any
// other item.
func (s *Service) preroll(ctx context.Context, id accounts.ID) (Item, prerolls.Clip, bool, error) {
	if s.prerolls == nil {
		return Item{}, prerolls.Clip{}, false, nil
	}
	clip, ok, err := s.prerolls.Clip(ctx, id)
	if !ok || err != nil {
		return Item{}, prerolls.Clip{}, false, err
	}
	return PrerollItem(clip), clip, true, nil
}

// prerollVersions lists the versions of the clip of item id: its file,
// none when it is missing. ok is false for any other item.
func (s *Service) prerollVersions(ctx context.Context, id accounts.ID) ([]Version, bool, error) {
	_, clip, ok, err := s.preroll(ctx, id)
	if !ok || err != nil || clip.Missing {
		return nil, ok, err
	}
	version := s.prerollFile(clip.ID, clip.Name, s.prerolls.Path(clip), clip.Size)
	version.Runtime = clip.Runtime
	return []Version{version}, true, nil
}

// IntroTitle tells the pre-roll rules what they know of the movie or
// episode of item id that the user sees, from what Polyfin keeps of it,
// asking no addon: an episode's genres and content rating are its
// series', those administrators set of the title included. ok is false
// for an item Polyfin has no record of, or one of another kind; a movie or
// episode the user does not see is ErrNotFound.
func (s *Service) IntroTitle(ctx context.Context, user accounts.User, id accounts.ID) (prerolls.Title, bool, error) {
	v, err := s.view(ctx, user)
	if err != nil {
		return prerolls.Title{}, false, err
	}
	r, err := s.loadListed(ctx, v, id)
	if errors.Is(err, ErrNotFound) {
		return prerolls.Title{}, false, nil
	}
	if err != nil {
		return prerolls.Title{}, false, err
	}
	if r.Kind != KindMovie && r.Kind != KindEpisode || r.Kind == KindMovie && r.Meta == nil {
		return prerolls.Title{}, false, nil
	}
	if kept, _ := s.visible(ctx, v, []record{r}); len(kept) == 0 || s.withholdsHolder(ctx, v, r) {
		return prerolls.Title{}, true, ErrNotFound
	}
	title := r
	if r.Kind == KindEpisode {
		if title, err = s.load(ctx, r.seriesItemID()); err != nil || title.Meta == nil {
			return prerolls.Title{Episode: true}, true, nil
		}
	}
	t := s.introTraits(ctx, v, title)
	t = s.overridesNow().traits(title.ID, t)
	return prerolls.Title{Episode: r.Kind == KindEpisode, Genres: t.genres, Rating: t.rating}, true, nil
}

// introTraits are the genres and content rating of the movie or series r,
// from its description kept, else what its record kept of them, else its
// listing's.
func (s *Service) introTraits(ctx context.Context, v view, r record) traits {
	if full, _, ok := s.keptDescribed(ctx, v, r, false, inDatabase); ok {
		return describedTraits(full, v.country)
	}
	t := traits{rating: certification(*r.Meta, v.country), genres: r.Meta.Genres}
	if r.Rating != nil {
		t.rating = *r.Rating
	}
	if r.Genres != nil {
		t.genres = *r.Genres
	}
	return t
}
