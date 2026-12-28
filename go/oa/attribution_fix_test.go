package oa

import "testing"

// bug 283: a retry that adds, drops or corrects attribution is the same call
func TestArgsHashLeavesOutAttribution(t *testing.T) {
	a := argsHash("checkout.start", []byte(`{"addressId":"a1","attribution":{"provider":"x"}}`))
	b := argsHash("checkout.start", []byte(`{ "addressId": "a1" }`))
	c := argsHash("checkout.start", []byte(`{"attribution":{"provider":"y"},"addressId":"a1"}`))
	d := argsHash("checkout.start", []byte(`{"addressId":"a2"}`))
	if a != b || b != c || a == d {
		t.Fatal("attribution changed the call, or the address did not")
	}
}

// bug 236: no arguments, null and {} are one call
func TestArgsHashEmptyForms(t *testing.T) {
	if argsHash("x", nil) != argsHash("x", []byte("null")) || argsHash("x", nil) != argsHash("x", []byte(" {} ")) {
		t.Fatal("empty arguments hash differently")
	}
}
