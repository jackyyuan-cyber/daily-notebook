// Typed queries for every module. Components never write SQL themselves.
import { getDriver, type Driver, type Param, type Stmt } from "./driver";
import { migrate } from "./schema";
import { newId } from "../lib/id";
import { today } from "../lib/date";
import { imagesOf } from "../lib/docImages";
import { buildTree, canMoveFolder, subtreeIds, type FolderRow, type FolderTree } from "../lib/folderTree";
import { cnySharesOf, ME, parseSplit, toCny, type Member, type Split } from "../lib/split";
import { chargeId, dueCharges, type CycleUnit } from "../lib/subscription";

let ready: Promise<void> | undefined;
async function db() {
  const d = await getDriver();
  ready ??= migrate(d).then(async () => void (await backfillThumbs(d)));
  await ready;
  return d;
}

/**
 * Fills thumb / image_count for notes that have images but no thumbnail yet:
 * written before those columns existed, or synced from an older version.
 */
async function backfillThumbs(d: Driver): Promise<number> {
  const rows = await d.query<{ id: string; content: string }>(
    `SELECT id, content FROM notes WHERE thumb IS NULL AND content LIKE '%"type":"image"%'`,
  );
  if (!rows.length) return 0;
  // Not a user edit: updated_at stays, so this never syncs as a change.
  await d.transaction(
    rows.map((r) => {
      const { thumb, count } = imagesOf(r.content);
      return { sql: `UPDATE notes SET thumb = ?, image_count = ? WHERE id = ?`, params: [thumb, count, r.id] };
    }),
  );
  return rows.length;
}

export async function fillMissingThumbs(): Promise<number> {
  return backfillThumbs(await db());
}

const now = () => Date.now();
const LIVE = "deleted_at IS NULL";
/** plain without surrounding blank lines (older rows kept them). */
const PLAIN = "trim(plain, ' ' || char(10) || char(9))";

// ---------- Folders ----------

export type { FolderNode as Folder, FolderTree } from "../lib/folderTree";

/** All live folders as a tree; broken parent links are repaired on read. */
export async function listFolders(): Promise<FolderTree> {
  const d = await db();
  const rows = await d.query<FolderRow>(
    `SELECT f.id, f.name, f.parent_id,
       (SELECT COUNT(*) FROM notes n WHERE n.folder_id = f.id AND n.deleted_at IS NULL) AS count
     FROM folders f WHERE f.${LIVE} ORDER BY f.sort, f.created_at`,
  );
  return buildTree(rows);
}

