// Package llm errors. Every error returned by the model layer is
// either a sentinel from this file or wraps one of them so callers
// can use errors.Is for control flow. Wrapped errors preserve the
// underlying cause for diagnostics.
package llm

import "errors"

// ErrCloudForbidden is returned when a case or policy refuses a
// cloud-backed model. The two most common triggers are:
//
//   - the case has Sensitivity == "confidential" (the resolver
//     refuses cloud regardless of any opt-in flag), and
//   - the case has AllowCloud == false but the resolved model is
//     a cloud model.
//
// Operators do not see a way to opt out of these checks: the rule
// lives in the resolver so every entry point enforces it the same
// way.
var ErrCloudForbidden = errors.New("llm: cloud model is forbidden for this case")

// ErrModelUnavailable is returned when the resolver or provider
// cannot map a model name to a usable endpoint. The most common
// trigger is a misconfigured agent definition (empty model name).
var ErrModelUnavailable = errors.New("llm: model is unavailable")

// ErrProviderUnreachable wraps the underlying transport failure
// when the provider HTTP endpoint cannot be reached. The original
// error is preserved through %w so callers can use errors.Unwrap
// for diagnostics.
var ErrProviderUnreachable = errors.New("llm: provider is unreachable")

// ErrCloudNotConfigured is returned when a case requests a cloud
// model but the operator has not configured OLLAMA_CLOUD_URL. The
// error is distinct from ErrCloudForbidden so the UI can surface
// "enable cloud in config" as a different remediation step than
// "this case is too sensitive for cloud".
var ErrCloudNotConfigured = errors.New("llm: cloud endpoint is not configured")

// ErrInvalidResponse is returned when a provider returns a payload
// that the model layer cannot decode (malformed JSON, missing
// required fields). It wraps the underlying decode error so logs
// keep the original message.
var ErrInvalidResponse = errors.New("llm: invalid provider response")

// IsForbidden reports whether err is a "you may not do that" class
// of error. It is a thin convenience for call sites that want to
// surface 403-style outcomes without enumerating the sentinels.
func IsForbidden(err error) bool {
	return errors.Is(err, ErrCloudForbidden)
}

// IsUnavailable reports whether err means the model is known but
// not reachable or resolvable.
func IsUnavailable(err error) bool {
	return errors.Is(err, ErrModelUnavailable) || errors.Is(err, ErrCloudNotConfigured)
}
