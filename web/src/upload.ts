import { uploadFile, uploadTo } from "./api";
import { fileIcon, icon } from "./icons";
import { el, esc } from "./ui";

interface Job {
  file: File;
  row: HTMLElement;
  bar: HTMLElement;
  status: HTMLElement;
}

let panel: HTMLElement | null = null;
let listEl: HTMLElement | null = null;
let headTitle: HTMLElement | null = null;
let active = 0;
let done = 0;
let failed = 0;
let closeTimer: ReturnType<typeof setTimeout> | null = null;
let generation = 0;

const AUTO_CLOSE_MS = 4000;

function cancelAutoClose(): void {
  if (closeTimer !== null) {
    clearTimeout(closeTimer);
    closeTimer = null;
  }
}

function closePanel(): void {
  cancelAutoClose();
  generation++;
  panel?.remove();
  panel = null;
  listEl = null;
  headTitle = null;
  active = done = failed = 0;
}

function scheduleAutoClose(): void {
  cancelAutoClose();
  if (!panel || active > 0 || failed > 0 || done === 0) return;
  const gen = generation;
  closeTimer = setTimeout(() => {
    closeTimer = null;
    if (gen === generation && active === 0 && failed === 0) closePanel();
  }, AUTO_CLOSE_MS);
}

function ensurePanel(): void {
  if (panel) return;
  panel = el("div", "upload-panel");
  const head = el("div", "upload-head");
  headTitle = el("span", "", "Mengunggah...");
  const closeBtn = el("button", "", icon("x", 20));
  closeBtn.onclick = () => closePanel();
  head.append(headTitle, closeBtn);
  listEl = el("div", "upload-list");
  panel.append(head, listEl);
  document.body.append(panel);
}

function refreshTitle(): void {
  if (!headTitle) return;
  if (active > 0) {
    headTitle.textContent = `Mengunggah ${active} file…`;
  } else if (failed > 0) {
    headTitle.textContent = `${done} selesai, ${failed} gagal`;
  } else {
    headTitle.textContent = `${done} upload selesai`;
  }
}

export async function enqueueUploads(
  parentId: string,
  files: File[],
  onDone: () => void,
  urlFor?: (file: File) => string,
  multipart = false,
): Promise<void> {
  if (!files.length) return;
  cancelAutoClose();
  ensurePanel();
  const gen = generation;
  const jobs: Job[] = files.map((file) => {
    const row = el("div", "upload-row");
    const nameRow = el("div", "u-name",
      `${fileIcon(file.name, file.type, 22)}<span>${esc(file.name)}</span>`);
    const barWrap = el("div", "upload-bar");
    const bar = el("div");
    bar.style.width = "0%";
    barWrap.append(bar);
    const status = el("div", "u-status", "Menunggu...");
    row.append(nameRow, barWrap, status);
    listEl?.prepend(row);
    return { file, row, bar, status };
  });
  active += jobs.length;
  refreshTitle();
  let landed = false;
  for (const job of jobs) {
    job.status.textContent = "Mengunggah...";
    try {
      const progress = (fraction: number) => {
        job.bar.style.width = `${Math.round(fraction * 100)}%`;
      };
      if (urlFor) await uploadTo(urlFor(job.file), job.file, progress, multipart);
      else await uploadFile(parentId, job.file, progress);
      job.bar.style.width = "100%";
      job.status.textContent = "Selesai";
      if (gen === generation) done++;
      landed = true;
    } catch (e) {
      job.row.classList.add("failed");
      job.status.textContent = (e as Error).message;
      if (gen === generation) failed++;
    }
    if (gen === generation) {
      active--;
      refreshTitle();
    }
  }
  if (landed) onDone();
  if (gen === generation) scheduleAutoClose();
}
