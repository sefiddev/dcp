package bridge

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Feed is a store's product file, the one it makes for ChatGPT (ACP) or for Google: JSON, JSON Lines, CSV, TSV or
// Google's XML, gzipped or not. It is read whole, kept compact, and read again every quarter of an hour; a reading that
// fails leaves the last good one.
type Feed struct {
	At   string // its address
	HTTP *http.Client
	Now  func() time.Time

	mu    sync.Mutex
	items []Product
	text  []string // what each is found by, folded
	byID  map[string]int
	at    time.Time
	err   error
}

// FeedMost is how many products a feed gives at most: a larger store belongs in the host's own index (Shelf).
const FeedMost = 20_000

const feedKeep, feedBytes = 15 * time.Minute, 64 << 20

func (f *Feed) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Feed) read(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	keep := feedKeep
	if f.err != nil {
		keep = time.Minute
	}
	if !f.at.IsZero() && f.now().Sub(f.at) < keep {
		return f.err
	}
	body, _, err := from{hc: f.HTTP, most: feedBytes}.get(ctx, f.At, http.Header{"Accept": {"application/json, application/x-ndjson, text/csv, text/tab-separated-values, application/xml;q=0.9, */*;q=0.5"}})
	if err != nil && ctx.Err() != nil {
		return err
	}
	f.at = f.now()
	var rows []map[string]string
	if err == nil {
		rows, err = feedRows(body)
	}
	if err != nil {
		if f.items == nil {
			f.err = err
		}
		return f.err // an older reading still stands
	}
	f.items, f.text, f.byID, f.err = shelve(rows)
	return f.err
}

// feedRows reads a feed's rows, whatever file it is.
func feedRows(b []byte) ([]map[string]string, error) {
	if bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if b, err = io.ReadAll(io.LimitReader(z, feedBytes)); err != nil {
			return nil, err
		}
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	if len(b) == 0 {
		return nil, errors.New("the feed is empty")
	}
	switch b[0] {
	case '<':
		return feedXML(b)
	case '[', '{':
		return feedJSON(b)
	}
	return feedTable(b)
}

