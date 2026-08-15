// Package handlers — id generator.
//
// The handler layer needs short, opaque, unique identifiers for
// newly created resources. We use crypto/rand to generate 16
// bytes of randomness and hex-encode them so the result is
// URL-safe and self-contained. Tests override Server.NewID to
// produce stable values.
package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// randomHex returns a lowercase hex string of n random bytes.
// On entropy failure (effectively never) it falls back to a
// hex-encoded timestamp so the system never produces an empty
// identifier.
func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		ts := time.Now().UTC().Format("20060102T150405.000")
		return "fallback-" + hex.EncodeToString([]byte(ts))
	}
	return hex.EncodeToString(buf)
}
