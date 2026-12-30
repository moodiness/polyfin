package jellyfin

import (
	"maps"
	"net/http"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
	"github.com/moodiness/polyfin/internal/library"
)

// dtoOptions are the options of a listing's items that Jellyfin 12.4 reads
// into its DtoOptions (Jellyfin.Api/Extensions/DtoExtensions.cs,
// AddAdditionalDtoOptions): images unless enableImages is false, of the
// types enableImageTypes names, every type when it names none, at most
// imageTypeLimit of each; the user's data unless enableUserData is false.
// DtoService gives an image type's tags only within the limit DtoOptions
// gives it (Emby.Server.Implementations/Dto/DtoService.cs, GetImageLimit),
// for the item's own images and those it takes from its series, season or
// parent. Next Up and Upcoming read them.
type dtoOptions struct {
	images, userData bool
	// types are the image types given, lower case; nil gives every type.
	types map[string]bool
	// limit bounds the images of a type, -1 none.
	limit    int
	watching watchingDates
}

func defaultDTOOptions() dtoOptions {
	return dtoOptions{images: true, userData: true, limit: -1}
}

// dtoOptionsOf reads the item options of r (see dtoOptions); b collects
// the values that are not valid.
func dtoOptionsOf(r *http.Request, b bindErrors) dtoOptions {
	o := defaultDTOOptions()
	if value, set := b.bool(r, "enableImages"); set {
		o.images = value
	}
	if value, set := b.bool(r, "enableUserData"); set {
		o.userData = value
	}
	if value, set := b.int32(r, "imageTypeLimit"); set {
		o.limit = max(value, 0)
	}
	for _, name := range listQuery(r, "enableImageTypes") {
		if o.types == nil {
			o.types = map[string]bool{}
		}
		o.types[strings.ToLower(name)] = true
	}
	return o
}

// allows is how many images of imageType the options give: -1 for no
// bound.
func (o dtoOptions) allows(imageType string) int {
	switch {
	case !o.images, o.types != nil && !o.types[strings.ToLower(imageType)]:
		return 0
	}
	return o.limit
}

// apply leaves out of dtos what the options leave out.
func (o dtoOptions) apply(dtos []BaseItemDto) {
	if o.images && o.userData && o.types == nil && o.limit < 0 {
		return
	}
	cut := func(tags []string, imageType string) []string {
		if n := o.allows(imageType); n >= 0 && len(tags) > n {
			return tags[:n:n]
		}
		return tags
	}
	for i := range dtos {
		d := &dtos[i]
		if !o.userData {
			d.UserData = UserItemData{}
		}
		if d.ImageTags != nil {
			d.ImageTags = maps.Clone(d.ImageTags)
			maps.DeleteFunc(d.ImageTags, func(imageType, _ string) bool { return o.allows(imageType) == 0 })
		}
		if d.ImageBlurHashes != nil {
			d.ImageBlurHashes = maps.Clone(d.ImageBlurHashes)
			maps.DeleteFunc(d.ImageBlurHashes, func(imageType string, _ map[string]string) bool { return o.allows(imageType) == 0 })
		}
		d.BackdropImageTags = cut(d.BackdropImageTags, "Backdrop")
		if d.ParentBackdropImageTags = cut(d.ParentBackdropImageTags, "Backdrop"); len(d.ParentBackdropImageTags) == 0 {
			d.ParentBackdropImageTags, d.ParentBackdropItemId = nil, ""
		}
		if o.allows("Primary") == 0 {
			d.SeriesPrimaryImageTag, d.ParentPrimaryImageTag, d.ParentPrimaryImageItemId = "", "", ""
		}
	}
}

// writeListed answers items as a page whose TotalRecordCount is total,
// with the item options of the request (see dtoOptions).
func (h *Handler) writeListed(w http.ResponseWriter, r *http.Request, user accounts.User, items []library.Item, start, total int, options dtoOptions) {
	dtos, err := h.dtos(r, user, items, requestedFields(r), nil)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	options.apply(dtos)
	if options.userData && len(options.watching) > 0 {
		// Apps can sort the combined response by LastPlayedDate. The
		// web player still needs the two independent lists and the real
		// user data for the episode on its full Next Up page.
		web := webApp(r)
		for i := range dtos {
			if date := options.watching[items[i].ID]; date != nil {
				if web {
					dtos[i].PolyfinPreviousPlayDate = date
				} else {
					dtos[i].UserData.LastPlayedDate = date
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, QueryResult{Items: dtos, TotalRecordCount: total, StartIndex: start})
}
