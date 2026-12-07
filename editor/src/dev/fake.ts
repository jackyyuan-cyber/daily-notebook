// `bun run dev:web` in a plain browser: a stand-in for the MyGo runtime and
// the Go services the page calls, so the editor can be tried without the app.
// Notes live in this browser's localStorage; files, link previews and sync
// are not there. Only development builds load this.
//
//   ?doc=note (a sample note) or ?doc=journal (today's, the default)
//   __dnDev.show({ theme: "dark", layout: "glass", wide: true, outline: true })
//   __dnDev.emit("quickNote", "一个想法")   (Go's events: flushDocs, docReplaced …)
import type { AttachmentInput, EditorDoc, MediaRow, Note, NoteContentPatch, Tab } from "../mygo";
import { today } from "../lib/date";

type Listener = (payload: never) => void;

const KEY = "dn-dev-store";
interface Data {
  notes: Record<string, Note>;
  attachments: Record<string, AttachmentInput & { id: string }>;
}
const data: Data = JSON.parse(localStorage.getItem(KEY) ?? "null") ?? { notes: {}, attachments: {} };
const persist = () => localStorage.setItem(KEY, JSON.stringify(data));
const id = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 8);

function blank(noteId: string, kind: "note" | "journal", date: string | null): Note {
  const t = Date.now();
  return {
    id: noteId,
    kind,
    title: "",
    snippet: "",
    folder_id: null,
    journal_date: date,
    pinned: 0,
    tags: "",
    thumb: null,
    image_count: 0,
    chars: 0,
    updated_at: t,
    created_at: t,
    content: "",
    plain: "",
    open_tasks: "[]",
    deleted_at: null,
  };
}

const sample = "dev-sample";
if (!data.notes[sample]) {
  data.notes[sample] = { ...blank(sample, "note", null), title: "示例笔记" };
  persist();
}

const dark = matchMedia("(prefers-color-scheme: dark)").matches;
const kind = new URLSearchParams(location.search).get("doc") === "note" ? "note" : "journal";
let doc: EditorDoc = {
  pane: "main",
  kind,
  id: kind === "note" ? sample : undefined,
  date: kind === "journal" ? today() : undefined,
  primary: true,
  theme: dark ? "dark" : "light",
  accent: "amber",
  layout: "console",
  wide: false,
  outline: false,
  focus: false,
  autoLocalize: true,
};

const listeners = new Map<string, Set<Listener>>();
function emit(name: string, payload: unknown) {
  for (const l of listeners.get(name) ?? []) (l as (p: unknown) => void)(payload);
}
function showDoc(patch: Partial<EditorDoc>) {
  doc = { ...doc, ...patch };
  emit("editorShow", doc);
}

const services: Record<string, (...args: never[]) => unknown> = {
  "Editor.Doc": () => doc,
  "Editor.OpenNote": (noteId: string) => showDoc({ kind: "note", id: noteId, date: undefined }),
  "Editor.OpenJournal": (date: string) => showDoc({ kind: "journal", date, id: undefined }),
  "Editor.SetWide": (on: boolean) => showDoc({ wide: on }),
  "Editor.SetOutline": (on: boolean) => showDoc({ outline: on }),
  "Editor.NoteGone": (noteId: string) => doc.id === noteId && showDoc({ kind: "", id: undefined }),
  "Editor.OpenSplit": (t: Tab) => console.info("[dev] open split", t),

  "Store.GetNote": (noteId: string) => data.notes[noteId] ?? null,
  "Store.FindJournal": (date: string) =>
    Object.values(data.notes).find((n) => n.kind === "journal" && n.journal_date === date && !n.deleted_at) ?? null,
  "Store.EnsureJournal": (date: string) => {
    const noteId = `j-${date}`;
    const n = data.notes[noteId];
    if (!n || n.deleted_at) data.notes[noteId] = blank(noteId, "journal", date);
    persist();
    return noteId;
  },
  "Store.SaveNoteContent": (noteId: string, p: NoteContentPatch) => update(noteId, {
    ...(p.title !== undefined ? { title: p.title } : {}),
    content: p.content,
    plain: p.plain,
    tags: p.tags.join(" "),
    open_tasks: JSON.stringify(p.openTasks),
  }),
  "Store.SetNoteTitle": (noteId: string, title: string) => update(noteId, { title }),
  "Store.SetNotePinned": (noteId: string, pinned: boolean) => update(noteId, { pinned: pinned ? 1 : 0 }),
  "Store.MoveNote": (noteId: string, folderId: string | null) => update(noteId, { folder_id: folderId }),
  "Store.TrashNote": (noteId: string) => update(noteId, { deleted_at: Date.now() }),
  "Store.RestoreNote": (noteId: string) => update(noteId, { deleted_at: null }),
  "Store.DiscardIfEmpty": () => false,
  "Store.ListFolders": () => ({ roots: [], flat: [] }),
  "Store.GetShare": () => null,
  "Store.SaveAttachment": (a: AttachmentInput) => {
    const attId = id();
    data.attachments[attId] = { ...a, id: attId };
    persist();
    return attId;
  },
  "Store.GetAttachment": (attId: string) => data.attachments[attId] ?? null,
  "Store.SaveMedia": (m: MediaRow) => console.info("[dev] media", m),

  "Cloud.Settings": () => ({ provider: "" }),
};

function update(noteId: string, patch: Partial<Note>) {
  const n = data.notes[noteId];
  if (n) data.notes[noteId] = { ...n, ...patch, updated_at: Date.now() };
  persist();
}

const quiet = new Set(["Editor.Report", "Editor.Flushed", "Editor.Focus", "Editor.ImportLegacy", "Editor.Changed"]);

async function callWith(method: string, args: unknown[]) {
  const fn = services[method];
  if (fn) return (fn as (...a: unknown[]) => unknown)(...args);
  if (quiet.has(method)) return null;
  if (method.startsWith("Editor.")) {
    console.info(`[dev] ${method}`, ...args);
    return null;
  }
  throw new Error(`浏览器预览里没有 ${method}`);
}

export function install() {
  const g = globalThis as Record<string, unknown>;
  g.__dnFake = true;
  g.__dnDev = { show: showDoc, emit, data };
  g.mygo = {
    call: (method: string, ...args: unknown[]) => callWith(method, args),
    callWith: (method: string, args: unknown[]) => callWith(method, args),
    on(name: string, l: Listener) {
      if (!listeners.has(name)) listeners.set(name, new Set());
      listeners.get(name)!.add(l);
      return () => listeners.get(name)!.delete(l);
    },
    once(name: string, l: Listener) {
      const off = (g.mygo as { on(n: string, l: Listener): () => void }).on(name, ((p: never) => {
        off();
        l(p);
      }) as Listener);
      return off;
    },
  };
}
