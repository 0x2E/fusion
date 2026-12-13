<h1 align="center">Fusion</h1>
<p align="center">A lightweight RSS reader.</p>
<p align="center"><a href="https://fusion-rss-demo.fly.dev">Live demo</a> (password: <code>demo</code>, resets hourly)</p>

<p align="center">
  <img src="./assets/article_list_light.png" alt="Article list view" width="48.5%" />&nbsp;
  <img src="./assets/article_detail_light.png" alt="Article detail view" width="48.5%" />
</p>

## Features

- Fast reading workflow: unread tracking, bookmarks, search, and Google Reader-style keyboard shortcuts
- Feed management: RSS/Atom parsing, feed auto-discovery, and group organization
- Fever and Google Reader (GReader) API compatibility for third-party clients (Reeder, Unread, FeedMe, ReadYou, NetNewsWire, etc.)
- Responsive web UI with PWA support
- Self-hosting friendly: single binary or Docker deployment
- Built-in i18n: English, Chinese, German, French, Spanish, Russian, Portuguese, Swedish
- No AI features by design: focused, distraction-free RSS reading

## Installation

<details>
  <summary><strong>Option 1 (Recommended): Run pre-built binary from Releases</strong></summary>

Download the binary for your platform from [Releases](https://github.com/0x2E/fusion/releases), then run:

```shell
chmod +x fusion
FUSION_PASSWORD="fusion" ./fusion
```

Windows (PowerShell):

```powershell
$env:FUSION_PASSWORD="fusion"
.\fusion.exe
```

Open `http://localhost:8080`.
</details>

<details>
  <summary><strong>Option 2: Run with Docker</strong></summary>

`latest` is the latest release image.

`main` is the latest development build.

Each release is also tagged with its full version (e.g. `1.4.2`) and its minor version (e.g. `1.4`). Breaking changes always bump the minor version, so following a minor tag picks up patch releases without breaking changes, which suits automatic updaters. Read the release notes before moving to a new minor version.

```shell
docker run -it -d -p 8080:8080 \
  -v $(pwd)/fusion:/data \
  -e FUSION_PASSWORD="fusion" \
  ghcr.io/0x2e/fusion:latest
```

Open `http://localhost:8080`.

Docker Compose example:

```yaml
version: "3"
services:
  fusion:
    image: ghcr.io/0x2e/fusion:latest
    ports:
      - "127.0.0.1:8080:8080"
    environment:
      - FUSION_PASSWORD=fusion
    restart: unless-stopped
    volumes:
      - ./data:/data
```
</details>

<details>
  <summary><strong>Option 3: Build from source</strong></summary>

See [Contributing](./CONTRIBUTING.md).
</details>

<details>
  <summary><strong>Option 4: One-click deployment</strong></summary>

- [Deploy on Fly.io](./fly.toml)
- [Deploy on Railway](https://railway.com/template/XSPFK0?referralCode=milo) (community maintained)
</details>

## Configuration

Most users only need one setting to get started:

- Set `FUSION_PASSWORD`, or configure SSO with `FUSION_OIDC_*` (see below).
- To keep secrets out of the environment (e.g. Docker secrets), `FUSION_PASSWORD` and `FUSION_OIDC_CLIENT_SECRET` can instead be read from a file via `FUSION_PASSWORD_FILE` / `FUSION_OIDC_CLIENT_SECRET_FILE`; each is mutually exclusive with its plain variable.
- For local trusted environments only: set `FUSION_ALLOW_EMPTY_PASSWORD=true` to run without auth when neither a password nor OIDC is configured.

Then configure based on your goal:

- Run locally or on a home server
  - Optional: `FUSION_PORT`, `FUSION_DB_PATH`
- Expose Fusion behind a reverse proxy
  - Configure: `FUSION_TRUSTED_PROXIES`
- Serve the frontend from a different origin than the API
  - Configure: `FUSION_CORS_ALLOWED_ORIGINS`
- Use mobile/desktop Fever clients (Reeder, Unread, FeedMe)
  - Configure: `FUSION_FEVER_USERNAME` (default: `fusion`)
  - Guide: [`docs/fever-api.md`](./docs/fever-api.md)
- Use clients that speak the Google Reader API (ReadYou, NetNewsWire, Reeder, FeedMe)
  - Configure: nothing extra; ClientLogin accepts any username and uses `FUSION_PASSWORD`
  - Guide: [`docs/greader-api.md`](./docs/greader-api.md)
- Use SSO for login (with or without a password)
  - Configure: `FUSION_OIDC_*`
  - Set `FUSION_OIDC_ALLOWED_USER` to your account's email (or `sub`) so only you can sign in, even if your identity provider already restricts access; a future version will require it
  - The callback URL defaults to `scheme://<host>/api/oidc/callback`; set `FUSION_OIDC_REDIRECT_URI` when a reverse proxy does not forward the original `Host` and `X-Forwarded-Proto`
  - Register that callback URL at your identity provider; `https://<host>/oidc/callback` is still accepted, but only when set explicitly in `FUSION_OIDC_REDIRECT_URI`
- Tune feed pull behavior
  - Configure: `FUSION_PULL_INTERVAL`, `FUSION_PULL_TIMEOUT`, `FUSION_PULL_CONCURRENCY`, `FUSION_PULL_MAX_BACKOFF`
  - Optional for private networks: `FUSION_ALLOW_PRIVATE_FEEDS`
- Troubleshoot deployments
  - Configure: `FUSION_LOG_LEVEL`, `FUSION_LOG_FORMAT`

For the complete variable reference, see [`.env.example`](./.env.example).

Legacy env names (`DB`, `PASSWORD`, `PORT`) are still accepted for backward compatibility.

## Documentation

- API conventions (the route inventory lives in `backend/internal/handler/handler.go`): [`docs/api-conventions.md`](./docs/api-conventions.md)
- Fever API compatibility: [`docs/fever-api.md`](./docs/fever-api.md)
- Google Reader API compatibility: [`docs/greader-api.md`](./docs/greader-api.md)
- Backend design: [`docs/backend-design.md`](./docs/backend-design.md)
- Frontend design: [`docs/frontend-design.md`](./docs/frontend-design.md)
- Legacy schema reference (kept for migration work): [`docs/old-database-schema.md`](./docs/old-database-schema.md)

## Development

- Requirements: Go and Node.js versions are pinned by [`backend/go.mod`](./backend/go.mod) and [`frontend/package.json`](./frontend/package.json) (`engines`); plus pnpm
- Helpful commands are in [`scripts.sh`](./scripts.sh)
- Frontend i18n key check: `cd frontend && pnpm run check:i18n`

Example:

```shell
./scripts.sh build
```

## Contributing

Please report bugs and propose features via [issues](https://github.com/0x2E/fusion/issues) — there is no need to open pull requests. See [Contributing](./CONTRIBUTING.md) for local development.

## Credits

- Feed parsing powered by [gofeed](https://github.com/mmcdole/gofeed)
