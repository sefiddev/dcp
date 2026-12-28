package bridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/sefiddev/dcp/go/oa"
)

// Found is how a site's store can be read: the language it speaks and where.
type Found struct {
	Speaks string            `json:"speaks"` // "dcp", "ucp", "acp", "mcp", or "" for a site that speaks none
	At     string            `json:"at,omitempty"`
	Name   string            `json:"name,omitempty"`
	Also   map[string]string `json:"also,omitempty"` // the other languages it speaks, each with its address
	UCP    bool              `json:"ucp,omitempty"`  // an MCP server whose tools are UCP's own, at a store with no profile
}

// Find asks a site which language its store speaks, at the addresses the protocols themselves name. DCP comes first (it
// is signed, and the store can speak first), then UCP (it has a catalogue and a checkout), then MCP; ACP is only told of,
// since nobody reads it without the store's key. At most ten small requests, the first round side by side.
func Find(ctx context.Context, hc *http.Client, site string) (*Found, error) {
	u, err := url.Parse(site)
	if err != nil || u.Host == "" || oa.CheckFetchURL(site) != nil {
		return nil, ErrInvalid
	}
	home, f := u.Scheme+"://"+u.Host, from{hc: hc, most: 1 << 20}
	docs := []string{oa.WellKnown, "/.well-known/dcp.json", "/.well-known/ucp", "/.well-known/acp.json", "/.well-known/mcp/server-card.json", "/.well-known/mcp.json"}
	type got struct {
		body []byte
		at   string
		err  error
	}
	all := make([]got, len(docs))
	var wg sync.WaitGroup
	for i, d := range docs {
		wg.Go(func() { all[i].body, all[i].at, all[i].err = f.get(ctx, home+d, nil) })
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	out, reached := &Found{Also: map[string]string{}}, false
	hear := func(lang, at, name string) {
		if out.Speaks == "" && lang != "acp" {
			out.Speaks, out.At = lang, at
		} else if out.Also[lang] == "" && lang != out.Speaks {
			out.Also[lang] = at
		}
		out.Name = cmp.Or(out.Name, name)
	}
	var cards []string
	for i, g := range all {
		var no *httpNo
		reached = reached || g.err == nil || errors.As(g.err, &no)
		if g.err != nil {
			continue
		}
		switch docs[i] {
		case oa.WellKnown, "/.well-known/dcp.json":
			var d struct {
				OpenAction string `json:"openAction"`
				Name       string `json:"name"`
				Endpoint   string `json:"endpoint"`
			}
			if json.Unmarshal(g.body, &d) == nil && d.OpenAction != "" && d.Endpoint != "" {
				hear("dcp", g.at, d.Name)
			}
		case "/.well-known/ucp":
			if d, err := readProfile(g.body); err == nil {
				hear("ucp", g.at, d.name)
			}
		case "/.well-known/acp.json":
			var d struct {
				Protocol struct {
					Name string `json:"name"`
				} `json:"protocol"`
				Base string `json:"api_base_url"`
			}
			if json.Unmarshal(g.body, &d) == nil && strings.EqualFold(d.Protocol.Name, "acp") && d.Base != "" {
				hear("acp", d.Base, "")
			}
		default:
			cards = append(cards, addresses(g.body)...)
		}
	}
	if !reached {
		return nil, ErrUnavailable
	}
	if out.Speaks != "" { // it can be read already: the plain MCP server beside it adds nothing
		return out, nil
	}
	for i, at := range append(cards, home+"/mcp", home+"/api/mcp") {
		if i >= 4 || oa.CheckFetchURL(at) != nil {
			continue
		}
		m := &MCP{At: at, Shop: home + "/", HTTP: hc}
		if _, t, err := m.ask(ctx); err == nil && (t.search != nil || t.ucp) {
			hear("mcp", at, "")
			out.UCP = t.ucp
			break
		}
	}
	return out, nil
}

// addresses are the servers an MCP card names, in any of the shapes cards have had.
func addresses(body []byte) []string {
	var c struct {
		Endpoint  string `json:"endpoint"`
		URL       string `json:"url"`
		Transport struct {
			Endpoint string `json:"endpoint"`
			URL      string `json:"url"`
		} `json:"transport"`
		Remotes []struct {
			URL string `json:"url"`
		} `json:"remotes"`
		Servers map[string]struct {
			URL string `json:"url"`
		} `json:"mcpServers"`
	}
	if json.Unmarshal(body, &c) != nil {
		return nil
	}
	list := []string{c.Transport.Endpoint, c.Transport.URL, c.Endpoint, c.URL}
	for _, r := range c.Remotes {
		list = append(list, r.URL)
	}
	for _, s := range c.Servers {
		list = append(list, s.URL)
	}
	var out []string
	for _, a := range list {
		if httpsPage(a) && len(out) < 2 {
			out = append(out, a)
		}
	}
	return out
}

// Reader is what a found store is read with: hc must refuse inner addresses (oa.SafeHTTPClient), agent is the address of
// our own UCP agent profile. nil for DCP, which the bridge speaks itself, and for a site that speaks nothing.
func (f *Found) Reader(hc *http.Client, agent, shop, currency string) Source {
	switch {
	case f.Speaks == "ucp":
		return &UCP{Profile: f.At, Agent: agent, HTTP: hc}
	case f.Speaks == "mcp" && f.UCP:
		return UCPAt(f.At, agent, hc)
	case f.Speaks == "mcp":
		return &MCP{At: f.At, Shop: shop, Title: f.Name, Currency: currency, HTTP: hc}
	}
	return nil
}
