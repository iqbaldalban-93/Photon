package library

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"
)

type QuerySpec struct {
	Filter   string
	AlbumKey string
	Query    string
	Sort     string
	Seed     int64
	Offset   int
	Limit    int
}

type QueryResult struct {
	Items []*Item `json:"items"`
	Total int     `json:"total"`
}

func (ix *Index) Query(spec QuerySpec) QueryResult {
	if days := recentDays(spec.Filter); days > 0 {
		return ix.queryRecent(spec, days)
	}
	cacheKey := fmt.Sprintf("%s\x00%s\x00%s\x00%s", spec.Filter, spec.AlbumKey, spec.Sort, strings.ToLower(spec.Query))
	if spec.Sort == "random" {
		cacheKey += fmt.Sprintf("\x00%d", spec.Seed)
	}
	if spec.Filter == "watched" || spec.Filter == "unwatched" {
		ix.mu.RLock()
		cacheKey += fmt.Sprintf("\x00%d\x00%s", ix.watchedGen, ix.watched.Account())
		ix.mu.RUnlock()
	}

	ix.mu.RLock()
	if ix.queryCache != nil {
		if res, ok := ix.queryCache[cacheKey]; ok {
			defer ix.mu.RUnlock()
			return ix.page(res, spec.Offset, spec.Limit)
		}
	}
	ix.mu.RUnlock()

	ix.mu.Lock()
	defer ix.mu.Unlock()
	if ix.queryCache != nil {
		if res, ok := ix.queryCache[cacheKey]; ok {
			return ix.page(res, spec.Offset, spec.Limit)
		}
	}

	q := strings.ToLower(spec.Query)
	matched := make([]*Item, 0, len(ix.items))
	for _, it := range ix.items {
		if !ix.matches(it, spec) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(it.FileName), q) {
			continue
		}
		matched = append(matched, it)
	}
	matched = collapseByIdentity(matched)
	sortByKey(matched)

	switch spec.Sort {
	case "old":
		sort.SliceStable(matched, func(i, j int) bool {
			return matched[i].TimestampUTCMS < matched[j].TimestampUTCMS
		})
	case "name":
		sort.SliceStable(matched, func(i, j int) bool {
			return strings.ToLower(matched[i].FileName) < strings.ToLower(matched[j].FileName)
		})
	case "size":
		sort.SliceStable(matched, func(i, j int) bool {
			return matched[i].SizeBytes > matched[j].SizeBytes
		})
	case "dur":
		sort.SliceStable(matched, func(i, j int) bool {
			return matched[i].DurationMS > matched[j].DurationMS
		})
	case "random":
		shuffleItems(matched, spec.Seed)
	default:
		sort.Slice(matched, func(i, j int) bool {
			if matched[i].TimestampUTCMS != matched[j].TimestampUTCMS {
				return matched[i].TimestampUTCMS > matched[j].TimestampUTCMS
			}
			return matched[i].MediaKey < matched[j].MediaKey
		})
	}

	res := QueryResult{Items: matched, Total: len(matched)}
	ix.cacheQuery(cacheKey, res)
	return ix.page(res, spec.Offset, spec.Limit)
}

// sortByKey gives a fixed starting order (map order is random), so the stable
// sorts below keep equal items in the same place from one page to the next.
func sortByKey(items []*Item) {
	sort.Slice(items, func(i, j int) bool { return items[i].MediaKey < items[j].MediaKey })
}

// shuffleItems orders items pseudo-randomly but deterministically for a given
// seed, so paged requests (offset/limit) that share a seed see one stable order.
func shuffleItems(items []*Item, seed int64) {
	type keyed struct {
		it *Item
		k  uint64
	}
	ks := make([]keyed, len(items))
	for i, it := range items {
		h := fnv.New64a()
		h.Write([]byte(it.MediaKey))
		x := h.Sum64() ^ uint64(seed)
		x ^= x >> 33
		x *= 0xff51afd7ed558ccd
		x ^= x >> 33
		x *= 0xc4ceb9fe1a85ec53
		x ^= x >> 33
		ks[i] = keyed{it, x}
	}
	sort.Slice(ks, func(i, j int) bool {
		if ks[i].k != ks[j].k {
			return ks[i].k < ks[j].k
		}
		return ks[i].it.MediaKey < ks[j].it.MediaKey
	})
	for i := range ks {
		items[i] = ks[i].it
	}
}

func (ix *Index) page(res QueryResult, offset, limit int) QueryResult {
	total := res.Total
	if offset > total {
		offset = total
	}
	end := total
	if limit > 0 && offset+limit < total {
		end = offset + limit
	}
	page := make([]*Item, 0, end-offset)
	for _, it := range res.Items[offset:end] {
		cp := *it
		cp.Watched = ix.isWatched(it)
		page = append(page, &cp)
	}
	return QueryResult{Items: page, Total: total}
}

