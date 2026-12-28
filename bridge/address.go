package bridge

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/sefiddev/dcp/go/oa"
)

// The store's own address form (DCP §9, addresses.form, address-form@1). Every country writes an address its own
// way (a province and a city in Iran, a state and a ZIP code in the United States, a county in Britain), and every
// store ships to its own places under its own names, so the buyer chooses the region and the city from the store's
// list instead of typing them. A store with no addresses.form gets the plain typed form (defaultForm).

// AddressForm is address-form@1.
type AddressForm struct {
	Country   string        `json:"country,omitempty"`   // ISO 3166-1 alpha-2
	Countries []FormCountry `json:"countries,omitempty"` // where the store ships, when more than one
	Fields    []FormField   `json:"fields"`              // in the order a person fills them
	Places    []Place       `json:"places,omitempty"`    // the choose fields' tree: regions, then their cities
}

// FormCountry is one country the store ships to.
type FormCountry struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// FormField is one field of the form. Key is an address@1 key (region, city, line, postcode, recipient, phone) or
// the store's own; a Choose field takes a place: the first from Places, the next from the chosen place's places.
type FormField struct {
	Key      string `json:"key"`
	Label    string `json:"label,omitempty"`
	Required bool   `json:"required,omitempty"`
	Choose   bool   `json:"choose,omitempty"`
	Pattern  string `json:"pattern,omitempty"` // the whole value; checked after Persian and Arabic digits are read as 0-9
	Hint     string `json:"hint,omitempty"`
}

// Place is one region or city; the store is sent its ID when it has one, else its name.
type Place struct {
	Name   string  `json:"name"`
	ID     string  `json:"id,omitempty"`
	Places []Place `json:"places,omitempty"`
}

// defaultForm is the typed form for a store that publishes none: what addresses.add takes in §9.1.
var defaultForm = AddressForm{Fields: []FormField{
	{Key: "line", Required: true}, {Key: "city", Required: true}, {Key: "postcode"}, {Key: "recipient"},
}}

// Form is the store's address form for a country ("" for the store's own first), read once an hour; the plain
// typed form when the store has none or did not answer.
func (b *Bridge) Form(ctx context.Context, country string) AddressForm {
	country = strings.ToUpper(strings.TrimSpace(country))
	b.mu.Lock()
	if f, ok := b.forms[country]; ok && time.Since(f.at) < time.Hour {
		b.mu.Unlock()
		return f.form
	}
	b.mu.Unlock()
	form, ok := defaultForm, false
	if b.hasTool(ctx, "addresses.form") {
		var args any
		if country != "" {
			args = map[string]any{"country": country}
		}
		if e, err := b.call(ctx, "addresses.form", args, oa.CallOptions{}); err == nil {
			var f AddressForm
			if json.Unmarshal(e.Data, &f) == nil && f.usable() {
				form, ok = f, true
			}
		}
	}
	b.mu.Lock()
	if b.forms == nil || len(b.forms) > 300 {
		b.forms = map[string]cachedForm{}
	}
	if ok {
		b.forms[country] = cachedForm{form, time.Now(), true}
		if country == "" && form.Country != "" {
			b.forms[strings.ToUpper(form.Country)] = cachedForm{form, time.Now(), true} // the store's first country is the same form
		}
	} else if old, had := b.forms[country]; had && old.good {
		// a failed read keeps the last good form a minute more, never the bare default (bug 67)
		form = old.form
		b.forms[country] = cachedForm{old.form, time.Now().Add(-59 * time.Minute), true}
	} else {
		// a failed read is tried again in a minute, not an hour
		b.forms[country] = cachedForm{form, time.Now().Add(-59 * time.Minute), false}
	}
	b.mu.Unlock()
	return form
}

type cachedForm struct {
	form AddressForm
	at   time.Time
	good bool // the store's own form, not the default after a failure
}

