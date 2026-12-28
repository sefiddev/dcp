// Command dcp looks at a DCP business from a terminal, checks it against the spec, and shows the protocol at work.
//
//	dcp sandbox                                      a shop, an agent and a plain receiver on this machine: a purchase, then «back in stock»
//	dcp check https://shop.example                   what of the spec this business keeps, level by level
//	dcp inspect https://shop.example                 the document, the keys, the tools, the timings
//	dcp call https://shop.example products.search '{"q":"shahnameh"}'      one public tool, as plain MCP
//	dcp agent https://you.example/agent.json         makes a test agent: its key, and the document to publish there
//
// inspect and call have no identity a business knows, so they reach what any MCP client reaches: discovery and public
// tools.
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sefiddev/dcp/go/check"
	"github.com/sefiddev/dcp/go/internal/sandbox"
	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

const usage = `dcp sandbox [--keep]                      a shop, an agent and a plain receiver on this machine, talking both ways
dcp check <url> [flags]                   what of the spec a business keeps, level by level
    --json                                the report as JSON
    --level reads|sells|speaks            fail unless this level is reached
    --agent <url> --key <file>            sign as an agent the business accepts (dcp agent makes one)
    --query <words>                       what to search the products for
dcp inspect <url>                         its document, keys, tools and timings
dcp call <url> <tool> [json arguments]    one public tool, as plain MCP
dcp agent <url> [--dir <folder>]          a test agent: its key, and the document to publish at that address

Exit codes: 0 good, 1 something in the spec is not kept, 2 wrong use or no answer.
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errw, usage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	code := 0
	switch args[0] {
	case "sandbox":
		err = runSandbox(ctx, args[1:], out)
	case "check":
		code, err = runCheck(ctx, args[1:], out)
	case "agent":
		err = runAgent(args[1:], out)
	case "inspect", "call":
		err = look(ctx, args, out)
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
	default:
		fmt.Fprint(errw, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(errw, "dcp:", err)
		return max(code, map[bool]int{true: 1, false: 2}[args[0] == "sandbox"])
	}
	return code
}

// flags parses fs and gives the one argument that is not a flag, wherever it stands.
func flags(fs *flag.FlagSet, args []string) (string, error) {
	fs.SetOutput(io.Discard)
	first := ""
	for {
		if err := fs.Parse(args); err != nil {
			return "", err
		}
		if fs.NArg() == 0 {
			return first, nil
		}
		if first != "" {
			return "", fmt.Errorf("one address at a time: %q", fs.Arg(0))
		}
		first, args = fs.Arg(0), fs.Args()[1:]
	}
}

// document is the document's address for a site's own, https when nothing is said.
func document(u string) string {
	if !strings.Contains(u, "://") {
		u = "https://" + u
	}
	if !strings.Contains(u, "/.well-known/") && !strings.Contains(u, "open-action") {
		u = strings.TrimRight(u, "/") + oa.WellKnown
	}
	return u
}

func runCheck(ctx context.Context, args []string, out io.Writer) (int, error) {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	level := fs.String("level", "", "")
	agent := fs.String("agent", "", "")
	key := fs.String("key", "", "")
	query := fs.String("query", "", "")
	u, err := flags(fs, args)
	if err != nil {
		return 2, err
	}
	want := map[string]string{"": "", "reads": check.Reads, "sells": check.Sells, "speaks": check.Speaks, check.Speaks: check.Speaks}
	need, known := want[*level]
	if u == "" || !known {
		return 2, errors.New("dcp check <url> [--json] [--level reads|sells|speaks] [--agent <url> --key <file>] [--query <words>]")
	}
	o := check.Options{Query: *query, AgentURL: *agent}
	if *key != "" {
		if o.Agent, err = readKey(*key); err != nil {
			return 2, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	r, err := check.Run(ctx, document(u), o)
	if err != nil {
		return 2, err
	}
	if *asJSON {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		e.SetEscapeHTML(false)
		if err := e.Encode(r); err != nil {
			return 2, err
		}
	} else {
		fmt.Fprint(out, r.Text())
	}
	if !r.OK() || (need != "" && r.Level(need) != "reached") {
		return 1, nil
	}
	return 0, nil
}

// keyFile is what «dcp agent» writes: an Ed25519 seed. It is a secret of whoever made it.
type keyFile struct {
	Seed string `json:"seed"`
}

func readKey(path string) (*oacrypto.Identity, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var k keyFile
	seed, herr := []byte(nil), json.Unmarshal(b, &k)
	if herr == nil {
		seed, herr = hex.DecodeString(k.Seed)
	}
	if herr != nil {
		return nil, fmt.Errorf("%s is not a key file of dcp agent", path)
	}
	return oacrypto.IdentityFromSeed(seed)
}

func writeKey(path string, id *oacrypto.Identity) error {
	b, _ := json.Marshal(keyFile{hex.EncodeToString(id.Seed())})
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never over a key that is there
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func runAgent(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	dir := fs.String("dir", ".", "")
	u, err := flags(fs, args)
	if err != nil {
		return err
	}
	if oa.CheckFetchURL(u) != nil {
		return errors.New("dcp agent <the https address its document will be at> [--dir <folder>]")
	}
	id, err := oacrypto.NewIdentity(false)
	if err != nil {
		return err
	}
	jwk := id.Public().JWK()
	doc, err := oa.SignDocument(oa.Document{Name: "DCP test agent", PQ: "none", Keys: oa.Keys{Sign: []oa.Key{{KID: jwk.Kid, Alg: id.Public().Alg, Pub: id.Public().Encode()}}},
		Signatures: oa.SigProfile, SigningKeys: []oacrypto.JWK{jwk}}, id, time.Now())
	if err != nil {
		return err
	}
	key, pub := filepath.Join(*dir, "dcp-agent-key.json"), filepath.Join(*dir, "dcp-agent.json")
	if err := writeKey(key, id); err != nil {
		return err
	}
	if err := os.WriteFile(pub, append(doc, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s   the agent's secret key: keep it, publish it nowhere\n%s   its document: publish it at %s\n\nLet that address in at your shop, then:\n  dcp check https://your-shop.example --agent %s --key %s\n", key, pub, u, u, key)
	return nil
}

func runSandbox(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("sandbox", flag.ContinueOnError)
	keep := fs.Bool("keep", false, "")
	if extra, err := flags(fs, args); err != nil || extra != "" {
		return errors.New("dcp sandbox [--keep]")
	}
	w, err := sandbox.Start(func(f string, a ...any) { fmt.Fprintf(out, f+"\n", a...) })
	if err != nil {
		return err
	}
	defer w.Close()
	story, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := w.Story(story); err != nil {
		return err
	}
	if !*keep {
		fmt.Fprintln(out, "\nAll of it ran on this machine. To keep the shop up and check it: dcp sandbox --keep")
		return nil
	}
	dir, err := os.MkdirTemp("", "dcp-sandbox-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	key := filepath.Join(dir, "key.json")
	if err := writeKey(key, w.Agent); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nThe shop stays up until you press Ctrl-C. In another terminal:\n  dcp check %s\n  dcp check %s --agent %s --key %s\n", w.ShopURL, w.ShopURL, w.AgentURL, key)
	<-ctx.Done()
	return nil
}

func look(ctx context.Context, args []string, out io.Writer) error {
	if len(args) < 2 {
		return errors.New("dcp inspect <url> | dcp call <url> <tool> [json arguments]")
	}
	doc := document(args[1])
	id, err := oacrypto.NewIdentity(true)
	if err != nil {
		return err
	}
	c := &oa.Client{Identity: id, AgentURL: "https://cli.invalid" + oa.WellKnown, PQ: "preferred", Pins: &oa.MemoryPins{}}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	t := time.Now()
	site, err := c.Discover(ctx, doc)
	if err != nil {
		return err
	}
	took := time.Since(t)

	if args[0] == "call" {
		if len(args) < 3 {
			return errors.New("which tool?")
		}
		var a any = map[string]any{}
		if len(args) > 3 {
			if err := json.Unmarshal([]byte(args[3]), &a); err != nil {
				return err
			}
		}
		t = time.Now()
		res, err := c.Call(ctx, site, args[2], a, oa.CallOptions{Plain: true})
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(res.StructuredContent, "", "  ")
		fmt.Fprintf(out, "%s\n(%s)\n", b, time.Since(t).Round(time.Millisecond))
		return nil
	}
	d := site.Doc
	fmt.Fprintf(out, "%s\n  document   %s   (signature verified, %s)\n  endpoint   %s\n", d.Name, doc, took.Round(time.Millisecond), d.Endpoint)
	fmt.Fprintf(out, "  speaks     MCP %s; DCP %s\n", strings.Join(d.MCP, ", "), map[bool]string{true: "1.0 (idempotency, pipelines, receipts, listen)", false: "base only (built on the Open Action draft)"}[d.DCP == "1"])
	if d.Signatures == oa.SigProfile {
		for _, k := range d.SigningKeys {
			fmt.Fprintf(out, "  signs      RFC 9421, %s key %s\n", k.Crv, k.Kid)
		}
	} else {
		fmt.Fprintf(out, "  signs      the sealed road only, which ends on 2027-12-31\n")
	}
	for _, k := range d.Keys.Sign {
		fmt.Fprintf(out, "  document key %s  %s  (%d bytes)\n", k.KID, k.Alg, len(k.Pub)*3/4)
	}
	if len(d.Profiles) > 0 {
		fmt.Fprintf(out, "  profiles   %s\n", strings.Join(d.Profiles, ", "))
	}
	if d.News != nil {
		fmt.Fprintf(out, "  news       %s\n", strings.Join(d.News.Carriers, ", "))
	}
	t = time.Now()
	tools, err := c.PublicTools(ctx, site)
	if err != nil {
		fmt.Fprintf(out, "  tools      not listed without a signature: %v\n", err)
		return nil
	}
	fmt.Fprintf(out, "  tools      %d  (%s)\n", len(tools.Tools), time.Since(t).Round(time.Millisecond))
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
		if m.Key == "required" {
			rules = append(rules, "once-only key")
		}
		fmt.Fprintf(out, "    %-22s %s\n", tool.Name, strings.Join(rules, ", "))
	}
	return nil
}