export async function createFolder(name: string, parentId: string | null = null): Promise<string> {
  const d = await db();
  const id = newId();
  const t = now();
  await d.execute(
    `INSERT INTO folders(id, name, parent_id, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
    [id, name, parentId, t, t, t],
  );
  return id;
}

export async function renameFolder(id: string, name: string) {
  const d = await db();
  await d.execute(`UPDATE folders SET name = ?, updated_at = ? WHERE id = ?`, [name, now(), id]);
}

/**
 * Moves a folder under another (null for top level), placing it last there.
 * Returns false, changing nothing, if that would put it inside itself.
 */
export async function moveFolder(id: string, parentId: string | null): Promise<boolean> {
  if (!canMoveFolder(await listFolders(), id, parentId)) return false;
  const d = await db();
  const t = now();
  await d.execute(`UPDATE folders SET parent_id = ?, sort = ?, updated_at = ? WHERE id = ?`, [parentId, t, t, id]);
  return true;
}

/**
 * Deletes a folder with all its subfolders. Every note inside any of them
 * goes to the trash, where it can still be restored.
 */
export async function deleteFolder(id: string) {
  const ids = subtreeIds(await listFolders(), id);
  if (!ids.length) ids.push(id);
  const d = await db();
  const t = now();
  const marks = ids.map(() => "?").join(",");
  await d.transaction([
    {
      sql: `UPDATE notes SET deleted_at = ?, updated_at = ? WHERE folder_id IN (${marks}) AND ${LIVE}`,
      params: [t, t, ...ids],
    },
    { sql: `UPDATE folders SET deleted_at = ?, updated_at = ? WHERE id IN (${marks})`, params: [t, t, ...ids] },
  ]);
}

// ---------- Notes & journal ----------

export type NoteKind = "note" | "journal";

export interface NoteSummary {
  id: string;
  kind: NoteKind;
  title: string;
  snippet: string;
  folder_id: string | null;
  journal_date: string | null;
  pinned: number;
  tags: string;
  /** "att:<id>" or an image URL: the note's first image. */
  thumb: string | null;
  image_count: number;
  /** Length of the plain text, a cheap stand-in for a word count in lists. */
  chars: number;
  updated_at: number;
  created_at: number;
}

export interface Note extends NoteSummary {
  content: string;
  plain: string;
  deleted_at: number | null;
}

export interface OpenTask {
  noteId: string;
  noteTitle: string;
  journalDate: string | null;
  text: string;
}

const SUMMARY_COLS = `id, kind, title, substr(${PLAIN}, 1, 160) AS snippet, folder_id, journal_date, pinned, tags,
  thumb, COALESCE(image_count, 0) AS image_count, length(${PLAIN}) AS chars, updated_at, created_at`;

export interface NoteFilter {
  folderId?: string | null;
  tag?: string | null;
  trash?: boolean;
}

export async function listNotes(filter: NoteFilter = {}): Promise<NoteSummary[]> {
  const d = await db();
  const where: string[] = [];
  const params: Param[] = [];
  if (filter.trash) {
    where.push("deleted_at IS NOT NULL");
  } else {
    where.push(LIVE, "kind = 'note'");
    if (filter.folderId) {
      where.push("folder_id = ?");
      params.push(filter.folderId);
    }
    if (filter.tag) {
      where.push("(' ' || tags || ' ') LIKE ?");
      params.push(`% ${filter.tag} %`);
    }
  }
  const order = filter.trash ? "deleted_at DESC" : "pinned DESC, updated_at DESC";
  return d.query<NoteSummary>(
    `SELECT ${SUMMARY_COLS} FROM notes WHERE ${where.join(" AND ")} ORDER BY ${order}`,
    params,
  );
}

export async function getNote(id: string): Promise<Note | undefined> {
  const d = await db();
  const rows = await d.query<Note>(`SELECT *, substr(${PLAIN}, 1, 160) AS snippet, length(${PLAIN}) AS chars FROM notes WHERE id = ?`, [id]);
  return rows[0];
}

/** Titles for open tabs, keyed by id; a missing id was deleted for good. */
export async function noteTitles(ids: string[]): Promise<Map<string, { title: string; deleted: boolean }>> {
  if (!ids.length) return new Map();
  const d = await db();
  const rows = await d.query<{ id: string; title: string; deleted_at: number | null }>(
    `SELECT id, title, deleted_at FROM notes WHERE id IN (${ids.map(() => "?").join(",")})`,
    ids,
  );
  return new Map(rows.map((r) => [r.id, { title: r.title, deleted: r.deleted_at != null }]));
}

export async function createNote(opts: { folderId?: string | null; title?: string } = {}): Promise<string> {
  const d = await db();
  const id = newId();
  const t = now();
  await d.execute(
    `INSERT INTO notes(id, kind, title, folder_id, created_at, updated_at) VALUES (?, 'note', ?, ?, ?, ?)`,
    [id, opts.title ?? "", opts.folderId ?? null, t, t],
  );
  return id;
}

export interface NoteContentPatch {
  title?: string;
  content: string;
  plain: string;
  tags: string[];
  openTasks: string[];
}

export async function saveNoteContent(id: string, patch: NoteContentPatch) {
  const d = await db();
  const { thumb, count } = imagesOf(patch.content);
  const sets = [
    "content = ?",
    "plain = ?",
    "tags = ?",
    "open_tasks = ?",
    "thumb = ?",
    "image_count = ?",
    "updated_at = ?",
  ];
  const params: Param[] = [
    patch.content,
    patch.plain,
    patch.tags.join(" "),
    JSON.stringify(patch.openTasks),
    thumb,
    count,
    now(),
  ];
  if (patch.title !== undefined) {
    sets.unshift("title = ?");
    params.unshift(patch.title);
  }
  params.push(id);
  await d.execute(`UPDATE notes SET ${sets.join(", ")} WHERE id = ?`, params);
}

export async function setNoteTitle(id: string, title: string) {
  const d = await db();
  await d.execute(`UPDATE notes SET title = ?, updated_at = ? WHERE id = ?`, [title, now(), id]);
}

export async function setNotePinned(id: string, pinned: boolean) {
  const d = await db();
  await d.execute(`UPDATE notes SET pinned = ?, updated_at = ? WHERE id = ?`, [pinned ? 1 : 0, now(), id]);
}

export async function moveNote(id: string, folderId: string | null) {
  const d = await db();
  await d.execute(`UPDATE notes SET folder_id = ?, updated_at = ? WHERE id = ?`, [folderId, now(), id]);
}

export async function trashNote(id: string) {
  const d = await db();
  const t = now();
  await d.execute(`UPDATE notes SET deleted_at = ?, updated_at = ? WHERE id = ?`, [t, t, id]);
}

/** A note whose folder was deleted meanwhile comes back with no folder. */
export async function restoreNote(id: string) {
  const d = await db();
  await d.execute(
    `UPDATE notes SET deleted_at = NULL, updated_at = ?,
       folder_id = CASE WHEN folder_id IN (SELECT id FROM folders WHERE ${LIVE}) THEN folder_id END
     WHERE id = ?`,
    [now(), id],
  );
}

/** Permanently removes a trashed note. */
export async function purgeNote(id: string) {
  const d = await db();
  await d.transaction([
    {
      sql: `INSERT OR IGNORE INTO sync_purged(tbl, id) SELECT 'notes', id FROM notes WHERE id = ? AND deleted_at IS NOT NULL`,
      params: [id],
    },
    { sql: `DELETE FROM notes WHERE id = ? AND deleted_at IS NOT NULL`, params: [id] },
  ]);
}

export async function emptyTrash() {
  const d = await db();
  await d.transaction([
    { sql: `INSERT OR IGNORE INTO sync_purged(tbl, id) SELECT 'notes', id FROM notes WHERE deleted_at IS NOT NULL` },
    { sql: `DELETE FROM notes WHERE deleted_at IS NOT NULL` },
  ]);
}

export async function listJournal(): Promise<NoteSummary[]> {
  const d = await db();
  return d.query<NoteSummary>(
    `SELECT ${SUMMARY_COLS} FROM notes WHERE ${LIVE} AND kind = 'journal' ORDER BY journal_date DESC`,
  );
}

/** Journal entries between two dates (both included, either optional), newest first. */
export async function listJournalBetween(from: string | null, to: string | null, limit: number): Promise<NoteSummary[]> {
  const d = await db();
  return d.query<NoteSummary>(
    `SELECT ${SUMMARY_COLS} FROM notes WHERE ${LIVE} AND kind = 'journal'
       AND journal_date >= ? AND journal_date <= ? ORDER BY journal_date DESC LIMIT ?`,
    [from ?? "0000-00-00", to ?? "9999-99-99", limit],
  );
}

/** Dates (YYYY-MM-DD) of the month that have a non-empty journal entry. */
export async function journalDatesInMonth(month: string): Promise<Set<string>> {
  const d = await db();
  const rows = await d.query<{ journal_date: string }>(
    `SELECT journal_date FROM notes WHERE ${LIVE} AND kind = 'journal' AND journal_date LIKE ?
       AND (${PLAIN} <> '' OR image_count > 0)`,
    [`${month}-%`],
  );
  return new Set(rows.map((r) => r.journal_date));
}

export async function findJournal(date: string): Promise<Note | undefined> {
  const d = await db();
  const rows = await d.query<Note>(
    `SELECT *, substr(${PLAIN}, 1, 160) AS snippet FROM notes WHERE ${LIVE} AND kind = 'journal' AND journal_date = ? LIMIT 1`,
    [date],
  );
  return rows[0];
}

/**
 * The journal entry of a day, created on first write rather than on view.
 * Its id derives from the date, so two devices writing the same day offline
 * meet as one row (merged by the sync engine) instead of two hidden copies.
 */
export async function ensureJournal(date: string = today()): Promise<string> {
  const existing = await findJournal(date);
  if (existing) return existing.id;
  const d = await db();
  const id = `j-${date}`;
  const t = now();
  // A trashed entry of that day keeps the id: start it over empty.
  await d.execute(
    `INSERT INTO notes(id, kind, journal_date, created_at, updated_at) VALUES (?, 'journal', ?, ?, ?)
     ON CONFLICT(id) DO UPDATE SET deleted_at = NULL, content = '', plain = '', tags = '', open_tasks = '[]',
       title = '', updated_at = excluded.updated_at`,
    [id, date, t, t],
  );
  return id;
}

export async function listTags(): Promise<{ tag: string; count: number }[]> {
  const d = await db();
  const rows = await d.query<{ tags: string }>(`SELECT tags FROM notes WHERE ${LIVE} AND tags <> ''`);
  const counts = new Map<string, number>();
  for (const r of rows) for (const t of r.tags.split(" ")) if (t) counts.set(t, (counts.get(t) ?? 0) + 1);
  return [...counts]
    .map(([tag, count]) => ({ tag, count }))
    .sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag));
}

export async function listOpenTasks(): Promise<OpenTask[]> {
  const d = await db();
  const rows = await d.query<{ id: string; title: string; journal_date: string | null; open_tasks: string }>(
    `SELECT id, title, journal_date, open_tasks FROM notes WHERE ${LIVE} AND open_tasks <> '[]' ORDER BY updated_at DESC`,
  );
  return rows.flatMap((r) =>
    (JSON.parse(r.open_tasks) as string[]).map((text) => ({
      noteId: r.id,
      noteTitle: r.title,
      journalDate: r.journal_date,
      text,
    })),
  );
}

export async function counts(): Promise<{ notes: number; todos: number; trash: number }> {
  const d = await db();
  const [row] = await d.query<{ notes: number; todos: number; trash: number }>(
    `SELECT
       (SELECT COUNT(*) FROM notes WHERE ${LIVE} AND kind = 'note') AS notes,
       (SELECT COUNT(*) FROM todos WHERE ${LIVE} AND done = 0) AS todos,
       (SELECT COUNT(*) FROM notes WHERE deleted_at IS NOT NULL) AS trash`,
  );
  return row ?? { notes: 0, todos: 0, trash: 0 };
}

// ---------- Todos ----------

export type TodoFilter = "today" | "upcoming" | "all" | "done";

export interface Todo {
  id: string;
  title: string;
  note: string;
  done: number;
  due_date: string | null;
  priority: number;
  completed_at: number | null;
  created_at: number;
  updated_at: number;
}

export async function listTodos(filter: TodoFilter): Promise<Todo[]> {
  const d = await db();
  const t = today();
  switch (filter) {
    case "today":
      return d.query<Todo>(
        `SELECT * FROM todos WHERE ${LIVE} AND done = 0 AND due_date IS NOT NULL AND due_date <= ?
         ORDER BY due_date, priority DESC, sort`,
        [t],
      );
    case "upcoming":
      return d.query<Todo>(
        `SELECT * FROM todos WHERE ${LIVE} AND done = 0 AND due_date > ? ORDER BY due_date, priority DESC, sort`,
        [t],
      );
    case "all":
      return d.query<Todo>(
        `SELECT * FROM todos WHERE ${LIVE} AND done = 0
         ORDER BY due_date IS NULL, due_date, priority DESC, sort`,
      );
    case "done":
      return d.query<Todo>(`SELECT * FROM todos WHERE ${LIVE} AND done = 1 ORDER BY completed_at DESC LIMIT 200`);
  }
}

export async function todoCounts(): Promise<Record<TodoFilter, number>> {
  const d = await db();
  const t = today();
  const [row] = await d.query<Record<TodoFilter, number>>(
    `SELECT
       SUM(done = 0 AND due_date IS NOT NULL AND due_date <= ?) AS today,
       SUM(done = 0 AND due_date > ?) AS upcoming,
       SUM(done = 0) AS "all",
       SUM(done = 1) AS done
     FROM todos WHERE ${LIVE}`,
    [t, t],
  );
  return {
    today: Number(row?.today ?? 0),
    upcoming: Number(row?.upcoming ?? 0),
    all: Number(row?.all ?? 0),
    done: Number(row?.done ?? 0),
  };
}

export async function getTodo(id: string): Promise<Todo | undefined> {
  const d = await db();
  return (await d.query<Todo>(`SELECT * FROM todos WHERE id = ?`, [id]))[0];
}

export async function createTodo(title: string, dueDate: string | null = null): Promise<string> {
  const d = await db();
  const id = newId();
  const t = now();
  await d.execute(`INSERT INTO todos(id, title, due_date, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, [
    id,
    title,
    dueDate,
    t,
    t,
    t,
  ]);
  return id;
}

export async function updateTodo(id: string, patch: Partial<Pick<Todo, "title" | "note" | "due_date" | "priority">>) {
  const d = await db();
  const keys = Object.keys(patch) as (keyof typeof patch)[];
  if (!keys.length) return;
  const sets = keys.map((k) => `${k} = ?`);
  const params: Param[] = keys.map((k) => patch[k] ?? null);
  await d.execute(`UPDATE todos SET ${sets.join(", ")}, updated_at = ? WHERE id = ?`, [...params, now(), id]);
}

export async function setTodoDone(id: string, done: boolean) {
  const d = await db();
  const t = now();
  await d.execute(`UPDATE todos SET done = ?, completed_at = ?, updated_at = ? WHERE id = ?`, [
    done ? 1 : 0,
    done ? t : null,
    t,
    id,
  ]);
}

export async function deleteTodo(id: string) {
  const d = await db();
  const t = now();
  await d.execute(`UPDATE todos SET deleted_at = ?, updated_at = ? WHERE id = ?`, [t, t, id]);
}

// ---------- Ledger ----------

export type TxType = "expense" | "income";

export interface Transaction {
  id: string;
  type: TxType;
  /** CNY cents; for trip spending, my share of it. */
  amount: number;
  category: string;
  note: string;
  date: string;
  created_at: number;
  trip_id: string | null;
  /** Name of the trip it belongs to, for the list's tag. */
  trip_name: string | null;
  /** The subscription it is a charge of, and its name. */
  sub_id: string | null;
  sub_name: string | null;
}

/**
 * Which records the ledger counts: everything, only everyday ones (no trip),
 * or one trip's.
 */
export type TxScope = "all" | "daily" | { trip: string };

/**
 * Spending of a trip I had no share in (amount 0) is the trip's business,
 * not my ledger's.
 */
const COUNTED = "(t.trip_id IS NULL OR t.amount > 0)";

function scopeSql(scope: TxScope): { sql: string; params: Param[] } {
  if (scope === "daily") return { sql: " AND t.trip_id IS NULL", params: [] };
  if (typeof scope === "object") return { sql: " AND t.trip_id = ?", params: [scope.trip] };
  return { sql: "", params: [] };
}

export async function listTransactions(month: string, scope: TxScope = "all"): Promise<Transaction[]> {
  const d = await ledger();
  const sc = scopeSql(scope);
  return d.query<Transaction>(
    `SELECT t.id, t.type, t.amount, t.category, t.note, t.date, t.created_at, t.trip_id, tr.name AS trip_name,
       t.sub_id, su.name AS sub_name
     FROM transactions t LEFT JOIN trips tr ON tr.id = t.trip_id AND tr.deleted_at IS NULL
       LEFT JOIN subscriptions su ON su.id = t.sub_id AND su.deleted_at IS NULL
     WHERE t.${LIVE} AND ${COUNTED} AND t.date LIKE ?${sc.sql} ORDER BY t.date DESC, t.created_at DESC`,
    [`${month}-%`, ...sc.params],
  );
}

export async function getTransaction(id: string): Promise<(Transaction & TripExpense) | undefined> {
  const d = await db();
  return (await d.query<Transaction & TripExpense>(`SELECT * FROM transactions WHERE id = ?`, [id]))[0];
}

export interface TxInput {
  type: TxType;
  amount: number;
  category: string;
  note: string;
  date: string;
}

export async function saveTransaction(input: TxInput, id?: string): Promise<string> {
  const d = await db();
  const t = now();
  if (id) {
    await d.execute(
      `UPDATE transactions SET type = ?, amount = ?, category = ?, note = ?, date = ?, updated_at = ? WHERE id = ?`,
      [input.type, input.amount, input.category, input.note, input.date, t, id],
    );
    return id;
  }
  const nid = newId();
  await d.execute(
    `INSERT INTO transactions(id, type, amount, category, note, date, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
    [nid, input.type, input.amount, input.category, input.note, input.date, t, t],
  );
  return nid;
}

export async function deleteTransaction(id: string) {
  const d = await db();
  const t = now();
  await d.execute(`UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE id = ?`, [t, t, id]);
}

export interface TxQuery {
  /** First and last day, YYYY-MM-DD, both included. */
  from?: string;
  to?: string;
  type?: TxType;
  /** Category keys, any of which matches. */
  categories?: string[];
  scope?: TxScope;
  /** Matched against the note. */
  text?: string;
  limit?: number;
}

/** Ledger records by any mix of filters, newest first (what the ledger counts). */
export async function queryTransactions(q: TxQuery): Promise<(Transaction & Partial<Omit<TripExpense, "trip_id">>)[]> {
  const d = await ledger();
  const where = [`t.${LIVE}`, COUNTED];
  const params: Param[] = [];
  if (q.from) where.push("t.date >= ?"), params.push(q.from);
  if (q.to) where.push("t.date <= ?"), params.push(q.to);
  if (q.type) where.push("t.type = ?"), params.push(q.type);
  if (q.categories?.length) {
    where.push(`t.category IN (${q.categories.map(() => "?").join(", ")})`);
    params.push(...q.categories);
  }
  if (q.text) {
    where.push("t.note LIKE ? ESCAPE '\\'");
    params.push(`%${q.text.replace(/[%_\\]/g, (m) => "\\" + m)}%`);
  }
  const sc = scopeSql(q.scope ?? "all");
  params.push(...sc.params, q.limit ?? 200);
  return d.query(
    `SELECT t.id, t.type, t.amount, t.category, t.note, t.date, t.created_at, t.trip_id, tr.name AS trip_name,
       t.sub_id, su.name AS sub_name,
       t.plan_id, t.cur, t.orig_amount, t.payer, t.split
     FROM transactions t LEFT JOIN trips tr ON tr.id = t.trip_id AND tr.deleted_at IS NULL
       LEFT JOIN subscriptions su ON su.id = t.sub_id AND su.deleted_at IS NULL
     WHERE ${where.join(" AND ")}${sc.sql} ORDER BY t.date DESC, t.created_at DESC LIMIT ?`,
    params,
  );
}

/** Expense per category per month, with how many records, for the stats table. */
export async function categoryMonthly(fromMonth: string, toMonth: string, scope: TxScope = "all") {
  const d = await ledger();
  const sc = scopeSql(scope);
  return d.query<{ month: string; category: string; total: number; count: number }>(
    `SELECT substr(t.date, 1, 7) AS month, t.category, SUM(t.amount) AS total, COUNT(*) AS count
     FROM transactions t WHERE t.${LIVE} AND ${COUNTED} AND t.type = 'expense'
       AND substr(t.date, 1, 7) BETWEEN ? AND ?${sc.sql}
     GROUP BY month, t.category`,
    [fromMonth, toMonth, ...sc.params],
  );
}

/** Totals per month for the trend chart, oldest first. */
export async function monthlyTotals(fromMonth: string, toMonth: string, scope: TxScope = "all") {
  const d = await ledger();
  const sc = scopeSql(scope);
  return d.query<{ month: string; income: number; expense: number }>(
    `SELECT substr(t.date, 1, 7) AS month,
       SUM(CASE WHEN t.type = 'income' THEN t.amount ELSE 0 END) AS income,
       SUM(CASE WHEN t.type = 'expense' THEN t.amount ELSE 0 END) AS expense
     FROM transactions t WHERE t.${LIVE} AND ${COUNTED} AND substr(t.date, 1, 7) BETWEEN ? AND ?${sc.sql}
     GROUP BY month ORDER BY month`,
    [fromMonth, toMonth, ...sc.params],
  );
}

/** Trips with spending in a month, for the ledger's filter menu. */
export async function tripsInMonth(month: string) {
  const d = await ledger();
  return d.query<{ id: string; name: string; total: number }>(
    `SELECT tr.id, tr.name, SUM(t.amount) AS total FROM transactions t JOIN trips tr ON tr.id = t.trip_id
     WHERE t.${LIVE} AND tr.${LIVE} AND t.amount > 0 AND t.date LIKE ?
     GROUP BY tr.id ORDER BY total DESC`,
    [`${month}-%`],
  );
}

// ---------- Trips ----------

export interface Trip {
  id: string;
  name: string;
  start_date: string | null;
  end_date: string | null;
  /** The whole group's budget, CNY cents; 0 for none. */
  budget: number;
  /** Foreign currency code, "" for none. */
  cur: string;
  /** CNY per unit of cur. */
  rate: number;
  /** JSON Member[]; see lib/split. */
  members: string;
  note: string;
  archived: number;
  created_at: number;
}

export interface TripSummary extends Trip {
  /** Whole group's spending so far, CNY cents. */
  spent: number;
  /** My share of it. */
  mine: number;
  /** Sum of the plan, CNY cents. */
  planned: number;
  count: number;
}

/** A trip's spending row: a transaction with the whole bill and its split. */
export interface TripExpense {
  id: string;
  trip_id: string;
  plan_id: string | null;
  /** My share, CNY cents. */
  amount: number;
  category: string;
  note: string;
  date: string;
  cur: string | null;
  /** The whole bill in cur. */
  orig_amount: number;
  payer: string;
  /** JSON Split. */
  split: string;
  created_at: number;
}

export interface TripPlan {
  id: string;
  trip_id: string;
  title: string;
  category: string;
  cur: string;
  amount: number;
  sort: number;
}

export interface TripSettlement {
  id: string;
  trip_id: string;
  from_id: string;
  to_id: string;
  amount: number;
  date: string;
  created_at: number;
}

/** A bill's CNY total in SQL: orig_amount converted at the trip's rate. */
const CNY_TOTAL = `CASE WHEN COALESCE(t.cur, '') = '' THEN t.orig_amount ELSE ROUND(t.orig_amount * tr.rate) END`;
const PLAN_CNY = `CASE WHEN p.cur = '' THEN p.amount ELSE ROUND(p.amount * tr.rate) END`;

export async function listTrips(): Promise<TripSummary[]> {
  const d = await db();
  return d.query<TripSummary>(
    `SELECT tr.*,
       COALESCE((SELECT SUM(${CNY_TOTAL}) FROM transactions t WHERE t.trip_id = tr.id AND t.${LIVE}), 0) AS spent,
       COALESCE((SELECT SUM(t.amount) FROM transactions t WHERE t.trip_id = tr.id AND t.${LIVE}), 0) AS mine,
       COALESCE((SELECT COUNT(*) FROM transactions t WHERE t.trip_id = tr.id AND t.${LIVE}), 0) AS count,
       COALESCE((SELECT SUM(${PLAN_CNY}) FROM trip_plans p WHERE p.trip_id = tr.id AND p.${LIVE}), 0) AS planned
     FROM trips tr WHERE tr.${LIVE}
     ORDER BY tr.archived, COALESCE(tr.start_date, '9999') DESC, tr.created_at DESC`,
  );
}

export async function getTrip(id: string): Promise<Trip | undefined> {
  const d = await db();
  return (await d.query<Trip>(`SELECT * FROM trips WHERE id = ? AND ${LIVE}`, [id]))[0];
}

export interface TripInput {
  name: string;
  start_date: string | null;
  end_date: string | null;
  budget: number;
  cur: string;
  rate: number;
  members: Member[];
  note: string;
  archived: boolean;
}

export async function saveTrip(input: TripInput, id?: string): Promise<string> {
  const d = await db();
  const t = now();
  const vals: Param[] = [
    input.name,
    input.start_date,
    input.end_date,
    input.budget,
    input.cur,
    input.cur ? input.rate : 1,
    JSON.stringify(input.members),
    input.note,
    input.archived ? 1 : 0,
  ];
  if (!id) {
    const nid = newId();
    await d.execute(
      `INSERT INTO trips(id, name, start_date, end_date, budget, cur, rate, members, note, archived, created_at, updated_at)
       VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      [nid, ...vals, t, t],
    );
    return nid;
  }
  await d.execute(
    `UPDATE trips SET name = ?, start_date = ?, end_date = ?, budget = ?, cur = ?, rate = ?, members = ?, note = ?,
       archived = ?, updated_at = ? WHERE id = ?`,
    [...vals, t, id],
  );
  // A new rate (or currency) changes what my share is worth in CNY.
  await recomputeShares(d, id);
  return id;
}

