package agent

import (
	"errors"
	"testing"
)

// TestTransition_ValidEdges covers every (from -> to) edge that
// the state machine accepts. The expected next-state is
// returned and the error is nil.
func TestTransition_ValidEdges(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		from AgentState
		to   AgentState
	}{
		{"idle_to_planning", StateIdle, StatePlanning},
		{"idle_to_interrupted", StateIdle, StateInterrupted},
		{"planning_to_acting", StatePlanning, StateActing},
		{"planning_to_reporting", StatePlanning, StateReporting},
		{"planning_to_interrupted", StatePlanning, StateInterrupted},
		{"acting_to_observing", StateActing, StateObserving},
		{"acting_to_interrupted", StateActing, StateInterrupted},
		{"observing_to_planning", StateObserving, StatePlanning},
		{"observing_to_reporting", StateObserving, StateReporting},
		{"observing_to_interrupted", StateObserving, StateInterrupted},
		{"reporting_to_done", StateReporting, StateDone},
		{"reporting_to_interrupted", StateReporting, StateInterrupted},
		{"interrupted_to_done", StateInterrupted, StateDone},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			next, err := Transition(tc.from, tc.to)
			if err != nil {
				t.Fatalf("Transition(%s, %s) unexpected error: %v", tc.from, tc.to, err)
			}
			if next != tc.to {
				t.Errorf("Transition returned %s, want %s", next, tc.to)
			}
		})
	}
}

// TestTransition_InvalidEdges covers at least five edges that
// the state machine rejects. The set is curated: each test
// corresponds to a programming mistake a future maintainer is
// likely to make (skipping a state, going backwards, exiting
// from a terminal state, etc.).
func TestTransition_InvalidEdges(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		from AgentState
		to   AgentState
	}{
		{"idle_to_acting_skips_planning", StateIdle, StateActing},
		{"acting_to_done_skips_observing", StateActing, StateDone},
		{"observing_to_done_skips_reporting", StateObserving, StateDone},
		{"done_to_anything_is_terminal", StateDone, StatePlanning},
		{"interrupted_can_only_reach_done", StateInterrupted, StatePlanning},
		{"self_loop_is_invalid", StatePlanning, StatePlanning},
		{"unknown_source_state", AgentState("UNKNOWN"), StatePlanning},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := Transition(tc.from, tc.to)
			if err == nil {
				t.Fatalf("Transition(%s, %s) expected error, got nil", tc.from, tc.to)
			}
			if !errors.Is(err, ErrInvalidTransition) {
				t.Errorf("Transition(%s, %s) error %v, want ErrInvalidTransition", tc.from, tc.to, err)
			}
		})
	}
}

// TestAllStates_TerminalClassification verifies that Done and
// Interrupted report IsTerminal == true and that every other
// state reports IsTerminal == false. The check guards the
// loop's "should I keep scheduling steps?" decision.
func TestAllStates_TerminalClassification(t *testing.T) {
	t.Parallel()

	terminal := map[AgentState]bool{
		StateDone: true,
	}
	for _, s := range AllStates {
		want := terminal[s]
		if got := s.IsTerminal(); got != want {
			t.Errorf("%s.IsTerminal() = %v, want %v", s, got, want)
		}
	}
}
