import { api, type MfaState, type User } from "./api";
import { icon, logoMark } from "./icons";
import { drawQr } from "./qr";
import { copyText, el, esc, openDialog, toast } from "./ui";

function authShell(root: HTMLElement, title: string): HTMLElement {
  root.innerHTML = "";
  const wrap = el("div", "auth-wrap");
  const showcase = el("aside", "auth-showcase");
  showcase.innerHTML = `
    <div class="auth-brand">${logoMark(44)}<span><b>DGXO</b> Drive</span></div>
    <div class="auth-showcase-art" aria-hidden="true">${logoMark(150)}</div>
    <p class="auth-showcase-text">File, folder, dan tautan berbagi dalam satu tempat.</p>
    <footer class="auth-footer">© 2026 DGXO. All rights reserved.</footer>`;
  const panel = el("main", "auth-panel");
  const form = el("div", "auth-form totp-form");
  form.append(el("div", "auth-brand auth-brand-mobile",
    `${logoMark(36)}<span><b>DGXO</b> Drive</span>`));
  form.append(el("h1", "", esc(title)));
  panel.append(form);
  wrap.append(showcase, panel);
  root.append(wrap);
  return form;
}

function codeField(form: HTMLElement, label: string): HTMLInputElement {
  const wrap = el("div", "field");
  const lab = el("label", "", esc(label));
  lab.htmlFor = "totp-code";
  const input = el("input", "text-input totp-code-input");
  input.id = "totp-code";
  input.inputMode = "numeric";
  input.autocomplete = "one-time-code";
  input.placeholder = "123456";
  wrap.append(lab, input);
  form.append(wrap);
  return input;
}

function passwordField(form: HTMLElement, label: string): HTMLInputElement {
  const wrap = el("div", "field");
  const lab = el("label", "", esc(label));
  const input = el("input", "text-input");
  input.type = "password";
  input.autocomplete = "current-password";
  lab.htmlFor = input.id = `totp-pw-${Math.random().toString(36).slice(2, 8)}`;
  wrap.append(lab, input);
  form.append(wrap);
  return input;
}

export function backupCodesBox(
  codes: string[], finishLabel: string, onFinish: () => void,
): HTMLElement {
  const box = el("div", "totp-backup");
  box.append(el("p", "dialog-message",
    "Simpan kode cadangan ini di tempat aman. Setiap kode hanya bisa " +
    "dipakai sekali bila aplikasi autentikator tidak bisa diakses, dan " +
    "kode ini tidak ditampilkan lagi."));
  const grid = el("div", "totp-backup-grid");
  for (const code of codes) grid.append(el("code", "", esc(code)));
  box.append(grid);
  const row = el("div", "totp-actions");
  const copyBtn = el("button", "btn text",
    `${icon("link", 18)}<span>Salin kode</span>`);
  copyBtn.type = "button";
  copyBtn.onclick = async () => {
    const ok = await copyText(codes.join("\n"));
    toast(ok ? "Kode cadangan disalin." : "Gagal menyalin kode.", !ok);
  };
  const dlBtn = el("button", "btn text",
    `${icon("download", 18)}<span>Unduh teks</span>`);
  dlBtn.type = "button";
  dlBtn.onclick = () => {
    const blob = new Blob(
      [`Kode cadangan DGXO Drive\n\n${codes.join("\n")}\n`],
      { type: "text/plain" });
    const a = el("a");
    a.href = URL.createObjectURL(blob);
    a.download = "dgxo-drive-kode-cadangan.txt";
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 4000);
  };
  const finish = el("button", "btn filled", esc(finishLabel));
  finish.type = "button";
  finish.onclick = onFinish;
  row.append(copyBtn, dlBtn, finish);
  box.append(row);
  return box;
}

