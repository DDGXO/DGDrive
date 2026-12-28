import {
  api, humanBytes, type AdminMount, type HealthCheck, type Policy,
  type User,
} from "./api";
import { confirmDialog } from "./dialogs";
import { icon } from "./icons";
import { dialogActions, el, esc, openDialog, textField, toast } from "./ui";

export function adminSection(title: string, desc = ""): HTMLElement {
  const section = el("section", "admin-section");
  section.append(el("h2", "admin-section-title", esc(title)));
  if (desc) section.append(el("p", "admin-section-desc", esc(desc)));
  return section;
}

export function checkRow(label: string, checked: boolean): {
  row: HTMLElement; input: HTMLInputElement;
} {
  const row = el("label", "check-row");
  const input = el("input");
  input.type = "checkbox";
  input.checked = checked;
  row.append(input, el("span", "", esc(label)));
  return { row, input };
}

export function failLine(container: HTMLElement): HTMLElement {
  const err = el("div", "error-text");
  err.setAttribute("role", "alert");
  container.append(err);
  return err;
}

export function renderAdminMounts(container: HTMLElement): void {
  container.innerHTML = "";
  const section = adminSection("External storage",
    "Folder yang sudah ada di server ditampilkan sebagai folder di " +
    "Drive pengguna yang diberi akses. Melepas mount tidak menghapus " +
    "file aslinya.");
  const list = el("div", "admin-list");
  const err = failLine(section);
  const addBtn = el("button", "btn filled",
    `${icon("plus", 18)}<span>Tambah mount</span>`);
  addBtn.onclick = () => mountFormDialog(null, () => void render());
  section.append(list, addBtn);
  container.append(section);

  const render = async () => {
    const { mounts } = await api.adminMounts();
    list.innerHTML = "";
    if (!mounts.length) {
      list.append(el("p", "muted", "Belum ada mount external storage."));
    }
    for (const mount of mounts) list.append(mountRow(mount, render, err));
  };
  render().catch((e) => { err.textContent = (e as Error).message; });
}

function mountRow(
  mount: AdminMount, render: () => Promise<void>, err: HTMLElement,
): HTMLElement {
  const row = el("div", "admin-card");
  const accessText = mount.accessList.length
    ? mount.accessList.map((a) =>
        `${a.subjectName} (${a.subjectType === "group" ? "grup" : "pengguna"}, ` +
        `${a.access === "write" ? "bisa mengubah" : "hanya baca"})`).join(" · ")
    : "Belum ada yang diberi akses.";
  row.innerHTML = `
    <div class="admin-card-head">
      <span class="mini-avatar">${icon("cloud", 18)}</span>
      <div class="who">
        <div class="nm">${esc(mount.name)}${mount.readOnly ? " · hanya baca" : ""}</div>
        <div class="un"><code class="path-code">${esc(mount.rootPath)}</code></div>
        <div class="un">${esc(accessText)}</div>
      </div>
    </div>`;
  const actions = el("div", "admin-actions");
  const act = (label: string, fn: () => void, danger = false) => {
    const btn = el("button", "btn text small" + (danger ? " danger-text" : ""),
      esc(label));
    btn.onclick = fn;
    actions.append(btn);
  };
  act("Ubah", () => mountFormDialog(mount, () => void render()));
  act("Akses", () => mountAccessDialog(mount, () => void render()));
  act("Lepas mount", () => confirmDialog(
    `Lepas mount "${mount.name}"?`,
    "Mount hilang dari Drive pengguna. File di folder aslinya tidak dihapus.",
    "Lepas mount", async () => {
      try {
        await api.adminDeleteMount(mount.id);
        toast(`Mount "${mount.name}" dilepas.`);
        await render();
      } catch (e) { err.textContent = (e as Error).message; }
    }, true), true);
  row.append(actions);
  return row;
}

