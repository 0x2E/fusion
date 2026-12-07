# Public demo

Config for <https://fusion-rss-demo.fly.dev> (password: `demo`), hosted on
Fly.io so that a public, shared-password instance stays isolated from any
infrastructure we care about.

## How it works

- **Hourly reset without a scheduler.** `entrypoint.sh` runs Fusion under
  `timeout`. When it exits, the `always` restart policy starts the Machine
  again, and Fly resets the rootfs on every start. No volume is mounted, so the
  database starts empty each time. Downtime is a few seconds.
- **Sample data.** After each start, `entrypoint.sh` logs in through the API
  and imports `feeds.json`. Group IDs in that file assume a fresh database.
- **Tracking main.** `.github/workflows/demo.yml` redeploys after the `docker`
  workflow publishes a new `:main` image. It needs the `FLY_API_TOKEN` repo
  secret, ideally a deploy token scoped to this app
  (`fly tokens create deploy -a fusion-rss-demo`).

## Deploying by hand

Run from this directory; flyctl resolves `[[files]]` paths against the
working directory:

```sh
cd deploy/demo
fly deploy --config fly.toml --ha=false
```
