package bridge

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/sefiddev/dcp/go/oa"
)

// What the readers of UCP, ACP and MCP stores share: how a store is fetched, and how its answer is read. A store's
// answer is a stranger's data: https only, never an inner address (the host's client sees to it, oa.SafeHTTPClient),
// a ceiling on its size, and nothing in it is ever an instruction.

// ErrNoCatalog says that a store does not tell its products in the language it speaks (ACP has no search of its own, and
// some UCP stores offer the checkout alone): the host's own knowledge of the store (Shelf) answers in its place.
var ErrNoCatalog = errors.New("bridge: the store does not offer its catalog")

// maxAnswer is the largest answer read from a store. A real search of ten products with every size was 58 kB.
const maxAnswer = 8 << 20

// from is one store as a reader fetches it.
type from struct {
	hc   *http.Client
	most int64 // the largest answer; 0: maxAnswer
}

func (f from) limit() int64 {
	if f.most > 0 {
		return f.most
	}
	return maxAnswer
}

func (f from) client() *http.Client {
	if f.hc != nil {
		return f.hc
	}
	return http.DefaultClient
}

// get fetches a public document. A shop's address often moves once (shop.com to www.shop.com, or to its platform), so up
// to three moves are followed here, https alone; the client's own dialer still refuses every inner address.
func (f from) get(ctx context.Context, at string, header http.Header) ([]byte, string, error) {
	for range 4 {
		if err := oa.CheckFetchURL(at); err != nil {
			return nil, at, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		q, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
		if err != nil {
			return nil, at, err
		}
		for k, v := range header {
			q.Header[k] = v
		}
		if q.Header.Get("Accept") == "" {
			q.Header.Set("Accept", "application/json")
		}
		c := *f.client()
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		r, err := c.Do(q)
		if err != nil {
			return nil, at, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, f.limit()+1))
		_ = r.Body.Close()
		if to := r.Header.Get("Location"); r.StatusCode >= 300 && r.StatusCode < 400 && to != "" {
			next, perr := q.URL.Parse(to)
			if perr != nil {
				return nil, at, fmt.Errorf("%w: a move to nowhere", ErrUnavailable)
			}
			at = next.String()
			continue
		}
		if err != nil || int64(len(body)) > f.limit() {
			return nil, at, fmt.Errorf("%w: the answer is too large or was cut", ErrUnavailable)
		}
		if r.StatusCode != http.StatusOK {
			return nil, at, &httpNo{r.StatusCode, body}
		}
		return body, at, nil
	}
	return nil, at, fmt.Errorf("%w: it moves in a circle", ErrUnavailable)
}

// httpNo is an answer that is not a success, with what it said.
type httpNo struct {
	Status int
	Body   []byte
}

func (e *httpNo) Error() string { return fmt.Sprintf("the store answered %d", e.Status) }

// send makes one JSON request to a store's API. A write carries an Idempotency-Key, so a retry is never a second one.
func (f from) send(ctx context.Context, method, at string, in any, header http.Header) ([]byte, http.Header, error) {
	if err := oa.CheckFetchURL(at); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return nil, nil, err
		}
	}
	q, err := http.NewRequestWithContext(ctx, method, at, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	for k, v := range header {
		q.Header[k] = v
	}
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
		sum := sha256.Sum256(body)
		q.Header.Set("Content-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(sum[:])+":") // RFC 9530, UCP asks for it
	}
	if q.Header.Get("Accept") == "" {
		q.Header.Set("Accept", "application/json")
	}
	r, err := f.client().Do(q)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer r.Body.Close()
	var out []byte
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "text/event-stream" {
		out, err = lastEvent(io.LimitReader(r.Body, maxAnswer))
	} else {
		out, err = io.ReadAll(io.LimitReader(r.Body, maxAnswer+1))
	}
	if err != nil || len(out) > maxAnswer {
		return nil, r.Header, fmt.Errorf("%w: the answer is too large or was cut", ErrUnavailable)
	}
	if r.StatusCode < 200 || r.StatusCode > 299 {
		return out, r.Header, &httpNo{r.StatusCode, out}
	}
	return out, r.Header, nil
}