function mountFormDialog(
  mount: AdminMount | null, onDone: () => void,
): void {
  const { root, close } = openDialog(
    mount ? `Ubah mount "${mount.name}"` : "Tambah mount", true);
  root.append(el("p", "dialog-message",
    "Path adalah folder absolut di server. Folder data drive sendiri " +
    "dan folder sistem tidak bisa dijadikan mount."));
  const name = textField(root, "Nama tampil di Drive", mount?.name ?? "");
  const rootPath = textField(root, "Path folder di server",
    mount?.rootPath ?? "", "text", "/srv/data/bersama");
  const { row: roRow, input: readOnly } = checkRow(
    "Hanya baca (tidak ada yang bisa mengubah isi folder)",
    mount?.readOnly ?? true);
  root.append(roRow);
  const err = failLine(root);
  const confirm = dialogActions(root, "Batal",
    mount ? "Simpan" : "Tambah mount", async () => {
      if (confirm.disabled) return;
      confirm.disabled = true;
      const body = {
        name: name.value.trim(), rootPath: rootPath.value.trim(),
        readOnly: readOnly.checked,
      };
      try {
        if (mount) await api.adminPatchMount(mount.id, body);
        else await api.adminCreateMount(body);
        close();
        toast(mount ? "Mount diperbarui." : "Mount ditambahkan.");
        onDone();
      } catch (e) {
        err.textContent = (e as Error).message;
        confirm.disabled = false;
      }
    }, close);
  name.focus();
}

interface AccessDraft {
  subjectType: "user" | "group"; subjectId: string; access: "read" | "write";
}

function mountAccessDialog(mount: AdminMount, onDone: () => void): void {
  const { root, close } = openDialog(`Akses mount "${mount.name}"`, true);
  root.append(el("p", "dialog-message",
    "Pengguna atau grup di daftar ini melihat mount sebagai folder " +
    "di Drive mereka. Akses bisa mengubah tetap dibatasi bila mount " +
    "ditandai hanya baca."));
  const rowsBox = el("div", "access-rows");
  root.append(rowsBox);
  const err = failLine(root);
  let users: User[] = [];
  let groups: { id: string; name: string }[] = [];
  const drafts: AccessDraft[] = mount.accessList.map((a) => ({
    subjectType: a.subjectType, subjectId: a.subjectId, access: a.access,
  }));

  const paint = () => {
    rowsBox.innerHTML = "";
    if (!drafts.length) {
      rowsBox.append(el("p", "muted", "Belum ada akses. Tambah baris di bawah."));
    }
    drafts.forEach((draft, index) => {
      const row = el("div", "access-row");
      const subject = el("select", "perm-select access-subject");
      subject.setAttribute("aria-label", "Pengguna atau grup");
      const userGroup = el("optgroup");
      userGroup.label = "Pengguna";
      for (const u of users) {
        const option = el("option", "", esc(`${u.displayName} (@${u.username})`));
        option.value = `user:${u.id}`;
        userGroup.append(option);
      }
      const groupGroup = el("optgroup");
      groupGroup.label = "Grup";
      for (const g of groups) {
        const option = el("option", "", esc(g.name));
        option.value = `group:${g.id}`;
        groupGroup.append(option);
      }
      subject.append(userGroup, groupGroup);
      subject.value = `${draft.subjectType}:${draft.subjectId}`;
      subject.onchange = () => {
        const [type, id] = subject.value.split(/:(.+)/);
        draft.subjectType = type as "user" | "group";
        draft.subjectId = id ?? "";
      };
      const access = el("select", "perm-select");
      access.setAttribute("aria-label", "Tingkat akses");
      access.innerHTML =
        `<option value="read">Hanya baca</option>` +
        `<option value="write">Bisa mengubah</option>`;
      access.value = draft.access;
      access.onchange = () => { draft.access = access.value as "read" | "write"; };
      const remove = el("button", "btn text small danger-text", "Hapus");
      remove.onclick = () => { drafts.splice(index, 1); paint(); };
      row.append(subject, access, remove);
      rowsBox.append(row);
    });
    const add = el("button", "btn text",
      `${icon("plus", 18)}<span>Tambah akses</span>`);
    add.onclick = () => {
      const first = users[0];
      if (!first) { err.textContent = "Belum ada pengguna."; return; }
      drafts.push({ subjectType: "user", subjectId: first.id, access: "read" });
      paint();
    };
    rowsBox.append(add);
  };
  const confirm = dialogActions(root, "Batal", "Simpan akses", async () => {
    if (confirm.disabled) return;
    const seen = new Set<string>();
    for (const draft of drafts) {
      const key = `${draft.subjectType}:${draft.subjectId}`;
      if (seen.has(key)) {
        err.textContent = "Ada subjek yang sama dua kali di daftar akses.";
        return;
      }
      seen.add(key);
    }
    confirm.disabled = true;
    try {
      await api.adminPutMountAccess(mount.id, drafts);
      close();
      toast("Akses mount diperbarui.");
      onDone();
    } catch (e) {
      err.textContent = (e as Error).message;
      confirm.disabled = false;
    }
  }, close);
  Promise.all([api.adminUsers(), api.adminGroups()])
    .then(([u, g]) => { users = u.users; groups = g.groups; paint(); })
    .catch((e) => { err.textContent = (e as Error).message; });
  paint();
}

