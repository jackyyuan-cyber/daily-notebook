// Images inside a note's stored document (TipTap JSON), for list thumbnails.

interface DocNode {
  type?: string;
  attrs?: Record<string, unknown>;
  content?: DocNode[];
}

/**
 * The first image as a thumbnail reference ("att:<id>" for an attachment, or
 * its http(s) URL) and how many images the note holds.
 */
export function imagesOf(content: string): { thumb: string | null; count: number } {
  if (!content.includes('"type":"image"')) return { thumb: null, count: 0 };
  let thumb: string | null = null;
  let count = 0;
  const walk = (n: DocNode) => {
    if (n.type === "image") {
      count++;
      if (!thumb) {
        const id = n.attrs?.attachment as string | null | undefined;
        const src = n.attrs?.src as string | null | undefined;
        thumb = id ? `att:${id}` : src || null;
      }
    }
    n.content?.forEach(walk);
  };
  try {
    walk(JSON.parse(content) as DocNode);
  } catch {
    return { thumb: null, count: 0 };
  }
  return { thumb, count };
}
