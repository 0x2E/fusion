# Security Policy

## Reporting

Report vulnerabilities privately via [GitHub Security Advisories](https://github.com/0x2E/fusion/security/advisories/new), not public issues.

Include the version (`fusion -v`), your deployment and configuration (secrets removed), and a proof of concept that reproduces on the latest release. Test on your own instance, not the public demo.

Only the latest minor release receives fixes. We aim to reply within 7 days on a best-effort basis; there is no bug bounty.

## Scope

Fusion is a self-hosted, single-user app: whoever is signed in owns the instance. Feed content is untrusted, even from feeds the user chose.

In scope:

- Authentication bypass
- Feed content that runs scripts in the UI, or a single feed response that crashes Fusion or exhausts memory or disk
- Reaching private networks while `FUSION_ALLOW_PRIVATE_FEEDS` is off
- Malicious websites acting against a signed-in user (CSRF, cross-origin reads, clickjacking)

Out of scope:

- Anything the signed-in user can already do, or attackers with access to the host
- Behavior enabled by configuration: `FUSION_ALLOW_EMPTY_PASSWORD`, `FUSION_ALLOW_PRIVATE_FEEDS`, OIDC without `FUSION_OIDC_ALLOWED_USER`, a wrong `FUSION_TRUSTED_PROXIES`, or serving without TLS
- The Fever API key scheme, which the protocol mandates, and feed images revealing your IP to the publisher
- Scanner findings, missing headers, or other hardening gaps without a working exploit
- The public demo