/**
 * Rewrites my share of every bill of a trip where it no longer matches, as
 * after a new rate. (The trip page doesn't let the currency itself change
 * once records use it.)
 */
async function recomputeShares(d: Driver, tripId: string) {
  const [trip] = await d.query<Trip>(`SELECT * FROM trips WHERE id = ?`, [tripId]);
  if (!trip) return;
  const rows = await d.query<TripExpense>(`SELECT * FROM transactions WHERE trip_id = ? AND ${LIVE}`, [tripId]);
  const t = now();
  const stmts: Stmt[] = [];
  for (const r of rows) {
    const mine = cnySharesOf(r.orig_amount, r.cur, trip.rate, parseSplit(r.split)).get(ME) ?? 0;
    if (mine !== r.amount) {
      stmts.push({ sql: `UPDATE transactions SET amount = ?, updated_at = ? WHERE id = ?`, params: [mine, t, r.id] });
    }
  }
  if (stmts.length) await d.transaction(stmts);
}

/** A trip's rows in each table, by the column that names the trip. */
const TRIP_ROWS = [
  ["trips", "id"],
  ["trip_plans", "trip_id"],
  ["trip_settlements", "trip_id"],
  ["transactions", "trip_id"],
] as const;

/** Moves a trip with its plan, settlements and spending to the tombstones; returns the stamp for undo. */
export async function deleteTrip(id: string): Promise<number> {
  const d = await db();
  const t = now();
  await d.transaction(
    TRIP_ROWS.map(([tbl, col]) => ({
      sql: `UPDATE ${tbl} SET deleted_at = ?, updated_at = ? WHERE ${col} = ? AND ${LIVE}`,
      params: [t, t, id],
    })),
  );
  return t;
}

