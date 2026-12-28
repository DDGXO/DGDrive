import { api, type MfaState, type User } from "./api";
import { icon, logoMark } from "./icons";
import { el, esc } from "./ui";

export interface AuthOptions {
  setupTokenRequired?: boolean;
  dataDir?: string;
  canChooseDataDir?: boolean;
}

export function renderAuth(
  root: HTMLElement,
  setupRequired: boolean,
  onDone: (user: User, mfa?: MfaState) => void,
  options: AuthOptions = {},
): void {
  if (setupRequired && options.canChooseDataDir) {
    renderDataDirStep(root, options.dataDir ?? "", () =>
      renderAuthMode(root, setupRequired, true, onDone, options));
    return;
  }
  renderAuthMode(root, setupRequired, setupRequired, onDone, options);
}

function renderDataDirStep(
  root: HTMLElement, currentDir: string, onNext: () => void,
): void {
  root.innerHTML = "";
  const wrap = el("div", "auth-wrap");
  const showcase = el("aside", "auth-showcase");
  showcase.innerHTML = `
    <div class="auth-brand">${logoMark(44)}<span><b>DGXO</b> Drive</span></div>
    <div class="auth-showcase-art" aria-hidden="true">${logoMark(150)}</div>
    <p class="auth-showcase-text">File, folder, dan tautan berbagi dalam satu tempat.</p>
    <footer class="auth-footer">© 2026 DGXO. All rights reserved.</footer>`;
  const panel = el("main", "auth-panel");
  const form = el("form", "auth-form");
  form.append(el("div", "auth-brand auth-brand-mobile",
    `${logoMark(36)}<span><b>DGXO</b> Drive</span>`));
  form.append(el("p", "wizard-step", "Langkah 1 dari 2"));
  form.append(el("h1", "", "Pilih Folder Data"));
  form.append(el("p", "dialog-message",
    "Database dan file drive disimpan di folder ini di server. " +
    "Pilih folder di luar folder web publik (bukan di bawah " +
    "/var/www atau public_html) supaya database tidak ikut terunduh. " +
    "Folder harus baru atau kosong."));
  if (currentDir) {
    form.append(el("p", "dialog-message",
      `Folder sekarang: <code class="path-code">${esc(currentDir)}</code>`));
  }
  const path = field(form, "auth-data-dir", "Path folder data (absolut)",
    "text", "off");
  path.value = currentDir;
  path.required = true;
  const warn = el("div", "wizard-warning");
  warn.setAttribute("role", "alert");
  const err = el("div", "auth-error");
  err.setAttribute("role", "alert");
  form.append(warn, err);
  const submit = el("button", "btn filled auth-submit", "Lanjut");
  submit.type = "submit";
  form.append(submit);
  panel.append(form);
  wrap.append(showcase, panel);
  root.append(wrap);
  path.focus();
  path.select();
  let warnedFor = "";
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (submit.disabled) return;
    const target = path.value.trim();
    if (!target.startsWith("/")) {
      err.textContent = "Path folder data harus absolut, diawali /.";
      return;
    }
    if (target === currentDir || warnedFor === target) {
      onNext();
      return;
    }
    submit.disabled = true;
    submit.textContent = "Memproses...";
    err.textContent = "";
    warn.textContent = "";
    try {
      const { warnings } = await api.setupDataDir(target);
      if (warnings.length) {
        warnedFor = target;
        warn.textContent = warnings.join(" ");
        submit.disabled = false;
        submit.textContent = "Tetap lanjut";
        return;
      }
      onNext();
    } catch (ex) {
      err.textContent = (ex as Error).message;
      submit.disabled = false;
      submit.textContent = "Lanjut";
      path.focus();
      path.select();
    }
  };
}

