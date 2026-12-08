// Package oacrypto is Open Action's security layer (spec §4): hybrid identity signatures (Ed25519 and ML-DSA-65),
// the session handshake (X25519 and ML-KEM-768, HKDF-SHA-384), sealed messages (AES-256-GCM) and canonical JSON.
//
// Post-quantum first, never stuck: a party without the post-quantum keys still works classically, and the downgrade
// guard refuses a classic session when both sides could do better. Standard library only (Go 1.27).
package oacrypto
