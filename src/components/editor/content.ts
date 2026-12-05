// What a note's document is made of, shared by the editor on screen and by
// code that reads or writes notes without one (the MCP server): the node
// schema, and how a document becomes the text, tags and open tasks stored
// next to it.
import { getText, getTextSerializersFromSchema, type AnyExtension, type Editor, type JSONContent } from "@tiptap/core";
import type { Node as PMNode, Schema } from "@tiptap/pm/model";
import StarterKit from "@tiptap/starter-kit";
import { TaskItem, TaskList } from "@tiptap/extension-list";
import Highlight from "@tiptap/extension-highlight";
import { Table, TableCell, TableHeader, TableRow } from "@tiptap/extension-table";
import { common, createLowlight } from "lowlight";
import { ImageBlock } from "./image";
import { VideoBlock } from "./video";
import { HtmlBlock } from "./html";
import { SheetBlock } from "./sheet";
import { AttachmentBlock, PdfBlock } from "./files";
import { LinkCard } from "./link";
import { CodeBlock } from "./codeBlock";
import { extractTags } from "./tags";
import { liftImages } from "./markdownImages";

export interface EditorChange {
  json: string;
  /** All text, spreadsheet cells included: stored for search and previews. */
  text: string;
  /** The writing alone (no spreadsheet cells): what the word count counts. */
  prose: string;
  tags: string[];
  openTasks: string[];
}

const lowlight = createLowlight(common);

/** The nodes and marks a note can hold, without the editing helpers around them. */
export function contentExtensions(): AnyExtension[] {
  return [
    StarterKit.configure({
      heading: { levels: [1, 2, 3] },
      codeBlock: false,
      dropcursor: { color: "var(--accent)", width: 2 },
      link: { openOnClick: false, autolink: true, linkOnPaste: true, defaultProtocol: "https" },
    }),
    CodeBlock.configure({ lowlight, defaultLanguage: null }),
    TaskList,
    TaskItem.configure({ nested: true }),
    Highlight,
    Table.configure({ resizable: false }),
    TableRow,
    TableHeader,
    TableCell,
    ImageBlock,
    VideoBlock,
    HtmlBlock,
    SheetBlock,
    PdfBlock,
    AttachmentBlock,
    LinkCard,
  ];
}

/**
 * Markdown as a document of this editor's schema. Use it rather than
 * `contentType: "markdown"`, which leaves images inside their paragraphs.
 */
export function parseMarkdown(editor: Editor, md: string): JSONContent {
  return liftImages(editor.markdown!.parse(md), editor.schema);
}

function textOf(node: JSONContent): string {
  if (node.type === "taskList") return "";
  if (node.text) return node.text;
  return (node.content ?? []).map(textOf).join("");
}

/** Unchecked task items anywhere in the document, for the todo overview. */
export function openTasksOf(doc: JSONContent): string[] {
  const out: string[] = [];
  const walk = (n: JSONContent) => {
    if (n.type === "taskItem" && !n.attrs?.checked) {
      const t = textOf(n).trim();
      if (t) out.push(t);
    }
    n.content?.forEach(walk);
  };
  walk(doc);
  return out;
}

/** What is stored for a document: as the editor's getText() reads it. */
export function changeOf(doc: PMNode, schema: Schema): EditorChange {
  const serializers = getTextSerializersFromSchema(schema);
  const json = doc.toJSON() as JSONContent;
  // Images and empty paragraphs leave runs of separators: keep one, trim ends.
  const text = getText(doc, { blockSeparator: "\n", textSerializers: serializers })
    .replace(/\n{2,}/g, "\n")
    .trim();
  const prose = getText(doc, {
    blockSeparator: "\n",
    textSerializers: { ...serializers, sheet: () => "", pdf: () => "", attachment: () => "", linkCard: () => "" },
  });
  return { json: JSON.stringify(json), text, prose, tags: extractTags(prose), openTasks: openTasksOf(json) };
}
