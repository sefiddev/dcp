package oa

import (
	"testing"
	"time"
)

// bugs 1476, 1477, 1482, 1489: a document that cannot be the current one is refused
func TestCheckFresh(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	c := &Client{Now: func() time.Time { return now }}
	doc := func(issued string) *Document {
		return &Document{Issued: issued, Keys: Keys{Sign: []Key{{KID: "a"}}, KEM: []Key{{KID: "k1"}, {KID: "k2"}}}}
	}
	if err := c.checkFresh("u", doc("2026-12-21T11:00:00Z")); err != nil {
		t.Fatal(err)
	}
	if c.checkFresh("u", doc("2026-12-20T11:00:00Z")) == nil {
		t.Fatal("an older document was taken back")
	}
	if c.checkFresh("v", doc("2026-12-21T13:00:00Z")) == nil {
		t.Fatal("issued an hour ahead")
	}
	if c.checkFresh("v", doc("1405-09-30")) == nil {
		t.Fatal("not RFC 3339")
	}
	old := doc("2026-10-01T00:00:00Z")
	old.Rotation = &Rotation{}
	if c.checkFresh("w", old) == nil {
		t.Fatal("a rotation months old")
	}
	dup := doc("2026-12-21T11:00:00Z")
	dup.Keys.KEM = []Key{{KID: "k"}, {KID: "k"}}
	if c.checkFresh("x", dup) == nil {
		t.Fatal("a key id twice")
	}
}
