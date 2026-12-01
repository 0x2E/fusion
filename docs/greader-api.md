# Google Reader API Compatibility

Fusion provides a Google Reader API-compatible endpoint set for third-party
clients that only speak that protocol, such as NetNewsWire (its FreshRSS
account type), ReadYou, and NewsFlash.

## Endpoint

- `POST /accounts/ClientLogin`
- `GET|POST /reader/api/0/<action>`

Request parameters are `application/x-www-form-urlencoded` on POST, query
string on GET. Read endpoints accept both methods. Responses are JSON
regardless of the `output` parameter (Fusion has no legacy XML to serve).

## Authentication

Clients log in with a password; the username is ignored (Fusion is
single-user, the web login also only asks for a password).

- With `FUSION_GREADER_PASSWORD` set, the Google Reader API **only** accepts
  that password, in every deployment mode — including password-less OIDC
  deployments, which is the way to keep a sync API available there.
- Without it, the API falls back to `FUSION_PASSWORD`.
- OIDC-only deployments without `FUSION_GREADER_PASSWORD`: the API is closed
  (401 on every endpoint).
- Anonymous mode (no password, no OIDC): every request passes, no login
  needed.

The login flow is ClientLogin:

```bash
curl -sS -X POST 'https://your-domain/accounts/ClientLogin' \
  -H 'Content-Type: application/x-www-form-urlencoded' \
  --data 'Email=anyone&Passwd=your_password'
```

A successful response carries the token in the `Auth` line. Subsequent
requests send `Authorization: GoogleLogin auth=<Auth>`:

```text
SID=<token>
LSID=<token>
Auth=<token>
```

Properties of the token:

- Stateless, derived from the password. A server restart never logs clients
  out; changing the password invalidates every old token.
- Login attempts share the web login's rate limiter (429 with `Retry-After`
  when exceeded).
- `GET /reader/api/0/token` returns `T=<token>` for clients that fetch one
  explicitly; POST endpoints accept and ignore a `T` parameter.

## Client Setup

- Account type: FreshRSS / Google Reader (NetNewsWire: FreshRSS)
- Server URL: your Fusion base URL, e.g. `https://rss.example.com`
- Username: anything (not validated)
- Password: `FUSION_GREADER_PASSWORD` if set, else `FUSION_PASSWORD`

## Model mapping

| Google Reader | Fusion |
|---|---|
| label / folder | group |
| feed | feed |
| `state/com.google/read` | item read (`unread = 0`) |
| `state/com.google/starred` | bookmark |
| `state/com.google/reading-list` | all items |

Fusion keeps one folder per feed. When a client "adds a feed to a second
label" (`subscription/edit` with `ac=subscribe` on an existing feed), Fusion
treats it as a **move** to the new label.

## The sync clock is arrival time

Google Reader's incremental filters (`ot`, `it`, `ts`) key on the time an item
**arrived in Fusion** (`items.created_at`), not its `pub_date`. A freshly
fetched article can carry a `pub_date` weeks in the past; incremental sync
still returns it, so nothing is missed. `timestampUsec` and `crawlTimeMsec`
carry the same arrival time; `published` carries `pub_date` for display.

Seconds and microseconds are both accepted for `ot`, `it`, and `ts` (values
at or above 10^14 are read as microseconds).

## Implemented endpoints

Read APIs (token-authenticated):

- `user-info` — single-user profile
- `tag/list` — the starred/broadcast states plus one entry per group
- `subscription/list` — feeds with their label and links
- `unread-count` — per feed, per label, and reading-list totals with
  `newestItemTimestampUsec`
- `stream/items/ids` — item ids of a stream; `s` selects it
  (`user/-/state/com.google/reading-list`, `feed/<id>`,
  `user/-/label/<name>`, `user/-/state/com.google/starred`), `xt=read`
  excludes read items, `n` (default 20, max 1000) is the page size, `c` is
  the continuation from the previous page, `r=o` flips to oldest-first,
  `ot`/`it` bound by arrival time. `ot` is **inclusive** and second-grained:
  items that arrived in the same second as `ot` are returned again, and a
  client advancing its watermark should use `ot = newest_seen + 1` (second
  form) to avoid re-reading that boundary second. Inclusivity is deliberate
  — with second-granularity timestamps a strict `>` would silently drop
  any item that arrives later within the same second; re-delivery is
  id-dedupable, a miss is not.
- `stream/items/contents` — full items for repeated `i=<id>` parameters;
  ids may be decimal or the long-form `tag:google.com,2005:reader/item/<hex>`;
  the `categories` array carries the read state, starred state, and the
  feed's label, so a client can derive the current read/star state of
  everything it fetches
- `stream/contents/<streamId>` — the path-form contents endpoint some
  clients use instead of ids+contents; takes the same `n`/`c`/`ot`/`it`/
  `xt`/`r` filters as `stream/items/ids` and returns full items plus a
  `continuation` when more pages may exist

Write APIs:

- `edit-tag` with `i=<id>` and `a=`/`r=` of `read` or `starred`
- `mark-all-read` with `s=<stream>` and optional `ts` (arrival-time cutoff,
  seconds or microseconds); unknown streams are a successful no-op
- `subscription/quickadd` with `quickadd=<feed url>` — creates the feed in
  the default group, runs the same URL validation (SSRF guard) as the web
  UI, and triggers the initial pull; re-adding an existing feed reports it
  without creating a duplicate. A leading `feed/` prefix (as sent by some
  clients) is stripped first.
- `subscription/edit`:
  - `ac=subscribe` with `s=<url or feed/<id>>`, optional
    `a=user/-/label/<name>` (created on demand), optional `t=<title>` — a
    new URL is subscribed, an existing feed is moved to the label. The
    `feed/` prefix may wrap the URL too (`s=feed/<url>`, the protocol's
    standard form, repeated prefixes included) and is stripped before use
  - `ac=edit` with `s=feed/<id>`, optional `t` (rename) and `a` (move)
  - `ac=unsubscribe` with `s=feed/<id>` (or the feed URL) — deletes the
    feed and its items, like the web UI
- `rename-tag` with `s=user/-/label/<old>&a=user/-/label/<new>`
- `disable-tag` with `s=user/-/label/<name>` — deletes the group; its feeds
  move to the default group, which itself cannot be deleted

Clients probe endpoints Fusion does not implement (`preference/list`,
`preference/stream/list`, `friend/list`, and any other unknown action);
they answer an empty result instead of an error so sync never breaks on
them. Share/like/broadcast-style states are accepted on `edit-tag` and
ignored.

## Notes

- Errors follow the web API's JSON shape (`{"error": "..."}`); ClientLogin
  failures use the protocol's `Error=BadAuthentication` with 401.
- Fever (`docs/fever-api.md`) and the web API are unaffected.
- Fresh feeds created from a client keep the feed URL as their name until
  the first pull replaces it with the feed's own title.
