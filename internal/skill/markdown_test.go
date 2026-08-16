package skill

import (
	"errors"
	"testing"
)

func TestParse_WellFormed(t *testing.T) {
	data := []byte(`---
title: whois-analysis
description: Interpret WHOIS records.
---

Body line one.
Body line two.
`)
	s, err := Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if s.Title != "whois-analysis" {
		t.Errorf("title = %q", s.Title)
	}
	if s.Description != "Interpret WHOIS records." {
		t.Errorf("description = %q", s.Description)
	}
	if s.Prompt != "Body line one.\nBody line two." {
		t.Errorf("prompt = %q", s.Prompt)
	}
}

func TestParse_MissingTitle(t *testing.T) {
	data := []byte(`---
description: no title
---

body
`)
	_, err := Parse(data)
	if !errors.Is(err, ErrMissingField) {
		t.Errorf("expected ErrMissingField, got %v", err)
	}
}

func TestParse_NoFrontmatter(t *testing.T) {
	data := []byte(`plain markdown
`)
	_, err := Parse(data)
	if !errors.Is(err, ErrInvalidFrontmatter) {
		t.Errorf("expected ErrInvalidFrontmatter, got %v", err)
	}
}

func TestParse_BodyWithHorizontalRule(t *testing.T) {
	data := []byte(`---
title: rule-test
description: test
---

line one
---
line two
`)
	s, err := Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if s.Prompt != "line one\n---\nline two" {
		t.Errorf("prompt = %q", s.Prompt)
	}
}

func TestParse_CRLF(t *testing.T) {
	data := []byte("---\r\ntitle: crlf-test\r\ndescription: crlf\r\n---\r\n\r\nbody\r\n")
	s, err := Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if s.Title != "crlf-test" {
		t.Errorf("title = %q", s.Title)
	}
	if s.Prompt != "body" {
		t.Errorf("prompt = %q", s.Prompt)
	}
}

func TestParse_BOM(t *testing.T) {
	data := []byte("\xef\xbb\xbf---\ntitle: bom-test\ndescription: bom\n---\n\nbody\n")
	s, err := Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if s.Title != "bom-test" {
		t.Errorf("title = %q", s.Title)
	}
}

func TestParse_EmptyBody(t *testing.T) {
	data := []byte(`---
title: empty-body
description: empty
---
`)
	s, err := Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if s.Prompt != "" {
		t.Errorf("prompt = %q, want empty", s.Prompt)
	}
}

func TestLoadFile_NotFound(t *testing.T) {
	_, err := LoadFile("/nonexistent/path/skill.md")
	if !errors.Is(err, ErrSkillNotFound) {
		t.Errorf("expected ErrSkillNotFound, got %v", err)
	}
}
