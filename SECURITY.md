# Security Policy

## Supported versions

Only the latest minor release line receives security fixes. Breaking changes always bump the minor version, so upgrading to the latest patch release of your minor line is safe; to get fixes, move to the latest minor. See [Releases](https://github.com/0x2E/fusion/releases).

## Reporting a vulnerability

Report privately through [GitHub Security Advisories](https://github.com/0x2E/fusion/security/advisories/new). Do not open public issues, discussions, or pull requests for vulnerabilities.

Please include:

- The Fusion version (`fusion -v`) and how it is deployed
- The relevant configuration, with secrets removed
- Steps to reproduce and a proof of concept that works against the latest release
- The impact: what an attacker gains, and from which position (see below)

Reproduce on your own instance. Do not scan or load-test the public demo.

## What to expect

Fusion is maintained by a small team on a best-effort basis. We aim to reply within 7 days, but cannot promise a fix timeline. There is no bug bounty. Confirmed issues are fixed and disclosed through a GitHub Security Advisory that credits the reporter, unless you prefer otherwise.

## Threat model

Fusion is a self-hosted, single-user reader. Whoever is signed in owns the instance, so there is no privilege boundary between the signed-in user and the server. Reports are judged by who the attacker is.

### In scope

- **Unauthenticated network attackers**: authentication bypass, session forgery, flaws in the OIDC login flow, or bypassing login rate limiting under the default configuration.
- **Feed content**: feeds are untrusted input even though the user chose to subscribe. They carry third-party content (forums, issue trackers, social media), change owners when domains expire, and may be served over plain HTTP. In scope:
  - Script execution in the Fusion UI through feed content (XSS)
  - A single feed response that crashes Fusion or grows its memory or disk use without bound
- **Private-network access** while `FUSION_ALLOW_PRIVATE_FEEDS` is off, whether through a feed redirect or a URL the user enters.
- **Malicious websites** visited by a signed-in user: CSRF, cross-origin reads of Fusion data, clickjacking.

### Out of scope

- Anything the signed-in user can do, including self-XSS, heavy resource use (such as adding thousands of feeds), and requests routed through a per-feed proxy the user configured.
- Attackers with access to the host, the database file, the environment, or the process.
- Network attackers against deployments served over plain HTTP. TLS is the job of the reverse proxy.
- Behavior the operator opted into or misconfigured:
  - No authentication with `FUSION_ALLOW_EMPTY_PASSWORD=true`
  - Private-network requests with `FUSION_ALLOW_PRIVATE_FEEDS=true`
  - Any identity-provider account signing in when OIDC is enabled without `FUSION_OIDC_ALLOWED_USER`
  - Spoofed client IPs caused by a wrong `FUSION_TRUSTED_PROXIES`
  - Weak passwords, or brute force within the configured rate limits
- The Fever API key scheme, which the Fever protocol mandates (see [`docs/fever-api.md`](./docs/fever-api.md)).
- Feed content loading images and other resources directly from their origin, which reveals the reader's IP address to the feed publisher. This is a known privacy trade-off.
- Feeds that are merely large, slow, frequently updated, or carry offensive or phishing content.
- Findings from dependency or container-image scanners without a demonstrated way to exploit them in Fusion.
- Missing security headers or hardening best practices without a demonstrated exploit, version disclosure, and logout CSRF.
- The container running as root, which is already tracked in the [`Dockerfile`](./Dockerfile).
- The public demo: its password is public and its data resets hourly.
- Reports without a reproducible proof of concept against the latest release, including unverified AI-generated reports.
