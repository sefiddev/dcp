package main

import (
	"fmt"
	"math"
	"strings"
)

// The day, built from the measured unit costs (lightUnit). Not a million requests sent: a million priced.
//
// The work of a day is store operations by agents, in the mix Sefid's agent really asked of an online bookshop over two days
// (core's log, 2026-12-10 to 2026-12-12: 49 searches, 12 product reads, 39 order look-ups, 2 carts): 48% search, 12%
// one product, 38% order status, 2% a checkout made ready to pay. Each protocol turns the same work into its own
// HTTP requests. Around the work: each agent identity fetches the store's document once a day and refreshes it hourly
// (DCP: a 304 for a document it has; UCP: its profile, cacheable for an hour); DCP opens one session per agent a day;
// a plain MCP client opens a session (initialize, tools/list) per conversation. A host is sized for its peak hour.
const (
	lightAgents     = 100.0 // agent identities talking to the store in a day (an assumption, said in the report)
	lightOpsPerConv = 4.0   // store operations in one conversation (an assumption: MCP's per-session cost rides on it)
	lightPeak       = 2.5   // the busiest hour against the average hour
	lightBusy       = 0.70  // the share of one vCPU a host is run at, at its peak
)

var lightMix = map[string]float64{"search": 0.48, "get": 0.12, "status": 0.38, "journey": 0.02}

type lightProto struct {
	Name                string
	First, Doc, PerConv string // ops: once per agent a day, 24 times per agent a day, once per conversation
	Ops                 map[string]string
}

var lightProtos = []lightProto{
	{Name: "DCP", First: "dcp.first", Doc: "dcp.doc304", Ops: map[string]string{"search": "dcp.search", "get": "dcp.get", "status": "dcp.status", "journey": "dcp.journey"}},
	{Name: "UCP REST", First: "ucp.first", Doc: "ucp.profile", Ops: map[string]string{"search": "ucp.search", "get": "ucp.get", "status": "ucp.status", "journey": "ucp.journey"}},
	{Name: "UCP REST signed", First: "ucp.first", Doc: "ucp.profile", Ops: map[string]string{"search": "ucp.signed.search", "get": "ucp.signed.get", "status": "ucp.signed.status", "journey": "ucp.signed.journey"}},
	{Name: "MCP", PerConv: "mcp.first", Ops: map[string]string{"search": "mcp.search", "get": "mcp.get", "status": "mcp.status", "journey": "mcp.journey"}},
}

type lightDay struct {
	Requests, CPUs, Bytes, Rows float64
}

// lightRows is the rows each op makes the protocol itself write to WordPress's options table (store work, the same for
// all, left out): DCP keeps every sealed message's nonce for its replay window (a transient and its timeout: 2 rows,
// counted on the host: 947 nonce rows for about 950 sealed requests), a keyed call's answer for a day (2), a session (2);
// UCP and ACP keep each keyed write's answer (Idempotency-Key, 2 rows; UCP's journey is two keyed writes); MCP keeps
// nothing. WordPress deletes expired transients once a day, so a day's rows are in the table at the end of the day.
// With the replay guard in its own table (plugin 3.8.0, -guard table) a nonce is one narrow row swept after its
// 11-minute window: at the end of a day the table holds the last window's nonces, not the day's; the rows below then
// count only what stays (idempotency answers and sessions), and lightGuardRows adds the window.
var lightGuardTable bool

// lightStateless: plugin 3.9.0 and an agent that carries tickets (§4.8): no session or identity rows, and reads remember
// no nonce (§4.5); what stays is a write's nonce in the narrow table for its window and a keyed write's answer.
var lightStateless bool

func lightRowsOf(op string) float64 {
	if lightStateless {
		if op == "dcp.journey" {
			return 2
		}
		if strings.HasPrefix(op, "dcp.") {
			return 0
		}
	}
	if lightGuardTable {
		switch op {
		case "dcp.search", "dcp.get", "dcp.status":
			return 0
		case "dcp.journey":
			return 8 // up to 3.8.0 each of the pipeline's 4 steps kept its own answer (counted on the host, 2026-12-12)
		case "dcp.first":
			return 2
		}
	}
	return lightRows[op]
}

