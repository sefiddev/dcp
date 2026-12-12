package oacrypto

import (
	"testing"
	"time"
)

// §4.8: today's and yesterday's keys open a ticket, older ones and other kinds do not; a reference opens only for its
// agent; a ticket past its session's expiry does not open
func TestTicketDays(t *testing.T) {
	seed := make([]byte, 64)
	seed[0] = 7
	tk := &Tickets{Seed: seed}
	now := time.Date(2026, 12, 12, 23, 59, 0, 0, time.UTC)
	st := Stored{ID: "sid", Expires: now.Add(20 * time.Hour).Unix(), Send: "c2VuZA", Recv: "cmVjdg"}
	s, err := tk.SealTicket(st, "https://agent.example", now)
	if err != nil {
		t.Fatal(err)
	}
	if got, a, err := tk.OpenTicket(s, now.Add(2*time.Minute)); err != nil || got != st || a != "https://agent.example" {
		t.Fatalf("the next day must open yesterday's ticket: %v %+v %q", err, got, a)
	}
	if _, _, err := tk.OpenTicket(s, now.Add(25*time.Hour)); err == nil {
		t.Fatal("a ticket two days old must not open")
	}
	if _, _, err := (&Tickets{Seed: seed}).OpenTicket(s, now); err != nil {
		t.Fatal("another instance with the same seed must open it")
	}
	if _, err := tk.OpenRef(s, "https://agent.example", now); err == nil {
		t.Fatal("a ticket is not a reference")
	}
	short := Stored{ID: "sid", Expires: now.Add(time.Minute).Unix()}
	s2, _ := tk.SealTicket(short, "a", now)
	if _, _, err := tk.OpenTicket(s2, now.Add(2*time.Minute)); err == nil {
		t.Fatal("a ticket past its session's expiry must not open")
	}
	r, _ := tk.SealRef("agent-a", []byte(`{"phone":"1"}`), now.Add(5*time.Minute).Unix(), now)
	if b, err := tk.OpenRef(r, "agent-a", now); err != nil || string(b) != `{"phone":"1"}` {
		t.Fatalf("reference: %v %s", err, b)
	}
	if _, err := tk.OpenRef(r, "agent-b", now); err == nil {
		t.Fatal("a reference must open only for its agent")
	}
}

func BenchmarkOpenTicket(b *testing.B) {
	tk := &Tickets{Seed: make([]byte, 64)}
	now := time.Now()
	s, _ := tk.SealTicket(Stored{ID: "sid", Expires: now.Add(time.Hour).Unix(), Send: "c2VuZA", Recv: "cmVjdg"}, "https://agent.example", now)
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := tk.OpenTicket(s, now); err != nil {
			b.Fatal(err)
		}
	}
}