func (ix *Index) matches(it *Item, spec QuerySpec) bool {
	switch spec.Filter {
	case "video":
		return it.Type == "video" && it.TrashTimestamp == 0
	case "photo":
		return it.Type != "video" && it.TrashTimestamp == 0
	case "favorite":
		return it.IsFavorite && it.TrashTimestamp == 0
	case "archived":
		return it.IsArchived && it.TrashTimestamp == 0
	case "trash":
		return it.TrashTimestamp > 0
	case "video_album":
		return isLibraryVideo(it) && ix.inAlbum(it)
	case "video_noalbum":
		return isLibraryVideo(it) && !ix.inAlbum(it)
	case "watched":
		return isLibraryVideo(it) && ix.isWatched(it)
	case "unwatched":
		return isLibraryVideo(it) && !ix.isWatched(it)
	case "album":
		if spec.AlbumKey == "" {
			return false
		}
		if it.TrashTimestamp > 0 {
			return false
		}
		for _, id := range it.CollectionIDs {
			if id == spec.AlbumKey {
				return true
			}
		}
		return false
	default:
		return !it.IsArchived && it.TrashTimestamp == 0
	}
}

// inAlbum ignores CollectionIDs that are not real albums (Google adds others). Caller holds ix.mu.
func (ix *Index) inAlbum(it *Item) bool {
	for _, id := range it.CollectionIDs {
		if _, ok := ix.albums[id]; ok {
			return true
		}
	}
	return false
}

var RecentWindows = []int{7, 14, 30}

func recentDays(filter string) int {
	for _, d := range RecentWindows {
		if filter == fmt.Sprintf("recent%d", d) {
			return d
		}
	}
	return 0
}

func (ix *Index) uploadedSince(days int) map[string]int64 {
	ix.mu.RLock()
	fn := ix.uploadTimes
	ix.mu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix())
}

func (ix *Index) queryRecent(spec QuerySpec, days int) QueryResult {
	up := ix.uploadedSince(days)
	q := strings.ToLower(spec.Query)

	ix.mu.RLock()
	defer ix.mu.RUnlock()
	matched := make([]*Item, 0, len(up))
	for key := range up {
		it := ix.items[key]
		if it == nil || it.TrashTimestamp > 0 {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(it.FileName), q) {
			continue
		}
		matched = append(matched, it)
	}
	matched = collapseByIdentity(matched)
	sortByKey(matched)

	at := func(it *Item) int64 { return up[it.MediaKey] }
	switch spec.Sort {
	case "old":
		sort.Slice(matched, func(i, j int) bool {
			if at(matched[i]) != at(matched[j]) {
				return at(matched[i]) < at(matched[j])
			}
			return matched[i].MediaKey < matched[j].MediaKey
		})
	case "name":
		sort.SliceStable(matched, func(i, j int) bool {
			return strings.ToLower(matched[i].FileName) < strings.ToLower(matched[j].FileName)
		})
	case "size":
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].SizeBytes > matched[j].SizeBytes })
	case "dur":
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].DurationMS > matched[j].DurationMS })
	case "random":
		shuffleItems(matched, spec.Seed)
	default:
		sort.Slice(matched, func(i, j int) bool {
			if at(matched[i]) != at(matched[j]) {
				return at(matched[i]) > at(matched[j])
			}
			return matched[i].MediaKey < matched[j].MediaKey
		})
	}

	total := len(matched)
	offset := spec.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := total
	if spec.Limit > 0 && offset+spec.Limit < total {
		end = offset + spec.Limit
	}
	page := make([]*Item, 0, end-offset)
	for _, it := range matched[offset:end] {
		cp := *it
		cp.Watched = ix.isWatched(it)
		cp.UploadedAt = at(it)
		page = append(page, &cp)
	}
	return QueryResult{Items: page, Total: total}
}

func (ix *Index) recentCounts() map[string]int {
	ix.mu.RLock()
	if ix.recentCache != nil && ix.recentAt == ix.version && time.Since(ix.recentTime) < 15*time.Second {
		c := ix.recentCache
		ix.mu.RUnlock()
		return c
	}
	ix.mu.RUnlock()

	maxDays := RecentWindows[len(RecentWindows)-1]
	up := ix.uploadedSince(maxDays)
	now := time.Now()

	ix.mu.Lock()
	defer ix.mu.Unlock()
	c := map[string]int{}
	seen := map[string]map[string]struct{}{}
	for _, d := range RecentWindows {
		name := fmt.Sprintf("recent%d", d)
		c[name] = 0
		seen[name] = map[string]struct{}{}
	}
	for key, ts := range up {
		it := ix.items[key]
		if it == nil || it.TrashTimestamp > 0 {
			continue
		}
		age := now.Sub(time.Unix(ts, 0))
		for _, d := range RecentWindows {
			if age > time.Duration(d)*24*time.Hour {
				continue
			}
			name := fmt.Sprintf("recent%d", d)
			k := identityKey(it)
			if _, dup := seen[name][k]; dup {
				continue
			}
			seen[name][k] = struct{}{}
			c[name]++
		}
	}
	ix.recentCache, ix.recentAt, ix.recentTime = c, ix.version, now
	return c
}

