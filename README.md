<h1 align="center">HushRing</h1>

HushRing is a local-first secret manager written in Go, which writes the encrypted secrets into per-project SQLite vaults and loads secrets into the process memory via `hush://` protocol references in `.env` files.

> **Status:** All core packages in `internal/`, the `hushring` CLI, the GitHub release workflow, and the Linux/Windows installers are implemented. The desktop GUI (`cmd/hushring-gui`) is still a locked test mockup and not yet wired to real vaults. **Right now, the CLI is fully usable. Still, it is not recommended to use before first release.**

## Features

- **No daemon and no root/admin:** all CLI and GUI commands are oneshot binary.
- **Write only:** no secret values appear in the CLI or GUI. You can only see project names, environment names, and keys.
- **Per-project vaults:** for each project a file `vaults/<project>.db` is created in SQLite DB which makes it possible to remove individual projects, keep projects in a clean and isolated state.
- **Envelope encryption:** a vault always has its DEK (a 32-byte XChaCha20-Poly1305 encryption key) encrypted to slots via Argon2id:
  - **Slot 1 (`daily`):** uses OS keyring, a keyfile (`0400`), `HUSHRING_MASTER_KEY`, or an interactive passphrase prompt.
  - **Slot 2 (`recovery`):** contains an offsite recovery key generated automatically by `init`.
- **Statically linked binaries:** consists of a CLI called `cmd/hushring` and optionally GUI (`cmd/hushring-gui`) built with `gogpu/ui`.
- **Plain `.env` loader too:** if a `.env` file has no `hush://` references, `hushring run` skips vault unlocking and the OS keyring completely and works as a regular `.env` injector with no setup or keys needed.

## CLI Usage

```sh
# Create a project vault and print its one-time recovery key
hushring init hushring

# Manage secrets (values come from masked prompt or --stdin, never CLI flags)
hushring add hushring prod DB_URL
hushring update hushring prod DB_URL
hushring set hushring prod FEATURE_FLAG
hushring delete hushring prod OLD_TOKEN
hushring list hushring prod

# Import plaintext .env (refuses files containing unescaped hush:// references)
hushring import-env hushring dev .env

# Export an encrypted project backup (.bak) and restore it with its recovery key
hushring export hushring [export_dir]
hushring import hushring.bak

# Apply batch directives atomically (or pass "-" to read from stdin)
hushring apply hushring dev changes.hrapply

# Inject secrets in memory and run your app
hushring run --env .env -- python app.py
```

In `.env`, reference secrets with `hush://<project>/<env>/<key>` (escape literal values with `\hush://`):

```env
DB_URL=hush://hushring/prod/DB_URL
API_KEY=hush://hushring/@env/API_KEY # dynamic env resolve from terminal
DOC_LINK=\hush://example/not-a-secret
```

Batch directive format (`.hrapply`):

```text
ADD "STRIPE_KEY" "sk_example"
UPDATE "DB_URL" "postgres://new-host/app"
SET "FEATURE_FLAG" "true"
DELETE "OLD_TOKEN"
```

`DELETE` ignores anything after the key name.

## Storage Paths

| Item | Linux (XDG) | Windows |
| :--- | :--- | :--- |
| Vaults | `~/.local/share/hushring/vaults/<project>.db` | `%APPDATA%\hushring\vaults\<project>.db` |
| Config | `~/.config/hushring/config.json` | `%APPDATA%\hushring\config.json` |
| Keyfile | `~/.config/hushring/master.key` | `%APPDATA%\hushring\master.key` |
| Protocol handler | `~/.local/share/applications/hushring.desktop` | `HKCU\Software\Classes\hush` |

## Repo structure

```
cmd/
  hushring/       # CLI (done)
  hushring-gui/   # Desktop GUI (gogpu/ui mock)
internal/
  config/         # JSON & OS paths (done)
  crypto/         # XChaCha20-Poly1305, Argon2id, envelope key slots, Zero (done)
  envfile/        # .env file parser & circular-ref guard (done)
  protocol/       # hush:// parser & OS registration (done)
  apply/          # Directive parser & tx runner (done)
  unlock/         # Keyring/keyfile/env/prompt resolver (done)
  vault/          # SQLite & transactions (done)
packaging/
  windows/        # NSIS install script & path.ps1 (done)
install.sh        # Linux & Windows(Git Bash) installer (done)
```

## How to develop

Uses Go 1.27+

```bash
# test all code
go test ./...

# build & run CLI
go run ./cmd/hushring

# build & run GUI
go run ./cmd/hushring-gui
```

## License

The code is released under [GNU Affero General Public License v3.0](LICENSE).

Third-party licenses and notices for bundled Go dependencies are listed in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).

## AI Usage Declaration
- AI is used to generate all the test files only
- The current mock GUI is generated with AI
- Design the folder structure, files and what each file would have
- Brainstorming edge cases
- AI has not touched the actual business logic in `internal/` in any way, shape or form. You may fight me on it but remember, a language's syntax and logic stays the same for both human and ai.
- Find bugs and logic fails in the code
- .nsi installer file
- install.sh

## HI (Human Intelligence) Usage Declaration
- HI is used to actually create and edit the files and code in `internal/` except the test files
- create the Readme.md
- final review, testing and manual approval of each commit
- fix bugs and logic fails in the code found by AI
- copying release.yml from my other project and modifying it
- fighting with the internal urge to use AI
