// Notes are TipTap documents; agents read and write them as Markdown. The
// conversion goes through an editor that is never shown, built from the same
// extensions as the one on screen, so a note written here is exactly what
// pasting the Markdown into the app would give.
import { Editor, type JSONContent } from "@tiptap/core";
import { Markdown } from "@tiptap/markdown";
import { changeOf, contentExtensions, parseMarkdown, type EditorChange } from "../components/editor/content";

let headless: Editor | undefined;

function editor(): Editor {
  headless ??= new Editor({ element: null, extensions: [...contentExtensions(), Markdown] });
  return headless;
}

/** A stored content column as a document (older rows may hold plain text). */
export function parseStored(content: string): JSONContent {
  if (!content) return { type: "doc", content: [] };
  try {
    const doc = JSON.parse(content) as JSONContent;
    if (doc?.type === "doc") return doc;
  } catch {
    /* plain text, below */
  }
  return {
    type: "doc",
    content: content.split("\n").map((l) => (l ? { type: "paragraph", content: [{ type: "text", text: l }] } : { type: "paragraph" })),
  };
}

/** Markdown as top-level blocks, checked against the schema. */
export function markdownToBlocks(md: string): JSONContent[] {
  const e = editor();
  const parsed = md.trim() ? parseMarkdown(e, md) : { type: "doc", content: [] };
  const blocks = parsed.content ?? [];
  // nodeFromJSON throws on anything the schema can't hold.
  e.schema.nodeFromJSON({ type: "doc", content: blocks.length ? blocks : [{ type: "paragraph" }] }).check();
  return blocks;
}

/** A document as Markdown. */
export function docToMarkdown(doc: JSONContent): string {
  if (!doc.content?.length) return "";
  return editor().markdown!.serialize(doc).trim();
}

/** What gets saved for a document: its JSON, text, tags and open tasks. */
export function changeOfDoc(doc: JSONContent): EditorChange {
  const e = editor();
  const content = doc.content?.length ? doc.content : [{ type: "paragraph" }];
  return changeOf(e.schema.nodeFromJSON({ ...doc, content }), e.schema);
}

export const isEmptyParagraph = (n: JSONContent | undefined) => n?.type === "paragraph" && !n.content?.length;

/** Blocks without the empty paragraphs at the end. */
export function trimTrailing(blocks: JSONContent[]): JSONContent[] {
  const out = [...blocks];
  while (isEmptyParagraph(out[out.length - 1])) out.pop();
  return out;
}