func (ix *Index) Counts() map[string]int {
	base := ix.baseCounts()
	rec := ix.recentCounts()
	out := make(map[string]int, len(base)+len(rec))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range rec {
		out[k] = v
	}
	return out
}

func (ix *Index) baseCounts() map[string]int {
	ix.mu.RLock()
	acct := ix.watched.Account()
	if ix.countsCache != nil && ix.countsAt == ix.version && ix.countsWG == ix.watchedGen && ix.countsAcct == acct {
		c := ix.countsCache
		ix.mu.RUnlock()
		return c
	}
	ix.mu.RUnlock()

	ix.mu.Lock()
	defer ix.mu.Unlock()
	acct = ix.watched.Account()
	if ix.countsCache != nil && ix.countsAt == ix.version && ix.countsWG == ix.watchedGen && ix.countsAcct == acct {
		return ix.countsCache
	}
	c := map[string]int{"all": 0, "video": 0, "photo": 0, "favorite": 0, "archived": 0, "trash": 0, "watched": 0, "unwatched": 0, "video_album": 0, "video_noalbum": 0}
	seen := map[string]map[string]struct{}{}
	count := func(cat string, it *Item) {
		m := seen[cat]
		if m == nil {
			m = map[string]struct{}{}
			seen[cat] = m
		}
		k := identityKey(it)
		if _, dup := m[k]; dup {
			return
		}
		m[k] = struct{}{}
		c[cat]++
	}
	for _, it := range ix.items {
		if it.TrashTimestamp == 0 {
			count("all", it)
			if it.Type == "video" {
				count("video", it)
			} else {
				count("photo", it)
			}
			if it.IsFavorite {
				count("favorite", it)
			}
		}
		if it.IsArchived && it.TrashTimestamp == 0 {
			count("archived", it)
		}
		if it.TrashTimestamp > 0 {
			count("trash", it)
		}
		if isLibraryVideo(it) {
			if ix.inAlbum(it) {
				count("video_album", it)
			} else {
				count("video_noalbum", it)
			}
			if ix.isWatched(it) {
				count("watched", it)
			} else {
				count("unwatched", it)
			}
		}
	}
	ix.countsCache = c
	ix.countsAt = ix.version
	ix.countsWG = ix.watchedGen
	ix.countsAcct = acct
	return c
}

func (ix *Index) ListAlbums() []*Album {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	// Count like the album page does (no trash, duplicates merged), not Google's itemCount.
	seen := map[string]map[string]struct{}{}
	for _, it := range ix.items {
		if it.TrashTimestamp > 0 {
			continue
		}
		for _, id := range it.CollectionIDs {
			if _, ok := ix.albums[id]; !ok {
				continue
			}
			if seen[id] == nil {
				seen[id] = map[string]struct{}{}
			}
			seen[id][identityKey(it)] = struct{}{}
		}
	}
	out := make([]*Album, 0, len(ix.albums))
	for _, al := range ix.albums {
		cp := *al
		cp.ItemCount = int64(len(seen[al.Key]))
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ItemCount != out[j].ItemCount {
			return out[i].ItemCount > out[j].ItemCount
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func (ix *Index) Stats() map[string]any {
	ix.mu.RLock()
	if ix.statsCache != nil && ix.statsAt == ix.version {
		s := ix.statsCache
		ix.mu.RUnlock()
		return s
	}
	ix.mu.RUnlock()

	ix.mu.Lock()
	defer ix.mu.Unlock()
	if ix.statsCache != nil && ix.statsAt == ix.version {
		return ix.statsCache
	}
	var totalSize, videoSize, videoDur int64
	videos, photos := 0, 0
	seenStats := make(map[string]struct{}, len(ix.items))
	for _, it := range ix.items {
		if it.TrashTimestamp > 0 {
			continue
		}
		k := identityKey(it)
		if _, dup := seenStats[k]; dup {
			continue
		}
		seenStats[k] = struct{}{}
		totalSize += it.SizeBytes
		if it.Type == "video" {
			videos++
			videoSize += it.SizeBytes
			videoDur += it.DurationMS
		} else {
			photos++
		}
	}
	s := map[string]any{
		"totalItems": len(seenStats),
		"photos":     photos,
		"videos":     videos,
		"totalSize":  totalSize,
		"videoSize":  videoSize,
		"videoHours": float64(videoDur) / 3600000.0,
		"albums":     len(ix.albums),
	}
	ix.statsCache = s
	ix.statsAt = ix.version
	return s
}
