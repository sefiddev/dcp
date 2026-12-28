package oacrypto

import (
	"strings"
	"testing"
	"time"
)

// bug 972: deep nesting is refused; bug 971: many keys stay linear and duplicates are still found
func TestCheckJSONDepthAndManyKeys(t *testing.T) {
	if CheckJSON([]byte(strings.Repeat("[", 65)+strings.Repeat("]", 65))) == nil {
		t.Fatal("65 deep passed")
	}
	if err := CheckJSON([]byte(strings.Repeat("[", 64) + strings.Repeat("]", 64))); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i < 60000; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"k` + strings.Repeat("x", i%7) + itoa(i) + `":1`)
	}
	start := time.Now()
	if err := CheckJSON([]byte(b.String() + "}")); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("quadratic")
	}
	if CheckJSON([]byte(b.String()+`,"k0":2}`)) == nil {
		t.Fatal("duplicate after 32 keys missed")
	}
}

func itoa(i int) string {
	s := ""
	for {
		s = string(rune('0'+i%10)) + s
		if i /= 10; i == 0 {
			return s
		}
	}
}
