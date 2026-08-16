// Package agent defines the Agent runtime model: identity, budget, tool scope,
// and the ordered list of skills a run is allowed to invoke.
package agent

import (
	"errors"
	"fmt"
	"strings"
)

// Agent is a loaded, validated agent definition. It is the runtime representation
// of an AgentDefinition YAML file.
type Agent struct {
	Name         string
	Model        string
	SystemPrompt string
	Budget       Budget
	ToolScope    []string // allowed tool names; empty = all
	Skills       []string // ordered list of skill names this agent may load
}

// Validate returns an error if the agent is missing required fields or contains
// invalid configuration. Validate is intentionally strict: better to fail at
// load time than during a run.
func (a *Agent) Validate() error {
	if strings.TrimSpace(a.Name) == "" {
		return errors.New("agent: name is required")
	}
	if strings.TrimSpace(a.Model) == "" {
		return errors.New("agent: model is required")
	}
	if strings.TrimSpace(a.SystemPrompt) == "" {
		return errors.New("agent: system_prompt is required")
	}
	if err := a.Budget.Validate(); err != nil {
		return fmt.Errorf("agent %q: %w", a.Name, err)
	}
	seen := make(map[string]struct{}, len(a.Skills))
	for _, s := range a.Skills {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("agent %q: empty skill entry", a.Name)
		}
		if _, dup := seen[s]; dup {
			return fmt.Errorf("agent %q: duplicate skill %q", a.Name, s)
		}
		seen[s] = struct{}{}
	}
	return nil
}

// AllowsTool reports whether a tool name is permitted under the agent's scope.
// An empty ToolScope means "all tools allowed" (open scope).
func (a *Agent) AllowsTool(tool string) bool {
	if len(a.ToolScope) == 0 {
		return true
	}
	for _, t := range a.ToolScope {
		if t == tool {
			return true
		}
	}
	return false
}
