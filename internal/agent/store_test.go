package agent

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestStore_RegisterGet(t *testing.T) {
	s := NewStore()
	a := &Agent{Name: "alpha", Model: "m", SystemPrompt: "s"}
	if err := s.Register(a); err != nil {
		t.Fatalf("register: %v", err)
	}
	got, err := s.Get("alpha")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "alpha" {
		t.Errorf("name = %q", got.Name)
	}
}

func TestStore_Duplicate(t *testing.T) {
	s := NewStore()
	a := &Agent{Name: "alpha", Model: "m", SystemPrompt: "s"}
	_ = s.Register(a)
	err := s.Register(a)
	if err == nil {
		t.Fatal("expected error for duplicate")
	}
	if !errors.Is(err, ErrAgentExists) {
		t.Errorf("expected ErrAgentExists, got %v", err)
	}
}

func TestStore_GetMissing(t *testing.T) {
	s := NewStore()
	_, err := s.Get("missing")
	if !errors.Is(err, ErrAgentNotFound) {
		t.Errorf("expected ErrAgentNotFound, got %v", err)
	}
}

func TestStore_List(t *testing.T) {
	s := NewStore()
	s.Register(&Agent{Name: "beta", Model: "m", SystemPrompt: "s"})
	s.Register(&Agent{Name: "alpha", Model: "m", SystemPrompt: "s"})
	list := s.List()
	if len(list) != 2 {
		t.Fatalf("len=%d", len(list))
	}
	if list[0].Name != "alpha" || list[1].Name != "beta" {
		t.Errorf("order = %v, %v", list[0].Name, list[1].Name)
	}
}

func TestStore_Race(t *testing.T) {
	s := NewStore()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			a := &Agent{Name: fmt.Sprintf("agent-%d", n), Model: "m", SystemPrompt: "s"}
			_ = s.Register(a)
		}(i)
	}
	wg.Wait()
	if len(s.Names()) != 100 {
		t.Errorf("registered %d agents", len(s.Names()))
	}
}
