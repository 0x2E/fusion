# Agent Instructions

## Communication

- Use English for all documentation and code comments.
- Challenge proposals when you have a better alternative.

## Project Context

- This project is an open-source, lightweight RSS reader and aggregator. Product principle: keep it simple and restrained. Every feature, option, and piece of state must earn its place; when in doubt, leave it out, and raise scope beyond the request instead of building it.
- HTTP API facts live in code: routes in `backend/internal/handler/handler.go` (`SetupRouter`), response shapes in `backend/internal/model/model.go` and request bodies in the handler files (both mirrored by `frontend/src/lib/api/types.ts`); cross-cutting conventions in `docs/api-conventions.md`.

## Code Standards

- Default to no backward-compatibility work unless explicitly requested; if a change may break data formats, public APIs, or migrations, clearly state the impact.
- Follow `docs/README.md` when writing docs: docs explain why; link to code instead of copying facts from it.
- Comments explain why: complex logic, non-obvious decisions and trade-offs, exported APIs, and TODO/FIXME/NOTE markers with context.

## Verification

Run the check for each side you touched; these are what CI runs:

- Backend: `./scripts.sh test-backend`
- Frontend: `./scripts.sh test-frontend` (install, typecheck, unit tests, i18n completeness)
- E2E: `./scripts.sh test-e2e` (build frontend and binary, then run Playwright against it); read `frontend/e2e/README.md` before writing e2e specs.

For a manual test environment (the user trying a branch or a prototype), use `./scripts.sh dev-env start`; add `--lan` when the user tests from another device. Don't hand-roll servers.

## Go Development

- The Go module lives in `backend/`. After modifying Go code, run `go tool goimports -w .` there.
- Use named SQL parameters (e.g., `:param_name` or `@param_name`).

## Frontend Development

- `routeTree.gen.ts` is generated and gitignored; `pnpm run typecheck` regenerates it.
- `pnpm lint` is currently broken (`typescript-eslint` lacks TypeScript 7 support); leave it out of verification until upstream lands (typescript-eslint/typescript-eslint#10940).
- shadcn components use Base UI (`@base-ui/react`) on the `base-vega` style. Regenerate via CLI (`pnpm dlx shadcn@latest add <component> --overwrite`) instead of hand-editing source files in `frontend/src/components/ui/`.
