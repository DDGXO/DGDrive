import {
  api, canEditNode, canShareNode, contentUrl, downloadUrl, humanBytes, humanDate,
  thumbUrl, type DriveNode, type UserMount,
} from "./api";
import {
  confirmDialog, confirmTrash, moveDialog, renameDialog,
} from "./dialogs";
import { fileIcon, folderIcon, icon } from "./icons";
import { renderMountCards } from "./mountView";
import { openPreview } from "./preview";
import { copyKnownLink, shareDialog } from "./shareDialog";
import { visibleNodes, type AppState } from "./state";
import { el, esc, showMenu, toast, type MenuItem } from "./ui";

export interface FilesContext {
  state: AppState;
  refresh: () => Promise<void>;
  openFolder: (node: DriveNode) => void;
  onSelectionChange: () => void;
  openDetail: (node: DriveNode) => void;
  openMount: (mount: UserMount) => void;
}

export function selectedNodes(ctx: FilesContext): DriveNode[] {
  return visibleNodes(ctx.state).filter((n) => ctx.state.selectedIds.has(n.id));
}

export function clearSelection(ctx: FilesContext): void {
  ctx.state.selectedIds.clear();
  ctx.state.anchorId = "";
  paintSelection(ctx);
  ctx.onSelectionChange();
}

function paintSelection(ctx: FilesContext): void {
  document.querySelectorAll<HTMLElement>("[data-node-id]").forEach((nodeEl) => {
    nodeEl.classList.toggle("selected",
      ctx.state.selectedIds.has(nodeEl.dataset.nodeId ?? ""));
  });
  const bar = document.querySelector<HTMLElement>(".selection-bar");
  const fresh = selectionBar(ctx);
  if (bar && fresh) bar.replaceWith(fresh);
  else if (bar) bar.remove();
  else if (fresh) {
    document.querySelector(".files-scroll")?.prepend(fresh);
  }
}

function selectOnly(ctx: FilesContext, node: DriveNode): void {
  ctx.state.selectedIds = new Set([node.id]);
  ctx.state.anchorId = node.id;
  paintSelection(ctx);
  ctx.onSelectionChange();
}

function handleClick(
  ctx: FilesContext, node: DriveNode, e: MouseEvent, ordered: DriveNode[],
): void {
  const { state } = ctx;
  if (e.shiftKey && state.anchorId) {
    const from = ordered.findIndex((n) => n.id === state.anchorId);
    const to = ordered.findIndex((n) => n.id === node.id);
    if (from >= 0 && to >= 0) {
      const [lo, hi] = from < to ? [from, to] : [to, from];
      if (!(e.ctrlKey || e.metaKey)) state.selectedIds.clear();
      for (const n of ordered.slice(lo, hi + 1)) state.selectedIds.add(n.id);
    }
  } else if (e.ctrlKey || e.metaKey) {
    if (state.selectedIds.has(node.id)) state.selectedIds.delete(node.id);
    else state.selectedIds.add(node.id);
    state.anchorId = node.id;
  } else {
    state.selectedIds = new Set([node.id]);
    state.anchorId = node.id;
  }
  paintSelection(ctx);
  ctx.onSelectionChange();
}

export function renderFiles(container: HTMLElement, ctx: FilesContext): void {
  const { state } = ctx;
  container.innerHTML = "";
  const nodes = visibleNodes(state);
  const bar = selectionBar(ctx);
  if (bar) container.append(bar);
  if (state.view === "my") {
    renderMountCards(container, state.mounts, state.layout, ctx.openMount);
  }
  if (!nodes.length) {
    container.append(emptyState(state));
    return;
  }
  const folders = nodes.filter((n) => n.kind === "folder");
  const files = nodes.filter((n) => n.kind === "file");
  if (state.layout === "grid") {
    if (folders.length) {
      container.append(el("div", "section-title", "Folder"));
      container.append(gridOf(folders, ctx, nodes));
    }
    if (files.length) {
      container.append(el("div", "section-title", "File"));
      container.append(gridOf(files, ctx, nodes));
    }
  } else {
    container.append(listOf(nodes, ctx));
  }
}