func feedJSON(b []byte) ([]map[string]string, error) {
	var list []map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if b[0] == '[' {
		if err := d.Decode(&list); err != nil {
			return nil, err
		}
	} else {
		for len(list) < FeedMost { // JSON Lines, or one object that holds the list
			var o map[string]any
			if err := d.Decode(&o); err != nil {
				if err == io.EOF || len(list) > 0 {
					break
				}
				return nil, err
			}
			held := false
			for _, k := range []string{"products", "items", "data", "feed"} {
				if in, is := o[k].([]any); is {
					held = true
					for _, x := range in {
						if m, is := x.(map[string]any); is {
							list = append(list, m)
						}
					}
				}
			}
			if !held {
				list = append(list, o)
			}
		}
	}
	rows := make([]map[string]string, 0, len(list))
	for _, o := range list {
		row := map[string]string{}
		for k, v := range o {
			if vs, is := v.([]any); is && k == "variants" { // ACP's own feed holds a product's variants inside it
				for _, x := range vs {
					if m, is := x.(map[string]any); is {
						in := map[string]string{"item_group_id": word(o["id"])}
						for _, from := range []map[string]any{o, m} {
							for kk, vv := range from {
								if kk != "variants" {
									flat(in, kk, vv)
								}
							}
						}
						rows = append(rows, in)
					}
				}
				row = nil
				break
			}
			flat(row, k, v)
		}
		if row != nil {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// flat keeps a value as words: a price as «79.99 EUR», the first of a list, a text out of its wrapping.
func flat(row map[string]string, k string, v any) {
	k = strings.ToLower(strings.TrimPrefix(k, "g:"))
	switch x := v.(type) {
	case []any:
		if len(x) > 0 {
			flat(row, k, x[0])
		}
	case map[string]any:
		if a, has := x["amount"]; has {
			cur := cmp.Or(word(x["currency"]), word(x["currency_code"]))
			n := word(a)
			if _, minor := a.(json.Number); minor && !strings.Contains(n, ".") { // ACP's amounts are in the smallest unit
				if i, err := strconv.ParseInt(n, 10, 64); err == nil {
					n = strconv.FormatFloat(float64(i)/math.Pow10(minorDigits(cur)), 'f', minorDigits(cur), 64)
				}
			}
			row[k] = strings.TrimSpace(n + " " + cur)
			return
		}
		if s := cmp.Or(word(x["plain"]), word(x["url"]), word(x["value"]), word(x["status"]), word(x["name"])); s != "" {
			row[k] = s
		} else if b, is := x["available"].(bool); is {
			row[k] = map[bool]string{true: "in_stock", false: "out_of_stock"}[b]
		}
	default:
		if s := word(v); s != "" {
			row[k] = s
		}
	}
}

func word(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

func feedTable(b []byte) ([]map[string]string, error) {
	head, _, _ := bytes.Cut(b, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(b))
	r.LazyQuotes, r.FieldsPerRecord, r.ReuseRecord = true, -1, true
	for _, sep := range []rune{'\t', ';', '|', ','} {
		if r.Comma = sep; strings.Count(string(head), string(sep)) >= 2 {
			break
		}
	}
	first, err := r.Read()
	if err != nil || len(first) < 3 {
		return nil, errors.New("the feed is not a table of products")
	}
	names := make([]string, len(first))
	for i, n := range first {
		names[i] = strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(n), " ", "_"), "g:"))
	}
	var rows []map[string]string
	for len(rows) < FeedMost*2 {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		row := map[string]string{}
		for i, v := range rec {
			if v = strings.TrimSpace(v); i < len(names) && v != "" {
				row[names[i]] = v
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func feedXML(b []byte) ([]map[string]string, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	var rows []map[string]string
	var row map[string]string
	var key string
	var text strings.Builder
	for len(rows) < FeedMost*2 {
		t, err := d.Token()
		if err != nil {
			if err == io.EOF || len(rows) > 0 {
				break
			}
			return nil, err
		}
		switch t := t.(type) {
		case xml.StartElement:
			if n := t.Name.Local; n == "item" || n == "entry" {
				row = map[string]string{}
			} else if row != nil {
				key = strings.ToLower(n)
				text.Reset()
				for _, a := range t.Attr {
					if n == "link" && a.Name.Local == "href" {
						row["link"] = a.Value
					}
				}
			}
		case xml.CharData:
			if row != nil {
				text.Write(t)
			}
		case xml.EndElement:
			if n := t.Name.Local; (n == "item" || n == "entry") && row != nil {
				rows, row = append(rows, row), nil
			} else if row != nil && strings.ToLower(n) == key {
				if s := strings.TrimSpace(text.String()); s != "" && row[key] == "" {
					row[key] = s
				}
				key = ""
			}
		}
	}
	return rows, nil
}

func pick(row map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := row[k]; v != "" {
			return v
		}
	}
	return ""
}

// shelve turns rows into products: rows of one group are one product with its variants.
func shelve(rows []map[string]string) (items []Product, text []string, byID map[string]int, err error) {
	byID = map[string]int{}
	attrs := []string{"color", "colour", "size", "material", "pattern", "gender", "age_group"}
	for _, r := range rows {
		id, title := pick(r, "id", "item_id", "offer_id", "sku"), pick(r, "title", "name")
		if id == "" || title == "" {
			continue
		}
		price, ok := parsePrice(pick(r, "price"), pick(r, "currency", "price_currency"))
		if !ok {
			continue // a thing without a price cannot be bought by an agent
		}
		in := stockWord(cmp.Or(pick(r, "availability", "in_stock", "stock_status", "availability_status"), "in_stock"))
		at := map[string]string{}
		for _, k := range attrs {
			if v := r[k]; v != "" {
				at[strings.ToUpper(k[:1])+strings.ReplaceAll(k[1:], "_", " ")] = v
			}
		}
		sale, onSale := parsePrice(pick(r, "sale_price"), price.Currency)
		onSale = onSale && sale.Amount > 0 && sale.Amount < price.Amount && sale.Currency == price.Currency
		now := price
		if onSale {
			now = sale
		}
		key := cmp.Or(pick(r, "item_group_id", "group_id", "parent_id"), id)
		i, have := byID[idOut.Replace(key)]
		if !have {
			if len(items) >= FeedMost {
				break
			}
			p := Product{ID: idOut.Replace(key), Title: cmp.Or(pick(r, "item_group_title", "group_title"), title), Price: price}
			if u := pick(r, "link", "url", "product_url"); httpsPage(u) {
				p.URL = u
			}
			if u := pick(r, "image_link", "image_url", "image", "media"); httpsPage(u) {
				p.Image = u
			}
			if onSale {
				p.SalePrice = &sale
			}
			i = len(items)
			items, text = append(items, p), append(text, "")
			byID[p.ID] = i
		}
		p := &items[i]
		p.InStock = p.InStock || in
		if key != id || len(at) > 0 {
			p.Variants = append(p.Variants, Variant{ID: idOut.Replace(id), Attributes: at, Price: now, InStock: in})
			byID[idOut.Replace(id)] = i
		}
		text[i] += " " + searchable(strings.Join([]string{title, pick(r, "brand"), pick(r, "product_category", "product_type", "google_product_category", "category"), pick(r, "color", "colour"), pick(r, "size"), pick(r, "gtin", "mpn", "isbn")}, " "))
	}
	for i := range items { // one row that only names its own colour is a product, not a choice
		if len(items[i].Variants) == 1 && items[i].Variants[0].ID == items[i].ID {
			items[i].Attributes, items[i].Variants = items[i].Variants[0].Attributes, nil
		}
	}
	if len(items) == 0 {
		return nil, nil, nil, errors.New("no product with an id, a title and a price was found in the feed")
	}
	return items, text, byID, nil
}

// minorDigits is how many digits a currency has after its point (ISO 4217).
func minorDigits(cur string) int {
	switch strings.ToUpper(cur) {
	case "BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "UYI", "VND", "VUV", "XAF", "XOF", "XPF", "IRT", "IRR":
		return 0
	case "BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND":
		return 3
	}
	return 2
}

// parsePrice reads «79.99 EUR», «EUR 79.99», «€79,99», «1.299,00 €» or «79.99» beside its currency, in the smallest unit.
func parsePrice(s, cur string) (Money, bool) {
	var num strings.Builder
	var let strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9' || r == '.' || r == ',':
			num.WriteRune(r)
		case unicode.IsLetter(r):
			let.WriteRune(unicode.ToUpper(r))
		case r == '€':
			let.WriteString("EUR")
		case r == '£':
			let.WriteString("GBP")
		case r == '$' && let.Len() == 0:
			let.WriteString("USD")
		}
	}
	if c := let.String(); len(c) == 3 {
		cur = c
	}
	cur = strings.ToUpper(strings.TrimSpace(cur))
	n := strings.Trim(num.String(), ".,")
	if n == "" || len(cur) != 3 {
		return Money{}, false
	}
	// the last mark parts the cents when one or two digits follow it; every other mark only groups
	whole, cents := n, ""
	if i := strings.LastIndexAny(n, ".,"); i >= 0 && (len(n)-i-1 <= 2 || strings.Count(n, n[i:i+1]) == 1 && n[i] == '.' && minorDigits(cur) == 3) {
		whole, cents = n[:i], n[i+1:]
	}
	whole = strings.NewReplacer(".", "", ",", "").Replace(whole)
	d := minorDigits(cur)
	cents = (cents + "000")[:d]
	v, err := strconv.ParseInt(whole+cents, 10, 64)
	return Money{Amount: v, Currency: cur}, err == nil
}

// searchable is a text as it is searched: lower case, letters and digits alone.
func searchable(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// Search finds the products that hold the most of the words asked for; those in stock come first among equals.
func (f *Feed) Search(ctx context.Context, q string, limit int) ([]Product, error) {
	if err := f.read(ctx); err != nil {
		return nil, fmt.Errorf("%w: its product feed: %v", ErrUnavailable, err)
	}
	f.mu.Lock()
	items, text := f.items, f.text
	f.mu.Unlock()
	words := strings.Fields(searchable(q))
	if len(words) == 0 {
		return nil, nil
	}
	type hit struct{ i, score int }
	var hits []hit
	most := 0
	for i := range items {
		n := 0
		for _, w := range words {
			switch t := text[i]; {
			case strings.Contains(t+" ", " "+w+" "):
				n += 4
			case len(w) > 3 && strings.HasSuffix(w, "s") && strings.Contains(t+" ", " "+w[:len(w)-1]+" "):
				n += 4
			case len([]rune(w)) > 2 && strings.Contains(t, " "+w):
				n += 3
			}
		}
		if n > 0 {
			most = max(most, n)
			if items[i].InStock {
				n++
			}
			hits = append(hits, hit{i, n})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.score - a.score })
	var out []Product
	for _, h := range hits {
		if len(out) == limit || h.score < (most+1)/2 { // a thing that holds one word of four is noise beside one that holds all
			break
		}
		out = append(out, items[h.i])
	}
	return out, nil
}

// Product finds a product by its own id or by one of its variants'.
func (f *Feed) Product(ctx context.Context, id string) (*Product, error) {
	if err := f.read(ctx); err != nil {
		return nil, fmt.Errorf("%w: its product feed: %v", ErrUnavailable, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	pid, vid, _ := strings.Cut(id, ":")
	for _, k := range []string{pid, vid} {
		if i, has := f.byID[k]; k != "" && has {
			p := f.items[i]
			return &p, nil
		}
	}
	return nil, ErrNotFound
}
