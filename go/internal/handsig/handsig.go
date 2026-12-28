// Package handsig signs a request in DCP's RFC 9421 profile by hand, from the RFC's text and no library: for test
// vectors and for «dcp check», which needs signatures that are wrong in one chosen way. A real agent uses
// oa.SignRequest.
package handsig

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/sefiddev/dcp/go/oacrypto"
)

// Fields are what DCP's profile covers, in its order.
var Fields = []string{"@method", "@authority", "@path", "content-digest", "signature-agent"}

// Spec is one signature to make; the zero value of Life, Fields and Tag is the profile's own.
type Spec struct {
	Key             *oacrypto.Identity
	Agent           string // the signer's document URL
	Authority, Path string
	Body            string
	Created, Life   int64
	Fields          []string
	Extra, Tag      string // parameters added before the tag, and the tag
}

// Digest is a Content-Digest value.
func Digest(body string) string {
	d := sha256.Sum256([]byte(body))
	return "sha-256=:" + base64.StdEncoding.EncodeToString(d[:]) + ":"
}

// Sign gives the headers (lower-case names) of a POST and the signature base they were made from.
func Sign(s Spec) (headers map[string]string, base string) {
	if s.Life == 0 {
		s.Life = 60
	}
	if s.Fields == nil {
		s.Fields = Fields
	}
	if s.Tag == "" {
		s.Tag = "dcp"
	}
	h := map[string]string{"content-type": "application/json", "content-digest": Digest(s.Body), "signature-agent": `"` + s.Agent + `"`}
	v := map[string]string{"@method": "POST", "@authority": strings.ToLower(s.Authority), "@path": s.Path, "content-digest": h["content-digest"], "signature-agent": h["signature-agent"]}
	params := fmt.Sprintf(`("%s");created=%d;expires=%d;keyid="%s"%s;tag="%s"`, strings.Join(s.Fields, `" "`), s.Created, s.Created+s.Life, s.Key.Public().JWK().Kid, s.Extra, s.Tag)
	var b strings.Builder
	for _, f := range s.Fields {
		b.WriteString(`"` + f + `": ` + v[f] + "\n")
	}
	b.WriteString(`"@signature-params": ` + params)
	h["signature-input"] = "sig1=" + params
	h["signature"] = "sig1=:" + base64.StdEncoding.EncodeToString(ed25519.Sign(s.Key.Ed25519(), []byte(b.String()))) + ":"
	return h, b.String()
}
