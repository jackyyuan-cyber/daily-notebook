// Plain text that reads as Markdown pastes as formatting: headings, lists,
// checklists, quotes, code, tables, links. Rich clipboard content (from a web
// page or another editor) keeps the default HTML handling.
import { Extension } from "@tiptap/core";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import { parseMarkdown } from "./content";

const BLOCK = /^(#{1,6}\s|\s*[-*+]\s|\s*\d+[.)]\s|>\s?|```|\|.+\||\s*[-*+]\s\[[ xX]\]\s)/m;
const INLINE = /(\*\*[^*\n]+\*\*|`[^`\n]+`|\[[^\]\n]+\]\([^)\s]+\)|~~[^~\n]+~~|==[^=\n]+==)/;

export function looksLikeMarkdown(text: string): boolean {
  return BLOCK.test(text) || (text.includes("\n") && INLINE.test(text));
}

export const MarkdownPaste = Extension.create({
  name: "markdownPaste",
  addProseMirrorPlugins() {
    const editor = this.editor;
    return [
      new Plugin({
        key: new PluginKey("markdownPaste"),
        props: {
          handlePaste(view, event) {
            const data = event.clipboardData;
            if (!data || data.types.includes("text/html")) return false;
            const text = data.getData("text/plain");
            if (!text || !looksLikeMarkdown(text)) return false;
            if (view.state.selection.$from.parent.type.spec.code) return false; // code stays verbatim
            editor.commands.insertContent(parseMarkdown(editor, text));
            return true;
          },
        },
      }),
    ];
  },
});
