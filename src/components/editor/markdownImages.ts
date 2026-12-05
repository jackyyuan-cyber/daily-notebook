// Markdown images and the image block. `![alt](url)` is inline in Markdown
// but a block in a note, so parsing takes two steps: the image token becomes
// an image node, and images that land inside a paragraph or heading are then
// lifted out to sit between the text around them. Without that, the schema
// rejects the document (or, before images parsed at all, their alt text was
// left loose at the top of it).
import type { JSONContent, MarkdownToken } from "@tiptap/core";
import type { NodeType, Schema } from "@tiptap/pm/model";

/** How a stored image is written: its web address, or `attachment:<id>`. */
const ATTACHMENT = /^attachment:([\w-]+)$/;

/** The image node for a Markdown image token. */
export function imageFromToken(token: MarkdownToken): JSONContent {
  const href = ((token.href as string | undefined) ?? "").trim();
  const alt = (token.text as string | undefined) ?? "";
  const stored = ATTACHMENT.exec(href);
  return { type: "image", attrs: stored ? { attachment: stored[1], alt } : { src: href || null, alt } };
}

/** An image node as Markdown, readable back by imageFromToken. */
export function imageToMarkdown(attrs: Record<string, unknown>): string {
  const alt = String(attrs.alt ?? "").replace(/([[\]\\])/g, "\\$1");
  const href = (attrs.src as string | null) || `attachment:${attrs.attachment as string}`;
  return `![${alt}](${/[\s()<>]/.test(href) ? `<${href}>` : href})`;
}

const isBreak = (n: JSONContent) => n.type === "hardBreak" || (n.type === "text" && !n.text?.trim());

/** Inline content with the line breaks and spaces at both ends removed. */
function trimInline(run: JSONContent[]): JSONContent[] {
  let from = 0;
  let to = run.length;
  while (from < to && isBreak(run[from]!)) from++;
  while (to > from && isBreak(run[to - 1]!)) to--;
  const out = run.slice(from, to);
  const first = out[0];
  if (first?.type === "text") out[0] = { ...first, text: first.text!.replace(/^\s+/, "") };
  const last = out[out.length - 1];
  if (last?.type === "text") out[out.length - 1] = { ...last, text: last.text!.replace(/\s+$/, "") };
  return out;
}

/** A parsed document with every image out of the text blocks that held it. */
export function liftImages(doc: JSONContent, schema: Schema): JSONContent {
  return doc.content ? { ...doc, content: liftIn(doc.content, schema.nodes[doc.type ?? "doc"], schema) } : doc;
}

function liftIn(nodes: JSONContent[], parent: NodeType | undefined, schema: Schema): JSONContent[] {
  const out: JSONContent[] = [];
  for (const n of nodes) {
    const type = n.type ? schema.nodes[n.type] : undefined;
    if (!n.content) {
      out.push(n);
    } else if (type?.isTextblock && n.content.some((c) => c.type === "image")) {
      let run: JSONContent[] = [];
      const flush = () => {
        const kept = trimInline(run);
        if (kept.length) out.push({ ...n, content: kept });
        run = [];
      };
      for (const c of n.content) {
        if (c.type === "image") {
          flush();
          out.push(c);
        } else run.push(c);
      }
      flush();
    } else {
      out.push({ ...n, content: liftIn(n.content, type, schema) });
    }
  }
  // A list item must open with a paragraph: give an image-first item an empty one.
  const first = out[0]?.type ? schema.nodes[out[0].type] : undefined;
  const paragraph = schema.nodes.paragraph;
  if (parent && first && paragraph && !parent.contentMatch.matchType(first) && parent.contentMatch.matchType(paragraph)) {
    out.unshift({ type: "paragraph" });
  }
  return out;
}