// formKey is a field key the page can use as a name and an id: letters, digits, «_» and «-», at most 40.
var formKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`)

// usable says whether a store's form can take an address: keys well formed and not repeated, and the address's
// own core (line and city, which addresses.add needs) among them (bugs 62 and 71). Else the default form is used.
// reservedKeys are address@1's own words: a form field by one of these names would write over them (bug 627).
var reservedKeys = map[string]bool{"id": true, "label": true, "default": true, "save": true, "addressid": true}

func (f AddressForm) usable() bool {
	if len(f.Fields) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, fd := range f.Fields {
		if !formKey.MatchString(fd.Key) || seen[fd.Key] || reservedKeys[strings.ToLower(fd.Key)] {
			return false
		}
		seen[fd.Key] = true
	}
	return seen["line"] && seen["city"]
}

// get and set read and write an address by a form key; Extra holds the store's own keys.
func (a *Address) get(key string) string {
	switch key {
	case "region":
		return a.Region
	case "city":
		return a.City
	case "line":
		return a.Line
	case "postcode":
		return a.Postcode
	case "recipient":
		return a.Recipient
	case "phone":
		return a.Phone
	case "country":
		return a.Country
	}
	return a.Extra[key]
}

func (a *Address) set(key, v string) {
	switch key {
	case "region":
		a.Region = v
	case "city":
		a.City = v
	case "line":
		a.Line = v
	case "postcode":
		a.Postcode = v
	case "recipient":
		a.Recipient = v
	case "phone":
		a.Phone = v
	case "country":
		a.Country = v
	default:
		if a.Extra == nil {
			a.Extra = map[string]string{}
		}
		a.Extra[key] = v
	}
}

// Problem is what is wrong with an address against a form: the field, and how.
type Problem struct {
	Field FormField
	Kind  string // missing, choose, pattern; store: the store's own words in Text
	Text  string
}

// Fit checks an address against the form and gives it back with the store's own names for its places (a city an
// agent typed as «تهران» or «Tehran » becomes the list's «تهران»). A missing region is found from the city when
// the city is under one region only. The first problem stops it.
func (f AddressForm) Fit(a Address) (Address, *Problem) {
	if f.Country != "" && a.Country == "" {
		a.Country = f.Country
	}
	if f.Country != "" && !strings.EqualFold(strings.TrimSpace(a.Country), f.Country) {
		// the store answered with another country's form: its places would be read under the wrong country (bugs 64, 65)
		return a, &Problem{Field: FormField{Key: "country", Choose: true, Required: true}, Kind: "choose"}
	}
	level, chooses := f.Places, 0
	for i, fd := range f.Fields {
		v := strings.TrimSpace(a.get(fd.Key))
		if fd.Choose && len(level) > 0 {
			p := findPlace(level, v)
			if p == nil && v == "" && chooses == 0 {
				// the region left out: the next choose field's value under exactly one region
				if next := nextChoose(f.Fields[i+1:]); next != "" {
					if r := regionOf(level, strings.TrimSpace(a.get(next))); r != nil {
						p = r
					}
				}
			}
			if p == nil {
				if v == "" && !fd.Required {
					level = nil
					continue
				}
				return a, &Problem{Field: fd, Kind: map[bool]string{true: "missing", false: "choose"}[v == ""]}
			}
			a.set(fd.Key, p.Name)
			level, chooses = p.Places, chooses+1
			continue
		}
		if fd.Choose {
			level = nil // a choose field with no list left is typed
		}
		if v == "" {
			if fd.Required {
				return a, &Problem{Field: fd, Kind: "missing"}
			}
			continue
		}
		if fd.Key == "postcode" || fd.Key == "phone" {
			v = latinDigits(v)
		}
		a.set(fd.Key, v)
		if fd.Pattern != "" {
			if re, err := regexp.Compile(`^(?:` + fd.Pattern + `)$`); err == nil && !re.MatchString(latinDigits(v)) { // every field (bug 77)
				return a, &Problem{Field: fd, Kind: "pattern"}
			}
		}
	}
	return a, nil
}

// sendable is what addresses.add gets for a choose field: the place's id when it has one, else its name.
func (f AddressForm) sendable(a Address) map[string]string {
	out := map[string]string{}
	level := f.Places
	for _, fd := range f.Fields {
		v := a.get(fd.Key)
		if fd.Choose && len(level) > 0 {
			if p := findPlace(level, v); p != nil {
				v = p.Name
				if p.ID != "" {
					v = p.ID
				}
				level = p.Places
			} else {
				level = nil
			}
		}
		if v != "" {
			out[fd.Key] = v
		}
	}
	return out
}

func nextChoose(fs []FormField) string {
	for _, fd := range fs {
		if fd.Choose {
			return fd.Key
		}
	}
	return ""
}

func findPlace(level []Place, v string) *Place {
	if v == "" {
		return nil
	}
	for i := range level {
		if level[i].ID == v {
			return &level[i]
		}
	}
	k := fold(v)
	var found *Place
	for i := range level {
		if fold(level[i].Name) == k {
			if found != nil {
				return nil // two places by this name: the person chooses, nothing is guessed (bug 68)
			}
			found = &level[i]
		}
	}
	return found
}

// regionOf is the one region whose places hold this name; nil when none or more than one does.
func regionOf(regions []Place, city string) *Place {
	if city == "" {
		return nil
	}
	var found *Place
	for i := range regions {
		if findPlace(regions[i].Places, city) != nil {
			if found != nil {
				return nil
			}
			found = &regions[i]
		}
	}
	return found
}

// fold is a name as people type it: case, spaces, the zero-width non-joiner and the Arabic forms of «ی» and «ک»
// set aside.
var folder = strings.NewReplacer("‌", " ", "‏", "", "‎", "", "ي", "ی", "ى", "ی", "ك", "ک", "ة", "ه", "أ", "ا", "إ", "ا")

func fold(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(folder.Replace(s))), " ")
}

var latin = strings.NewReplacer("۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
	"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9")

func latinDigits(s string) string { return latin.Replace(s) }

// hasTool says whether the store lists this tool (its tools/list, read once an hour).
func (b *Bridge) hasTool(ctx context.Context, name string) bool {
	for _, t := range b.toolDefs(ctx) {
		if t.Name == name {
			return true
		}
	}
	return false
}

// toolDefs is the store's tools/list, read once an hour (a minute after a failure).
func (b *Bridge) toolDefs(ctx context.Context) []oa.ToolDef {
	if b.Source != nil {
		return nil
	}
	b.mu.Lock()
	if time.Since(b.toolsAt) < time.Hour {
		t := b.toolList
		b.mu.Unlock()
		return t
	}
	b.mu.Unlock()
	var defs []oa.ToolDef
	at := time.Now()
	site, err := b.Client.Discover(ctx, b.Store)
	if err == nil {
		var list oa.ToolList
		if list, err = b.Client.Tools(ctx, site); err == nil {
			defs = list.Tools
		}
	}
	if err != nil {
		at = at.Add(-59 * time.Minute)
	}
	b.mu.Lock()
	b.toolList, b.toolsAt = defs, at
	b.mu.Unlock()
	return defs
}
