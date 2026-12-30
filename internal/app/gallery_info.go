package app

import (
	"context"
	"strings"
	"time"

	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/platform"
)

func skipCloudFile(path string) bool {
	return !archive.IsVirtualPath(path) && platform.IsCloudPlaceholder(path)
}

func mayAnimate(path string) bool {
	switch strings.ToLower(archive.InnerExt(path)) {
	case ".gif", ".png", ".apng", ".webp", ".avif", ".heic", ".heif", ".jxl":
		return true
	}
	return false
}

func (s *State) lookupAnimation(path string) (bool, bool) {
	s.pageDimsMu.RLock()
	animated, known := s.pageAnimated[platform.PathKey(path)]
	s.pageDimsMu.RUnlock()
	if !known && s.Cache != nil {
		if status, asset, _ := s.Cache.Get(path); status == cache.StateReady && asset != nil {
			return asset.IsAnimated(), !asset.IsClosed()
		}
	}
	return animated, known
}

// Look up the cache entry under the same lock used to forget its metadata.
// A late callback must not publish old dimensions after a refresh.
func (s *State) rememberCachedGalleryInfo(path string) {
	s.pageDimsMu.Lock()
	defer s.pageDimsMu.Unlock()
	status, asset, _ := s.Cache.Get(path)
	if status != cache.StateReady || asset == nil {
		return
	}
	w, h := asset.SourceDimensions()
	animated := asset.IsAnimated()
	if w > 0 && h > 0 && !asset.IsClosed() {
		s.storeGalleryInfoLocked(path, w, h, animated)
	}
}

func (s *State) storeGalleryInfoLocked(path string, w, h int, animated bool) {
	key := platform.PathKey(path)
	if s.pageDims == nil {
		s.pageDims = make(map[string][2]int)
	}
	if s.pageAnimated == nil {
		s.pageAnimated = make(map[string]bool)
	}
	dims := [2]int{w, h}
	if prev, ok := s.pageAnimated[key]; !ok || prev != animated || s.pageDims[key] != dims {
		s.pageDims[key] = dims
		s.pageAnimated[key] = animated
		s.pageDimsGen.Add(1)
	}
}

func (s *State) invalidateGalleryInfo(path string) {
	s.StopGalleryScan()
	s.Cache.Invalidate(path)
	key := platform.PathKey(path)
	s.pageDimsMu.Lock()
	delete(s.pageDims, key)
	delete(s.pageAnimated, key)
	s.pageDimsGen.Add(1)
	s.pageDimsMu.Unlock()
}

type galleryScan struct {
	cancel context.CancelFunc
	gen    uint64
	query  string
	kind   FilterKind
}

func (s *State) StopGalleryScan() {
	if s.galleryScan.cancel != nil {
		s.galleryScan.cancel()
		s.galleryScan = galleryScan{}
	}
}

// GalleryFilterStatus runs at most one sequential probe per unresolved file
// for each query. Offline files remain unknown until a refresh or explicit open.
func (s *State) GalleryFilterStatus(query string) (int, string) {
	p := s.Playlist
	p.Filter(query)
	count := len(p.filterPending)
	if scan := s.galleryScan; scan.cancel != nil && (scan.gen != p.gen || scan.query != query || scan.kind != p.filterKind) {
		s.StopGalleryScan()
	}
	if count == 0 || s.galleryScan.cancel != nil || s.Host == nil {
		return count, p.filterInvalid
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.galleryScan = galleryScan{cancel: cancel, gen: p.gen, query: query, kind: p.filterKind}
	paths := p.filterPending
	host := s.Host
	go func() {
		lastUpdate := time.Now()
		for _, path := range paths {
			if ctx.Err() != nil || !s.waitWhileBackgroundPaused(ctx) {
				return
			}
			if skipCloudFile(path) {
				continue
			}
			w, h, animated := decoder.GalleryInfo(ctx, path)
			if w > 0 && h > 0 {
				s.pageDimsMu.Lock()
				if ctx.Err() == nil {
					s.storeGalleryInfoLocked(path, w, h, animated)
				}
				s.pageDimsMu.Unlock()
			}
			if time.Since(lastUpdate) > 80*time.Millisecond && ctx.Err() == nil {
				host.Update(func() {})
				lastUpdate = time.Now()
			}
		}
		if ctx.Err() == nil {
			host.Update(func() {})
		}
	}()
	return count, p.filterInvalid
}

// ApplyBatchRename refreshes the small decode window from the new disk names.
// In-place cache renames would overwrite a later source in the same operation.
func (s *State) ApplyBatchRename(mapping map[string]string) {
	if len(mapping) == 0 {
		return
	}
	s.StopGalleryScan()
	s.openGen.Add(1)
	s.clearPendingHydration()
	s.cancelDateTakenScan()
	s.Cache.Clear()
	s.pageDimsMu.Lock()
	dims := make(map[string][2]int, len(s.pageDims))
	animated := make(map[string]bool, len(s.pageAnimated))
	for src, size := range s.pageDims {
		key := src
		if dst, ok := mapping[src]; ok {
			key = platform.PathKey(dst)
		}
		dims[key] = size
		if value, ok := s.pageAnimated[src]; ok {
			animated[key] = value
		}
	}
	s.pageDims, s.pageAnimated = dims, animated
	s.pageDimsGen.Add(1)
	s.pageDimsMu.Unlock()
	current := s.Playlist.Current()
	s.Playlist.RenamePaths(mapping)
	if s.OnFilesRenamed != nil {
		s.OnFilesRenamed(current, mapping)
	}
	if _, moved := mapping[platform.PathKey(current)]; moved {
		s.onActiveChanged()
	} else {
		s.syncPrefetch()
		s.syncWatcher()
	}
	if s.Playlist.SortMode() == SortByDateTaken {
		s.scheduleDateTakenScan()
	}
}
