// 下载外链资源: the web images, link cards' preview images and direct video
// links in an open document are downloaded (by Go: the page may not read other sites) and kept by the
// note itself, as if the file had been dropped in. Images become attachments,
// videos files in the media folder; both sync to the user's storage (COS)
// with the note, so nothing depends on the other site staying up.
import type { Editor } from "@tiptap/core";
import type { Node as PMNode } from "@tiptap/pm/model";
import * as repo from "../db/repo";
import { Media } from "../mygo";
import { storeWebImage } from "./images";
import { mediaAvailable, mediaUrl } from "./media";

export type ResourceKind = "image" | "video";

export interface WebResource {
  kind: ResourceKind;
  url: string;
}

/**
 * The local copy a download made: for an image `{ attachment, width, height }`,
 * for a video `{ media, file, name, width, height }`.
 */
export type Stored = Record<string, unknown>;

export interface LocalizeResult {
  /** Addresses downloaded (each may be used by several blocks). */
  kept: number;
  failed: { url: string; error: string }[];
  /** Ones skipped because another run is already downloading them. */
  busy: number;
}

const isWeb = (s: unknown): s is string => typeof s === "string" && /^https?:\/\//i.test(s);

/** The web resource a node shows, if it is one that can be kept locally. */
export function resourceOf(node: { type: { name: string } | string; attrs: Record<string, unknown> }): WebResource | null {
  const type = typeof node.type === "string" ? node.type : node.type.name;
  const a = node.attrs;
  if (type === "image" && !a.attachment && isWeb(a.src)) return { kind: "image", url: a.src };
  if (type === "video" && !a.file && !a.embed && !a.uploadKey && isWeb(a.src)) return { kind: "video", url: a.src };
  if (type === "linkCard" && !a.imageAttachment && isWeb(a.image)) return { kind: "image", url: a.image };
  return null;
}

/** A node's new attributes once its resource is stored. */
function attrsFor(type: string, stored: Stored): Record<string, unknown> {
  // A card keeps no web address for its picture: the stored copy replaces it.
  if (type === "linkCard") return { image: "", imageAttachment: stored.attachment };
  return { src: null, ...stored };
}

export const keyOf = (r: WebResource) => `${r.kind} ${r.url}`;

/** Every distinct web resource in a document, images first. */
export function webResources(doc: PMNode): WebResource[] {
  const seen = new Map<string, WebResource>();
  doc.descendants((node) => {
    const r = resourceOf(node as never);
    if (r && !seen.has(keyOf(r))) seen.set(keyOf(r), r);
    return true;
  });
  return [...seen.values()].sort((a, b) => (a.kind === b.kind ? 0 : a.kind === "image" ? -1 : 1));
}

/** Reads a stored video's size from its first frames (0×0 when it cannot). */
function probeVideo(file: string): Promise<{ width: number; height: number }> {
  return new Promise((resolve) => {
    const v = document.createElement("video");
    const done = (width = 0, height = 0) => {
      v.removeAttribute("src");
      resolve({ width, height });
    };
    v.preload = "metadata";
    v.onloadedmetadata = () => done(v.videoWidth, v.videoHeight);
    v.onerror = () => done();
    setTimeout(() => done(), 4000);
    v.src = mediaUrl(file);
  });
}

async function keepImage(url: string): Promise<Stored> {
  const { id, width, height } = await storeWebImage(url);
  return { attachment: id, width, height };
}

async function keepVideo(url: string): Promise<Stored> {
  if (!mediaAvailable()) throw new Error("视频需要在应用里下载（浏览器预览不支持）");
  const f = await Media.download(url);
  const { width, height } = await probeVideo(f.file);
  await repo.saveMedia({ id: f.id, name: f.name, mime: f.mime, file: f.file, size: f.size, width, height });
  return { media: f.id, file: f.file, name: f.name, width, height };
}

const keepers: Record<ResourceKind, (url: string) => Promise<Stored>> = { image: keepImage, video: keepVideo };

/**
 * Points every block still showing `r` at its local copy. Blocks are found
 * again at this moment, so edits made during the download are respected.
 */
export function applyReplacement(editor: Editor, r: WebResource, stored: Stored): number {
  if (editor.isDestroyed) return 0;
  const tr = editor.state.tr;
  let n = 0;
  editor.state.doc.descendants((node, pos) => {
    const got = resourceOf(node as never);
    if (got && got.kind === r.kind && got.url === r.url) {
      tr.setNodeMarkup(pos, undefined, { ...node.attrs, ...attrsFor(node.type.name, stored) });
      n++;
    }
    return true;
  });
  // Like a save, not an edit: ⌘Z should undo the paste, not bring the link back.
  if (n) editor.view.dispatch(tr.setMeta("addToHistory", false));
  return n;
}

/** Addresses being downloaded per editor, so overlapping runs never fetch one twice. */
const inflight = new WeakMap<Editor, Set<string>>();
const PARALLEL = 3;

export interface LocalizeOptions {
  /** Only these resources (default: every web resource in the document). */
  only?: WebResource[];
  onProgress?: (done: number, total: number) => void;
  keep?: Record<ResourceKind, (url: string) => Promise<Stored>>;
}

/**
 * Downloads web resources in the editor's document and swaps each block to
 * its local copy as soon as it lands. One that fails stays a web link and is
 * reported. Ones another run is already downloading are counted in `busy`.
 */
export async function localizeResources(editor: Editor, opts: LocalizeOptions = {}): Promise<LocalizeResult> {
  const { onProgress, keep = keepers } = opts;
  let busy = inflight.get(editor);
  if (!busy) inflight.set(editor, (busy = new Set()));
  const wanted = opts.only ?? webResources(editor.state.doc);
  const queue = wanted.filter((r) => !busy.has(keyOf(r)));
  for (const r of queue) busy.add(keyOf(r));
  const total = queue.length;
  const result: LocalizeResult = { kept: 0, failed: [], busy: wanted.length - total };
  let done = 0;
  onProgress?.(0, total);
  const worker = async () => {
    for (let r = queue.shift(); r !== undefined; r = queue.shift()) {
      try {
        applyReplacement(editor, r, await keep[r.kind](r.url));
        result.kept++;
      } catch (e) {
        result.failed.push({ url: r.url, error: e instanceof Error ? e.message : String(e) });
      } finally {
        busy.delete(keyOf(r));
      }
      onProgress?.(++done, total);
    }
  };
  await Promise.all(Array.from({ length: Math.min(PARALLEL, total) }, worker));
  return result;
}
