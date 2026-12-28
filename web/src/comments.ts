import { humanDate, type DriveComment } from "./api";
import { initials } from "./dialogs";
import { el, esc, toast } from "./ui";

export interface CommentsOptions {
  load: () => Promise<DriveComment[]>;
  canComment: boolean;

  post?: (body: string, guestName: string) => Promise<DriveComment>;
  guestNameField?: boolean;
}

export function commentsSection(options: CommentsOptions): HTMLElement {
  const section = el("div", "comments");
  const list = el("div", "comment-list");
  section.append(list);

  const paint = (comments: DriveComment[]) => {
    list.innerHTML = "";
    if (!comments.length) {
      list.append(el("p", "muted", "Belum ada komentar."));
      return;
    }
    for (const comment of comments) {
      const row = el("div", "comment-row",
        `<div class="mini-avatar">${esc(initials(comment.authorName))}</div>
         <div class="comment-main">
           <div class="comment-head"><b>${esc(comment.authorName)}</b>
           <span class="muted">${esc(humanDate(comment.createdAt))}</span></div>
           <p class="comment-body">${esc(comment.body)}</p>
         </div>`);
      list.append(row);
    }
  };

  const reload = async () => {
    try {
      paint(await options.load());
    } catch (e) {
      list.innerHTML = "";
      list.append(el("p", "error-text", esc((e as Error).message)));
    }
  };
  list.append(el("p", "muted", "Memuat komentar..."));
  void reload();

  if (options.canComment && options.post) {
    const form = el("form", "comment-form");
    let guest: HTMLInputElement | null = null;
    if (options.guestNameField) {
      guest = el("input", "text-input");
      guest.placeholder = "Nama kamu (opsional)";
      guest.maxLength = 80;
      guest.setAttribute("aria-label", "Nama tamu");
      form.append(guest);
    }
    const area = el("textarea", "text-input comment-input");
    area.placeholder = "Tambah komentar";
    area.rows = 2;
    area.required = true;
    area.setAttribute("aria-label", "Isi komentar");
    const submit = el("button", "btn filled small", "Kirim");
    submit.type = "submit";
    const actions = el("div", "comment-actions");
    actions.append(submit);
    form.append(area, actions);
    let busy = false;
    form.onsubmit = async (e) => {
      e.preventDefault();
      const body = area.value.trim();
      if (!body || busy) return;
      busy = true;
      submit.disabled = true;
      submit.textContent = "Memproses...";
      try {
        await options.post!(body, guest?.value.trim() ?? "");
        area.value = "";
        await reload();
        toast("Komentar ditambahkan.");
      } catch (ex) {
        toast((ex as Error).message, true);
      } finally {
        busy = false;
        submit.disabled = false;
        submit.textContent = "Kirim";
      }
    };
    section.append(form);
  }
  return section;
}
