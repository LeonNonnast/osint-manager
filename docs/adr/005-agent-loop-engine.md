# ADR-005: Agent Loop Engine & Budget Control

## Status
Accepted

## Context
The OSINT Case Manager needs an agent loop that drives LLM-backed tool usage without depending on external agent frameworks (LangChain, CrewAI). The loop must be:

- **Sequential**: one tool call at a time, no parallelism.
- **Interruptible**: a human operator can stop the loop at any time.
- **Budget-enforced**: hard limits on tool calls and wall-clock duration per run.
- **Auditable**: every state transition and tool invocation is recorded as a comment.

## Decision

### 1. State Machine
We model the agent lifecycle as a finite state machine with seven states:

```
IDLE → PLANNING → ACTING → OBSERVING → (loop) → REPORTING → DONE
```

Interrupts transition through `INTERRUPTED` and then automatically to `DONE` so the loop always returns from `Run` in a terminal state.

The transition matrix is hard-coded in `internal/agent/state.go` as a `map[AgentState]map[AgentState]struct{}`. Self-loops are explicitly rejected because they would create duplicate audit-trail entries.

### 2. Budget Controller
A `BudgetController` tracks two independent hard limits per run:

- `ToolCallBudget` — max number of tool invocations.
- `DurationBudget` — max wall-clock time.

Both are sourced from `AgentDefinition` (migration `0002_agent_budget`). The controller is **not** goroutine-safe because the loop is single-threaded by design.

`CanCallTool()` checks both limits before every tool call. `RecordToolCall()` increments the counter and returns `ErrBudgetExhausted` on overshoot.

### 3. Interruptible Context
`InterruptibleContext` wraps `context.WithCancel`. `Cancel()` is idempotent. The loop checks `ctx.Err()` at every step boundary and, since NON-34-R2, also during tool execution via a background goroutine + `select` on `ctx.Done()`.

### 4. Planner Interface
The loop depends on a `Planner` interface (`Plan(ctx, def, case, issues) (ToolRequest, bool, error)`). The default is a no-op planner. Production code (NON-35) will provide an Ollama-backed implementation. Tests use `PlannerFunc` to inject ad-hoc logic.

### 5. AgentStore Surface
The loop uses a minimal `AgentStore` interface (7 methods) rather than the full `store.Store`. This keeps the package self-contained and makes unit tests cheap.

### 6. Overview Chat Mode
`OverviewChatMode` is a read-only loop variant: it reads case + issues + findings, produces a deterministic summary, and writes exactly one `Comment{kind: agent}`. It never calls tools, never consumes budget, and never writes findings.

## Consequences

- **Positive**: The loop is fully testable without an LLM or database. All state transitions, budget boundaries, and interrupt paths have unit tests.
- **Positive**: The audit trail is complete: every state change and every tool call becomes a comment.
- **Trade-off**: The loop spawns one goroutine per tool call to make the execution interruptible. This slightly relaxes the "single-threaded" claim, but the goroutine lifetime is bounded to the tool call duration.
- **Trade-off**: Comments require a valid `issue_id` (FK constraint). When a case has no issues, the overview mode cannot write a comment. This is documented as a known limitation.

## Migration
`0002_agent_budget.up.sql` adds five columns to `agent_definitions`:
- `max_tool_calls INTEGER NOT NULL DEFAULT 50 CHECK (max_tool_calls > 0)`
- `max_duration_minutes INTEGER NOT NULL DEFAULT 30 CHECK (max_duration_minutes > 0)`
- `tool_scope TEXT NOT NULL DEFAULT ''`
- `allow_cloud INTEGER NOT NULL DEFAULT 0 CHECK (allow_cloud IN (0,1))`
- `skills TEXT NOT NULL DEFAULT ''`

The down migration uses the canonical SQLite re-create pattern because SQLite does not support `ALTER TABLE ... DROP COLUMN`.
