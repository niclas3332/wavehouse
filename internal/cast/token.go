package cast

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// A Chromecast fetches the song itself, without the user's session: the URL
// carries a signed token for one track that is valid for a few hours.

// StreamValid is how long a stream URL works.
const StreamValid = 6 * time.Hour

var errBadToken = errors.New("invalid or expired stream token")

// SignStream returns the token for a track that is valid until exp.
func SignStream(secret []byte, trackID string, exp time.Time) string {
	body := base64.RawURLEncoding.EncodeToString([]byte(trackID + "|" + strconv.FormatInt(exp.Unix(), 10)))
	return body + "." + base64.RawURLEncoding.EncodeToString(mac(secret, body))
}

// VerifyStream checks a token and returns its track id.
func VerifyStream(secret []byte, token string, now time.Time) (string, error) {
	body, sig, ok := strings.Cut(token, ".")
	if !ok {
		return "", errBadToken
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, mac(secret, body)) {
		return "", errBadToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return "", errBadToken
	}
	id, expS, ok := strings.Cut(string(raw), "|")
	exp, err := strconv.ParseInt(expS, 10, 64)
	if !ok || err != nil || id == "" || now.After(time.Unix(exp, 0)) {
		return "", errBadToken
	}
	return id, nil
}

func mac(secret []byte, body string) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(body))
	return h.Sum(nil)
}
