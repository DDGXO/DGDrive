import { contentUrl, downloadUrl, type DriveNode } from "./api";
import { fileIcon, icon } from "./icons";
import { el } from "./ui";

export interface PreviewOptions {
  onShare?: (node: DriveNode) => void;

  onTrash?: (node: DriveNode, close: () => void) => void;
  canDownload?: (node: DriveNode) => boolean;
  contentUrlFor?: (node: DriveNode) => string;
  downloadUrlFor?: (node: DriveNode) => string;
}

export function openPreview(
  files: DriveNode[], start: DriveNode, options: PreviewOptions = {},
): void {
  const siblings = files.filter((n) => n.kind === "file");

  const list = siblings.some((n) => n.id === start.id) ? siblings : [start];
  let index = Math.max(0, list.findIndex((n) => n.id === start.id));
  const contentFor = options.contentUrlFor ?? ((n: DriveNode) => contentUrl(n.id));
  const downloadFor = options.downloadUrlFor ?? ((n: DriveNode) => downloadUrl(n.id));
  const canDownload = options.canDownload ?? ((n: DriveNode) => n.canDownload);

  const scrim = el("div", "preview-scrim");
  const head = el("div", "preview-head");
  const back = el("button", "icon-btn", icon("arrowLeft"));
  back.title = "Tutup pratinjau";
  const name = el("div", "p-name");
  const prevBtn = el("button", "icon-btn", icon("arrowLeft", 20));
  prevBtn.title = "File sebelumnya";
  const nextBtn = el("button", "icon-btn", icon("arrowRight", 20));
  nextBtn.title = "File berikutnya";
  const shareBtn = el("button", "icon-btn", icon("share"));
  shareBtn.title = "Bagikan";
  const trashBtn = el("button", "icon-btn", icon("trash"));
  trashBtn.title = "Pindah ke sampah";
  const dlBtn = el("button", "icon-btn", icon("download"));
  dlBtn.title = "Unduh";
  const closeBtn = el("button", "icon-btn", icon("x"));
  closeBtn.title = "Tutup";
  head.append(back, name, prevBtn, nextBtn);
  if (options.onShare) head.append(shareBtn);
  if (options.onTrash) head.append(trashBtn);
  head.append(dlBtn, closeBtn);
  const body = el("div", "preview-body");
  scrim.append(head, body);
  document.body.append(scrim);

  const close = () => {
    scrim.remove();
    document.removeEventListener("keydown", onKey);
  };
  back.onclick = close;
  closeBtn.onclick = close;
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Escape") close();
    if (e.key === "ArrowRight") step(1);
    if (e.key === "ArrowLeft") step(-1);
  };
  document.addEventListener("keydown", onKey);

  const step = (delta: number) => {
    const next = index + delta;
    if (next < 0 || next >= list.length) return;
    index = next;
    void render();
  };
  prevBtn.onclick = () => step(-1);
  nextBtn.onclick = () => step(1);

  const render = async () => {
    const node = list[index];
    if (!node) return;
    name.textContent = node.name;
    prevBtn.disabled = index <= 0;
    nextBtn.disabled = index >= list.length - 1;
    prevBtn.style.opacity = prevBtn.disabled ? "0.45" : "";
    nextBtn.style.opacity = nextBtn.disabled ? "0.45" : "";
    dlBtn.style.display = canDownload(node) ? "" : "none";
    dlBtn.onclick = () => { location.href = downloadFor(node); };
    shareBtn.onclick = () => options.onShare?.(node);
    trashBtn.onclick = () => options.onTrash?.(node, close);
    body.innerHTML = "";
    const mime = node.mime ?? "";
    if (mime.startsWith("image/") && mime !== "image/svg+xml") {
      const img = el("img");
      img.alt = node.name;
      img.onerror = () => {
        body.innerHTML = "";
        body.append(el("div", "preview-fallback",
          `${fileIcon(node.name, mime, 96)}
           <div>Gambar gagal dimuat.</div>`));
      };
      img.src = contentFor(node);
      body.append(img);
    } else if (mime === "application/pdf") {
      const frame = el("iframe");

      frame.setAttribute("sandbox", "allow-scripts");
      frame.referrerPolicy = "no-referrer";
      frame.src = contentFor(node);
      frame.title = node.name;
      body.append(frame);
    } else if (mime.startsWith("video/")) {
      const video = el("video");
      video.src = contentFor(node);
      video.controls = true;
      body.append(video);
    } else if (mime.startsWith("audio/")) {
      const audio = el("audio");
      audio.src = contentFor(node);
      audio.controls = true;
      body.append(audio);
    } else if (mime.startsWith("text/") || mime === "application/json") {
      const pre = el("pre", "", "Memuat...");
      body.append(pre);
      try {
        const resp = await fetch(contentFor(node), {
          headers: { Range: "bytes=0-262143" },
        });
        if (!resp.ok && resp.status !== 206) throw new Error(String(resp.status));
        const text = await resp.text();
        const truncated = node.size > 262_144 || text.length >= 262_144;
        pre.textContent = text.slice(0, 262_144) +
          (truncated ? "\n\n[Pratinjau dipotong pada 256 KiB pertama. Unduh untuk isi utuh.]" : "");
      } catch {
        pre.textContent = "Gagal memuat isi file.";
      }
    } else {
      const box = el("div", "preview-fallback",
        `${fileIcon(node.name, mime, 96)}
         <div>Tidak ada pratinjau untuk file ini.</div>`);
      if (canDownload(node)) {
        const btn = el("button", "btn filled", `${icon("download", 18)} Unduh`);
        btn.onclick = () => { location.href = downloadFor(node); };
        box.append(btn);
      }
      body.append(box);
    }
    if (list.length > 1) {
      const prev = el("button", "preview-nav prev", icon("chevronRight"));
      prev.style.transform = "translateY(-50%) rotate(180deg)";
      prev.title = "File sebelumnya";
      prev.onclick = () => step(-1);
      const next = el("button", "preview-nav next", icon("chevronRight"));
      next.title = "File berikutnya";
      next.onclick = () => step(1);
      body.append(prev, next);
    }
  };
  void render();
}

export function isPreviewable(node: DriveNode): boolean {
  return node.kind === "file";
}
