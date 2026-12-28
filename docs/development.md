# Development

## Project structure

```text
cmd/drive/          binary entry point and configuration
internal/store/     SQLite metadata: users, nodes, shares, links, sessions
internal/blob/      file content storage keyed by ID
internal/access/    effective permissions for owners, share recipients, and links
internal/auth/      passwords, sessions, and CSRF
internal/thumb/     image thumbnails
internal/mountfs/   safe access to local external-storage folders
internal/httpapi/   HTTP endpoints and public pages
web/src/            TypeScript interface, one module per concern
assets/             logo and its derived assets, plus documentation screenshots
docs/               this documentation
```

## Building and testing

```sh
make build                                   # build the web app and the binary
make test                                    # go vet + go test
cd web && npm ci && npm run typecheck        # type-check the interface
```

## Current limitations

- No desktop or mobile sync client yet.
- No WebDAV yet.
- No file versions yet.
- No online document editing yet.
- No resumable uploads; an interrupted upload restarts from the
  beginning.
- Comments cannot be edited or deleted yet.
- No scheduled encrypted backup yet; backup is manual.
- External storage is local folders only; SMB and S3 do not exist yet.
- Starring, making a copy, password-protected links, and two-factor
  methods other than TOTP do not exist yet.