function renderAuthMode(
  root: HTMLElement,
  setupRequired: boolean,
  setupMode: boolean,
  onDone: (user: User, mfa?: MfaState) => void,
  options: AuthOptions,
): void {
  const setupTokenRequired = options.setupTokenRequired ?? false;
  root.innerHTML = "";
  const wrap = el("div", "auth-wrap");

  const showcase = el("aside", "auth-showcase");
  showcase.innerHTML = `
    <div class="auth-brand">${logoMark(44)}<span><b>DGXO</b> Drive</span></div>
    <div class="auth-showcase-art" aria-hidden="true">${logoMark(150)}</div>
    <p class="auth-showcase-text">File, folder, dan tautan berbagi dalam satu tempat.</p>
    <footer class="auth-footer">© 2026 DGXO. All rights reserved.</footer>`;

  const panel = el("main", "auth-panel");
  const form = el("form", "auth-form");
  form.noValidate = false;
  form.append(el("div", "auth-brand auth-brand-mobile",
    `${logoMark(36)}<span><b>DGXO</b> Drive</span>`));
  if (setupMode && options.canChooseDataDir) {
    form.append(el("p", "wizard-step", "Langkah 2 dari 2"));
  }
  form.append(el("h1", "", setupMode ? "Buat Akun Admin" : "Masuk"));

  let display: HTMLInputElement | null = null;
  if (setupMode) {
    display = field(form, "auth-display", "Nama Lengkap", "text", "name");
  }
  const username = field(form, "auth-username", "Username", "text", "username");
  const password = field(form, "auth-password", "Password", "password",
    setupMode ? "new-password" : "current-password",
    setupMode ? "Minimal 8 karakter." : "");
  if (setupMode) password.minLength = 8;

  let setupToken: HTMLInputElement | null = null;
  if (setupMode && setupTokenRequired) {
    setupToken = field(form, "auth-setup-token", "Kode setup", "password", "off");
  }

  let remember: HTMLInputElement | null = null;
  if (!setupMode) {
    const row = el("label", "auth-remember");
    remember = el("input");
    remember.type = "checkbox";
    remember.id = "auth-remember";
    row.htmlFor = "auth-remember";
    row.append(remember, el("span", "", "Remember me"));
    form.append(row);
  }

  const err = el("div", "auth-error");
  err.setAttribute("role", "alert");
  form.append(err);

  const submit = el("button", "btn filled auth-submit",
    setupMode ? "Buat Akun" : "Masuk");
  submit.type = "submit";
  form.append(submit);

  if (setupMode) {

    const alt = el("p", "auth-alt",
      `Sudah punya akun admin? <a href="#" id="auth-to-login">Masuk</a>`);
    form.append(alt);
    alt.querySelector("a")?.addEventListener("click", (e) => {
      e.preventDefault();
      renderAuthMode(root, setupRequired, false, onDone, options);
    });
  } else if (setupRequired) {
    const alt = el("p", "auth-alt",
      `Belum punya akun? <a href="#" id="auth-to-setup">Buat Akun</a>`);
    form.append(alt);
    alt.querySelector("a")?.addEventListener("click", (e) => {
      e.preventDefault();
      renderAuthMode(root, setupRequired, true, onDone, options);
    });
  }

  panel.append(form);
  wrap.append(showcase, panel);
  root.append(wrap);
  (display ?? username).focus();

  let busy = false;
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (busy) return;
    busy = true;
    const controls = [display, username, password, setupToken, remember, submit]
      .filter((c): c is HTMLInputElement | HTMLButtonElement => c !== null);
    for (const c of controls) c.disabled = true;
    const submitLabel = submit.textContent;
    submit.textContent = "Memproses...";
    err.textContent = "";
    try {
      if (setupMode) {
        const { user } = await api.setup(username.value.trim(),
          display?.value.trim() ?? "", password.value,
          setupToken?.value.trim() ?? "");
        onDone(user);
      } else {
        const { user, mfa } = await api.login(username.value.trim(),
          password.value, remember?.checked ?? false);
        onDone(user, mfa);
      }
    } catch (ex) {
      err.textContent = (ex as Error).message;
      busy = false;
      for (const c of controls) c.disabled = false;
      submit.textContent = submitLabel;
      password.focus();
      password.select();
    }
  };
}

function field(
  form: HTMLElement, id: string, label: string, type: string,
  autocomplete: string, hint = "",
): HTMLInputElement {
  const wrap = el("div", "field");
  const lab = el("label", "", esc(label));
  lab.htmlFor = id;
  wrap.append(lab);
  const input = el("input", "text-input");
  input.id = id;
  input.name = id;
  input.type = type;
  input.required = true;
  input.setAttribute("autocomplete", autocomplete);
  if (type === "password") {
    const box = el("div", "auth-password-box");
    const toggle = el("button", "auth-eye", icon("eye", 20));
    toggle.type = "button";
    toggle.title = "Tampilkan password";
    toggle.setAttribute("aria-label", "Tampilkan password");
    toggle.onclick = () => {
      const show = input.type === "password";
      input.type = show ? "text" : "password";
      toggle.innerHTML = icon(show ? "eyeOff" : "eye", 20);
      toggle.title = show ? "Sembunyikan password" : "Tampilkan password";
      toggle.setAttribute("aria-label", toggle.title);
      input.focus();
    };
    box.append(input, toggle);
    wrap.append(box);
  } else {
    wrap.append(input);
  }
  if (hint) wrap.append(el("p", "auth-hint", esc(hint)));
  form.append(wrap);
  return input;
}
