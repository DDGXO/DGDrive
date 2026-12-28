import {
  api, canEditNode, type DriveNode, type MfaState, type User,
  type UserMount,
} from "./api";
import { renderAdmin } from "./adminView";
import { renderAuth } from "./authView";
import { closeDetailPanel, renderDetailPanel } from "./detailPanel";
import { confirmDialog, newFolderDialog } from "./dialogs";
import {
  clearSelection, renderFiles, selectedNodes, type FilesContext,
} from "./filesView";
import { wireDragDrop, wireShortcuts } from "./interactions";
import { icon } from "./icons";
import { mountWritable, newMountFolder, renderMount, uploadMountFiles } from "./mountView";
import { renderPublic } from "./publicView";
import { buildShell } from "./shellView";
import { renderMfaGate } from "./totpView";
import {
  viewTitles, type AdminTab, type AppState, type Layout,
  type SearchType, type SortKey, type View,
} from "./state";
import { el, esc, showMenu, toast } from "./ui";
import { enqueueUploads } from "./upload";

const app = document.getElementById("app")!;

function publicToken(): string {
  const match = location.hash.match(/^#\/s\/(.+)$/);
  return match ? decodeURIComponent(match[1]!) : "";
}

async function boot(): Promise<void> {
  const token = publicToken();
  if (token) {
    await renderPublic(app, token);
    return;
  }

  const returnTo = location.hash && location.hash !== "#/" ? location.hash : "";
  const enter = (user: User, mfa?: MfaState) => {
    if (mfa?.pending) {
      renderMfaGate(app, user, mfa, (verified) => enter(verified));
      return;
    }
    if (returnTo) history.replaceState(null, "", returnTo);
    if (publicToken()) void renderPublic(app, publicToken());
    else renderApp(user);
  };
  try {
    const status = await api.status();
    if (status.user) {
      enter(status.user, status.mfa);
    } else {
      renderAuth(app, status.setupRequired, enter, {
        setupTokenRequired: status.setupTokenRequired,
        dataDir: status.dataDir,
        canChooseDataDir: status.canChooseDataDir,
      });
    }
  } catch {
    app.innerHTML = `<div class="auth-wrap"><div class="auth-panel">
      <div class="auth-form"><h1>Tidak bisa terhubung</h1>
      <p class="auth-alt">Server drive tidak menjawab. Coba muat ulang halaman.</p>
      </div></div></div>`;
  }
}

addEventListener("hashchange", () => {
  if (publicToken()) {
    void renderPublic(app, publicToken());
  } else if (app.querySelector(".public-shell")) {
    location.reload();
  }
});

function renderApp(user: User): void {
  const state: AppState = {
    user,
    view: "my",
    folderId: "",
    folder: null,
    breadcrumb: [],
    nodes: [],
    selectedIds: new Set(),
    anchorId: "",
    detailId: "",
    searchQuery: "",
    searchType: "all",
    sortKey: "name",
    sortDir: 1,
    layout: (localStorage.getItem("drive-layout") as Layout) || "grid",
    mounts: [], mount: null, mountPath: "", mountEntries: [],
    adminTab: "users",
  };
  const adminHash = location.hash.match(/^#\/admin(?:\/(\w+))?$/);
  if (user.isAdmin && adminHash) {
    state.view = "admin";
    const tab = adminHash[1] as AdminTab | undefined;
    if (tab && ["users", "groups", "mounts", "health", "policy"].includes(tab)) {
      state.adminTab = tab;
    }
  }
  app.innerHTML = "";
  const shell = el("div", "app-shell");
  const fileInput = el("input");
  fileInput.type = "file";
  fileInput.multiple = true;
  fileInput.style.display = "none";
  document.body.append(fileInput);

  const canWriteHere = (): boolean =>
    state.view === "my" ||
    (state.view === "mount" && state.mount !== null &&
      mountWritable(state.mount)) ||
    (state.view === "folder" && state.folder !== null &&
      canEditNode(state.folder));
  const mountCtx = {
    state,
    navigate: (path: string) => { state.mountPath = path; void refresh(); },
    refresh: () => refresh(),
  };

  const openNewMenu = (x: number, y: number) => {
    showMenu(x, y, [
      { label: "Folder baru", icon: "folderPlus", onClick: () => {
          if (!canWriteHere()) { toast("Folder ini hanya bisa dibaca.", true); return; }
          if (state.view === "mount") newMountFolder(mountCtx);
          else newFolderDialog(state.folderId, () => void refresh());
        } },
      { label: "Unggah file", icon: "upload", onClick: () => {
          if (!canWriteHere()) { toast("Folder ini hanya bisa dibaca.", true); return; }
          fileInput.click();
        } },
    ]);
  };
  const { topbar, sidebar, scrim, searchInput, navButtons, paintStorage } =
    buildShell(user, (view) => navigate(view), openNewMenu);

  const main = el("main", "main");
  const mainHead = el("div", "main-head");
  const crumbs = el("nav", "crumbs");
  const emptyTrashBtn = el("button", "sort-btn", "Kosongkan sampah");
  emptyTrashBtn.style.display = "none";
  emptyTrashBtn.onclick = () => confirmDialog(
    "Kosongkan sampah?",
    "Semua item di sampah akan dihapus permanen dan tidak bisa dipulihkan.",
    "Kosongkan sampah", async () => {
      try { await api.emptyTrash(); toast("Sampah dikosongkan."); await refresh(); }
      catch (e) { toast((e as Error).message, true); }
    }, true);
  const searchFilter = el("select", "perm-select search-filter");
  searchFilter.setAttribute("aria-label", "Filter tipe hasil pencarian");
  searchFilter.innerHTML = `
    <option value="all">Semua tipe</option>
    <option value="folder">Folder</option>
    <option value="image">Gambar</option>
    <option value="document">Dokumen</option>
    <option value="video">Video</option>
    <option value="audio">Audio</option>
    <option value="other">Lainnya</option>`;
  searchFilter.style.display = "none";
  searchFilter.onchange = () => {
    state.searchType = searchFilter.value as SearchType;
    state.selectedIds.clear();
    paintFiles();
  };
  const sortBtn = el("button", "sort-btn");
  const paintSort = () => {
    const labels: Record<SortKey, string> = {
      name: "Nama", modified: "Terakhir diubah", size: "Ukuran",
    };
    sortBtn.innerHTML = `${icon("sort", 18)}<span>${labels[state.sortKey]}</span>`;
  };
  paintSort();
  sortBtn.onclick = () => {
    const r = sortBtn.getBoundingClientRect();
    const pick = (key: SortKey) => () => {
      if (state.sortKey === key) state.sortDir = state.sortDir === 1 ? -1 : 1;
      else { state.sortKey = key; state.sortDir = 1; }
      paintSort();
      paintFiles();
    };
    showMenu(r.left - 120, r.bottom + 6, [
      { header: "Urutkan berdasarkan", label: "" },
      { label: "Nama", icon: state.sortKey === "name" ? "check" : undefined, onClick: pick("name") },
      { label: "Terakhir diubah", icon: state.sortKey === "modified" ? "check" : undefined, onClick: pick("modified") },
      { label: "Ukuran", icon: state.sortKey === "size" ? "check" : undefined, onClick: pick("size") },
    ]);
  };
  const toggle = el("div", "view-toggle");
  const listBtn = el("button", "", icon("list", 20));
  listBtn.title = "Tampilan daftar";
  const gridBtn = el("button", "", icon("grid", 20));
  gridBtn.title = "Tampilan kisi";
  const paintToggle = () => {
    listBtn.classList.toggle("active", state.layout === "list");
    gridBtn.classList.toggle("active", state.layout === "grid");
  };
  const setLayout = (layout: Layout) => {
    state.layout = layout;
    localStorage.setItem("drive-layout", layout);
    paintToggle();
    paintFiles();
  };
  listBtn.onclick = () => setLayout("list");
  gridBtn.onclick = () => setLayout("grid");
  paintToggle();
  toggle.append(listBtn, gridBtn);
  mainHead.append(crumbs, emptyTrashBtn, searchFilter, sortBtn, toggle);
  const trashNote = el("div", "trash-note",
    "Item di sampah dihapus permanen otomatis setelah 30 hari. " +
    "Sampai saat itu item tetap dihitung ke kuota.");
  trashNote.style.display = "none";
  const filesScroll = el("div", "files-scroll");
  main.append(mainHead, trashNote, filesScroll);

  const detailPanel = el("aside", "detail-panel");
  const fab = el("button", "fab", `${icon("plus", 22)}<span>Baru</span>`);
  fab.onclick = () => {
    const r = fab.getBoundingClientRect();
    openNewMenu(r.left - 120, r.top - 120);
  };

  const bodyRow = el("div", "body-row");
  bodyRow.append(sidebar, main, detailPanel);
  shell.append(topbar, bodyRow, fab);
  app.append(shell, scrim);

  const locationLabel = (): string => {
    if (state.view === "folder") {
      return state.breadcrumb.map((c) => c.name).join(" / ") || "Drive saya";
    }
    return viewTitles[state.view] ?? "Drive saya";
  };
  const openDetail = (node: DriveNode) => {
    state.detailId = node.id;
    renderDetailPanel(detailPanel, node, {
      locationLabel: locationLabel(),
      onClose: () => {
        state.detailId = "";
        closeDetailPanel(detailPanel);
      },
      onChanged: () => void refresh(),
    });
  };
  const ctx: FilesContext = {
    state,
    refresh,
    openFolder: (node: DriveNode) => {
      state.view = "folder";
      state.folderId = node.id;
      state.selectedIds.clear();
      state.detailId = "";
      closeDetailPanel(detailPanel);
      void refresh();
    },
    onSelectionChange: () => {
      const chosen = selectedNodes(ctx);
      if (chosen.length === 1 && state.detailId) openDetail(chosen[0]!);
    },
    openDetail,
    openMount: (mount: UserMount) => {
      state.view = "mount";
      state.mount = mount;
      state.mountPath = "";
      state.nodes = [];
      state.selectedIds.clear();
      state.detailId = "";
      closeDetailPanel(detailPanel);
      void refresh();
    },
  };

  function paintCrumbs(): void {
    crumbs.innerHTML = "";
    sortBtn.style.display = state.view === "admin" ? "none" : "";
    toggle.style.display = state.view === "admin" ? "none" : "";
    if (state.view === "admin") fab.style.setProperty("display", "none", "important");
    else fab.style.removeProperty("display");
    if (state.view === "admin" || state.view === "mount") {
      const root = el("button", "crumb", "Drive saya");
      root.onclick = () => navigate("my");
      crumbs.append(root);
      const sep = () => crumbs.append(
        el("span", "crumb-sep", icon("chevronRight", 18)));
      if (state.view === "admin") {
        sep();
        crumbs.append(el("button", "crumb current", "Panel admin"));
      } else if (state.mount) {
        sep();
        const mountBtn = el("button",
          "crumb" + (state.mountPath ? "" : " current"), esc(state.mount.name));
        mountBtn.onclick = () => { state.mountPath = ""; void refresh(); };
        crumbs.append(mountBtn);
        const segments = state.mountPath ? state.mountPath.split("/") : [];
        segments.forEach((segment, i) => {
          sep();
          const btn = el("button",
            "crumb" + (i === segments.length - 1 ? " current" : ""),
            esc(segment));
          btn.onclick = () => {
            state.mountPath = segments.slice(0, i + 1).join("/");
            void refresh();
          };
          crumbs.append(btn);
        });
      }
      emptyTrashBtn.style.display = "none";
      trashNote.style.display = "none";
      searchFilter.style.display = "none";
      navButtons.forEach((btn, view) => {
        btn.classList.toggle("active",
          state.view === view || (view === "my" && state.view === "mount"));
      });
      return;
    }
    const inSharedFolder = state.view === "folder" && state.folder?.role !== "owner";
    const rootLabel = inSharedFolder
      ? "Dibagikan ke saya"
      : viewTitles[state.view] ?? "Drive saya";
    const rootCrumb = el("button",
      "crumb" + (state.breadcrumb.length ? "" : " current"), esc(rootLabel));
    rootCrumb.onclick = () => navigate(inSharedFolder ? "shared" : "my");
    crumbs.append(rootCrumb);
    state.breadcrumb.forEach((crumb, i) => {
      crumbs.append(el("span", "crumb-sep", icon("chevronRight", 18)));
      const isLast = i === state.breadcrumb.length - 1;
      const btn = el("button", "crumb" + (isLast ? " current" : ""), esc(crumb.name));
      btn.onclick = () => {
        state.view = "folder";
        state.folderId = crumb.id;
        state.selectedIds.clear();
        void refresh();
      };
      crumbs.append(btn);
    });
    emptyTrashBtn.style.display =
      state.view === "trash" && state.nodes.length ? "" : "none";
    trashNote.style.display = state.view === "trash" ? "" : "none";
    searchFilter.style.display = state.view === "search" ? "" : "none";
    navButtons.forEach((btn, view) => {
      btn.classList.toggle("active",
        state.view === view ||
        (view === "my" && state.view === "folder" && state.folder?.role === "owner") ||
        (view === "shared" && state.view === "folder" && state.folder?.role !== "owner"));
    });
  }

  function paintFiles(): void {
    paintCrumbs();
    if (state.view === "admin") {
      renderAdmin(filesScroll, state.user, state.adminTab, (tab) => {
        state.adminTab = tab;
        history.replaceState(null, "", `#/admin/${tab}`);
        paintFiles();
      });
    } else if (state.view === "mount") {
      renderMount(filesScroll, mountCtx);
    } else {
      renderFiles(filesScroll, ctx);
    }
  }

  async function refresh(): Promise<void> {
    if (state.view === "admin") { paintFiles(); return; }
    try {
      if (state.view === "mount" && state.mount) {
        const resp = await api.mountList(state.mount.id, state.mountPath);
        state.mount = resp.mount;
        state.mountEntries = resp.entries;
        paintFiles();
        return;
      }
      const resp = state.view === "search"
        ? await api.search(state.searchQuery)
        : await api.list(state.view === "folder" ? "my" : state.view,
            state.view === "folder" ? state.folderId : undefined);
      state.nodes = resp.nodes;
      if (state.view === "my") {
        state.mounts = (await api.mounts().catch(() => ({ mounts: [] }))).mounts;
      }
      state.folder = resp.folder ?? null;
      state.breadcrumb = resp.breadcrumb ?? [];
      const alive = new Set(state.nodes.map((n) => n.id));
      state.selectedIds = new Set(
        [...state.selectedIds].filter((id) => alive.has(id)));
      if (state.detailId && !alive.has(state.detailId)) {
        state.detailId = "";
        closeDetailPanel(detailPanel);
      }
      const me = await api.me().catch(() => null);
      if (me) {
        state.user = me.user;
        paintStorage(state.user);
      }
      paintFiles();
      if (state.detailId) {
        const node = state.nodes.find((n) => n.id === state.detailId);
        if (node) openDetail(node);
      }
    } catch (e) {
      const err = e as { status?: number; message: string };
      if (err.status === 401 ||
          (err as { code?: string }).code === "mfa_required") {
        location.reload();
        return;
      }
      toast(err.message, true);
    }
  }

  function navigate(view: View): void {
    state.view = view;
    state.mount = null;
    state.mountPath = "";
    history.replaceState(null, "",
      view === "admin" ? `#/admin/${state.adminTab}` : "#/");
    state.folderId = "";
    state.breadcrumb = [];
    state.folder = null;
    state.selectedIds.clear();
    state.detailId = "";
    closeDetailPanel(detailPanel);
    if (view !== "search") searchInput.value = "";
    void refresh();
  }

  let searchTimer: number | undefined;
  searchInput.oninput = () => {
    clearTimeout(searchTimer);
    const q = searchInput.value.trim();
    searchTimer = window.setTimeout(() => {
      if (!q) {
        if (state.view === "search") navigate("my");
        return;
      }
      state.view = "search";
      state.searchQuery = q;
      state.breadcrumb = [];
      state.selectedIds.clear();
      void refresh();
    }, 300);
  };

  fileInput.onchange = () => {
    const files = [...(fileInput.files ?? [])];
    fileInput.value = "";
    if (state.view === "mount") uploadMountFiles(mountCtx, files);
    else void enqueueUploads(state.folderId, files, () => void refresh());
  };

  filesScroll.addEventListener("contextmenu", (e) => {
    const target = e.target as HTMLElement;
    if (target.closest(".card, .row, .selection-bar, button, a")) return;
    e.preventDefault();
    if (!canWriteHere()) return;
    showMenu(e.clientX, e.clientY, [
      { label: "Folder baru", icon: "folderPlus", onClick: () => {
          if (state.view === "mount") newMountFolder(mountCtx);
          else newFolderDialog(state.folderId, () => void refresh());
        } },
      { label: "Unggah file", icon: "upload",
        onClick: () => fileInput.click() },
    ]);
  });
  filesScroll.addEventListener("click", (e) => {
    const target = e.target as HTMLElement;
    if (target === filesScroll || target.classList.contains("grid")) {
      clearSelection(ctx);
    }
  });

  const interactions = {
    ctx,
    searchInput,
    canWriteHere,
    uploadFiles: (files: File[]) => {
      if (state.view === "mount") uploadMountFiles(mountCtx, files);
      else void enqueueUploads(state.folderId, files, () => void refresh());
    },
    paintFiles,
    detailOpen: () => state.detailId !== "",
    closeDetail: () => {
      state.detailId = "";
      closeDetailPanel(detailPanel);
    },
  };
  wireShortcuts(interactions);
  wireDragDrop(interactions);

  void refresh();
}

void boot();
