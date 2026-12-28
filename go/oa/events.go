package oa

import (
	"context"
	"encoding/json"
	"errors"
)

// MCP Events (io.modelcontextprotocol/events, Beta, github.com/modelcontextprotocol/ext-events) is the way an agent
// that speaks MCP and not DCP hears what changed at a business (spec §15.3). This server answers its poll mode, which
// needs no address of the agent's and keeps nothing for it. Its push and webhook modes are not answered here.

// ExtensionEvents is MCP's own identifier of its Events extension.
const ExtensionEvents = "io.modelcontextprotocol/events"

// Codes MCP Events defines.
const (
	CodeNotFound    = -32023
	CodeForbidden   = -32024
	CodeUnsupported = -32026
)

// EventType is one entry of events/list.
type EventType struct {
	Name          string          `json:"name"`
	Title         string          `json:"title,omitempty"`
	Description   string          `json:"description,omitempty"`
	Delivery      []string        `json:"delivery"`
	InputSchema   json.RawMessage `json:"inputSchema"`
	PayloadSchema json.RawMessage `json:"payloadSchema"`
}

// EventOccurrence is MCP Events' shape of one thing that happened.
type EventOccurrence struct {
	EventID   string          `json:"eventId"`
	Name      string          `json:"name"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
	Cursor    string          `json:"cursor,omitempty"`
}

// EventPoll is the params of events/poll. An empty or null cursor means "from now on".
type EventPoll struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	Cursor    string          `json:"cursor,omitempty"`
	MaxAgeMs  int64           `json:"maxAgeMs,omitempty"`
	MaxEvents int             `json:"maxEvents,omitempty"`
}

// EventPage is the result of events/poll.
type EventPage struct {
	ResultType string            `json:"resultType"`
	Events     []EventOccurrence `json:"events"`
	Cursor     string            `json:"cursor"`
	Truncated  bool              `json:"truncated"`
	HasMore    bool              `json:"hasMore"`
	NextPollMs int64             `json:"nextPollMs"`
}

// Events is a business's news as MCP Events reads it. agent is the calling agent's document URL, "" for a plain call:
// a source gives a plain caller public news only. News.Log is one.
type Events interface {
	EventTypes(ctx context.Context) ([]EventType, error)
	PollEvents(ctx context.Context, agent string, p EventPoll) (EventPage, error)
}

func (s *Server) events(ctx context.Context, req Request, agent string) *Response {
	if req.Method == "events/list" {
		types, err := s.Events.EventTypes(ctx)
		if err != nil {
			return rpcErr(req.ID, CodeInternal, "events unavailable")
		}
		if types == nil {
			types = []EventType{}
		}
		return ok(req.ID, map[string]any{"resultType": ResultComplete, "events": types})
	}
	var p EventPoll
	if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
		return rpcErr(req.ID, CodeInvalidParams, "bad events/poll")
	}
	page, err := s.Events.PollEvents(ctx, agent, p)
	var rpc *RPCError
	if errors.As(err, &rpc) {
		return &Response{JSONRPC: "2.0", ID: rpcErr(req.ID, 0, "").ID, Error: rpc}
	}
	if err != nil {
		s.log().Error("dcp: events/poll", "err", err)
		return rpcErr(req.ID, CodeInternal, "events unavailable")
	}
	if page.Events == nil {
		page.Events = []EventOccurrence{}
	}
	page.ResultType = ResultComplete
	return ok(req.ID, page)
}