function enrollSteps(
  container: HTMLElement,
  onCodes: (codes: string[]) => void,
  onCancel?: () => void,
): void {
  container.innerHTML = "";
  container.append(el("p", "dialog-message",
    "Pindai kode QR dengan aplikasi autentikator, atau masukkan " +
    "secret secara manual. Masukkan password untuk memulai."));
  const form = el("form", "totp-step");
  const password = passwordField(form, "Password saat ini");
  const err = el("div", "auth-error");
  err.setAttribute("role", "alert");
  form.append(err);
  const row = el("div", "totp-actions");
  if (onCancel) {
    const cancel = el("button", "btn text", "Batal");
    cancel.type = "button";
    cancel.onclick = onCancel;
    row.append(cancel);
  }
  const submit = el("button", "btn filled", "Tampilkan QR");
  submit.type = "submit";
  row.append(submit);
  form.append(row);
  container.append(form);
  password.focus();
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (submit.disabled) return;
    submit.disabled = true;
    err.textContent = "";
    try {
      const { secret, otpauthUrl } = await api.totpEnroll(password.value);
      confirmStep(container, secret, otpauthUrl, onCodes, onCancel);
    } catch (ex) {
      err.textContent = (ex as Error).message;
      submit.disabled = false;
      password.select();
    }
  };
}

function confirmStep(
  container: HTMLElement, secret: string, otpauthUrl: string,
  onCodes: (codes: string[]) => void, onCancel?: () => void,
): void {
  container.innerHTML = "";
  const qrWrap = el("div", "totp-qr-wrap");
  const canvas = el("canvas", "totp-qr");
  canvas.setAttribute("role", "img");
  canvas.setAttribute("aria-label", "Kode QR pendaftaran autentikator");
  if (drawQr(canvas, otpauthUrl)) qrWrap.append(canvas);
  else qrWrap.append(el("p", "dialog-message",
    "QR tidak bisa digambar; pakai secret manual di bawah."));
  container.append(qrWrap);
  const secretRow = el("div", "totp-secret");
  secretRow.append(el("span", "muted", "Secret manual"));
  const code = el("code", "", esc(secret));
  const copyBtn = el("button", "btn text small", "Salin");
  copyBtn.type = "button";
  copyBtn.onclick = async () => {
    const ok = await copyText(secret);
    toast(ok ? "Secret disalin." : "Gagal menyalin secret.", !ok);
  };
  secretRow.append(code, copyBtn);
  container.append(secretRow);
  const link = el("a", "totp-otpauth", "Buka di aplikasi autentikator");
  link.href = otpauthUrl;
  container.append(link);

  const form = el("form", "totp-step");
  const input = codeField(form, "Kode 6 digit dari aplikasi");
  const err = el("div", "auth-error");
  err.setAttribute("role", "alert");
  form.append(err);
  const row = el("div", "totp-actions");
  if (onCancel) {
    const cancel = el("button", "btn text", "Batal");
    cancel.type = "button";
    cancel.onclick = onCancel;
    row.append(cancel);
  }
  const submit = el("button", "btn filled", "Aktifkan");
  submit.type = "submit";
  row.append(submit);
  form.append(row);
  container.append(form);
  input.focus();
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (submit.disabled) return;
    submit.disabled = true;
    err.textContent = "";
    try {
      const { backupCodes } = await api.totpConfirm(input.value.trim());
      onCodes(backupCodes);
    } catch (ex) {
      err.textContent = (ex as Error).message;
      submit.disabled = false;
      input.select();
    }
  };
}

