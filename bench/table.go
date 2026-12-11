// dcp-bench table -dir results: the README's tables, made from the raw CSVs of a run, so every number on the front
// page can be rebuilt from the published data with one command.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var tableCols = []string{"DCP", "UCP REST", "UCP REST signed", "UCP MCP binding", "ACP", "MCP (official Go SDK)"}

var tableRows = []string{
	"first call (new connection + discovery + product)",
	"product lookup",
	"create checkout (2 lines)",
	"set buyer and address",
	opJourney,
	"complete with payment",
	"order status",
	"store tells the agent (order update)",
	"store tells an agent that has no endpoint (listen)",
}

type cell struct {
	ns          []int64
	bytes, reqs int64
}

func table(args []string) {
	fs := flag.NewFlagSet("table", flag.ExitOnError)
	dir := fs.String("dir", "results", "where the raw-*.csv files are")
	_ = fs.Parse(args)
	files, _ := filepath.Glob(filepath.Join(*dir, "raw-*.csv"))
	sort.Sort(sort.Reverse(sort.StringSlice(files))) // the run with network delay first: it is the one that looks like the real world
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			continue
		}
		rows, err := csv.NewReader(fh).ReadAll()
		fh.Close()
		if err != nil || len(rows) < 2 {
			continue
		}
		cells := map[string]*cell{}
		for _, r := range rows[1:] {
			proto := r[0]
			if proto == "UCP" { // the webhook rows are filed under the protocol's name alone
				proto = "UCP REST"
			}
			if proto == "DCP 1.0" { // runs before 2026-12-11 named the column with its version; the name is «DCP» now
				proto = "DCP"
			}
			k := proto + "|" + r[1]
			c := cells[k]
			if c == nil {
				c = &cell{}
				cells[k] = c
			}
			ns, _ := strconv.ParseInt(r[2], 10, 64)
			in, _ := strconv.ParseInt(r[3], 10, 64)
			out, _ := strconv.ParseInt(r[4], 10, 64)
			rq, _ := strconv.ParseInt(r[5], 10, 64)
			c.ns = append(c.ns, ns)
			c.bytes += in + out
			c.reqs += rq
		}
		label := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "raw-"), ".csv")
		head := label
		if m := labelRe.FindStringSubmatch(label); m != nil {
			head = "Round trip " + m[1] + " ms between the agent and the store"
			if m[1] == "0" {
				head = "No added delay (agent and store 0.04 ms apart)"
			}
		}
		fmt.Printf("\n**%s.** Each cell: median ms · requests · bytes both ways (TLS included). n = %d per cell; p95, p99 and store CPU in [`bench/results/summary-%s.md`](bench/results/summary-%s.md).\n\n", head, len(cells[tableCols[0]+"|"+tableRows[1]].ns), label, label)
		fmt.Printf("| | %s |\n|---|%s\n", strings.Join(tableCols, " | "), strings.Repeat("---|", len(tableCols)))
		for i, op := range tableRows {
			line := "| " + tableNames[i] + " |"
			for _, p := range tableCols {
				c := cells[p+"|"+op]
				if c == nil {
					line += " n/a |"
					continue
				}
				sort.Slice(c.ns, func(a, b int) bool { return c.ns[a] < c.ns[b] })
				n := int64(len(c.ns))
				s := fmt.Sprintf(" %.2f", pct(c.ns, .50))
				if c.reqs > 0 {
					s += fmt.Sprintf(" · %d · %s", (c.reqs+n/2)/n, kb((c.bytes)/n))
				}
				line += s + " |"
			}
			fmt.Println(line)
		}
	}
}

var labelRe = regexp.MustCompile(`^rtt(\d+)ms-`)

// the README's row names, in tableRows' order
var tableNames = []string{
	"First call, cold: connect, discover, one product",
	"Product lookup",
	"Create checkout, 2 lines",
	"Set buyer and address",
	"**Whole way to ready-to-pay** (2 lines, buyer, address)",
	"Complete with payment",
	"Order status",
	"Store tells the agent (order update)",
	"Store tells an agent that has no endpoint",
}

func kb(b int64) string {
	if b < 1000 {
		return fmt.Sprintf("%d B", b)
	}
	return fmt.Sprintf("%.1f kB", float64(b)/1000)
}