/** Brings back what deleteTrip removed (and nothing deleted earlier). */
export async function restoreTrip(id: string, stamp: number) {
  const d = await db();
  const t = now();
  await d.transaction(
    TRIP_ROWS.map(([tbl, col]) => ({
      sql: `UPDATE ${tbl} SET deleted_at = NULL, updated_at = ? WHERE ${col} = ? AND deleted_at = ?`,
      params: [t, id, stamp],
    })),
  );
}

export async function listTripExpenses(tripId: string): Promise<TripExpense[]> {
  const d = await db();
  return d.query<TripExpense>(
    `SELECT id, trip_id, plan_id, amount, category, note, date, cur, orig_amount, payer, split, created_at
     FROM transactions WHERE trip_id = ? AND ${LIVE} ORDER BY date DESC, created_at DESC`,
    [tripId],
  );
}

export interface TripExpenseInput {
  trip_id: string;
  plan_id: string | null;
  category: string;
  note: string;
  date: string;
  /** "" for CNY, else the trip's currency. */
  cur: string;
  orig_amount: number;
  payer: string;
  split: Split;
}

export async function saveTripExpense(input: TripExpenseInput, id?: string): Promise<string> {
  const d = await db();
  const [trip] = await d.query<Trip>(`SELECT * FROM trips WHERE id = ?`, [input.trip_id]);
  const rate = trip?.rate ?? 1;
  const mine = cnySharesOf(input.orig_amount, input.cur, rate, input.split).get(ME) ?? 0;
  const t = now();
  const vals: Param[] = [
    mine,
    input.category,
    input.note,
    input.date,
    input.trip_id,
    input.plan_id,
    input.cur,
    input.orig_amount,
    input.payer,
    JSON.stringify(input.split),
  ];
  if (id) {
    await d.execute(
      `UPDATE transactions SET type = 'expense', amount = ?, category = ?, note = ?, date = ?, trip_id = ?, plan_id = ?,
         cur = ?, orig_amount = ?, payer = ?, split = ?, updated_at = ? WHERE id = ?`,
      [...vals, t, id],
    );
    return id;
  }
  const nid = newId();
  await d.execute(
    `INSERT INTO transactions(id, type, amount, category, note, date, trip_id, plan_id, cur, orig_amount, payer, split,
       created_at, updated_at) VALUES (?, 'expense', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
    [nid, ...vals, t, t],
  );
  return nid;
}

export async function listPlans(tripId: string): Promise<TripPlan[]> {
  const d = await db();
  return d.query<TripPlan>(
    `SELECT id, trip_id, title, category, cur, amount, sort FROM trip_plans
     WHERE trip_id = ? AND ${LIVE} ORDER BY sort, created_at`,
    [tripId],
  );
}

export interface PlanInput {
  trip_id: string;
  title: string;
  category: string;
  cur: string;
  amount: number;
}

export async function savePlan(input: PlanInput, id?: string): Promise<string> {
  const d = await db();
  const t = now();
  if (id) {
    await d.execute(`UPDATE trip_plans SET title = ?, category = ?, cur = ?, amount = ?, updated_at = ? WHERE id = ?`, [
      input.title,
      input.category,
      input.cur,
      input.amount,
      t,
      id,
    ]);
    return id;
  }
  const nid = newId();
  await d.execute(
    `INSERT INTO trip_plans(id, trip_id, title, category, cur, amount, sort, created_at, updated_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
    [nid, input.trip_id, input.title, input.category, input.cur, input.amount, t, t, t],
  );
  return nid;
}

/** Spending recorded against a deleted plan line counts as unplanned. */
export async function deletePlan(id: string) {
  const d = await db();
  const t = now();
  await d.execute(`UPDATE trip_plans SET deleted_at = ?, updated_at = ? WHERE id = ?`, [t, t, id]);
}

export async function restorePlan(id: string) {
  const d = await db();
  await d.execute(`UPDATE trip_plans SET deleted_at = NULL, updated_at = ? WHERE id = ?`, [now(), id]);
}

export async function listSettlements(tripId: string): Promise<TripSettlement[]> {
  const d = await db();
  return d.query<TripSettlement>(
    `SELECT id, trip_id, from_id, to_id, amount, date, created_at FROM trip_settlements
     WHERE trip_id = ? AND ${LIVE} ORDER BY date DESC, created_at DESC`,
    [tripId],
  );
}

export async function addSettlement(s: { trip_id: string; from_id: string; to_id: string; amount: number; date: string }) {
  const d = await db();
  const t = now();
  const id = newId();
  await d.execute(
    `INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
    [id, s.trip_id, s.from_id, s.to_id, s.amount, s.date, t, t],
  );
  return id;
}

export async function deleteSettlement(id: string) {
  const d = await db();
  const t = now();
  await d.execute(`UPDATE trip_settlements SET deleted_at = ?, updated_at = ? WHERE id = ?`, [t, t, id]);
}

export async function restoreSettlement(id: string) {
  const d = await db();
  await d.execute(`UPDATE trip_settlements SET deleted_at = NULL, updated_at = ? WHERE id = ?`, [now(), id]);
}

// ---------- Subscriptions ----------

export interface Subscription {
  id: string;
  name: string;
  /** Per charge, in hundredths of cur. */
  amount: number;
  /** "" for CNY, else a currency code; rate is CNY per unit of it. */
  cur: string;
  rate: number;
  category: string;
  unit: CycleUnit;
  every: number;
  /** The first charge; later ones follow from it. */
  start_date: string;
  track_from: string;
  /** Stopped on this day; null while running. */
  end_date: string | null;
  note: string;
  created_at: number;
}

export interface SubscriptionSummary extends Subscription {
  /** What its recorded charges add up to, and how many. */
  paid: number;
  count: number;
  last_date: string | null;
}

/**
 * Records every charge that is due and not recorded yet. Runs before the
 * ledger is read, so a charge shows up on its day without anyone entering it.
 * Ids are derived from the charge (see chargeId): running it twice, or on two
 * devices, writes each charge once.
 */
async function chargeDue(d: Driver): Promise<number> {
  const subs = await d.query<Subscription>(`SELECT * FROM subscriptions WHERE ${LIVE}`);
  if (!subs.length) return 0;
  const last = new Map(
    (
      await d.query<{ sub_id: string; last: string }>(
        `SELECT sub_id, MAX(date) AS last FROM transactions WHERE sub_id IS NOT NULL GROUP BY sub_id`,
      )
    ).map((r) => [r.sub_id, r.last]),
  );
  const t = now();
  const day = today();
  const stmts: Stmt[] = [];
  for (const s of subs) {
    for (const date of dueCharges(s, last.get(s.id) ?? null, day)) {
      stmts.push({
        sql: `INSERT OR IGNORE INTO transactions(id, type, amount, category, note, date, sub_id, cur, orig_amount, created_at, updated_at)
              VALUES (?, 'expense', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
        params: [
          chargeId(s.id, date),
          toCny(s.amount, s.cur, s.rate),
          s.category,
          s.name,
          date,
          s.id,
          s.cur || null,
          s.cur ? s.amount : null,
          t,
          t,
        ],
      });
    }
  }
  if (stmts.length) await d.transaction(stmts);
  return stmts.length;
}

