package oa

import (
	"context"
	"sort"
	"strconv"
	"sync"
)

// Feed is a business's change feed (spec §8.1).
type Feed interface {
	Changes(ctx context.Context, cursor string, limit int) (ChangesPage, error)
}

// MemoryFeed is a coalescing in-process feed: each id keeps only its newest change, and the cursor is a sequence
// number. A business with a database keeps the same three columns (id, version, seq) in a table with an index on
// seq; that is the whole design.
type MemoryFeed struct {
	mu   sync.Mutex
	seq  int64
	byID map[string]feedItem
}

type feedItem struct {
	Change
	seq int64
}

// Put records a change; an id changed many times appears once with its newest version.
func (f *MemoryFeed) Put(id, version, op string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.byID == nil {
		f.byID = map[string]feedItem{}
	}
	f.seq++
	f.byID[id] = feedItem{Change{ID: id, Version: version, Op: op}, f.seq}
	return strconv.FormatInt(f.seq, 10)
}

// Cursor is the newest cursor.
func (f *MemoryFeed) Cursor() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strconv.FormatInt(f.seq, 10)
}

// Changes gives the changes after cursor, oldest first. An empty cursor starts from the beginning.
func (f *MemoryFeed) Changes(_ context.Context, cursor string, limit int) (ChangesPage, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	after, _ := strconv.ParseInt(cursor, 10, 64)
	f.mu.Lock()
	items := make([]feedItem, 0)
	for _, it := range f.byID {
		if it.seq > after {
			items = append(items, it)
		}
	}
	f.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].seq < items[j].seq })
	page := ChangesPage{Changes: []Change{}, Cursor: strconv.FormatInt(after, 10)}
	if len(items) > limit {
		items, page.More = items[:limit], true
	}
	for _, it := range items {
		page.Changes = append(page.Changes, it.Change)
		page.Cursor = strconv.FormatInt(it.seq, 10)
	}
	return page, nil
}
