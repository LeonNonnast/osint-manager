package llm

import (
	"errors"
	"testing"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// resolverCase describes a single (case, agent) combination to
// evaluate. The table covers the four canonical combinations of
// (local|cloud) × (allow|deny) plus the sensitivity guard.
type resolverCase struct {
	name           string
	caseSensitivity models.CaseSensitivity
	caseModel      string
	allowCloud     bool
	agentModel     string
	wantModel      string
	wantEndpoint   Endpoint
	wantErr        error
}

// TestResolveModelMatrix is the comprehensive matrix required by
// the acceptance bar. Each row sets up a (case, agent) pair,
// runs the resolver, and asserts the resolved model and
// endpoint — or the expected error sentinel.
func TestResolveModelMatrix(t *testing.T) {
	t.Parallel()

	cloudURL := "http://cloud.local:11434"
	localURL := "http://127.0.0.1:11434"

	cases := []resolverCase{
		{
			name:           "local default, normal sensitivity, no override",
			caseSensitivity: models.CaseSensitivityNormal,
			agentModel:     "llama3.1",
			wantModel:      "llama3.1",
			wantEndpoint:   EndpointLocal,
		},
		{
			name:           "case override beats agent default, local model",
			caseSensitivity: models.CaseSensitivityNormal,
			caseModel:      "qwen2.5",
			agentModel:     "llama3.1",
			wantModel:      "qwen2.5",
			wantEndpoint:   EndpointLocal,
		},
		{
			name:           "cloud model with allow_cloud=true, internal sensitivity",
			caseSensitivity: models.CaseSensitivityInternal,
			allowCloud:     true,
			agentModel:     "llama3.1:cloud",
			wantModel:      "llama3.1:cloud",
			wantEndpoint:   EndpointCloud,
		},
		{
			name:           "cloud model with allow_cloud=false is refused",
			caseSensitivity: models.CaseSensitivityNormal,
			allowCloud:     false,
			agentModel:     "llama3.1:cloud",
			wantErr:        ErrCloudForbidden,
		},
		{
			name:           "cloud model with confidential sensitivity is refused even when allow_cloud=true",
			caseSensitivity: models.CaseSensitivityConfidential,
			allowCloud:     true,
			agentModel:     "llama3.1:cloud",
			wantErr:        ErrCloudForbidden,
		},
		{
			name:           "cloud model with confidential sensitivity and allow_cloud=false is refused",
			caseSensitivity: models.CaseSensitivityConfidential,
			allowCloud:     false,
			agentModel:     "llama3.1:cloud",
			wantErr:        ErrCloudForbidden,
		},
		{
			name:           "no model at all is ErrModelUnavailable",
			caseSensitivity: models.CaseSensitivityNormal,
			wantErr:        ErrModelUnavailable,
		},
		{
			name:           "cloud requested but cloud URL unset returns ErrCloudNotConfigured",
			caseSensitivity: models.CaseSensitivityInternal,
			allowCloud:     true,
			agentModel:     "llama3.1:cloud",
			wantErr:        ErrCloudNotConfigured,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Some cases need the cloud URL unset to test
			// ErrCloudNotConfigured; build a fresh resolver per
			// case so the matrix is independent.
			eps := Endpoints{Local: localURL, Cloud: cloudURL}
			if tc.wantErr == ErrCloudNotConfigured {
				eps.Cloud = ""
			}
			r := NewResolver(eps)

			case_ := &models.Case{
				Sensitivity: tc.caseSensitivity,
				Model:       tc.caseModel,
				AllowCloud:  tc.allowCloud,
			}
			agent := &models.AgentDefinition{Model: tc.agentModel}

			got, err := r.ResolveModel(case_, agent)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ResolveModel err = %v, want errors.Is %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveModel unexpected err: %v", err)
			}
			if got.Model != tc.wantModel {
				t.Errorf("Model = %q, want %q", got.Model, tc.wantModel)
			}
			if got.Endpoint != tc.wantEndpoint {
				t.Errorf("Endpoint = %q, want %q", got.Endpoint, tc.wantEndpoint)
			}
			wantBase := localURL
			if tc.wantEndpoint == EndpointCloud {
				wantBase = cloudURL
			}
			if got.BaseURL != wantBase {
				t.Errorf("BaseURL = %q, want %q", got.BaseURL, wantBase)
			}
		})
	}
}

// TestResolveModelNilInputs ensures the resolver does not panic
// when given nil case or agent pointers — the agent loop can
// pass nil during early bootstrapping and the resolver must
// fall back to safe defaults.
func TestResolveModelNilInputs(t *testing.T) {
	t.Parallel()
	r := NewResolver(Endpoints{Local: "http://local", Cloud: "http://cloud"})

	// nil case + nil agent → ErrModelUnavailable.
	if _, err := r.ResolveModel(nil, nil); !errors.Is(err, ErrModelUnavailable) {
		t.Errorf("nil/nil err = %v, want ErrModelUnavailable", err)
	}

	// nil case + agent with model → success against local.
	got, err := r.ResolveModel(nil, &models.AgentDefinition{Model: "llama3.1"})
	if err != nil {
		t.Fatalf("nil case/agent model: %v", err)
	}
	if got.Endpoint != EndpointLocal || got.Model != "llama3.1" {
		t.Errorf("got = %+v, want local llama3.1", got)
	}

	// case with override + nil agent → case wins.
	got, err = r.ResolveModel(&models.Case{Model: "qwen2.5"}, nil)
	if err != nil {
		t.Fatalf("case override/nil agent: %v", err)
	}
	if got.Model != "qwen2.5" {
		t.Errorf("Model = %q, want qwen2.5", got.Model)
	}
}
