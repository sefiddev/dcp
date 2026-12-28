package sandbox

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sefiddev/dcp/go/check"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// The sandbox's story holds, and «dcp check» finds every level in its shop, with and without a known agent.
func TestStoryAndCheck(t *testing.T) {
	var lines []string
	w, err := Start(func(f string, a ...any) { lines = append(lines, f) })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := w.Story(ctx); err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(lines, "\n"))
	}
	r, err := check.Run(ctx, w.ShopURL, check.Options{Agent: w.Agent, AgentURL: w.AgentURL})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range check.Levels {
		if r.Level(l) != "reached" {
			t.Errorf("%s: %s\n%s", l, r.Level(l), r.Text())
		}
	}
	r, err = check.Run(ctx, w.ShopURL, check.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Failed != 0 || r.Level(check.Reads) != "reached" || r.Level(check.Sells) != "not proven" || r.Level(check.Speaks) != "reached" {
		t.Errorf("as a stranger:\n%s", r.Text())
	}
	other, _ := oacrypto.NewIdentity(false)
	if r, err = check.Run(ctx, w.ShopURL, check.Options{Agent: other, AgentURL: w.AgentURL}); err != nil || r.OK() {
		t.Errorf("a key that is not the agent's: %v", err)
	}
}
