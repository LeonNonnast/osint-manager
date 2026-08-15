// Package llm — model resolver.
//
// The resolver is the single source of truth for "which model name
// does this case get, and which endpoint serves it". Centralising
// the rule keeps the agent loop, the HTTP surface, and the prompt
// builder from having to re-derive the same decision.
//
// Selection rules (in order):
//
//  1. If case.Model is set, it wins over the agent default. The
//     case-level override is the highest-priority signal because
//     operators use it to escalate or downgrade model quality per
//     investigation.
//  2. Otherwise the agent definition's Model is used. An empty
//     agent model is treated as ErrModelUnavailable so the agent
//     loop fails fast rather than silently falling back.
//  3. The endpoint is decided by lexical inspection of the model
//     name: any trailing ":cloud" tag routes to the cloud
//     endpoint.
//  4. Cloud requests are refused when the case's sensitivity is
//     confidential, regardless of the case-level allow_cloud flag.
//  5. Cloud requests are refused when the case has AllowCloud ==
//     false, even if the agent default is a cloud model.
//
// The resolver returns a Resolved struct rather than a tuple so
// future fields (such as per-call options) can be added without
// breaking the signature.
package llm

import (
	"fmt"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// Endpoints bundles the local and cloud base URLs the resolver
// routes between. Both fields are required to construct a
// Resolver; the resolver does not lazy-load them because the
// configuration is read once at startup and shared across all
// concurrent calls.
type Endpoints struct {
	// Local is the base URL of the local Ollama service.
	Local string
	// Cloud is the base URL of the Ollama Cloud service. An empty
	// string disables cloud routing; in that state the resolver
	// returns ErrCloudNotConfigured whenever a cloud model is
	// requested.
	Cloud string
}

// Resolved is the output of ResolveModel. The caller (typically
// the provider constructor) uses Endpoint to pick the right HTTP
// client and Model to populate the request payload.
type Resolved struct {
	// Model is the model name to forward to the provider, with the
	// ":cloud" suffix preserved so the provider knows whether the
	// cloud client is required.
	Model string
	// Endpoint is the destination the provider must use.
	Endpoint Endpoint
	// BaseURL is the concrete base URL of the chosen endpoint. It
	// mirrors Endpoint so callers do not have to look it up again.
	BaseURL string
}

// Resolver maps a (case, agent definition) pair to a Resolved
// model selection. It is safe for concurrent use after
// construction; the Endpoints value is copied so later mutations
// of the original do not affect the resolver.
type Resolver struct {
	endpoints Endpoints
}

// NewResolver constructs a Resolver from the configured endpoints.
// The local endpoint is required; the cloud endpoint is optional
// (an empty value disables cloud routing).
func NewResolver(ep Endpoints) *Resolver {
	return &Resolver{endpoints: ep}
}

// Endpoints returns the endpoints the resolver was constructed
// with. Useful for tests and for the provider constructor that
// needs to spin up a client per endpoint.
func (r *Resolver) Endpoints() Endpoints { return r.endpoints }

// ResolveModel applies the rules described in the package doc to
// produce a Resolved. The function returns:
//
//   - Resolved{Model, Endpoint, BaseURL} on success,
//   - ErrModelUnavailable when no model can be derived,
//   - ErrCloudForbidden when a cloud model is selected but the
//     case or policy refuses it,
//   - ErrCloudNotConfigured when the cloud endpoint is unconfigured
//     but a cloud model is requested.
//
// case and agentDef may be nil; the resolver treats nil inputs
// with the same defaults it would use for zero-valued structs.
func (r *Resolver) ResolveModel(case_ *models.Case, agentDef *models.AgentDefinition) (Resolved, error) {
	resolved := Resolved{BaseURL: r.endpoints.Local, Endpoint: EndpointLocal}

	// 1+2: model selection — case override beats agent default.
	agentModel := ""
	if agentDef != nil {
		agentModel = agentDef.Model
	}
	model := ModelForCase(case_, agentModel)
	if model == "" {
		return Resolved{}, fmt.Errorf("%w: no model configured for case or agent", ErrModelUnavailable)
	}
	resolved.Model = model

	// 3: endpoint by lexical inspection.
	if IsCloudModel(model) {
		resolved.Endpoint = EndpointCloud
		resolved.BaseURL = r.endpoints.Cloud

		// 4: sensitivity trumps everything.
		if SensitivityForCase(case_).IsCloudForbidden() {
			return Resolved{}, fmt.Errorf("%w: case sensitivity is confidential", ErrCloudForbidden)
		}

		// 5: opt-in flag.
		if case_ != nil && !case_.AllowCloud {
			return Resolved{}, fmt.Errorf("%w: case has not opted in to cloud models", ErrCloudForbidden)
		}

		// Cloud URL must be configured by the operator.
		if r.endpoints.Cloud == "" {
			return Resolved{}, fmt.Errorf("%w: --ollama-cloud-url is empty", ErrCloudNotConfigured)
		}
	}

	return resolved, nil
}
