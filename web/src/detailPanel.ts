import {
  api, canShareNode, contentUrl, fullDate, humanBytes, roleLabels, thumbUrl,
  type DriveNode,
} from "./api";
import { commentsSection } from "./comments";
import { initials } from "./dialogs";
import { fileIcon, folderIcon, icon } from "./icons";
import { shareDialog } from "./shareDialog";
import { el, esc } from "./ui";

export interface DetailOptions {
  locationLabel: string;
  onClose: () => void;
  onChanged: () => void;
}

export function renderDetailPanel(
  panel: HTMLElement, node: DriveNode, options: DetailOptions,
): void {
  panel.innerHTML = "";
  panel.classList.add("open");
  const head = el("div", "detail-head");
  head.append(
    el("span", "", node.kind === "folder"
      ? folderIcon(24) : fileIcon(node.name, node.mime, 24)),
    el("span", "detail-name", esc(node.name)),
  );
  const closeBtn = el("button", "icon-btn", icon("x", 20));
  closeBtn.title = "Tutup detail";
  closeBtn.onclick = options.onClose;
  head.append(closeBtn);
  panel.append(head);

  const thumb = el("div", "detail-thumb");
  if (node.kind === "folder") {
    thumb.innerHTML = folderIcon(84);
  } else if ((node.mime ?? "").startsWith("image/")) {
    const img = el("img");
    img.alt = "";
    img.onerror = () => {
      if (img.dataset.fallback) {
        thumb.innerHTML = fileIcon(node.name, node.mime, 84);
        return;
      }
      img.dataset.fallback = "1";
      img.src = contentUrl(node.id);
    };
    img.src = thumbUrl(node.id);
    thumb.append(img);
  } else {
    thumb.innerHTML = fileIcon(node.name, node.mime, 84);
  }
  panel.append(thumb);

  const rows: [string, string][] = [
    ["Tipe", node.kind === "folder" ? "Folder" : (node.mime || "File")],
    ["Ukuran", node.kind === "file" ? humanBytes(node.size) : "Folder"],
    ["Pemilik", node.ownerName],
    ["Peran kamu", roleLabels[node.role]],
    ["Lokasi", options.locationLabel],
    ["Diubah", fullDate(node.updatedAt)],
    ["Dibuat", fullDate(node.createdAt)],
  ];
  if (node.trashedAt) rows.push(["Di sampah sejak", fullDate(node.trashedAt)]);
  const table = el("dl", "detail-rows");
  for (const [key, value] of rows) {
    table.append(el("dt", "", esc(key)), el("dd", "", esc(value)));
  }
  panel.append(el("div", "section-title", "Detail"), table);

  const access = el("div", "detail-access");
  access.append(el("div", "section-title", "Siapa yang punya akses"));
  const accessList = el("div");
  accessList.append(el("p", "muted", "Memuat akses..."));
  access.append(accessList);
  if (canShareNode(node)) {
    const shareBtn = el("button", "btn text",
      `${icon("share", 18)}<span>Kelola akses</span>`);
    shareBtn.onclick = () => shareDialog(node, () => {
      options.onChanged();
      renderDetailPanel(panel, node, options);
    });
    access.append(shareBtn);
  }
  panel.append(access);

  if (canShareNode(node) || node.role === "owner") {
    void api.listShares(node.id).then((bundle) => {
      accessList.innerHTML = "";
      accessList.append(personRow(node.ownerName, "Pemilik"));
      for (const share of bundle.shares) {
        accessList.append(personRow(share.displayName,
          `@${share.username} · ${roleLabels[share.role]}`));
      }
      if (bundle.links.length) {
        accessList.append(personRow("Siapa pun yang punya link",
          `${bundle.links.length} link aktif`));
      }
      if (!bundle.shares.length && !bundle.links.length) {
        accessList.append(el("p", "muted", "Belum dibagikan ke siapa pun."));
      }
    }).catch(() => {
      accessList.innerHTML = "";
      accessList.append(personRow(node.ownerName, "Pemilik"));
    });
  } else {
    accessList.innerHTML = "";
    accessList.append(personRow(node.ownerName, "Pemilik"));
    accessList.append(el("p", "muted",
      `Kamu punya akses ${roleLabels[node.role].toLowerCase()}.`));
  }

  const comments = el("div", "detail-comments");
  comments.append(el("div", "section-title", "Komentar"));
  comments.append(commentsSection({
    load: async () => (await api.listComments(node.id)).comments,
    canComment: node.canComment,
    post: async (body) => (await api.createComment(node.id, body)).comment,
  }));
  panel.append(comments);
}

function personRow(name: string, sub: string): HTMLElement {
  return el("div", "share-row",
    `<div class="mini-avatar">${esc(initials(name))}</div>
     <div class="who"><div class="nm">${esc(name)}</div>
     <div class="un">${esc(sub)}</div></div>`);
}

export function closeDetailPanel(panel: HTMLElement): void {
  panel.classList.remove("open");
  panel.innerHTML = "";
}
