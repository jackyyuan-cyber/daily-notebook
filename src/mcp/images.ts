// download_images on the note tools: web images in the Markdown an agent
// writes are downloaded (by Go, as the page may not read other sites) and
// stored as attachments, like an image file dropped into the note, so they
// show offline and sync with the note. One that cannot be downloaded stays a
// web image and is reported back.
import type { JSONContent } from "@tiptap/core";
import { storeWebImage } from "../lib/images";

export interface StoredImage {
  id: string;
  width: number;
  height: number;
}

export interface KeptImages {
  blocks: JSONContent[];
  /** How many images now point at a stored copy. */
  kept: number;
  failed: { url: string; error: string }[];
}

const isWeb = (src: unknown): src is string => typeof src === "string" && /^https?:\/\//i.test(src);
const PARALLEL = 4;

function webSources(nodes: JSONContent[], into: Set<string>): Set<string> {
  for (const n of nodes) {
    if (n.type === "image" && isWeb(n.attrs?.src)) into.add(n.attrs.src);
    if (n.content) webSources(n.content, into);
  }
  return into;
}

function replace(nodes: JSONContent[], stored: Map<string, StoredImage>): [JSONContent[], number] {
  let count = 0;
  const out = nodes.map((n) => {
    const got = n.type === "image" && isWeb(n.attrs?.src) ? stored.get(n.attrs.src) : undefined;
    if (got) {
      count++;
      return { ...n, attrs: { ...n.attrs, src: null, attachment: got.id, width: got.width, height: got.height } };
    }
    if (!n.content) return n;
    const [content, c] = replace(n.content, stored);
    count += c;
    return { ...n, content };
  });
  return [out, count];
}

/** Blocks with their web images stored; each address is downloaded once. */
export async function keepImages(
  blocks: JSONContent[],
  store: (url: string) => Promise<StoredImage> = storeWebImage,
): Promise<KeptImages> {
  const queue = [...webSources(blocks, new Set())];
  const stored = new Map<string, StoredImage>();
  const failed: KeptImages["failed"] = [];
  const worker = async () => {
    for (let url = queue.shift(); url !== undefined; url = queue.shift()) {
      try {
        stored.set(url, await store(url));
      } catch (e) {
        failed.push({ url, error: e instanceof Error ? e.message : String(e) });
      }
    }
  };
  await Promise.all(Array.from({ length: Math.min(PARALLEL, queue.length) }, worker));
  const [out, kept] = replace(blocks, stored);
  return { blocks: out, kept, failed };
}
