// The data the editor page reads and writes: the part of the old repo.ts the
// document needs, now a thin shim over the store Go owns (Store in
// gui/editorbridge_store.go), under the same names and shapes. Writes go
// through Go, so the window's lists refresh by themselves.
//
// Go returns null where repo.ts returned undefined, and bytes as base64.
import { Store, type Note as StoreNote } from "../mygo";
import { buildTree, type FolderRow, type FolderTree } from "../lib/folderTree";

export type { FolderNode as Folder, FolderTree } from "../lib/folderTree";

const orUndefined = <T>(v: T | null): T | undefined => v ?? undefined;

// ---------- Folders ----------

/** All live folders as a tree. Go repairs the links; the page rebuilds the tree from flat rows. */
export async function listFolders(): Promise<FolderTree> {
  const tree = await Store.listFolders();
  const rows: FolderRow[] = (tree?.flat ?? [])
    .filter((f) => f != null)
    .map((f) => ({ id: f.id, name: f.name, parent_id: f.parent_id, count: f.count }));
  return buildTree(rows);
}

// ---------- Notes & journal ----------

export type NoteKind = "note" | "journal";

export interface NoteSummary {
  id: string;
  kind: NoteKind;
  title: string;
  snippet: string;
  folder_id: string | null;
  journal_date: string | null;
  pinned: number;
  tags: string;
  /** "att:<id>" or an image URL: the note's first image. */
  thumb: string | null;
  image_count: number;
  /** Length of the plain text, a cheap stand-in for a word count in lists. */
  chars: number;
  updated_at: number;
  created_at: number;
}

export interface Note extends NoteSummary {
  content: string;
  plain: string;
  /** The JSON array of unchecked task texts. */
  open_tasks?: string;
  deleted_at: number | null;
}

const note = (n: StoreNote | null): Note | undefined => (n ? ({ ...n, kind: n.kind as NoteKind } as Note) : undefined);

export async function getNote(id: string): Promise<Note | undefined> {
  return note(await Store.getNote(id));
}

export async function findJournal(date: string): Promise<Note | undefined> {
  return note(await Store.findJournal(date));
}

/** The journal entry of a day, created on first write rather than on view. */
export function ensureJournal(date: string): Promise<string> {
  return Store.ensureJournal(date);
}

export interface NoteContentPatch {
  title?: string;
  content: string;
  plain: string;
  tags: string[];
  openTasks: string[];
}

export function saveNoteContent(id: string, patch: NoteContentPatch): Promise<void> {
  return Store.saveNoteContent(id, patch);
}

export function setNoteTitle(id: string, title: string): Promise<void> {
  return Store.setNoteTitle(id, title);
}

export function setNotePinned(id: string, pinned: boolean): Promise<void> {
  return Store.setNotePinned(id, pinned);
}

export function moveNote(id: string, folderId: string | null): Promise<void> {
  return Store.moveNote(id, folderId);
}

export function trashNote(id: string): Promise<void> {
  return Store.trashNote(id);
}

export function restoreNote(id: string): Promise<void> {
  return Store.restoreNote(id);
}

/** Removes a note left completely empty (no title, no text). */
export function discardIfEmpty(id: string): Promise<boolean> {
  return Store.discardIfEmpty(id);
}

// ---------- Shares ----------

export interface Share {
  /** The note's id. */
  id: string;
  slug: string;
  public: number;
  auto: number;
  /** The note's updated_at when it was last uploaded. */
  published_at: number | null;
  updated_at: number;
}

export async function getShare(noteId: string): Promise<Share | undefined> {
  return orUndefined(await Store.getShare(noteId));
}

// ---------- Attachments (images) ----------

export interface AttachmentInput {
  mime: string;
  data: Uint8Array;
  width: number;
  height: number;
}

export interface Attachment extends AttachmentInput {
  id: string;
}

export function toBase64(bytes: Uint8Array): string {
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

export function fromBase64(b64: string): Uint8Array<ArrayBuffer> {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return bytes;
}

export function saveAttachment(a: AttachmentInput): Promise<string> {
  return Store.saveAttachment({ mime: a.mime, data: toBase64(a.data), width: a.width, height: a.height });
}

export async function getAttachment(id: string): Promise<Attachment | undefined> {
  const a = await Store.getAttachment(id);
  return a ? { ...a, data: fromBase64(a.data ?? "") } : undefined;
}

// ---------- Media (videos and other files) ----------

export interface MediaRow {
  id: string;
  name: string;
  mime: string;
  file: string;
  size: number;
  width: number;
  height: number;
}

export function saveMedia(m: MediaRow): Promise<void> {
  return Store.saveMedia(m);
}
