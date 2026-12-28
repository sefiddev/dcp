package bridge

import (
	"encoding/json"
	"slices"
)

// ucpSpoken are the versions of UCP the bridge reads, newest first.
var ucpSpoken = []string{"2026-08-25", "2026-04-08", "2026-01-23"}

// AgentProfile is who we are to a UCP store: the store fetches it at UCP.Agent before it answers anything, and answers in
// the version it names, so there is one for each. It must be public, over https, without a redirect, and may be kept for a
// minute or more. A version we do not know gets the nearest older one we do.
func AgentProfile(version string) []byte {
	v := ucpSpoken[len(ucpSpoken)-1]
	if i := slices.IndexFunc(ucpSpoken, func(s string) bool { return s <= version }); i >= 0 {
		v = ucpSpoken[i]
	}
	type m = map[string]any
	doc := "https://ucp.dev/" + v
	one := func(spec, sch string, on ...string) []m {
		c := m{"version": v, "spec": doc + "/specification/" + spec, "schema": doc + "/schemas/shopping/" + sch + ".json"}
		if len(on) > 0 {
			c["extends"] = on
		}
		return []m{c}
	}
	const checkout, cart = "dev.ucp.shopping.checkout", "dev.ucp.shopping.cart"
	can := m{checkout: one("checkout", "checkout")}
	if v == ucpSpoken[len(ucpSpoken)-1] { // the first list of transports: no cart and no catalogue of its own yet
		can["dev.ucp.shopping.fulfillment"], can["dev.ucp.shopping.discount"] = one("fulfillment", "fulfillment", checkout), one("discount", "discount", checkout)
	} else {
		can[cart] = one("cart", "cart")
		can["dev.ucp.shopping.catalog.search"], can["dev.ucp.shopping.catalog.lookup"] = one("catalog/search", "catalog_search"), one("catalog/lookup", "catalog_lookup")
		can["dev.ucp.shopping.fulfillment"], can["dev.ucp.shopping.discount"] = one("fulfillment", "fulfillment", checkout, cart), one("discount", "discount", checkout, cart)
	}
	b, _ := json.Marshal(m{"name": "Sefid", "ucp": m{
		"version": v,
		"services": m{"dev.ucp.shopping": []m{
			{"version": v, "spec": doc + "/specification/overview", "transport": "mcp", "schema": doc + "/services/shopping/mcp.openrpc.json"},
			{"version": v, "spec": doc + "/specification/overview", "transport": "rest", "schema": doc + "/services/shopping/rest.openapi.json"},
		}},
		"capabilities":     can,
		"payment_handlers": m{}, // the buyer always pays on the store's own page
	}})
	return b
}
