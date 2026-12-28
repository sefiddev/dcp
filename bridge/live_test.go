package bridge

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sefiddev/dcp/go/oa"
)

// The real world, read only and by hand: LIVE="https://www.allbirds.com|wool runner,…" go test -run TestLive -v .
// Discovery, one search and one product a store; never a cart.
func TestLive(t *testing.T) {
	list := os.Getenv("LIVE")
	if list == "" {
		t.Skip("LIVE names no store")
	}
	hc := oa.SafeHTTPClient(20 * time.Second)
	for _, x := range strings.Split(list, ",") {
		site, q, _ := strings.Cut(x, "|")
		t0 := time.Now()
		f, err := Find(t.Context(), hc, site)
		if err != nil {
			fmt.Printf("%s: %v\n", site, err)
			continue
		}
		fmt.Printf("%s speaks %q at %s, also %v (%d ms)\n", site, f.Speaks, f.At, f.Also, time.Since(t0).Milliseconds())
		src := f.Reader(hc, "https://shopify.dev/ucp/agent-profiles/{version}/valid-with-capabilities.json", site, "")
		if src == nil || q == "" {
			continue
		}
		t0 = time.Now()
		ps, err := src.Search(t.Context(), q, 3)
		fmt.Printf("  search %q: %d products, %v (%d ms)\n", q, len(ps), err, time.Since(t0).Milliseconds())
		if len(ps) == 0 {
			continue
		}
		p, err := src.Product(t.Context(), ps[0].ID)
		if err != nil {
			fmt.Printf("  product: %v\n", err)
			continue
		}
		fmt.Printf("  %s | %s | %d %s | in stock %v | %d variants, the first %v | %s\n", p.ID, p.Title, p.Effective().Amount, p.Effective().Currency, p.InStock, len(p.Variants), p.Variants[:min(1, len(p.Variants))], p.URL)
	}
}
