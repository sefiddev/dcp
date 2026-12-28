package oa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

// A business's own tools (spec §5.1, 2026-12-15): limits an agent can rely on, and the common names of Appendix A.
const (
	MaxOwnTools  = 30
	MaxOwnSchema = 4 << 10
	MaxOwnWhen   = 400
)

// CommonTools are Appendix A's names (a list that only grows), each with whether it writes.
var CommonTools = map[string]bool{
	"orders.track":    false,
	"stock.notify":    true,
	"refund.request":  true,
	"return.start":    true,
	"request.open":    true,
	"request.mine":    false,
	"request.add":     true,
	"request.cancel":  true,
	"request.guide":   false,
	"booking.slots":   false,
	"booking.reserve": true,
	"booking.cancel":  true,
}

// AskedFor are writes the person asked for in so many words: leaving a request, or a word more about it, is not read back once more (§5.2).
var AskedFor = map[string]bool{"request.open": true, "request.add": true}

// OwnTool makes one of a business's own tools in a single call: `when` in plain words, the input schema, whether it
// writes (a write carries confirm yes and read false, §5.1), and its handler. It refuses what an agent would drop.
func OwnTool(name, when string, schema json.RawMessage, writes bool, handle func(ctx context.Context, c *Call) (*CallResult, error)) (Tool, error) {
	if name == "" || handle == nil {
		return Tool{}, errors.New("dcp: an own tool needs a name and a handler")
	}
	if w, known := CommonTools[name]; known && w != writes {
		return Tool{}, fmt.Errorf("dcp: %s is a common name and %s", name, map[bool]string{true: "writes", false: "only reads"}[w])
	}
	if when == "" || utf8.RuneCountInString(when) > MaxOwnWhen {
		return Tool{}, fmt.Errorf("dcp: when must be plain words under %d characters", MaxOwnWhen)
	}
	if len(schema) == 0 {
		schema = json.RawMessage(`{"type":"object"}`)
	}
	if len(schema) > MaxOwnSchema || !json.Valid(schema) {
		return Tool{}, fmt.Errorf("dcp: the input schema must be valid JSON under %d bytes", MaxOwnSchema)
	}
	m := ToolMeta{When: when, Confirm: "none", Read: !writes}
	if writes && !AskedFor[name] {
		m.Confirm = "yes"
	}
	return Tool{Def: ToolDef{Name: name, InputSchema: schema}, Meta: m, Handle: handle}, nil
}
