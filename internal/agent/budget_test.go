package agent

import (
	"errors"
	"testing"
	"time"
)

func TestEnforceBudget_Matrix(t *testing.T) {
	cases := []struct {
		maxCalls  int
		maxDurMin int
		calls     int
		elapsed   time.Duration
		wantCalls bool // true if ErrBudgetExceeded expected
		wantDur   bool // true if ErrBudgetDurationExceeded expected
	}{
		{10, 5, 0, 0, false, false},
		{10, 5, 5, 1 * time.Minute, false, false},
		{10, 5, 10, 5 * time.Minute, false, false},
		{10, 5, 11, 5 * time.Minute, true, false},
		{10, 5, 10, 6 * time.Minute, false, true},
		{10, 5, 11, 6 * time.Minute, true, false}, // calls wins first, only one error returned
		{0, 0, 0, 0, false, false},
		{0, 0, 1, 0, false, false}, // 0 = unlimited
		{0, 5, 0, 6 * time.Minute, false, true},
	}
	for _, tc := range cases {
		b := Budget{MaxToolCalls: tc.maxCalls, MaxDurationMinutes: tc.maxDurMin}
		err := b.EnforceBudget(tc.calls, tc.elapsed)
		gotCalls := errors.Is(err, ErrBudgetExceeded)
		gotDur := errors.Is(err, ErrBudgetDurationExceeded)
		if gotCalls != tc.wantCalls || gotDur != tc.wantDur {
			t.Errorf("budget{%d,%d}.EnforceBudget(%d,%v) = %v; wantCalls=%v wantDur=%v",
				tc.maxCalls, tc.maxDurMin, tc.calls, tc.elapsed, err, tc.wantCalls, tc.wantDur)
		}
	}
}

func TestBudget_Validate(t *testing.T) {
	if err := (Budget{MaxToolCalls: -1}).Validate(); err == nil {
		t.Error("expected error for negative max_tool_calls")
	}
	if err := (Budget{MaxDurationMinutes: -1}).Validate(); err == nil {
		t.Error("expected error for negative max_duration_minutes")
	}
	if err := (Budget{}).Validate(); err != nil {
		t.Errorf("zero budget should be valid, got %v", err)
	}
}