let charging: Promise<number> | null = null;

/** The database, with due subscription charges recorded. */
async function ledger(): Promise<Driver> {
  const d = await db();
  charging ??= chargeDue(d).finally(() => (charging = null));
  await charging;
  return d;
}

export async function listSubscriptions(): Promise<SubscriptionSummary[]> {
  const d = await ledger();
  return d.query<SubscriptionSummary>(
    `SELECT s.*, COALESCE(SUM(t.amount), 0) AS paid, COUNT(t.id) AS count, MAX(t.date) AS last_date
     FROM subscriptions s LEFT JOIN transactions t ON t.sub_id = s.id AND t.${LIVE}
     WHERE s.${LIVE} GROUP BY s.id ORDER BY s.created_at`,
  );
}

export async function getSubscription(id: string): Promise<Subscription | undefined> {
  const d = await db();
  return (await d.query<Subscription>(`SELECT * FROM subscriptions WHERE id = ? AND ${LIVE}`, [id]))[0];
}

/** A subscription's recorded charges, newest first. */
export async function subscriptionCharges(id: string) {
  const d = await ledger();
  return d.query<{ id: string; amount: number; date: string; note: string; category: string; cur: string | null; orig_amount: number | null }>(
    `SELECT id, amount, date, note, category, cur, orig_amount FROM transactions WHERE sub_id = ? AND ${LIVE} ORDER BY date DESC`,
    [id],
  );
}

