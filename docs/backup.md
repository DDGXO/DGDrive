# Data and backup

## Data layout

```text
data/
  drive.db        SQLite metadata: users, nodes, shares, links, sessions, quotas
  blobs/xx/<id>   file contents, keyed by a random ID, not by file name
  totp.key        encryption key for TOTP secrets (0600, created when 2FA is used)
  tmp/            unfinished uploads
```

The SHA-256 hash of every blob is stored for integrity checking.
Deduplication is deliberately disabled so quota accounting and
deletion stay simple and predictable.

## Backup

Scheduled automatic backup does not exist yet; backup is manual.
Stop the server (or use a filesystem snapshot), then copy the
**entire** data folder:

```sh
cp -a data data-backup-$(date +%F)
```

A backup must contain **`drive.db` + `blobs/` + `totp.key`** from the
same moment. Without `totp.key`, the TOTP secrets in the database
cannot be opened and every second factor is lost. The database and
the blobs must come from the same moment: backing up only the
database produces a file list without contents, and backing up only
the blobs produces contents without names, owners, or permissions.

## Restore

Stop the server, replace the data folder with the backup copy as a
whole, and start again with `DRIVE_DATA_DIR` pointing at that folder.
