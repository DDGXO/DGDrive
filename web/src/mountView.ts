import {
  api, humanBytes, humanDate, mountContentUrl, mountDownloadUrl,
  mountUploadUrl, type DriveNode, type MountEntry, type UserMount,
} from "./api";
import { confirmDialog, newFolderDialog, renameDialog } from "./dialogs";
import { fileIcon, folderIcon, icon } from "./icons";
import { openPreview } from "./preview";
import type { AppState } from "./state";
import { el, esc, showMenu, toast, type MenuItem } from "./ui";
import { enqueueUploads } from "./upload";

export function mountWritable(mount: UserMount): boolean {
  return mount.access === "write" && !mount.readOnly;
}

export function mountIcon(size = 72): string {
  return `<span class="mount-icon" style="width:${size}px;height:${size}px">` +
    `${folderIcon(size)}<span class="mount-badge">${icon("cloud", Math.max(10, Math.round(size / 3.2)))}</span></span>`;
}

export function renderMountCards(
  container: HTMLElement, mounts: UserMount[], layout: string,
  openMount: (mount: UserMount) => void,
): void {
  if (!mounts.length) return;
  container.append(el("div", "section-title", "External storage"));
  if (layout === "list") {
    const table = el("table", "list");
    const tbody = el("tbody");
    for (const mount of mounts) {
      const tr = el("tr", "row mount-row");
      const nameCell = el("td", "name-cell");
      const wrap = el("div", "name-wrap");
      wrap.append(el("span", "", mountIcon(26)));
      wrap.append(el("span", "nm", esc(mount.name)));
      if (!mountWritable(mount)) {
        wrap.append(el("span", "mount-chip", "Hanya baca"));
      }
      nameCell.append(wrap);
      tr.append(nameCell,
        el("td", "col-owner", "External storage"),
        el("td", "", esc(humanDate(mount.createdAt))),
        el("td", "col-size", "-"), el("td"));
      wireOpen(tr, () => openMount(mount));
      tbody.append(tr);
    }
    table.append(tbody);
    container.append(table);
    return;
  }
  const grid = el("div", "grid");
  for (const mount of mounts) {
    const card = el("div", "card mount-card");
    const head = el("div", "card-head");
    head.append(el("span", "", mountIcon(24)));
    head.append(el("span", "card-name", esc(mount.name)));
    const thumb = el("div", "card-thumb", mountIcon(72));
    const meta = el("div", "card-meta",
      `External storage · ${mountWritable(mount) ? "bisa ubah" : "hanya baca"}`);
    card.append(head, thumb, meta);
    wireOpen(card, () => openMount(mount));
    grid.append(card);
  }
  container.append(grid);
}

function wireOpen(element: HTMLElement, open: () => void): void {
  element.onclick = () => {
    element.parentElement?.querySelectorAll(".selected")
      .forEach((n) => n.classList.remove("selected"));
    element.classList.add("selected");
  };
  element.ondblclick = open;
  let lastTap = 0;
  element.addEventListener("touchend", () => {
    const now = Date.now();
    if (now - lastTap < 350) open();
    lastTap = now;
  });
}

const MIME_BY_EXT: Record<string, string> = {
  png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg",
  gif: "image/gif", webp: "image/webp", txt: "text/plain",
  log: "text/plain", md: "text/markdown", json: "application/json",
  pdf: "application/pdf", mp4: "video/mp4", webm: "video/webm",
  mp3: "audio/mpeg", ogg: "audio/ogg", wav: "audio/wav",
};
export function mountMime(name: string): string {
  const ext = name.includes(".") ? name.split(".").pop()!.toLowerCase() : "";
  return MIME_BY_EXT[ext] ?? "application/octet-stream";
}

export interface MountContext {
  state: AppState;
  navigate: (path: string) => void;
  refresh: () => Promise<void>;
}

function sortedEntries(state: AppState): MountEntry[] {
  const entries = [...state.mountEntries];
  const dir = state.sortDir;
  entries.sort((a, b) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    switch (state.sortKey) {
      case "size": return (a.size - b.size) * dir;
      case "modified": return (a.modTime - b.modTime) * dir;
      default: return a.name.localeCompare(b.name, "id", { sensitivity: "base" }) * dir;
    }
  });
  return entries;
}

