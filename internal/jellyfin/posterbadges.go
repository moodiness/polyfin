package jellyfin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/iptv"
	"github.com/moodiness/polyfin/internal/library"
	"github.com/moodiness/polyfin/internal/mosaic"
)

// Badges over posters.
//
// While Settings.PosterBadges is on, the Primary image of a movie or a
// series is drawn with badges over it (see mosaic.DrawBadges): its star
// rating, its critics' and audience scores, as a title's page shows them,
// a series' new episode or season (see library.ReleaseStatuses), and a
// movie's quality badges, those of Settings.PosterQuality that the
// analysis of a version the user may play verifies (see qualityOf).
// Every app shows them, as they are part of the image. The image keeps
// its address and gets a tag of its own, which changes with what the
// badges show, so that apps load it again:
//
//	<the image's tag>-<the badges>-<signature>
//
// Image requests come without a user, and the badges tell nothing a
// user may not see of a title they can list, so the tag itself carries
// what to draw; the signature, Polyfin's, keeps anyone from having other
// badges drawn. The quality badges are the user's own, as their quality
// group, limits and sources choose the versions they may play; the tag
// carries what they show, never who asked, so that every user shown the
// same badges gets the same image, drawn once. Without the setting, or
// for a title with nothing to show, the image keeps its own tag; a
// request with a badged tag after the setting was turned off gets the
// image without badges, which apps may not keep for good. The image as
// the addon gives it stays in the image cache, and each badged one is
// kept beside it, at each width asked for. Previews in the admin app
// have their own signature, drawn whether the setting is on or not,
// which apps may not keep at all.

const (
	posterBadgesPurpose  = "poster-badges"
	posterPreviewPurpose = "poster-badges-preview"
	// badgeMarkLength is how much of the signature a tag carries.
	badgeMarkLength = 12
)

// badgeSizes maps Settings.PosterBadgeSize to the letter tags carry and
// the size badges are drawn at.
var badgeSizes = map[string]struct {
	letter byte
	size   mosaic.BadgeSize
}{
	"small":  {'s', mosaic.BadgesSmall},
	"medium": {'m', mosaic.BadgesMedium},
	"large":  {'l', mosaic.BadgesLarge},
}

// PosterLook is how the badges over posters look: the size of
// accounts.PosterBadgeSizes they are drawn at, and the quality badges of
// accounts.PosterQualityBadges drawn, at a place of
// accounts.PosterQualityPlaces, in a style of accounts.PosterQualityStyles.
type PosterLook struct {
	Size         string
	Quality      []string
	QualityPlace string
	QualityStyle string
}

// settingsLook is the look the settings give the badges.
func settingsLook(settings accounts.Settings) PosterLook {
	return PosterLook{Size: settings.PosterBadgeSize, Quality: settings.PosterQuality,
		QualityPlace: settings.PosterQualityPlace, QualityStyle: settings.PosterQualityStyle}
}

// qualityPlaces and qualityStyles map the places and styles of the quality
// badges to the letters tags carry and to how they are drawn.
var (
	qualityPlaces = map[string]struct {
		letter byte
		place  mosaic.Place
	}{
		"bottom-left":   {'l', mosaic.BottomLeft},
		"bottom-center": {'c', mosaic.BottomCenter},
		"bottom-right":  {'r', mosaic.BottomRight},
	}
	qualityStyles = map[string]struct {
		letter byte
		style  mosaic.QualityStyle
	}{
		"pills": {'p', mosaic.QualityPills},
		"band":  {'b', mosaic.QualityBand},
	}
)

// shownQuality is what a poster's quality badges show, one letter each,
// '0' for none: its resolution, '4' 4K or '1' 1080p; its HDR, 'v' Dolby
// Vision, 'p' HDR10+, 'h' HDR10 or 'g' HLG; and its sound, 'a' Dolby
// Atmos or 'x' DTS:X. Each comes later in its ranks the better it is.
type shownQuality struct {
	resolution, hdr, sound byte
}

// The letters of each part of shownQuality, worst first, and the marks
// the badges write for them, in the same order, the first standing for
// none.
const (
	resolutionRanks = "014"
	hdrRanks        = "0ghpv"
	soundRanks      = "0xa"
)

var (
	resolutionMarks = []string{"", "1080p", "4K"}
	hdrMarks        = []string{"", "HLG", "HDR10", "HDR10+", "DV"}
	soundMarks      = []string{"", "DTS:X", "Atmos"}
)

// noQuality shows nothing.
var noQuality = shownQuality{'0', '0', '0'}

