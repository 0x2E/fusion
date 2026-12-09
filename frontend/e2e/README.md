# E2E specs

Playwright specs drive the built `fusion` binary through a real browser, so they are the only place that exercises the whole stack. Read this before adding or changing a spec.

Run them with the commands in the root `AGENTS.md`: changes to `frontend/src` or `backend` need `./scripts.sh test-e2e`, because plain `pnpm test:e2e` runs whatever `build/fusion` happens to contain. Spec- and fixture-only changes can use `pnpm test:e2e` once the binary is current.

## Imports

Import `test`, `expect` and fixture types from `../fixtures/app`, never from `@playwright/test` and never app types that a fixture already exposes. Why: one module wires the binary, login, API client and feed server into the `test` object; importing Playwright directly yields a `test` without those fixtures, and ad-hoc app imports hide which parts of a spec are coupled to internals.

The fixtures live in [`fixtures/app.ts`](fixtures/app.ts); read it instead of keeping a helper inventory here. [`specs/bookmark.spec.ts`](specs/bookmark.spec.ts) is a short spec that follows every rule below, and [`specs/refresh.spec.ts`](specs/refresh.spec.ts) shows a held origin.

## Seeding and the behaviour under test

Seed preconditions (groups, feeds, pulled items) through `api` or `seedFeed`; drive the behaviour under test through the UI. Why: a spec must fail on the behaviour it names, not on a setup step that another spec already covers.

Poll the API only for background results the UI cannot show, such as whether a pull was recorded. Why: the UI is the subject; polling for something the screen renders would let a UI regression pass.

Fixture feed paths, item counts and title matchers live in [`fixtures/feeds.ts`](fixtures/feeds.ts); build UI copy such as "4 articles" or "Unread 4" from them instead of literals. Why: a count change then updates every assertion at once, and no spec silently keeps testing an old fixture shape.

A new fixture feed goes into `fixtures/feeds/` together with its entry in `fixtures/feeds.ts`, and each item in it should exist for a reason a spec asserts on. Why: small purpose-built feeds keep failures readable and counts stable.

Setup used by a second spec belongs in `fixtures/`. A spec-local helper for a UI flow used only in that file is fine. Why: duplicated setup drifts, while forcing a single-use helper into fixtures makes the shared surface larger than the suite needs.

## Selectors

Select with `getByRole` (with an accessible name) or `getByLabel`. Scope content assertions to the region that owns the content (`main`, `complementary` or the open dialog); page-wide queries are fine for controls whose accessible name is unique on the page, such as navigation buttons and tabs. No CSS or XPath selectors and no DOM walking (`locator("xpath=..")`, `.locator("div")`, ...). Why: role and name are what users and assistive technology see; structural selectors break on markup changes and silently accept elements with no accessible name.

If an element has no accessible name, fix the app instead of working around it. Why: the workaround hides a real accessibility gap that the spec is in a position to catch.

## Waiting

No `waitForTimeout` or fixed delays. Use web-first assertions, or `expect.poll` with the shared `pullTimeoutMs` from [`fixtures/app.ts`](fixtures/app.ts). A slow origin is held with `feedServer.hold(path)` until the test releases it. Why: a fixed delay guesses how long the app needs, which is slow when generous and flaky when not; holding the origin lets the test observe the state before and after the pull deterministically.

When a spec fails, the report carries the Playwright trace and the test's `fusion.log`; read both before changing waits. Why: most failures that look like timing are a backend error or a missing accessible name, and a longer timeout only hides them.

## Copy

Assert on the `en` dictionary text. `playwright.config.ts` pins `en-US` and `UTC` so locale- and time-sensitive output stays stable. Why: copy assertions catch untranslated or missing keys, which a selector-only spec would miss.

## Names and comments

Name files `<area>.spec.ts`, keep one user path per test, and describe the user-visible behaviour in the test name. Why: a failure should name the path that broke; a test covering several paths leaves the report ambiguous.

Comments say which behaviour a step protects. Do not record commit hashes, issue numbers or fix history. Why: git and the issue tracker own history, while a comment should explain why the assertion is there.

## Scope

E2E covers cross-stack user paths and integration points such as cache invalidation and the UI refreshing after a background pull. Parser edge cases, the full sanitizer matrix and API contract details stay in Go tests and vitest. Why: running those through a browser is slower, harder to diagnose and duplicates coverage that already runs closer to the code.
