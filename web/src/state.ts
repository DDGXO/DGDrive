import type { Crumb, DriveNode, MountEntry, User, UserMount } from "./api";

export type View = "my" | "shared" | "recent" | "trash" | "search" | "folder" | "mount" | "admin";
export type AdminTab = "users" | "groups" | "mounts" | "health" | "policy";
export type SortKey = "name" | "modified" | "size";
export type Layout = "grid" | "list";
export type SearchType = "all" | "folder" | "image" | "document" | "video" | "audio" | "other";

export interface AppState {
  user: User;
  view: View;
  folderId: string;
  folder: DriveNode | null;
  breadcrumb: Crumb[];
  nodes: DriveNode[];
  selectedIds: Set<string>;
  anchorId: string;
  detailId: string;
  searchQuery: string;
  searchType: SearchType;
  sortKey: SortKey;
  sortDir: 1 | -1;
  layout: Layout;
  mounts: UserMount[];
  mount: UserMount | null;
  mountPath: string;
  mountEntries: MountEntry[];
  adminTab: AdminTab;
}

export function matchesSearchType(node: DriveNode, type: SearchType): boolean {
  if (type === "all") return true;
  const mime = node.mime ?? "";
  switch (type) {
    case "folder": return node.kind === "folder";
    case "image": return mime.startsWith("image/");
    case "video": return mime.startsWith("video/");
    case "audio": return mime.startsWith("audio/");
    case "document":
      return mime.startsWith("text/") || mime === "application/pdf" ||
        mime.includes("document") || mime.includes("spreadsheet") ||
        mime.includes("presentation") || mime === "application/json";
    case "other":
      return node.kind === "file" && !matchesSearchType(node, "image") &&
        !matchesSearchType(node, "video") && !matchesSearchType(node, "audio") &&
        !matchesSearchType(node, "document");
  }
}

export function visibleNodes(state: AppState): DriveNode[] {
  const base = state.view === "search"
    ? state.nodes.filter((n) => matchesSearchType(n, state.searchType))
    : state.nodes;
  const nodes = [...base];
  const dir = state.sortDir;
  nodes.sort((a, b) => {
    if (a.kind !== b.kind) return a.kind === "folder" ? -1 : 1;
    switch (state.sortKey) {
      case "size": return (a.size - b.size) * dir;
      case "modified": return (a.updatedAt - b.updatedAt) * dir;
      default: return a.name.localeCompare(b.name, "id", { sensitivity: "base" }) * dir;
    }
  });
  return nodes;
}

export const sortedNodes = visibleNodes;

export const viewTitles: Record<string, string> = {
  my: "Drive saya",
  shared: "Dibagikan ke saya",
  recent: "Terbaru",
  trash: "Sampah",
  search: "Hasil pencarian",
  admin: "Panel admin",
};
