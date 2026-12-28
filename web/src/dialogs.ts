import { api, type DriveNode } from "./api";
import { folderIcon, icon } from "./icons";
import { dialogActions, el, esc, openDialog, textField, toast } from "./ui";

function errorLine(dialog: HTMLElement): HTMLElement {
  const line = el("div", "error-text");
  line.setAttribute("role", "alert");
  dialog.append(line);
  return line;
}

export function initials(name: string): string {
  return name.split(/\s+/).slice(0, 2)
    .map((w) => w[0]?.toUpperCase() ?? "").join("") || "?";
}

export interface NameDialogOptions {
  create?: (parentId: string, name: string) => Promise<unknown>;
}

export function newFolderDialog(
  parentId: string, onDone: () => void, options: NameDialogOptions = {},
): void {
  const { root, close } = openDialog("Folder baru");
  const input = textField(root, "Nama folder", "Folder tanpa judul");
  const err = errorLine(root);
  const create = options.create ?? ((p: string, n: string) => api.createFolder(p, n));
  const confirm = dialogActions(root, "Batal", "Buat", async () => {
    if (confirm.disabled) return;
    confirm.disabled = true;
    try {
      await create(parentId, input.value.trim());
      close();
      toast("Folder dibuat.");
      onDone();
    } catch (e) {
      err.textContent = (e as Error).message;
      confirm.disabled = false;
    }
  }, close);
  input.select();
  input.onkeydown = (e) => { if (e.key === "Enter") confirm.click(); };
}

export function renameDialog(
  node: DriveNode, onDone: () => void,
  patch: (id: string, name: string) => Promise<unknown> =
    (id, name) => api.patchNode(id, { name }),
): void {
  const { root, close } = openDialog("Ganti nama");
  const input = textField(root, "Nama baru", node.name);
  const err = errorLine(root);
  const confirm = dialogActions(root, "Batal", "Simpan", async () => {
    if (confirm.disabled) return;
    confirm.disabled = true;
    try {
      await patch(node.id, input.value.trim());
      close();
      toast("Nama diganti.");
      onDone();
    } catch (e) {
      err.textContent = (e as Error).message;
      confirm.disabled = false;
    }
  }, close);
  const dot = node.name.lastIndexOf(".");
  input.focus();
  input.setSelectionRange(0, node.kind === "file" && dot > 0 ? dot : node.name.length);
  input.onkeydown = (e) => { if (e.key === "Enter") confirm.click(); };
}

export function confirmDialog(
  title: string, message: string, confirmLabel: string,
  onConfirm: () => void, danger = false,
): void {
  const { root, close } = openDialog(title);
  root.append(el("p", "dialog-message", esc(message)));
  const confirm = dialogActions(root, "Batal", confirmLabel, () => {
    close();
    onConfirm();
  }, close);
  if (danger) confirm.classList.add("danger");
  confirm.focus();
}

export function confirmTrash(names: string[], onConfirm: () => void): void {
  const what = names.length === 1
    ? `"${names[0]}"`
    : `${names.length} item terpilih`;
  confirmDialog(
    "Pindah ke sampah?",
    `${what} akan dipindah ke sampah. Item di sampah bisa dipulihkan ` +
    "selama 30 hari, lalu dihapus permanen otomatis.",
    "Pindah ke sampah", onConfirm, true);
}

export interface MoveOptions {

  listFolders?: (parentId: string) => Promise<DriveNode[]>;
  rootLabel?: string;
  rootId?: string;
  createFolder?: (parentId: string, name: string) => Promise<DriveNode>;
  patch?: (id: string, parentId: string) => Promise<unknown>;
}

