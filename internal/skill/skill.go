// Package skill models a Markdown-backed skill: a short frontmatter header
// (title, description) plus a free-form prompt body that is injected into an
// agent's system prompt at run time.
package skill

import "strings"

// Skill is a loaded, validated skill. Name is derived from the frontmatter
// title (or, if missing, the file name provided to the loader).
type Skill struct {
	Title       string
	Description string
	Prompt      string
}

// Identity returns a stable identifier for the skill. We use the title because
// that is what authors see and reference in AgentDefinition.skills.
func (s *Skill) Identity() string {
	return strings.TrimSpace(s.Title)
}
