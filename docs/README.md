# Documentation

## Rules

- Code is the single source of truth for what it does. Docs explain **why**: design decisions, trade-offs, and cross-module invariants that cannot be inferred from one file.
- Never copy facts that live in code (versions, dependencies, routes, env defaults, schema fields). Link to the source instead.
- Update docs together with any behavior or contract change they describe; if code and a doc disagree, code wins and the doc is a bug.
- Write each paragraph and list item on one line; do not hard-wrap Markdown.

## Index

User guide:

- [`clients.md`](./clients.md): connect mobile and desktop RSS apps via Google Reader or Fever

Development docs:

- [`api-conventions.md`](./api-conventions.md): cross-cutting HTTP API rules (auth, envelopes, cursors, errors, status codes)
- [`backend-design.md`](./backend-design.md): backend choices, data integrity, feed pulling, and filter rule invariants
- [`frontend-design.md`](./frontend-design.md): state boundaries, unread undo behavior, and filter rule UI invariants
- [`agents/`](./agents/): issue tracker, triage labels, and domain-doc conventions for coding agents
