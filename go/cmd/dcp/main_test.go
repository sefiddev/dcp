package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sefiddev/dcp/go/internal/sandbox"
)

func dcp(args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	return run(args, &out, &errw), out.String(), errw.String()
}

func TestExitCodesAndJSON(t *testing.T) {
	for _, args := range [][]string{{}, {"nonsense"}, {"check"}, {"check", "http://books.example"}, {"check", "a.example", "b.example"}, {"check", "a.example", "--level", "perfect"}, {"agent", "nowhere"}} {
		if code, _, errw := dcp(args...); code != 2 || errw == "" {
			t.Errorf("%v: exit %d, %q", args, code, errw)
		}
	}
	w, err := sandbox.Start(func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	key := filepath.Join(t.TempDir(), "key.json")
	if err := writeKey(key, w.Agent); err != nil {
		t.Fatal(err)
	}
	code, out, _ := dcp("check", w.ShopURL, "--json", "--level", "sells", "--agent", w.AgentURL, "--key", key)
	var r struct {
		Levels []struct{ Level, Result string }
		Failed int
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != 0 || r.Failed != 0 || len(r.Levels) != 3 {
		t.Fatalf("exit %d, %v\n%s", code, err, out)
	}
	// a level that was asked for and could not be shown is a no, never a quiet yes
	if code, _, _ := dcp("check", "--level", "sells", w.ShopURL); code != 1 {
		t.Errorf("a stranger's run said the shop sells: exit %d", code)
	}
	if code, out, _ := dcp("inspect", w.ShopURL); code != 0 || !strings.Contains(out, "checkout.start") {
		t.Errorf("inspect: %d %s", code, out)
	}
	if code, out, _ := dcp("call", w.ShopURL, "products.search", `{"q":"lamp"}`); code != 0 || !strings.Contains(out, "The Paper Lamp") {
		t.Errorf("call: %d %s", code, out)
	}
}

func TestAgentFiles(t *testing.T) {
	dir := t.TempDir()
	if code, _, errw := dcp("agent", "https://you.example/agent.json", "--dir", dir); code != 0 {
		t.Fatal(errw)
	}
	if _, err := readKey(filepath.Join(dir, "dcp-agent-key.json")); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(filepath.Join(dir, "dcp-agent-key.json")); st.Mode().Perm() != 0o600 {
		t.Errorf("the key can be read by others: %v", st.Mode())
	}
	if code, _, _ := dcp("agent", "https://you.example/agent.json", "--dir", dir); code == 0 {
		t.Error("a key that was there was written over")
	}
}
