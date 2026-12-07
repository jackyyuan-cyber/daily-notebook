// The document a pane shows: a note (NoteDetail in the old Notes.tsx) or one
// day's journal (JournalDetail in Journal.tsx), with its header, its
// buttons and the editor. Go says which (events.editorShow); the window
// around it (tabs, lists, status bar, share dialog) is native.
import { useEffect, useRef, useState } from "react";
import type { Editor as TiptapEditor } from "@tiptap/react";
import {
  ChevronDown,
  Columns2,
  Copy,
  Folder,
  FoldHorizontal,
  Globe,
  MoreHorizontal,
  Pin,
  TableOfContents,
  Trash2,
  UnfoldHorizontal,
  X,
} from "lucide-react";
import { Editor, type EditorDoc } from "./mygo";
import * as repo from "./db/repo";
import { useUI } from "./store/ui";
import { useSync } from "./sync/service";
import { useAsync, useLoaded } from "./lib/useAsync";
import { parseISODate, relativeTime, today, weekday } from "./lib/date";
import { copyText } from "./lib/clipboard";
import { EMPTY_TREE, pathLabel } from "./lib/folderTree";
import { AutoTextarea, useMenu, useSaver } from "./components/common";
import { NoteEditor, snapshot, type EditorChange } from "./components/editor/Editor";
import { undoToast, toast } from "./components/Toast";
import { Outline } from "./components/Outline";
import { localizeMenuItems } from "./features/localizeAction";
import { appendToEditor, registerJournalEditor } from "./features/journal/quick";

/** The pane: the document Go says, in the window's theme and layout. */
export function Page() {
  const show = useUI((s) => s.show);
  if (!show || !show.kind) return <div className="pane-doc" />;
  return show.kind === "note" ? (
    <NoteDetail id={show.id!} show={show} />
  ) : (
    <JournalDetail date={show.date!} show={show} />
  );
}

/** Tells the status bar the main pane's word count and save state. */
function useReport(primary: boolean, words: number, saving: boolean) {
  useEffect(() => {
    if (primary) void Editor.report(words, saving).catch(() => {});
  }, [primary, words, saving]);
}

