// Keyboard behaviour that makes the editor feel like a writing tool:
// indentation in code, ⌘↩ to tick a task, and leaving the top to the title.
import { Extension, type Editor } from "@tiptap/core";
import { TextSelection } from "@tiptap/pm/state";

const INDENT = "  ";

/** Start offsets (in the code block) of the lines the selection touches. */
function selectedLineStarts(editor: Editor): { blockStart: number; text: string; lines: number[] } | null {
  const { $from, from, to } = editor.state.selection;
  if ($from.parent.type.name !== "codeBlock") return null;
  const blockStart = $from.start();
  const text = $from.parent.textContent;
  const a = from - blockStart;
  const b = to - blockStart;
  const lines: number[] = [];
  let start = text.lastIndexOf("\n", a - 1) + 1;
  while (start <= b) {
    lines.push(start);
    const nl = text.indexOf("\n", start);
    if (nl < 0 || nl >= b) break;
    start = nl + 1;
  }
  return { blockStart, text, lines };
}

function indentCode(editor: Editor, outdent: boolean): boolean {
  const info = selectedLineStarts(editor);
  if (!info) return false;
  const { from, to, empty } = editor.state.selection;
  // A bare caret indents at the caret, like any code editor.
  if (!outdent && empty) {
    editor.view.dispatch(editor.state.tr.insertText(INDENT, from, to));
    return true;
  }
  let tr = editor.state.tr;
  // Edit from the last line up so earlier offsets stay valid.
  for (const off of [...info.lines].reverse()) {
    const pos = info.blockStart + off;
    if (outdent) {
      const lead = /^ {1,2}|^\t/.exec(info.text.slice(off))?.[0].length ?? 0;
      if (lead) tr = tr.delete(pos, pos + lead);
    } else {
      tr = tr.insertText(INDENT, pos);
    }
  }
  editor.view.dispatch(tr);
  return true;
}

export interface WritingKeysOptions {
  /** Called when the caret leaves the top of the document (to the title). */
  onExitTop: (() => void) | null;
}

export const WritingKeys = Extension.create<WritingKeysOptions>({
  name: "writingKeys",
  priority: 200, // ahead of the code block's own Enter handling

  addOptions() {
    return { onExitTop: null };
  },

  addKeyboardShortcuts() {
    const atDocStart = () => {
      const { selection } = this.editor.state;
      const $from = selection.$from;
      return selection.empty && $from.depth === 1 && $from.index(0) === 0 && $from.parentOffset === 0;
    };
    return {
      Tab: () => {
        if (indentCode(this.editor, false)) return true;
        // Lists handle Tab themselves; elsewhere keep focus in the editor.
        if (this.editor.can().sinkListItem("listItem") || this.editor.can().sinkListItem("taskItem")) return false;
        return true;
      },
      "Shift-Tab": () => {
        if (indentCode(this.editor, true)) return true;
        if (this.editor.can().liftListItem("listItem") || this.editor.can().liftListItem("taskItem")) return false;
        return true;
      },
      // New code lines keep the indentation of the line above.
      Enter: () => {
        const { $from, empty } = this.editor.state.selection;
        if (!empty || $from.parent.type.name !== "codeBlock") return false;
        const before = $from.parent.textContent.slice(0, $from.parentOffset);
        if (before.endsWith("\n\n") || before === "") return false; // let triple-Enter exit
        const line = before.slice(before.lastIndexOf("\n") + 1);
        const indent = /^[ \t]*/.exec(line)![0] + (/[{[(:]\s*$/.test(line) ? INDENT : "");
        this.editor.view.dispatch(this.editor.state.tr.insertText("\n" + indent).scrollIntoView());
        return true;
      },
      // ⌘↩ ticks or unticks the task under the caret.
      "Mod-Enter": () => {
        const { $from } = this.editor.state.selection;
        for (let d = $from.depth; d > 0; d--) {
          const node = $from.node(d);
          if (node.type.name === "taskItem") {
            const pos = $from.before(d);
            this.editor.view.dispatch(
              this.editor.state.tr.setNodeMarkup(pos, undefined, { ...node.attrs, checked: !node.attrs.checked }),
            );
            return true;
          }
        }
        return false;
      },
      ArrowUp: () => {
        if (!this.options.onExitTop) return false;
        const { selection } = this.editor.state;
        if (!selection.empty) return false;
        const $from = selection.$from;
        // Only from the first block's first visual line.
        if ($from.index(0) !== 0 || !this.editor.view.endOfTextblock("up")) return false;
        this.options.onExitTop();
        return true;
      },
      Backspace: () => {
        if (!this.options.onExitTop || !atDocStart()) return false;
        const first = this.editor.state.doc.firstChild;
        if (first?.type.name !== "paragraph") return false; // headings, lists: unwrap first
        this.options.onExitTop();
        return true;
      },
    };
  },
});

/** Puts the caret at the very end; after a list, code or table, on a new line. */
export function focusEnd(editor: Editor) {
  const { doc, schema } = editor.state;
  const last = doc.lastChild;
  if (last && last.type.name !== "paragraph") {
    const tr = editor.state.tr.insert(doc.content.size, schema.nodes.paragraph!.create());
    tr.setSelection(TextSelection.atEnd(tr.doc));
    editor.view.dispatch(tr);
    editor.view.focus();
    return;
  }
  editor.commands.focus("end");
}
