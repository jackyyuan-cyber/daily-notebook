import { useEffect, useRef, useState } from "react";
import type { Editor } from "@tiptap/react";
import { ChevronLeft, ChevronRight, Columns2, Globe, Image as ImageIcon, MoreHorizontal, Trash2, X } from "lucide-react";
import { localizeMenuItems } from "../localizeAction";
import { Thumb } from "../../components/Thumb";
import * as repo from "../../db/repo";
import { useUI } from "../../store/ui";
import { useSync } from "../../sync/service";
import { useAsync, useLoaded } from "../../lib/useAsync";
import {
  addMonths,
  daysInMonth,
  friendlyDate,
  monthLabel,
  monthOf,
  parseISODate,
  today,
  weekday,
} from "../../lib/date";
import { ColHeader, useMenu, useSaver, type MenuEntry } from "../../components/common";
import { undoToast } from "../../components/Toast";
import { exitRow } from "../../lib/motion";
import { NoteEditor, snapshot, type EditorChange } from "../../components/editor/Editor";
import { countWords } from "../notes/Notes";
import { ShareDialog } from "../../components/ShareDialog";
import { appendToEditor, registerJournalEditor } from "./quick";

/** Makes the pane showing `date` load it again, as after a sync. */
function reloadJournal(date: string) {
  const key = `j-${date}`;
  const versions = useSync.getState().versions;
  useSync.setState({ versions: { ...versions, [key]: (versions[key] ?? 0) + 1 } });
}

/**
 * Moves a day's entry to the trash with its row collapsing out, and offers
 * undo. A pane showing that day starts over empty; writing there again
 * begins a new entry.
 */
export async function trashJournalWithUndo(id: string, date: string) {
  await exitRow(id);
  await repo.trashNote(id);
  reloadJournal(date);
  useUI.getState().bump();
  undoToast("日记已移到回收站", async () => {
    await repo.restoreNote(id);
    reloadJournal(date);
    useUI.getState().bump();
  });
}

function journalMenu(id: string, date: string): MenuEntry[] {
  return [
    { label: "在右侧打开", icon: Columns2, onClick: () => useUI.getState().openSplit({ kind: "journal", date }) },
    { separator: true },
    { label: "移到回收站", icon: Trash2, danger: true, onClick: () => void trashJournalWithUndo(id, date) },
  ];
}

export function JournalList() {
  const { journalDate, openJournal } = useUI();
  const [month, setMonth] = useState(monthOf(journalDate));
  useEffect(() => setMonth(monthOf(journalDate)), [journalDate]);
  const entries = useAsync(repo.listJournal, [], []);
  const written = useAsync(() => repo.journalDatesInMonth(month), [month], new Set<string>());
  const menu = useMenu();
  const t = today();
  // Days that only exist because they were opened have nothing to list.
  const recent = entries.filter((e) => e.snippet || e.image_count > 0);

  const first = parseISODate(`${month}-01`).getDay();
  const offset = (first + 6) % 7; // weeks start on Monday
  const cells: (string | null)[] = [
    ...Array<null>(offset).fill(null),
    ...Array.from({ length: daysInMonth(month) }, (_, i) => `${month}-${String(i + 1).padStart(2, "0")}`),
  ];

  return (
    <section className="col list-col journal-list">
      <ColHeader>
        <span className="col-title">日记</span>
        <div className="spacer" />
        {journalDate !== t && (
          <button className="btn ghost journal-back" title="回到今天  ⌘J" onClick={() => openJournal(t)}>
            回到今天
          </button>
        )}
      </ColHeader>
      <div className="scroll list-pad">
        <div className="jcal">
          <div className="jcal-head">
            <span className="jcal-month">{monthLabel(month)}</span>
            <button className="icon-btn sm" onClick={() => setMonth(addMonths(month, -1))} title="上个月">
              <ChevronLeft size={15} />
            </button>
            <button className="icon-btn sm" onClick={() => setMonth(addMonths(month, 1))} title="下个月">
              <ChevronRight size={15} />
            </button>
          </div>
          <div className="jcal-grid">
            {["一", "二", "三", "四", "五", "六", "日"].map((d) => (
              <span key={d} className="jcal-wd">
                {d}
              </span>
            ))}
            {cells.map((d, i) =>
              d ? (
                <button
                  key={d}
                  className={
                    "jcal-day" +
                    (d === journalDate ? " selected" : "") +
                    (d === t ? " today" : "") +
                    (d > t ? " future" : "")
                  }
                  onClick={() => openJournal(d)}
                >
                  {Number(d.slice(8))}
                  {written.has(d) && <span className="jcal-dot" />}
                </button>
              ) : (
                <span key={"e" + i} />
              ),
            )}
          </div>
        </div>

        {recent.length > 0 && <div className="list-section-label">最近</div>}
        {recent.map((e) => (
          <button
            key={e.id}
            data-row-id={e.id}
            className={"list-row" + (e.journal_date === journalDate ? " active" : "")}
            onClick={(ev) =>
              ev.altKey
                ? useUI.getState().openSplit({ kind: "journal", date: e.journal_date! })
                : openJournal(e.journal_date!)
            }
            onAuxClick={(ev) => ev.button === 1 && openJournal(e.journal_date!, { newTab: true })}
            onContextMenu={(ev) => menu.open(ev, journalMenu(e.id, e.journal_date!))}
          >
            <div className="row-main">
              <div className="row-title">
                {friendlyDate(e.journal_date!)}
                <span className="wd">{weekday(e.journal_date!)}</span>
              </div>
              {e.snippet ? (
                <div className="row-snippet">{e.snippet}</div>
              ) : (
                <div className="row-snippet muted">
                  <ImageIcon size={12} /> {e.image_count} 张图片
                </div>
              )}
            </div>
            {e.thumb && <Thumb value={e.thumb} />}
          </button>
        ))}
      </div>
      {menu.node}
    </section>
  );
}

