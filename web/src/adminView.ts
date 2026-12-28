import {
  api, humanBytes, type AdminGroup, type User,
} from "./api";
import {
  renderAdminHealth, renderAdminMounts, renderAdminPolicy,
  adminSection, checkRow, failLine,
} from "./adminPanels";
import { changePasswordDialog, confirmDialog, initials } from "./dialogs";
import { icon } from "./icons";
import type { AdminTab } from "./state";
import { dialogActions, el, esc, openDialog, textField, toast } from "./ui";

const TABS: { id: AdminTab; label: string; icon: string }[] = [
  { id: "users", label: "Pengguna", icon: "users" },
  { id: "groups", label: "Grup", icon: "users" },
  { id: "mounts", label: "External storage", icon: "cloud" },
  { id: "health", label: "Cek kesehatan", icon: "check" },
  { id: "policy", label: "Kebijakan", icon: "settings" },
];

export function renderAdmin(
  container: HTMLElement, me: User, tab: AdminTab,
  onTab: (tab: AdminTab) => void,
): void {
  container.innerHTML = "";
  const wrap = el("div", "admin-wrap");
  const tabs = el("div", "admin-tabs");
  tabs.setAttribute("role", "tablist");
  for (const item of TABS) {
    const btn = el("button",
      "admin-tab" + (item.id === tab ? " active" : ""),
      `${icon(item.icon, 18)}<span>${esc(item.label)}</span>`);
    btn.setAttribute("role", "tab");
    btn.setAttribute("aria-selected", item.id === tab ? "true" : "false");
    btn.onclick = () => onTab(item.id);
    tabs.append(btn);
  }
  const body = el("div", "admin-body");
  wrap.append(tabs, body);
  container.append(wrap);
  switch (tab) {
    case "users": renderUsers(body, me); break;
    case "groups": renderGroups(body); break;
    case "mounts": renderAdminMounts(body); break;
    case "health": renderAdminHealth(body); break;
    case "policy": renderAdminPolicy(body); break;
  }
}

function renderUsers(container: HTMLElement, me: User): void {
  const section = adminSection("Pengguna",
    "Akun lokal drive. Kuota 0 berarti tanpa batas; pengguna baru " +
    "tanpa kuota mengikuti kuota bawaan di tab Kebijakan.");
  const list = el("div", "admin-list");
  const err = failLine(section);
  section.append(list);
  section.append(el("h3", "admin-subtitle", "Tambah pengguna"));
  const form = el("form", "admin-form");
  const username = textField(form, "Username");
  const display = textField(form, "Nama tampil");
  const password = textField(form, "Password", "", "password");
  password.autocomplete = "new-password";
  const quota = textField(form, "Kuota (GB, kosong = bawaan kebijakan)",
    "", "number");
  quota.min = "0";
  quota.step = "0.01";
  const { row: adminRow, input: adminCheck } = checkRow("Jadikan admin", false);
  form.append(adminRow);
  const addBtn = el("button", "btn filled", "Tambah pengguna");
  addBtn.type = "submit";
  form.append(addBtn);
  section.append(form);
  container.append(section);

  const render = async () => {
    const { users } = await api.adminUsers();
    list.innerHTML = "";
    for (const user of users) list.append(userRow(user, me, render, err));
  };
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (addBtn.disabled) return;
    addBtn.disabled = true;
    try {
      const gb = parseFloat(quota.value);
      await api.adminCreateUser({
        username: username.value.trim(),
        displayName: display.value.trim(),
        password: password.value,
        isAdmin: adminCheck.checked,
        quotaBytes: Number.isFinite(gb) && gb > 0
          ? Math.round(gb * 1024 ** 3) : 0,
      });
      username.value = display.value = password.value = quota.value = "";
      adminCheck.checked = false;
      err.textContent = "";
      toast("Pengguna dibuat.");
      await render();
    } catch (ex) {
      err.textContent = (ex as Error).message;
    } finally {
      addBtn.disabled = false;
    }
  };
  render().catch((e) => { err.textContent = (e as Error).message; });
}

