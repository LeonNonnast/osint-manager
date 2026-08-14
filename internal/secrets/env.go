package secrets

import "os"

// lookupEnv is a thin wrapper around os.LookupEnv so tests can swap
// the source without touching the env. Production callers get the
// real environment; tests pass a closure that returns canned
// values via SetLookupEnv (which must be called from tests only).
var lookupEnv = os.LookupEnv

// SetLookupEnv replaces the package-private env source. The
// previous value is returned so callers can restore it via
// defer. Intended for use in tests only.
func SetLookupEnv(fn func(string) (string, bool)) func(string) (string, bool) {
	prev := lookupEnv
	if fn == nil {
		lookupEnv = os.LookupEnv
	} else {
		lookupEnv = fn
	}
	return prev
}
