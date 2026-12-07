// Folders dropped or pasted into a note: walked into a flat list of files,
// each directory that holds files introduced by a heading with its path.
// The files themselves are routed like any other file (images → image
// blocks, PDFs → viewers, the rest → attachment cards), except that text
// files (.md, .txt, .html) stay attachment cards instead of pouring their
// contents into the note.

/**
 * What insertFiles places, in order: a file dropped on its own, a file from
 * inside a folder, or a heading before a folder's files.
 */
export type Dropped = File | { fromFolder: File } | { heading: string };

export const FOLDER_LIMITS = { files: 200, depth: 8 };

// The parts of the FileSystem entry API (webkitGetAsEntry) used here; typed
// locally so tests can build fake trees.
export interface FsEntry {
  readonly isFile: boolean;
  readonly isDirectory: boolean;
  readonly name: string;
}
export interface FsFileEntry extends FsEntry {
  file(ok: (f: File) => void, fail?: (e: unknown) => void): void;
}
export interface FsDirEntry extends FsEntry {
  createReader(): { readEntries(ok: (batch: FsEntry[]) => void, fail?: (e: unknown) => void): void };
}

/** Finder litter and hidden files/folders (.DS_Store, .git, __MACOSX…). */
const ignored = (name: string) => name.startsWith(".") || name === "__MACOSX" || name === "Thumbs.db";

const byName = (a: FsEntry, b: FsEntry) => a.name.localeCompare(b.name, "zh-CN", { numeric: true });

function readAll(dir: FsDirEntry): Promise<FsEntry[]> {
  const reader = dir.createReader();
  const out: FsEntry[] = [];
  // readEntries hands back one batch per call (100 in Chromium); empty means done.
  return new Promise((resolve, reject) => {
    const more = () =>
      reader.readEntries((batch) => {
        if (!batch.length) return resolve(out);
        out.push(...batch);
        more();
      }, reject);
    more();
  });
}

const fileOf = (e: FsFileEntry) => new Promise<File>((resolve, reject) => e.file(resolve, reject));

export interface Expanded {
  items: Dropped[];
  /** files left out because of the file or depth limit */
  skipped: number;
  /** names of the dropped folders (for messages) */
  folders: string[];
}

/**
 * Expands dropped entries in drop order: plain files stay as they are; a
 * folder becomes its files, directory by directory (files before subfolders,
 * names in natural order), each directory with files preceded by a heading
 * like "设计稿 / icons". Stops at `limits.files` files in total and does not
 * go deeper than `limits.depth` levels below a dropped folder.
 */
export async function expandEntries(entries: FsEntry[], limits = FOLDER_LIMITS): Promise<Expanded> {
  const items: Dropped[] = [];
  const folders: string[] = [];
  let count = 0;
  let skipped = 0;

  const walk = async (dir: FsDirEntry, path: string[]) => {
    const children = (await readAll(dir)).filter((c) => !ignored(c.name)).sort(byName);
    const files = children.filter((c): c is FsFileEntry => c.isFile);
    const dirs = children.filter((c): c is FsDirEntry => c.isDirectory);
    let headed = false;
    for (const f of files) {
      if (count >= limits.files) {
        skipped++;
        continue;
      }
      if (!headed) {
        items.push({ heading: path.join(" / ") });
        headed = true;
      }
      items.push({ fromFolder: await fileOf(f) });
      count++;
    }
    for (const d of dirs) {
      if (path.length > limits.depth) skipped += await countFiles(d);
      else await walk(d, [...path, d.name]);
    }
  };

  for (const e of entries) {
    if (e.isDirectory) {
      folders.push(e.name);
      await walk(e as FsDirEntry, [e.name]);
    } else if (e.isFile) {
      if (count >= limits.files) skipped++;
      else {
        items.push(await fileOf(e as FsFileEntry));
        count++;
      }
    }
  }
  return { items, skipped, folders };
}

/** Files under a folder that will not be walked, so the message can say how many. */
async function countFiles(dir: FsDirEntry): Promise<number> {
  let n = 0;
  for (const c of await readAll(dir)) {
    if (ignored(c.name)) continue;
    if (c.isFile) n++;
    else if (c.isDirectory) n += await countFiles(c as FsDirEntry);
  }
  return n;
}

/**
 * The entries of a drop or paste, read synchronously (the browser empties
 * the DataTransfer once the event returns). Null when nothing in it is a
 * folder, so plain files keep the simpler `files` path.
 */
export function folderEntries(dt: DataTransfer | null | undefined): FsEntry[] | null {
  if (!dt?.items) return null;
  const entries: FsEntry[] = [];
  for (const item of dt.items) {
    if (item.kind !== "file") continue;
    const entry = item.webkitGetAsEntry?.() as FsEntry | null | undefined;
    if (entry) entries.push(entry);
  }
  return entries.some((e) => e.isDirectory) ? entries : null;
}
