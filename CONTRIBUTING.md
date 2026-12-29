# Contributing to HushRing

Thanks for helping out. Bug fixes, docs updates, and small focused features are welcome.

## Setup

Requires Go 1.27+.

```sh
git clone https://github.com/ServerDeveloper9447/hushring.git
cd hushring
go test ./...
go run ./cmd/hushring
```

## Making a change

1. Open an issue first for bigger changes or new features so we can align before you write a lot of code.
2. Keep PRs small and focused on one thing.
3. Add or update tests for behavior changes and bug fixes.
4. Run checks before opening a PR:
   ```sh
   gofmt -w .
   go vet ./...
   go test ./...
   ```
5. Use [Conventional Commits](https://www.conventionalcommits.org/) for commit messages (e.g., `fix(vault): ...`, `feat(tui): ...`, `docs: ...`).
6. If you add, remove, or bump a Go module in `go.mod`, run `go mod tidy` and update `THIRD_PARTY_NOTICES.txt` to match.

## Security & Privacy

- Do **not** report security issues in public issues or PRs — see [SECURITY.md](SECURITY.md).
- Never commit real secrets, `.env` files, keys, or vault/backup files (`.db`, `.bak`).

## License

By contributing, you agree that your changes will be licensed under the [GNU Affero General Public License v3.0](LICENSE).