export function moveDialog(
  node: DriveNode, onDone: () => void, options: MoveOptions = {},
): void {
  const { root, close } = openDialog(`Pindah "${node.name}"`, true);
  const tree = el("div", "move-tree");
  root.append(tree);
  const err = errorLine(root);
  let selectedId = options.rootId ?? "";
  let selectedRow: HTMLElement | null = null;
  let currentParent = options.rootId ?? "";

  const listFolders = options.listFolders ?? (async (parentId: string) => {
    const { nodes } = await api.list("my", parentId || undefined);
    return nodes.filter((n) => n.kind === "folder");
  });
  const patch = options.patch ??
    ((id: string, parentId: string) => api.patchNode(id, { parentId }));

  const select = (id: string, row: HTMLElement) => {
    selectedId = id;
    currentParent = id;
    selectedRow?.classList.remove("selected");
    selectedRow = row;
    row.classList.add("selected");
  };

  const renderLevel = async (
    container: HTMLElement, parentId: string, depth: number,
  ): Promise<void> => {
    const folders = await listFolders(parentId);
    for (const child of folders.filter((n) => n.id !== node.id)) {
      const wrap = el("div");
      const row = el("button", "move-row");
      row.style.paddingLeft = `${10 + depth * 18}px`;
      const chev = el("span", "chev", icon("chevronRight", 18));
      chev.title = "Buka subfolder";
      row.append(chev, el("span", "", folderIcon(22)),
        el("span", "move-name", esc(child.name)));
      const kids = el("div", "move-children");
      kids.style.display = "none";
      let loaded = false;
      const toggle = async () => {
        if (!loaded) {
          loaded = true;
          await renderLevel(kids, child.id, depth + 1);
        }
        const open = kids.style.display !== "none";
        kids.style.display = open ? "none" : "block";
        chev.innerHTML = icon(open ? "chevronRight" : "chevronDown", 18);
      };
      chev.onclick = (e) => { e.stopPropagation(); void toggle(); };
      row.onclick = () => select(child.id, row);
      row.ondblclick = () => { select(child.id, row); void toggle(); };
      wrap.append(row, kids);
      container.append(wrap);
    }
  };

  const rootRow = el("button", "move-row",
    `<span class="chev"></span><span>${folderIcon(22)}</span>` +
    `<span class="move-name">${esc(options.rootLabel ?? "Drive saya")}</span>`);
  rootRow.onclick = () => select(options.rootId ?? "", rootRow);
  tree.append(rootRow);
  select(options.rootId ?? "", rootRow);
  renderLevel(tree, options.rootId ?? "", 0)
    .catch((e) => { err.textContent = (e as Error).message; });

  const newFolderBtn = el("button", "btn text move-new",
    `${icon("folderPlus", 18)}<span>Folder baru di sini</span>`);
  newFolderBtn.onclick = () => {
    const create = options.createFolder ?? (async (parentId: string, name: string) => {
      let target = parentId;
      if (!target) {
        const { folder } = await api.list("my");
        target = folder?.id ?? "";
      }
      const { node: made } = await api.createFolder(target, name);
      return made;
    });
    newFolderDialog(currentParent, () => {

      tree.innerHTML = "";
      tree.append(rootRow);
      select(options.rootId ?? "", rootRow);
      renderLevel(tree, options.rootId ?? "", 0)
        .catch((e) => { err.textContent = (e as Error).message; });
    }, { create: async (p, n) => { await create(p, n); } });
  };
  root.append(newFolderBtn);

  const confirm = dialogActions(root, "Batal", "Pindah", async () => {
    if (confirm.disabled) return;
    confirm.disabled = true;
    try {
      let targetId = selectedId;
      if (!targetId && !options.rootId) {
        const { folder } = await api.list("my");
        targetId = folder?.id ?? "";
      }
      await patch(node.id, targetId);
      close();
      toast("Item dipindah.");
      onDone();
    } catch (e) {
      err.textContent = (e as Error).message;
      confirm.disabled = false;
    }
  }, close);
}

export function changePasswordDialog(): void {
  const { root, close } = openDialog("Ganti password");
  root.append(el("p", "dialog-message",
    "Password baru berlaku untuk login berikutnya. " +
    "Bila sesi lain dicurigai, pakai menu Keluar semua perangkat."));
  const current = textField(root, "Password saat ini", "", "password");
  current.autocomplete = "current-password";
  const next = textField(root, "Password baru (min. 8 karakter)", "", "password");
  next.autocomplete = "new-password";
  const again = textField(root, "Ulangi password baru", "", "password");
  again.autocomplete = "new-password";
  const err = errorLine(root);
  const confirm = dialogActions(root, "Batal", "Ganti password", async () => {
    if (next.value.length < 8) { err.textContent = "Password baru minimal 8 karakter."; return; }
    if (next.value !== again.value) { err.textContent = "Ulangi password baru tidak sama."; return; }
    confirm.disabled = true;
    try {
      await api.changePassword(current.value, next.value);
      close();
      toast("Password diganti.");
    } catch (e) {
      err.textContent = (e as Error).message;
      confirm.disabled = false;
    }
  }, close);
  current.focus();
}
