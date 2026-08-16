package skill

import "errors"

// Exported typed errors for identity-based assertion with errors.Is.
var (
	ErrInvalidFrontmatter = errors.New("skill: invalid frontmatter")
	ErrMissingField       = errors.New("skill: missing required field")
	ErrSkillNotFound      = errors.New("skill: not found")
)