// better reports whether q is better than other: by its resolution, then
// its HDR, then its sound.
func (q shownQuality) better(other shownQuality) bool {
	for _, part := range []struct {
		ranks string
		a, b  byte
	}{{resolutionRanks, q.resolution, other.resolution}, {hdrRanks, q.hdr, other.hdr}, {soundRanks, q.sound, other.sound}} {
		if a, b := strings.IndexByte(part.ranks, part.a), strings.IndexByte(part.ranks, part.b); a != b {
			return a > b
		}
	}
	return false
}

// shownOf is what the quality badges of kinds, of
// accounts.PosterQualityBadges, show of what an analysis verifies, and
// of its sound only with sound: a 4K version is not 1080p, and Dolby
// Vision shows in place of the HDR its base layer has.
func shownOf(q library.Quality, kinds []string, sound bool) shownQuality {
	shown := noQuality
	switch {
	case q.Height >= library.UHDHeight:
		if slices.Contains(kinds, "4k") {
			shown.resolution = '4'
		}
	case q.Height >= library.FullHDHeight && slices.Contains(kinds, "1080p"):
		shown.resolution = '1'
	}
	if q.DolbyVision && slices.Contains(kinds, "dolbyvision") {
		shown.hdr = 'v'
	} else if slices.Contains(kinds, "hdr") {
		shown.hdr = hdrRanks[q.Range]
	}
	switch {
	case !sound:
	case q.Atmos && slices.Contains(kinds, "atmos"):
		shown.sound = 'a'
	case q.DTSX && slices.Contains(kinds, "dtsx"):
		shown.sound = 'x'
	}
	return shown
}

// qualityField writes what quality badges show, at the place and in the
// style of look, as tags carry it: the letters of shownQuality, then the
// place's and the style's.
func qualityField(q shownQuality, look PosterLook) string {
	place, ok := qualityPlaces[look.QualityPlace]
	if !ok {
		place = qualityPlaces["bottom-left"]
	}
	style, ok := qualityStyles[look.QualityStyle]
	if !ok {
		style = qualityStyles["pills"]
	}
	return string([]byte{q.resolution, q.hdr, q.sound, place.letter, style.letter})
}

// readQuality reads what qualityField wrote into b; false for another
// text, or one showing nothing.
func readQuality(field string, b *mosaic.Badges) bool {
	if len(field) != 5 {
		return false
	}
	for i, part := range []struct {
		ranks string
		marks []string
	}{{resolutionRanks, resolutionMarks}, {hdrRanks, hdrMarks}, {soundRanks, soundMarks}} {
		at := strings.IndexByte(part.ranks, field[i])
		if at < 0 {
			return false
		}
		if at > 0 {
			b.Quality = append(b.Quality, part.marks[at])
		}
	}
	placed, styled := false, false
	for _, place := range qualityPlaces {
		if place.letter == field[3] {
			b.QualityPlace, placed = place.place, true
		}
	}
	for _, style := range qualityStyles {
		if style.letter == field[4] {
			b.QualityStyle, styled = style.style, true
		}
	}
	return placed && styled && len(b.Quality) > 0
}

// encodeBadges writes what badges show, at a size of badgeSizes, as tags
// carry it: the size's letter, the star rating in tenths followed by "i"
// when it is IMDb's, the critics' score, the audience score and the
// status, "x" standing for a score there is none of; then quality, what
// the quality badges show as qualityField writes it, when it is not
// empty. Without quality badges, a tag is the one it was before they
// came.
func encodeBadges(size string, b mosaic.Badges, quality string) string {
	preset, ok := badgeSizes[size]
	if !ok {
		preset = badgeSizes["medium"]
	}
	var out strings.Builder
	out.WriteByte(preset.letter)
	if b.Star > 0 {
		out.WriteString(strconv.Itoa(int(math.Round(b.Star * 10))))
		if b.IMDb {
			out.WriteByte('i')
		}
	} else {
		out.WriteByte('x')
	}
	for _, score := range []int{b.Critics, b.Audience} {
		out.WriteByte('_')
		if score < 0 {
			out.WriteByte('x')
		} else {
			out.WriteString(strconv.Itoa(score))
		}
	}
	out.WriteByte('_')
	out.WriteString(strconv.Itoa(int(b.Status)))
	if quality != "" {
		out.WriteByte('_')
		out.WriteString(quality)
	}
	return out.String()
}