function userRow(
  user: User, me: User, render: () => Promise<void>, err: HTMLElement,
): HTMLElement {
  const row = el("div", "share-row admin-row",
    `<div class="mini-avatar">${esc(initials(user.displayName))}</div>
     <div class="who"><div class="nm">${esc(user.displayName)}${
       user.isAdmin ? " · admin" : ""}${user.disabled ? " · nonaktif" : ""}</div>
     <div class="un">@${esc(user.username)} · ${humanBytes(user.usedBytes)} dari ${
       user.quotaBytes ? humanBytes(user.quotaBytes) : "tanpa batas"}</div></div>`);
  const actions = el("div", "admin-actions");
  const act = (label: string, fn: () => void) => {
    const btn = el("button", "btn text small", esc(label));
    btn.onclick = fn;
    actions.append(btn);
  };
  const run = async (fn: () => Promise<unknown>, done: string) => {
    try { await fn(); toast(done); await render(); }
    catch (e) { err.textContent = (e as Error).message; }
  };
  const resetTotp = () => confirmDialog(
    `Atur ulang 2FA @${user.username}?`,
    "Verifikasi dua langkah pengguna ini dimatikan dan sesinya " +
    "dicabut. Bila kebijakan mewajibkan 2FA, pengguna mendaftar " +
    "ulang saat login berikutnya.",
    "Atur ulang 2FA",
    () => void run(() => api.adminResetTotp(user.id),
      `2FA @${user.username} diatur ulang.`), true);
  act("Kuota", () => quotaDialog(user, () => void render()));
  if (user.id === me.id) {
    act("Ganti password", () => changePasswordDialog());
    act("Atur ulang 2FA", resetTotp);
    act("Cabut sesi", () => confirmDialog(
      "Cabut sesi kamu?",
      "Semua perangkat kamu keluar, termasuk sesi ini, dan harus login lagi.",
      "Cabut sesi", () => {
        void (async () => {
          try { await api.adminRevokeSessions(user.id); }
          catch (e) { err.textContent = (e as Error).message; return; }
          location.reload();
        })();
      }));
  } else {
    if (user.disabled) {
      act("Aktifkan", () => void run(() => api.adminEnableUser(user.id),
        `@${user.username} diaktifkan.`));
    } else {
      act("Nonaktifkan", () => confirmDialog(
        `Nonaktifkan @${user.username}?`,
        "Pengguna tidak bisa login dan sesinya dicabut. File dan share tetap ada.",
        "Nonaktifkan",
        () => void run(() => api.adminDisableUser(user.id),
          `@${user.username} dinonaktifkan.`)));
    }
    act("Reset password", () => resetPasswordDialog(user, () => void render()));
    act("Atur ulang 2FA", resetTotp);
    act("Cabut sesi", () => confirmDialog(
      `Cabut sesi @${user.username}?`,
      "Semua perangkat pengguna ini keluar dan harus login lagi.",
      "Cabut sesi",
      () => void run(() => api.adminRevokeSessions(user.id),
        `Sesi @${user.username} dicabut.`)));
  }
  row.append(actions);
  return row;
}

function quotaDialog(user: User, onDone: () => void): void {
  const { root, close } = openDialog(`Kuota @${user.username}`);
  root.append(el("p", "dialog-message",
    `Terpakai ${humanBytes(user.usedBytes)}. Isi 0 untuk tanpa batas.`));
  const quota = textField(root, "Kuota (GB)",
    user.quotaBytes
      ? String(Math.round((user.quotaBytes / 1024 ** 3) * 100) / 100) : "0",
    "number");
  quota.min = "0";
  quota.step = "0.01";
  const err = failLine(root);
  const confirm = dialogActions(root, "Batal", "Simpan kuota", async () => {
    const gb = Number(quota.value);
    if (!(gb >= 0)) { err.textContent = "Kuota tidak boleh negatif."; return; }
    confirm.disabled = true;
    try {
      await api.adminPatchUser(user.id, Math.round(gb * 1024 ** 3));
      close();
      toast(`Kuota @${user.username} diperbarui.`);
      onDone();
    } catch (e) {
      err.textContent = (e as Error).message;
      confirm.disabled = false;
    }
  }, close);
  quota.focus();
  quota.select();
}

function resetPasswordDialog(user: User, onDone: () => void): void {
  const { root, close } = openDialog(`Reset password @${user.username}`);
  root.append(el("p", "dialog-message",
    "Password lama berhenti berlaku dan sesi pengguna ini dicabut. " +
    "Sampaikan password baru lewat jalur aman, lalu minta pengguna menggantinya."));
  const next = textField(root, "Password baru", "", "password");
  next.autocomplete = "new-password";
  const err = failLine(root);
  const confirm = dialogActions(root, "Batal", "Reset password", async () => {
    confirm.disabled = true;
    try {
      await api.adminResetPassword(user.id, next.value);
      close();
      toast(`Password @${user.username} direset.`);
      onDone();
    } catch (e) {
      err.textContent = (e as Error).message;
      confirm.disabled = false;
    }
  }, close);
  next.focus();
}

