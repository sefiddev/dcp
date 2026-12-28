package oa

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestOwnTool(t *testing.T) {
	h := func(context.Context, *Call) (*CallResult, error) { return nil, nil }
	tool, err := OwnTool("booking.reserve", "When the patient wants a time with a doctor.", json.RawMessage(`{"type":"object"}`), true, h)
	if err != nil || tool.Meta.Confirm != "yes" || tool.Meta.Read {
		t.Fatalf("a write must confirm and not read: %+v %v", tool.Meta, err)
	}
	if r, err := OwnTool("hours", "When someone asks the opening hours.", nil, false, h); err != nil || !r.Meta.Read || r.Meta.Confirm != "none" || string(r.Def.InputSchema) != `{"type":"object"}` {
		t.Fatalf("a read: %+v %v", r, err)
	}
	for name, c := range map[string]struct {
		name, when string
		schema     string
		writes     bool
	}{
		"common name with the wrong kind": {"orders.track", "When asked where an order is.", "", true},
		"when too long":                   {"x", strings.Repeat("a", MaxOwnWhen+1), "", false},
		"no when":                         {"x", "", "", false},
		"schema too big":                  {"x", "ok", `{"d":"` + strings.Repeat("a", MaxOwnSchema) + `"}`, false},
		"schema not json":                 {"x", "ok", `{`, false},
	} {
		if _, err := OwnTool(c.name, c.when, json.RawMessage(c.schema), c.writes, h); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
