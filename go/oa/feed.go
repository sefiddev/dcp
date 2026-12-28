package oa

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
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
	mu    sync.Mutex
	seq   int64
	byID  map[string]feedItem
	epoch string // this feed's life: a cursor from an earlier life is reset, never read as this one's
}

func (f *MemoryFeed) cur(seq int64) string {
	if f.epoch == "" {
		var b [6]byte
		_, _ = rand.Read(b[:])
		f.epoch = hex.EncodeToString(b[:])
	}
	return f.epoch + "." + strconv.FormatInt(seq, 10)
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
	return f.cur(f.seq)
}

// Cursor is the newest cursor.
func (f *MemoryFeed) Cursor() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cur(f.seq)
}

// Changes gives the changes after cursor, oldest first. An empty cursor starts from the beginning.
func (f *MemoryFeed) Changes(_ context.Context, cursor string, limit int) (ChangesPage, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	f.mu.Lock()
	f.cur(0) // the epoch exists before a cursor is compared with it
	var after int64
	if cursor != "" {
		ep, n, ok := strings.Cut(cursor, ".")
		v, err := strconv.ParseInt(n, 10, 64)
		if !ok || ep != f.epoch || err != nil || v < 0 || v > f.seq {
			f.mu.Unlock()
			return ChangesPage{Changes: []Change{}, Cursor: "", More: true, Reset: true}, nil
		}
		after = v
	}
	items := make([]feedItem, 0)
	for _, it := range f.byID {
		if it.seq > after {
			items = append(items, it)
		}
	}
	epoch := f.epoch
	f.mu.Unlock()
	cur := func(seq int64) string { return epoch + "." + strconv.FormatInt(seq, 10) }
	sort.Slice(items, func(i, j int) bool { return items[i].seq < items[j].seq })
	page := ChangesPage{Changes: []Change{}, Cursor: cur(after)}
	if len(items) > limit {
		items, page.More = items[:limit], true
	}
	for _, it := range items {
		page.Changes = append(page.Changes, it.Change)
		page.Cursor = cur(it.seq)
	}
	return page, nil
}
