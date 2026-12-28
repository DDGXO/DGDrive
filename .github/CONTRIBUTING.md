# Contributing

Thanks for your interest in DGXO Drive.

## Development setup

You need Go (the version in `go.mod`), Node.js, and a C compiler, because the SQLite driver uses cgo.

```sh
make build
./bin/dgxo-drive
```

The web interface is built into the server binary, so the result is a single program.

## Running checks

```sh
go vet ./...
go test ./...
cd web && npm ci && npm run typecheck && npm run build
```

Please make sure all of these pass before opening a pull request.

## Code rules

- Keep units small and single-purpose. A new feature belongs in a new unit, not piled into an existing one.
- Default to zero comments. A comment is a rare exception, only when the reason behind the code cannot be read from the code itself. Short comments are not automatically acceptable, and comments that narrate what the code does are removed.
- Names should explain themselves without needing a comment next to them.
- Do not change behaviour in a cleanup-only change.

## Pull requests

- Keep each pull request to one change.
- Describe what changed and how you verified it.
- Add or update tests for behaviour changes.

## Licence

By contributing, you agree that your contribution is licensed under the GNU General Public License version 3 (GPL-3.0), the same licence as the project. See `LICENSE`.
