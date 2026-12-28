package bridge

import "testing"

// bugs 62, 64, 68, 71, 77: the address form checks
func TestAddressFormFixes(t *testing.T) {
	if (AddressForm{Fields: []FormField{{Key: "postcode"}}}).usable() {
		t.Fatal("a form without line and city was used")
	}
	if (AddressForm{Fields: []FormField{{Key: "line"}, {Key: "city"}, {Key: "line"}}}).usable() {
		t.Fatal("a repeated key was used")
	}
	if (AddressForm{Fields: []FormField{{Key: "line"}, {Key: "city"}, {Key: `x" onfocus`}}}).usable() {
		t.Fatal("a key the page cannot use was used")
	}
	if !(AddressForm{Fields: []FormField{{Key: "line"}, {Key: "city"}, {Key: "house_no"}}}).usable() {
		t.Fatal("a good form refused")
	}
	f := AddressForm{Country: "IR", Fields: []FormField{{Key: "city", Choose: true, Required: true}, {Key: "line", Required: true}, {Key: "plaque", Pattern: `[0-9]+`}},
		Places: []Place{{Name: "آستارا", ID: "1"}, {Name: "آستارا ", ID: "2"}, {Name: "تهران", ID: "3"}}}
	if _, p := f.Fit(Address{Country: "DE", City: "تهران", Line: "x"}); p == nil || p.Field.Key != "country" {
		t.Fatalf("another country's form: %+v", p)
	}
	if _, p := f.Fit(Address{City: "آستارا", Line: "x"}); p == nil || p.Kind != "choose" {
		t.Fatalf("a name of two places was guessed: %+v", p)
	}
	a := Address{City: "تهران", Line: "x"}
	a.set("plaque", "۱۲")
	if _, p := f.Fit(a); p != nil {
		t.Fatalf("Persian digits in a store field: %+v", p)
	}
}
