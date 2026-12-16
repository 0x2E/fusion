# Third-Party Clients

Fusion supports two sync protocols so mobile and desktop RSS apps can use it as their backend:

- **Google Reader** (recommended) — full sync, including subscribing to and organizing feeds. Works with Reeder, NetNewsWire, ReadYou, FeedMe, FocusReader, and others.
- **Fever** — reading, read state, and saved items only. Useful for apps that only support Fever, such as Unread.

Both protocols sign in with `FUSION_PASSWORD`, so they are disabled in OIDC-only deployments. In anonymous mode (`FUSION_ALLOW_EMPTY_PASSWORD=true`), Google Reader accepts any password and Fever uses an empty password (`md5("fusion:")`). Always put Fusion behind HTTPS outside a trusted LAN: client credentials grant full access and are only revoked when you change `FUSION_PASSWORD`.

## Google Reader

Use these settings in your RSS app:

- **Account type**: `Google Reader` (in apps without a generic Google Reader option, such as NetNewsWire, choose `FreshRSS`).
- **Server URL**: your Fusion base URL, e.g. `https://rss.example.com` or `http://192.168.1.10:8080`. Do not append `/api`, `/reader`, or `/accounts/ClientLogin`.
- **Username**: anything. Fusion is single-user and only checks the password.
- **Password**: your `FUSION_PASSWORD`.

### Test connection

Request a token:

```bash
curl -sS -X POST 'https://your-domain/accounts/ClientLogin' \
  -H 'Content-Type: application/x-www-form-urlencoded' \
  --data 'Email=fusion&Passwd=your_password'
```

Use the `Auth=` value from the response to verify access:

```bash
curl -sS 'https://your-domain/reader/api/0/user-info' \
  -H 'Authorization: GoogleLogin auth=<Auth value>'
```

### Limitations

- **One folder per feed**: Fusion puts each feed in a single group, so adding a second label moves the feed.
- **Orphaned bookmarks**: Starred items only show bookmarks whose original article still exists. Bookmarks saved from deleted feeds remain visible in the web UI.
- **No authors or social features**: Item authors are empty, and tags other than read/starred are ignored.
- **Deleting a folder**: Deleting a label moves its feeds to `Default`. Some clients (like NetNewsWire) unsubscribe every feed in a folder before deleting it; that is client behavior.

## Fever

Use these settings in your RSS app:

- **Account type**: `Fever`
- **Server URL**: your Fusion base URL. If your app asks for a specific Fever path, try `/fever`, `/fever/`, or `/fever.php`.
- **Username**: `FUSION_FEVER_USERNAME` (default: `fusion`).
- **Password**: your `FUSION_PASSWORD`.

If Fusion runs behind a reverse proxy, make sure `POST /fever*` is forwarded unchanged.

### Test connection

Compute the API key (`md5(username:password)`):

```bash
# Linux
printf 'fusion:your_password' | md5sum | cut -d' ' -f1

# macOS
md5 -q -s 'fusion:your_password'
```

Verify access (a working response includes `"auth": 1` and `"api_version": 3`):

```bash
curl -sS -X POST 'https://your-domain/fever' \
  -H 'Content-Type: application/x-www-form-urlencoded' \
  --data 'api=1&api_key=<api_key>'
```

### Limitations

- Covers reading, read/unread state, and saved items (mapped to Fusion bookmarks), not subscription management.
- `links`, `sparks`, and `kindlings` are not supported.