const CHECK_TEXT: Record<string, { ok: string; bad: string; action: string }> = {
  integrity: {
    ok: "Integritas database baik.",
    bad: "Integritas database bermasalah.",
    action: "Hentikan layanan, cadangkan drive.db, lalu pulihkan atau perbaiki.",
  },
  counts: {
    ok: "Penghitungan isi database berhasil.",
    bad: "Penghitungan isi database gagal.",
    action: "Periksa file database dan log layanan.",
  },
  admins: {
    ok: "Ada admin aktif.",
    bad: "Tidak ada akun admin aktif.",
    action: "Aktifkan lagi admin di database atau pulihkan dari cadangan.",
  },
  "orphan-blobs": {
    ok: "Tidak ada blob yatim.",
    bad: "Ada baris blob yang tidak dirujuk file mana pun.",
    action: "Akan dibersihkan pembersihan blob yatim; tidak perlu tindakan.",
  },
  "nodes-without-blob": {
    ok: "Semua entri file punya blob isi.",
    bad: "Ada entri file yang blob isinya hilang.",
    action: "Pulihkan blobs/ dan drive.db dari cadangan yang sama.",
  },
  "blob-files": {
    ok: "Baris blob dan file di disk cocok.",
    bad: "File blob di disk tidak cocok dengan database.",
    action: "Pulihkan blobs/ dari cadangan; file terkait tidak bisa diunduh.",
  },
  disk: {
    ok: "Ruang disk folder data cukup.",
    bad: "Ruang disk folder data menipis atau tidak bisa diperiksa.",
    action: "Periksa mount folder data dan kosongkan ruang disk.",
  },
  "data-dir": {
    ok: "Folder data bisa ditulis.",
    bad: "Folder data tidak bisa ditulis.",
    action: "Periksa izin folder data untuk pengguna layanan.",
  },
  "secure-cookies": {
    ok: "Cookie sesi ditandai Secure.",
    bad: "Cookie sesi belum Secure (mode pengembangan loopback).",
    action: "Aktifkan DRIVE_SECURE_COOKIES di belakang TLS sebelum drive dibuka keluar.",
  },
  tls: {
    ok: "Listener mengakhiri TLS sendiri.",
    bad: "Listener melayani HTTP biasa.",
    action: "Akhiri TLS di sini (DRIVE_TLS_CERT/DRIVE_TLS_KEY) atau di proxy tepercaya.",
  },
  "lan-setup": {
    ok: "Setup LAN tanpa kode mati.",
    bad: "Setup awal masih terbuka ke LAN tanpa kode.",
    action: "Selesaikan setup, lalu matikan DRIVE_SETUP_ALLOW_LAN.",
  },
  "public-links": {
    ok: "Kebijakan tautan publik sesuai pengaturan.",
    bad: "Kebijakan tautan publik bermasalah.",
    action: "Periksa tab Kebijakan.",
  },
  "admin-totp": {
    ok: "Semua admin aktif punya verifikasi dua langkah.",
    bad: "Ada admin aktif tanpa verifikasi dua langkah padahal kebijakan mewajibkannya.",
    action: "Admin tersebut mendaftar 2FA saat login berikutnya; alur login sudah memaksanya.",
  },
};