var lightRows = map[string]float64{
	"dcp.first": 4, "dcp.search": 2, "dcp.get": 2, "dcp.status": 2, "dcp.journey": 10, // a journey: its nonce, and 4 steps' kept answers
	"ucp.journey": 4, "ucp.signed.journey": 4, "acp.journey": 2, "acp.signed.journey": 2,
}

// day prices ops store operations a day for one protocol.
func (p lightProto) day(u func(string) lightUnit, ops float64) lightDay {
	var d lightDay
	add := func(op string, times float64) {
		x := u(op)
		d.Requests += times * float64(x.Requests)
		d.CPUs += times * float64(x.CPUus) / 1e6
		d.Bytes += times * float64(x.Bytes)
		d.Rows += times * lightRowsOf(op)
	}
	for k, share := range lightMix {
		add(p.Ops[k], ops*share)
	}
	if p.First != "" {
		add(p.First, lightAgents)
	}
	if p.Doc != "" {
		add(p.Doc, lightAgents*23)
	}
	if lightStateless && p.Name == "DCP" {
		// the guard table at its fullest: the busiest hour's writes (2% of the work) in one 11-minute window
		d.Rows += ops * lightMix["journey"] * lightPeak / 24 * 11 / 60
	} else if lightGuardTable && p.Name == "DCP" {
		// the guard table at its fullest: the busiest hour's sealed requests in one 11-minute window
		d.Rows += ops * lightPeak / 24 * 11 / 60
	}
	if p.PerConv != "" {
		// a session's own requests: the first contact less the product read it carried
		conv := ops / lightOpsPerConv
		f, g := u(p.PerConv), u(p.Ops["get"])
		d.Requests += conv * float64(f.Requests-g.Requests)
		d.CPUs += conv * float64(f.CPUus-g.CPUus) / 1e6
		d.Bytes += conv * float64(f.Bytes-g.Bytes)
	}
	return d
}

// ceiling is the most store operations a day one vCPU answers, sized for the peak hour.
func (p lightProto) ceiling(u func(string) lightUnit) float64 {
	per := p.day(u, 1e6).CPUs / 1e6 // CPU seconds per operation, everything around it included (at a million a day)
	return 3600 * lightBusy * 24 / (lightPeak * per)
}

func ms(us int64) string { return fmt.Sprintf("%.1f", float64(us)/1000) }

func lkb(b int64) string {
	if b < 1000 {
		return fmt.Sprintf("%d B", b)
	}
	return fmt.Sprintf("%.1f kB", float64(b)/1000)
}

