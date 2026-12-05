// The tools agents get over MCP: everything a person can do in the app's
// notes, journal, todos, ledger and trips, through the same queries (repo)
// and the same document conversion (markdown.ts) the screens use.
//
// Conventions for agents: money in yuan (or the trip currency's units) as
// decimal numbers, stored as integer hundredths; dates as YYYY-MM-DD in local
// time; note bodies as Markdown. Deleting only ever moves things to the trash
// or a tombstone, as the app's own delete does, so it can be undone there.
import type { JSONContent } from "@tiptap/core";
import * as repo from "../db/repo";
import { addMonths, monthOf, today, weekday } from "../lib/date";
import { subtreeIds, type FolderTree } from "../lib/folderTree";
import { newId } from "../lib/id";
import { cycleLabel, cycleShort, monthlyCost, upcomingCharge, yearlyCost, type CycleUnit } from "../lib/subscription";
import { balances, currency, CURRENCIES, formatCur, ME, toCny, parseMembers, parseSplit, settleUp, splitError, type Member, type Split } from "../lib/split";
import { CATEGORIES, category, fullLabel, groupOf, isGroup, keysNamed, ofType } from "../features/ledger/categories";
import { changeOfDoc, docToMarkdown, markdownToBlocks, parseStored, trimTrailing } from "./markdown";
import { keepImages } from "./images";

// ---------- Plumbing ----------

/** A mistake in the arguments: reported to the agent as a tool error. */
export class ToolError extends Error {}

export interface Effects {
  /** Notes (by id) changed behind open editors, which must reload. */
  notes: Set<string>;
  /** What to tell the person at the screen. */
  said: string[];
}

type Args = Record<string, unknown>;

export interface Tool {
  name: string;
  title: string;
  description: string;
  inputSchema: Record<string, unknown>;
  annotations: { readOnlyHint?: boolean; destructiveHint?: boolean; idempotentHint?: boolean; openWorldHint: false };
  run(args: Args, fx: Effects): Promise<unknown>;
}

const has = (a: Args, k: string) => Object.prototype.hasOwnProperty.call(a, k) && a[k] !== undefined;

function str(a: Args, k: string, required: true): string;
function str(a: Args, k: string, required?: false): string | undefined;
function str(a: Args, k: string, required = false): string | undefined {
  const v = a[k];
  if (v === undefined || v === null) {
    if (required) throw new ToolError(`缺少参数 ${k}`);
    return undefined;
  }
  if (typeof v !== "string") throw new ToolError(`${k} 应为字符串`);
  return v;
}

/** A string that may be null (or "") to clear the field. */
function nullable(a: Args, k: string): string | null {
  const v = a[k];
  if (v === null || v === "") return null;
  if (typeof v !== "string") throw new ToolError(`${k} 应为字符串或 null`);
  return v;
}

function num(a: Args, k: string, required: true): number;
function num(a: Args, k: string, required?: false): number | undefined;
function num(a: Args, k: string, required = false): number | undefined {
  let v = a[k];
  if (v === undefined || v === null) {
    if (required) throw new ToolError(`缺少参数 ${k}`);
    return undefined;
  }
  if (typeof v === "string" && v.trim() !== "") v = Number(v.replace(/[,，¥￥\s]/g, ""));
  if (typeof v !== "number" || !Number.isFinite(v)) throw new ToolError(`${k} 应为数字`);
  return v;
}

function bool(a: Args, k: string): boolean | undefined {
  const v = a[k];
  if (v === undefined || v === null) return undefined;
  if (typeof v !== "boolean") throw new ToolError(`${k} 应为 true 或 false`);
  return v;
}

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;
const MONTH_RE = /^\d{4}-\d{2}$/;

function date(a: Args, k: string): string | undefined {
  const v = str(a, k);
  if (v === undefined) return undefined;
  if (!DATE_RE.test(v)) throw new ToolError(`${k} 应为 YYYY-MM-DD 格式的日期`);
  return v;
}

function month(a: Args, k: string): string | undefined {
  const v = str(a, k);
  if (v === undefined) return undefined;
  if (!MONTH_RE.test(v)) throw new ToolError(`${k} 应为 YYYY-MM 格式的月份`);
  return v;
}

/** Yuan (or units of another currency) as integer hundredths. */
function cents(a: Args, k: string, required: true): number;
function cents(a: Args, k: string, required?: false): number | undefined;
function cents(a: Args, k: string, required = false): number | undefined {
  const v = required ? num(a, k, true) : num(a, k);
  if (v === undefined) return undefined;
  if (v < 0) throw new ToolError(`${k} 不能为负数`);
  return Math.round(v * 100);
}

const money = (c: number | null | undefined) => Math.round(c ?? 0) / 100;