function checkText(check: HealthCheck): { message: string; action: string } {
  const known = CHECK_TEXT[check.id];
  if (!known) {
    return {
      message: check.level === "ok"
        ? `Pemeriksaan ${check.id} baik.`
        : `Pemeriksaan ${check.id} bermasalah.`,
      action: check.action ? "Lihat log layanan untuk detailnya." : "",
    };
  }
  return {
    message: check.level === "ok" ? known.ok : known.bad,
    action: check.level === "ok" ? "" : known.action,
  };
}

export function renderAdminHealth(container: HTMLElement): void {
  container.innerHTML = "";
  const section = adminSection("Cek kesehatan",
    "Keadaan database, blob file, disk, dan posture keamanan server.");
  const summary = el("div", "health-summary");
  const list = el("div", "admin-list");
  const err = failLine(section);
  const refreshBtn = el("button", "btn filled",
    `${icon("restore", 18)}<span>Periksa lagi</span>`);
  section.append(summary, list, refreshBtn);
  container.append(section);

  const render = async () => {
    refreshBtn.disabled = true;
    try {
      const { health } = await api.adminHealth();
      const bad = health.checks.filter((c) => c.level === "error").length;
      const warn = health.checks.filter((c) => c.level === "warning").length;
      const verdict = bad
        ? `${bad} masalah perlu ditangani`
        : warn ? `${warn} peringatan` : "Semua pemeriksaan baik";
      const cards: [string, string][] = [
        ["Ringkasan", verdict],
        ["Pengguna", `${health.users} (${health.activeAdmins} admin aktif)`],
        ["File", `${health.files} file · ${health.blobs} blob`],
        ["Database", `${humanBytes(health.dbSizeBytes)} · integritas ${health.integrity || "-"}`],
        ["Disk bebas", health.diskTotalBytes
          ? `${humanBytes(health.diskFreeBytes)} dari ${humanBytes(health.diskTotalBytes)}`
          : humanBytes(health.diskFreeBytes)],
        ["Blob yatim", `${health.orphanBlobs} baris · ${health.orphanBlobFiles} file`],
        ["Blob hilang", `${health.missingBlobFiles} file · ${health.nodesWithoutBlob} entri tanpa blob`],
        ["Folder data", health.dataDirWritable ? "Bisa ditulis" : "Tidak bisa ditulis"],
      ];
      summary.innerHTML = "";
      for (const [label, value] of cards) {
        summary.append(el("div", "health-card",
          `<div class="health-label">${esc(label)}</div>` +
          `<div class="health-value">${esc(value)}</div>`));
      }
      list.innerHTML = "";
      for (const check of health.checks) {
        const { message, action } = checkText(check);
        const levelLabel = check.level === "ok" ? "Baik"
          : check.level === "warning" ? "Peringatan" : "Masalah";
        const row = el("div", `health-row level-${esc(check.level)}`);
        row.innerHTML = `
          <span class="health-dot" aria-hidden="true"></span>
          <div class="who">
            <div class="nm">${esc(message)}</div>
            ${action ? `<div class="un">${esc(action)}</div>` : ""}
          </div>
          <span class="health-level">${levelLabel}</span>`;
        list.append(row);
      }
      err.textContent = "";
    } catch (e) {
      err.textContent = (e as Error).message;
    } finally {
      refreshBtn.disabled = false;
    }
  };
  refreshBtn.onclick = () => void render();
  void render();
}

