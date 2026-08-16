package agent

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Store is a concurrency-safe, in-memory registry of loaded agents. It is the
// only way runtime callers should look up an agent by name.
type Store struct {
	mu     sync.RWMutex
	agents map[string]*Agent
}

// NewStore returns an empty Store ready for use.
func NewStore() *Store {
	return &Store{agents: make(map[string]*Agent)}
}

// Register adds an agent. It rejects empty names, nil values, and duplicates
// so that misconfiguration surfaces immediately rather than at run time.
func (s *Store) Register(a *Agent) error {
	if a == nil {
		return errors.New("store: nil agent")
	}
	if a.Name == "" {
		return errors.New("store: agent has empty name")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.agents[a.Name]; exists {
		return fmt.Errorf("%w: agent %q already registered", ErrAgentExists, a.Name)
	}
	s.agents[a.Name] = a
	return nil
}

// Delete removes an agent from the store. If the agent does not exist, no error
// is returned.
func (s *Store) Delete(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.agents, name)
}

// Get returns the agent with the given name, or an error if not present.
func (s *Store) Get(name string) (*Agent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.agents[name]
	if !ok {
		return nil, fmt.Errorf("%w: agent %q", ErrAgentNotFound, name)
	}
	return a, nil
}

// List returns all registered agents in deterministic name-sorted order.
func (s *Store) List() []*Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.agents))
	for n := range s.agents {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]*Agent, 0, len(s.agents))
	for _, n := range names {
		out = append(out, s.agents[n])
	}
	return out
}

// Names returns the registered agent names in sorted order. Useful for
// diagnostics, `/agents list` style endpoints, and tests.
func (s *Store) Names() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.agents))
	for n := range s.agents {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
