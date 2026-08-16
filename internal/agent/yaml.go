package agent

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// AgentDefinition is the on-disk YAML schema. JSON tags keep it usable in tests
// and embed scenarios. The runtime Agent is built from this via New.
type AgentDefinition struct {
	Name         string   `yaml:"name"`
	Model        string   `yaml:"model"`
	SystemPrompt string   `yaml:"system_prompt"`
	Budget       Budget   `yaml:"budget"`
	ToolScope    []string `yaml:"tool_scope"`
	Skills       []string `yaml:"skills"`
}

var allowedAgentFields = map[string]bool{
	"name":          true,
	"model":         true,
	"system_prompt": true,
	"budget":        true,
	"tool_scope":    true,
	"skills":        true,
}

// New materializes a runtime Agent from a definition and validates it.
func (d AgentDefinition) New() (*Agent, error) {
	a := &Agent{
		Name:         strings.TrimSpace(d.Name),
		Model:        strings.TrimSpace(d.Model),
		SystemPrompt: d.SystemPrompt,
		Budget:       d.Budget,
		ToolScope:    append([]string(nil), d.ToolScope...),
		Skills:       append([]string(nil), d.Skills...),
	}
	if err := a.Validate(); err != nil {
		return nil, err
	}
	return a, nil
}

// LoadAgentFile reads a YAML file from disk and returns a validated Agent.
func LoadAgentFile(path string) (*Agent, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read agent file %q: %w", path, err)
	}
	return ParseAgent(raw)
}

// ParseAgent parses raw YAML bytes into a validated Agent, rejecting unknown
// top-level keys so that drift is caught at load time.
func ParseAgent(data []byte) (*Agent, error) {
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, fmt.Errorf("parse agent yaml: %w", err)
	}
	if node.Kind != yaml.DocumentNode || len(node.Content) == 0 {
		return nil, errors.New("parse agent yaml: empty document")
	}
	root := node.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("parse agent yaml: expected mapping at root")
	}
	for i := 0; i < len(root.Content); i += 2 {
		key := root.Content[i].Value
		if !allowedAgentFields[key] {
			return nil, fmt.Errorf("%w %q", ErrUnknownField, key)
		}
	}

	var def AgentDefinition
	if err := root.Decode(&def); err != nil {
		return nil, fmt.Errorf("parse agent yaml: %w", err)
	}
	return def.New()
}