function emptyState(state: AppState): HTMLElement {
  const messages: Record<string, [string, string]> = {
    my: ["Drive kamu masih kosong", "Seret file ke sini atau pakai tombol Baru untuk unggah."],
    folder: ["Folder ini kosong", "Seret file ke sini atau pakai tombol Baru untuk unggah."],
    shared: ["Belum ada yang dibagikan", "File dan folder yang dibagikan ke kamu akan muncul di sini."],
    recent: ["Belum ada file terbaru", "File yang baru kamu ubah akan muncul di sini."],
    trash: ["Sampah kosong", "Item yang kamu hapus singgah di sini dan dihapus permanen otomatis setelah 30 hari."],
    search: ["Tidak ditemukan", "Coba kata kunci atau filter tipe lain."],
  };
  const [title, sub] = messages[state.view] ?? messages.my!;
  return el("div", "empty",
    `<div style="color:var(--faint)">${icon("cloud", 96)}</div>
     <h2>${esc(title)}</h2><p>${esc(sub)}</p>`);
}

function selectionBar(ctx: FilesContext): HTMLElement | null {
  const nodes = selectedNodes(ctx);
  if (!nodes.length) return null;
  const { state } = ctx;
  const bar = el("div", "selection-bar");
  const clear = el("button", "icon-btn", icon("x", 20));
  clear.title = "Batalkan pilihan";
  clear.onclick = () => clearSelection(ctx);
  bar.append(clear, el("span", "selection-count", `${nodes.length} terpilih`));
  const act = (label: string, iconName: string, fn: () => void, danger = false) => {
    const btn = el("button", "selection-action" + (danger ? " danger" : ""),
      `${icon(iconName, 19)}<span>${esc(label)}</span>`);
    btn.onclick = fn;
    bar.append(btn);
  };
  const single = nodes.length === 1 ? nodes[0] : undefined;
  if (state.view === "trash") {
    act("Pulihkan", "restore", () => void restoreNodes(ctx, nodes));
    act("Hapus permanen", "trash", () => confirmPermanent(ctx, nodes), true);
  } else {
    if (single && canShareNode(single)) {
      act("Bagikan", "share", () => shareDialog(single, () => void ctx.refresh()));
    }
    const downloadable = nodes.filter((n) => n.kind === "file" && n.canDownload);
    if (downloadable.length) {
      act("Unduh", "download", () => downloadNodes(downloadable));
    }
    if (single && editable(ctx, single)) {
      act("Ganti nama", "pencil", () => renameDialog(single, () => void ctx.refresh()));
    }
    if (single && single.role === "owner") {
      act("Pindah", "move", () => moveDialog(single, () => void ctx.refresh()));
    }
    if (single) act("Info", "info", () => ctx.openDetail(single));
    const trashable = nodes.filter((n) => editable(ctx, n));
    if (trashable.length) {
      act("Sampah", "trash", () => trashNodes(ctx, trashable), true);
    }
  }
  return bar;
}

function editable(ctx: FilesContext, node: DriveNode): boolean {
  if (!canEditNode(node)) return false;
  if (ctx.state.view === "shared" && node.role !== "owner") return false;
  return true;
}

function downloadNodes(nodes: DriveNode[]): void {
  nodes.forEach((node, i) => {
    setTimeout(() => {
      const a = el("a");
      a.href = downloadUrl(node.id);
      a.download = node.name;
      document.body.append(a);
      a.click();
      a.remove();
    }, i * 350);
  });
  if (nodes.length > 1) toast(`Mengunduh ${nodes.length} file.`);
}

export function trashNodes(
  ctx: FilesContext, nodes: DriveNode[], onConfirmed?: () => void,
): void {
  confirmTrash(nodes.map((n) => n.name), async () => {
    onConfirmed?.();
    const done: DriveNode[] = [];
    for (const node of nodes) {
      try {
        await api.trashNode(node.id);
        done.push(node);
      } catch (e) {
        toast((e as Error).message, true);
      }
    }
    if (done.length) {
      const label = done.length === 1
        ? `"${done[0]!.name}" dipindah ke sampah.`
        : `${done.length} item dipindah ke sampah.`;
      toast(label, false, {
        label: "Urungkan",
        onClick: async () => {
          for (const node of done) {
            await api.restoreNode(node.id).catch((e) =>
              toast((e as Error).message, true));
          }
          toast("Item dipulihkan.");
          await ctx.refresh();
        },
      });
    }
    await ctx.refresh();
  });
}

