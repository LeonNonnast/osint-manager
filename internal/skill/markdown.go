package skill

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// delimiter is the YAML frontmatter fence. We support `---` only to keep the
// loader dependency-free and predictable.
const delimiter = "---"

// LoadFile reads a .md file and parses the frontmatter + body.
func LoadFile(path string) (*Skill, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %q", ErrSkillNotFound, path)
		}
		return nil, fmt.Errorf("read skill file %q: %w", path, err)
	}
	return Parse(raw)
}

// Parse extracts a Skill from Markdown bytes.
//
// Accepted shape:
//
//	---
//	title: My Skill
//	description: One-line summary
//	---
//
//	Body paragraph(s) used as the prompt.
//
// Both frontmatter keys are optional in raw form, but Validate (run by the
// caller) requires at least a title.
func Parse(data []byte) (*Skill, error) {
	// Strip UTF-8 BOM if present.
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}

	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20) // up to 1 MiB lines

	// The first non-empty line MUST be the opening fence.
	if !scanNextNonEmpty(scanner) {
		return nil, errors.New("skill: empty file")
	}
	if strings.TrimSpace(scanner.Text()) != delimiter {
		return nil, fmt.Errorf("%w: missing opening '---' frontmatter fence", ErrInvalidFrontmatter)
	}

	front := collectFrontmatter(scanner)
	if strings.TrimSpace(scanner.Text()) != delimiter {
		return nil, fmt.Errorf("%w: missing closing '---' frontmatter fence", ErrInvalidFrontmatter)
	}

	title, desc, err := parseFrontmatterKV(front)
	if err != nil {
		return nil, err
	}

	var bodyLines []string
	for scanner.Scan() {
		bodyLines = append(bodyLines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("skill: scan body: %w", err)
	}

	s := &Skill{
		Title:       strings.TrimSpace(title),
		Description: strings.TrimSpace(desc),
		Prompt:      strings.TrimSpace(strings.Join(bodyLines, "\n")),
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return s, nil
}

// Validate ensures a loaded skill has the minimum required fields.
func (s *Skill) Validate() error {
	if s.Title == "" {
		return fmt.Errorf("%w: title is required", ErrMissingField)
	}
	return nil
}

// scanNextNonEmpty advances the scanner until a non-empty, non-whitespace line
// is found or EOF.
func scanNextNonEmpty(s *bufio.Scanner) bool {
	for s.Scan() {
		if strings.TrimSpace(s.Text()) != "" {
			return true
		}
	}
	return false
}

// collectFrontmatter reads lines until it encounters the closing `---` fence.
// The scanner is left positioned on the closing line so the caller can verify.
func collectFrontmatter(s *bufio.Scanner) []string {
	var lines []string
	for s.Scan() {
		if strings.TrimSpace(s.Text()) == delimiter {
			return lines
		}
		lines = append(lines, s.Text())
	}
	return lines
}

// parseFrontmatterKV supports a tiny `key: value` subset of YAML — enough for
// title and description without pulling in a YAML dependency for skills.
func parseFrontmatterKV(lines []string) (title, description string, err error) {
	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		idx := strings.Index(ln, ":")
		if idx <= 0 {
			return "", "", fmt.Errorf("%w: malformed frontmatter line %d: %q", ErrInvalidFrontmatter, i+1, ln)
		}
		key := strings.TrimSpace(ln[:idx])
		val := strings.TrimSpace(ln[idx+1:])
		val = strings.Trim(val, `"'`)
		switch strings.ToLower(key) {
		case "title":
			title = val
		case "description":
			description = val
		}
	}
	return title, description, nil
}