/** Counts CJK characters individually and other words by whitespace. */
export function countWords(text: string): number {
  const cjk = text.match(/[㐀-鿿豈-﫿]/g)?.length ?? 0;
  const latin = text.replace(/[㐀-鿿豈-﫿]/g, " ").match(/[A-Za-z0-9_'-]+/g)?.length ?? 0;
  return cjk + latin;
}

/** Images, videos, files, HTML, spreadsheets: a note holding one is not empty. */
const hasBlocks = (json: string) => /"type":"(image|video|htmlBlock|sheet|pdf|attachment)"/.test(json);

// ---------- Notes ----------

/** Moves a note to the trash, closes its tabs, and offers undo. */
async function trashNoteWithUndo(id: string) {
  await repo.trashNote(id);
  void Editor.noteGone(id);
  undoToast("已移到回收站", async () => {
    await repo.restoreNote(id);
    useUI.getState().bump();
  });
}

async function moveNoteWithToast(id: string, folder: repo.Folder | null) {
  await repo.moveNote(id, folder?.id ?? null);
  toast(folder ? `已移到「${pathLabel(folder)}」` : "已移出文件夹");
}

function NoteDetail({ id, show }: { id: string; show: EditorDoc }) {
  // Reload the editor when a sync replaces this note.
  const version = useSync((s) => s.versions[id] ?? 0);
  // The current note stays up until the next one has loaded, so switching
  // swaps documents in one step instead of blanking the pane in between.
  const loaded = useLoaded(`${id}:${version}`, async () => ({ id, note: (await repo.getNote(id)) ?? null }));
  if (!loaded) return <div className="pane-doc" />;
  const { id: shownId, note } = loaded.value;
  return <NoteDoc key={loaded.key} id={shownId} initial={note} show={show} />;
}

function NoteDoc({ id, initial, show }: { id: string; initial: repo.Note | null; show: EditorDoc }) {
  const { primary, wide, outline, layout } = show;
  const bump = useUI((s) => s.bump);
  const [editor, setEditor] = useState<TiptapEditor | null>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const [note, setNote] = useState<repo.Note | null>(initial);
  const [title, setTitle] = useState(initial?.title ?? "");
  const [words, setWords] = useState(() => countWords(initial?.plain ?? ""));
  const [tags, setTags] = useState<string[]>(initial?.tags ? initial.tags.split(" ") : []);
  const folders = useAsync(repo.listFolders, [], EMPTY_TREE);
  const editorRef = useRef<TiptapEditor | null>(null);
  const titleRef = useRef<HTMLTextAreaElement>(null);
  // What the note holds right now, for discarding it when left empty.
  const live = useRef({
    loaded: !!initial,
    title: initial?.title ?? "",
    text: initial?.plain ?? "",
    media: hasBlocks(initial?.content ?? ""),
  });
  const menu = useMenu();
  const moreRef = useRef<HTMLButtonElement>(null);
  const folderRef = useRef<HTMLButtonElement>(null);
  const rev = useUI((s) => s.rev);
  const shared = useAsync(() => repo.getShare(id).then((s) => !!s?.public), [id, rev], false);

  // A note abandoned with no title and no text is not worth keeping. The
  // discard waits a tick: React's StrictMode unmounts and remounts every
  // component once in development, and that remount cancels it.
  const discardTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => {
    clearTimeout(discardTimer.current);
    return () => {
      discardTimer.current = setTimeout(() => {
        const l = live.current;
        if (!l.loaded || l.title.trim() || l.text.trim() || l.media) return;
        void repo.discardIfEmpty(id).then((gone) => {
          if (gone) void Editor.noteGone(id);
        });
      }, 0);
    };
  }, [id]);

  const content = useSaver<EditorChange>(async (c) => {
    await repo.saveNoteContent(id, { content: c.json, plain: c.text, tags: c.tags, openTasks: c.openTasks });
  });
  const titleSaver = useSaver<string>(async (t) => {
    await repo.setNoteTitle(id, t);
  });

  const saving = content.status === "pending" || titleSaver.status === "pending";
  useReport(primary, words, saving);

  // A new, empty note opens with the caret in its title: the page takes the keyboard.
  const fresh = primary && !!note && !note.title && !note.plain && !hasBlocks(note.content);
  useEffect(() => {
    if (fresh) void Editor.focus().catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (note === null || note.deleted_at) return <Gone id={id} />;

  const folder = note.folder_id ? folders.byId.get(note.folder_id) : undefined;
  const reload = async () => {
    setNote((await repo.getNote(id)) ?? null);
    bump();
  };
  // The macOS layouts keep width and outline in their toolbar.
  const viewButtons = layout === "console";

  return (
    <div className="pane-doc">
      <div className="doc-actions">
        {viewButtons && (
          <button className="icon-btn sm" title={wide ? "窄版" : "宽版"} onClick={() => void Editor.setWide(!wide)}>
            {wide ? <FoldHorizontal size={14} /> : <UnfoldHorizontal size={14} />}
          </button>
        )}
        {viewButtons && (
          <button
            className={"icon-btn sm" + (outline ? " on" : "")}
            title={outline ? "隐藏目录" : "显示目录"}
            onClick={() => void Editor.setOutline(!outline)}
          >
            <TableOfContents size={14} />
          </button>
        )}
        <button
          className={"icon-btn sm" + (note.pinned ? " on" : "")}
          title={note.pinned ? "取消置顶" : "置顶"}
          onClick={async () => {
            await repo.setNotePinned(id, !note.pinned);
            await reload();
          }}
        >
          <Pin size={14} />
        </button>
        {shared && (
          <button className="icon-btn sm on" title="已公开为网页（点击管理）" onClick={() => void share(id, content.flush)}>
            <Globe size={14} />
          </button>
        )}
        <button
          ref={moreRef}
          className="icon-btn sm"
          title="更多"
          onClick={() =>
            menu.openBelow(moreRef.current!, [
              {
                label: shared ? "分享设置…" : "分享为网页…",
                icon: Globe,
                onClick: () => void share(id, content.flush),
              },
              ...localizeMenuItems(editorRef.current),
              {
                label: "复制为 Markdown",
                icon: Copy,
                onClick: async () => {
                  const body = editorRef.current?.getMarkdown() ?? "";
                  await copyText((title ? `# ${title}\n\n` : "") + body);
                  toast("已复制为 Markdown");
                },
              },
              ...(primary
                ? [{ label: "在右侧打开", icon: Columns2, onClick: () => void Editor.openSplit({ kind: "note", id }) }]
                : []),
              { separator: true },
              {
                label: "移到回收站",
                icon: Trash2,
                danger: true,
                onClick: () => {
                  content.flush();
                  titleSaver.flush();
                  live.current.loaded = false; // trashed on purpose, not discarded
                  void trashNoteWithUndo(id);
                },
              },
            ])
          }
        >
          <MoreHorizontal size={15} />
        </button>
        {!primary && (
          <button className="icon-btn sm" title="关闭分屏  ⌥⌘\\" onClick={() => void Editor.closeSplit()}>
            <X size={14} />
          </button>
        )}
      </div>
      <div className="doc-body">
        <div className="scroll" ref={scrollRef}>
          <div className={"doc" + (wide ? " wide" : "")}>
            <AutoTextarea
              ref={titleRef}
              className="doc-title"
              placeholder="无标题"
              value={title}
              autoFocus={fresh}
              onChange={(e) => {
                const t = e.target.value.replace(/\n/g, "");
                live.current.title = t;
                setTitle(t);
                titleSaver.schedule(t);
              }}
              onKeyDown={(e) => {
                const el = e.currentTarget;
                // ↓ on the title's last line moves into the text.
                if (e.key === "ArrowDown" && el.selectionStart === el.value.length) {
                  e.preventDefault();
                  const ed = editorRef.current;
                  ed?.view.focus();
                  ed?.commands.focus("start");
                  return;
                }
                if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  // view.focus() moves focus now; commands.focus() alone waits a
                  // frame, and keys typed in between would land in the title.
                  const ed = editorRef.current;
                  ed?.view.focus();
                  ed?.commands.focus("start");
                }
              }}
            />
            <div className="doc-meta">
              <button
                ref={folderRef}
                className="meta-btn"
                title="移动到文件夹"
                onClick={() =>
                  menu.openBelow(folderRef.current!, [
                    ...folders.flat.map((f) => ({
                      label: f.name,
                      icon: Folder,
                      indent: f.depth,
                      hint: f.id === note.folder_id ? "当前" : undefined,
                      onClick: async () => {
                        await moveNoteWithToast(id, f);
                        await reload();
                      },
                    })),
                    ...(folders.flat.length ? [{ separator: true }] : []),
                    {
                      label: "不放入文件夹",
                      onClick: async () => {
                        await moveNoteWithToast(id, null);
                        await reload();
                      },
                    },
                  ])
                }
              >
                <Folder size={12} style={{ flexShrink: 0 }} />
                <span className="meta-path">{folder ? pathLabel(folder) : "未归档"}</span>
                <ChevronDown size={11} style={{ flexShrink: 0 }} />
              </button>
              <span>编辑于 {relativeTime(note.updated_at)}</span>
              <span>{words} 字</span>
              {tags.length > 0 && (
                <span className="doc-tags">
                  {tags.map((t) => (
                    <span className="tag" key={t} title={`#${t}`}>
                      #{t}
                    </span>
                  ))}
                </span>
              )}
            </div>
            <NoteEditor
              content={note.content}
              autofocus={false}
              onReady={(e) => {
                editorRef.current = e;
                setEditor(e);
                setWords(countWords(snapshot(e).prose)); // the stored text also holds spreadsheet cells
              }}
              onExitTop={() => {
                const el = titleRef.current;
                if (!el) return;
                el.focus();
                el.setSelectionRange(el.value.length, el.value.length);
              }}
              onChange={(c) => {
                live.current.text = c.text;
                live.current.media = hasBlocks(c.json);
                setWords(countWords(c.prose));
                setTags(c.tags);
                content.schedule(c);
              }}
            />
          </div>
        </div>
        {outline && <Outline editor={editor} scroller={scrollRef} />}
      </div>
      {menu.node}
    </div>
  );
}

/** Opens the window's share dialog for a note, once what was typed is saved. */
async function share(id: string, flush: () => void) {
  flush();
  await Editor.share(id);
}

/** The open note vanished (deleted elsewhere, or by sync): close its tabs. */
function Gone({ id }: { id: string }) {
  useEffect(() => void Editor.noteGone(id), [id]);
  return <div className="pane-doc" />;
}

// ---------- Journal ----------

/** Makes the pane showing `date` load it again, as after a sync. */
function reloadJournal(date: string) {
  const key = `j-${date}`;
  const versions = useSync.getState().versions;
  useSync.setState({ versions: { ...versions, [key]: (versions[key] ?? 0) + 1 } });
}

/**
 * Moves a day's entry to the trash and offers undo. The pane starts over
 * empty; writing there again begins a new entry.
 */
async function trashJournalWithUndo(id: string, date: string) {
  await repo.trashNote(id);
  reloadJournal(date);
  undoToast("日记已移到回收站", async () => {
    await repo.restoreNote(id);
    reloadJournal(date);
  });
}

function JournalDetail({ date, show }: { date: string; show: EditorDoc }) {
  // Journal ids derive from the date; older entries may have another id,
  // which a sync replacing them reloads by too.
  const [shownId, setShownId] = useState<string | null>(null);
  const version = useSync((s) => (s.versions[`j-${date}`] ?? 0) + (shownId ? (s.versions[shownId] ?? 0) : 0));
  // The current day stays up until the next one has loaded (no blank pane).
  const loaded = useLoaded(`${date}:${version}`, async () => ({ date, note: (await repo.findJournal(date)) ?? null }));
  const id = loaded?.value.note?.id ?? null;
  useEffect(() => setShownId(id && id !== `j-${loaded?.value.date}` ? id : null), [id, loaded?.value.date]);
  if (!loaded) return <div className="pane-doc" />;
  return <JournalDoc key={loaded.key} date={loaded.value.date} note={loaded.value.note} show={show} />;
}

function JournalDoc({ date, note, show }: { date: string; note: repo.Note | null; show: EditorDoc }) {
  const { primary } = show;
  const [words, setWords] = useState(() => countWords(note?.plain ?? ""));
  const idRef = useRef<Promise<string> | null>(note ? Promise.resolve(note.id) : null);
  // Whether the day has an entry to delete: it has once anything was saved.
  const [exists, setExists] = useState(!!note);
  const menu = useMenu();
  const moreRef = useRef<HTMLButtonElement>(null);
  const rev = useUI((s) => s.rev);
  const [savedId, setSavedId] = useState(note?.id ?? null);
  const shared = useAsync(
    () => (savedId ? repo.getShare(savedId).then((s) => !!s?.public) : Promise.resolve(false)),
    [savedId, rev],
    false,
  );
  const shareDay = async () => {
    saver.flush();
    if (idRef.current) await Editor.share(await idRef.current);
  };
  // Thoughts from the quick capture panel go through this editor while the
  // day is on screen (see quick.ts).
  const [editor, setEditor] = useState<TiptapEditor | null>(null);
  useEffect(
    () => (editor ? registerJournalEditor(date, (nodes) => appendToEditor(editor, nodes)) : undefined),
    [editor, date],
  );

  // The entry is created on the first keystroke, so browsing days adds no rows.
  const saver = useSaver<EditorChange>(async (c) => {
    idRef.current ??= repo.ensureJournal(date);
    const id = await idRef.current;
    await repo.saveNoteContent(id, { content: c.json, plain: c.text, tags: c.tags, openTasks: c.openTasks });
    setExists(true);
    setSavedId(id);
  });

  const trash = async () => {
    saver.flush(); // what was just typed goes to the trash with the rest
    if (idRef.current) void trashJournalWithUndo(await idRef.current, date);
  };

  const saving = saver.status === "pending";
  useReport(primary, words, saving);

  const isToday = date === today();
  const autofocus = primary && isToday && !note?.plain;
  useEffect(() => {
    if (autofocus) void Editor.focus().catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const d = parseISODate(date);

  return (
    <div className="pane-doc">
      {(exists || !primary) && (
        <div className="doc-actions">
          {exists && shared && (
            <button className="icon-btn sm on" title="已公开为网页（点击管理）" onClick={() => void shareDay()}>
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
                        {
                          label: "在右侧打开",
                          icon: Columns2,
                          onClick: () => void Editor.openSplit({ kind: "journal", date }),
                        },
                        { separator: true },
                      ]
                    : []),
                  { label: shared ? "分享设置…" : "分享为网页…", icon: Globe, onClick: () => void shareDay() },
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
            <button className="icon-btn sm" title="关闭分屏  ⌥⌘\\" onClick={() => void Editor.closeSplit()}>
              <X size={14} />
            </button>
          )}
        </div>
      )}
      {menu.node}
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
            autofocus={autofocus}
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
