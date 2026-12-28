# Administration

The admin panel is available to admin accounts from the avatar menu.
It covers users, groups, external storage, policies, and health
checks. The same operations are also available from the
[admin CLI](cli.md).

## Users

- Add users, disable accounts, reset passwords, and revoke sessions.
- An admin cannot disable their own account or the last active admin.
- Each user has a storage quota (15 GiB by default), enforced on
  upload including reservations for concurrent uploads. Trash counts
  against the quota until it is permanently deleted.
- Uploads into a shared folder count against the folder owner's
  quota, not the uploader's.

## Groups

Admins create groups and manage their members. Files and folders can
be shared with a group using the same view, comment, and edit roles
as sharing between users; group members receive the access, and
removing a member revokes it.

![Sharing a file](../assets/screenshots/share-dialog.png)

![Admin panel, groups](../assets/screenshots/admin-groups.png)

## External storage

An admin can mount an existing local server folder into the drive.
A mount can be read-only or read-write, with access granted per user
or per group. Files in a mount remain the original files in that
folder, not blobs. SMB and S3 are not supported yet.

## Policies

Admins control server-wide policies:

- minimum password length;
- whether public links are allowed;
- the maximum public link lifetime;
- the default quota for new users;
- whether two-factor authentication is required.

## Health checks

The health panel reports the setup state, secure-cookie posture,
public link exposure, and admins without a second factor, together
with instance counters. The same checks run from the CLI with
`dgxo-drive admin setupchecks`; see [Admin CLI](cli.md).

![Admin panel, health checks](../assets/screenshots/admin-health.png)
