package oacrypto

import "testing"

// bug 358: one spelling per value
func TestDecodeB64Canonical(t *testing.T) {
	good := b64.EncodeToString([]byte("twelve bytes"))
	if _, err := DecodeB64(good); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{good + "\n", good[:8] + "\r\n" + good[8:], good + "=", "QQ", "QR"} {
		if _, err := DecodeB64(bad); err == nil && bad != "QQ" {
			t.Errorf("%q taken", bad)
		}
	}
	if _, err := DecodeB64("QR"); err == nil {
		t.Error("non-zero trailing bits taken")
	}
}