function renderGroups(container: HTMLElement): void {
  const section = adminSection("Grup",
    "Grup dipakai untuk membagikan file ke banyak orang sekaligus " +
    "dan memberi akses external storage. Menghapus grup mencabut " +
    "semua share dan akses mount grup itu.");
  const list = el("div", "admin-list");
  const err = failLine(section);
  section.append(list);
  const form = el("form", "admin-inline-form");
  const name = textField(form, "Nama grup baru");
  const addBtn = el("button", "btn filled", "Buat grup");
  addBtn.type = "submit";
  form.append(addBtn);
  section.append(form);
  container.append(section);

  const render = async () => {
    const [{ groups }, { users }] = await Promise.all([
      api.adminGroups(), api.adminUsers(),
    ]);
    list.innerHTML = "";
    if (!groups.length) list.append(el("p", "muted", "Belum ada grup."));
    for (const group of groups) {
      list.append(groupCard(group, users, render, err));
    }
  };
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (addBtn.disabled || !name.value.trim()) return;
    addBtn.disabled = true;
    try {
      await api.adminCreateGroup(name.value.trim());
      name.value = "";
      err.textContent = "";
      toast("Grup dibuat.");
      await render();
    } catch (ex) {
      err.textContent = (ex as Error).message;
    } finally {
      addBtn.disabled = false;
    }
  };
  render().catch((e) => { err.textContent = (e as Error).message; });
}

function groupCard(
  group: AdminGroup, users: User[],
  render: () => Promise<void>, err: HTMLElement,
): HTMLElement {
  const card = el("div", "admin-card");
  const head = el("div", "admin-card-head",
    `<span class="mini-avatar">${icon("users", 18)}</span>
     <div class="who"><div class="nm">${esc(group.name)}</div>
     <div class="un">${group.memberCount} anggota</div></div>`);
  const actions = el("div", "admin-actions");
  const act = (label: string, fn: () => void, danger = false) => {
    const btn = el("button", "btn text small" + (danger ? " danger-text" : ""),
      esc(label));
    btn.onclick = fn;
    actions.append(btn);
  };
  const membersBox = el("div", "group-members");
  membersBox.style.display = "none";
  let membersOpen = false;
  const paintMembers = async () => {
    const { members } = await api.adminGroupMembers(group.id);
    membersBox.innerHTML = "";
    if (!members.length) {
      membersBox.append(el("p", "muted", "Belum ada anggota."));
    }
    for (const member of members) {
      const row = el("div", "share-row",
        `<div class="mini-avatar">${esc(initials(member.displayName))}</div>
         <div class="who"><div class="nm">${esc(member.displayName)}</div>
         <div class="un">@${esc(member.username)}</div></div>`);
      const remove = el("button", "btn text small danger-text", "Keluarkan");
      remove.onclick = async () => {
        try {
          await api.adminRemoveGroupMember(group.id, member.userId);
          toast(`${member.displayName} dikeluarkan dari ${group.name}.`);
          await render();
        } catch (e) { err.textContent = (e as Error).message; }
      };
      row.append(remove);
      membersBox.append(row);
    }
    const memberIds = new Set(members.map((m) => m.userId));
    const candidates = users.filter((u) => !memberIds.has(u.id) && !u.disabled);
    if (candidates.length) {
      const row = el("div", "share-add-row group-add-row");
      const select = el("select", "perm-select group-select");
      select.setAttribute("aria-label", "Pilih pengguna untuk ditambah");
      for (const u of candidates) {
        const option = el("option", "",
          esc(`${u.displayName} (@${u.username})`));
        option.value = u.id;
        select.append(option);
      }
      const add = el("button", "btn filled", "Tambah anggota");
      add.onclick = async () => {
        if (add.disabled) return;
        add.disabled = true;
        try {
          await api.adminAddGroupMember(group.id, select.value);
          toast("Anggota ditambahkan.");
          await render();
        } catch (e) {
          err.textContent = (e as Error).message;
          add.disabled = false;
        }
      };
      row.append(select, add);
      membersBox.append(row);
    } else {
      membersBox.append(el("p", "muted",
        "Semua pengguna aktif sudah jadi anggota."));
    }
  };
  act("Anggota", () => {
    membersOpen = !membersOpen;
    membersBox.style.display = membersOpen ? "" : "none";
    if (membersOpen) {
      paintMembers().catch((e) => { err.textContent = (e as Error).message; });
    }
  });
  act("Ganti nama", () => {
    const { root, close } = openDialog(`Ganti nama grup "${group.name}"`);
    const input = textField(root, "Nama grup", group.name);
    const dialogErr = failLine(root);
    const confirm = dialogActions(root, "Batal", "Simpan", async () => {
      confirm.disabled = true;
      try {
        await api.adminRenameGroup(group.id, input.value.trim());
        close();
        toast("Nama grup diganti.");
        await render();
      } catch (e) {
        dialogErr.textContent = (e as Error).message;
        confirm.disabled = false;
      }
    }, close);
    input.focus();
    input.select();
  });
  act("Hapus grup", () => confirmDialog(
    `Hapus grup "${group.name}"?`,
    "Keanggotaan, share ke grup ini, dan akses external storage " +
    "grup ini ikut tercabut. File tidak dihapus.",
    "Hapus grup", async () => {
      try {
        await api.adminDeleteGroup(group.id);
        toast(`Grup "${group.name}" dihapus.`);
        await render();
      } catch (e) { err.textContent = (e as Error).message; }
    }, true), true);
  head.append(actions);
  card.append(head, membersBox);
  return card;
}
