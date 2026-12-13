# Documentation

## How documentation is written here

- Code is the single source of truth for what it does. Docs answer **why**: design decisions, trade-offs, history, and cross-cutting rules that are scattered across the code.
- Never copy facts that already live in a file — versions, dependencies, route inventories, env-var lists and defaults, schema fields. Link to the file instead. The usual truth sources: `backend/go.mod`, `frontend/package.json`, `SetupRouter` in `backend/internal/handler/handler.go`, `backend/internal/store/migrations/`, `frontend/src/routes/`, [`.env.example`](../.env.example).
- Each fact lives in exactly one place. Breaking-change notes and other history are kept once, in the doc that owns the topic.
- Update docs together with any behavior or contract change they describe; if code and a doc disagree, the code wins and the doc is a bug.
- Write each paragraph and list item on one line; do not hard-wrap Markdown. Editing a sentence then never forces a reflow, and phrases stay greppable.

## Index

User guides (linked from the root README):

- `fever-api.md`: Fever protocol compatibility — an external contract with third-party clients
- `greader-api.md`: Google Reader (GReader) protocol compatibility — the other external client contract, including subscription management

Design and contributor docs:

- `api-conventions.md`: cross-cutting HTTP API rules (auth, envelopes, cursors, errors, status codes)
- `backend-design.md`: backend architecture, feed pull strategy, schema and cascade design
- `frontend-design.md`: frontend interaction model, URL state, data-flow and read-state undo design
- `old-database-schema.md`: legacy pre-migrations schema snapshot, kept for migration work only
- `agents/`: issue tracker, triage labels and domain-doc conventions for coding agents