function stamp(ms: number | null | undefined): string | null {
  if (!ms) return null;
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

const tagList = (tags: string | null | undefined) => (tags ? tags.split(" ").filter(Boolean) : []);
const quoted = (s: string, fallback = "无标题") => `「${s.trim() || fallback}」`;

// JSON Schema shorthands.
const S = {
  str: (description: string) => ({ type: "string", description }),
  date: (description: string) => ({ type: "string", pattern: DATE_RE.source, description }),
  num: (description: string) => ({ type: "number", description }),
  int: (description: string, minimum = 0, maximum?: number) => ({ type: "integer", minimum, maximum, description }),
  bool: (description: string) => ({ type: "boolean", description }),
  nullable: (description: string) => ({ type: ["string", "null"], description }),
  strs: (description: string) => ({ type: "array", items: { type: "string" }, description }),
  enum: (values: string[], description: string) => ({ type: "string", enum: values, description }),
};

const DOWNLOAD_IMAGES = S.bool(
  "是否把这次写入的网络图片下载保存进笔记（离线可看、随笔记同步），默认 false 只引用网络地址。下载失败的保持网络图片，并在结果的 images.failed 里列出",
);

/** The blocks with their web images stored, when the agent asked for download_images. */
async function withImages(a: Args, blocks: JSONContent[]) {
  if (!bool(a, "download_images")) return { blocks, images: undefined };
  const r = await keepImages(blocks);
  return { blocks: r.blocks, images: { downloaded: r.kept, failed: r.failed } };
}

function obj(properties: Record<string, unknown>, required: string[] = []) {
  return { type: "object", properties, required, additionalProperties: false };
}

const READ = { readOnlyHint: true, openWorldHint: false } as const;
const WRITE = { readOnlyHint: false, destructiveHint: false, openWorldHint: false } as const;
const REMOVE = { readOnlyHint: false, destructiveHint: true, idempotentHint: true, openWorldHint: false } as const;

// ---------- Notes ----------

async function folderTree(): Promise<FolderTree> {
  return repo.listFolders();
}

function folderPath(tree: FolderTree, id: string | null): string | null {
  if (!id) return null;
  return tree.byId.get(id)?.path.join(" / ") ?? null;
}

async function checkFolder(id: string | null): Promise<void> {
  if (id && !(await folderTree()).byId.has(id)) throw new ToolError(`没有 id 为 ${id} 的文件夹，用 list_folders 查看`);
}

function noteSummary(n: repo.NoteSummary, tree: FolderTree) {
  return {
    id: n.id,
    kind: n.kind,
    title: n.title,
    ...(n.kind === "journal" ? { journal_date: n.journal_date } : { folder_id: n.folder_id, folder: folderPath(tree, n.folder_id) }),
    tags: tagList(n.tags),
    pinned: !!n.pinned,
    snippet: n.snippet,
    chars: n.chars,
    created: stamp(n.created_at),
    updated: stamp(n.updated_at),
  };
}

async function liveNote(id: string): Promise<repo.Note> {
  const n = await repo.getNote(id);
  if (!n) throw new ToolError(`没有 id 为 ${id} 的笔记`);
  return n;
}

/** Saves a whole document (and maybe the title) the way the editor does. */
async function saveDoc(id: string, doc: JSONContent, fx: Effects, title?: string) {
  const c = changeOfDoc(doc);
  await repo.saveNoteContent(id, { title, content: c.json, plain: c.text, tags: c.tags, openTasks: c.openTasks });
  fx.notes.add(id);
}

const noteTools: Tool[] = [
  {
    name: "list_notes",
    title: "列出笔记",
    description:
      "列出笔记（不含日记），置顶在前、最近修改在前。可按文件夹、标签筛选，或查看回收站。返回摘要；正文用 get_note 读取。",
    inputSchema: obj({
      folder_id: S.str("只看这个文件夹里的笔记"),
      include_subfolders: S.bool("与 folder_id 一起用：包括子文件夹里的笔记，默认 false"),
      tag: S.str("只看带这个标签的笔记（不含 #）"),
      trash: S.bool("true 时列出回收站（含被删除的日记）"),
      limit: S.int("最多返回多少条，默认 50", 1, 500),
      offset: S.int("跳过前多少条，用于翻页"),
    }),
    annotations: READ,
    async run(a) {
      const folderId = str(a, "folder_id");
      const tag = str(a, "tag")?.replace(/^#/, "");
      const trash = bool(a, "trash") ?? false;
      const tree = await folderTree();
      let rows: repo.NoteSummary[];
      if (folderId && bool(a, "include_subfolders")) {
        const ids = new Set(subtreeIds(tree, folderId));
        rows = (await repo.listNotes({ tag })).filter((n) => n.folder_id && ids.has(n.folder_id));
      } else {
        rows = await repo.listNotes({ folderId, tag, trash });
      }
      const offset = num(a, "offset") ?? 0;
      const limit = num(a, "limit") ?? 50;
      return { total: rows.length, offset, notes: rows.slice(offset, offset + limit).map((n) => noteSummary(n, tree)) };
    },
  },
  {
    name: "get_note",
    title: "读取笔记",
    description: "按 id 读取一篇笔记或日记的全部内容，正文为 Markdown。",
    inputSchema: obj({ id: S.str("笔记 id") }, ["id"]),
    annotations: READ,
    async run(a) {
      const n = await liveNote(str(a, "id", true));
      const tree = await folderTree();
      return {
        ...noteSummary(n, tree),
        snippet: undefined,
        in_trash: n.deleted_at != null,
        markdown: docToMarkdown(parseStored(n.content)),
      };
    },
  },
  {
    name: "create_note",
    title: "新建笔记",
    description:
      "新建一篇笔记。正文用 Markdown：标题、列表、任务清单（- [ ] 事项）、表格、代码块、链接都会变成对应格式；图片 ![说明](https://…) 会嵌入成图片块（默认引用网络地址，download_images=true 则下载保存进笔记）；正文里的 #标签 会被识别为标签。",
    inputSchema: obj(
      {
        title: S.str("标题"),
        markdown: S.str("正文（Markdown）"),
        folder_id: S.str("放进这个文件夹，不填则不放进文件夹"),
        pinned: S.bool("是否置顶"),
        download_images: DOWNLOAD_IMAGES,
      },
      ["title"],
    ),
    annotations: WRITE,
    async run(a, fx) {
      const title = str(a, "title", true);
      const md = str(a, "markdown") ?? "";
      const folderId = str(a, "folder_id") ?? null;
      await checkFolder(folderId);
      const parsed = markdownToBlocks(md); // before creating: bad Markdown leaves nothing behind
      const { blocks, images } = await withImages(a, parsed);
      const id = await repo.createNote({ folderId, title });
      if (blocks.length) await saveDoc(id, { type: "doc", content: blocks }, fx);
      if (bool(a, "pinned")) await repo.setNotePinned(id, true);
      fx.said.push(`新建了笔记${quoted(title)}`);
      return { id, title, images };
    },
  },
  {
    name: "update_note",
    title: "修改笔记",
    description:
      "修改笔记或日记：改标题、用 markdown 替换全部正文、用 append_markdown 在末尾追加、移动文件夹、置顶。只传要改的字段。替换正文前先用 get_note 读取，以免丢掉原有内容；读到的 ![…](attachment:…) 是笔记里已有的图片，原样写回即可保留。",
    inputSchema: obj(
      {
        id: S.str("笔记 id"),
        title: S.str("新标题"),
        markdown: S.str("新的全部正文（Markdown），会替换原正文"),
        append_markdown: S.str("追加到正文末尾的内容（Markdown）"),
        folder_id: S.nullable("移到这个文件夹；null 表示移出文件夹（日记不能移动）"),
        pinned: S.bool("是否置顶"),
        download_images: DOWNLOAD_IMAGES,
      },
      ["id"],
    ),
    annotations: WRITE,
    async run(a, fx) {
      const id = str(a, "id", true);
      const n = await liveNote(id);
      if (n.deleted_at) throw new ToolError("这篇笔记在回收站里，先用 restore_note 恢复");
      if (has(a, "markdown") && has(a, "append_markdown")) throw new ToolError("markdown 和 append_markdown 只能选一个");
      const title = str(a, "title");
      if (title !== undefined && n.kind === "journal") throw new ToolError("日记没有标题");
      const changes: string[] = [];
      let images: Awaited<ReturnType<typeof withImages>>["images"];
      if (has(a, "markdown") || has(a, "append_markdown")) {
        const replace = has(a, "markdown");
        const kept = await withImages(a, markdownToBlocks(replace ? str(a, "markdown", true) : str(a, "append_markdown", true)));
        const added = kept.blocks;
        images = kept.images;
        const blocks = replace ? added : [...trimTrailing(parseStored(n.content).content ?? []), ...added];
        await saveDoc(id, { type: "doc", content: blocks }, fx, title);
        changes.push(replace ? "正文" : "追加内容");
      } else if (title !== undefined) {
        await repo.setNoteTitle(id, title);
        fx.notes.add(id);
      }
      if (title !== undefined) changes.unshift("标题");
      if (has(a, "folder_id")) {
        if (n.kind === "journal") throw new ToolError("日记不能放进文件夹");
        const folderId = nullable(a, "folder_id");
        await checkFolder(folderId);
        await repo.moveNote(id, folderId);
        changes.push("文件夹");
      }
      const pinned = bool(a, "pinned");
      if (pinned !== undefined) {
        await repo.setNotePinned(id, pinned);
        changes.push(pinned ? "置顶" : "取消置顶");
      }
      if (!changes.length) throw new ToolError("没有要修改的内容");
      const name = n.kind === "journal" ? `${n.journal_date} 的日记` : `笔记${quoted(title ?? n.title)}`;
      fx.said.push(`修改了${name}（${changes.join("、")}）`);
      return { id, changed: changes, images };
    },
  },
  {
    name: "delete_note",
    title: "删除笔记",
    description: "把笔记或日记移到回收站（可以用 restore_note 或在应用的回收站里恢复）。",
    inputSchema: obj({ id: S.str("笔记 id") }, ["id"]),
    annotations: REMOVE,
    async run(a, fx) {
      const n = await liveNote(str(a, "id", true));
      if (!n.deleted_at) await repo.trashNote(n.id);
      fx.notes.add(n.id);
      fx.said.push(`把${n.kind === "journal" ? `${n.journal_date} 的日记` : `笔记${quoted(n.title)}`}移到了回收站`);
      return { id: n.id, in_trash: true };
    },
  },
  {
    name: "restore_note",
    title: "恢复笔记",
    description: "把回收站里的笔记或日记恢复回来。",
    inputSchema: obj({ id: S.str("笔记 id") }, ["id"]),
    annotations: { ...WRITE, idempotentHint: true },
    async run(a, fx) {
      const n = await liveNote(str(a, "id", true));
      if (n.kind === "journal" && n.journal_date && (await repo.findJournal(n.journal_date)))
        throw new ToolError(`${n.journal_date} 已经有一篇日记了`);
      if (n.deleted_at) await repo.restoreNote(n.id);
      fx.notes.add(n.id);
      fx.said.push(`恢复了${n.kind === "journal" ? `${n.journal_date} 的日记` : `笔记${quoted(n.title)}`}`);
      return { id: n.id, in_trash: false };
    },
  },
  {
    name: "list_folders",
    title: "列出文件夹",
    description: "列出所有笔记文件夹（可多层），含路径和笔记数。",
    inputSchema: obj({}),
    annotations: READ,
    async run() {
      const tree = await folderTree();
      return {
        folders: tree.flat.map((f) => ({ id: f.id, name: f.name, parent_id: f.parent, path: f.path.join(" / "), notes: f.count })),
      };
    },
  },
  {
    name: "save_folder",
    title: "新建或修改文件夹",
    description: "不传 id 时新建文件夹；传 id 时重命名或移动它（parent_id 为 null 表示移到顶层）。",
    inputSchema: obj({
      id: S.str("要修改的文件夹 id；不传则新建"),
      name: S.str("名称（新建时必填）"),
      parent_id: S.nullable("上级文件夹 id；null 或不传表示顶层"),
    }),
    annotations: WRITE,
    async run(a, fx) {
      const id = str(a, "id");
      const name = str(a, "name")?.trim();
      const parentId = has(a, "parent_id") ? nullable(a, "parent_id") : undefined;
      if (parentId) await checkFolder(parentId);
      if (!id) {
        if (!name) throw new ToolError("新建文件夹需要 name");
        const nid = await repo.createFolder(name, parentId ?? null);
        fx.said.push(`新建了文件夹${quoted(name)}`);
        return { id: nid, name };
      }
      const tree = await folderTree();
      const f = tree.byId.get(id);
      if (!f) throw new ToolError(`没有 id 为 ${id} 的文件夹`);
      if (name === "") throw new ToolError("名称不能为空");
      if (name !== undefined && name !== f.name) await repo.renameFolder(id, name);
      if (parentId !== undefined && parentId !== f.parent && !(await repo.moveFolder(id, parentId)))
        throw new ToolError("不能把文件夹移到它自己或它的子文件夹里");
      fx.said.push(`修改了文件夹${quoted(name ?? f.name)}`);
      return { id, name: name ?? f.name };
    },
  },
  {
    name: "delete_folder",
    title: "删除文件夹",
    description: "删除文件夹及其所有子文件夹；里面的笔记全部移到回收站（笔记可恢复，文件夹不能）。",
    inputSchema: obj({ id: S.str("文件夹 id") }, ["id"]),
    annotations: REMOVE,
    async run(a, fx) {
      const id = str(a, "id", true);
      const tree = await folderTree();
      const f = tree.byId.get(id);
      if (!f) throw new ToolError(`没有 id 为 ${id} 的文件夹`);
      const ids = subtreeIds(tree, id);
      const notes = ids.reduce((n, i) => n + (tree.byId.get(i)?.count ?? 0), 0);
      await repo.deleteFolder(id);
      fx.said.push(`删除了文件夹${quoted(f.name)}，${notes} 篇笔记移到了回收站`);
      return { id, folders_deleted: ids.length, notes_trashed: notes };
    },
  },
  {
    name: "list_tags",
    title: "列出标签",
    description: "列出笔记和日记里用到的所有 #标签 及使用次数。",
    inputSchema: obj({}),
    annotations: READ,
    async run() {
      return { tags: await repo.listTags() };
    },
  },
];

// ---------- Journal ----------

function clock(d = new Date()): string {
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

/** Leads the blocks with the time, as quick capture does ("14:32 …"). */
function timed(blocks: JSONContent[]): JSONContent[] {
  const [first, ...rest] = blocks;
  const t = clock();
  if (first?.type === "paragraph") {
    return [{ ...first, content: [{ type: "text", text: `${t} ` }, ...(first.content ?? [])] }, ...rest];
  }
  return [{ type: "paragraph", content: [{ type: "text", text: t }] }, ...blocks];
}

const journalTools: Tool[] = [
  {
    name: "list_journal",
    title: "列出日记",
    description: "按日期列出日记（一天一篇），最新在前，返回摘要；全文用 get_journal 读取。",
    inputSchema: obj({
      from: S.date("从这天起（含）"),
      to: S.date("到这天为止（含）"),
      limit: S.int("最多返回多少篇，默认 31", 1, 366),
    }),
    annotations: READ,
    async run(a) {
      const rows = await repo.listJournalBetween(date(a, "from") ?? null, date(a, "to") ?? null, num(a, "limit") ?? 31);
      return {
        entries: rows
          .filter((r) => r.chars > 0 || r.image_count > 0)
          .map((r) => ({ id: r.id, date: r.journal_date, weekday: weekday(r.journal_date!), snippet: r.snippet, chars: r.chars, tags: tagList(r.tags), updated: stamp(r.updated_at) })),
      };
    },
  },
  {
    name: "get_journal",
    title: "读取日记",
    description: "读取某一天的日记全文（Markdown），默认今天。",
    inputSchema: obj({ date: S.date("日期，默认今天") }),
    annotations: READ,
    async run(a) {
      const day = date(a, "date") ?? today();
      const n = await repo.findJournal(day);
      if (!n) return { date: day, weekday: weekday(day), exists: false, markdown: "" };
      return {
        id: n.id,
        date: day,
        weekday: weekday(day),
        exists: true,
        markdown: docToMarkdown(parseStored(n.content)),
        tags: tagList(n.tags),
        updated: stamp(n.updated_at),
      };
    },
  },
  {
    name: "write_journal",
    title: "写日记",
    description:
      "写某一天的日记（默认今天，没有就新建）。mode=append（默认）追加到末尾，像速记一样默认在开头加上当前时间（如「14:32 …」）；mode=replace 替换整篇。内容为 Markdown。",
    inputSchema: obj(
      {
        markdown: S.str("内容（Markdown）"),
        date: S.date("日期，默认今天"),
        mode: S.enum(["append", "replace"], "append 追加（默认），replace 替换整篇"),
        timestamp: S.bool("追加时是否在开头加上当前时间，默认 true"),
        download_images: DOWNLOAD_IMAGES,
      },
      ["markdown"],
    ),
    annotations: WRITE,
    async run(a, fx) {
      const day = date(a, "date") ?? today();
      const mode = str(a, "mode") ?? "append";
      if (mode !== "append" && mode !== "replace") throw new ToolError("mode 只能是 append 或 replace");
      const parsed = markdownToBlocks(str(a, "markdown", true));
      if (!parsed.length && mode === "append") throw new ToolError("没有要写的内容");
      let { blocks: added, images } = await withImages(a, parsed);
      if (mode === "append" && (bool(a, "timestamp") ?? true)) added = timed(added);
      const id = await repo.ensureJournal(day);
      const n = await repo.getNote(id);
      const blocks = mode === "replace" ? added : [...trimTrailing(parseStored(n?.content ?? "").content ?? []), ...added];
      await saveDoc(id, { type: "doc", content: blocks }, fx);
      fx.said.push(`${mode === "replace" ? "改写" : "写入"}了 ${day} 的日记`);
      return { id, date: day, mode, images };
    },
  },
];

// ---------- Todos ----------

const PRIORITY = ["无", "低", "中", "高"];

function todoOut(t: repo.Todo) {
  return {
    id: t.id,
    title: t.title,
    note: t.note,
    done: !!t.done,
    due_date: t.due_date,
    priority: t.priority,
    priority_label: PRIORITY[t.priority] ?? String(t.priority),
    completed: stamp(t.completed_at),
    created: stamp(t.created_at),
  };
}

function priority(a: Args): number | undefined {
  const p = num(a, "priority");
  if (p === undefined) return undefined;
  if (![0, 1, 2, 3].includes(p)) throw new ToolError("priority 只能是 0（无）、1（低）、2（中）、3（高）");
  return p;
}

const todoTools: Tool[] = [
  {
    name: "list_todos",
    title: "列出待办",
    description:
      "列出待办。filter：today 今天及已过期未完成的，upcoming 以后到期的，all 全部未完成（默认），done 已完成（最近 200 条）。include_note_tasks 同时返回笔记里未勾选的任务清单项（只读，在笔记里修改）。",
    inputSchema: obj({
      filter: S.enum(["today", "upcoming", "all", "done"], "默认 all"),
      include_note_tasks: S.bool("同时返回笔记和日记里未勾选的 - [ ] 项"),
    }),
    annotations: READ,
    async run(a) {
      const filter = (str(a, "filter") ?? "all") as repo.TodoFilter;
      if (!["today", "upcoming", "all", "done"].includes(filter)) throw new ToolError("filter 只能是 today、upcoming、all、done");
      const todos = (await repo.listTodos(filter)).map(todoOut);
      if (!bool(a, "include_note_tasks")) return { today: today(), todos };
      const tasks = await repo.listOpenTasks();
      return {
        today: today(),
        todos,
        note_tasks: tasks.map((t) => ({ note_id: t.noteId, note_title: t.noteTitle, journal_date: t.journalDate, text: t.text })),
      };
    },
  },
  {
    name: "save_todo",
    title: "新建或修改待办",
    description: "不传 id 时新建待办（需要 title）；传 id 时只修改给出的字段，done=true 标记完成。",
    inputSchema: obj({
      id: S.str("要修改的待办 id；不传则新建"),
      title: S.str("标题"),
      note: S.str("备注"),
      due_date: { type: ["string", "null"], pattern: DATE_RE.source, description: "截止日期 YYYY-MM-DD；null 清除" },
      priority: S.int("优先级：0 无，1 低，2 中，3 高", 0, 3),
      done: S.bool("是否已完成"),
    }),
    annotations: WRITE,
    async run(a, fx) {
      let id = str(a, "id");
      const title = str(a, "title");
      const due = has(a, "due_date") ? nullable(a, "due_date") : undefined;
      if (due && !DATE_RE.test(due)) throw new ToolError("due_date 应为 YYYY-MM-DD 格式的日期");
      const patch: Parameters<typeof repo.updateTodo>[1] = {};
      if (has(a, "note")) patch.note = str(a, "note") ?? "";
      const p = priority(a);
      if (p !== undefined) patch.priority = p;
      const done = bool(a, "done");
      let created = false;
      if (!id) {
        if (!title?.trim()) throw new ToolError("新建待办需要 title");
        id = await repo.createTodo(title.trim(), due ?? null);
        created = true;
      } else {
        const t = await repo.getTodo(id);
        if (!t || (t as { deleted_at?: number | null }).deleted_at) throw new ToolError(`没有 id 为 ${id} 的待办`);
        if (title !== undefined) {
          if (!title.trim()) throw new ToolError("标题不能为空");
          patch.title = title.trim();
        }
        if (due !== undefined) patch.due_date = due;
      }
      await repo.updateTodo(id, patch);
      if (done !== undefined) await repo.setTodoDone(id, done);
      const t = (await repo.getTodo(id))!;
      fx.said.push(created ? `新建了待办${quoted(t.title)}` : done ? `完成了待办${quoted(t.title)}` : `修改了待办${quoted(t.title)}`);
      return todoOut(t);
    },
  },
  {
    name: "delete_todo",
    title: "删除待办",
    description: "删除一条待办。",
    inputSchema: obj({ id: S.str("待办 id") }, ["id"]),
    annotations: REMOVE,
    async run(a, fx) {
      const id = str(a, "id", true);
      const t = await repo.getTodo(id);
      if (!t) throw new ToolError(`没有 id 为 ${id} 的待办`);
      await repo.deleteTodo(id);
      fx.said.push(`删除了待办${quoted(t.title)}`);
      return { id, deleted: true };
    },
  },
];

// ---------- Ledger ----------

/**
 * A category from what an agent wrote: a key ("lunch"), a name ("午餐"), or
 * "餐饮 · 午餐" / "餐饮/午餐". The type narrows names that both sides use.
 */
function resolveCategory(input: string, type: repo.TxType): string {
  const s = input.trim();
  if (ofType(s, type)) return s;
  const groups = CATEGORIES[type];
  const parts = s.split(/\s*[·/／>]\s*/).filter(Boolean);
  if (parts.length === 2) {
    const grp = groups.find((g) => g.label === parts[0]);
    const sub = grp?.subs.find((c) => c.label === parts[1]);
    if (sub) return sub.key;
  }
  const grp = groups.find((g) => g.label === s);
  if (grp) return grp.key;
  const subs = groups.flatMap((g) => g.subs.filter((c) => c.label === s));
  if (subs.length === 1) return subs[0]!.key;
  if (subs.length > 1) throw new ToolError(`「${s}」有多个：${subs.map((c) => fullLabel(c.key)).join("、")}，请写清楚`);
  // "住宿" for 酒店住宿: a name that only one category's contains.
  const near = keysNamed(s).filter((k) => ofType(k, type));
  if (near.length === 1) return near[0]!;
  throw new ToolError(
    `没有叫「${s}」的${type === "expense" ? "支出" : "收入"}分类` +
      (near.length ? `，可能是：${near.slice(0, 8).map(fullLabel).join("、")}` : "，用 list_categories 查看"),
  );
}

/** Keys a category filter covers: a group brings its subcategories. */
function categoryFilter(input: string, type?: repo.TxType): string[] {
  const types: repo.TxType[] = type ? [type] : ["expense", "income"];
  for (const t of types) {
    try {
      const key = resolveCategory(input, t);
      return isGroup(key) ? [key, ...groupOf(key).subs.map((c) => c.key)] : [key];
    } catch {
      /* try the other type */
    }
  }
  const keys = keysNamed(input);
  if (!keys.length) throw new ToolError(`没有叫「${input}」的分类，用 list_categories 查看`);
  return keys;
}

function txOut(t: repo.Transaction & Partial<Omit<repo.TripExpense, "trip_id">>) {
  return {
    id: t.id,
    type: t.type,
    amount: money(t.amount),
    category: t.category,
    category_label: fullLabel(t.category),
    note: t.note,
    date: t.date,
    ...(t.trip_id
      ? {
          trip_id: t.trip_id,
          trip: t.trip_name,
          bill_total: money(t.orig_amount),
          bill_currency: t.cur || "CNY",
        }
      : {}),
    ...(t.sub_id ? { subscription_id: t.sub_id, subscription: t.sub_name } : {}),
  };
}

function monthRange(m: string): [string, string] {
  return [`${m}-01`, `${m}-31`];
}

const ledgerTools: Tool[] = [
  {
    name: "list_categories",
    title: "列出记账分类",
    description: "列出记账分类：两级（大类和子类），每个都有 key 和名称。记账时 category 可以填 key 或名称。",
    inputSchema: obj({ type: S.enum(["expense", "income"], "只看支出或收入的分类") }),
    annotations: READ,
    async run(a) {
      const type = str(a, "type") as repo.TxType | undefined;
      const out = (t: repo.TxType) => CATEGORIES[t].map((g) => ({ key: g.key, label: g.label, subs: g.subs.map((c) => ({ key: c.key, label: c.label })) }));
      return type ? { [type]: out(type) } : { expense: out("expense"), income: out("income") };
    },
  },
  {
    name: "list_transactions",
    title: "查询账目",
    description:
      "查询记账流水，最新在前。金额单位为元。不给日期范围时默认本月。事项（旅行等）里的支出 amount 是我的份额，bill_total 是整单金额。",
    inputSchema: obj({
      month: { type: "string", pattern: MONTH_RE.source, description: "月份 YYYY-MM" },
      from: S.date("开始日期（含）"),
      to: S.date("结束日期（含）"),
      type: S.enum(["expense", "income"], "只看支出或收入"),
      category: S.str("分类 key 或名称；大类包含其子类"),
      trip_id: S.str("只看这个事项的"),
      exclude_trips: S.bool("只看日常账目（不含事项）"),
      query: S.str("在备注里搜索"),
      limit: S.int("最多返回多少条，默认 200", 1, 2000),
    }),
    annotations: READ,
    async run(a) {
      const m = month(a, "month");
      let from = date(a, "from");
      let to = date(a, "to");
      if (m) [from, to] = monthRange(m);
      else if (!from && !to) [from, to] = monthRange(monthOf(today()));
      const type = str(a, "type") as repo.TxType | undefined;
      const cat = str(a, "category");
      const trip = str(a, "trip_id");
      const rows = await repo.queryTransactions({
        from,
        to,
        type,
        categories: cat ? categoryFilter(cat, type) : undefined,
        scope: trip ? { trip } : bool(a, "exclude_trips") ? "daily" : "all",
        text: str(a, "query"),
        limit: num(a, "limit") ?? 200,
      });
      const sum = (t: repo.TxType) => money(rows.filter((r) => r.type === t).reduce((s, r) => s + r.amount, 0));
      return { from: from ?? null, to: to ?? null, count: rows.length, income: sum("income"), expense: sum("expense"), transactions: rows.map(txOut) };
    },
  },
  {
    name: "ledger_summary",
    title: "月度收支统计",
    description: "某个月（默认本月）的收入、支出、结余、日均支出、与上月对比、按分类的支出构成，以及近几个月的收支趋势。金额单位为元。",
    inputSchema: obj({
      month: { type: "string", pattern: MONTH_RE.source, description: "月份 YYYY-MM，默认本月" },
      trend_months: S.int("趋势包含最近几个月，默认 6", 1, 36),
      exclude_trips: S.bool("只统计日常账目（不含事项）"),
    }),
    annotations: READ,
    async run(a) {
      const m = month(a, "month") ?? monthOf(today());
      const scope: repo.TxScope = bool(a, "exclude_trips") ? "daily" : "all";
      const n = num(a, "trend_months") ?? 6;
      const trend = await repo.monthlyTotals(addMonths(m, -(n - 1)), m, scope);
      const at = (mm: string) => trend.find((t) => t.month === mm) ?? { month: mm, income: 0, expense: 0 };
      const cur = at(m);
      const prev = (await repo.monthlyTotals(addMonths(m, -1), addMonths(m, -1), scope))[0] ?? { income: 0, expense: 0 };
      const cats = await repo.categoryMonthly(m, m, scope);
      const groups = new Map<string, { key: string; label: string; amount: number; count: number; subs: { key: string; label: string; amount: number; count: number }[] }>();
      for (const c of cats) {
        const g = groupOf(c.category);
        let row = groups.get(g.key);
        if (!row) groups.set(g.key, (row = { key: g.key, label: g.label, amount: 0, count: 0, subs: [] }));
        row.amount += c.total;
        row.count += c.count;
        row.subs.push({ key: c.category, label: c.category === g.key ? "未细分" : category(c.category).label, amount: money(c.total), count: c.count });
      }
      const isNow = m === monthOf(today());
      const days = isNow ? Number(today().slice(8)) : new Date(Number(m.slice(0, 4)), Number(m.slice(5)), 0).getDate();
      return {
        month: m,
        income: money(cur.income),
        expense: money(cur.expense),
        balance: money(cur.income - cur.expense),
        daily_average_expense: money(Math.round(cur.expense / days)),
        previous_month: { month: addMonths(m, -1), income: money(prev.income), expense: money(prev.expense) },
        by_category: [...groups.values()]
          .sort((x, y) => y.amount - x.amount)
          .map((g) => ({
            ...g,
            amount: money(g.amount),
            share: cur.expense ? Math.round((g.amount / cur.expense) * 1000) / 10 : 0,
            subs: g.subs.sort((x, y) => y.amount - x.amount),
          })),
        trips: scope === "all" ? (await repo.tripsInMonth(m)).map((t) => ({ id: t.id, name: t.name, my_share: money(t.total) })) : undefined,
        trend: trend.map((t) => ({ month: t.month, income: money(t.income), expense: money(t.expense) })),
      };
    },
  },
  {
    name: "save_transaction",
    title: "记一笔 / 修改账目",
    description:
      "不传 id 时记一笔新的收入或支出；传 id 时修改它（只传要改的字段）。amount 单位为元。category 填分类 key 或名称（如「午餐」「餐饮」「工资」）。事项里的支出请用 save_trip_expense。",
    inputSchema: obj({
      id: S.str("要修改的账目 id；不传则新建"),
      type: S.enum(["expense", "income"], "支出或收入（新建时必填）"),
      amount: S.num("金额（元），正数"),
      category: S.str("分类 key 或名称（新建时必填）"),
      note: S.str("备注"),
      date: S.date("日期，默认今天"),
    }),
    annotations: WRITE,
    async run(a, fx) {
      const id = str(a, "id");
      const old = id ? await repo.getTransaction(id) : undefined;
      if (id && (!old || (old as { deleted_at?: number | null }).deleted_at)) throw new ToolError(`没有 id 为 ${id} 的账目`);
      if (old?.trip_id) throw new ToolError("这是事项里的支出，请用 save_trip_expense 修改");
      const type = (str(a, "type") ?? old?.type) as repo.TxType | undefined;
      if (type !== "expense" && type !== "income") throw new ToolError("type 只能是 expense（支出）或 income（收入）");
      const amount = cents(a, "amount") ?? old?.amount;
      if (!amount) throw new ToolError("需要大于 0 的 amount");
      const catIn = str(a, "category");
      const cat = catIn !== undefined ? resolveCategory(catIn, type) : old?.category;
      if (!cat) throw new ToolError("需要 category");
      if (catIn === undefined && old && type !== old.type) throw new ToolError("改了收支类型，也请给出新的 category");
      const input: repo.TxInput = { type, amount, category: cat, note: str(a, "note") ?? old?.note ?? "", date: date(a, "date") ?? old?.date ?? today() };
      const nid = await repo.saveTransaction(input, id);
      fx.said.push(`${id ? "修改了" : "记了"}一笔${type === "expense" ? "支出" : "收入"}：${fullLabel(cat)} ¥${money(amount).toFixed(2)}`);
      return txOut({ ...input, id: nid, created_at: Date.now(), trip_id: null, trip_name: null, sub_id: old?.sub_id ?? null, sub_name: null });
    },
  },
  {
    name: "delete_transaction",
    title: "删除账目",
    description: "删除一笔账目（包括事项里的支出）。",
    inputSchema: obj({ id: S.str("账目 id") }, ["id"]),
    annotations: REMOVE,
    async run(a, fx) {
      const id = str(a, "id", true);
      const t = await repo.getTransaction(id);
      if (!t) throw new ToolError(`没有 id 为 ${id} 的账目`);
      await repo.deleteTransaction(id);
      fx.said.push(`删除了一笔账目：${fullLabel(t.category)} ¥${money(t.amount).toFixed(2)}`);
      return { id, deleted: true };
    },
  },
];

// ---------- Trips ----------

const everyone = (trip: repo.Trip): Member[] => [{ id: ME, name: "我" }, ...parseMembers(trip.members)];

async function liveTrip(id: string): Promise<repo.Trip> {
  const t = await repo.getTrip(id);
  if (!t) throw new ToolError(`没有 id 为 ${id} 的事项，用 list_trips 查看`);
  return t;
}

/** A member by name ("我" is me), or by id. */
function memberId(trip: repo.Trip, name: string): string {
  const s = name.trim();
  if (s === "我" || s.toLowerCase() === "me") return ME;
  const m = everyone(trip).find((x) => x.name === s || x.id === s);
  if (!m) throw new ToolError(`事项「${trip.name}」里没有「${s}」，成员有：${everyone(trip).map((x) => x.name).join("、")}`);
  return m.id;
}

/** "" for CNY, else the trip's currency; anything else is refused. */
function curOf(trip: repo.Trip, input: string | undefined, fallback: string): string {
  if (input === undefined) return fallback;
  const s = input.trim().toUpperCase();
  if (s === "" || s === "CNY" || s === "RMB" || input.trim() === "人民币") return "";
  if (trip.cur && (s === trip.cur || input.trim() === currency(trip.cur).label)) return trip.cur;
  throw new ToolError(trip.cur ? `这个事项只能用人民币或${currency(trip.cur).label}（${trip.cur}）` : "这个事项没有设外币，只能用人民币");
}

function curCode(input: string | undefined): string | undefined {
  if (input === undefined) return undefined;
  const s = input.trim();
  if (s === "" || /^(cny|rmb)$/i.test(s) || s === "人民币") return "";
  const c = CURRENCIES.find((x) => x.code === s.toUpperCase() || x.label === s);
  if (!c) throw new ToolError(`不支持的币种「${s}」，可用：${CURRENCIES.map((x) => `${x.code}（${x.label}）`).join("、")}`);
  return c.code;
}

const nameIn = (members: Member[], id: string) => members.find((m) => m.id === id)?.name ?? "已移除的成员";

function splitOut(split: Split, members: Member[], cur: string | null) {
  if (split.mode === "equal") return { mode: "equal", among: split.ids.map((id) => nameIn(members, id)) };
  return {
    mode: "amount",
    amounts: Object.fromEntries(Object.entries(split.amounts).map(([id, v]) => [nameIn(members, id), money(v)])),
    currency: cur || "CNY",
  };
}

async function liveSub(id: string): Promise<repo.Subscription> {
  const s = await repo.getSubscription(id);
  if (!s) throw new ToolError(`没有 id 为 ${id} 的订阅，用 list_subscriptions 查看`);
  return s;
}

const UNITS: Record<string, CycleUnit> = { week: "week", month: "month", year: "year" };

/** A subscription for the agent; money in CNY yuan, plus the original when it is charged in a foreign currency. */
function subOut(s: repo.Subscription & Partial<Pick<repo.SubscriptionSummary, "paid" | "count" | "last_date">>, t: string) {
  const cny = toCny(s.amount, s.cur, s.rate);
  return {
    id: s.id,
    name: s.name,
    amount: money(cny),
    ...(s.cur ? { original_amount: money(s.amount), currency: s.cur, rate: s.rate } : {}),
    cycle: cycleLabel(s),
    unit: s.unit,
    every: s.every,
    category: s.category,
    category_label: fullLabel(s.category),
    per_month: money(monthlyCost(cny, s)),
    per_year: money(yearlyCost(cny, s)),
    start_date: s.start_date,
    next_charge: s.end_date ? null : upcomingCharge(s.start_date, s, t, s.last_date),
    stopped_on: s.end_date,
    charges_recorded: s.count,
    paid_total: s.paid === undefined ? undefined : money(s.paid),
    note: s.note || undefined,
  };
}

const subscriptionTools: Tool[] = [
  {
    name: "list_subscriptions",
    title: "列出订阅",
    description:
      "列出订阅（会员、软件、云服务等定期扣款）：金额、周期、折合每月/每年、下次扣款日、已记录的扣款合计。到期的扣款会自动记成支出。金额单位为人民币元；外币订阅另给 original_amount、currency 和 rate。",
    inputSchema: obj({ include_stopped: S.bool("包括已停用的，默认 true") }),
    annotations: READ,
    async run(a) {
      const t = today();
      const rows = await repo.listSubscriptions();
      const live = rows.filter((s) => !s.end_date);
      const cny = (s: repo.Subscription) => toCny(s.amount, s.cur, s.rate);
      return {
        monthly_total: money(live.reduce((x, s) => x + monthlyCost(cny(s), s), 0)),
        yearly_total: money(live.reduce((x, s) => x + yearlyCost(cny(s), s), 0)),
        subscriptions: rows.filter((s) => (bool(a, "include_stopped") ?? true) || !s.end_date).map((s) => subOut(s, t)),
      };
    },
  },
  {
    name: "save_subscription",
    title: "新建或修改订阅",
    description:
      "不传 id 时新建订阅（需要 name 和 amount）；传 id 时只修改给出的字段。到扣款日会自动记一笔支出，计入月度记账。" +
      "周期用 unit（week / month / year）和 every 表示：每月 month×1，每季度 month×3，每半年 month×6，每年 year×1。" +
      "start_date 是首次扣款日，之后按周期顺延（默认今天；今天就扣的会立刻记一笔）。新建时 start_date 在过去的，默认只从下次扣款开始记，backfill=true 才补记过去的扣款。" +
      "外币订阅（如美元付费的软件）给 currency 和 rate（1 单位外币 = 多少人民币），amount 按外币填，扣款按汇率折成人民币记账；改汇率只影响以后的扣款。" +
      "停用：stopped_on 填停用日期（这天及之后不再记账；早于今天时，那之后已自动记的扣款会删掉）；恢复：stopped_on 传 null，从今天起继续记，停用期间的不补。" +
      "改周期或首次扣款日不会改动已记的扣款，从今天起按新日程记。",
    inputSchema: obj({
      id: S.str("要修改的订阅 id；不传则新建"),
      name: S.str("名称，如 Netflix、iCloud+"),
      amount: S.num("每次扣款金额（currency 的单位，默认人民币元）"),
      currency: S.str(`币种，默认 CNY。可用：${CURRENCIES.map((c) => c.code).join(" ")}`),
      rate: S.num("汇率：1 单位外币 = 多少人民币（用外币时必填）"),
      unit: S.enum(["week", "month", "year"], "周期单位，新建默认 month"),
      every: S.int("每几个 unit 扣一次，默认 1", 1, 120),
      category: S.str("记到哪个支出分类（key 或名称），新建默认「软件订阅」"),
      start_date: S.date("首次扣款日，新建默认今天"),
      backfill: S.bool("新建时补记 start_date 到昨天之间的扣款，默认 false"),
      stopped_on: { type: ["string", "null"], pattern: DATE_RE.source, description: "停用日期；null 表示恢复" },
      note: S.str("备注"),
    }),
    annotations: WRITE,
    async run(a, fx) {
      const id = str(a, "id");
      const old = id ? await liveSub(id) : undefined;
      if (old && has(a, "backfill")) throw new ToolError("backfill 只用于新建；要补记已有订阅的扣款请用 save_transaction");
      const name = (str(a, "name") ?? old?.name ?? "").trim();
      if (!name) throw new ToolError("需要 name");
      const amount = cents(a, "amount") ?? old?.amount;
      if (!amount) throw new ToolError("需要大于 0 的 amount");
      const cur = curCode(str(a, "currency")) ?? old?.cur ?? "";
      const rate = cur ? (num(a, "rate") ?? (old?.cur === cur ? old.rate : undefined)) : 1;
      if (!rate || rate <= 0) throw new ToolError("用外币时需要大于 0 的 rate（1 单位外币 = 多少人民币）");
      const unitIn = str(a, "unit");
      if (unitIn !== undefined && !UNITS[unitIn]) throw new ToolError("unit 只能是 week、month 或 year");
      const unit = unitIn ? UNITS[unitIn]! : (old?.unit ?? "month");
      const every = num(a, "every") ?? old?.every ?? 1;
      if (!Number.isInteger(every) || every < 1 || every > 120) throw new ToolError("every 应为 1 到 120 的整数");
      const catIn = str(a, "category");
      const category = catIn !== undefined ? resolveCategory(catIn, "expense") : (old?.category ?? "software");
      const t = today();
      const start = date(a, "start_date") ?? old?.start_date ?? t;
      let end = old?.end_date ?? null;
      if (has(a, "stopped_on")) {
        end = nullable(a, "stopped_on");
        if (end && !DATE_RE.test(end)) throw new ToolError("stopped_on 应为 YYYY-MM-DD 格式的日期，或 null");
      }
      if (end && end < start) throw new ToolError("stopped_on 不能早于 start_date");

      const before = new Map((old ? await repo.subscriptionCharges(old.id) : []).map((c) => [c.id, c]));
      const nid = await repo.saveSubscription(
        {
          name,
          amount,
          cur,
          rate,
          category,
          unit,
          every,
          start_date: start,
          track_from: old ? undefined : bool(a, "backfill") ? start : t,
          end_date: end,
          note: str(a, "note") ?? old?.note ?? "",
        },
        old?.id,
      );
      const after = await repo.subscriptionCharges(nid);
      const oldestFirst = (x: { date: string }, y: { date: string }) => x.date.localeCompare(y.date);
      const recorded = after.filter((c) => !before.has(c.id)).sort(oldestFirst);
      const removed = [...before.values()].filter((c) => !after.some((x) => x.id === c.id)).sort(oldestFirst);
      const sum = (cs: { amount: number }[]) => money(cs.reduce((x, c) => x + c.amount, 0)).toFixed(2);

      const price = `${cur ? formatCur(amount, cur) : `¥${money(amount).toFixed(2)}`}/${cycleShort({ unit, every })}`;
      if (!old) fx.said.push(`新建了订阅${quoted(name)}（${price}）`);
      else if (end && !old.end_date) fx.said.push(`停用了订阅${quoted(name)}（${end} 起）`);
      else if (!end && old.end_date) fx.said.push(`恢复了订阅${quoted(name)}`);
      else fx.said.push(`修改了订阅${quoted(name)}`);
      if (recorded.length) fx.said.push(`记了 ${recorded.length} 笔扣款，共 ¥${sum(recorded)}`);
      if (removed.length) fx.said.push(`删掉了停用日之后的 ${removed.length} 笔扣款，共 ¥${sum(removed)}`);

      const summary = (await repo.listSubscriptions()).find((s) => s.id === nid);
      return {
        ...subOut(summary ?? (await liveSub(nid)), t),
        recorded_charges: recorded.map((c) => ({ id: c.id, date: c.date, amount: money(c.amount) })),
        removed_charges: removed.map((c) => ({ id: c.id, date: c.date, amount: money(c.amount) })),
      };
    },
  },
  {
    name: "delete_subscription",
    title: "删除订阅",
    description:
      "删除订阅，连同它已记的所有扣款（在应用里删除可撤销，这里删除后需在应用中处理）。只是不再续费、想保留扣款记录的，用 save_subscription 的 stopped_on 停用。",
    inputSchema: obj({ id: S.str("订阅 id") }, ["id"]),
    annotations: REMOVE,
    async run(a, fx) {
      const sub = await liveSub(str(a, "id", true));
      const charges = await repo.subscriptionCharges(sub.id);
      await repo.deleteSubscription(sub.id);
      fx.said.push(`删除了订阅${quoted(sub.name)}${charges.length ? `及其 ${charges.length} 笔扣款` : ""}`);
      return { id: sub.id, deleted: true, charges_deleted: charges.length };
    },
  },
];

const tripTools: Tool[] = [
  {
    name: "list_trips",
    title: "列出事项",
    description: "列出事项预算（旅行、装修等）：日期、预算、已花（全组）、我的份额、计划合计、外币与汇率、成员。金额单位为人民币元。",
    inputSchema: obj({ include_archived: S.bool("包括已归档的，默认 true") }),
    annotations: READ,
    async run(a) {
      const rows = await repo.listTrips();
      return {
        trips: rows
          .filter((t) => (bool(a, "include_archived") ?? true) || !t.archived)
          .map((t) => ({
            id: t.id,
            name: t.name,
            start_date: t.start_date,
            end_date: t.end_date,
            budget: money(t.budget),
            planned: money(t.planned),
            spent: money(t.spent),
            my_share: money(t.mine),
            records: t.count,
            currency: t.cur || "CNY",
            rate: t.cur ? t.rate : undefined,
            members: everyone(t).map((m) => m.name),
            archived: !!t.archived,
            note: t.note,
          })),
      };
    },
  },
  {
    name: "get_trip",
    title: "读取事项",
    description: "读取一个事项的全部内容：计划（及每条的实际花费）、支出（谁付、怎么分）、结算记录、每人余额和建议的结算转账。",
    inputSchema: obj({ id: S.str("事项 id") }, ["id"]),
    annotations: READ,
    async run(a) {
      const trip = await liveTrip(str(a, "id", true));
      const [plans, expenses, settlements] = await Promise.all([
        repo.listPlans(trip.id),
        repo.listTripExpenses(trip.id),
        repo.listSettlements(trip.id),
      ]);
      const members = everyone(trip);
      const rate = trip.rate;
      const cny = (amount: number, cur: string | null) => (cur ? Math.round(amount * rate) : amount);
      const bal = balances(
        members.map((m) => m.id),
        expenses.map((e) => ({ amount: e.orig_amount, cur: e.cur, payer: e.payer || ME, split: parseSplit(e.split) })),
        settlements,
        rate,
      );
      return {
        id: trip.id,
        name: trip.name,
        start_date: trip.start_date,
        end_date: trip.end_date,
        budget: money(trip.budget),
        currency: trip.cur || "CNY",
        rate: trip.cur ? rate : undefined,
        members: members.map((m) => m.name),
        note: trip.note,
        archived: !!trip.archived,
        plans: plans.map((p) => ({
          id: p.id,
          title: p.title,
          category: p.category,
          category_label: fullLabel(p.category),
          amount: money(p.amount),
          currency: p.cur || "CNY",
          amount_cny: money(cny(p.amount, p.cur)),
          actual_cny: money(expenses.filter((e) => e.plan_id === p.id).reduce((s, e) => s + cny(e.orig_amount, e.cur), 0)),
        })),
        expenses: expenses.map((e) => ({
          id: e.id,
          date: e.date,
          category: e.category,
          category_label: fullLabel(e.category),
          note: e.note,
          amount: money(e.orig_amount),
          currency: e.cur || "CNY",
          amount_cny: money(cny(e.orig_amount, e.cur)),
          my_share_cny: money(e.amount),
          payer: nameIn(members, e.payer || ME),
          split: splitOut(parseSplit(e.split), members, e.cur),
          plan_id: e.plan_id,
        })),
        settlements: settlements.map((s) => ({ id: s.id, date: s.date, from: nameIn(members, s.from_id), to: nameIn(members, s.to_id), amount_cny: money(s.amount) })),
        balances: bal.map((b) => ({ member: nameIn(members, b.id), paid_cny: money(b.paid), share_cny: money(b.owed), net_cny: money(b.net) })),
        suggested_transfers: settleUp(bal).map((s) => ({ from: nameIn(members, s.from_id), to: nameIn(members, s.to_id), amount_cny: money(s.amount) })),
      };
    },
  },
  {
    name: "save_trip",
    title: "新建或修改事项",
    description:
      "不传 id 时新建事项（需要 name）；传 id 时只修改给出的字段。budget 为全组总预算（人民币元）。可设一种外币 currency（如 JPY）和汇率 rate（1 单位外币 = 多少人民币），改汇率会重算所有外币账目。members 是同行的人的名字（不含「我」），修改时给出完整名单。",
    inputSchema: obj({
      id: S.str("要修改的事项 id；不传则新建"),
      name: S.str("名称"),
      start_date: { type: ["string", "null"], pattern: DATE_RE.source, description: "开始日期" },
      end_date: { type: ["string", "null"], pattern: DATE_RE.source, description: "结束日期" },
      budget: S.num("全组总预算（人民币元），0 表示不设"),
      currency: S.str(`外币代码，"" 或 CNY 表示不用外币。可用：${CURRENCIES.map((c) => c.code).join(" ")}`),
      rate: S.num("汇率：1 单位外币 = 多少人民币"),
      members: S.strs("同行的人（不含「我」）"),
      note: S.str("备注"),
      archived: S.bool("是否归档"),
    }),
    annotations: WRITE,
    async run(a, fx) {
      const id = str(a, "id");
      const old = id ? await liveTrip(id) : undefined;
      const name = (str(a, "name") ?? old?.name ?? "").trim();
      if (!name) throw new ToolError("需要 name");
      const cur = curCode(str(a, "currency")) ?? old?.cur ?? "";
      const rate = num(a, "rate") ?? (old && old.cur === cur ? old.rate : undefined);
      if (cur && (!rate || rate <= 0)) throw new ToolError("用外币时需要大于 0 的 rate（1 单位外币 = 多少人民币）");
      if (old && old.cur && cur !== old.cur) {
        const [plans, expenses] = await Promise.all([repo.listPlans(old.id), repo.listTripExpenses(old.id)]);
        if (plans.some((p) => p.cur) || expenses.some((e) => e.cur))
          throw new ToolError(`已经有${currency(old.cur).label}的记录，不能更换币种`);
      }
      let members = old ? parseMembers(old.members) : [];
      if (has(a, "members")) {
        const names = a.members;
        if (!Array.isArray(names) || names.some((n) => typeof n !== "string")) throw new ToolError("members 应为名字列表");
        const wanted = [...new Set((names as string[]).map((n) => n.trim()).filter((n) => n && n !== "我"))];
        const next = wanted.map((n) => members.find((m) => m.name === n) ?? { id: newId(), name: n });
        if (old) {
          const gone = members.filter((m) => !next.some((x) => x.id === m.id));
          if (gone.length) {
            const [expenses, settlements] = await Promise.all([repo.listTripExpenses(old.id), repo.listSettlements(old.id)]);
            const used = new Set<string>();
            for (const e of expenses) {
              used.add(e.payer);
              const s = parseSplit(e.split);
              for (const k of s.mode === "equal" ? s.ids : Object.keys(s.amounts)) used.add(k);
            }
            for (const s of settlements) used.add(s.from_id), used.add(s.to_id);
            const blocked = gone.filter((m) => used.has(m.id));
            if (blocked.length) throw new ToolError(`${blocked.map((m) => m.name).join("、")} 已有账目或结算，不能移除`);
          }
        }
        members = next;
      }
      const startIn = has(a, "start_date") ? nullable(a, "start_date") : undefined;
      const endIn = has(a, "end_date") ? nullable(a, "end_date") : undefined;
      for (const d of [startIn, endIn]) if (d && !DATE_RE.test(d)) throw new ToolError("日期应为 YYYY-MM-DD");
      const input: repo.TripInput = {
        name,
        start_date: startIn !== undefined ? startIn : (old?.start_date ?? null),
        end_date: endIn !== undefined ? endIn : (old?.end_date ?? null),
        budget: cents(a, "budget") ?? old?.budget ?? 0,
        cur,
        rate: cur ? rate! : 1,
        members,
        note: str(a, "note") ?? old?.note ?? "",
        archived: bool(a, "archived") ?? !!old?.archived,
      };
      const nid = await repo.saveTrip(input, id);
      fx.said.push(`${id ? "修改" : "新建"}了事项${quoted(name)}`);
      return { id: nid, name };
    },
  },
  {
    name: "delete_trip",
    title: "删除事项",
    description: "删除事项，连同它的计划、支出和结算（在应用里删除后可撤销，这里删除后需在应用中处理）。",
    inputSchema: obj({ id: S.str("事项 id") }, ["id"]),
    annotations: REMOVE,
    async run(a, fx) {
      const trip = await liveTrip(str(a, "id", true));
      await repo.deleteTrip(trip.id);
      fx.said.push(`删除了事项${quoted(trip.name)}`);
      return { id: trip.id, deleted: true };
    },
  },
  {
    name: "save_trip_expense",
    title: "记事项支出",
    description:
      "在事项里记一笔支出（或传 id 修改）。amount 是整单金额，单位为 currency（默认事项的外币，没有外币则人民币）。payer 是谁付的（默认「我」），默认在所有成员中均分；split_among 指定在哪些人中均分，split_amounts 逐人指定金额（合计须等于 amount）。我的份额会自动计入月度账目。",
    inputSchema: obj(
      {
        id: S.str("要修改的支出 id；不传则新建"),
        trip_id: S.str("事项 id"),
        amount: S.num("整单金额"),
        currency: S.str("CNY 或事项的外币代码"),
        category: S.str("支出分类 key 或名称"),
        note: S.str("备注"),
        date: S.date("日期，默认今天"),
        plan_id: { type: ["string", "null"], description: "对应的计划 id（「记实际」），null 表示计划外" },
        payer: S.str("付款人名字，「我」表示自己"),
        split_among: S.strs("在这些人中均分（名字，「我」表示自己）"),
        split_amounts: { type: "object", additionalProperties: { type: "number" }, description: "逐人金额，如 {\"我\": 100, \"小王\": 50}" },
      },
      ["trip_id"],
    ),
    annotations: WRITE,
    async run(a, fx) {
      const trip = await liveTrip(str(a, "trip_id", true));
      const id = str(a, "id");
      const old = id ? (await repo.listTripExpenses(trip.id)).find((e) => e.id === id) : undefined;
      if (id && !old) throw new ToolError(`事项「${trip.name}」里没有 id 为 ${id} 的支出`);
      const cur = curOf(trip, str(a, "currency"), old ? old.cur || "" : trip.cur);
      const amount = cents(a, "amount") ?? old?.orig_amount;
      if (!amount) throw new ToolError("需要大于 0 的 amount");
      const catIn = str(a, "category");
      const cat = catIn !== undefined ? resolveCategory(catIn, "expense") : (old?.category ?? "other");
      let planId = old?.plan_id ?? null;
      if (has(a, "plan_id")) {
        planId = nullable(a, "plan_id");
        if (planId && !(await repo.listPlans(trip.id)).some((p) => p.id === planId)) throw new ToolError(`没有 id 为 ${planId} 的计划`);
      }
      const payer = str(a, "payer") !== undefined ? memberId(trip, str(a, "payer")!) : old?.payer || ME;
      let split: Split = old ? parseSplit(old.split) : { mode: "equal", ids: everyone(trip).map((m) => m.id) };
      if (has(a, "split_amounts")) {
        const raw = a.split_amounts;
        if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new ToolError("split_amounts 应为 {名字: 金额}");
        const amounts: Record<string, number> = {};
        for (const [n, v] of Object.entries(raw as Record<string, unknown>)) {
          if (typeof v !== "number" || v < 0) throw new ToolError("split_amounts 的金额应为非负数");
          amounts[memberId(trip, n)] = Math.round(v * 100);
        }
        split = { mode: "amount", amounts };
      } else if (has(a, "split_among")) {
        const names = a.split_among;
        if (!Array.isArray(names) || !names.length) throw new ToolError("split_among 应为非空的名字列表");
        split = { mode: "equal", ids: [...new Set(names.map((n) => memberId(trip, String(n))))] };
      } else if (old && has(a, "amount") && split.mode === "amount") {
        throw new ToolError("这笔是逐人指定金额的，改总额时请同时给出 split_amounts");
      }
      const err = splitError(amount, split);
      if (err) throw new ToolError(err);
      const nid = await repo.saveTripExpense(
        {
          trip_id: trip.id,
          plan_id: planId,
          category: cat,
          note: str(a, "note") ?? old?.note ?? "",
          date: date(a, "date") ?? old?.date ?? today(),
          cur,
          orig_amount: amount,
          payer,
          split,
        },
        id,
      );
      const saved = (await repo.getTransaction(nid))!;
      fx.said.push(`在事项${quoted(trip.name)}里${id ? "修改" : "记"}了一笔支出：${fullLabel(cat)}`);
      return { id: nid, trip_id: trip.id, amount: money(amount), currency: cur || "CNY", my_share_cny: money(saved.amount) };
    },
  },
  {
    name: "save_trip_plan",
    title: "新建或修改事项计划",
    description: "在事项的计划里加一条预计花费（或传 id 修改）。amount 单位为 currency（默认人民币；事项有外币时可用外币）。",
    inputSchema: obj(
      {
        id: S.str("要修改的计划 id；不传则新建"),
        trip_id: S.str("事项 id"),
        title: S.str("计划内容，如「东京酒店 3 晚」"),
        category: S.str("支出分类 key 或名称"),
        amount: S.num("预计金额"),
        currency: S.str("CNY 或事项的外币代码"),
      },
      ["trip_id"],
    ),
    annotations: WRITE,
    async run(a, fx) {
      const trip = await liveTrip(str(a, "trip_id", true));
      const id = str(a, "id");
      const old = id ? (await repo.listPlans(trip.id)).find((p) => p.id === id) : undefined;
      if (id && !old) throw new ToolError(`事项「${trip.name}」里没有 id 为 ${id} 的计划`);
      const title = (str(a, "title") ?? old?.title ?? "").trim();
      if (!title) throw new ToolError("需要 title");
      const catIn = str(a, "category");
      const input: repo.PlanInput = {
        trip_id: trip.id,
        title,
        category: catIn !== undefined ? resolveCategory(catIn, "expense") : (old?.category ?? "other"),
        cur: curOf(trip, str(a, "currency"), old?.cur ?? ""),
        amount: cents(a, "amount") ?? old?.amount ?? 0,
      };
      const nid = await repo.savePlan(input, id);
      fx.said.push(`在事项${quoted(trip.name)}的计划里${id ? "修改" : "加"}了${quoted(title)}`);
      return { id: nid, title };
    },
  },
  {
    name: "delete_trip_plan",
    title: "删除事项计划",
    description: "删除事项里的一条计划；对应它记的支出会变成计划外。",
    inputSchema: obj({ id: S.str("计划 id") }, ["id"]),
    annotations: REMOVE,
    async run(a, fx) {
      const id = str(a, "id", true);
      await repo.deletePlan(id);
      fx.said.push("删除了一条事项计划");
      return { id, deleted: true };
    },
  },
  {
    name: "record_trip_settlement",
    title: "记录结算",
    description: "记下事项成员之间的一次转账结清（不算支出），amount 为人民币元。get_trip 的 suggested_transfers 给出建议的转账。",
    inputSchema: obj(
      {
        trip_id: S.str("事项 id"),
        from: S.str("付钱的人（名字，「我」表示自己）"),
        to: S.str("收钱的人"),
        amount: S.num("金额（人民币元）"),
        date: S.date("日期，默认今天"),
      },
      ["trip_id", "from", "to", "amount"],
    ),
    annotations: WRITE,
    async run(a, fx) {
      const trip = await liveTrip(str(a, "trip_id", true));
      const from = memberId(trip, str(a, "from", true));
      const to = memberId(trip, str(a, "to", true));
      if (from === to) throw new ToolError("付钱和收钱的不能是同一个人");
      const amount = cents(a, "amount", true);
      if (!amount) throw new ToolError("需要大于 0 的 amount");
      const id = await repo.addSettlement({ trip_id: trip.id, from_id: from, to_id: to, amount, date: date(a, "date") ?? today() });
      const members = everyone(trip);
      fx.said.push(`记录了结算：${nameIn(members, from)} → ${nameIn(members, to)} ¥${money(amount).toFixed(2)}`);
      return { id };
    },
  },
  {
    name: "delete_trip_settlement",
    title: "删除结算记录",
    description: "删除事项里的一条结算记录。",
    inputSchema: obj({ id: S.str("结算记录 id") }, ["id"]),
    annotations: REMOVE,
    async run(a, fx) {
      const id = str(a, "id", true);
      await repo.deleteSettlement(id);
      fx.said.push("删除了一条结算记录");
      return { id, deleted: true };
    },
  },
];

// ---------- Everything ----------

const generalTools: Tool[] = [
  {
    name: "get_overview",
    title: "概览",
    description: "今天的日期，以及笔记、日记、待办、本月收支、进行中事项的概况。适合在开始时调用一次。",
    inputSchema: obj({}),
    annotations: READ,
    async run() {
      const t = today();
      const m = monthOf(t);
      const [c, todos, totals, journal, todayEntry, trips, folders] = await Promise.all([
        repo.counts(),
        repo.todoCounts(),
        repo.monthlyTotals(m, m),
        repo.journalDatesInMonth(m),
        repo.findJournal(t),
        repo.listTrips(),
        repo.listFolders(),
      ]);
      const month = totals[0] ?? { income: 0, expense: 0 };
      return {
        today: t,
        weekday: weekday(t),
        notes: c.notes,
        folders: folders.flat.length,
        trash: c.trash,
        journal_days_this_month: journal.size,
        journal_today: !!todayEntry?.plain?.trim(),
        todos: { due_today_or_overdue: todos.today, upcoming: todos.upcoming, open: todos.all, done: todos.done },
        this_month: { month: m, income: money(month.income), expense: money(month.expense), balance: money(month.income - month.expense) },
        active_trips: trips.filter((x) => !x.archived).map((x) => ({ id: x.id, name: x.name, start_date: x.start_date, end_date: x.end_date })),
      };
    },
  },
  {
    name: "search",
    title: "搜索",
    description: "在笔记、日记、待办和账目里搜索文字（账目也按分类名匹配）。返回 type、id、标题、片段和日期。",
    inputSchema: obj({ query: S.str("要搜索的文字") }, ["query"]),
    annotations: READ,
    async run(a) {
      const q = str(a, "query", true).trim();
      if (!q) throw new ToolError("query 不能为空");
      return { results: await repo.search(q, keysNamed(q), fullLabel) };
    },
  },
];

export const TOOLS: Tool[] = [...generalTools, ...noteTools, ...journalTools, ...todoTools, ...ledgerTools, ...subscriptionTools, ...tripTools];