func lbig(v float64) string {
	switch {
	case v >= 1e6:
		return fmt.Sprintf("%.2f million", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.0f thousand", v/1e3)
	}
	return fmt.Sprintf("%.0f", v)
}

func lightReport(d *lightDriver, costs map[string][]lightCost) string {
	u := func(op string) lightUnit { return unitOf(d, costs, op) }
	var b strings.Builder
	fmt.Fprintf(&b, "# DCP lightness on a cheap WooCommerce host\n\n")
	fmt.Fprintf(&b, "WordPress and WooCommerce on PHP-FPM, one vCPU and 512 MB; MariaDB on 256 MB; 200 products. Each cell: the median of its runs, read inside PHP (CPU of that request, user and system) and on the wire (bytes both ways, HTTP headers included, no TLS: TLS costs every protocol the same).\n\n")
	rows := []struct{ label, kind string }{
		{"First contact (document, then one product)", "first"}, {"Hourly refresh of the document", "doc"},
		{"Catalog search (10 results)", "search"}, {"One product", "get"}, {"Order status", "status"}, {"A checkout ready to pay (2 lines, buyer, address)", "journey"},
	}
	cols := []struct {
		name string
		ops  map[string]string
	}{
		{"DCP", map[string]string{"first": "dcp.first", "doc": "dcp.doc304", "search": "dcp.search", "get": "dcp.get", "status": "dcp.status", "journey": "dcp.journey"}},
		{"DCP, public read plain", map[string]string{"search": "dcp.search.plain"}},
		{"UCP REST", map[string]string{"first": "ucp.first", "doc": "ucp.profile", "search": "ucp.search", "get": "ucp.get", "status": "ucp.status", "journey": "ucp.journey"}},
		{"UCP REST signed", map[string]string{"search": "ucp.signed.search", "get": "ucp.signed.get", "status": "ucp.signed.status", "journey": "ucp.signed.journey"}},
		{"ACP", map[string]string{"journey": "acp.journey"}},
		{"ACP signed", map[string]string{"journey": "acp.signed.journey"}},
		{"MCP", map[string]string{"first": "mcp.first", "search": "mcp.search", "get": "mcp.get", "status": "mcp.status", "journey": "mcp.journey"}},
	}
	fmt.Fprintf(&b, "## One request\n\nEach cell: CPU ms · database queries · bytes · requests.\n\n| | ")
	for _, c := range cols {
		fmt.Fprintf(&b, "%s | ", c.name)
	}
	fmt.Fprintf(&b, "\n|---|")
	for range cols {
		fmt.Fprintf(&b, "---|")
	}
	fmt.Fprintln(&b)
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | ", r.label)
		for _, c := range cols {
			op, ok := c.ops[r.kind]
			if !ok || len(costs[op]) == 0 {
				fmt.Fprintf(&b, "n/a | ")
				continue
			}
			x := u(op)
			fmt.Fprintf(&b, "%s · %d · %s · %d | ", ms(x.CPUus), x.Queries, lkb(x.Bytes), x.Requests)
		}
		fmt.Fprintln(&b)
	}
	// DCP's own part: DCP less the plain door doing the same store work
	fmt.Fprintf(&b, "\n**DCP's own part** (DCP's CPU less plain MCP's for the same store work): ")
	var parts []string
	for _, k := range []string{"search", "get", "status", "journey"} {
		dc, mc := u("dcp."+k), u("mcp."+k)
		if mc.CPUus > 0 {
			parts = append(parts, fmt.Sprintf("%s %+.1f ms (%+.0f%%)", k, float64(dc.CPUus-mc.CPUus)/1000, 100*float64(dc.CPUus-mc.CPUus)/float64(mc.CPUus)))
		}
	}
	fmt.Fprintf(&b, "%s.\n\n", strings.Join(parts, ", "))
	// the day
	for _, ops := range []float64{1e6, 1e7} {
		fmt.Fprintf(&b, "## A day of %s store operations\n\nThe mix of Sefid's real calls to an online bookshop (48%% search, 12%% one product, 38%% order status, 2%% a checkout); %d agent identities; %.0f operations per conversation; peak hour %.1f times the average; a vCPU run at %.0f%% at the peak.\n\n", lbig(ops), int(lightAgents), lightOpsPerConv, lightPeak, lightBusy*100)
		fmt.Fprintf(&b, "| | HTTP requests | CPU hours | Bandwidth | vCPUs at the peak hour | Rows the protocol leaves in the database by the day's end |\n|---|---|---|---|---|---|\n")
		for _, p := range lightProtos {
			x := p.day(u, ops)
			cores := x.CPUs / 86400 * lightPeak / lightBusy
			fmt.Fprintf(&b, "| %s | %s | %.1f | %.1f GB | %.1f | %s |\n", p.Name, lbig(x.Requests), x.CPUs/3600, x.Bytes/1e9, math.Ceil(cores*10)/10, lbig(x.Rows))
		}
		fmt.Fprintln(&b)
	}
	fmt.Fprintf(&b, "## What one vCPU answers in a day\n\n| | Store operations a day, one vCPU |\n|---|---|\n")
	for _, p := range lightProtos {
		fmt.Fprintf(&b, "| %s | %s |\n", p.Name, lbig(p.ceiling(u)))
	}
	fmt.Fprintf(&b, "\nRuns per cell: %d (first contacts: %d). Raw numbers beside this file (light-raw-*.json).\n", u("dcp.search").Runs, u("dcp.first").Runs)
	return b.String()
}