export function renderMount(container: HTMLElement, ctx: MountContext): void {
  const { state } = ctx;
  const mount = state.mount;
  container.innerHTML = "";
  if (!mount) return;
  const writable = mountWritable(mount);
  const toolbar = el("div", "mount-toolbar");
  toolbar.append(el("span", "mount-chip big",
    writable ? "External storage · bisa mengubah" : "External storage · hanya baca"));
  if (writable) {
    const folderBtn = el("button", "btn text",
      `${icon("folderPlus", 18)}<span>Folder baru</span>`);
    folderBtn.onclick = () => newMountFolder(ctx);
    const uploadBtn = el("button", "btn text",
      `${icon("upload", 18)}<span>Unggah file</span>`);
    uploadBtn.onclick = () => pickMountUpload(ctx);
    toolbar.append(folderBtn, uploadBtn);
  }
  container.append(toolbar);
  const entries = sortedEntries(state);
  if (!entries.length) {
    container.append(el("div", "empty",
      `<div style="color:var(--faint)">${icon("cloud", 96)}</div>
       <h2>Folder ini kosong</h2>
       <p>${writable
        ? "Seret file ke sini atau pakai tombol Unggah file."
        : "Belum ada file di folder external storage ini."}</p>`));
    return;
  }
  if (state.layout === "grid") {
    const folders = entries.filter((e) => e.isDir);
    const files = entries.filter((e) => !e.isDir);
    if (folders.length) {
      container.append(el("div", "section-title", "Folder"));
      container.append(mountGrid(folders, ctx, entries));
    }
    if (files.length) {
      container.append(el("div", "section-title", "File"));
      container.append(mountGrid(files, ctx, entries));
    }
  } else {
    container.append(mountList(entries, ctx));
  }
}

function mountGrid(
  entries: MountEntry[], ctx: MountContext, ordered: MountEntry[],
): HTMLElement {
  const grid = el("div", "grid");
  for (const entry of entries) {
    const card = el("div", "card");
    const head = el("div", "card-head");
    head.append(el("span", "", entry.isDir
      ? folderIcon(24) : fileIcon(entry.name, mountMime(entry.name), 24)));
    head.append(el("span", "card-name", esc(entry.name)));
    head.append(kebab(entry, ctx, ordered));
    const thumb = el("div", "card-thumb");
    if (entry.isDir) {
      thumb.innerHTML = folderIcon(72);
    } else if (mountMime(entry.name).startsWith("image/")) {
      const img = el("img");
      img.alt = "";
      img.loading = "lazy";
      img.onerror = () => { thumb.innerHTML = fileIcon(entry.name, mountMime(entry.name), 72); };
      img.src = mountContentUrl(ctx.state.mount!.id, entry.path);
      thumb.append(img);
    } else {
      thumb.innerHTML = fileIcon(entry.name, mountMime(entry.name), 72);
    }
    const meta = el("div", "card-meta",
      `<span>${esc(humanDate(entry.modTime))}</span>` +
      (entry.isDir ? "" : `<span>·</span><span>${humanBytes(entry.size)}</span>`));
    card.append(head, thumb, meta);
    wireEntry(card, entry, ctx, ordered);
    grid.append(card);
  }
  return grid;
}

function mountList(entries: MountEntry[], ctx: MountContext): HTMLElement {
  const table = el("table", "list");
  table.innerHTML = `<thead><tr>
    <th>Nama</th><th class="col-owner">Sumber</th>
    <th>Terakhir diubah</th><th class="col-size">Ukuran</th><th></th>
  </tr></thead>`;
  const tbody = el("tbody");
  for (const entry of entries) {
    const tr = el("tr", "row");
    const nameCell = el("td", "name-cell");
    const wrap = el("div", "name-wrap");
    wrap.append(el("span", "", entry.isDir
      ? folderIcon(24) : fileIcon(entry.name, mountMime(entry.name), 24)));
    wrap.append(el("span", "nm", esc(entry.name)));
    nameCell.append(wrap);
    const actionCell = el("td");
    actionCell.append(kebab(entry, ctx, entries, "row-kebab"));
    tr.append(nameCell, el("td", "col-owner", esc(ctx.state.mount!.name)),
      el("td", "", esc(humanDate(entry.modTime))),
      el("td", "col-size", entry.isDir ? "-" : humanBytes(entry.size)),
      actionCell);
    wireEntry(tr, entry, ctx, entries);
    tbody.append(tr);
  }
  table.append(tbody);
  return table;
}

