<p align="center">
  <img src="assets/logo.svg" alt="DGXO Drive logo" width="96">
</p>

<h1 align="center">DGXO Drive</h1>

<p align="center">
  A self-hosted personal drive with a Google Drive-like interface:
  one Go binary, a TypeScript web app, SQLite metadata, and file
  contents stored as blobs keyed by ID.
</p>

DGXO Drive is built for personal and family use on your own server.
A single binary serves both the API and the web interface, so there is
no database server, cache server, or companion service to maintain.
File names, folders, owners, sharing permissions, and trash state all
live as metadata in SQLite; file contents live as separate blobs.
Renaming, moving, and sharing a file therefore never duplicates the
physical file.

![DGXO Drive on desktop](assets/screenshots/desktop.png)

<p align="center">
  <img src="assets/screenshots/mobile.png" alt="DGXO Drive on a phone" width="300">
</p>

## Highlights

- **Local multi-user accounts** with an admin panel, groups, quotas,
  and optional two-factor authentication (TOTP).
- **Files and folders**: drag-and-drop upload with progress, download,
  rename, move, trash with confirmation and undo, search, sorting,
  grid/list views, and light/dark themes on desktop and mobile.
- **Preview** for images (including WebP), text, sandboxed PDF, video,
  and audio, with image thumbnails.
- **Sharing** between users and groups with view, comment, and edit
  roles, per-person download restrictions, and public links with
  labels, expiry dates, and revocation.
- **External storage**: mount an existing local server folder into the
  drive, read-only or read-write, per user or group.
- **Admin tooling**: a setup wizard, health checks, server policies,
  and an `admin` CLI in the same binary.

## Quick start

Building from source needs Go 1.26 and Node.js with npm.

```sh
make build
DRIVE_SECURE_COOKIES=0 ./bin/dgxo-drive
```

Open `http://127.0.0.1:8484`. The setup wizard asks for a data folder
first, then creates the first admin account.
`DRIVE_SECURE_COOKIES=0` is only for local HTTP on loopback; secure
cookies are on by default and required for HTTPS access.

## Documentation

- [Features](docs/features.md): the full feature list with
  screenshots.
- [Installation](docs/install.md): build, first run, setup wizard,
  and running behind HTTPS.
- [Administration](docs/admin.md): users, groups, quotas, external
  storage, health checks, and policies.
- [Admin CLI](docs/cli.md): the `admin` commands in the same binary.
- [Configuration](docs/configuration.md): every environment variable.
- [Security](docs/security.md): account model, sessions, public links,
  and two-factor authentication.
- [Data and backup](docs/backup.md): data layout, backup, and restore.
- [Development](docs/development.md): project structure and tests.

## License

GNU General Public License version 3 (GPL-3.0). Copyright (C) 2026
Dream & Driven Generation eXperience Operations (DGXO). See `LICENSE`
for the full license text.
