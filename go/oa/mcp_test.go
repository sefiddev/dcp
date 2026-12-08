package oa

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// MCP 2026-07-28's own rules, as a plain MCP client meets them (basic/versioning, streamable-http, server/discover).
func TestMCPRules(t *testing.T) {
	w := newWorld(t, true, true, "preferred")
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	post := func(body string, h map[string]string) (int, Response) {
		req, _ := http.NewRequest(http.MethodPost, w.ts.URL+"/oa", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range h {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var r Response
		_ = json.NewDecoder(resp.Body).Decode(&r)
		return resp.StatusCode, r
	}
	// discover: resultType, versions, the extension, serverInfo in _meta
	code, r := post(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{`+meta+`}}`, map[string]string{"MCP-Protocol-Version": MCPVersion})
	var d struct {
		ResultType        string   `json:"resultType"`
		SupportedVersions []string `json:"supportedVersions"`
		Capabilities      struct {
			Extensions map[string]map[string]any `json:"extensions"`
		} `json:"capabilities"`
		Meta map[string]map[string]string `json:"_meta"`
	}
	_ = json.Unmarshal(r.Result, &d)
	if code != 200 || d.ResultType != "complete" || d.SupportedVersions[0] != MCPVersion || d.Capabilities.Extensions[Extension] == nil || d.Meta[MetaServerInfo]["name"] != "Test shop" {
		t.Fatalf("discover %d: %s", code, r.Result)
	}
	// a public tool as any MCP client calls it
	code, r = post(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"products.search","arguments":{"q":"x"},`+meta+`}}`, map[string]string{"MCP-Protocol-Version": MCPVersion, "Mcp-Method": "tools/call", "Mcp-Name": "products.search"})
	if code != 200 || !strings.Contains(string(r.Result), `"resultType":"complete"`) || !strings.Contains(string(r.Result), `"structuredContent"`) {
		t.Fatalf("tools/call %d: %s", code, r.Result)
	}
	// a 2026-07-28 request without _meta: -32602, HTTP 400
	if code, r = post(`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`, map[string]string{"MCP-Protocol-Version": MCPVersion}); code != 400 || r.Error.Code != CodeInvalidParams {
		t.Fatalf("no meta %d %+v", code, r.Error)
	}
	// an older client: initialize, the initialized notification (202), then tools as before
	code, r = post(`{"jsonrpc":"2.0","id":7,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`, nil)
	if code != 200 || !strings.Contains(string(r.Result), `"protocolVersion":"2025-11-25"`) {
		t.Fatalf("initialize %d %s", code, r.Result)
	}
	if code, _ = post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, map[string]string{"MCP-Protocol-Version": "2025-11-25"}); code != 202 {
		t.Fatalf("notification %d", code)
	}
	if code, r = post(`{"jsonrpc":"2.0","id":8,"method":"tools/list","params":{}}`, map[string]string{"MCP-Protocol-Version": "2025-11-25"}); code != 200 || !strings.Contains(string(r.Result), "products.search") {
		t.Fatalf("legacy tools/list %d %s", code, r.Result)
	}
	// an unknown version: -32022 with what is supported
	bad := strings.Replace(meta, "2026-07-28", "2025-06-18", 1)
	if code, r = post(`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{`+bad+`}}`, nil); code != 400 || r.Error.Code != CodeUnsupportedVersion || !strings.Contains(toJSON(r.Error.Data), MCPVersion) {
		t.Fatalf("old version %d %+v", code, r.Error)
	}
	// header and _meta disagree: -32020
	if code, r = post(`{"jsonrpc":"2.0","id":5,"method":"tools/list","params":{`+meta+`}}`, map[string]string{"MCP-Protocol-Version": "2025-06-18"}); code != 400 || r.Error.Code != CodeHeaderMismatch {
		t.Fatalf("header %d %+v", code, r.Error)
	}
	// a browser from an unknown origin: 403
	if code, _ = post(`{"jsonrpc":"2.0","id":6,"method":"ping"}`, map[string]string{"Origin": "https://evil.example"}); code != 403 {
		t.Fatalf("origin %d", code)
	}
	// GET is not this endpoint's
	resp, _ := http.Get(w.ts.URL + "/oa")
	if resp.StatusCode != 405 {
		t.Fatalf("GET %d", resp.StatusCode)
	}
}

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
