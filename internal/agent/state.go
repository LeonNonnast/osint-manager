package agent

import "fmt"

// AgentState represents one node in the agent state machine. The
// machine is small on purpose: every step the loop takes must
// correspond to exactly one transition, and every transition must
// be validated so the audit trail and the runtime agree on what
// happened.
type AgentState string

const (
	// StateIdle is the entry point of every run. The loop starts
	// here, validates the agent definition, and moves to
	// StatePlanning.
	StateIdle AgentState = "IDLE"

	// StatePlanning covers the (currently simulated) LLM call
	// that produces the next action. The loop never spends a
	// tool-call budget in this state.
	StatePlanning AgentState = "PLANNING"

	// StateActing executes exactly one tool call. The loop
	// records the call, invokes the tool, and moves to
	// StateObserving. A budget exhaustion or human interrupt
	// while in StateActing is caught at the next step boundary.
	StateActing AgentState = "ACTING"

	// StateObserving processes the result of the tool call and
	// decides whether to keep going. The next state is
	// StateReporting when the goal is reached, otherwise
	// StatePlanning.
	StateObserving AgentState = "OBSERVING"

	// StateReporting produces the final summary comment and
	// hands control back to the user.
	StateReporting AgentState = "REPORTING"

	// StateDone is the terminal state of a successful run. The
	// loop returns nil when it transitions here, or
	// ErrGoalReached when the loop itself initiated the
	// transition.
	StateDone AgentState = "DONE"

	// StateInterrupted is the terminal state of an aborted run.
	// The loop returns ErrHumanInterrupted so callers can
	// distinguish a clean shutdown from a forced stop.
	StateInterrupted AgentState = "INTERRUPTED"
)

// AllStates is the canonical ordering used by validation and
// tests. Loops that need to iterate over the state space should
// range over this slice rather than hard-coding the list.
var AllStates = []AgentState{
	StateIdle,
	StatePlanning,
	StateActing,
	StateObserving,
	StateReporting,
	StateDone,
	StateInterrupted,
}

// validTransitions encodes the (from -> to) edges the state
// machine accepts. Edges not in this map are rejected by
// Transition.
//
// The matrix is intentionally small. Anything that needs more
// than the obvious happy path belongs in a separate workflow
// engine; the agent loop's job is to run a tool-using LLM
// safely, not to express arbitrary business processes.
var validTransitions = map[AgentState]map[AgentState]struct{}{
	StateIdle: {
		StatePlanning:    {},
		StateInterrupted: {}, // human cancels before we ever plan
	},
	StatePlanning: {
		StateActing:      {},
		StateReporting:   {}, // planner decides "no tool needed"
		StateInterrupted: {},
	},
	StateActing: {
		StateObserving:   {},
		StateInterrupted: {},
	},
	StateObserving: {
		StatePlanning:    {}, // loop: more work to do
		StateReporting:   {}, // loop: goal reached
		StateInterrupted: {},
	},
	StateReporting: {
		StateDone:        {},
		StateInterrupted: {},
	},
	StateDone: {}, // terminal
	StateInterrupted: {
		// INTERRUPTED is the bookkeeping state the loop lands
		// in when a human (or a parent context) cancels the
		// run. The next step is a guaranteed transition to
		// DONE so the loop always returns from Run in a
		// consistent terminal state. Audit-trail readers can
		// still tell the two apart by looking at the
		// state-transition comments and the returned error.
		StateDone: {},
	},
}

// Transition validates the (from, to) edge and returns the new
// state on success. The error is always ErrInvalidTransition
// (possibly wrapped with details) so callers can use errors.Is
// to detect a misconfigured loop.
//
// Tests rely on Transition to enforce the state machine. They
// never reach into validTransitions directly, which keeps the
// rules in exactly one place.
func Transition(from, to AgentState) (AgentState, error) {
	if from == to {
		// Self-loops are explicitly disallowed: the audit trail
		// records transitions, and re-entering the same state
		// would produce a duplicate entry that misleads readers.
		return from, fmt.Errorf("%w: %s -> %s (self-loop)", ErrInvalidTransition, from, to)
	}
	allowed, ok := validTransitions[from]
	if !ok {
		return from, fmt.Errorf("%w: unknown source state %q", ErrInvalidTransition, from)
	}
	if _, ok := allowed[to]; !ok {
		return from, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, from, to)
	}
	return to, nil
}

// IsTerminal reports whether the state admits no outgoing
// transitions. The loop uses it to decide whether to stop
// scheduling steps after a transition succeeds.
func (s AgentState) IsTerminal() bool {
	allowed, ok := validTransitions[s]
	if !ok {
		return true
	}
	return len(allowed) == 0
}
