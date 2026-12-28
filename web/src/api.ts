export interface User {
  id: string; username: string; displayName: string; isAdmin: boolean;
  quotaBytes: number; usedBytes: number; createdAt: number; disabled?: boolean;
}
export type Role = "owner" | "viewer" | "commenter" | "editor";
export type ShareRole = Exclude<Role, "owner">;
export interface DriveNode {
  id: string; parentId?: string; name: string; kind: "file" | "folder";
  size: number; mime?: string; trashedAt?: number; createdAt: number;
  updatedAt: number; ownerName: string; role: Role;
  permission: "owner" | "write" | "read" | "none";
  canDownload: boolean; canComment: boolean; allowEditorShare: boolean;
  restrictDownload: boolean; shared: boolean;
}
export interface Share {
  id: string; nodeId?: string; username: string; displayName: string;
  role: ShareRole; permission: "read" | "write"; restrictDownload: boolean;
  createdAt: number;
}
export interface ShareLink {
  id: string; label: string; role: ShareRole; permission: "read" | "write";
  restrictDownload: boolean; expiresAt?: number; createdAt: number;
}
export interface ShareSettings { allowEditorShare: boolean; restrictDownload: boolean; }
export interface GroupShare {
  id: string; groupId: string; groupName: string; role: ShareRole;
  permission: "read" | "write"; restrictDownload: boolean; createdAt: number;
}
export interface SharesBundle {
  shares: Share[]; links: ShareLink[]; groupShares?: GroupShare[];
  settings: ShareSettings; canShare: boolean;
}
export interface MfaState {
  pending: boolean; enrollRequired: boolean; enabled: boolean; required: boolean;
}
export interface GroupRef { id: string; name: string; }
export interface AdminGroup extends GroupRef { memberCount: number; createdAt: number; }
export interface GroupMember { userId: string; username: string; displayName: string; }
export interface Policy {
  minPasswordLength: number; allowPublicLinks: boolean;
  maxLinkExpiryDays: number; requireTotp: boolean; defaultQuotaBytes: number;
}
export interface HealthCheck {
  id: string; level: "ok" | "warning" | "error" | string;
  message: string; action?: string;
}
export interface HealthReport {
  checks: HealthCheck[]; integrity: string; users: number;
  activeAdmins: number; files: number; blobs: number; orphanBlobs: number;
  orphanBlobFiles: number; missingBlobFiles: number; nodesWithoutBlob: number;
  dbSizeBytes: number; diskFreeBytes: number; diskTotalBytes: number;
  dataDirWritable: boolean;
}
export interface MountAccess {
  mountId: string; subjectType: "user" | "group"; subjectId: string;
  subjectName: string; access: "read" | "write";
}
export interface AdminMount {
  id: string; name: string; rootPath: string; readOnly: boolean;
  createdAt: number; accessList: MountAccess[];
}
export interface UserMount {
  id: string; name: string; readOnly: boolean;
  access: "read" | "write"; createdAt: number;
}
export interface MountEntry {
  name: string; path: string; isDir: boolean; isSymlink?: boolean;
  size: number; modTime: number;
}
export interface TotpStatus {
  enabled: boolean; backupCodesRemaining: number; required: boolean;
  pending: boolean; enrollRequired: boolean;
}
export interface DriveComment {
  id: string; authorName: string; body: string; createdAt: number; mine: boolean;
}
export interface Crumb { id: string; name: string; }
export interface ListResponse { nodes: DriveNode[]; folder?: DriveNode; breadcrumb?: Crumb[]; }
export interface PublicInfo {
  node: DriveNode; nodes: DriveNode[]; breadcrumb: Crumb[]; role: ShareRole;
  permission: "read" | "write"; label: string; expiresAt?: number;
  restrictDownload: boolean; canDownload: boolean; canComment: boolean;
  canEdit: boolean; canShare: boolean;
}
export class ApiError extends Error {
  status: number;
  code: string;
  constructor(status: number, message: string, code = "") {
    super(message); this.status = status; this.code = code;
  }
}
function csrfToken(): string {
  const match = document.cookie.match(/(?:^|;\s*)(?:__Host-)?drive_csrf=([^;]*)/);
  return match ? decodeURIComponent(match[1] ?? "") : "";
}
async function request<T>(method: string, path: string, body?: unknown,
  extraHeaders?: Record<string, string>): Promise<T> {
  const headers: Record<string, string> = { ...extraHeaders };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (method !== "GET") headers["X-CSRF-Token"] = csrfToken();
  const resp = await fetch(path, {
    method, headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  const data = (await resp.json().catch(() => ({}))) as Record<string, unknown>;
  if (!resp.ok || data.status === false) {
    const err = data.error;
    const message = typeof err === "string" && err ? err
      : (err as { message?: string } | undefined)?.message || "Terjadi kesalahan.";
    throw new ApiError(resp.status, message, typeof data.code === "string" ? data.code : "");
  }
  if (data.status === true) return (data.result ?? {}) as T;
  return data as T;
}
const enc = encodeURIComponent;
export const api = {
  status: () => request<{
    setupRequired: boolean; setupTokenRequired?: boolean; user?: User;
    mfa?: MfaState; dataDir?: string; canChooseDataDir?: boolean;
  }>("GET", "/api/status"),
  setupDataDir: (path: string) =>
    request<{ dataDir: string; warnings: string[] }>(
      "POST", "/api/setup/data-dir", { path }),
  setup: (username: string, displayName: string, password: string, setupToken = "") =>
    request<{ user: User }>("POST", "/api/setup", { username, displayName, password },
      setupToken ? { "X-Setup-Token": setupToken } : undefined),
  login: (username: string, password: string, remember: boolean) =>
    request<{ user: User; mfa?: MfaState }>(
      "POST", "/api/login", { username, password, remember }),
  logout: () => request("POST", "/api/logout"),
  logoutAll: () => request("POST", "/api/logout-all"),
  changePassword: (currentPassword: string, newPassword: string) =>
    request("POST", "/api/password", { currentPassword, newPassword }),
  me: () => request<{ user: User; mfa?: MfaState }>("GET", "/api/me"),
  list: (view: string, parent?: string) => {
    const q = new URLSearchParams({ view });
    if (parent) q.set("parent", parent);
    return request<ListResponse>("GET", `/api/list?${q}`);
  },
  search: (q: string) => request<ListResponse>("GET", `/api/search?q=${enc(q)}`),
  createFolder: (parentId: string, name: string) =>
    request<{ node: DriveNode }>("POST", "/api/folders", { parentId, name }),
  patchNode: (id: string, patch: { name?: string; parentId?: string }) =>
    request<{ node: DriveNode }>("PATCH", `/api/nodes/${enc(id)}`, patch),
  trashNode: (id: string) => request("DELETE", `/api/nodes/${enc(id)}`),
  restoreNode: (id: string) => request("POST", `/api/nodes/${enc(id)}/restore`),
  deletePermanent: (id: string) => request("DELETE", `/api/nodes/${enc(id)}/permanent`),
  emptyTrash: () => request("POST", "/api/trash/empty"),
  listShares: (id: string) => request<SharesBundle>("GET", `/api/nodes/${enc(id)}/shares`),
  createShare: (id: string, username: string, role: ShareRole, restrictDownload = false) =>
    request<{ share: Share }>("POST", `/api/nodes/${enc(id)}/shares`,
      { username, role, restrictDownload }),
  deleteShare: (id: string) => request("DELETE", `/api/shares/${enc(id)}`),
  patchSettings: (id: string, patch: Partial<ShareSettings>) =>
    request<{ settings: ShareSettings }>("PATCH", `/api/nodes/${enc(id)}/settings`, patch),
  listLinks: (id: string) => request<{ links: ShareLink[] }>("GET", `/api/nodes/${enc(id)}/links`),
  createLink: (id: string, body: { role: ShareRole; label?: string; restrictDownload?: boolean; expiresAt?: number }) =>
    request<{ link: ShareLink; token: string; path: string }>("POST", `/api/nodes/${enc(id)}/links`, body),
  patchLink: (id: string, patch: { role?: ShareRole; label?: string; restrictDownload?: boolean; expiresAt?: number }) =>
    request<{ link: ShareLink }>("PATCH", `/api/links/${enc(id)}`, patch),
  deleteLink: (id: string) => request("DELETE", `/api/links/${enc(id)}`),
  listComments: (id: string) =>
    request<{ comments: DriveComment[] }>("GET", `/api/nodes/${enc(id)}/comments`),
  createComment: (id: string, body: string) =>
    request<{ comment: DriveComment }>("POST", `/api/nodes/${enc(id)}/comments`, { body }),
  searchUsers: (q: string, nodeId = "") => {
    const params = new URLSearchParams({ q });
    if (nodeId) params.set("nodeId", nodeId);
    return request<{ users: { username: string; displayName: string }[] }>(
      "GET", `/api/users/search?${params}`);
  },
  adminUsers: () => request<{ users: User[] }>("GET", "/api/admin/users"),
  adminCreateUser: (body: Record<string, unknown>) =>
    request<{ user: User }>("POST", "/api/admin/users", body),
  adminPatchUser: (id: string, quotaBytes: number) =>
    request<{ user: User }>("PATCH", `/api/admin/users/${enc(id)}`, { quotaBytes }),
  adminDisableUser: (id: string) =>
    request<{ user: User }>("POST", `/api/admin/users/${enc(id)}/disable`),
  adminEnableUser: (id: string) =>
    request<{ user: User }>("POST", `/api/admin/users/${enc(id)}/enable`),
  adminResetPassword: (id: string, password: string) =>
    request("POST", `/api/admin/users/${enc(id)}/reset-password`, { password }),
  adminRevokeSessions: (id: string) =>
    request("POST", `/api/admin/users/${enc(id)}/revoke-sessions`),
  adminResetTotp: (id: string) =>
    request("POST", `/api/admin/users/${enc(id)}/reset-totp`),

  listGroups: () => request<{ groups: GroupRef[] }>("GET", "/api/groups"),
  createGroupShare: (nodeId: string, groupId: string, role: ShareRole,
    restrictDownload = false) =>
    request<{ groupShare: GroupShare }>(
      "POST", `/api/nodes/${enc(nodeId)}/group-shares`,
      { groupId, role, restrictDownload }),
  deleteGroupShare: (id: string) =>
    request("DELETE", `/api/group-shares/${enc(id)}`),
  adminGroups: () => request<{ groups: AdminGroup[] }>("GET", "/api/admin/groups"),
  adminCreateGroup: (name: string) =>
    request<{ group: AdminGroup }>("POST", "/api/admin/groups", { name }),
  adminRenameGroup: (id: string, name: string) =>
    request<{ group: AdminGroup }>("PATCH", `/api/admin/groups/${enc(id)}`, { name }),
  adminDeleteGroup: (id: string) =>
    request("DELETE", `/api/admin/groups/${enc(id)}`),
  adminGroupMembers: (id: string) =>
    request<{ members: GroupMember[] }>("GET", `/api/admin/groups/${enc(id)}/members`),
  adminAddGroupMember: (id: string, userId: string) =>
    request<{ members: GroupMember[] }>(
      "POST", `/api/admin/groups/${enc(id)}/members`, { userId }),
  adminRemoveGroupMember: (id: string, userId: string) =>
    request("DELETE", `/api/admin/groups/${enc(id)}/members/${enc(userId)}`),

  adminPolicy: () => request<{ policy: Policy }>("GET", "/api/admin/policy"),
  adminPutPolicy: (policy: Policy) =>
    request<{ policy: Policy }>("PUT", "/api/admin/policy", policy),
  adminHealth: () => request<{ health: HealthReport }>("GET", "/api/admin/health"),

  totpStatus: () => request<TotpStatus>("GET", "/api/totp/status"),
  totpEnroll: (password: string) =>
    request<{ secret: string; otpauthUrl: string }>(
      "POST", "/api/totp/enroll", { password }),
  totpConfirm: (code: string) =>
    request<{ backupCodes: string[] }>("POST", "/api/totp/confirm", { code }),
  totpVerify: (code: string) =>
    request<{ user: User; mfa?: MfaState }>("POST", "/api/totp/verify", { code }),
  totpDisable: (password: string, code: string) =>
    request("POST", "/api/totp/disable", { password, code }),

  adminMounts: () => request<{ mounts: AdminMount[] }>("GET", "/api/admin/mounts"),
  adminCreateMount: (body: { name: string; rootPath: string; readOnly: boolean }) =>
    request<{ mount: AdminMount }>("POST", "/api/admin/mounts", body),
  adminPatchMount: (id: string,
    body: { name: string; rootPath: string; readOnly: boolean }) =>
    request<{ mount: AdminMount }>("PATCH", `/api/admin/mounts/${enc(id)}`, body),
  adminDeleteMount: (id: string) =>
    request("DELETE", `/api/admin/mounts/${enc(id)}`),
  adminPutMountAccess: (id: string, access: {
    subjectType: "user" | "group"; subjectId: string; access: "read" | "write";
  }[]) => request<{ mount: AdminMount }>(
    "PUT", `/api/admin/mounts/${enc(id)}/access`, { access }),

  mounts: () => request<{ mounts: UserMount[] }>("GET", "/api/mounts"),
  mountList: (id: string, path: string) =>
    request<{ mount: UserMount; path: string; entries: MountEntry[] }>(
      "GET", `/api/mounts/${enc(id)}/list?path=${enc(path)}`),
  mountMkdir: (id: string, path: string) =>
    request<{ entry: MountEntry }>("POST", `/api/mounts/${enc(id)}/mkdir`, { path }),
  mountRename: (id: string, from: string, to: string) =>
    request<{ entry: MountEntry }>(
      "PATCH", `/api/mounts/${enc(id)}/rename`, { from, to }),
  mountDeleteEntry: (id: string, path: string, recursive: boolean) =>
    request("DELETE",
      `/api/mounts/${enc(id)}/entry?path=${enc(path)}${recursive ? "&recursive=true" : ""}`),
};

export function publicApi(token: string) {
  const base = `/api/public/${enc(token)}`;
  return {
    root: () => request<PublicInfo>("GET", base),
    list: (parent: string) => request<PublicInfo>("GET", `${base}/list?parent=${enc(parent)}`),
    createFolder: (parentId: string, name: string) =>
      request<{ node: DriveNode }>("POST", `${base}/folders`, { parentId, name }),
    patchNode: (id: string, patch: { name?: string; parentId?: string }) =>
      request<{ node: DriveNode }>("PATCH", `${base}/nodes/${enc(id)}`, patch),
    trashNode: (id: string) => request("DELETE", `${base}/nodes/${enc(id)}`),
    listComments: (id: string) =>
      request<{ comments: DriveComment[] }>("GET", `${base}/nodes/${enc(id)}/comments`),
    createComment: (id: string, body: string, displayName = "") =>
      request<{ comment: DriveComment }>("POST", `${base}/nodes/${enc(id)}/comments`,
        displayName ? { body, displayName } : { body }),
    downloadUrl: (id: string) => `${base}/nodes/${enc(id)}/download`,
    contentUrl: (id: string) => `${base}/nodes/${enc(id)}/content`,
    thumbUrl: (id: string) => `${base}/nodes/${enc(id)}/thumb`,
    uploadUrl: (parentId: string, name: string) =>
      `${base}/upload?${new URLSearchParams({ parentId, name })}`,
  };
}
export type PublicApi = ReturnType<typeof publicApi>;
export const downloadUrl = (id: string) => `/api/nodes/${enc(id)}/download`;
export const contentUrl = (id: string) => `/api/nodes/${enc(id)}/content`;
export const thumbUrl = (id: string) => `/api/nodes/${enc(id)}/thumb`;
export const uploadUrl = (parentId: string, name: string) =>
  `/api/upload?${new URLSearchParams({ parentId, name })}`;
export const mountDownloadUrl = (id: string, path: string) =>
  `/api/mounts/${enc(id)}/download?path=${enc(path)}`;
export const mountContentUrl = (id: string, path: string) =>
  `/api/mounts/${enc(id)}/content?path=${enc(path)}`;
export const mountUploadUrl = (id: string, dir: string, name: string) =>
  `/api/mounts/${enc(id)}/upload?${new URLSearchParams({ path: dir, name })}`;

export function uploadTo(url: string, file: File,
  onProgress: (fraction: number) => void,
  multipart = false): Promise<DriveNode> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", url);
    const csrf = csrfToken();
    if (csrf) xhr.setRequestHeader("X-CSRF-Token", csrf);
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(e.loaded / e.total);
    };
    xhr.onload = () => {
      let data: Record<string, unknown> = {};
      try { data = JSON.parse(xhr.responseText); } catch {  }
      if (xhr.status >= 200 && xhr.status < 300 && data.status !== false) {
        const result = (data.status === true ? data.result : data) as
          { node?: DriveNode; entry?: MountEntry };

        resolve(result.node ?? (result.entry as unknown as DriveNode));
      } else {
        const err = data.error;
        const message = typeof err === "string" && err ? err
          : (err as { message?: string } | undefined)?.message || "Unggah gagal.";
        reject(new ApiError(xhr.status, message));
      }
    };
    xhr.onerror = () => reject(new ApiError(0, "Koneksi terputus saat unggah."));
    if (multipart) {
      const form = new FormData();
      form.append("file", file, file.name);
      xhr.send(form);
    } else {
      xhr.send(file);
    }
  });
}
export function uploadFile(parentId: string, file: File,
  onProgress: (fraction: number) => void): Promise<DriveNode> {
  return uploadTo(uploadUrl(parentId, file.name), file, onProgress);
}
export function humanBytes(n: number): string {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let v = n; let i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}
export function humanDate(unix: number): string {
  const d = new Date(unix * 1000);
  const now = new Date();
  if (d.toDateString() === now.toDateString()) {
    return d.toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit" });
  }
  if (d.getFullYear() === now.getFullYear()) {
    return d.toLocaleDateString("id-ID", { day: "numeric", month: "short" });
  }
  return d.toLocaleDateString("id-ID", { day: "numeric", month: "short", year: "numeric" });
}
export function fullDate(unix: number): string {
  return new Date(unix * 1000).toLocaleString("id-ID", {
    day: "numeric", month: "long", year: "numeric", hour: "2-digit", minute: "2-digit",
  });
}
export const roleLabels: Record<Role, string> = {
  owner: "Pemilik", viewer: "Bisa melihat",
  commenter: "Bisa mengomentari", editor: "Bisa mengubah",
};
export function canShareNode(node: DriveNode): boolean {
  return node.role === "owner" || (node.role === "editor" && node.allowEditorShare);
}
export function canEditNode(node: DriveNode): boolean {
  return node.role === "owner" || node.role === "editor";
}
