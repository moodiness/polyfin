package library

import (
	"context"
	"slices"
	"strings"

	"github.com/moodiness/polyfin/internal/accounts"
)

// HomeTree is the immutable directory index of a home videos scan. The
// zero parent denotes the library. It is shared by viewers, never their
// permissions or watch state. The files retain their existing title IDs.
type HomeTree struct {
	Folders  map[accounts.ID]Item
	Videos   map[accounts.ID]HomeVideo
	Children map[accounts.ID][]accounts.ID
}

type HomeVideo struct {
	Parent          accounts.ID
	StremioID       string
	Season, Episode int
}

// HomeFolderID namespaces a relative directory by its source. Mark the
// identifier so opening an unrelated item never reads a video directory.
func HomeFolderID(source accounts.ID, dir string) accounts.ID {
	id := itemID("homefolder|" + source.String() + "|" + dir)
	copy(id[:], "hvf:")
	copy(id[4:8], source[:4])
	return id
}

func IsHomeFolder(id accounts.ID) bool { return string(id[:4]) == "hvf:" }

func (t *HomeTree) folder(id, root accounts.ID) Item {
	item := t.Folders[id]
	if item.ParentID == (accounts.ID{}) {
		item.ParentID = root
	}
	return item
}

func (t *HomeTree) place(item *Item) {
	video, ok := t.Videos[item.ID]
	if !ok {
		return
	}
	if video.Parent != (accounts.ID{}) {
		item.ParentID = video.Parent
	}
	item.IndexNumber, item.ParentIndexNumber = video.Episode, video.Season
}

// homeTree resolves a folder only through the user's visible libraries.
// Like their videos, directories are unrated Other items.
func (s *Service) homeTree(ctx context.Context, v view, parent accounts.ID) (library, *HomeTree, error) {
	if s.local == nil {
		return library{}, nil, nil
	}
	nested := IsHomeFolder(parent)
	for _, l := range v.libraries {
		if l.catalog.Type != VideoType || !l.addon.addon.Local() || (!nested && l.item.ID != parent) {
			continue
		}
		if nested && string(parent[4:8]) != string(l.addon.addon.ID[:4]) {
			continue
		}
		if !v.allows(KindVideo, traits{ratingKnown: true, genresKnown: true}) {
			break
		}
		tree, err := s.local.HomeVideos(ctx, l.addon.addon.ID)
		if err != nil {
			return library{}, nil, err
		}
		if !nested || tree.Folders[parent].Kind == KindFolder {
			return l, tree, nil
		}
	}
	if nested {
		return library{}, nil, ErrNotFound
	}
	return library{}, nil, nil
}

// HomeChildren opens the Folders tab of a personal video library. A flat
// library and the recursive Videos tab keep the normal catalog path.
func (s *Service) HomeChildren(ctx context.Context, user accounts.User, parent accounts.ID, recursive bool) ([]Item, bool, error) {
	if s.local == nil {
		return nil, false, nil
	}
	v, err := s.view(ctx, user)
	if err != nil {
		return nil, true, err
	}
	l, tree, err := s.homeTree(ctx, v, parent)
	if err != nil || tree == nil || len(tree.Folders) == 0 {
		return nil, err != nil, err
	}
	if parent == l.item.ID {
		parent = accounts.ID{}
	}
	var items []Item
	var ids []string
	pending := []accounts.ID{parent}
	for len(pending) > 0 {
		dir := pending[0]
		pending = pending[1:]
		for _, id := range tree.Children[dir] {
			if file, ok := tree.Videos[id]; ok {
				ids = append(ids, file.StremioID)
			} else if recursive {
				pending = append(pending, id)
			} else {
				items = append(items, tree.folder(id, l.item.ID))
			}
		}
	}
	if len(ids) > 0 {
		metas, err := s.local.MetasAhead(ctx, l.addon.addon.ID, ids)
		if err != nil {
			return nil, true, err
		}
		var records []record
		for _, id := range ids {
			meta, ok := metas[id]
			if !ok {
				continue
			}
			item, r, err := s.titleItem(l.addon, l.catalog, meta, l.item.ID, v.country)
			if err != nil {
				return nil, true, err
			}
			if !v.allows(KindVideo, s.overriddenTraits(item.ID, traits{ratingKnown: true, genresKnown: true})) {
				continue
			}
			tree.place(&item)
			// The catalog owns the stored record even if opened through
			// a subdirectory. A move changes only the directory index.
			records = append(records, r)
			items = append(items, item)
		}
		if err := s.save(ctx, records); err != nil {
			return nil, true, err
		}
	}
	items, err = s.ratingFiltered(ctx, v, items)
	return s.overridden(items), true, err
}

// HomeVideoPlaces gives flat listings the same parent and episode
// numbers as a video's details. Keep shared catalog pages unchanged.
// Failure to read this optional index leaves the original flat listing.
func (s *Service) HomeVideoPlaces(ctx context.Context, user accounts.User, items []Item) []Item {
	var trees map[accounts.ID]*HomeTree
	var v view
	copied := false
	for i := range items {
		item := &items[i]
		if item.Kind != KindVideo || !strings.HasPrefix(item.StremioID, VideoIDPrefix) || IsHomeFolder(item.ParentID) {
			continue
		}
		if trees == nil {
			var err error
			v, err = s.view(ctx, user)
			if err != nil {
				return items
			}
			trees = map[accounts.ID]*HomeTree{}
		}
		tree, read := trees[item.ParentID]
		if !read {
			_, tree, _ = s.homeTree(ctx, v, item.ParentID)
			trees[item.ParentID] = tree
		}
		if tree == nil {
			continue
		}
		link := tree.Videos[item.ID]
		if link.Parent == (accounts.ID{}) && link.Season == 0 && link.Episode == 0 {
			continue
		}
		if !copied {
			items = slices.Clone(items)
			copied = true
		}
		tree.place(&items[i])
	}
	return items
}
