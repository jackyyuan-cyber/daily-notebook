// The reference implementation for the golden files: src/mcp/markdown.ts
// under bun. The page's store module needs a browser, so it is stubbed, and
// the headless editor starts from a JSON document (an HTML string, the
// default, needs a DOM). Everything else is the app's own code.
import { mock } from "bun:test";

mock.module("../../../../src/store/ui", () => ({
  useUI: Object.assign(() => undefined, { getState: () => ({ bump() {} }), subscribe: () => () => {} }),
}));

const { Editor } = await import("@tiptap/core");
const { Markdown } = await import("@tiptap/markdown");
const content = await import("../../../../src/components/editor/content");
const md = await import("../../../../src/mcp/markdown");

// markdown.ts makes its editor with `new Editor({ element: null, ... })`,
// which parses an empty HTML string: give it the same editor, built from JSON.
const editor = new Editor({
  element: null,
  extensions: [...content.contentExtensions(), Markdown],
  content: { type: "doc", content: [{ type: "paragraph" }] },
});

export function markdownToBlocks(text: string) {
  const parsed = text.trim() ? content.parseMarkdown(editor, text) : { type: "doc", content: [] };
  const blocks = parsed.content ?? [];
  editor.schema.nodeFromJSON({ type: "doc", content: blocks.length ? blocks : [{ type: "paragraph" }] }).check();
  return blocks;
}

export function docToMarkdown(doc: any): string {
  if (!doc.content?.length) return "";
  return editor.markdown!.serialize(doc).trim();
}

export function changeOfDoc(doc: any) {
  const c = doc.content?.length ? doc.content : [{ type: "paragraph" }];
  return content.changeOf(editor.schema.nodeFromJSON({ ...doc, content: c }), editor.schema);
}

export const parseStored = md.parseStored;
export const trimTrailing = md.trimTrailing;
export { editor };
