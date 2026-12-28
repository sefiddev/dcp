package oa

import (
	"context"
	"testing"
)

// bugs 1762, 1763, 1765: a cursor this feed cannot continue is reset, never answered with empty pages forever
func TestFeedResetsForeignCursor(t *testing.T) {
	f := &MemoryFeed{}
	f.Put("product:1", "v1", "upsert")
	cur := f.Cursor()
	for _, bad := range []string{"1", "abc", cur + "9", "zz.1"} {
		if p, _ := f.Changes(context.Background(), bad, 10); !p.Reset {
			t.Fatalf("%q not reset", bad)
		}
	}
	if p, _ := f.Changes(context.Background(), "", 10); p.Reset || len(p.Changes) != 1 || p.Cursor != cur {
		t.Fatalf("%+v", p)
	}
	restarted := &MemoryFeed{}
	restarted.Put("product:2", "v1", "upsert")
	if p, _ := restarted.Changes(context.Background(), cur, 10); !p.Reset {
		t.Fatal("a cursor from before a restart was read as this feed's")
	}
}