// decodeBadges reads what encodeBadges wrote.
func decodeBadges(text string) (mosaic.Badges, mosaic.BadgeSize, bool) {
	fields := strings.Split(text, "_")
	if len(fields) != 4 && len(fields) != 5 || fields[0] == "" {
		return mosaic.Badges{}, 0, false
	}
	var size mosaic.BadgeSize
	found := false
	for _, preset := range badgeSizes {
		if preset.letter == fields[0][0] {
			size, found = preset.size, true
		}
	}
	if !found {
		return mosaic.Badges{}, 0, false
	}
	b := mosaic.Badges{Critics: -1, Audience: -1}
	if star := fields[0][1:]; star != "x" {
		star, b.IMDb = strings.CutSuffix(star, "i")
		tenths, err := strconv.Atoi(star)
		if err != nil || tenths < 1 || tenths > 100 || strconv.Itoa(tenths) != star {
			return mosaic.Badges{}, 0, false
		}
		b.Star = float64(tenths) / 10
	}
	for i, score := range []*int{&b.Critics, &b.Audience} {
		if fields[i+1] == "x" {
			continue
		}
		value, err := strconv.Atoi(fields[i+1])
		if err != nil || value < 0 || value > 100 || strconv.Itoa(value) != fields[i+1] {
			return mosaic.Badges{}, 0, false
		}
		*score = value
	}
	status, err := strconv.Atoi(fields[3])
	if err != nil || status < int(mosaic.NoStatus) || status > int(mosaic.NewSeason) || len(fields[3]) != 1 {
		return mosaic.Badges{}, 0, false
	}
	b.Status = mosaic.Status(status)
	if len(fields) == 5 && !readQuality(fields[4], &b) {
		return mosaic.Badges{}, 0, false
	}
	return b, size, !b.Empty()
}

// badgeMark signs what an item's image of tag shows, for purpose.
func (h *Handler) badgeMark(purpose string, id accounts.ID, tag, badges string) string {
	return h.Playback.Signer().Mark(purpose, id.String()+"\x00"+tag+"\x00"+badges)[:badgeMarkLength]
}

// badgedTag is the tag of an item's image of tag with badges over it.
func (h *Handler) badgedTag(purpose string, id accounts.ID, tag, badges string) string {
	return tag + "-" + badges + "-" + h.badgeMark(purpose, id, tag, badges)
}

// badgedRequest reads a tag of badgedTag: the image's own tag, what the
// badges show, and whether it is a preview's. ok is false for any other
// tag, which is then the image's own.
func (h *Handler) badgedRequest(id accounts.ID, tag string) (own string, badges string, preview, ok bool) {
	own, rest, found := strings.Cut(tag, "-")
	if !found || h.Playback == nil {
		return tag, "", false, false
	}
	badges, mark, found := strings.Cut(rest, "-")
	if !found || len(mark) != badgeMarkLength {
		return tag, "", false, false
	}
	switch {
	case hmac.Equal([]byte(mark), []byte(h.badgeMark(posterBadgesPurpose, id, own, badges))):
	case hmac.Equal([]byte(mark), []byte(h.badgeMark(posterPreviewPurpose, id, own, badges))):
		preview = true
	default:
		return tag, "", false, false
	}
	return own, badges, preview, true
}

// posterBadges returns what the badges of the movies and series among
// items show to user, as tags carry it (see encodeBadges), by item, while
// the settings draw them; nil otherwise.
func (h *Handler) posterBadges(ctx context.Context, user accounts.User, items []library.Item) map[accounts.ID]string {
	settings := h.Accounts.Settings()
	if !settings.PosterBadges {
		return nil
	}
	return h.badgesOf(ctx, user, items, settingsLook(settings))
}

// badgesOf returns what the badges of the movies and series among items
// show to user in look, by item, those with nothing to show left out.
// Artwork an administrator uploaded shows none.
func (h *Handler) badgesOf(ctx context.Context, user accounts.User, items []library.Item, look PosterLook) map[accounts.ID]string {
	if h.Playback == nil {
		return nil
	}
	var titles []library.Item
	for _, item := range items {
		if (item.Kind == library.KindMovie || item.Kind == library.KindSeries) && item.Images.Primary != "" {
			titles = append(titles, item)
		}
	}
	if len(titles) == 0 {
		return nil
	}
	titles = h.Library.Overridden(titles...)
	titles = slices.DeleteFunc(titles, func(item library.Item) bool {
		_, _, uploaded := library.Uploaded(item.Images.Primary)
		return uploaded
	})
	statuses, err := h.Library.ReleaseStatuses(ctx, titles)
	if err != nil && ctx.Err() == nil {
		h.Logger.Debug("New episodes could not be read for posters", "error", err)
	}
	quality := h.qualityOf(ctx, user, titles, look.Quality)
	audience := h.Accounts.Settings().CriticRatingShows == "audience"
	result := map[accounts.ID]string{}
	for _, item := range titles {
		rating := h.posterRating(item, audience)
		b := mosaic.Badges{Critics: -1, Audience: -1}
		if rating.CommunityRating != nil {
			b.Star = math.Round(*rating.CommunityRating*10) / 10
			b.IMDb = rating.imdb
		}
		if rating.CriticsScore != nil {
			b.Critics = int(math.Round(min(100, max(0, *rating.CriticsScore))))
		}
		if rating.AudienceScore != nil {
			b.Audience = int(math.Round(min(100, max(0, *rating.AudienceScore))))
		}
		switch statuses[item.ID] {
		case library.NewEpisode:
			b.Status = mosaic.NewEpisode
		case library.NewSeason:
			b.Status = mosaic.NewSeason
		}
		if b.Star > 10 {
			b.Star = 10
		}
		field := ""
		if shown, ok := quality[item.ID]; ok {
			field = qualityField(shown, look)
		}
		if !b.Empty() || field != "" {
			result[item.ID] = encodeBadges(look.Size, b, field)
		}
	}
	return result
}

