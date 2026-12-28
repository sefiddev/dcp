package bridge

import "testing"

// bug 24: Accept-Language by its q values and whole primary tags
func TestPrefersFa(t *testing.T) {
	for h, want := range map[string]bool{
		"fa-IR,fa;q=0.9,en;q=0.8": true,
		"en-US,en;q=0.9,fa;q=0.8": false,
		"en;q=0.5, fa":            true,
		"fa;q=0, en":              false,
		"fab, en;q=0.1":           false,
		"":                        false,
		"FA":                      true,
	} {
		if got := prefersFa(h); got != want {
			t.Errorf("%q: %v", h, got)
		}
	}
}
