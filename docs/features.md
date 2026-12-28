# Features

- **Local multi-user accounts.** First-admin setup, sign in and out,
  password change, sign out everywhere, and an admin panel to add
  users, disable accounts, reset passwords, and revoke sessions. An
  admin cannot disable their own account or the last active admin.
- **Files and folders.** Upload by button or drag and drop with a
  progress panel, download, create folders, rename, move, and delete
  with confirmation. Uploads stream to disk; large files are never
  loaded into RAM.
- **Drive interface.** Grid and list views, sorting, breadcrumbs,
  name search with type filters, a detail panel, context menus, a
  selection bar, and light and dark themes on desktop and mobile.

  ![Drive interface, grid view](../assets/screenshots/desktop.png)

  <img src="../assets/screenshots/mobile.png" alt="Drive interface on a phone" width="300">

- **Preview.** Images (including WebP), text, sandboxed PDF, video,
  and audio, with image thumbnails and previous/next navigation.

  ![File preview](../assets/screenshots/preview.png)

- **Sharing between users.** View, comment, and edit roles, user
  search, and per-person download restrictions. Uploads into a shared
  folder count against the folder owner's quota.
- **Public links.** Many links per file or folder, each with a label,
  a view/comment/edit role, an expiry date, and an optional download
  restriction. Links can be re-roled or revoked at any time; the
  public page needs no account.
- **Comments.** Users and link guests comment on files according to
  the role they were given.
- **Trash and undo.** Trashed items can be restored and are deleted
  permanently after 30 days. Delete and move actions can be undone
  from the toast or with `Ctrl+Z`.
- **Quotas.** A per-user quota (15 GiB by default) is enforced on
  upload, including reservations for concurrent uploads. Trash counts
  against the quota until permanently deleted.
- **Setup wizard.** The first step chooses the data folder (an
  absolute path) before the admin account exists, warning when the
  folder is not empty or cannot be written; the second step creates
  the first admin. See [Installation](install.md).
- **Groups and group sharing.** Admins create groups and manage
  members; files and folders can be shared with a group using the
  same roles as user sharing. See [Administration](admin.md).
- **Local external storage.** An admin mounts an existing local
  server folder into the drive, read-only or read-write, with access
  per user or group. Files in a mount stay the original files, not
  blobs. SMB and S3 are not supported yet.
- **Admin panel and health checks.** Users, groups, external
  storage, policies, and a health panel covering setup, secure
  cookies, public links, and admins without a second factor, with
  instance health counters.
- **Policies.** Minimum password length, whether public links are
  allowed, maximum link lifetime, the default quota for new users,
  and mandatory two-factor authentication.
- **Two-factor authentication.** TOTP with a QR code for
  authenticator apps plus one-time backup codes. A policy can require
  it; disabling it needs the password and a code.
- **Admin CLI.** The `admin` command in the same binary covers
  status, setup checks, users, and groups without opening the web
  interface. See [Admin CLI](cli.md).
- **Keyboard shortcuts.** `/` to search, `F2` to rename, `Delete` to
  move to trash, `Enter` to open, `Ctrl+A` to select all, `Esc` to
  clear the selection, and `Ctrl+Z` to undo.