// qualityOf returns what the quality badges of kinds show over the
// posters of the movies among titles, for user, by movie, those with
// nothing to show left out; nil without kinds. It reads only what is
// known: the versions listed before, stale lists included, asking no
// addon (see library.Service.KnownVersions), and their analyses, making
// none. Of the versions the user is offered (see offered), only those
// analyzed count, and only as the user gets them: a version taller than
// their quality group, or above their maximum quality, plays converted,
// and counts for nothing; a user who has their sound converted gets no
// sound badge. Each movie shows the badges of its best version (see
// shownQuality.better), never what several versions show together. The
// page's versions are read at once (see library.Service.ListingAhead),
// the state of each IPTV source once (see iptv.CheckOnce).
func (h *Handler) qualityOf(ctx context.Context, user accounts.User, titles []library.Item, kinds []string) map[accounts.ID]shownQuality {
	if len(kinds) == 0 {
		return nil
	}
	movies := slices.DeleteFunc(slices.Clone(titles), func(item library.Item) bool { return item.Kind != library.KindMovie })
	if len(movies) == 0 {
		return nil
	}
	ctx = h.Library.ListingAhead(iptv.CheckOnce(ctx), user, movies)
	known := make([][]library.Version, len(movies))
	var ids []accounts.ID
	for i, movie := range movies {
		versions, err := h.Library.KnownVersions(ctx, user, movie.ID)
		if err != nil {
			continue
		}
		known[i] = versions
		for _, version := range versions {
			ids = append(ids, version.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	ctx = h.Playback.AnalyzedAhead(ctx, ids)
	result := map[accounts.ID]shownQuality{}
	for i, movie := range movies {
		best := noQuality
		for _, version := range h.offered(ctx, user, movie, known[i]) {
			analysis, ok := h.Playback.Analyzed(ctx, version.ID)
			if !ok || !user.FitsGroup(videoHeight(analysis)) || overUserLimit(int64(user.MaxBitrate), analysis.Bitrate) {
				continue
			}
			if shown := shownOf(library.AnalysisQuality(analysis), kinds, !user.ConvertSound); shown.better(best) {
				best = shown
			}
		}
		if best != noQuality {
			result[movie.ID] = best
		}
	}
	return result
}

// badgedPrimary is the tag of item's Primary image with the badges user
// is shown over it, as their listings give it (see setImages), empty when
// it shows none: DLNA devices, which ask for a poster by its item alone,
// get it so.
func (h *Handler) badgedPrimary(ctx context.Context, user accounts.User, item library.Item) string {
	shown, ok := h.posterBadges(ctx, user, []library.Item{item})[item.ID]
	if !ok {
		return ""
	}
	dto := BaseItemDto{ImageTags: map[string]string{}}
	h.setImages(&dto, item, map[accounts.ID]string{item.ID: shown})
	return dto.ImageTags["Primary"]
}

// badgedQuality is the JPEG quality posters with badges are drawn at.
const badgedQuality = 88

// badgedKey is the key the image at url with badges over it, as tags carry
// them, is kept by (see pictureKey).
func badgedKey(url, badges string) string {
	return pictureKey(url) + "\x00badges=" + badges
}

// badged returns the image at url, original, with badges over it, at
// width when it is not 0, made once and kept (see imageCache); the
// original when it cannot be drawn.
func (h *Handler) badged(ctx context.Context, url string, original artwork, badges string, width int) artwork {
	b, size, ok := decodeBadges(badges)
	if !ok || !resizable(original.contentType) {
		return original
	}
	key := badgedKey(url, badges)
	if width > 0 {
		key = resizedKey(key, width, badgedQuality)
	}
	image, err := h.images.fetch(ctx, key, func(context.Context) (artwork, error) {
		h.images.resizes <- struct{}{}
		defer func() { <-h.images.resizes }()
		return h.drawBadges(original, b, size, width)
	})
	if err != nil {
		if ctx.Err() == nil {
			h.Logger.Debug("Badges could not be drawn", "error", err)
		}
		return original
	}
	return image
}

// drawBadges draws badges over an image, first scaled down to width when
// it is not 0: as a PNG when it was one, else as a JPEG. An image that
// may not be decoded gets none (see decodePicture).
func (h *Handler) drawBadges(original artwork, b mosaic.Badges, size mosaic.BadgeSize, width int) (artwork, error) {
	source, format, err := h.decodePicture(original.body, func(p pictureCost) int64 {
		if width > 0 && int64(width) < p.width {
			return p.resized(width)
		}
		return p.redrawn()
	})
	if err != nil {
		return artwork{}, err
	}
	bounds := source.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return artwork{}, fmt.Errorf("empty image")
	}
	var canvas *image.RGBA
	if width > 0 && width < bounds.Dx() {
		height := max(1, int(math.Round(float64(bounds.Dy())*float64(width)/float64(bounds.Dx()))))
		canvas = image.NewRGBA(image.Rect(0, 0, width, height))
		xdraw.BiLinear.Scale(canvas, canvas.Bounds(), source, bounds, xdraw.Src, nil)
	} else {
		canvas = image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		xdraw.Draw(canvas, canvas.Bounds(), source, bounds.Min, xdraw.Src)
	}
	mosaic.DrawBadges(canvas, b, size)
	var out bytes.Buffer
	if format == "png" {
		if err := png.Encode(&out, canvas); err != nil {
			return artwork{}, err
		}
		return artwork{body: out.Bytes(), contentType: "image/png"}, nil
	}
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: badgedQuality}); err != nil {
		return artwork{}, err
	}
	return artwork{body: out.Bytes(), contentType: "image/jpeg"}, nil
}

