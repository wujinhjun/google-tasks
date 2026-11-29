# Security Policy

## Credential Storage & OAuth Scope

- `gtasks` uses a Google OAuth **Desktop app** client (`client.json`) that you create in your own Google Cloud project.
- OAuth authorization uses PKCE (`S256`), a random `state` parameter, and a local loopback callback (`127.0.0.1`).
- The requested OAuth scope is `https://www.googleapis.com/auth/tasks`, which grants read and write access to all Google Tasks lists and tasks in the authorized account.
- OAuth credentials and tokens are stored locally under `~/Library/Application Support/gtasks/` on macOS. `token.json` is written atomically with `0600` file permissions.
- Never commit `client.json` or `token.json` to version control or share them publicly.

## Reporting a Vulnerability

If you discover a security vulnerability in `gtasks`, please do not open a public issue. Instead, report it privately via GitHub Security Advisories on the repository:

https://github.com/wujinhjun/google-tasks/security/advisories/new
