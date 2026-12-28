import { icon } from "./icons";

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K, cls = "", html = "",
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (html) node.innerHTML = html;
  return node;
}

export function esc(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[c] ?? c));
}

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const area = el("textarea");
    area.value = text;
    area.style.position = "fixed";
    area.style.opacity = "0";
    document.body.append(area);
    area.select();
    let ok = false;
    try { ok = document.execCommand("copy"); } catch { ok = false; }
    area.remove();
    return ok;
  }
}

let toastWrap: HTMLElement | null = null;
let lastUndo: (() => void) | null = null;

export function runLastUndo(): boolean {
  if (!lastUndo) return false;
  const fn = lastUndo;
  lastUndo = null;
  fn();
  return true;
}

export interface ToastAction { label: string; onClick: () => void; }

export function toast(message: string, isError = false, action?: ToastAction): void {
  if (!toastWrap) {
    toastWrap = el("div", "toast-wrap");
    toastWrap.setAttribute("aria-live", "polite");
    document.body.append(toastWrap);
  }
  const t = el("div", "toast" + (isError ? " error" : ""));
  t.append(el("span", "toast-msg", esc(message)));
  let timer = 0;
  const dismiss = () => {
    clearTimeout(timer);
    t.remove();
    if (action && lastUndo === action.onClick) lastUndo = null;
  };
  if (action) {
    const btn = el("button", "toast-action", esc(action.label));
    btn.onclick = () => { dismiss(); action.onClick(); };
    t.append(btn);
    lastUndo = action.onClick;
  }
  const closeBtn = el("button", "toast-close", icon("x", 16));
  closeBtn.title = "Tutup";
  closeBtn.onclick = dismiss;
  t.append(closeBtn);
  toastWrap.append(t);
  timer = window.setTimeout(dismiss, action ? 9000 : isError ? 6000 : 3600);
}

export interface MenuItem {
  label: string;
  icon?: string;
  danger?: boolean;
  onClick?: () => void;
  separator?: boolean;
  header?: string;
}

let openMenuEl: HTMLElement | null = null;
export function closeMenu(): void {
  openMenuEl?.remove();
  openMenuEl = null;
}
export function menuOpen(): boolean { return openMenuEl !== null; }

export function showMenu(x: number, y: number, items: MenuItem[]): void {
  closeMenu();
  const menu = el("div", "menu");
  menu.setAttribute("role", "menu");
  const buttons: HTMLButtonElement[] = [];
  for (const item of items) {
    if (item.separator) { menu.append(el("div", "menu-sep")); continue; }
    if (item.header) { menu.append(el("div", "menu-head", esc(item.header))); continue; }
    const btn = el("button", "menu-item" + (item.danger ? " danger" : ""),
      `${item.icon ? icon(item.icon, 20) : ""}<span>${esc(item.label)}</span>`);
    btn.setAttribute("role", "menuitem");
    btn.onclick = () => { closeMenu(); item.onClick?.(); };
    buttons.push(btn);
    menu.append(btn);
  }
  document.body.append(menu);
  const rect = menu.getBoundingClientRect();
  menu.style.left = `${Math.max(8, Math.min(x, innerWidth - rect.width - 8))}px`;
  menu.style.top = `${Math.max(8, Math.min(y, innerHeight - rect.height - 8))}px`;
  openMenuEl = menu;
  const dismiss = (e: PointerEvent) => {
    if (!menu.contains(e.target as Node)) {
      closeMenu();
      document.removeEventListener("pointerdown", dismiss, true);
    }
  };
  setTimeout(() => document.addEventListener("pointerdown", dismiss, true), 0);
  menu.addEventListener("keydown", (e) => {
    const idx = buttons.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "Escape") { closeMenu(); }
    if (e.key === "ArrowDown") { e.preventDefault(); buttons[Math.min(idx + 1, buttons.length - 1)]?.focus(); }
    if (e.key === "ArrowUp") { e.preventDefault(); buttons[Math.max(idx - 1, 0)]?.focus(); }
  });
}

export interface DialogHandle { root: HTMLElement; close: () => void; }

export function openDialog(title: string, wide = false): DialogHandle {
  const scrim = el("div", "dialog-scrim");
  const dialog = el("div", "dialog" + (wide ? " wide" : ""));
  dialog.setAttribute("role", "dialog");
  dialog.setAttribute("aria-modal", "true");
  dialog.setAttribute("aria-label", title);
  dialog.append(el("h2", "", esc(title)));
  scrim.append(dialog);
  document.body.append(scrim);
  const close = () => {
    scrim.remove();
    document.removeEventListener("keydown", onKey);
  };
  const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") close(); };
  document.addEventListener("keydown", onKey);
  scrim.addEventListener("pointerdown", (e) => { if (e.target === scrim) close(); });
  return { root: dialog, close };
}

export function dialogActions(
  dialog: HTMLElement, cancelLabel: string, confirmLabel: string,
  onConfirm: () => void, onCancel?: () => void,
): HTMLButtonElement {
  const actions = el("div", "dialog-actions");
  const cancel = el("button", "btn text", esc(cancelLabel));
  const confirm = el("button", "btn filled", esc(confirmLabel));
  actions.append(cancel, confirm);
  dialog.append(actions);
  confirm.onclick = onConfirm;
  cancel.onclick = () => onCancel?.();
  return confirm;
}

let fieldSeq = 0;
export function textField(
  dialog: HTMLElement, label: string, value = "", type = "text", placeholder = "",
): HTMLInputElement {
  const field = el("div", "field");
  const id = `field-${++fieldSeq}`;
  const lab = el("label", "", esc(label));
  lab.htmlFor = id;
  field.append(lab);
  const input = el("input", "text-input");
  input.id = id;
  input.type = type;
  input.value = value;
  input.placeholder = placeholder;
  field.append(input);
  dialog.append(field);
  return input;
}
