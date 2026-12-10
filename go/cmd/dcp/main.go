// Command dcp looks at a DCP business from a terminal: its signed document and keys, what it speaks, its public
// tools with their rules, and how long each step takes.
//
//	dcp inspect https://shop.example                 the document, the keys, the tools, the timings
//	dcp call https://shop.example products.search '{"q":"shahnameh"}'      one public tool, as plain MCP
//
// It has no identity a business knows, so it reaches what any MCP client reaches: discovery and public tools.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "dcp inspect <url> | dcp call <url> <tool> [json arguments]")
		os.Exit(2)
	}
	doc := os.Args[2]
	if !strings.Contains(doc, "/.well-known/") && !strings.Contains(doc, "open-action") {
		doc = strings.TrimRight(doc, "/") + oa.WellKnown
	}
	id, err := oacrypto.NewIdentity(true)
	check(err)
	c := &oa.Client{Identity: id, AgentURL: "https://cli.invalid" + oa.WellKnown, PQ: "preferred", Pins: &oa.MemoryPins{}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t := time.Now()
	site, err := c.Discover(ctx, doc)
	check(err)
	took := time.Since(t)

	switch os.Args[1] {
	case "inspect":
		d := site.Doc
		fmt.Printf("%s\n  document   %s   (signature verified, %s)\n  endpoint   %s\n", d.Name, doc, took.Round(time.Millisecond), d.Endpoint)
		fmt.Printf("  speaks     MCP %s; DCP %s; post-quantum: %s\n", strings.Join(d.MCP, ", "), map[bool]string{true: "1.0 (hello, idempotency, pipelines, receipts, listen)", false: "base only (built on the Open Action draft)"}[d.DCP == "1"], d.PQ)
		for _, k := range d.Keys.Sign {
			fmt.Printf("  signs with %s  %s  (%d bytes)\n", k.KID, k.Alg, len(k.Pub)*3/4)
		}
		for _, k := range d.Keys.KEM {
			fmt.Printf("  session key %s  %s  (%d bytes)\n", k.KID, k.Alg, len(k.Pub)*3/4)
		}
		if len(d.Profiles) > 0 {
			fmt.Printf("  profiles   %s\n", strings.Join(d.Profiles, ", "))
		}
		t = time.Now()
		tools, err := c.PublicTools(ctx, site)
		if err != nil {
			fmt.Printf("  tools      not listed without a session: %v\n", err)
			return
		}
		fmt.Printf("  tools      %d  (%s)\n", len(tools.Tools), time.Since(t).Round(time.Millisecond))
		for _, tool := range tools.Tools {
			m := tool.OAMeta()
			var rules []string
			if m.Public {
				rules = append(rules, "public")
			}
			if m.Read {
				rules = append(rules, "read")
			}
			if m.Signin == "yes" {
				rules = append(rules, "needs sign-in")
			}
			if m.Confirm == "yes" {
				rules = append(rules, "asks the person's yes"+map[bool]string{true: ", gives a receipt", false: ""}[d.DCP == "1"])
			}
			fmt.Printf("    %-22s %s\n", tool.Name, strings.Join(rules, ", "))
		}
	case "call":
		if len(os.Args) < 4 {
			check(fmt.Errorf("which tool?"))
		}
		var args any = map[string]any{}
		if len(os.Args) > 4 {
			check(json.Unmarshal([]byte(os.Args[4]), &args))
		}
		t = time.Now()
		res, err := c.Call(ctx, site, os.Args[3], args, oa.CallOptions{Plain: true})
		check(err)
		out, _ := json.MarshalIndent(res.StructuredContent, "", "  ")
		fmt.Printf("%s\n(%s)\n", out, time.Since(t).Round(time.Millisecond))
	default:
		check(fmt.Errorf("inspect or call"))
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "dcp:", err)
		os.Exit(1)
	}
}
