# Security

- Local SQLite accounts are the final account model for personal
  self-hosted use; no central identity provider is attached to
  DGXO Drive.
- Passwords are hashed, sessions can be revoked, state-changing
  requests are CSRF-protected, and API endpoints are rate limited.
- Shared files are served with security headers and a sandboxed
  preview, so uploaded HTML or SVG files never run as application
  pages. PDF preview is sandboxed as well.
- Public link secrets are stored as hashes, shown only once when the
  link is created, and links can be revoked or given an expiry date.
  Wrong, revoked, and expired links are rejected uniformly.
- Two-factor authentication uses TOTP with a QR code for
  authenticator apps plus one-time backup codes. A server policy can
  require it; disabling it needs the password and a code. See
  [Administration](admin.md) for the policy and
  [Data and backup](backup.md) for the `totp.key` backup requirement.
- For access from outside the LAN, serve over HTTPS, either through
  a reverse proxy or direct application TLS, and never disable
  secure cookies.

The threat model details live in `SECURITY.md` in the repository
root.
