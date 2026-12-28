import { canEditNode } from "./api";
import { renameDialog } from "./dialogs";
import {
  clearSelection, confirmPermanent, openNode, selectedNodes, trashNodes,
  type FilesContext,
} from "./filesView";
import { visibleNodes } from "./state";
import { closeMenu, el, menuOpen, runLastUndo, toast } from "./ui";

export interface InteractionOptions {
  ctx: FilesContext;
  searchInput: HTMLInputElement;
  canWriteHere: () => boolean;
  uploadFiles: (files: File[]) => void;
  paintFiles: () => void;
  closeDetail: () => void;
  detailOpen: () => boolean;
}

export function wireShortcuts(options: InteractionOptions): void {
  const { ctx } = options;
  const { state } = ctx;
  document.addEventListener("keydown", (e) => {
    const target = e.target as HTMLElement;
    const typing = target instanceof HTMLInputElement ||
      target instanceof HTMLTextAreaElement ||
      target instanceof HTMLSelectElement || target.isContentEditable;
    if (document.querySelector(".dialog-scrim, .preview-scrim")) return;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z" && !typing) {
      if (runLastUndo()) e.preventDefault();
      return;
    }
    if (typing) return;
    if (state.view === "mount" || state.view === "admin") return;
    if (e.key === "/") {
      e.preventDefault();
      options.searchInput.focus();
      options.searchInput.select();
      return;
    }
    if (e.key === "Escape") {
      if (menuOpen()) { closeMenu(); return; }
      if (options.detailOpen()) { options.closeDetail(); return; }
      clearSelection(ctx);
      return;
    }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "a") {
      e.preventDefault();
      state.selectedIds = new Set(visibleNodes(state).map((n) => n.id));
      options.paintFiles();
      return;
    }
    const chosen = selectedNodes(ctx);
    if (!chosen.length) return;
    if (e.key === "F2" && chosen.length === 1 && canEditNode(chosen[0]!)) {
      e.preventDefault();
      renameDialog(chosen[0]!, () => void ctx.refresh());
    } else if (e.key === "Delete" || e.key === "Backspace") {
      e.preventDefault();
      if (state.view === "trash") confirmPermanent(ctx, chosen);
      else trashNodes(ctx, chosen.filter((n) => canEditNode(n)));
    } else if (e.key === "Enter" && chosen.length === 1) {
      e.preventDefault();
      openNode(chosen[0]!, ctx);
    }
  });
}

export function wireDragDrop(options: InteractionOptions): void {
  const { ctx } = options;
  const overlay = el("div", "drop-overlay",
    `<div class="drop-box">Letakkan file untuk unggah ke folder ini</div>`);
  document.body.append(overlay);
  let dragDepth = 0;
  addEventListener("dragenter", (e) => {
    e.preventDefault();
    dragDepth++;
    overlay.classList.add("show");
  });
  addEventListener("dragleave", () => {
    dragDepth = Math.max(0, dragDepth - 1);
    if (!dragDepth) overlay.classList.remove("show");
  });
  addEventListener("dragover", (e) => e.preventDefault());
  addEventListener("drop", (e) => {
    e.preventDefault();
    dragDepth = 0;
    overlay.classList.remove("show");
    const files = [...(e.dataTransfer?.files ?? [])];
    if (!files.length) return;
    if (!options.canWriteHere()) {
      toast("Folder ini hanya bisa dibaca.", true);
      return;
    }
    options.uploadFiles(files);
  });
}
