// Pasted or dropped web images and video links, and the preview image of a
// link just turned into a card, are downloaded into the note right away (when
// 设置 → 通用 says so): the same as ⋯ → 下载外链资源, but only for what was
// just brought in.
import { Extension, type Editor } from "@tiptap/core";
import type { Node as PMNode } from "@tiptap/pm/model";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import type { EditorView } from "@tiptap/pm/view";
import { isMyGo } from "mygo-runtime";
import { create } from "zustand";
import { keyOf, resourceOf, webResources } from "../../lib/localize";
import { localizeWithToast } from "../../features/localizeAction";

const KEY = "dn-auto-localize";

export const useAutoLocalize = create<{ on: boolean; set(on: boolean): void }>((set) => ({
  on: (typeof localStorage === "undefined" ? null : localStorage.getItem(KEY)) !== "off",
  set(on) {
    localStorage.setItem(KEY, on ? "on" : "off");
    set({ on });
  },
}));

const autoOn = (editor: Editor) => editor.isEditable && isMyGo() && useAutoLocalize.getState().on;

/** Keeps a new link card's preview image, when automatic download is on. */
export function autoLocalizeCard(editor: Editor, card: PMNode) {
  const r = resourceOf(card as never);
  if (r && autoOn(editor)) void localizeWithToast(editor, { only: [r], auto: true });
}

export const AutoLocalize = Extension.create({
  name: "autoLocalize",
  // Ahead of the paste handlers that take the paste, so this one sees it first.
  priority: 1000,
  addProseMirrorPlugins() {
    const editor = this.editor;
    const arm = (view: EditorView) => {
      // Downloads go through Go; the browser preview has none.
      if (!autoOn(editor)) return false;
      const before = new Set(webResources(view.state.doc).map(keyOf));
      // Every paste handler inserts synchronously: by the next task it is in.
      setTimeout(() => {
        if (editor.isDestroyed) return;
        const fresh = webResources(editor.state.doc).filter((r) => !before.has(keyOf(r)));
        if (fresh.length) void localizeWithToast(editor, { only: fresh, auto: true });
      }, 0);
      return false; // never takes the paste itself
    };
    return [
      new Plugin({
        key: new PluginKey("autoLocalize"),
        props: { handlePaste: (view) => arm(view), handleDrop: (view) => arm(view) },
      }),
    ];
  },
});
