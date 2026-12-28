// Package totp makes and checks the codes of authenticator apps: TOTP as
// in RFC 6238, with SHA-1, 6 digits and steps of 30 seconds. Those are the
// only parameters that every app supports.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // Apps expect it, and HMAC does not need collision resistance.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// Digits is the length of a code.
	Digits = 6
	// stepSeconds is how long a code is the current one.
	stepSeconds = 30
	// tolerance is by how many steps the clocks may differ. More would
	// give those who guess more codes to hit.
	tolerance = 1
	// secretBytes is what RFC 4226 recommends.
	secretBytes = 20
)

// Secret is what the app and mikao share.
type Secret [secretBytes]byte

// NewSecret returns a random secret.
func NewSecret() Secret {
	var s Secret
	_, _ = rand.Read(s[:]) // It never fails.
	return s
}

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// Text returns the secret as people type it into an app.
func (s Secret) Text() string { return encoding.EncodeToString(s[:]) }

// ParseSecret reads what Text returns. Its error does not quote the text.
func ParseSecret(text string) (Secret, error) {
	decoded, err := encoding.DecodeString(text)
	if err != nil || len(decoded) != secretBytes {
		return Secret{}, errors.New("not a secret of an authenticator app")
	}
	return Secret(decoded), nil
}

// Step returns the number of the time step that a time is in.
func Step(at time.Time) int64 { return at.Unix() / stepSeconds }

// Code returns the code of a time step.
func (s Secret) Code(step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step)) //nolint:gosec // Steps are positive since 1970.
	mac := hmac.New(sha1.New, s[:])
	_, _ = mac.Write(counter[:]) // It never fails.
	sum := mac.Sum(nil)
	// Four bytes from a place that the last ones tell, without the sign.
	offset := sum[len(sum)-1] & 0x0f
	number := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff
	return fmt.Sprintf("%0*d", Digits, number%1_000_000)
}

// Match looks for the step whose code this is, among those around now that
// come after the last one that was accepted. The time it takes does not
// depend on the code.
func (s Secret) Match(code string, now time.Time, last int64) (step int64, ok bool) {
	current := Step(now)
	for candidate := current - tolerance; candidate <= current+tolerance; candidate++ {
		equal := subtle.ConstantTimeCompare([]byte(s.Code(candidate)), []byte(code)) == 1
		// If two steps have the same code, the later one counts, or the
		// code would work twice.
		if equal && candidate > last {
			step, ok = candidate, true
		}
	}
	return step, ok
}

// URI returns what the QR code for an app holds. The app shows the issuer
// and the account.
func (s Secret) URI(issuer, account string) string {
	// Neither may have a colon, which separates them.
	issuer = strings.ReplaceAll(issuer, ":", "-")
	account = strings.ReplaceAll(account, ":", "-")
	// Apps show a plus sign as such, so spaces need the other escape.
	query := "secret=" + s.Text() + "&issuer=" + escape(issuer)
	return "otpauth://totp/" + escape(issuer) + ":" + escape(account) + "?" + query
}

func escape(text string) string {
	return strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}
