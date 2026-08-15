# HTTP Handler Surface (v1)

The HTTP layer is implemented in `internal/handlers` and mounted
by `cmd/osint-case-manager`. The router is `chi`; the surface is a
JSON API at `/api/...` plus an htmx-friendly tree at
`/partials/...`. Diagnostics live at `/healthz`, `/version`, and
`/config`.

## Authentication / actor tracking

v1 has no login. Every write request MUST include an `X-Actor`
header of the form `<kind>:<id>` where `<kind>` is `human` or
`agent`. When the header is missing, malformed, or the actor id
cannot be resolved against the `actors` table, the response is
`401 Unauthorized`. The header value is the only "auth" in v1;
treat it as a stand-in for a session.

## Status code map

| Status | Meaning |
|--------|---------|
| 200    | Successful read or accepted transition. |
| 201    | Resource created. |
| 204    | Soft-delete (archive) succeeded; no body. |
| 400    | Request body could not be parsed. |
| 401    | Missing/malformed `X-Actor` header, or unknown actor. |
| 403    | Policy violation (e.g. agent trying to set `confirmed`, agent trying to accept its own request). |
| 404    | Resource not found, or routed to a sibling case/issue that does not contain it. |
| 409    | Conflict (orphan insert, duplicate pending request, invalid transition). |
| 422    | Validation error. Body carries a `details.fields` array. |
| 500    | Unhandled error. The original message is logged, the response carries a generic `internal server error`. |

## Error envelope

```json
{
  "error": "human readable message",
  "code":  "machine_readable_code",
  "details": {
    "fields": [
      { "field": "title", "message": "must not be empty" }
    ]
  }
}
```

`details` is only present for 422 responses; everything else
returns the top-level `error` and `code` only.

## Routes

### Cases

| Method | Path | Actor | Notes |
|--------|------|-------|-------|
| GET    | `/api/cases?limit=N&offset=N`  | none | List cases, newest first. |
| POST   | `/api/cases`                   | required | Create. Body: `{title, description?, status?}` (`status` ∈ open/active/closed/archived). |
| GET    | `/api/cases/{caseID}`          | none | Read one. |
| PUT    | `/api/cases/{caseID}`          | required | Update mutable fields. |
| POST   | `/api/cases/{caseID}/archive`  | required | Soft-delete. Cascades to children. |
| DELETE | `/api/cases/{caseID}`          | — | 405 — there is no hard delete. |

### Issues

| Method | Path | Actor | Notes |
|--------|------|-------|-------|
| GET    | `/api/cases/{caseID}/issues?limit=N&offset=N`  | none | List issues for a case. |
| POST   | `/api/cases/{caseID}/issues`                   | required | Create. Body: `{title, description?, status?, priority?, number?, parent_id?}`. `number` auto-assigned when omitted. |
| GET    | `/api/cases/{caseID}/issues/{issueID}`         | none | Read one. |
| PUT    | `/api/cases/{caseID}/issues/{issueID}`         | required | Update mutable fields. |
| POST   | `/api/cases/{caseID}/issues/{issueID}/archive` | required | Soft-delete. |

Orphan inserts (case not found) → 409.

### Comments

| Method | Path | Actor | Notes |
|--------|------|-------|-------|
| GET    | `/api/cases/{caseID}/issues/{issueID}/comments?limit=N&offset=N` | none | List comments. |
| POST   | `/api/cases/{caseID}/issues/{issueID}/comments`                  | required | Create. Body: `{kind, body, author_id?}`. `kind` ∈ tool_call/human/agent. |
| GET    | `/api/cases/{caseID}/issues/{issueID}/comments/{commentID}`      | none | Read one. |
| PUT    | `/api/cases/{caseID}/issues/{issueID}/comments/{commentID}`      | required | Update `body` and/or `kind`. |
| POST   | `/api/cases/{caseID}/issues/{issueID}/comments/{commentID}/archive` | required | Soft-delete. |

Actor/kind cross-check: humans can only author `human`
comments; agents can author `agent` or `tool_call`. Other
combinations are rejected with 422.

### Findings

