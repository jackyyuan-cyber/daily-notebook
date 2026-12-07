// Inline #tags: highlighted in the editor and indexed on save.
import { Extension } from "@tiptap/core";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import { Decoration, DecorationSet } from "@tiptap/pm/view";
import type { Node as PMNode } from "@tiptap/pm/model";

export const TAG_RE = /(^|\s)#([^\s#.,，。、;；:：!！?？()（）\[\]【】《》〈〉「」『』"'“”‘’]+)/gu;

/** `#1234` is an issue or PR number, not a tag: a tag needs a non-digit. */
const isTag = (name: string) => !/^\d+$/.test(name);

export function extractTags(text: string): string[] {
  const out = new Set<string>();
  for (const m of text.matchAll(TAG_RE)) if (isTag(m[2]!)) out.add(m[2]!);
  return [...out];
}

function decorate(doc: PMNode): DecorationSet {
  const decos: Decoration[] = [];
  doc.descendants((node, pos) => {
    if (!node.isText || !node.text) return;
    if (node.marks.some((m) => m.type.name === "code")) return;
    for (const m of node.text.matchAll(TAG_RE)) {
      if (!isTag(m[2]!)) continue;
      const start = pos + m.index! + m[1]!.length;
      decos.push(Decoration.inline(start, start + m[2]!.length + 1, { class: "tag-chip" }));
    }
  });
  return DecorationSet.create(doc, decos);
}

export const TagHighlight = Extension.create({
  name: "tagHighlight",
  addProseMirrorPlugins() {
    const key = new PluginKey<DecorationSet>("tagHighlight");
    return [
      new Plugin<DecorationSet>({
        key,
        state: {
          init: (_, { doc }) => decorate(doc),
          apply: (tr, old) => (tr.docChanged ? decorate(tr.doc) : old),
        },
        props: {
          decorations: (state) => key.getState(state),
        },
      }),
    ];
  },
});
