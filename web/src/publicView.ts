import {
  ApiError, humanBytes, humanDate, publicApi, roleLabels,
  type DriveNode, type PublicInfo,
} from "./api";
import { commentsSection } from "./comments";
import {
  confirmTrash, moveDialog, newFolderDialog, renameDialog,
} from "./dialogs";
import { fileIcon, folderIcon, icon, logoMark } from "./icons";
import { openPreview } from "./preview";
import { el, esc, showMenu, toast, type MenuItem } from "./ui";
import { enqueueUploads } from "./upload";

export async function renderPublic(root: HTMLElement, token: string): Promise<void> {
  const pub = publicApi(token);
  root.innerHTML = "";
  const shell = el("div", "public-shell");
  const topbar = el("header", "public-topbar");
  topbar.append(el("div", "logo public-logo",
    `${logoMark(34)}<span class="logo-text"><b>DGXO</b> Drive</span>`));
  const roleBadge = el("span", "public-role");
  const themeBtn = el("button", "icon-btn");
  const paintTheme = () => {
    themeBtn.innerHTML = icon(
      document.documentElement.dataset.theme === "dark" ? "sun" : "moon");
    themeBtn.title = "Ganti tema";
  };
  paintTheme();
  themeBtn.onclick = () => {
    const dark = document.documentElement.dataset.theme !== "dark";
    document.documentElement.dataset.theme = dark ? "dark" : "";
    localStorage.setItem("drive-theme", dark ? "dark" : "light");
    paintTheme();
  };
  topbar.append(roleBadge, themeBtn);
  const main = el("main", "public-main");
  shell.append(topbar, main);
  root.append(shell);

  let info: PublicInfo;
  try {
    info = await pub.root();
  } catch (e) {
    const missing = e instanceof ApiError && e.status === 404;
    main.append(el("div", "empty public-missing",
      `<div style="color:var(--faint)">${icon("link", 80)}</div>
       <h2>${missing ? "Tautan tidak ditemukan." : "Tautan tidak bisa dibuka."}</h2>
       <p>${missing
         ? "Link ini salah, sudah dicabut, atau sudah kedaluwarsa. Minta link baru ke pemiliknya."
         : esc((e as Error).message)}</p>`));
    return;
  }

  roleBadge.textContent = roleLabels[info.role];
  let currentFolder: DriveNode = info.node;
  let children: DriveNode[] = info.nodes;
  let crumbs = info.breadcrumb;
  let detailNode: DriveNode | null = null;

  const fileInput = el("input");
  fileInput.type = "file";
  fileInput.multiple = true;
  fileInput.style.display = "none";
  document.body.append(fileInput);
  fileInput.onchange = () => {
    const files = [...(fileInput.files ?? [])];
    fileInput.value = "";
    void enqueueUploads(currentFolder.id, files, () => void reload(),
      (file) => pub.uploadUrl(currentFolder.id, file.name));
  };

  async function reload(folderId = currentFolder.id): Promise<void> {
    try {
      const fresh = folderId === info.node.id && info.node.kind === "file"
        ? await pub.root()
        : await pub.list(folderId);
      info = fresh;
      currentFolder = fresh.node;
      children = fresh.nodes;
      crumbs = fresh.breadcrumb;
      render();
    } catch (e) {
      toast((e as Error).message, true);
    }
  }

  function openChild(node: DriveNode): void {
    if (node.kind === "folder") {
      void reload(node.id);
      return;
    }
    openPreview(children, node, {
      canDownload: () => info.canDownload,
      contentUrlFor: (n) => pub.contentUrl(n.id),
      downloadUrlFor: (n) => pub.downloadUrl(n.id),
      onTrash: info.canEdit && node.id !== info.node.id
        ? (n, close) => trashChild(n, close)
        : undefined,
    });
  }

  function trashChild(node: DriveNode, onConfirmed?: () => void): void {
    confirmTrash([node.name], async () => {
      onConfirmed?.();
      try {
        await pub.trashNode(node.id);
        toast(`"${node.name}" dipindah ke sampah.`);
        if (detailNode?.id === node.id) detailNode = null;
        await reload();
      } catch (e) {
        toast((e as Error).message, true);
      }
    });
  }

  function childMenu(node: DriveNode): MenuItem[] {
    const items: MenuItem[] = [
      { label: node.kind === "folder" ? "Buka" : "Pratinjau", icon: "eye",
        onClick: () => openChild(node) },
    ];
    if (node.kind === "file" && info.canDownload) {
      items.push({ label: "Unduh", icon: "download",
        onClick: () => { location.href = pub.downloadUrl(node.id); } });
    }
    items.push({ label: "Info dan komentar", icon: "info",
      onClick: () => { detailNode = node; render(); } });
    if (info.canEdit && node.id !== info.node.id) {
      items.push({ separator: true, label: "" });
      items.push({ label: "Ganti nama", icon: "pencil",
        onClick: () => renameDialog(node, () => void reload(),
          (id, name) => pub.patchNode(id, { name })) });
      items.push({ label: "Pindah", icon: "move",
        onClick: () => moveDialog(node, () => void reload(), {
          rootId: info.node.kind === "folder" ? info.node.id : currentFolder.id,
          rootLabel: info.node.name,
          listFolders: async (parentId) => {
            const listed = await pub.list(parentId);
            return listed.nodes.filter((n) => n.kind === "folder");
          },
          createFolder: async (parentId, name) =>
            (await pub.createFolder(parentId, name)).node,
          patch: (id, parentId) => pub.patchNode(id, { parentId }),
        }) });
      items.push({ label: "Pindah ke sampah", icon: "trash", danger: true,
        onClick: () => trashChild(node) });
    }
    return items;
  }

  function render(): void {
    main.innerHTML = "";
    const head = el("div", "public-head");
    const crumbNav = el("nav", "crumbs public-crumbs");
    crumbs.forEach((crumb, i) => {
      if (i > 0) crumbNav.append(el("span", "crumb-sep", icon("chevronRight", 18)));
      const btn = el("button",
        "crumb" + (i === crumbs.length - 1 ? " current" : ""), esc(crumb.name));
      btn.onclick = () => void reload(crumb.id);
      crumbNav.append(btn);
    });
    if (!crumbs.length) {
      crumbNav.append(el("span", "crumb current", esc(info.node.name)));
    }
    head.append(crumbNav);

    const actions = el("div", "public-actions");
    if (info.canEdit && currentFolder.kind === "folder") {
      const newFolder = el("button", "btn text",
        `${icon("folderPlus", 18)}<span>Folder baru</span>`);
      newFolder.onclick = () => newFolderDialog(currentFolder.id,
        () => void reload(),
        { create: (p, n) => pub.createFolder(p, n) });
      const upload = el("button", "btn filled",
        `${icon("upload", 18)}<span>Unggah file</span>`);
      upload.onclick = () => fileInput.click();
      actions.append(newFolder, upload);
    }
    if (info.node.kind === "file" && info.canDownload) {
      const dl = el("button", "btn filled",
        `${icon("download", 18)}<span>Unduh</span>`);
      dl.onclick = () => { location.href = pub.downloadUrl(info.node.id); };
      actions.append(dl);
    }
    head.append(actions);
    main.append(head);

    if (info.expiresAt) {
      main.append(el("p", "public-note",
        `Link ini kedaluwarsa ${esc(humanDate(info.expiresAt))}.`));
    }
    if (!info.canDownload && info.role !== "editor") {
      main.append(el("p", "public-note",
        "Pemilik membatasi unduhan untuk link ini."));
    }

    const layout = el("div", "public-layout");
    const listBox = el("section", "public-list");
    if (info.node.kind === "file" && currentFolder.id === info.node.id) {
      listBox.append(fileCard(info.node, true));
    } else if (!children.length) {
      listBox.append(el("div", "empty",
        `<div style="color:var(--faint)">${icon("folderPlus", 72)}</div>
         <h2>Folder ini kosong</h2>
         <p>${info.canEdit ? "Unggah file atau buat folder baru." : "Belum ada isi yang dibagikan."}</p>`));
    } else {
      const table = el("table", "list");
      table.innerHTML = `<thead><tr><th>Nama</th><th>Terakhir diubah</th>
        <th class="col-size">Ukuran</th><th></th></tr></thead>`;
      const tbody = el("tbody");
      const ordered = [...children].sort((a, b) =>
        a.kind === b.kind
          ? a.name.localeCompare(b.name, "id", { sensitivity: "base" })
          : a.kind === "folder" ? -1 : 1);
      for (const node of ordered) tbody.append(childRow(node));
      table.append(tbody);
      listBox.append(table);
    }
    layout.append(listBox);
    if (detailNode) layout.append(detailBox(detailNode));
    main.append(layout);
  }

  function fileCard(node: DriveNode, isRoot: boolean): HTMLElement {
    const card = el("div", "public-file-card");
    const thumb = el("div", "card-thumb public-thumb");
    if ((node.mime ?? "").startsWith("image/")) {
      const img = el("img");
      img.alt = "";
      img.onerror = () => {
        if (img.dataset.fallback) {
          thumb.innerHTML = fileIcon(node.name, node.mime, 84);
          return;
        }
        img.dataset.fallback = "1";
        img.src = pub.contentUrl(node.id);
      };
      img.src = pub.thumbUrl(node.id);
      thumb.append(img);
    } else {
      thumb.innerHTML = node.kind === "folder"
        ? folderIcon(84) : fileIcon(node.name, node.mime, 84);
    }
    card.append(thumb, el("h2", "", esc(node.name)),
      el("p", "muted",
        `${node.kind === "file" ? `${humanBytes(node.size)} · ` : ""}` +
        `diubah ${humanDate(node.updatedAt)} · pemilik ${esc(node.ownerName)}`));
    const row = el("div", "public-actions");
    if (node.kind === "file") {
      const preview = el("button", "btn filled",
        `${icon("eye", 18)}<span>Pratinjau</span>`);
      preview.onclick = () => openChild(node);
      row.append(preview);
    }
    const infoBtn = el("button", "btn text",
      `${icon("comment", 18)}<span>Komentar</span>`);
    infoBtn.onclick = () => { detailNode = node; render(); };
    row.append(infoBtn);
    if (isRoot && info.canEdit && node.id !== info.node.id) {
      const trash = el("button", "btn text danger-text",
        `${icon("trash", 18)}<span>Sampah</span>`);
      trash.onclick = () => trashChild(node);
      row.append(trash);
    }
    card.append(row);
    return card;
  }

  function childRow(node: DriveNode): HTMLElement {
    const tr = el("tr", "row");
    const nameCell = el("td", "name-cell");
    const wrap = el("div", "name-wrap");
    wrap.append(el("span", "", node.kind === "folder"
      ? folderIcon(24) : fileIcon(node.name, node.mime, 24)));
    wrap.append(el("span", "nm", esc(node.name)));
    nameCell.append(wrap);
    const kebab = el("button", "row-kebab", icon("dots", 20));
    kebab.title = "Tindakan lain";
    kebab.onclick = (e) => {
      e.stopPropagation();
      const r = kebab.getBoundingClientRect();
      showMenu(r.left - 220, r.bottom + 4, childMenu(node));
    };
    const actionCell = el("td");
    actionCell.append(kebab);
    tr.append(nameCell,
      el("td", "", esc(humanDate(node.updatedAt))),
      el("td", "col-size", node.kind === "file" ? humanBytes(node.size) : "-"),
      actionCell);
    tr.onclick = () => { detailNode = node; render(); };
    tr.ondblclick = () => openChild(node);
    tr.oncontextmenu = (e) => {
      e.preventDefault();
      showMenu(e.clientX, e.clientY, childMenu(node));
    };
    return tr;
  }

  function detailBox(node: DriveNode): HTMLElement {
    const box = el("aside", "public-detail");
    const head = el("div", "detail-head");
    head.append(el("span", "detail-name", esc(node.name)));
    const closeBtn = el("button", "icon-btn", icon("x", 20));
    closeBtn.title = "Tutup";
    closeBtn.onclick = () => { detailNode = null; render(); };
    head.append(closeBtn);
    box.append(head);
    box.append(el("p", "muted",
      `${node.kind === "folder" ? "Folder" : humanBytes(node.size)} · ` +
      `pemilik ${esc(node.ownerName)} · diubah ${humanDate(node.updatedAt)}`));
    box.append(el("div", "section-title", "Komentar"));
    box.append(commentsSection({
      load: async () => (await pub.listComments(node.id)).comments,
      canComment: info.canComment,
      guestNameField: true,
      post: async (body, guestName) =>
        (await pub.createComment(node.id, body, guestName)).comment,
    }));
    if (!info.canComment) {
      box.append(el("p", "muted", "Link ini hanya bisa melihat."));
    }
    return box;
  }

  if (info.canEdit) {
    const overlay = el("div", "drop-overlay",
      `<div class="drop-box">Letakkan file untuk unggah ke folder ini</div>`);
    document.body.append(overlay);
    let depth = 0;
    addEventListener("dragenter", (e) => {
      e.preventDefault(); depth++; overlay.classList.add("show");
    });
    addEventListener("dragleave", () => {
      depth = Math.max(0, depth - 1);
      if (!depth) overlay.classList.remove("show");
    });
    addEventListener("dragover", (e) => e.preventDefault());
    addEventListener("drop", (e) => {
      e.preventDefault();
      depth = 0;
      overlay.classList.remove("show");
      const files = [...(e.dataTransfer?.files ?? [])];
      if (!files.length || currentFolder.kind !== "folder") return;
      void enqueueUploads(currentFolder.id, files, () => void reload(),
        (file) => pub.uploadUrl(currentFolder.id, file.name));
    });
  }

  render();
}
