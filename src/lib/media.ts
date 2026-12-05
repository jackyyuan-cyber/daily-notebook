// Videos: imported into the app's media folder in chunks (they can be
// hundreds of MB), played from media://localhost/<file>.
import { isMyGo } from "mygo-runtime";
import { Media } from "../mygo";
import * as repo from "../db/repo";

export const MAX_VIDEO_BYTES = 500 * 1024 * 1024;
const CHUNK = 4 * 1024 * 1024;

export const isVideo = (f: File) => f.type.startsWith("video/");
export const mediaAvailable = () => isMyGo();
export const mediaUrl = (file: string) => `media://localhost/${encodeURIComponent(file)}`;

function toBase64(bytes: Uint8Array): string {
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

/** Reads a video's size from its first frames (0×0 when it cannot). */
function probe(file: File): Promise<{ width: number; height: number }> {
  return new Promise((resolve) => {
    const v = document.createElement("video");
    const url = URL.createObjectURL(file);
    const done = (width = 0, height = 0) => {
      URL.revokeObjectURL(url);
      resolve({ width, height });
    };
    v.preload = "metadata";
    v.onloadedmetadata = () => done(v.videoWidth, v.videoHeight);
    v.onerror = () => done();
    setTimeout(() => done(), 4000);
    v.src = url;
  });
}

/**
 * Copies any file into the app's media folder in chunks and records it.
 * Reports progress from 0 to 1.
 */
export async function importFile(
  file: File,
  onProgress: (p: number) => void,
  extra: { width?: number; height?: number } = {},
) {
  if (file.size > MAX_VIDEO_BYTES) throw new Error(`文件超过 ${MAX_VIDEO_BYTES >> 20} MB 上限`);
  const upload = await Media.begin(file.name, file.size);
  try {
    for (let off = 0; off < file.size; off += CHUNK) {
      const bytes = new Uint8Array(await file.slice(off, off + CHUNK).arrayBuffer());
      await Media.append(upload, toBase64(bytes));
      onProgress(Math.min(1, (off + bytes.length) / file.size));
    }
    const done = await Media.finish(upload);
    await repo.saveMedia({
      id: done.id,
      name: file.name,
      mime: file.type || "application/octet-stream",
      file: done.file,
      size: done.size,
      width: extra.width ?? 0,
      height: extra.height ?? 0,
    });
    return { id: done.id, file: done.file, name: file.name, size: done.size };
  } catch (e) {
    void Media.abort(upload).catch(() => {});
    throw e;
  }
}

/** Copies a video into the app's media folder and records it. */
export async function importVideo(file: File, onProgress: (p: number) => void) {
  const { width, height } = await probe(file);
  const done = await importFile(file, onProgress, { width, height });
  return { ...done, width, height };
}

/** Makes sure a stored file is on this device (downloading it if synced from elsewhere). */
export async function ensureFile(file: string): Promise<boolean> {
  if (!isMyGo()) return false;
  return Media.ensure(file);
}

/** Retires unused videos and deletes retired files from this device. */
export async function gcMedia() {
  if (!isMyGo()) return;
  const files = await repo.retireUnusedMedia();
  for (const f of files) {
    if (await Media.exists(f)) await Media.delete(f).catch(() => {});
  }
}

export const ensureVideo = ensureFile;
