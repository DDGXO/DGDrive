import { api, humanBytes, type User } from "./api";
import { changePasswordDialog, confirmDialog, initials } from "./dialogs";
import { icon, logoMark } from "./icons";
import type { View } from "./state";
import { totpDialog } from "./totpView";
import { el, esc, showMenu } from "./ui";

export interface ShellParts {
  topbar: HTMLElement;
  sidebar: HTMLElement;
  scrim: HTMLElement;
  searchInput: HTMLInputElement;
  navButtons: Map<View, HTMLElement>;
  paintStorage: (user: User) => void;
}

export function buildShell(
  user: User,
  navigate: (view: View) => void,
  openNewMenu: (x: number, y: number) => void,
): ShellParts {
  const topbar = el("header", "topbar");
  const hamburger = el("button", "icon-btn hamburger", icon("menu"));
  hamburger.title = "Menu";
  const logo = el("button", "logo",
    `${logoMark(36)}<span class="logo-text"><b>DGXO</b> Drive</span>`);
  logo.onclick = () => navigate("my");
  const searchbox = el("div", "searchbox", icon("search"));
  const searchInput = el("input");
  searchInput.placeholder = "Telusuri di Drive";
  searchInput.setAttribute("aria-label", "Telusuri di Drive");
  searchbox.append(searchInput);
  const actions = el("div", "topbar-actions");
  const themeBtn = el("button", "icon-btn");
  const paintThemeBtn = () => {
    themeBtn.innerHTML = icon(
      document.documentElement.dataset.theme === "dark" ? "sun" : "moon");
    themeBtn.title = "Ganti tema";
  };
  paintThemeBtn();
  themeBtn.onclick = () => {
    const dark = document.documentElement.dataset.theme !== "dark";
    document.documentElement.dataset.theme = dark ? "dark" : "";
    localStorage.setItem("drive-theme", dark ? "dark" : "light");
    paintThemeBtn();
  };
  const avatar = el("button", "avatar", esc(initials(user.displayName)));
  avatar.title = `${user.displayName} (@${user.username})`;
  avatar.onclick = () => {
    const r = avatar.getBoundingClientRect();
    showMenu(r.right - 260, r.bottom + 8, [
      { header: `${user.displayName} · @${user.username}`, label: "" },
      ...(user.isAdmin
        ? [{ label: "Panel admin", icon: "settings",
             onClick: () => navigate("admin") }]
        : []),
      { label: "Keamanan 2FA", icon: "lock",
        onClick: () => totpDialog() },
      { label: "Ganti password", icon: "settings",
        onClick: () => changePasswordDialog() },
      { label: "Keluar semua perangkat", icon: "logout", onClick: () =>
          confirmDialog("Keluar semua perangkat?",
            "Semua sesi akun ini, termasuk perangkat ini, dicabut dan harus login lagi.",
            "Keluar semua", async () => {
              try { await api.logoutAll(); } catch {  }
              location.reload();
            }) },
      { label: "Keluar", icon: "logout", onClick: async () => {
          await api.logout().catch(() => undefined);
          location.reload();
        } },
    ]);
  };
  actions.append(themeBtn, avatar);
  topbar.append(hamburger, logo, searchbox, actions);

  const scrim = el("div", "scrim");
  const sidebar = el("aside", "sidebar");
  const newBtn = el("button", "new-btn", `${icon("plus", 24)}<span>Baru</span>`);
  newBtn.onclick = () => {
    const r = newBtn.getBoundingClientRect();
    openNewMenu(r.left, r.bottom + 6);
  };
  sidebar.append(newBtn);
  const navItems: { view: View; label: string; icon: string }[] = [
    { view: "my", label: "Drive saya", icon: "cloud" },
    { view: "shared", label: "Dibagikan ke saya", icon: "users" },
    { view: "recent", label: "Terbaru", icon: "clock" },
    { view: "trash", label: "Sampah", icon: "trash" },
    ...(user.isAdmin
      ? [{ view: "admin" as View, label: "Panel admin", icon: "settings" }]
      : []),
  ];
  const navButtons = new Map<View, HTMLElement>();
  for (const item of navItems) {
    const btn = el("button", "nav-item",
      `${icon(item.icon)}<span>${item.label}</span>`);
    btn.onclick = () => {
      sidebar.classList.remove("open");
      scrim.classList.remove("open");
      navigate(item.view);
    };
    navButtons.set(item.view, btn);
    sidebar.append(btn);
  }
  const storageBox = el("div", "storage-box");
  sidebar.append(storageBox);
  const paintStorage = (u: User) => {
    const pct = u.quotaBytes ? Math.min(100, (u.usedBytes / u.quotaBytes) * 100) : 0;
    storageBox.innerHTML = `
      <div class="label">${icon("cloud")}<span>Penyimpanan</span></div>
      <div class="meter${pct > 90 ? " full" : ""}"><div style="width:${pct}%"></div></div>
      <div class="storage-text">${humanBytes(u.usedBytes)} dari ${
        u.quotaBytes ? humanBytes(u.quotaBytes) : "tanpa batas"} terpakai</div>`;
  };
  paintStorage(user);
  hamburger.onclick = () => {
    sidebar.classList.add("open");
    scrim.classList.add("open");
  };
  scrim.onclick = () => {
    sidebar.classList.remove("open");
    scrim.classList.remove("open");
  };
  return { topbar, sidebar, scrim, searchInput, navButtons, paintStorage };
}
