// Package news is how a business tells what changed to a side that does not speak DCP (spec §15): one signed envelope,
// and carriers that put it into the shape the other side already reads. A carrier builds a message and changes nothing
// about the news; Sender delivers it.
package news

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sefiddev/dcp/go/oa"
	"github.com/sefiddev/dcp/go/oacrypto"
)

// Version is the envelope's "news" member.
const Version = "1"

// Who may read a piece of news.
const (
	Public  = "public"  // about the shop: anyone may read it
	Private = "private" // about one person's order or request: only that person and their agent
)

// Well-known types (spec Appendix B, a list that only grows).
const (
	ProductBack    = "product.back_in_stock"
	ProductPrice   = "product.price_changed"
	ProductChanged = "product.changed"
	OrderChanged   = "order.changed"
	PaymentResult  = "payment.result"
	RequestAnswer  = "request.answered"
	MessageToBuyer = "message"
)

// Limits every reader may count on.
const (
	MaxText     = 500       // characters of Text
	MaxEnvelope = 64 * 1024 // bytes of the whole envelope
)

// About names the one thing a piece of news is about.
type About struct {
	Kind string `json:"kind"` // "product", "order", "request", or the business's own
	ID   string `json:"id"`   // the business's own id of it, the one its tools take
}

// Envelope is news@1: what changed, of which thing, when, under an id used once, with a link for a person, signed.
type Envelope struct {
	News     string          `json:"news"`
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	About    About           `json:"about"`
	Time     string          `json:"time"` // RFC 3339, when it happened
	From     string          `json:"from"` // the business's own discovery document, where its key is
	Audience string          `json:"audience"`
	Text     string          `json:"text"` // one plain sentence for a person
	Lang     string          `json:"lang,omitempty"`
	URL      string          `json:"url,omitempty"`  // the business's page about it
	Data     json.RawMessage `json:"data,omitempty"` // the thing as it is now, in its DCP type
	JWS      string          `json:"jws,omitempty"`  // the business's signature over all of the above (typ dcp-news+jws)
}

// ErrNews is an envelope that does not hold: not signed by this business, changed, or not in the shape.
var ErrNews = errors.New("dcp news: refused")

var (
	idForm   = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	typeForm = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+){0,7}$`)
	langForm = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)
)

// NewID is a fresh id: 128 random bits.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "n_" + base64.RawURLEncoding.EncodeToString(b[:])
}

// Check says what is wrong with an envelope's shape, or nil.
func (e Envelope) Check() error {
	bad := func(what string) error { return fmt.Errorf("%w: %s", ErrNews, what) }
	switch {
	case e.News != Version:
		return bad("news is not \"1\"")
	case !idForm.MatchString(e.ID):
		return bad("id is 8 to 64 letters, digits, - or _")
	case !typeForm.MatchString(e.Type) || len(e.Type) > 100:
		return bad("type is lower-case words joined by dots")
	case e.About.Kind == "" || e.About.ID == "" || len(e.About.Kind) > 64 || len(e.About.ID) > 256:
		return bad("about names one thing by kind and id")
	case e.Audience != Public && e.Audience != Private:
		return bad("audience is public or private")
	case strings.TrimSpace(e.Text) == "" || utf8.RuneCountInString(e.Text) > MaxText || !oneLine(e.Text):
		return bad("text is one plain line of at most 500 characters")
	case e.Lang != "" && !langForm.MatchString(e.Lang):
		return bad("lang is a language tag")
	}
	if _, err := time.Parse(time.RFC3339, e.Time); err != nil {
		return bad("time is RFC 3339")
	}
	if oa.CheckFetchURL(e.From) != nil {
		return bad("from is the business's document, https")
	}
	if e.URL != "" && oa.CheckFetchURL(e.URL) != nil {
		return bad("url is https")
	}
	if len(e.Data) > 0 {
		var m map[string]json.RawMessage
		if json.Unmarshal(e.Data, &m) != nil || m == nil {
			return bad("data is an object")
		}
	}
	return nil
}

// oneLine refuses control characters, so the text can stand in a header, a title or a line of a log, and the invisible
// direction marks that make a line read as another.
func oneLine(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return false
		}
	}
	return true
}

// signedBytes are what the signature covers: the canonical JSON (spec §4.6) of the envelope without "jws".
func signedBytes(e Envelope) ([]byte, error) {
	e.JWS = ""
	return oacrypto.CanonicalOf(e)
}

// Sign fills News, ID and Time when they are empty, checks the shape and signs as the business.
func Sign(e Envelope, id *oacrypto.Identity, now time.Time) (Envelope, error) {
	if id == nil {
		return e, errors.New("dcp news: signing needs the business's identity")
	}
	if e.News == "" {
		e.News = Version
	}
	if e.ID == "" {
		e.ID = NewID()
	}
	if e.Time == "" {
		e.Time = now.UTC().Format(time.RFC3339)
	}
	if err := e.Check(); err != nil {
		return e, err
	}
	body, err := signedBytes(e)
	if err != nil {
		return e, err
	}
	if len(body) > MaxEnvelope/3 { // the signature carries the body once more, in base64
		return e, fmt.Errorf("%w: too large; send the id and let the reader ask", ErrNews)
	}
	e.JWS, err = oa.SignJWS(id, body, oa.TypNews)
	return e, err
}

// Verify reads an envelope and checks it against the Ed25519 key of the business at from: the caller knows whom it
// expects news from, and an envelope that names another business is refused however well it is signed.
func Verify(raw []byte, from string, key ed25519.PublicKey) (Envelope, error) {
	var e Envelope
	if len(raw) > MaxEnvelope || oacrypto.CheckJSON(raw) != nil || json.Unmarshal(raw, &e) != nil {
		return Envelope{}, fmt.Errorf("%w: not an envelope", ErrNews)
	}
	if e.From != from {
		return Envelope{}, fmt.Errorf("%w: it is from another business", ErrNews)
	}
	if err := e.Check(); err != nil {
		return Envelope{}, err
	}
	signed, err := oa.VerifyJWS(e.JWS, key, oa.TypNews)
	if err != nil {
		return Envelope{}, fmt.Errorf("%w: signature", ErrNews)
	}
	// compared over the bytes received, so a field this version does not know is still covered
	body, err := oacrypto.CanonicalWithout(raw, "jws")
	if err != nil || string(body) != string(signed) {
		return Envelope{}, fmt.Errorf("%w: it was changed after it was signed", ErrNews)
	}
	return e, nil
}

// VerifyJWS reads the envelope out of its signature alone, for a carrier that brought only that (Web Push).
func VerifyJWS(jws, from string, key ed25519.PublicKey) (Envelope, error) {
	signed, err := oa.VerifyJWS(jws, key, oa.TypNews)
	if err != nil {
		return Envelope{}, fmt.Errorf("%w: signature", ErrNews)
	}
	var e Envelope
	if oacrypto.CheckJSON(signed) != nil || json.Unmarshal(signed, &e) != nil || e.From != from {
		return Envelope{}, fmt.Errorf("%w: not this business's", ErrNews)
	}
	if err := e.Check(); err != nil {
		return Envelope{}, err
	}
	e.JWS = jws
	return e, nil
}

func (e Envelope) at() time.Time {
	t, _ := time.Parse(time.RFC3339, e.Time)
	return t
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// ready is what every carrier asks first: a whole, signed envelope.
func (e Envelope) ready() error {
	if err := e.Check(); err != nil {
		return err
	}
	if e.JWS == "" {
		return fmt.Errorf("%w: not signed", ErrNews)
	}
	return nil
}
