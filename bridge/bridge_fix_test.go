package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

// A stored checkout must not change when a copy of it is refilled (MemorySessions copies shallowly).
func TestCopyCartDoesNotRewriteStoredLines(t *testing.T) {
	ctx := context.Background()
	s := &MemorySessions{}
	stored := &Checkout{ID: "c1", Created: time.Now(), Lines: []Line{{ID: "a"}, {ID: "b"}}}
	if err := s.Put(ctx, stored); err != nil {
		t.Fatal(err)
	}
	c, ok := s.Get(ctx, "c1")
	if !ok {
		t.Fatal("checkout missing")
	}
	if err := copyCart(c, json.RawMessage(`{"lines":[{"lineId":"x","quantity":1}]}`)); err != nil {
		t.Fatal(err)
	}
	back, _ := s.Get(ctx, "c1")
	if len(back.Lines) != 2 || back.Lines[0].ID != "a" || back.Lines[1].ID != "b" {
		t.Fatalf("stored lines were rewritten: %+v", back.Lines)
	}
}

// Persian and Arabic digits typed on the Persian page are the same phone as ASCII digits.
func TestContactArgsPersianDigits(t *testing.T) {
	got := contactArgs("۰۹۱۲۳۴۵۶۷۸۹")
	if got == nil || got["phone"] != "09123456789" {
		t.Fatalf("persian digits rejected or not converted: %v", got)
	}
	if contactKey("۰۹۱۲۳۴۵۶۷۸۹") != contactKey("09123456789") {
		t.Fatalf("persian and ascii digits give different code-limit keys")
	}
}

// Checkouts a day old are dropped on the next Put, so the map does not grow without bound.
func TestMemorySessionsEvictsOldCheckouts(t *testing.T) {
	ctx := context.Background()
	s := &MemorySessions{}
	_ = s.Put(ctx, &Checkout{ID: "old", Created: time.Now().Add(-25 * time.Hour)})
	_ = s.Put(ctx, &Checkout{ID: "new", Created: time.Now()})
	if len(s.m) != 1 {
		t.Fatalf("want 1 checkout kept, have %d", len(s.m))
	}
	if _, ok := s.m["new"]; !ok {
		t.Fatal("the new checkout was evicted")
	}
}

// A line with no quantity is refused before the buyer's cart is cleared. The bridge has no store here, so any
// call to the store would panic: the test passes only if the check comes first.
func TestFillChecksLinesBeforeClearingCart(t *testing.T) {
	b := &Bridge{}
	c := &Checkout{ID: "c2"}
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("the store was called before the lines were checked: %v", r)
			}
		}()
		err = b.fill(context.Background(), c, []Want{{ProductID: "b1", Quantity: 0}})
	}()
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrInvalid, have %v", err)
	}
}

// After MaxVerifies checks on one checkout, a further check is refused without asking the store again.
func TestVerifyStopsAfterMaxVerifies(t *testing.T) {
	b := &Bridge{Sessions: &MemorySessions{}}
	c := &Checkout{ID: "c3", Contact: "buyer@example.com", Tries: MaxVerifies, Created: time.Now()}
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("the store was asked after the limit: %v", r)
			}
		}()
		err = b.Verify(context.Background(), c, "1234")
	}()
	if !errors.Is(err, ErrCodeGone) {
		t.Fatalf("want ErrCodeGone, have %v", err)
	}
}

// bug 4138: two changes to one checkout run one after the other in this process
func TestLockCheckoutSerializes(t *testing.T) {
	b := &Bridge{}
	var inside, most int32
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer b.lockCheckout("same")()
			mu.Lock()
			inside++
			if inside > most {
				most = inside
			}
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			inside--
			mu.Unlock()
		}()
	}
	wg.Wait()
	if most != 1 {
		t.Fatalf("%d changes to one checkout at once", most)
	}
}
