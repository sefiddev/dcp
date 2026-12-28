package news

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// Web Push to a person's own browser or phone, with no app of ours and no agent in between: RFC 8030 (the request),
// RFC 8291 and RFC 8188 (the encryption), RFC 8292 (VAPID, who is sending). Only the person's browser can read it.

// PushSubscription is what the browser gave the business's page (PushSubscription.toJSON()).
type PushSubscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// VAPID is the business's own push key (P-256) and where a push service can reach a person about it (mailto: or https:).
type VAPID struct {
	Key     *ecdsa.PrivateKey
	Contact string
}

// maxPushRecord is what every push service must take (RFC 8030 §7.2): 4096 bytes of body, 3993 of them plain text.
const maxPushText = 3993

type pushText struct {
	WebPush      int      `json:"web_push"` // 8030: the Declarative Web Push form, shown with no service worker
	Notification pushShow `json:"notification"`
	JWS          string   `json:"dcp_jws,omitempty"`
}

type pushShow struct {
	Title    string `json:"title"`
	Lang     string `json:"lang,omitempty"`
	Navigate string `json:"navigate"`
	Tag      string `json:"tag"`
}

// WebPush is the news for one browser. It shows the sentence and opens the news's link, so a link is needed. The signed
// envelope travels inside when it fits; when it does not, the notification goes without it.
func WebPush(e Envelope, sub PushSubscription, who VAPID, now time.Time) (Message, error) {
	if err := e.ready(); err != nil {
		return Message{}, err
	}
	if e.URL == "" {
		return Message{}, errors.New("dcp news: a push opens a page, so the news needs a url")
	}
	p := pushText{WebPush: 8030, Notification: pushShow{Title: e.Text, Lang: e.Lang, Navigate: e.URL, Tag: e.ID}, JWS: e.JWS}
	plain, err := json.Marshal(p)
	if err != nil {
		return Message{}, err
	}
	if len(plain) > maxPushText {
		p.JWS = ""
		if plain, err = json.Marshal(p); err != nil {
			return Message{}, err
		}
	}
	eph, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return Message{}, err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	body, err := pushSeal(plain, sub, eph, salt)
	if err != nil {
		return Message{}, err
	}
	auth, err := vapidHeader(sub.Endpoint, who, now)
	if err != nil {
		return Message{}, err
	}
	m := Message{Method: http.MethodPost, URL: sub.Endpoint, Body: body, Header: http.Header{}}
	m.Header.Set("Content-Type", "application/octet-stream")
	m.Header.Set("Content-Encoding", "aes128gcm")
	m.Header.Set("TTL", strconv.Itoa(int((24 * time.Hour).Seconds())))
	m.Header.Set("Urgency", "normal")
	m.Header.Set("Topic", pushTopic(e.ID)) // a retry replaces the one still waiting, so a phone shows it once
	m.Header.Set("Authorization", auth)
	return m, nil
}

// pushTopic is at most 32 base64url characters (RFC 8030 §5.4), always the same for one piece of news.
func pushTopic(id string) string {
	h := sha256.Sum256([]byte(id))
	return base64.RawURLEncoding.EncodeToString(h[:24])
}

func unb64url(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// pushSeal is RFC 8291: one aes128gcm record for the browser's key.
func pushSeal(plain []byte, sub PushSubscription, eph *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	pub, err1 := unb64url(sub.Keys.P256dh)
	auth, err2 := unb64url(sub.Keys.Auth)
	if err1 != nil || err2 != nil || len(auth) != 16 {
		return nil, errors.New("dcp news: bad push subscription keys")
	}
	ua, err := ecdh.P256().NewPublicKey(pub)
	if err != nil {
		return nil, errors.New("dcp news: bad push subscription keys")
	}
	if len(plain) > maxPushText {
		return nil, errors.New("dcp news: too long for a push")
	}
	secret, err := eph.ECDH(ua)
	if err != nil {
		return nil, err
	}
	as := eph.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, secret, auth, "WebPush: info\x00"+string(ua.Bytes())+string(as), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, 4096)
	out = append(out, byte(len(as)))
	out = append(out, as...)
	return gcm.Seal(out, nonce, append(append([]byte{}, plain...), 2), nil), nil // 2: the last record
}

// vapidHeader is RFC 8292: a JWT for this push service, good for 12 hours.
func vapidHeader(endpoint string, who VAPID, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || who.Key == nil || (!strings.HasPrefix(who.Contact, "mailto:") && !strings.HasPrefix(who.Contact, "https://")) {
		return "", errors.New("dcp news: a push needs the business's P-256 key and a contact")
	}
	pub, err := who.Key.PublicKey.ECDH()
	if err != nil || len(pub.Bytes()) != 65 {
		return "", errors.New("dcp news: the push key is P-256")
	}
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": who.Contact})
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: who.Key}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return "", err
	}
	obj, err := s.Sign(claims)
	if err != nil {
		return "", err
	}
	jwt, err := obj.CompactSerialize()
	return "vapid t=" + jwt + ", k=" + base64.RawURLEncoding.EncodeToString(pub.Bytes()), err
}