export interface SubscriptionInput {
  name: string;
  /** In hundredths of cur. */
  amount: number;
  cur: string;
  rate: number;
  category: string;
  unit: CycleUnit;
  every: number;
  start_date: string;
  /** For a new one: the first day whose charge is recorded (backfill or not). */
  track_from?: string;
  end_date: string | null;
  note: string;
}

export async function saveSubscription(input: SubscriptionInput, id?: string): Promise<string> {
  const d = await db();
  const t = now();
  const day = today();
  if (id) {
    const [old] = await d.query<Subscription>(`SELECT * FROM subscriptions WHERE id = ?`, [id]);
    let trackFrom = old?.track_from ?? day;
    // A new schedule, or a restart, records from today on: the charges
    // already recorded stand, and the gap is not filled in.
    const rescheduled =
      !!old && (old.unit !== input.unit || old.every !== input.every || old.start_date !== input.start_date);
    const restarted = !!old?.end_date && !input.end_date;
    if ((rescheduled || restarted) && trackFrom < day) trackFrom = day;
    const stmts: Stmt[] = [
      {
        sql: `UPDATE subscriptions SET name = ?, amount = ?, cur = ?, rate = ?, category = ?, unit = ?, every = ?, start_date = ?,
                track_from = ?, end_date = ?, note = ?, updated_at = ? WHERE id = ?`,
        params: [
          input.name,
          input.amount,
          input.cur,
          input.rate,
          input.category,
          input.unit,
          input.every,
          input.start_date,
          trackFrom,
          input.end_date,
          input.note,
          t,
          id,
        ],
      },
    ];
    // Stopped earlier than before (say, "I cancelled it last month"): the
    // charges recorded since then never happened.
    if (input.end_date && (!old?.end_date || input.end_date < old.end_date)) {
      stmts.push({
        sql: `UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE sub_id = ? AND ${LIVE} AND date >= ?`,
        params: [t, t, id, input.end_date],
      });
    }
    await d.transaction(stmts);
  } else {
    id = newId();
    await d.execute(
      `INSERT INTO subscriptions(id, name, amount, cur, rate, category, unit, every, start_date, track_from, end_date, note,
         created_at, updated_at)
       VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      [
        id,
        input.name,
        input.amount,
        input.cur,
        input.rate,
        input.category,
        input.unit,
        input.every,
        input.start_date,
        input.track_from ?? day,
        input.end_date,
        input.note,
        t,
        t,
      ],
    );
  }
  await chargeDue(d);
  return id;
}

/** Stops it today, or starts it again (recording from today on). */
export async function setSubscriptionStopped(id: string, stopped: boolean) {
  const s = await getSubscription(id);
  if (!s) return;
  await saveSubscription({ ...s, end_date: stopped ? today() : null }, id);
}

/** Moves a subscription and its charges to the tombstones; returns the stamp for undo. */
export async function deleteSubscription(id: string): Promise<number> {
  const d = await db();
  const t = now();
  await d.transaction([
    { sql: `UPDATE subscriptions SET deleted_at = ?, updated_at = ? WHERE id = ?`, params: [t, t, id] },
    { sql: `UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE sub_id = ? AND ${LIVE}`, params: [t, t, id] },
  ]);
  return t;
}

export async function restoreSubscription(id: string, stamp: number) {
  const d = await db();
  const t = now();
  await d.transaction([
    { sql: `UPDATE subscriptions SET deleted_at = NULL, updated_at = ? WHERE id = ?`, params: [t, id] },
    { sql: `UPDATE transactions SET deleted_at = NULL, updated_at = ? WHERE sub_id = ? AND deleted_at = ?`, params: [t, id, stamp] },
  ]);
}

// ---------- Search ----------

export interface SearchHit {
  type: "note" | "journal" | "todo" | "transaction";
  id: string;
  title: string;
  snippet: string;
  date: string | null;
  /** A transaction's category key. */
  category?: string;
}

/**
 * Records store category keys, so the caller resolves names: `categories` are
 * the keys whose name matches `q`, and `label` turns a key into its name.
 */
export async function search(
  q: string,
  categories: string[] = [],
  label: (key: string) => string = (k) => k,
): Promise<SearchHit[]> {
  const d = await db();
  const like = `%${q.replace(/[%_]/g, (m) => "\\" + m)}%`;
  const notes = await d.query<{
    id: string;
    kind: NoteKind;
    title: string;
    plain: string;
    journal_date: string | null;
  }>(
    `SELECT id, kind, title, plain, journal_date FROM notes
     WHERE ${LIVE} AND (title LIKE ? ESCAPE '\\' OR plain LIKE ? ESCAPE '\\')
     ORDER BY updated_at DESC LIMIT 30`,
    [like, like],
  );
  const todos = await d.query<{ id: string; title: string; note: string; due_date: string | null }>(
    `SELECT id, title, note, due_date FROM todos
     WHERE ${LIVE} AND (title LIKE ? ESCAPE '\\' OR note LIKE ? ESCAPE '\\') ORDER BY updated_at DESC LIMIT 15`,
    [like, like],
  );
  const inCats = categories.length ? ` OR category IN (${categories.map(() => "?").join(", ")})` : "";
  const txs = await d.query<{ id: string; category: string; note: string; date: string; amount: number }>(
    `SELECT id, category, note, date, amount FROM transactions
     WHERE ${LIVE} AND (note LIKE ? ESCAPE '\\'${inCats}) ORDER BY date DESC LIMIT 15`,
    [like, ...categories],
  );
  const around = (text: string) => {
    const i = text.toLowerCase().indexOf(q.toLowerCase());
    if (i < 0) return text.slice(0, 80);
    const start = Math.max(0, i - 24);
    return (start > 0 ? "…" : "") + text.slice(start, start + 80);
  };
  return [
    ...notes.map((n) => ({
      type: n.kind,
      id: n.id,
      title: n.title,
      snippet: around(n.plain),
      date: n.journal_date,
    })),
    ...todos.map((t) => ({
      type: "todo" as const,
      id: t.id,
      title: t.title,
      snippet: around(t.note),
      date: t.due_date,
    })),
    ...txs.map((t) => ({
      type: "transaction" as const,
      id: t.id,
      title: t.note || label(t.category),
      snippet: `${label(t.category)} · ¥${(t.amount / 100).toFixed(2)}`,
      date: t.date,
      category: t.category,
    })),
  ];
}

// ---------- Undo & cleanup ----------

export async function restoreTodo(id: string) {
  const d = await db();
  await d.execute(`UPDATE todos SET deleted_at = NULL, updated_at = ? WHERE id = ?`, [now(), id]);
}

export async function restoreTransaction(id: string) {
  const d = await db();
  await d.execute(`UPDATE transactions SET deleted_at = NULL, updated_at = ? WHERE id = ?`, [now(), id]);
}

/**
 * Removes a note left completely empty (no title, no text), as when ⌘N is
 * pressed and the note abandoned. A synced one is purged remotely as well.
 */
export async function discardIfEmpty(id: string): Promise<boolean> {
  const d = await db();
  const [row] = await d.query<{ n: number }>(
    `SELECT COUNT(*) AS n FROM notes WHERE id = ? AND kind = 'note' AND title = '' AND ${PLAIN} = ''
       AND content NOT LIKE '%"type":"image"%' AND content NOT LIKE '%"type":"video"%'
       AND content NOT LIKE '%"type":"htmlBlock"%' AND content NOT LIKE '%"type":"sheet"%'
       AND content NOT LIKE '%"type":"pdf"%' AND content NOT LIKE '%"type":"attachment"%'
       AND deleted_at IS NULL`,
    [id],
  );
  if (!row?.n) return false;
  await d.transaction([
    {
      sql: `INSERT OR IGNORE INTO sync_purged(tbl, id) SELECT tbl, id FROM sync_state WHERE tbl = 'notes' AND id = ?`,
      params: [id],
    },
    { sql: `DELETE FROM notes WHERE id = ?`, params: [id] },
  ]);
  return true;
}

// ---------- Shares (notes published as web pages) ----------

export interface Share {
  /** The note's id. */
  id: string;
  slug: string;
  public: number;
  auto: number;
  /** The note's updated_at when it was last uploaded. */
  published_at: number | null;
  updated_at: number;
}

export interface ShareListItem extends Share {
  title: string;
  kind: NoteKind;
  journal_date: string | null;
  note_updated_at: number | null;
  /** The note is in the trash (deleted) or gone for good (missing). */
  note_state: "live" | "deleted" | "missing";
}

export async function getShare(noteId: string): Promise<Share | undefined> {
  const d = await db();
  const rows = await d.query<Share>(
    `SELECT id, slug, public, auto, published_at, updated_at FROM shares WHERE id = ? AND ${LIVE}`,
    [noteId],
  );
  return rows[0];
}

export async function saveShare(
  noteId: string,
  patch: Partial<Pick<Share, "slug" | "public" | "auto" | "published_at">> & { slug?: string },
) {
  const d = await db();
  const t = now();
  const old = await getShare(noteId);
  const row = {
    slug: old?.slug ?? "",
    public: old?.public ?? 0,
    auto: old?.auto ?? 0,
    published_at: old?.published_at ?? null,
    ...patch,
  };
  if (!row.slug) throw new Error("share without a slug");
  await d.execute(
    `INSERT INTO shares(id, slug, public, auto, published_at, created_at, updated_at, deleted_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, NULL)
     ON CONFLICT(id) DO UPDATE SET slug = excluded.slug, public = excluded.public, auto = excluded.auto,
       published_at = excluded.published_at, updated_at = excluded.updated_at, deleted_at = NULL`,
    [noteId, row.slug, row.public, row.auto, row.published_at, t, t],
  );
}

/** Every share with its note: what the settings list shows. */
export async function listShares(): Promise<ShareListItem[]> {
  const d = await db();
  return d.query<ShareListItem>(
    `SELECT s.id, s.slug, s.public, s.auto, s.published_at, s.updated_at,
            COALESCE(n.title, '') AS title, COALESCE(n.kind, 'note') AS kind, n.journal_date,
            n.updated_at AS note_updated_at,
            CASE WHEN n.id IS NULL THEN 'missing' WHEN n.deleted_at IS NOT NULL THEN 'deleted' ELSE 'live' END AS note_state
     FROM shares s LEFT JOIN notes n ON n.id = s.id
     WHERE s.${LIVE}
     ORDER BY s.public DESC, s.updated_at DESC`,
  );
}

// ---------- Attachments (images) ----------

export interface AttachmentInput {
  mime: string;
  data: Uint8Array;
  width: number;
  height: number;
}

export interface Attachment extends AttachmentInput {
  id: string;
}

export async function saveAttachment(a: AttachmentInput): Promise<string> {
  const d = await db();
  const id = newId();
  const t = now();
  await d.execute(
    `INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
    [id, a.mime, a.data, a.width, a.height, a.data.byteLength, t, t],
  );
  return id;
}

export async function getAttachment(id: string): Promise<Attachment | undefined> {
  const d = await db();
  const [row] = await d.query<Attachment>(
    `SELECT id, mime, data, width, height FROM attachments WHERE id = ? AND ${LIVE}`,
    [id],
  );
  return row;
}

/**
 * Retires images (image blocks, link card pictures) no note refers to any
 * more (including notes in the trash),
 * once they are a day old so an image pasted a moment ago and not yet saved
 * is never caught. The bytes are dropped; the tombstone syncs the deletion.
 */
export async function gcAttachments(): Promise<number> {
  const d = await db();
  const t = now();
  const candidates = await d.query<{ id: string }>(`SELECT id FROM attachments WHERE ${LIVE} AND created_at < ?`, [
    t - 24 * 3600_000,
  ]);
  let n = 0;
  for (const { id } of candidates) {
    // Image blocks hold it as "attachment", link cards' pictures as "imageAttachment".
    const [ref] = await d.query<{ n: number }>(
      `SELECT COUNT(*) AS n FROM notes WHERE content LIKE ? OR content LIKE ?`,
      [`%"attachment":"${id}"%`, `%"imageAttachment":"${id}"%`],
    );
    if (ref?.n) continue;
    await d.execute(`UPDATE attachments SET deleted_at = ?, updated_at = ?, data = X'' WHERE id = ?`, [t, t, id]);
    n++;
  }
  return n;
}

// ---------- Media (videos) ----------

export interface MediaRow {
  id: string;
  name: string;
  mime: string;
  file: string;
  size: number;
  width: number;
  height: number;
}

export async function saveMedia(m: MediaRow) {
  const d = await db();
  const t = now();
  await d.execute(
    `INSERT INTO media(id, name, mime, file, size, width, height, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
    [m.id, m.name, m.mime, m.file, m.size, m.width, m.height, t, t],
  );
}

/**
 * Retires videos no note refers to (trash included), a day after they were
 * added, and returns the files of every retired video so the caller can
 * delete them from this device.
 */
export async function retireUnusedMedia(): Promise<string[]> {
  const d = await db();
  const t = now();
  const live = await d.query<{ id: string }>(`SELECT id FROM media WHERE ${LIVE} AND created_at < ?`, [
    t - 24 * 3600_000,
  ]);
  for (const { id } of live) {
    const [ref] = await d.query<{ n: number }>(`SELECT COUNT(*) AS n FROM notes WHERE content LIKE ?`, [
      `%"media":"${id}"%`,
    ]);
    if (!ref?.n) await d.execute(`UPDATE media SET deleted_at = ?, updated_at = ? WHERE id = ?`, [t, t, id]);
  }
  const gone = await d.query<{ file: string }>(`SELECT file FROM media WHERE deleted_at IS NOT NULL`);
  return gone.map((g) => g.file);
}

/** What a full upload holds: every synced row, and the media files. */
export async function syncCounts(): Promise<{ records: number; files: number }> {
  const d = await db();
  const [row] = await d.query<{ records: number; files: number }>(
    `SELECT
       (SELECT COUNT(*) FROM attachments) + (SELECT COUNT(*) FROM media) + (SELECT COUNT(*) FROM folders) +
       (SELECT COUNT(*) FROM notes) + (SELECT COUNT(*) FROM todos) + (SELECT COUNT(*) FROM transactions) AS records,
       (SELECT COUNT(*) FROM media WHERE deleted_at IS NULL) AS files`,
  );
  return { records: Number(row?.records ?? 0), files: Number(row?.files ?? 0) };
}
