package bridge

import "testing"

// bug 461: store text cannot reorder the page
func TestPageDropsBidiControls(t *testing.T) {
	d := pageData{Title: "Shop\u202e", Lines: []pageLine{{Title: "Book \u2067x\u2069"}}, Fields: []pageField{{Label: "City\u202d", Options: []pageOpt{{Label: "\u202bTehran"}}}}}
	d.clean()
	if d.Title != "Shop" || d.Lines[0].Title != "Book x" || d.Fields[0].Label != "City" || d.Fields[0].Options[0].Label != "Tehran" {
		t.Fatalf("%+v", d)
	}
}
