package ollama

import (
	"fmt"

	"github.com/leonnonnast/osint-case-manager/internal/llm"
)

// encodeTools converts a model-layer ToolDescription slice into
// the wire shape Ollama's /api/chat endpoint expects. The
// returned slice is empty when input is empty so callers can
// forward it as-is; a non-nil error indicates a malformed
// description (currently only the empty-name case).
func encodeTools(tools []llm.ToolDescription) ([]map[string]any, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	out := make([]map[string]any, 0, len(tools))
	for i, t := range tools {
		if t.Name == "" {
			return nil, fmt.Errorf("ollama: tool at index %d has empty name", i)
		}
		entry := map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
			},
		}
		// Parameters is optional; only include the field when set
		// so the wire payload matches Ollama's documented examples.
		if t.Parameters != nil {
			entry["function"].(map[string]any)["parameters"] = t.Parameters
		}
		out = append(out, entry)
	}
	return out, nil
}