export function JournalDetail({ date, primary }: { date: string; primary: boolean }) {
  // Journal ids derive from the date (older entries may not: then 0 is fine).
  const version = useSync((s) => s.versions[`j-${date}`] ?? 0);
  // The current day stays up until the next one has loaded (no blank pane).
  const loaded = useLoaded(`${date}:${version}`, async () => ({ date, note: (await repo.findJournal(date)) ?? null }));
  if (!loaded) return <div className="pane-doc" />;
  const { date: shownDate, note } = loaded.value;
  return <JournalDoc key={loaded.key} date={shownDate} note={note} primary={primary} />;
}

function JournalDoc({ date, note, primary }: { date: string; note: repo.Note | null; primary: boolean }) {
  const bump = useUI((s) => s.bump);
  const setDoc = useUI((s) => s.setDoc);
  const [words, setWords] = useState(() => countWords(note?.plain ?? ""));
  const idRef = useRef<Promise<string> | null>(note ? Promise.resolve(note.id) : null);
  // Whether the day has an entry to delete: it has once anything was saved.
  const [exists, setExists] = useState(!!note);
  const menu = useMenu();
  const moreRef = useRef<HTMLButtonElement>(null);
  const rev = useUI((s) => s.rev);
  const shared = useAsync(
    () => (note?.id ? repo.getShare(note.id).then((s) => !!s?.public) : Promise.resolve(false)),
    [note?.id, rev],
    false,
  );
  const [sharing, setSharing] = useState<string | null>(null);
  const share = async () => {
    saver.flush();
    if (idRef.current) setSharing(await idRef.current);
  };
  // Thoughts from the quick capture panel go through this editor while the
  // day is on screen (see quick.ts).
  const [editor, setEditor] = useState<Editor | null>(null);
  useEffect(() => (editor ? registerJournalEditor(date, (nodes) => appendToEditor(editor, nodes)) : undefined), [editor, date]);

  // The entry is created on the first keystroke, so browsing days adds no rows.
  const saver = useSaver<EditorChange>(async (c) => {
    idRef.current ??= repo.ensureJournal(date);
    const id = await idRef.current;
    await repo.saveNoteContent(id, { content: c.json, plain: c.text, tags: c.tags, openTasks: c.openTasks });
    setExists(true);
    bump();
  });

  const trash = async () => {
    saver.flush(); // what was just typed goes to the trash with the rest
    if (idRef.current) void trashJournalWithUndo(await idRef.current, date);
  };

  const saving = saver.status === "pending";
  useEffect(() => {
    if (primary) setDoc({ words, saving });
  }, [primary, words, saving, setDoc]);

  const isToday = date === today();
  const d = parseISODate(date);

  return (
    <div className="pane-doc">
      {(exists || !primary) && (
        <div className="doc-actions">
          {exists && shared && (
            <button className="icon-btn sm on" title="已公开为网页（点击管理）" onClick={() => void share()}>
              <Globe size={14} />
            </button>
          )}
          {exists && (
            <button
              ref={moreRef}
              className="icon-btn sm"
              title="更多"
              onClick={() =>
                menu.openBelow(moreRef.current!, [
                  ...(primary
                    ? [
                        { label: "在右侧打开", icon: Columns2, onClick: () => useUI.getState().openSplit({ kind: "journal", date }) },
                        { separator: true },
                      ]
                    : []),
                  { label: shared ? "分享设置…" : "分享为网页…", icon: Globe, onClick: () => void share() },
                  ...localizeMenuItems(editor),
                  { separator: true },
                  { label: "移到回收站", icon: Trash2, danger: true, onClick: () => void trash() },
                ])
              }
            >
              <MoreHorizontal size={15} />
            </button>
          )}
          {!primary && (
            <button className="icon-btn sm" title="关闭分屏  ⌥⌘\\" onClick={() => useUI.getState().openSplit(null)}>
              <X size={14} />
            </button>
          )}
        </div>
      )}
      {menu.node}
      {sharing && <ShareDialog noteId={sharing} onClose={() => setSharing(null)} />}
      <div className="scroll">
        <div className="doc">
          <div className="journal-head">
            <span className="journal-day">
              {d.getMonth() + 1}月{d.getDate()}日
            </span>
            <span className="journal-sub">
              {weekday(date)} · {d.getFullYear()}年
              {isToday && (
                <>
                  {" · "}
                  <span className="journal-today">今天</span>
                </>
              )}
            </span>
          </div>
          <NoteEditor
            content={note?.content ?? ""}
            onReady={(e) => {
              setWords(countWords(snapshot(e).prose));
              setEditor(e);
            }}
            autofocus={primary && isToday && !note?.plain}
            placeholder="写点什么，/ 插入"
            onChange={(c) => {
              setWords(countWords(c.prose));
              saver.schedule(c);
            }}
          />
        </div>
      </div>
    </div>
  );
}
