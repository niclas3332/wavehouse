// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

// Changed for wavehouse: only the credentials and their JSON form are kept; the encrypted file store
// (DPAPI/Keychain) was left out, wavehouse keeps pairings in its database.

// Package creds carries the HAP long-term pairing credentials.
package creds

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Secret is a long-term key. Every formatting verb redacts it, so a stray
// log line or error message cannot print the key.
type Secret []byte

// Format makes %v, %s, %x, and %q all print [redacted].
func (s Secret) Format(f fmt.State, verb rune) {
	_, _ = f.Write([]byte("[redacted]"))
}

// Credentials are the long-term keys from a successful HAP pairing. LTSK is
// our secret, LTPK the receiver's public key, ATVID the receiver's pairing
// identifier, and ClientID our pairing UUID.
type Credentials struct {
	ATVID    []byte `json:"-"`
	ClientID string `json:"-"`
	LTPK     []byte `json:"-"`
	LTSK     Secret `json:"-"`
}

type wireCreds struct {
	ATVID    string `json:"atvId"`
	ClientID string `json:"clientId"`
	LTPK     string `json:"ltpk"`
	LTSK     string `json:"ltsk"`
}

// Marshal renders the compact JSON the C++ sender and this program share.
func Marshal(c Credentials) string {
	b, _ := json.Marshal(wireCreds{
		ATVID:    hex.EncodeToString(c.ATVID),
		ClientID: c.ClientID,
		LTPK:     hex.EncodeToString(c.LTPK),
		LTSK:     hex.EncodeToString(c.LTSK),
	})
	return string(b)
}

// Parse reads the shared credentials JSON. It rejects malformed hex and
// missing fields.
func Parse(text string) (Credentials, bool) {
	if text == "" {
		return Credentials{}, false
	}
	var w wireCreds
	if err := json.Unmarshal([]byte(text), &w); err != nil {
		return Credentials{}, false
	}
	atv, err1 := hex.DecodeString(w.ATVID)
	ltpk, err2 := hex.DecodeString(w.LTPK)
	ltsk, err3 := hex.DecodeString(w.LTSK)
	if err1 != nil || err2 != nil || err3 != nil || w.ClientID == "" {
		return Credentials{}, false
	}
	return Credentials{ATVID: atv, ClientID: w.ClientID, LTPK: ltpk, LTSK: Secret(ltsk)}, true
}