export function renderMfaGate(
  root: HTMLElement, user: User, mfa: MfaState,
  onDone: (user: User) => void,
): void {
  const logoutRow = (form: HTMLElement) => {
    const alt = el("p", "auth-alt",
      `Bukan akunmu? <a href="#" id="mfa-logout">Keluar</a>`);
    form.append(alt);
    alt.querySelector("a")?.addEventListener("click", async (e) => {
      e.preventDefault();
      await api.logout().catch(() => undefined);
      location.reload();
    });
  };
  if (mfa.enrollRequired) {
    const form = authShell(root, "Aktifkan Verifikasi Dua Langkah");
    const box = el("div");
    box.append(el("p", "dialog-message",
      "Admin mewajibkan verifikasi dua langkah untuk akun ini. " +
      "Selesaikan pendaftaran untuk masuk ke Drive."));
    const steps = el("div");
    box.append(steps);
    form.append(box);
    logoutRow(form);
    enrollSteps(steps, (codes) => {
      steps.innerHTML = "";
      steps.append(backupCodesBox(codes, "Masuk ke Drive",
        () => onDone(user)));
    });
    return;
  }
  const shell = authShell(root, "Verifikasi Dua Langkah");
  const form = el("form");
  shell.append(form);
  form.append(el("p", "dialog-message",
    `Masukkan kode dari aplikasi autentikator untuk @${esc(user.username)}, ` +
    "atau satu kode cadangan."));
  const input = codeField(form, "Kode verifikasi");
  const err = el("div", "auth-error");
  err.setAttribute("role", "alert");
  form.append(err);
  const submit = el("button", "btn filled auth-submit", "Verifikasi");
  submit.type = "submit";
  form.append(submit);
  logoutRow(form);
  input.focus();
  let busy = false;
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (busy) return;
    busy = true;
    submit.disabled = true;
    err.textContent = "";
    try {
      const { user: verified } = await api.totpVerify(input.value.trim());
      onDone(verified);
    } catch (ex) {
      err.textContent = (ex as Error).message;
      busy = false;
      submit.disabled = false;
      input.select();
    }
  };
}

export function totpDialog(): void {
  const { root, close } = openDialog("Keamanan 2FA", true);
  const body = el("div", "totp-dialog-body");
  root.append(body);
  const err = el("div", "error-text");
  err.setAttribute("role", "alert");
  root.append(err);
  const actions = el("div", "dialog-actions");
  const doneBtn = el("button", "btn filled", "Selesai");
  doneBtn.onclick = close;
  actions.append(doneBtn);
  root.append(actions);

  const render = async () => {
    body.innerHTML = "<p class=\"muted\">Memuat status...</p>";
    const status = await api.totpStatus();
    body.innerHTML = "";
    const head = el("div", "share-row");
    head.innerHTML =
      `<div class="mini-avatar">${icon("lock", 18)}</div>
       <div class="who"><div class="nm">Verifikasi dua langkah ` +
      `${status.enabled ? "aktif" : "nonaktif"}</div>
       <div class="un">${status.enabled
        ? `Sisa kode cadangan: ${status.backupCodesRemaining}`
        : "Tambahkan kode dari aplikasi autentikator saat login."}` +
      `${status.required ? " Admin mewajibkan 2FA untuk akun ini." : ""}</div></div>`;
    body.append(head);
    if (!status.enabled) {
      const start = el("button", "btn filled", "Aktifkan 2FA");
      start.onclick = () => {
        actions.style.display = "none";
        enrollSteps(body, (codes) => {
          body.innerHTML = "";
          body.append(backupCodesBox(codes, "Selesai", () => {
            actions.style.display = "";
            void render();
          }));
        }, () => { actions.style.display = ""; void render(); });
      };
      body.append(start);
      return;
    }
    if (status.required) {
      body.append(el("p", "dialog-message",
        "2FA tidak bisa dimatikan selama admin mewajibkannya. " +
        "Bila perangkat hilang, minta admin mengatur ulang 2FA akun ini."));
      return;
    }
    const form = el("form", "totp-step");
    form.append(el("p", "dialog-message",
      "Matikan 2FA dengan password dan kode verifikasi saat ini."));
    const password = passwordField(form, "Password saat ini");
    const input = codeField(form, "Kode verifikasi");
    const row = el("div", "totp-actions");
    const submit = el("button", "btn filled danger", "Matikan 2FA");
    submit.type = "submit";
    row.append(submit);
    form.append(row);
    body.append(form);
    form.onsubmit = async (e) => {
      e.preventDefault();
      if (submit.disabled) return;
      submit.disabled = true;
      err.textContent = "";
      try {
        await api.totpDisable(password.value, input.value.trim());
        toast("Verifikasi dua langkah dimatikan.");
        await render();
      } catch (ex) {
        err.textContent = (ex as Error).message;
        submit.disabled = false;
      }
    };
  };
  render().catch((e) => { err.textContent = (e as Error).message; });
}
