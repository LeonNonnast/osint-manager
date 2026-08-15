# ADR-004: Model Layer & Cloud Policy

## Status
Accepted — implemented in NON-35.

## Context

The OSINT Case Manager needs a model layer that abstracts LLM access. For v1 the only provider is Ollama, but the abstraction must support:

- Local Ollama (default, always available).
- Ollama Cloud (opt-in, requires explicit configuration).
- Future providers (OpenAI, Anthropic, etc.) without changing call sites.

Additionally, the platform handles sensitive investigations. Some cases must never use cloud-backed models regardless of operator configuration.

## Decision

### Provider Interface

A small `llm.Provider` interface with two methods:

- `Generate(ctx, Prompt) (Response, error)` — non-streaming completion.
- `GenerateStream(ctx, Prompt) (*Stream, error)` — streaming completion.

Implementations live in sub-packages (`internal/llm/ollama`). The agent loop and HTTP handlers program against the interface.

### Model Resolution Rules

A central `llm.Resolver` maps `(case, agentDefinition)` → `(model, endpoint)` with this precedence:

1. **Case override wins.** If `case.Model != ""`, that model name is used.
2. **Agent default is fallback.** If the case has no override, `agentDef.Model` is used.
3. **Empty model is an error.** If both are empty, `ErrModelUnavailable` is returned so the agent loop fails fast.
4. **`:cloud` suffix triggers cloud routing.** Any model name ending in the exact lowercase suffix `:cloud` is routed to the cloud endpoint.
5. **Sensitivity trumps everything.** If `case.Sensitivity == "confidential"`, cloud models are refused with `ErrCloudForbidden`, regardless of `AllowCloud`.
6. **AllowCloud is opt-in.** If `case.AllowCloud == false`, cloud models are refused with `ErrCloudForbidden`.
7. **Cloud URL must be configured.** If a cloud model is requested but `OLLAMA_CLOUD_URL` is empty, `ErrCloudNotConfigured` is returned.

### `:cloud` Suffix — Strict Lowercase

The suffix check is case-sensitive: only `:cloud` (lowercase) is recognised. `:CLOUD`, `:Cloud`, etc. route to the local endpoint. This prevents accidental cloud usage when a model name happens to contain the word in a different case.

### Sensitivity Levels

| Level | Cloud Allowed? | Meaning |
|---|---|---|
| `normal` | Yes (if `AllowCloud == true`) | Standard investigation data. |
| `internal` | Yes (if `AllowCloud == true`) | Internal-use-only; UI may show a badge. Cloud policy is identical to `normal`. |
| `confidential` | **No** | Sensitive data; cloud is **hard-blocked** by the resolver, overriding `AllowCloud`. |

### Prompt Builder

A fluent `prompt.Builder` assembles the request:

- `WithSystemPrompt` — sets the system message.
- `WithCaseContext` — appends structured case metadata (title, sensitivity, allow_cloud, model override) to the system message.
- `WithTools` — adds tool descriptions as a JSON block before the first user message.
- `WithMessages` — adds conversation history.

Reihenfolge im finalen Prompt: System (inkl. Case-Kontext) → Tools → Messages.

### Tool-Call Parsing

Two extraction paths:

1. **Native:** Ollama's `message.tool_calls` array (when the model supports tool calling).
2. **Fallback:** Regex extraction from `<tool name="…">…</tool>` blocks or fenced `json` code blocks.

Invalid JSON in the fallback path returns `ErrParseFailure` so the original response is preserved for logging.

## Consequences

### Positive
- Centralised resolution logic means every entry point enforces the same cloud/sensitivity rules.
- Small interface (`Generate`, `GenerateStream`) makes future providers cheap to add.
- Prompt builder ensures consistent formatting across all agent definitions.

### Negative
- `Stream` must be returned by pointer so the terminal `Err` field is shared between goroutine and caller.
- Fallback parsing relies on regex; exotic model output formats may need parser updates.

## Alternatives Considered

| Alternative | Why Rejected |
|---|---|
| LangChain / LangChain-Go | Adds heavy dependency; v1 wants full control over prompts, streaming, and error mapping. |
| OpenAI-compatible API as v1 default | Ollama is local-first and free; external API requires secrets and network. |
| Cloud routing via config file instead of model name suffix | Requires operators to maintain a separate routing table; suffix is self-documenting in the model name. |
| Case-insensitive `:cloud` suffix | Risk of accidental cloud usage when model names contain "cloud" in different cases (e.g. `mistral-cloud-v1`). |

## References

- `internal/llm/resolver.go` — resolution rules.
- `internal/llm/errors.go` — sentinel errors.
- `internal/llm/ollama/client.go` — Ollama HTTP client.
- `internal/llm/prompt/prompt.go` — prompt builder.
- `internal/llm/parser/parser.go` — tool-call extraction.
- `pkg/models/models.go` — `CaseSensitivity`, `Case.Model`, `Case.AllowCloud`.
