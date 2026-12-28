# Configuration

All configuration is done through environment variables. A complete
example is in `.env.example`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `DRIVE_ADDR` | `127.0.0.1:8484` | HTTP listen address |
| `DRIVE_DATA_DIR` | `./data` | Data folder: database, blobs, and temporary uploads |
| `DRIVE_MAX_UPLOAD_MB` | empty | Maximum size of one file in MB; empty means no specific limit beyond quota and disk space |
| `DRIVE_SECURE_COOKIES` | `1` | Secure cookies; `0` is only allowed for a local loopback HTTP bind |
| `DRIVE_TRUSTED_PROXY` | `0` | `1` only when a trusted reverse proxy sits in front of the service and its client-IP headers may be trusted |
| `DRIVE_SETUP_TOKEN` | empty | One-time setup code for the first admin (minimum 16 characters); clear it after setup |
| `DRIVE_SETUP_ALLOW_LAN` | `0` | `1` opens first-admin setup from private LAN addresses without a code; turn it off immediately after setup |
| `DRIVE_TLS_CERT` | empty | TLS certificate path when the application serves HTTPS directly |
| `DRIVE_TLS_KEY` | empty | TLS private key path; must be set together with `DRIVE_TLS_CERT` |

Do not enable `DRIVE_TRUSTED_PROXY` when clients can reach the
service directly, because client-IP headers could then be spoofed to
evade rate limiting. Never commit a real `.env` file or private keys
to git.
