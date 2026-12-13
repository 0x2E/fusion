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

Open `http://localhost:8080`. The database is created as `fusion.db` in the working directory unless `FUSION_DB_PATH` says otherwise.
</details>

<details>
  <summary><strong>Option 2: Run with Docker</strong></summary>

```shell
docker run -d -p 8080:8080 \
  -v $(pwd)/fusion:/data \
  -e FUSION_PASSWORD="fusion" \
  ghcr.io/0x2e/fusion:latest
```

Open `http://localhost:8080`. The database lives in the mounted `/data` directory.

Docker Compose:

```yaml
services:
  fusion:
    image: ghcr.io/0x2e/fusion:latest
    ports:
      # Bound to localhost for use behind a reverse proxy; use "8080:8080" to expose it directly.
      - "127.0.0.1:8080:8080"
    environment:
      - FUSION_PASSWORD=fusion
    restart: unless-stopped
    volumes:
      - ./data:/data
```

Image tags:

- `latest`: the latest release.
- `main`: the latest development build.
- Full version (e.g. `1.4.2`) and minor version (e.g. `1.4`): breaking changes always bump the minor version, so following a minor tag picks up patch releases without breaking changes, which suits automatic updaters. Read the release notes before moving to a new minor version.
</details>

<details>
  <summary><strong>Option 3: One-click deployment</strong></summary>

- [Deploy on Fly.io](./fly.toml)
- [Deploy on Railway](https://railway.com/template/XSPFK0?referralCode=milo) (community maintained)
</details>

<details>
  <summary><strong>Option 4: Build from source</strong></summary>

Requirements (versions are pinned in-repo): Go per [`backend/go.mod`](./backend/go.mod), Node.js per `engines` in [`frontend/package.json`](./frontend/package.json), and pnpm.

```shell
git clone https://github.com/0x2E/fusion.git && cd fusion
./scripts.sh build
FUSION_PASSWORD="fusion" ./build/fusion
```
</details>

## Configuration

Fusion is configured with environment variables. [`.env.example`](./.env.example) is the complete reference: every variable, its default, and its exact behavior. This section only tells you which ones you need.

### Authentication (required)

Configure a password, OIDC, or both. Running without authentication must be enabled explicitly.

| Method | Variables |
|---|---|
| Password | `FUSION_PASSWORD`, or `FUSION_PASSWORD_FILE` to read it from a file such as a Docker secret |
| Single sign-on (OIDC) | `FUSION_OIDC_ISSUER`, `FUSION_OIDC_CLIENT_ID`, `FUSION_OIDC_CLIENT_SECRET` (or `_FILE`), and `FUSION_OIDC_ALLOWED_USER` (strongly recommended; a future version will require it) |
| No authentication (trusted local networks only) | `FUSION_ALLOW_EMPTY_PASSWORD=true` |

Fever and Google Reader clients sign in with the password, so they do not work in OIDC-only deployments.

### Common setups

| Goal | Variables |
|---|---|
| Change the port or database location | `FUSION_PORT`, `FUSION_DB_PATH` |
| Run behind a reverse proxy | `FUSION_TRUSTED_PROXIES`; with OIDC, also `FUSION_OIDC_REDIRECT_URI` if the proxy does not forward `Host` and `X-Forwarded-Proto` |
| Serve the frontend from a different origin | `FUSION_CORS_ALLOWED_ORIGINS` |
| Subscribe to feeds on localhost or a private network | `FUSION_ALLOW_PRIVATE_FEEDS` |
| Tune feed refresh | `FUSION_PULL_*` |
| Tune login rate limiting | `FUSION_LOGIN_*` |
| Troubleshoot | `FUSION_LOG_LEVEL`, `FUSION_LOG_FORMAT` |

### Backups

All data lives in the SQLite database at `FUSION_DB_PATH`. SQLite runs in WAL mode, so recent writes may sit in the `-wal` file next to it: either stop Fusion and copy the database together with its `-wal` and `-shm` files, or take a live copy with `sqlite3 /path/to/fusion.db ".backup backup.db"`.

## Third-party clients

Fusion speaks two sync protocols, so mobile and desktop RSS apps can use it as their backend:

- [Google Reader API](./docs/greader-api.md): full sync including subscription management (ReadYou, NetNewsWire, Reeder, FeedMe, etc.)
- [Fever API](./docs/fever-api.md): reading and saved state (Reeder, Unread, FeedMe, etc.)

## Contributing

Please report bugs and propose features via [issues](https://github.com/0x2E/fusion/issues); pull requests are not accepted. See [Contributing](./CONTRIBUTING.md) for details, and [`docs/`](./docs/README.md) for design documents.

## Credits

- Feed parsing powered by [gofeed](https://github.com/mmcdole/gofeed)
