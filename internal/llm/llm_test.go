package llm

import (
	"errors"
	"testing"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// TestIsCloudModel pins the convention: only the trailing
// ":cloud" tag opts a model in to the cloud endpoint. The check
// is intentionally lexical so an operator can route a model
// without code changes.
func TestIsCloudModel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		model string
		want  bool
	}{
		{"llama3.1", false},
		{"llama3.1:cloud", true},
		{"qwen2.5:cloud", true},
		{":cloud", true},
		{"cloud", false},
		{"llama3.1:cloudx", false}, // not the canonical suffix
		{"", false},
	}
	for _, tc := range cases {
		if got := IsCloudModel(tc.model); got != tc.want {
			t.Errorf("IsCloudModel(%q) = %v, want %v", tc.model, got, tc.want)
		}
	}
}

// TestStripCloudSuffix is the inverse property: stripping a
// model that already opts in to cloud returns the bare name;
// stripping a local model returns it unchanged.
func TestStripCloudSuffix(t *testing.T) {
	t.Parallel()
	if got := StripCloudSuffix("llama3.1:cloud"); got != "llama3.1" {
		t.Errorf("StripCloudSuffix(llama3.1:cloud) = %q, want %q", got, "llama3.1")
	}
	if got := StripCloudSuffix("llama3.1"); got != "llama3.1" {
		t.Errorf("StripCloudSuffix(llama3.1) = %q, want unchanged", got)
	}
}

// TestSensitivityForCase documents the nil-safety contract:
// nil pointers and empty-string sensitivities both default to
// Normal. The resolver relies on this for every call so the
// test is intentionally tight.
func TestSensitivityForCase(t *testing.T) {
	t.Parallel()
	if got := SensitivityForCase(nil); got != models.CaseSensitivityNormal {
		t.Errorf("SensitivityForCase(nil) = %q, want %q", got, models.CaseSensitivityNormal)
	}
	c := &models.Case{Sensitivity: ""}
	if got := SensitivityForCase(c); got != models.CaseSensitivityNormal {
		t.Errorf("SensitivityForCase(empty) = %q, want %q", got, models.CaseSensitivityNormal)
	}
	c = &models.Case{Sensitivity: models.CaseSensitivityConfidential}
	if got := SensitivityForCase(c); got != models.CaseSensitivityConfidential {
		t.Errorf("SensitivityForCase(confidential) = %q, want %q", got, models.CaseSensitivityConfidential)
	}
}

// TestModelForCase covers the override fallback: a case-level
// model wins, an empty case model falls through to the agent
// default, and a nil case uses the agent default verbatim.
func TestModelForCase(t *testing.T) {
	t.Parallel()
	if got := ModelForCase(nil, "agent-default"); got != "agent-default" {
		t.Errorf("ModelForCase(nil) = %q, want fallback", got)
	}
	if got := ModelForCase(&models.Case{}, "agent-default"); got != "agent-default" {
		t.Errorf("ModelForCase(empty) = %q, want fallback", got)
	}
	if got := ModelForCase(&models.Case{Model: "case-override"}, "agent-default"); got != "case-override" {
		t.Errorf("ModelForCase(override) = %q, want case override", got)
	}
}

// TestErrorClassifiers exercises the small helper functions
// that classify errors. They are convenience wrappers around
// errors.Is and are tested here so the contract is explicit.
func TestErrorClassifiers(t *testing.T) {
	t.Parallel()
	if !IsForbidden(ErrCloudForbidden) {
		t.Errorf("IsForbidden(ErrCloudForbidden) = false, want true")
	}
	wrapped := errors.Join(errors.New("context"), ErrCloudForbidden)
	if !IsForbidden(wrapped) {
		t.Errorf("IsForbidden wrapped = false, want true")
	}
	if !IsUnavailable(ErrModelUnavailable) {
		t.Errorf("IsUnavailable(ErrModelUnavailable) = false, want true")
	}
	if !IsUnavailable(ErrCloudNotConfigured) {
		t.Errorf("IsUnavailable(ErrCloudNotConfigured) = false, want true")
	}
	if IsForbidden(ErrModelUnavailable) {
		t.Errorf("IsForbidden(ErrModelUnavailable) = true, want false")
	}
}