export async function restoreNodes(ctx: FilesContext, nodes: DriveNode[]): Promise<void> {
  let ok = 0;
  for (const node of nodes) {
    try { await api.restoreNode(node.id); ok++; }
    catch (e) { toast((e as Error).message, true); }
  }
  if (ok) toast(ok === 1 ? "Item dipulihkan." : `${ok} item dipulihkan.`);
  await ctx.refresh();
}

export function confirmPermanent(ctx: FilesContext, nodes: DriveNode[]): void {
  const what = nodes.length === 1
    ? `"${nodes[0]!.name}"`
    : `${nodes.length} item terpilih`;
  confirmDialog("Hapus permanen?",
    `${what} akan hilang selamanya dan tidak bisa dipulihkan.`,
    "Hapus permanen", async () => {
      let ok = 0;
      for (const node of nodes) {
        try { await api.deletePermanent(node.id); ok++; }
        catch (e) { toast((e as Error).message, true); }
      }
      if (ok) toast("Dihapus permanen.");
      await ctx.refresh();
    }, true);
}

function gridOf(nodes: DriveNode[], ctx: FilesContext, ordered: DriveNode[]): HTMLElement {
  const grid = el("div", "grid");
  for (const node of nodes) grid.append(card(node, ctx, ordered));
  return grid;
}

function card(node: DriveNode, ctx: FilesContext, ordered: DriveNode[]): HTMLElement {
  const { state } = ctx;
  const cardEl = el("div", "card" + (state.selectedIds.has(node.id) ? " selected" : ""));
  cardEl.dataset.nodeId = node.id;
  const head = el("div", "card-head");
  head.append(el("span", "", node.kind === "folder"
    ? folderIcon(24) : fileIcon(node.name, node.mime, 24)));
  head.append(el("span", "card-name", esc(node.name)));
  if (node.shared) {
    const badge = el("span", "shared-badge", icon("users", 16));
    badge.title = "Dibagikan";
    head.append(badge);
  }
  const kebab = el("button", "card-kebab", icon("dots", 20));
  kebab.title = "Tindakan lain";
  kebab.onclick = (e) => {
    e.stopPropagation();
    if (!state.selectedIds.has(node.id)) selectOnly(ctx, node);
    const r = kebab.getBoundingClientRect();
    showMenu(r.left - 200, r.bottom + 4, menuItems(node, ctx));
  };
  head.append(kebab);
  const thumb = el("div", "card-thumb");
  if (node.kind === "folder") {
    thumb.innerHTML = folderIcon(72);
  } else if ((node.mime ?? "").startsWith("image/")) {
    const img = el("img");
    img.alt = "";
    img.loading = "lazy";
    img.onerror = () => {
      if (img.dataset.fallback) {
        thumb.innerHTML = fileIcon(node.name, node.mime, 72);
        return;
      }
      img.dataset.fallback = "1";
      img.src = contentUrl(node.id);
    };
    img.src = thumbUrl(node.id);
    thumb.append(img);
  } else {
    thumb.innerHTML = fileIcon(node.name, node.mime, 72);
  }
  const meta = el("div", "card-meta",
    `<span>${esc(humanDate(node.updatedAt))}</span>` +
    (node.kind === "file" ? `<span>·</span><span>${humanBytes(node.size)}</span>` : "") +
    (node.role !== "owner" ? `<span>·</span><span>${esc(node.ownerName)}</span>` : ""));
  cardEl.append(head, thumb, meta);
  wireItem(cardEl, node, ctx, ordered);
  return cardEl;
}