| Method | Path | Actor | Notes |
|--------|------|-------|-------|
| GET    | `/api/cases/{caseID}/findings?limit=N&offset=N`     | none | List findings for a case. |
| POST   | `/api/cases/{caseID}/findings`                      | required | Create. Body: `{source, content, url?, confidence?}`. `confidence` ∈ unverified/probable/confirmed. |
| GET    | `/api/cases/{caseID}/findings/{findingID}`          | none | Read one. |
| PUT    | `/api/cases/{caseID}/findings/{findingID}`          | required | Update mutable fields. Setting `confidence=confirmed` as a non-human is rejected with 403. |
| POST   | `/api/cases/{caseID}/findings/{findingID}/confidence` | required | Update confidence label. Same gating check as PUT. |
| POST   | `/api/cases/{caseID}/findings/{findingID}/archive`  | required | Soft-delete. |

Confidence values map to integers in the database:

- `unverified` → 0
- `probable`   → 50
- `confirmed`  → 100

### Assignment requests

| Method | Path | Actor | Notes |
|--------|------|-------|-------|
| GET    | `/api/cases/{caseID}/issues/{issueID}/assignments?limit=N&offset=N` | none | List requests for an issue. |
| POST   | `/api/cases/{caseID}/issues/{issueID}/assignments`                  | required | Create pending request. Body: `{actor_id?, reason?}`. Default `actor_id` is the calling actor. |
| GET    | `/api/cases/{caseID}/issues/{issueID}/assignments/{requestID}`      | none | Read one. |
| PATCH  | `/api/cases/{caseID}/issues/{issueID}/assignments/{requestID}`      | required | Transition. Body: `{status, reason?}`. `status` ∈ pending/accepted/rejected/revoked. |

State machine:

```
pending ──► accepted ──► revoked
   │
   ├──► rejected
   │
   └──► revoked
```

- `accepted`/`rejected` require a human actor (403 otherwise).
- `revoked` requires the calling agent to be the request's
  `actor_id` (403 otherwise).
- Re-applying the same status is idempotent and returns 200.
- Invalid transitions (e.g. `accepted → pending`) return 409.
- A second pending request for the same `(issue, actor)` pair
  returns 409.

### Partials

The `/partials/...` tree returns HTML fragments for the htmx
UI. v1 emits a small inline rendering that is replaced by real
Go templates in NON-39c. Endpoints:

- `GET /partials/cases`
- `GET /partials/cases/{caseID}`
- `GET /partials/cases/{caseID}/issues`
- `GET /partials/cases/{caseID}/issues/{issueID}`
- `GET /partials/cases/{caseID}/issues/{issueID}/comments`
- `GET /partials/cases/{caseID}/findings`
- `GET /partials/cases/{caseID}/issues/{issueID}/assignments`

## Idempotency

- **Assignment PATCH** is idempotent for transitions that
  preserve the current state.
- **Assignment POST** is non-idempotent by design — duplicate
  pending requests return 409 so the collision is visible.
- **Confidence update** is non-idempotent; the store records
  every change with the actor id and timestamp.

## Curl quickstart

```sh
# 1. create a case (seed an actor first via SQL or admin tool)
curl -X POST http://localhost:8080/api/cases \
  -H "X-Actor: human:<actor-id>" \
  -H "Content-Type: application/json" \
  -d '{"title":"Investigation","status":"open"}'

# 2. add an issue
curl -X POST http://localhost:8080/api/cases/<id>/issues \
  -H "X-Actor: human:<actor-id>" \
  -H "Content-Type: application/json" \
  -d '{"title":"Find subject","status":"todo"}'

# 3. add a comment
curl -X POST http://localhost:8080/api/cases/<cid>/issues/<iid>/comments \
  -H "X-Actor: human:<actor-id>" \
  -H "Content-Type: application/json" \
  -d '{"kind":"human","body":"Starting work"}'

# 4. agent requests assignment
curl -X POST http://localhost:8080/api/cases/<cid>/issues/<iid>/assignments \
  -H "X-Actor: agent:<agent-id>" \
  -H "Content-Type: application/json" \
  -d '{"reason":"I will handle this"}'

# 5. human approves
curl -X PATCH http://localhost:8080/api/cases/<cid>/issues/<iid>/assignments/<rid> \
  -H "X-Actor: human:<human-id>" \
  -H "Content-Type: application/json" \
  -d '{"status":"accepted"}'
```
