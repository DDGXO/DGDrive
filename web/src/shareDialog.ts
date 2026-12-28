import {
  api, humanDate, roleLabels, type DriveNode, type GroupRef,
  type GroupShare, type Share, type ShareLink, type ShareRole,
  type SharesBundle,
} from "./api";
import { initials } from "./dialogs";
import { icon } from "./icons";
import { copyText, el, esc, openDialog, toast } from "./ui";
import { confirmDialog } from "./dialogs";

const knownLinks = new Map<string, string>();

export function publicPageUrl(token: string): string {
  return `${location.origin}${location.pathname}#/s/${token}`;
}

export async function copyKnownLink(node: DriveNode, onDone: () => void): Promise<void> {
  const url = knownLinks.get(node.id);
  if (url) {
    const ok = await copyText(url);
    toast(ok ? "Link disalin." : "Gagal menyalin link.", !ok);
    return;
  }
  shareDialog(node, onDone, true);
}

function roleSelect(value: ShareRole, extra = ""): HTMLSelectElement {
  const select = el("select", "perm-select");
  select.innerHTML =
    `<option value="viewer">${roleLabels.viewer}</option>` +
    `<option value="commenter">${roleLabels.commenter}</option>` +
    `<option value="editor">${roleLabels.editor}</option>` + extra;
  select.value = value;
  return select;
}

