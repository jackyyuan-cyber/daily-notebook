// A thought from the quick capture panel, as it lands in the journal.
import type { JSONContent } from "@tiptap/react";

/** "14:32", the time a captured thought starts with. */
function clock(d = new Date()): string {
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

/** The thought as paragraphs, the first one led by the time. */
export function captured(text: string, at = new Date()): { nodes: JSONContent[]; plain: string } {
  const lines = text.trim().split("\n");
  lines[0] = `${clock(at)} ${lines[0]}`;
  return {
    nodes: lines.map((l) => (l ? { type: "paragraph", content: [{ type: "text", text: l }] } : { type: "paragraph" })),
    plain: lines.filter((l) => l.trim()).join("\n"),
  };
}
