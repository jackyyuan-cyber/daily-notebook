// Quick capture: thoughts typed in the floating panel (⌥Space) land at the end
// of today's journal, each starting with the time it was written.
import type { Editor, JSONContent } from "@tiptap/react";
import * as repo from "../../db/repo";
import { today } from "../../lib/date";
import { extractTags } from "../../components/editor/tags";
import { useUI } from "../../store/ui";
import { captured } from "./captured";

const isEmptyParagraph = (n: JSONContent | undefined) => n?.type === "paragraph" && !n.content?.length;

/** Appends nodes after the last block, taking the place of a trailing empty line. */
export function appendToEditor(editor: Editor, nodes: JSONContent[]) {
  const doc = editor.state.doc;
  const end = doc.content.size;
  const last = doc.lastChild;
  const from = last && last.type.name === "paragraph" && last.content.size === 0 ? end - last.nodeSize : end;
  editor.commands.insertContentAt({ from, to: end }, nodes);
}

/**
 * Today's journal open in an editor, by date. A thought for a day that is on
 * screen goes through its editor: written to the database behind its back,
 * the editor's next save would put back the document without it.
 */
const openEditors = new Map<string, (nodes: JSONContent[]) => void>();

export function registerJournalEditor(date: string, append: (nodes: JSONContent[]) => void) {
  openEditors.set(date, append);
  return () => {
    if (openEditors.get(date) === append) openEditors.delete(date);
  };
}

/** Appends a captured thought to today's journal, creating the entry if needed. */
export async function captureToJournal(text: string) {
  if (!text.trim()) return;
  const date = today();
  const { nodes, plain } = captured(text);
  const open = openEditors.get(date);
  if (open) {
    open(nodes);
    return;
  }
  const id = await repo.ensureJournal(date);
  const note = await repo.getNote(id);
  const doc = parseDoc(note?.content ?? "");
  const blocks = doc.content ?? [];
  while (isEmptyParagraph(blocks[blocks.length - 1])) blocks.pop();
  blocks.push(...nodes);
  const oldTags = note?.tags ? note.tags.split(" ").filter(Boolean) : [];
  await repo.saveNoteContent(id, {
    content: JSON.stringify({ ...doc, content: blocks }),
    plain: [note?.plain?.trim(), plain].filter(Boolean).join("\n"),
    tags: [...new Set([...oldTags, ...extractTags(plain)])],
    openTasks: openTasksOf(note),
  });
  useUI.getState().bump();
}

function parseDoc(content: string): JSONContent {
  if (!content) return { type: "doc", content: [] };
  try {
    const doc = JSON.parse(content) as JSONContent;
    if (doc?.type === "doc") return doc;
  } catch {
    /* not JSON: kept below as plain lines */
  }
  return {
    type: "doc",
    content: content.split("\n").map((l) => (l ? { type: "paragraph", content: [{ type: "text", text: l }] } : { type: "paragraph" })),
  };
}

function openTasksOf(note: repo.Note | undefined): string[] {
  const raw = (note as { open_tasks?: string } | undefined)?.open_tasks;
  try {
    const v = JSON.parse(raw ?? "[]") as unknown;
    return Array.isArray(v) ? (v as string[]) : [];
  } catch {
    return [];
  }
}