function listOf(nodes: DriveNode[], ctx: FilesContext): HTMLElement {
  const table = el("table", "list");
  table.innerHTML = `<thead><tr>
    <th>Nama</th><th class="col-owner">Pemilik</th>
    <th>Terakhir diubah</th><th class="col-size">Ukuran</th><th></th>
  </tr></thead>`;
  const tbody = el("tbody");
  for (const node of nodes) {
    const tr = el("tr", "row" + (ctx.state.selectedIds.has(node.id) ? " selected" : ""));
    tr.dataset.nodeId = node.id;
    const nameCell = el("td", "name-cell");
    const wrap = el("div", "name-wrap");
    wrap.append(el("span", "", node.kind === "folder"
      ? folderIcon(24) : fileIcon(node.name, node.mime, 24)));
    wrap.append(el("span", "nm", esc(node.name)));
    if (node.shared) {
      const badge = el("span", "shared-badge", icon("users", 16));
      badge.title = "Dibagikan";
      wrap.append(badge);
    }
    nameCell.append(wrap);
    const owner = el("td", "col-owner",
      esc(node.role === "owner" ? "saya" : node.ownerName));
    const modified = el("td", "", esc(humanDate(node.updatedAt)));
    const size = el("td", "col-size",
      node.kind === "file" ? humanBytes(node.size) : "-");
    const actionCell = el("td");
    const kebab = el("button", "row-kebab", icon("dots", 20));
    kebab.title = "Tindakan lain";
    kebab.onclick = (e) => {
      e.stopPropagation();
      if (!ctx.state.selectedIds.has(node.id)) selectOnly(ctx, node);
      const r = kebab.getBoundingClientRect();
      showMenu(r.left - 200, r.bottom + 4, menuItems(node, ctx));
    };
    actionCell.append(kebab);
    tr.append(nameCell, owner, modified, size, actionCell);
    wireItem(tr, node, ctx, nodes);
    tbody.append(tr);
  }
  table.append(tbody);
  return table;
}

function wireItem(
  element: HTMLElement, node: DriveNode, ctx: FilesContext, ordered: DriveNode[],
): void {
  element.onclick = (e) => handleClick(ctx, node, e, ordered);
  element.ondblclick = () => openNode(node, ctx);
  element.oncontextmenu = (e) => {
    e.preventDefault();
    if (!ctx.state.selectedIds.has(node.id)) selectOnly(ctx, node);
    showMenu(e.clientX, e.clientY, menuItems(node, ctx));
  };
  let lastTap = 0;
  element.addEventListener("touchend", () => {
    const now = Date.now();
    if (now - lastTap < 350) openNode(node, ctx);
    lastTap = now;
  });
}

export function openNode(node: DriveNode, ctx: FilesContext): void {
  if (node.kind === "folder") {
    ctx.openFolder(node);
    return;
  }
  openPreview(visibleNodes(ctx.state), node, {
    onShare: canShareNode(node)
      ? (n) => shareDialog(n, () => void ctx.refresh())
      : undefined,
    onTrash: editable(ctx, node)
      ? (n, close) => trashNodes(ctx, [n], close)
      : undefined,
  });
}

function menuItems(node: DriveNode, ctx: FilesContext): MenuItem[] {
  const { state } = ctx;
  const refresh = () => void ctx.refresh();
  const chosen = selectedNodes(ctx);
  const multi = chosen.length > 1 && chosen.some((n) => n.id === node.id);
  if (state.view === "trash") {
    const targets = multi ? chosen : [node];
    return [
      { label: "Pulihkan", icon: "restore",
        onClick: () => void restoreNodes(ctx, targets) },
      { label: "Info detail", icon: "info", onClick: () => ctx.openDetail(node) },
      { separator: true, label: "" },
      { label: "Hapus permanen", icon: "trash", danger: true,
        onClick: () => confirmPermanent(ctx, targets) },
    ];
  }
  const items: MenuItem[] = [
    { label: node.kind === "folder" ? "Buka" : "Pratinjau", icon: "eye",
      onClick: () => openNode(node, ctx) },
  ];
  if (node.kind === "file" && node.canDownload) {
    items.push({ label: "Unduh", icon: "download",
      onClick: () => downloadNodes(multi
        ? chosen.filter((n) => n.kind === "file" && n.canDownload)
        : [node]) });
  }
  if (canShareNode(node)) {
    items.push({ label: "Bagikan", icon: "share",
      onClick: () => shareDialog(node, refresh) });
    items.push({ label: "Salin link", icon: "link",
      onClick: () => void copyKnownLink(node, refresh) });
  }
  items.push({ label: "Info detail", icon: "info",
    onClick: () => ctx.openDetail(node) });
  if (editable(ctx, node)) {
    items.push({ separator: true, label: "" });
    items.push({ label: "Ganti nama", icon: "pencil",
      onClick: () => renameDialog(node, refresh) });
    if (node.role === "owner") {
      items.push({ label: "Pindah", icon: "move",
        onClick: () => moveDialog(node, refresh) });
    }
    const targets = multi ? chosen.filter((n) => editable(ctx, n)) : [node];
    items.push({ label: "Pindah ke sampah", icon: "trash", danger: true,
      onClick: () => trashNodes(ctx, targets) });
  }
  return items;
}
