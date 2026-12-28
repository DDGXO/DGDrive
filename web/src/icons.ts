const paths: Record<string, string> = {
  plus: "M12 5v14M5 12h14",
  search: "M11 5a6 6 0 1 0 0 12 6 6 0 0 0 0-12Zm4.5 10.5L21 21",
  menu: "M4 7h16M4 12h16M4 17h16",
  grid: "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z",
  list: "M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01",
  sort: "M7 5v14m0 0-3.5-3.5M7 19l3.5-3.5M17 19V5m0 0 3.5 3.5M17 5l-3.5 3.5",
  chevronRight: "m9 6 6 6-6 6",
  chevronDown: "m6 9 6 6 6-6",
  dots: "M12 5h.01M12 12h.01M12 19h.01",
  x: "M6 6l12 12M18 6L6 18",
  upload: "M12 16V5m0 0-4 4m4-4 4 4M4 19h16",
  download: "M12 5v11m0 0 4-4m-4 4-4-4M4 19h16",
  share: "M8.5 12.5 15.5 16M15.5 8 8.5 11.5M6 12a2.5 2.5 0 1 0 0 .01M18 6a2.5 2.5 0 1 0 0 .01M18 18a2.5 2.5 0 1 0 0 .01",
  trash: "M4 7h16M9 7V5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2m3 0-1 13a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1L6 7m4 4v6m4-6v6",
  restore: "M4 10a8 8 0 1 1 2 6M4 16v-6h6",
  pencil: "M16.5 4.5a2.1 2.1 0 0 1 3 3L8 19l-4 1 1-4Z",
  move: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z",
  clock: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Zm0-13v5l3.5 2",
  users: "M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7Zm-5.5 9a5.5 5.5 0 0 1 11 0M16.5 4.6a3.5 3.5 0 0 1 0 6.3M17.8 15.2A5.5 5.5 0 0 1 20.5 20",
  cloud: "M7 18a4.5 4.5 0 0 1-.4-9A6 6 0 0 1 18.3 11 3.8 3.8 0 0 1 17.5 18Z",
  sun: "M12 17a5 5 0 1 0 0-10 5 5 0 0 0 0 10Zm0-15v2m0 16v2M2 12h2m16 0h2M4.9 4.9l1.4 1.4m11.4 11.4 1.4 1.4m0-14.2-1.4 1.4M6.3 17.7l-1.4 1.4",
  moon: "M20 14.5A8.5 8.5 0 1 1 9.5 4a7 7 0 0 0 10.5 10.5Z",
  logout: "M15 4h3a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-3M10 17l5-5-5-5m5 5H3",
  eye: "M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Zm9.5 2.8a2.8 2.8 0 1 0 0-5.6 2.8 2.8 0 0 0 0 5.6Z",
  check: "m4.5 12.5 5 5 10-11",
  alert: "M12 4 2.5 20h19Zm0 6v4m0 3h.01",
  arrowLeft: "M19 12H5m0 0 6-6m-6 6 6 6",
  arrowRight: "M5 12h14m0 0-6-6m6 6-6 6",
  folderPlus: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Zm9 5v6m-3-3h6",
  info: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Zm0-13h.01M12 11v6",
  link: "M10 14a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-1.7 1.7M14 10a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l1.7-1.7",
  comment: "M21 12a8 8 0 0 1-8 8H4l2-3a8 8 0 1 1 15-5Z",
  eyeOff: "M3 3l18 18M10.6 5.2A9.8 9.8 0 0 1 12 5c6 0 9.5 7 9.5 7a17 17 0 0 1-2.7 3.4M6.6 6.9A16.4 16.4 0 0 0 2.5 12S6 19 12 19c1.5 0 2.9-.4 4.1-1M9.9 9.9a2.8 2.8 0 0 0 4 4",
  lock: "M6 11V8a6 6 0 0 1 12 0v3M5 11h14v10H5Zm7 4v3",
  globe: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Zm-9-9h18M12 3c2.5 2.6 3.8 5.7 3.8 9S14.5 18.4 12 21c-2.5-2.6-3.8-5.7-3.8-9S9.5 5.6 12 3Z",
  settings: "M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6Zm7.4 3a8.6 8.6 0 0 0 0-2l2-1.6-2-3.4-2.4 1a8.6 8.6 0 0 0-1.7-1L14.9 3h-4l-.4 2.6a8.6 8.6 0 0 0-1.7 1l-2.4-1-2 3.4L6.4 11a8.6 8.6 0 0 0 0 2l-2 1.6 2 3.4 2.4-1a8.6 8.6 0 0 0 1.7 1l.4 2.6h4l.4-2.6a8.6 8.6 0 0 0 1.7-1l2.4 1 2-3.4Z",
};

