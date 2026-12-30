<p align="center">
  <img src="assets/logo.png" alt="HushRing logo" width="128">
</p>
<h1 align="center">HushRing</h1>

HushRing is a local-first secret manager written in Go, which writes the encrypted secrets into per-project SQLite vaults and loads secrets into the process memory via `hush://` protocol references in `.env` files.

## Features

- **No daemon and no root/admin:** all CLI and TUI commands run from a single oneshot binary.
- **Write only:** no secret values appear in the CLI or TUI. You can only see project names, environment names, and keys.
- **Per-project vaults:** for each project a file `vaults/<project>.db` is created in SQLite DB which makes it possible to remove individual projects, keep projects in a clean and isolated state.
- **Envelope encryption:** a vault always has its DEK (a 32-byte XChaCha20-Poly1305 encryption key) encrypted to slots via Argon2id:
  - **Slot 1 (`daily`):** uses OS keyring, a keyfile (`0400`), `HUSHRING_MASTER_KEY`, or an interactive passphrase prompt.
  - **Slot 2 (`recovery`):** contains an offsite recovery key generated automatically by `init`.
- **Statically linked binaries:** consists of a CLI cum TUI called `cmd/hushring`
- **Plain `.env` loader too:** if a `.env` file has no `hush://` references, `hushring run` skips vault unlocking and the OS keyring completely and works as a regular `.env` injector with no setup or keys needed.
- **Browser URL support:** open any `hush://` URL in browser and it opens the TUI for that project and env.
- **Works with anything:** any language, app, or tool that can read environment variable works.

## Disclaimer
HushRing only protects secrets from being leaked by user error (plaintext .env files, git commits, or shell history) by using the OS keyring (default). It cannot protect secrets from being read by malicious software running with the same permissions as the user.

## Usage

HushRing can be used either by direct commands or via the TUI.

### TUI Demo

![TUI Demo](assets/hushring.gif)

### CLI Commands
```sh
# Secret Management Commands (values come from masked prompt or --stdin, never CLI flags)
hushring add hushring prod DB_URL
hushring delete hushring prod OLD_TOKEN
hushring set hushring prod FEATURE_FLAG
hushring update hushring prod DB_URL

# Project Management Commands
hushring delete-env hushring dev                      # delete all keys in an environment
hushring delete-project hushring                      # delete a project's vault
hushring export hushring [export_dir]                 # export encrypted backup (.bak); pass --force to overwrite
hushring import hushring.bak                          # restore backup with its recovery key; pass --force to overwrite existing keys
hushring init hushring                                # create a project vault and print its one-time recovery key

# Workflow Commands
hushring apply hushring dev changes.hrapply           # apply batch directives atomically ("-" for stdin, --delete to remove file after)
hushring import-env hushring dev .env                 # import plaintext .env (refuses unescaped hush:// refs)
hushring run --env .env --target prod -- python app.py # inject secrets in memory and run (--target only needed for @env)

# Additional Commands
hushring list [project] [env]                         # list projects, keys in a project, or keys in an env
```

Run `hushring --help` or `hushring <command> --help` for full usage and flags (including `completion` and `-v`/`--version`).

In `.env`, reference secrets with `hush://<project>/<env>/<key>` (escape literal values with `\hush://`):

```env
# Incorrect
DB_URL=hush://hushring/prod/DB_URL?sslmode=require # hushring will strip the fragments and query params and resolve only hush://hushring/prod/DB_URL

# Correct
DB_URL=hush://hushring/prod/DB_URL
API_KEY=hush://hushring/@env/API_KEY # dynamic env resolve from terminal via --target flag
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

## Installation
### Windows:
Two ways to install
- Download and run the setup exe from releases
- Run this `curl -fsSL https://github.com/ServerDeveloper9447/hushring/releases/latest/download/install.sh | bash` in Git Bash

### Linux
- Run `curl -fsSL https://github.com/ServerDeveloper9447/hushring/releases/latest/download/install.sh | bash`

## Uninstallation
### Windows:
- Open Settings -> Apps -> Installed apps (or press `WIN + R` and type `ms-settings:appsfeatures` and hit enter) and Uninstall hushring from there

### Linux
- Run `curl -fsSL https://github.com/ServerDeveloper9447/hushring/releases/latest/download/install.sh | bash -s -- --uninstall`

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
  hushring/       # CLI cum TUI (done)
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
```

## License

The code is released under [GNU Affero General Public License v3.0](LICENSE).

Third-party licenses and notices for bundled Go dependencies are listed in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).

## AI Usage Declaration
- AI is used to generate all the test files only
- Design the folder structure, files and what each file would have
- Brainstorming edge cases
- AI has not touched the actual business logic in `internal/` in any way, shape or form. You may fight me on it but remember, a language's syntax and logic stays the same for both human and ai.
- Find bugs and logic fails in the code
- .nsi installer file
- install.sh
- the tui

## HI (Human Intelligence) Usage Declaration
- HI is used to actually create and edit the files and code in `internal/` except the test files
- create the Readme.md
- final review, testing and manual approval of each commit
- fix bugs and logic fails in the code found by AI
- copying release.yml from my other project and modifying it
- fixing the bugs from ai in tui, install.sh and .nsi installer file
- fighting with the internal urge to use AI
