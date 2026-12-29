# Security Policy

## Supported Versions

| Version | Supported |
| :--- | :--- |
| `1.0.x` | Yes |
| `< 1.0.0` | No |

## Reporting a Vulnerability

Please **do not** report security vulnerabilities through public GitHub issues.

Report them privately via GitHub Security Advisories:
https://github.com/ServerDeveloper9447/hushring/security/advisories/new

Include as much of the following as you can:
- A clear description of the issue and its impact
- Steps to reproduce (or a minimal proof of concept)
- HushRing version (`hushring --version`), OS/arch, and unlock mode

Please never include real secrets, `.env` values, `HUSHRING_MASTER_KEY`, recovery keys, or real vault/backup files in a report.

## Scope

HushRing is a local-first, single-user CLI/TUI secret manager. Reports about the following are in scope:
- Cryptography, key derivation, key slot handling, or vault/backup format flaws
- Secret leakage (e.g., to stdout/stderr, logs, child environments, or temp files)
- Command injection or path traversal in CLI commands, `.env`/`.hrapply` parsing, `hush://` URI handling, or installers (`install.sh`, NSIS)
- Memory/resource exhaustion from untrusted vault or backup inputs

Note on threat model: HushRing protects secrets at rest and avoids exposing plaintext values in CLI/TUI output. It cannot protect against an attacker who already has access to your running OS user session, keyring, keyfile, or memory.