export function icon(name: string, size = 22): string {
  const d = paths[name] ?? "";
  return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${d}"/></svg>`;
}

export function logoMark(size = 34): string {
  return `<svg width="${size}" height="${size}" viewBox="0 0 256 256" aria-hidden="true">
    <path fill="#5EA9FF" d="M128 24 L232 76 L128 128 L24 76 Z"/>
    <path fill="#1B74E4" d="M24 108 L128 160 L232 108 L232 140 L128 192 L24 140 Z"/>
    <path fill="#0B4FB3" d="M24 156 L128 208 L232 156 L232 188 L128 240 L24 188 Z"/>
  </svg>`;
}

export function folderIcon(size = 24): string {
  return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" aria-hidden="true">
    <path fill="#a8c7fa" d="M3 6.5A1.5 1.5 0 0 1 4.5 5h4.2c.5 0 1 .2 1.3.6L11.6 7.5h7.9A1.5 1.5 0 0 1 21 9v8.5a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5Z"/>
    <path fill="#7cacf8" d="M3 9.5h18v8A1.5 1.5 0 0 1 19.5 19h-15A1.5 1.5 0 0 1 3 17.5Z"/>
  </svg>`;
}

interface FileKind { label: string; color: string; }

export function fileKind(name: string, mime = ""): FileKind {
  const ext = name.includes(".") ? name.split(".").pop()!.toLowerCase() : "";
  if (mime.startsWith("image/") || ["png", "jpg", "jpeg", "gif", "webp", "svg", "bmp"].includes(ext))
    return { label: "IMG", color: "#d93025" };
  if (ext === "pdf" || mime === "application/pdf") return { label: "PDF", color: "#d93025" };
  if (["doc", "docx", "odt", "rtf"].includes(ext)) return { label: "DOC", color: "#1a73e8" };
  if (["xls", "xlsx", "csv", "ods"].includes(ext)) return { label: "XLS", color: "#188038" };
  if (["ppt", "pptx", "odp"].includes(ext)) return { label: "PPT", color: "#e8710a" };
  if (["zip", "rar", "7z", "tar", "gz", "xz"].includes(ext)) return { label: "ZIP", color: "#5f6368" };
  if (mime.startsWith("video/") || ["mp4", "mkv", "webm", "mov"].includes(ext))
    return { label: "VID", color: "#9334e6" };
  if (mime.startsWith("audio/") || ["mp3", "wav", "flac", "ogg"].includes(ext))
    return { label: "AUD", color: "#e8710a" };
  if (["js", "ts", "go", "py", "rs", "c", "cpp", "java", "html", "css", "json", "sh"].includes(ext))
    return { label: "DEV", color: "#00838f" };
  if (["txt", "md", "log"].includes(ext) || mime.startsWith("text/"))
    return { label: "TXT", color: "#5f6368" };
  const label = ext.slice(0, 4).toUpperCase();

  return { label: /^[A-Z0-9]{1,4}$/.test(label) ? label : "FILE", color: "#5f6368" };
}

export function fileIcon(name: string, mime = "", size = 24): string {
  const k = fileKind(name, mime);
  const label = /^[A-Z0-9]{1,4}$/.test(k.label) ? k.label : "FILE";
  const w = Math.round(size * 0.82);
  return `<svg width="${w}" height="${size}" viewBox="0 0 40 48" aria-hidden="true">
    <path fill="#fff" stroke="#dadce0" d="M6 2h19l9 9v33a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Z"/>
    <path fill="#e8eaed" d="M25 2l9 9h-9Z"/>
    <rect x="8" y="29" width="24" height="11" rx="2" fill="${k.color}"/>
    <text x="20" y="37.5" text-anchor="middle" font-size="7.5" font-weight="700" fill="#fff" font-family="Roboto, sans-serif">${label}</text>
  </svg>`;
}