function kebab(
  entry: MountEntry, ctx: MountContext, ordered: MountEntry[],
  cls = "card-kebab",
): HTMLElement {
  const btn = el("button", cls, icon("dots", 20));
  btn.title = "Tindakan lain";
  btn.onclick = (e) => {
    e.stopPropagation();
    const r = btn.getBoundingClientRect();
    showMenu(r.left - 200, r.bottom + 4, mountMenu(entry, ctx, ordered));
  };
  return btn;
}

function wireEntry(
  element: HTMLElement, entry: MountEntry, ctx: MountContext,
  ordered: MountEntry[],
): void {
  wireOpen(element, () => openEntry(entry, ctx, ordered));
  element.oncontextmenu = (e) => {
    e.preventDefault();
    showMenu(e.clientX, e.clientY, mountMenu(entry, ctx, ordered));
  };
}

function asNode(entry: MountEntry): DriveNode {
  return {
    id: entry.path, name: entry.name,
    kind: entry.isDir ? "folder" : "file", size: entry.size,
    mime: mountMime(entry.name), createdAt: entry.modTime,
    updatedAt: entry.modTime, ownerName: "", role: "viewer",
    permission: "read", canDownload: true, canComment: false,
    allowEditorShare: false, restrictDownload: false, shared: false,
  };
}

function openEntry(entry: MountEntry, ctx: MountContext, ordered: MountEntry[]): void {
  const mount = ctx.state.mount!;
  if (entry.isDir) {
    ctx.navigate(entry.path);
    return;
  }
  const files = ordered.filter((e) => !e.isDir).map(asNode);
  openPreview(files, asNode(entry), {
    contentUrlFor: (n) => mountContentUrl(mount.id, n.id),
    downloadUrlFor: (n) => mountDownloadUrl(mount.id, n.id),
    canDownload: () => true,
  });
}

function mountMenu(
  entry: MountEntry, ctx: MountContext, ordered: MountEntry[],
): MenuItem[] {
  const mount = ctx.state.mount!;
  const writable = mountWritable(mount);
  const items: MenuItem[] = [
    { label: entry.isDir ? "Buka" : "Pratinjau", icon: "eye",
      onClick: () => openEntry(entry, ctx, ordered) },
  ];
  if (!entry.isDir) {
    items.push({ label: "Unduh", icon: "download", onClick: () => {
      const a = el("a");
      a.href = mountDownloadUrl(mount.id, entry.path);
      a.download = entry.name;
      document.body.append(a);
      a.click();
      a.remove();
    } });
  }
  if (writable) {
    items.push({ separator: true, label: "" });
    items.push({ label: "Ganti nama", icon: "pencil", onClick: () => {
      renameDialog(asNode(entry), () => void ctx.refresh(),
        async (_id, name) => {
          const parent = entry.path.includes("/")
            ? entry.path.slice(0, entry.path.lastIndexOf("/") + 1) : "";
          await api.mountRename(mount.id, entry.path, parent + name);
        });
    } });
    items.push({ label: "Hapus", icon: "trash", danger: true, onClick: () => {
      confirmDialog(
        entry.isDir ? "Hapus folder ini?" : "Hapus file ini?",
        entry.isDir
          ? `"${entry.name}" dan seluruh isinya di external storage ` +
            "dihapus permanen dari folder aslinya."
          : `"${entry.name}" dihapus permanen dari folder aslinya ` +
            "di external storage.",
        "Hapus permanen", async () => {
          try {
            await api.mountDeleteEntry(mount.id, entry.path, entry.isDir);
            toast(`"${entry.name}" dihapus.`);
            await ctx.refresh();
          } catch (e) { toast((e as Error).message, true); }
        }, true);
    } });
  }
  return items;
}

export function newMountFolder(ctx: MountContext): void {
  const mount = ctx.state.mount!;
  const dir = ctx.state.mountPath;
  newFolderDialog(dir, () => void ctx.refresh(), {
    create: async (_parent, name) => {
      await api.mountMkdir(mount.id, dir ? `${dir}/${name}` : name);
    },
  });
}

export function pickMountUpload(ctx: MountContext): void {
  const input = el("input");
  input.type = "file";
  input.multiple = true;
  input.style.display = "none";
  document.body.append(input);
  input.onchange = () => {
    const files = [...(input.files ?? [])];
    input.remove();
    uploadMountFiles(ctx, files);
  };
  input.click();
}

export function uploadMountFiles(ctx: MountContext, files: File[]): void {
  const mount = ctx.state.mount!;
  const dir = ctx.state.mountPath;
  void enqueueUploads("", files, () => void ctx.refresh(),
    (file) => mountUploadUrl(mount.id, dir, file.name), true);
}