// lastEvent is the answer inside an MCP event stream: the last message that is one (progress notices come before it).
func lastEvent(r io.Reader) ([]byte, error) {
	var out, data []byte
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxAnswer)
	flush := func() {
		var m struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal(data, &m) == nil && (m.Result != nil || m.Error != nil) {
			out = data
		}
		data = nil
	}
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			flush()
			continue
		}
		if rest, is := bytes.CutPrefix(line, []byte("data:")); is {
			data = append(append(data, bytes.TrimPrefix(rest, []byte(" "))...), '\n')
		}
	}
	flush()
	if out == nil && sc.Err() == nil {
		return nil, errors.New("no answer in the stream")
	}
	return out, sc.Err()
}

// tool calls one tool of an MCP server without a session, as UCP's and most shops' servers let one: the structured answer,
// or the JSON in its text.
func (f from) tool(ctx context.Context, at, name string, args any) (json.RawMessage, error) {
	body, _, err := f.send(ctx, http.MethodPost, at, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}},
		http.Header{"Accept": {"application/json, text/event-stream"}, "Mcp-Protocol-Version": {"2025-11-25"}})
	var no *httpNo
	if err != nil && !errors.As(err, &no) {
		return nil, err
	}
	out, rerr := toolAnswer(body)
	var se *StoreError
	if no != nil && !errors.As(rerr, &se) { // Backcountry's 401 is UCP's own words with no JSON-RPC round them
		return nil, refusal(no)
	}
	return out, rerr
}

// refusal is an HTTP answer that is not a success, in the store's own words when it gave some.
func refusal(no *httpNo) error {
	var a struct {
		Messages []ucpMessage `json:"messages"`
	}
	if no.Status == http.StatusTooManyRequests || no.Status >= 500 {
		return fmt.Errorf("%w: %v", ErrUnavailable, no)
	}
	if e := ucpError(no.Body); e != nil {
		return notFound(e)
	}
	if json.Unmarshal(no.Body, &a) == nil {
		for _, m := range a.Messages {
			if m.Type == "error" {
				return notFound(&StoreError{Code: cmp.Or(m.Code, "refused"), Text: clip(m.text())})
			}
		}
	}
	if no.Status == http.StatusNotFound {
		return ErrNotFound
	}
	return fmt.Errorf("%w: %v", ErrUnavailable, no)
}

// toolAnswer reads a JSON-RPC answer to tools/call. What the store refuses is a *StoreError in its own words.
func toolAnswer(body []byte) (json.RawMessage, error) {
	var m struct {
		Result *struct {
			Structured json.RawMessage `json:"structuredContent"`
			Content    []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Code    int             `json:"code"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &m) != nil || m.Result == nil && m.Error == nil {
		return nil, fmt.Errorf("%w: not an MCP answer", ErrUnavailable)
	}
	if m.Error != nil {
		var d struct {
			Code     string `json:"code"`
			Content  string `json:"content"`
			Continue string `json:"continue_url"`
		}
		if json.Unmarshal(m.Error.Data, &d) != nil {
			_ = json.Unmarshal(m.Error.Data, &d.Content) // Shopify's limits are told in a plain string
		}
		return nil, &StoreError{Code: cmp.Or(d.Code, fmt.Sprintf("rpc_%d", -m.Error.Code)), Text: clip(cmp.Or(d.Content, m.Error.Message)), Field: d.Continue}
	}
	out := m.Result.Structured
	if len(out) == 0 || string(out) == "null" {
		for _, c := range m.Result.Content {
			if t := strings.TrimSpace(c.Text); c.Type == "text" && (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)) {
				out = json.RawMessage(t)
				break
			}
		}
	}
	if m.Result.IsError {
		if e := ucpError(out); e != nil {
			return nil, e
		}
		text := ""
		if len(m.Result.Content) > 0 {
			text = m.Result.Content[0].Text
		}
		return nil, &StoreError{Code: "refused", Text: clip(text)}
	}
	if out == nil {
		return nil, fmt.Errorf("%w: the tool answered in prose alone", ErrUnavailable)
	}
	return out, nil
}

// clip keeps a store's words short: they are shown to an agent as what the store said, never read as more.
func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return s
}

// Store ids travel outward as «product» or «product:variant». An id of the store's own that holds a colon (Shopify's
// gid://…) or a percent sign is escaped, so that cutting at the colon always finds the two parts.
var idOut, idIn = strings.NewReplacer("%", "%25", ":", "%3A"), strings.NewReplacer("%3A", ":", "%25", "%")

func cutID(id string) (product, variant string) {
	p, v, _ := strings.Cut(id, ":")
	return idIn.Replace(p), idIn.Replace(v)
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return strings.ToLower(u.Hostname())
	}
	return ""
}
