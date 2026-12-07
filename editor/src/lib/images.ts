// Turning pasted or dropped image files into attachments, and back into URLs.
import * as repo from "../db/repo";
import { Web } from "../mygo";

const MAX_SIDE = 2000;
const KEEP_BYTES = 800 * 1024; // smaller than this and not oversized: keep as-is

export const isImage = (f: File) => f.type.startsWith("image/");

function hasAlpha(ctx: CanvasRenderingContext2D, w: number, h: number): boolean {
  // Sample a small copy: transparency anywhere shows up at this size.
  const sw = Math.min(w, 64);
  const sh = Math.min(h, 64);
  const probe = document.createElement("canvas");
  probe.width = sw;
  probe.height = sh;
  const p = probe.getContext("2d")!;
  p.drawImage(ctx.canvas, 0, 0, sw, sh);
  const data = p.getImageData(0, 0, sw, sh).data;
  for (let i = 3; i < data.length; i += 4) if (data[i]! < 250) return true;
  return false;
}

const toBlob = (canvas: HTMLCanvasElement, type: string, quality?: number) =>
  new Promise<Blob>((resolve, reject) =>
    canvas.toBlob((b) => (b ? resolve(b) : reject(new Error("图片编码失败"))), type, quality),
  );

/**
 * Decodes an image file and, when it is large, scales it to at most 2000px
 * and re-encodes it (JPEG for photos, PNG where there is transparency).
 * GIFs and SVGs keep their original bytes so animation and vectors survive.
 */
export async function prepareImage(file: File): Promise<repo.AttachmentInput> {
  const bitmap = await createImageBitmap(file);
  const { width, height } = bitmap;
  const keep =
    file.type === "image/gif" ||
    file.type === "image/svg+xml" ||
    (file.size <= KEEP_BYTES && Math.max(width, height) <= MAX_SIDE * 1.2);
  if (keep) {
    bitmap.close();
    return { mime: file.type || "image/png", data: new Uint8Array(await file.arrayBuffer()), width, height };
  }
  const scale = Math.min(1, MAX_SIDE / Math.max(width, height));
  const w = Math.round(width * scale);
  const h = Math.round(height * scale);
  const canvas = document.createElement("canvas");
  canvas.width = w;
  canvas.height = h;
  const ctx = canvas.getContext("2d")!;
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(bitmap, 0, 0, w, h);
  bitmap.close();
  const alpha = file.type !== "image/jpeg" && hasAlpha(ctx, w, h);
  const blob = alpha ? await toBlob(canvas, "image/png") : await toBlob(canvas, "image/jpeg", 0.86);
  // Re-encoding a small-but-oversized PNG can make it bigger: keep the smaller.
  const bytes =
    blob.size < file.size ? new Uint8Array(await blob.arrayBuffer()) : new Uint8Array(await file.arrayBuffer());
  const mime = blob.size < file.size ? blob.type : file.type;
  return { mime, data: bytes, width: blob.size < file.size ? w : width, height: blob.size < file.size ? h : height };
}

export async function storeImage(file: File) {
  const img = await prepareImage(file);
  const id = await repo.saveAttachment(img);
  return { id, width: img.width, height: img.height };
}

function fromBase64(b64: string): Uint8Array<ArrayBuffer> {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return bytes;
}

/** Downloads a web image (through Go: the page may not read other sites) and stores it. */
export async function storeWebImage(url: string) {
  const { mime, data } = await Web.image(url);
  return storeImage(new File([fromBase64(data)], "image", { type: mime }));
}

const urls = new Map<string, Promise<string | null>>();

/** A blob: URL for an attachment, cached for the session; null if missing. */
export function attachmentUrl(id: string): Promise<string | null> {
  let p = urls.get(id);
  if (!p) {
    p = repo.getAttachment(id).then((a) => {
      if (!a || !a.data.byteLength) {
        urls.delete(id); // may arrive with the next sync
        return null;
      }
      return URL.createObjectURL(new Blob([a.data as BlobPart], { type: a.mime }));
    });
    urls.set(id, p);
  }
  return p;
}

/** Lets a missing image be fetched again (after a sync brought it). */
export function forgetAttachment(id: string) {
  urls.delete(id);
}

const thumbs = new Map<string, Promise<string | null>>();
const THUMB_PX = 96; // 48pt on Retina

/**
 * A small square thumbnail URL for a note's `thumb` reference: attachments
 * are decoded once and centre-cropped to 96px (cached), web images use their
 * URL. Null when the attachment is not here (yet).
 */
export function thumbnailUrl(ref: string): Promise<string | null> {
  if (!ref.startsWith("att:")) return Promise.resolve(ref);
  let p = thumbs.get(ref);
  if (!p) {
    p = (async () => {
      const a = await repo.getAttachment(ref.slice(4));
      if (!a || !a.data.byteLength) return null;
      const bitmap = await createImageBitmap(new Blob([a.data as BlobPart], { type: a.mime }));
      const side = Math.min(bitmap.width, bitmap.height);
      const canvas = document.createElement("canvas");
      canvas.width = canvas.height = THUMB_PX;
      const ctx = canvas.getContext("2d")!;
      ctx.imageSmoothingQuality = "high";
      ctx.drawImage(
        bitmap,
        (bitmap.width - side) / 2,
        (bitmap.height - side) / 2,
        side,
        side,
        0,
        0,
        THUMB_PX,
        THUMB_PX,
      );
      bitmap.close();
      const blob = await toBlob(canvas, "image/jpeg", 0.82);
      return URL.createObjectURL(blob);
    })().catch(() => null);
    p.then((u) => u ?? thumbs.delete(ref)); // retry a missing one next time
    thumbs.set(ref, p);
  }
  return p;
}
