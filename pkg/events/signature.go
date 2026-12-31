package events

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Headers of a webhook delivery
const (
	HeaderSignature = "NoEMR-Signature"
	HeaderEventID   = "NoEMR-Event-Id"
	HeaderEventType = "NoEMR-Event-Type"
)

// DefaultTolerance is how old a delivery's signature may be
const DefaultTolerance = 5 * time.Minute

// ErrInvalidSignature is returned for a delivery that was not signed with the
// webhook's secret, was altered, or is too old
var ErrInvalidSignature = errors.New("events: invalid webhook signature")

// Sign returns the NoEMR-Signature header for body: "t=<unix>,v1=<hex>", where
// v1 is HMAC-SHA256(secret, "<unix>." + body)
func Sign(secret string, at time.Time, body []byte) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac(secret, ts, body))
}

func mac(secret, ts string, body []byte) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	return m.Sum(nil)
}

// VerifySignature authenticates a webhook delivery. Pass the raw request body
// exactly as received, before any JSON decoding. A tolerance of 0 uses
// DefaultTolerance.
func VerifySignature(secret, header string, body []byte, now time.Time, tolerance time.Duration) error {
	if secret == "" {
		return fmt.Errorf("%w: no secret configured", ErrInvalidSignature)
	}
	if tolerance <= 0 {
		tolerance = DefaultTolerance
	}
	var ts string
	var sigs [][]byte
	for _, part := range strings.Split(header, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch name {
		case "t":
			ts = value
		case "v1":
			if b, err := hex.DecodeString(value); err == nil {
				sigs = append(sigs, b)
			}
		}
	}
	unix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: malformed header", ErrInvalidSignature)
	}
	if age := now.Sub(time.Unix(unix, 0)); age > tolerance || age < -tolerance {
		return fmt.Errorf("%w: timestamp outside tolerance", ErrInvalidSignature)
	}
	want := mac(secret, ts, body)
	for _, sig := range sigs {
		if hmac.Equal(sig, want) {
			return nil
		}
	}
	return ErrInvalidSignature
}