export function shareDialog(
  node: DriveNode, onDone: () => void, focusLink = false,
): void {
  const { root, close } = openDialog(`Bagikan "${node.name}"`, true);
  root.classList.add("share-dialog");
  const err = el("div", "error-text");
  err.setAttribute("role", "alert");
  const body = el("div", "share-body");
  root.append(body, err);

  let bundle: SharesBundle | null = null;
  let groups: GroupRef[] = [];
  let createdUrl = knownLinks.get(node.id) ?? "";
  let generalMode: "restricted" | "anyone" = "restricted";
  let newLinkRole: ShareRole = "viewer";

  const fail = (e: unknown) => { err.textContent = (e as Error).message; };
  const updated = async (message: string) => {
    toast(message);
    await load();
    onDone();
  };

  async function load(): Promise<void> {
    [bundle, groups] = await Promise.all([
      api.listShares(node.id),
      api.listGroups().then((r) => r.groups).catch(() => [] as GroupRef[]),
    ]);
    if (bundle.links.length) generalMode = "anyone";
    render();
  }

  function render(): void {
    if (!bundle) return;
    body.innerHTML = "";
    body.append(addPeopleSection(), peopleSection(), groupSection(),
      generalSection(), settingsSection());
    if (focusLink) {
      body.querySelector(".general-access")?.scrollIntoView({ block: "nearest" });
    }
  }

  function addPeopleSection(): HTMLElement {
    const section = el("div", "share-section");
    const field = el("div", "field");
    const label = el("label", "", "Tambah orang");
    label.htmlFor = "share-add-input";
    field.append(label);
    const row = el("div", "share-add-row");
    const input = el("input", "text-input");
    input.id = "share-add-input";
    input.placeholder = "Ketik nama atau username";
    input.autocomplete = "off";
    input.setAttribute("role", "combobox");
    input.setAttribute("aria-expanded", "false");
    const role = roleSelect("viewer");
    role.setAttribute("aria-label", "Peran orang baru");
    const addBtn = el("button", "btn filled", "Bagikan");
    row.append(input, role, addBtn);
    const suggest = el("div", "suggest-box");
    suggest.setAttribute("role", "listbox");
    field.append(row, suggest);
    section.append(field);

    let users: { username: string; displayName: string }[] = [];
    let active = -1;
    let timer: number | undefined;
    const paintSuggest = () => {
      suggest.innerHTML = "";
      users.forEach((u, i) => {
        const item = el("button", "suggest-item" + (i === active ? " active" : ""),
          `<span class="mini-avatar">${esc(initials(u.displayName))}</span>
           <span><b>${esc(u.displayName)}</b>
           <span class="muted">@${esc(u.username)}</span></span>`);
        item.setAttribute("role", "option");
        item.onmousedown = (e) => {
          e.preventDefault();
          input.value = u.username;
          users = []; active = -1; paintSuggest();
          input.focus();
        };
        suggest.append(item);
      });
      suggest.classList.toggle("show", users.length > 0);
      input.setAttribute("aria-expanded", users.length ? "true" : "false");
    };
    input.oninput = () => {
      clearTimeout(timer);
      const q = input.value.trim();
      if (q.length < 2) { users = []; paintSuggest(); return; }
      timer = window.setTimeout(async () => {
        users = (await api.searchUsers(q, node.id).catch(() => ({ users: [] }))).users;
        active = users.length ? 0 : -1;
        paintSuggest();
      }, 200);
    };
    input.onkeydown = (e) => {
      if (e.key === "ArrowDown" && users.length) {
        e.preventDefault(); active = Math.min(active + 1, users.length - 1); paintSuggest();
      } else if (e.key === "ArrowUp" && users.length) {
        e.preventDefault(); active = Math.max(active - 1, 0); paintSuggest();
      } else if (e.key === "Enter") {
        e.preventDefault();
        const picked = users[active];
        if (picked && input.value.trim() !== picked.username) {
          input.value = picked.username;
          users = []; paintSuggest();
        } else {
          addBtn.click();
        }
      } else if (e.key === "Escape") {
        users = []; paintSuggest();
      }
    };
    addBtn.onclick = async () => {
      const username = input.value.trim().replace(/^@/, "");
      if (!username || addBtn.disabled) return;
      addBtn.disabled = true;
      try {
        await api.createShare(node.id, username, role.value as ShareRole, false);
        err.textContent = "";
        await updated(`Akses ${username} diperbarui.`);
      } catch (e) { fail(e); addBtn.disabled = false; }
    };
    return section;
  }

  function peopleSection(): HTMLElement {
    const section = el("div", "share-section");
    section.append(el("div", "section-title", "Orang yang punya akses"));
    const ownerRow = el("div", "share-row",
      `<div class="mini-avatar">${esc(initials(node.ownerName))}</div>
       <div class="who"><div class="nm">${esc(node.ownerName)}</div>
       <div class="un">Pemilik</div></div>`);
    section.append(ownerRow);
    for (const share of bundle?.shares ?? []) section.append(shareRow(share));
    if (!bundle?.shares.length) {
      section.append(el("p", "muted share-empty", "Belum dibagikan ke siapa pun."));
    }
    return section;
  }

  function shareRow(share: Share): HTMLElement {
    const row = el("div", "share-row");
    row.innerHTML =
      `<div class="mini-avatar">${esc(initials(share.displayName))}</div>
       <div class="who"><div class="nm">${esc(share.displayName)}</div>
       <div class="un">@${esc(share.username)}</div></div>`;
    const controls = el("div", "share-controls");
    const select = roleSelect(share.role,
      `<option value="remove">Cabut akses</option>`);
    select.setAttribute("aria-label", `Peran ${share.displayName}`);
    select.onchange = async () => {
      try {
        if (select.value === "remove") {
          await api.deleteShare(share.id);
          await updated(`Akses ${share.displayName} dicabut.`);
        } else {
          await api.createShare(node.id, share.username,
            select.value as ShareRole, share.restrictDownload);
          await updated("Akses diperbarui.");
        }
      } catch (e) { fail(e); render(); }
    };
    controls.append(select);
    if (share.role !== "editor") {
      const lab = el("label", "check-row small");
      const check = el("input");
      check.type = "checkbox";
      check.checked = share.restrictDownload;
      check.onchange = async () => {
        try {
          await api.createShare(node.id, share.username, share.role, check.checked);
          await updated("Akses diperbarui.");
        } catch (e) { fail(e); render(); }
      };
      lab.append(check, el("span", "", "Batasi unduh"));
      controls.append(lab);
    }
    row.append(controls);
    return row;
  }

  function groupSection(): HTMLElement {
    const section = el("div", "share-section");
    section.append(el("div", "section-title",
      `${icon("users", 18)}<span>Grup yang punya akses</span>`));
    const shared = bundle?.groupShares ?? [];
    for (const share of shared) section.append(groupShareRow(share));
    if (!shared.length) {
      section.append(el("p", "muted share-empty",
        "Belum dibagikan ke grup mana pun."));
    }
    if (!groups.length) {
      section.append(el("p", "muted share-empty",
        "Belum ada grup. Admin bisa membuat grup di Panel admin."));
      return section;
    }
    const row = el("div", "share-add-row group-add-row");
    const select = el("select", "perm-select group-select");
    select.setAttribute("aria-label", "Pilih grup");
    for (const group of groups) {
      const option = el("option", "", esc(group.name));
      option.value = group.id;
      select.append(option);
    }
    const role = roleSelect("viewer");
    role.setAttribute("aria-label", "Peran grup");
    const addBtn = el("button", "btn filled", "Bagikan ke grup");
    addBtn.onclick = async () => {
      if (addBtn.disabled || !select.value) return;
      addBtn.disabled = true;
      try {
        await api.createGroupShare(node.id, select.value,
          role.value as ShareRole, false);
        err.textContent = "";
        const name = groups.find((g) => g.id === select.value)?.name ?? "grup";
        await updated(`Akses grup ${name} diperbarui.`);
      } catch (e) { fail(e); addBtn.disabled = false; }
    };
    row.append(select, role, addBtn);
    section.append(row);
    return section;
  }

  function groupShareRow(share: GroupShare): HTMLElement {
    const row = el("div", "share-row");
    row.innerHTML =
      `<div class="mini-avatar">${icon("users", 18)}</div>
       <div class="who"><div class="nm">${esc(share.groupName)}</div>
       <div class="un">Grup</div></div>`;
    const controls = el("div", "share-controls");
    const select = roleSelect(share.role,
      `<option value="remove">Cabut akses</option>`);
    select.setAttribute("aria-label", `Peran grup ${share.groupName}`);
    select.onchange = async () => {
      try {
        if (select.value === "remove") {
          await api.deleteGroupShare(share.id);
          await updated(`Akses grup ${share.groupName} dicabut.`);
        } else {
          await api.createGroupShare(node.id, share.groupId,
            select.value as ShareRole, share.restrictDownload);
          await updated("Akses grup diperbarui.");
        }
      } catch (e) { fail(e); render(); }
    };
    controls.append(select);
    if (share.role !== "editor") {
      const lab = el("label", "check-row small");
      const check = el("input");
      check.type = "checkbox";
      check.checked = share.restrictDownload;
      check.onchange = async () => {
        try {
          await api.createGroupShare(node.id, share.groupId, share.role,
            check.checked);
          await updated("Akses grup diperbarui.");
        } catch (e) { fail(e); render(); }
      };
      lab.append(check, el("span", "", "Batasi unduh"));
      controls.append(lab);
    }
    row.append(controls);
    return row;
  }

  function generalSection(): HTMLElement {
    const section = el("div", "share-section general-access");
    section.append(el("div", "section-title", "Akses umum"));
    const row = el("div", "share-row");
    const modeIcon = el("div", "mini-avatar",
      icon(generalMode === "anyone" ? "globe" : "lock", 18));
    const who = el("div", "who");
    const mode = el("select", "perm-select mode-select");
    mode.innerHTML =
      `<option value="restricted">Terbatas</option>` +
      `<option value="anyone">Siapa pun yang punya link</option>`;
    mode.value = generalMode;
    mode.setAttribute("aria-label", "Akses umum");
    who.append(mode, el("div", "un",
      generalMode === "anyone"
        ? "Siapa pun yang punya link bisa membuka item ini."
        : "Hanya orang yang diberi akses yang bisa membuka item ini."));
    row.append(modeIcon, who);
    section.append(row);
    mode.onchange = () => {
      const next = mode.value as "restricted" | "anyone";
      if (next === "restricted" && bundle?.links.length) {
        confirmDialog("Batasi akses?",
          "Semua link aktif untuk item ini akan dicabut. " +
          "Orang yang hanya punya link tidak bisa membuka lagi.",
          "Cabut semua link", async () => {
            try {
              for (const link of bundle?.links ?? []) await api.deleteLink(link.id);
              knownLinks.delete(node.id);
              createdUrl = "";
              generalMode = "restricted";
              await updated("Akses dibatasi.");
            } catch (e) { fail(e); render(); }
          }, true);
        mode.value = generalMode;
        return;
      }
      generalMode = next;
      render();
    };

    if (generalMode === "anyone") {
      section.append(linkForm());
      for (const link of bundle?.links ?? []) section.append(linkRow(link));
      if (createdUrl) section.append(createdLinkBox());
    }
    return section;
  }

  function linkForm(): HTMLElement {
    const form = el("div", "link-form");
    const role = roleSelect(newLinkRole);
    role.setAttribute("aria-label", "Peran pemegang link baru");
    role.onchange = () => { newLinkRole = role.value as ShareRole; };
    const labelInput = el("input", "text-input");
    labelInput.placeholder = "Label link (opsional)";
    labelInput.setAttribute("aria-label", "Label link");
    const expiry = el("input", "text-input");
    expiry.type = "date";
    expiry.setAttribute("aria-label", "Tanggal kedaluwarsa link");
    const restrictLab = el("label", "check-row small");
    const restrict = el("input");
    restrict.type = "checkbox";
    restrictLab.append(restrict, el("span", "", "Batasi unduh"));
    const createBtn = el("button", "btn filled", "Buat link");
    createBtn.onclick = async () => {
      if (createBtn.disabled) return;
      createBtn.disabled = true;
      try {
        const expiresAt = expiry.value
          ? Math.floor(new Date(`${expiry.value}T23:59:59`).getTime() / 1000)
          : undefined;
        const { token } = await api.createLink(node.id, {
          role: role.value as ShareRole,
          label: labelInput.value.trim() || undefined,
          restrictDownload: restrict.checked,
          expiresAt,
        });
        createdUrl = publicPageUrl(token);
        knownLinks.set(node.id, createdUrl);
        await updated("Link dibuat.");
      } catch (e) { fail(e); createBtn.disabled = false; }
    };
    const grid = el("div", "link-form-grid");
    grid.append(role, labelInput, expiry);
    form.append(grid, restrictLab, createBtn);
    return form;
  }

  function createdLinkBox(): HTMLElement {
    const box = el("div", "created-link");
    const input = el("input", "text-input");
    input.value = createdUrl;
    input.readOnly = true;
    input.setAttribute("aria-label", "Link yang baru dibuat");
    input.onclick = () => input.select();
    const copyBtn = el("button", "btn filled",
      `${icon("link", 18)}<span>Salin link</span>`);
    copyBtn.onclick = async () => {
      toast(await copyText(createdUrl) ? "Link disalin." : "Gagal menyalin link.");
    };
    box.append(input, copyBtn);
    return box;
  }

  function linkRow(link: ShareLink): HTMLElement {
    const row = el("div", "share-row link-row");
    const meta = [
      link.expiresAt ? `kedaluwarsa ${humanDate(link.expiresAt)}` : "tanpa kedaluwarsa",
      `dibuat ${humanDate(link.createdAt)}`,
    ].join(" · ");
    row.innerHTML =
      `<div class="mini-avatar">${icon("link", 18)}</div>
       <div class="who"><div class="nm">${esc(link.label || "Link tanpa label")}</div>
       <div class="un">${esc(meta)}</div></div>`;
    const controls = el("div", "share-controls");
    const select = roleSelect(link.role);
    select.setAttribute("aria-label", "Peran pemegang link");
    select.onchange = async () => {
      try {
        await api.patchLink(link.id, { role: select.value as ShareRole });
        await updated("Akses diperbarui.");
      } catch (e) { fail(e); render(); }
    };
    const restrictLab = el("label", "check-row small");
    const restrict = el("input");
    restrict.type = "checkbox";
    restrict.checked = link.restrictDownload;
    restrict.onchange = async () => {
      try {
        await api.patchLink(link.id, { restrictDownload: restrict.checked });
        await updated("Akses diperbarui.");
      } catch (e) { fail(e); render(); }
    };
    restrictLab.append(restrict, el("span", "", "Batasi unduh"));
    const revoke = el("button", "btn text small danger-text", "Cabut");
    revoke.onclick = () => confirmDialog("Cabut link?",
      `Link "${link.label || "tanpa label"}" berhenti berlaku. ` +
      "Siapa pun yang hanya punya link ini tidak bisa membuka lagi.",
      "Cabut link", async () => {
        try {
          await api.deleteLink(link.id);
          if (!bundle?.links.some((l) => l.id !== link.id)) {
            knownLinks.delete(node.id);
            createdUrl = "";
          }
          await updated("Link dicabut.");
        } catch (e) { fail(e); }
      }, true);
    controls.append(select, restrictLab, revoke);
    row.append(controls);
    return row;
  }

  function settingsSection(): HTMLElement {
    const section = el("div", "share-section share-settings");
    if (node.role !== "owner" || !bundle) return section;
    section.append(el("div", "section-title",
      `${icon("settings", 18)}<span>Pengaturan</span>`));
    const make = (
      label: string, checked: boolean,
      patch: (value: boolean) => Promise<unknown>,
    ) => {
      const lab = el("label", "check-row");
      const check = el("input");
      check.type = "checkbox";
      check.checked = checked;
      check.onchange = async () => {
        try {
          await patch(check.checked);
          await updated("Pengaturan diperbarui.");
        } catch (e) { fail(e); render(); }
      };
      lab.append(check, el("span", "", esc(label)));
      return lab;
    };
    section.append(
      make("Batasi unduh, cetak, dan salin untuk penonton dan pengomentari",
        bundle.settings.restrictDownload,
        (v) => api.patchSettings(node.id, { restrictDownload: v })),
      make("Editor boleh mengubah izin dan berbagi",
        bundle.settings.allowEditorShare,
        (v) => api.patchSettings(node.id, { allowEditorShare: v })),
    );
    return section;
  }

  const actions = el("div", "dialog-actions share-actions");
  const copyBtn = el("button", "btn text",
    `${icon("link", 18)}<span>Salin link</span>`);
  copyBtn.onclick = async () => {
    if (createdUrl) {
      toast(await copyText(createdUrl) ? "Link disalin." : "Gagal menyalin link.");
      return;
    }
    generalMode = "anyone";
    render();
    body.querySelector(".general-access")?.scrollIntoView({ block: "nearest" });
    toast("Buat link dulu, lalu salin dari kotak link.");
  };
  const doneBtn = el("button", "btn filled", "Selesai");
  doneBtn.onclick = close;
  actions.append(copyBtn, doneBtn);
  root.append(actions);

  body.append(el("p", "muted", "Memuat akses..."));
  load().catch(fail);
  setTimeout(() => {
    body.querySelector<HTMLInputElement>("#share-add-input")?.focus();
  }, 0);
}