export function renderAdminPolicy(container: HTMLElement): void {
  container.innerHTML = "";
  const section = adminSection("Kebijakan",
    "Aturan untuk semua akun. Perubahan berlaku untuk tindakan " +
    "berikutnya; tautan dan sesi yang sudah ada tidak langsung berubah.");
  const form = el("form", "policy-form");
  section.append(form);
  container.append(section);
  const err = failLine(form);

  const numberField = (
    label: string, hint: string, min: number, max: number, step = "1",
  ): HTMLInputElement => {
    const input = textField(form, label, "", "number");
    input.min = String(min);
    input.max = String(max);
    input.step = step;
    input.required = true;
    form.append(el("p", "field-hint", esc(hint)));
    return input;
  };
  const minPassword = numberField("Panjang password minimal",
    "Berlaku untuk akun baru, reset password, dan ganti password. " +
    "Batas keras server 8-72 byte.", 8, 72);
  const { row: linksRow, input: allowLinks } = checkRow(
    "Izinkan tautan publik", true);
  form.append(linksRow, el("p", "field-hint",
    "Bila mati, link berbagi baru tidak bisa dibuat. Link lama tetap " +
    "berlaku sampai dicabut atau kedaluwarsa."));
  const maxExpiry = numberField("Masa berlaku tautan maksimal (hari)",
    "0 berarti tanpa batas. Bila diisi, setiap link wajib punya masa " +
    "berlaku dan tidak boleh melewati batas ini.", 0, 3650);
  const { row: totpRow, input: requireTotp } = checkRow(
    "Wajibkan verifikasi dua langkah (2FA)", false);
  form.append(totpRow, el("p", "field-hint",
    "Pengguna tanpa 2FA wajib mendaftar saat login berikutnya dan " +
    "tidak bisa mematikan 2FA selama kewajiban ini aktif."));
  const quotaGb = numberField("Kuota bawaan pengguna baru (GB)",
    "Dipakai bila kuota tidak diisi saat membuat pengguna. " +
    "0 berarti tanpa batas.", 0, 100000, "0.01");
  const save = el("button", "btn filled", "Simpan kebijakan");
  save.type = "submit";
  form.append(save);

  const paint = (policy: Policy) => {
    minPassword.value = String(policy.minPasswordLength);
    allowLinks.checked = policy.allowPublicLinks;
    maxExpiry.value = String(policy.maxLinkExpiryDays);
    requireTotp.checked = policy.requireTotp;
    quotaGb.value = policy.defaultQuotaBytes
      ? String(Math.round((policy.defaultQuotaBytes / 1024 ** 3) * 100) / 100)
      : "0";
  };
  api.adminPolicy().then(({ policy }) => paint(policy))
    .catch((e) => { err.textContent = (e as Error).message; });

  form.onsubmit = async (e) => {
    e.preventDefault();
    if (save.disabled) return;
    const policy: Policy = {
      minPasswordLength: Math.round(Number(minPassword.value)),
      allowPublicLinks: allowLinks.checked,
      maxLinkExpiryDays: Math.round(Number(maxExpiry.value)),
      requireTotp: requireTotp.checked,
      defaultQuotaBytes: Math.round(Number(quotaGb.value) * 1024 ** 3),
    };
    if (!(policy.minPasswordLength >= 8 && policy.minPasswordLength <= 72)) {
      err.textContent = "Panjang password minimal harus 8-72.";
      return;
    }
    if (!(policy.maxLinkExpiryDays >= 0 && policy.maxLinkExpiryDays <= 3650)) {
      err.textContent = "Masa berlaku tautan harus 0-3650 hari.";
      return;
    }
    if (!(Number(quotaGb.value) >= 0)) {
      err.textContent = "Kuota bawaan tidak boleh negatif.";
      return;
    }
    save.disabled = true;
    err.textContent = "";
    try {
      const { policy: saved } = await api.adminPutPolicy(policy);
      paint(saved);
      toast("Kebijakan disimpan.");
    } catch (ex) {
      err.textContent = (ex as Error).message;
    } finally {
      save.disabled = false;
    }
  };
}