// PosterPreview is a title whose poster the admin app shows with and
// without badges: its Primary image's own tag, and the tag of a preview
// with badges, the same when it has none to show.
type PosterPreview struct {
	ID        accounts.ID
	Name      string
	Tag       string
	BadgedTag string
}

// posterPreviewTitles bounds the titles a preview looks for badges on,
// the first its libraries' kept pages list: the quality badges read each
// movie's known versions.
const posterPreviewTitles = 200

// PosterPreviews returns up to count movies and series of user's
// libraries, as the catalog pages Polyfin keeps list them, asking no
// addon, with the tags of their posters without badges and with badges
// in look, whether the settings draw them or not: those with quality
// badges to show first, then those with other badges. The user's view is
// built once for them all, as a Jellyfin request builds it.
func (h *Handler) PosterPreviews(ctx context.Context, user accounts.User, look PosterLook, count int) ([]PosterPreview, error) {
	ctx = library.PerRequest(ctx)
	pages, err := h.Library.KnownPages(ctx, user, 50)
	if err != nil {
		return nil, err
	}
	var titles []library.Item
	seen := map[accounts.ID]bool{}
	for _, page := range pages {
		for _, item := range page.Items {
			if (item.Kind == library.KindMovie || item.Kind == library.KindSeries) && !seen[item.ID] {
				seen[item.ID] = true
				titles = append(titles, item)
			}
		}
	}
	titles = h.Library.Overridden(titles...)
	titles = slices.DeleteFunc(titles, func(item library.Item) bool { return item.Images.Primary == "" })
	titles = titles[:min(posterPreviewTitles, len(titles))]
	badges := h.badgesOf(ctx, user, titles, look)
	shows := func(item library.Item) int {
		shown, ok := badges[item.ID]
		switch {
		case !ok:
			return 0
		case strings.Count(shown, "_") == 4:
			return 2
		}
		return 1
	}
	slices.SortStableFunc(titles, func(a, b library.Item) int { return shows(b) - shows(a) })
	result := []PosterPreview{}
	for _, item := range titles[:min(count, len(titles))] {
		tag := library.ImageTag(item.Images.Primary)
		preview := PosterPreview{ID: item.ID, Name: item.Name, Tag: tag, BadgedTag: tag}
		if shown, ok := badges[item.ID]; ok {
			preview.BadgedTag = h.badgedTag(posterPreviewPurpose, item.ID, tag, shown)
		}
		result = append(result, preview)
	}
	return result, nil
}
