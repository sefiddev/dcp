package oa

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bugs 185 to 193: the SDK checks an ask answer as the schema does, on the spec's own examples
func TestCheckAskAnswer(t *testing.T) {
	files, _ := filepath.Glob("../../spec/schemas/examples/answer.*.json")
	if len(files) < 4 {
		t.Fatalf("examples: %v", files)
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		err := CheckAskAnswer(b)
		if strings.Contains(f, ".bad.") != (err != nil) {
			t.Errorf("%s: %v", f, err)
		}
	}
	if CheckAskAnswer([]byte(`{"plain":"x","links":[{"title":"a","url":"https://s.example/a","id":"1"},{"title":"b","url":"https://s.example/b","id":"1"}]}`)) == nil {
		t.Error("a repeated link id")
	}
}
