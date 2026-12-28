package oa

import (
	"encoding/json"
	"fmt"
)

// Request is a JSON-RPC 2.0 request.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is a JSON-RPC 2.0 response.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError is a JSON-RPC error.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string { return fmt.Sprintf("open action: %d %s", e.Code, e.Message) }

// JSON-RPC and Open Action error codes.
const (
	CodeParse          = -32700
	CodeInvalidRequest = -32600
	CodeNoMethod       = -32601
	CodeInvalidParams  = -32602
	CodeInternal       = -32603
	// CodeSessionNeeded: the call needs a sealed session (it is not public).
	CodeSessionNeeded = -32010
	// CodeSessionUnknown: the session id is unknown or expired; open a new one.
	CodeSessionUnknown = -32011
	// CodeRefused: the handshake or the identity was refused.
	CodeRefused = -32012
	// CodeIdentityUnknown (1.1, spec §4.7.1): the identity reference is not held here (a restart, another instance,
	// an expiry); send the full signed identity once more.
	CodeIdentityUnknown = -32013
	// MCP 2026-07-28 transport errors
	CodeHeaderMismatch     = -32020
	CodeUnsupportedVersion = -32022
)

// MCP's own _meta keys (2026-07-28, basic/versioning): every request carries the first two.
const (
	MetaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	MetaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	MetaClientInfo         = "io.modelcontextprotocol/clientInfo"
	MetaServerInfo         = "io.modelcontextprotocol/serverInfo"
)

// LegacyVersions are the older MCP revisions a plain client may still speak (initialize first, no per-request
// _meta). They reach only what plain MCP reaches: discovery and public tools; everything sealed is 2026-07-28.
var LegacyVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// ResultComplete is MCP's resultType for a finished answer; an absent resultType means the same.
const ResultComplete = "complete"

// ToolDef is a tool as tools/list gives it.
type ToolDef struct {
	Name         string          `json:"name"`
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	Meta         map[string]any  `json:"_meta,omitempty"`
}

// OAMeta reads the tool's Open Action meta.
func (t ToolDef) OAMeta() ToolMeta {
	var m ToolMeta
	if v, ok := t.Meta[Extension]; ok {
		_ = json.Unmarshal(raw(v), &m)
	}
	return m
}

// ToolList is the tools/list result.
type ToolList struct {
	ResultType string    `json:"resultType,omitempty"`
	Tools      []ToolDef `json:"tools"`
	TTLMs      int64     `json:"ttlMs,omitempty"`
	CacheScope string    `json:"cacheScope,omitempty"`
}

// CallParams is tools/call params.
type CallParams struct {
	Name           string                     `json:"name"`
	Arguments      json.RawMessage            `json:"arguments,omitempty"`
	InputResponses map[string]json.RawMessage `json:"inputResponses,omitempty"`
	RequestState   string                     `json:"requestState,omitempty"`
	Meta           map[string]json.RawMessage `json:"_meta,omitempty"`
}

// Content is one MCP content item.
type Content struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// CallResult is the tools/call result: an Open Action envelope, or MCP's InputRequiredResult.
type CallResult struct {
	ResultType        string                  `json:"resultType,omitempty"` // "complete", or "input_required" for missing input
	Content           []Content               `json:"content,omitempty"`
	StructuredContent *Envelope               `json:"structuredContent,omitempty"`
	IsError           bool                    `json:"isError,omitempty"`
	InputRequests     map[string]InputRequest `json:"inputRequests,omitempty"`
	RequestState      string                  `json:"requestState,omitempty"` // echoed back by the client on the retry
	// Meta carries the business's identity reference after a call with a full signed identity (1.1, spec §4.7.1)
	Meta map[string]json.RawMessage `json:"_meta,omitempty"`
}

// InputRequest is one request inside an InputRequiredResult: an elicitation form of only the missing fields.
type InputRequest struct {
	Method string    `json:"method"` // "elicitation/create"
	Params InputForm `json:"params"`
}

// InputForm is a flat form (spec §6.3).
type InputForm struct {
	Mode            string          `json:"mode"` // "form"
	Message         string          `json:"message"`
	RequestedSchema json.RawMessage `json:"requestedSchema"`
}

// NeedInput builds the missing-input answer: key names the request, schema is a flat JSON schema of the fields.
func NeedInput(key, message string, schema any) *CallResult {
	return &CallResult{ResultType: "input_required", InputRequests: map[string]InputRequest{
		key: {Method: "elicitation/create", Params: InputForm{Mode: "form", Message: message, RequestedSchema: raw(schema)}},
	}}
}

// Resource is one knowledge item as resources/list gives it (spec §7.1).
type Resource struct {
	URI      string         `json:"uri"`
	Name     string         `json:"name"`
	MimeType string         `json:"mimeType,omitempty"`
	Meta     map[string]any `json:"_meta,omitempty"`
}

// ResourceList is the resources/list result.
type ResourceList struct {
	ResultType string     `json:"resultType,omitempty"`
	Resources  []Resource `json:"resources"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

// ResourceText is one item of resources/read.
type ResourceText struct {
	URI      string         `json:"uri"`
	MimeType string         `json:"mimeType,omitempty"`
	Text     string         `json:"text,omitempty"`
	Meta     map[string]any `json:"_meta,omitempty"`
}

// ReadResult is the resources/read result; NotModified answers an ifVersion that still holds.
type ReadResult struct {
	ResultType  string         `json:"resultType,omitempty"`
	Contents    []ResourceText `json:"contents,omitempty"`
	NotModified bool           `json:"notModified,omitempty"`
}

// Change is one item of the change feed (spec §8.1).
type Change struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Op      string `json:"op"` // "upsert" or "delete"
}

// ChangesPage is the oa/changes result.
type ChangesPage struct {
	ResultType string   `json:"resultType,omitempty"`
	Changes    []Change `json:"changes"`
	Cursor     string   `json:"cursor"`
	More       bool     `json:"more"`
	// Reset says the cursor sent is not one this feed can continue (another feed, a restart, malformed or ahead of
	// it): the agent drops what it cached from this feed and reads again from the empty cursor (bugs 1762, 1763, 1765)
	Reset bool `json:"reset,omitempty"`
}

// Notice says a business's feed moved (spec §8.2).
type Notice struct {
	Site   string `json:"site"`
	Cursor string `json:"cursor"`
	Count  int    `json:"count"`
	Sig    string `json:"sig,omitempty"`
}
