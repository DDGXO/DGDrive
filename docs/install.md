# Installation

## Requirements

Building from source needs Go 1.26 and Node.js with npm. At runtime
DGXO Drive is a single binary with an embedded web interface and an
SQLite metadata database, so no database server, cache server, or
companion service is required.

## Build and first run

```sh
make build
DRIVE_SECURE_COOKIES=0 ./bin/dgxo-drive
```

Open `http://127.0.0.1:8484`. `DRIVE_SECURE_COOKIES=0` is only for
local HTTP on loopback; secure cookies are on by default and required
for HTTPS access.

## Setup wizard

On an empty instance the setup wizard runs in two steps:

1. **Choose the data folder.** Enter an absolute path, for example
   `/var/lib/dgxo-drive/data`. The wizard warns when the folder is not
   empty or cannot be written, and the chosen folder is used for the
   database, file blobs, and temporary uploads from then on.
2. **Create the first admin account.** This account administers the
   instance and adds other users from the avatar menu.

If a setup code is configured (see
[Configuration](configuration.md)), the wizard asks for it before the
admin account is created.

<img src="../assets/screenshots/wizard-mobile.png" alt="Setup wizard on a phone" width="300">

![Sign-in screen on desktop](../assets/screenshots/sign-in.png)

## Running on a server

Point an HTTPS reverse proxy at the application's listen address and
keep secure cookies enabled:

```sh
DRIVE_ADDR=127.0.0.1:8484 DRIVE_DATA_DIR=/var/lib/dgxo-drive/data ./bin/dgxo-drive
```

Alternatively, the application can serve HTTPS directly with
`DRIVE_TLS_CERT` and `DRIVE_TLS_KEY`. For access from outside the LAN,
always serve over HTTPS, either through a reverse proxy or direct
TLS, and never disable secure cookies.

Every environment variable is listed in
[Configuration](configuration.md). Back up the data folder before
upgrading; see [Data and backup](backup.md).
