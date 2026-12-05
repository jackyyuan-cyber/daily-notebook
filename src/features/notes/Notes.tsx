import { useEffect, useRef, useState } from "react";
import type { Editor } from "@tiptap/react";
import {
  ChevronDown,
  Columns2,
  Copy,
  Folder,
  FolderInput,
  FoldHorizontal,
  Globe,
  MoreHorizontal,
  Pin,
  PinOff,
  SquarePen,
  TableOfContents,
  Trash2,
  UnfoldHorizontal,
  X,
} from "lucide-react";
import { localizeMenuItems } from "../localizeAction";
import * as repo from "../../db/repo";
import { useUI } from "../../store/ui";
import { useSync } from "../../sync/service";
import { useAsync, useLoaded } from "../../lib/useAsync";
import { relativeTime } from "../../lib/date";
import {
  AutoTextarea,
  ColHeader,
  Empty,
  useListKeys,
  useMenu,
  useSaver,
  type MenuEntry,
} from "../../components/common";
import { NoteEditor, snapshot, type EditorChange } from "../../components/editor/Editor";
import { undoToast, toast } from "../../components/Toast";
import { exitRow, neighborRowId } from "../../lib/motion";
import { copyText } from "../../lib/clipboard";
import { FolderNav } from "../../components/FolderNav";
import { Resizer } from "../../components/Resizer";
import { EMPTY_TREE, pathLabel } from "../../lib/folderTree";
import { Outline } from "../../components/Outline";
import { ShareDialog } from "../../components/ShareDialog";

/** MIME type a dragged note carries, read by the sidebar's drop targets. */
export const NOTE_DRAG_TYPE = "application/x-dn-note";

/** Moves a note to the trash with the row collapsing out, and offers undo. */
export async function trashNoteWithUndo(id: string) {
  const next = neighborRowId(id);
  await exitRow(id);
  await repo.trashNote(id);
  closeNoteEverywhere(id, next);
  useUI.getState().bump();
  undoToast("已移到回收站", async () => {
    await repo.restoreNote(id);
    useUI.getState().bump();
  });
}

/**
 * A note is gone: its active tab moves on to `next` (the list's neighbour) when
 * there is one, other tabs and the split pane showing it close.
 */
function closeNoteEverywhere(id: string, next: string | null) {
  const ui = useUI.getState();
  const active = ui.tabs[ui.tab];
  if (next && active?.kind === "note" && active.id === id && ui.section === "notes") ui.openNote(next);
  useUI.getState().closeTabsFor((t) => t.kind === "note" && t.id === id);
}

/** Batch actions on the notes picked with ⌘/⇧-click. */
export async function trashNotesWithUndo(ids: string[]) {
  await Promise.all(ids.map((id) => exitRow(id)));
  for (const id of ids) await repo.trashNote(id);
  useUI.getState().closeTabsFor((t) => t.kind === "note" && ids.includes(t.id));
  useUI.getState().setSelected([]);
  useUI.getState().bump();
  undoToast(`已将 ${ids.length} 篇移到回收站`, async () => {
    for (const id of ids) await repo.restoreNote(id);
    useUI.getState().bump();
  });
}

export async function moveNoteWithToast(id: string, folder: repo.Folder | null) {
  await repo.moveNote(id, folder?.id ?? null);
  useUI.getState().bump();
  toast(folder ? `已移到「${pathLabel(folder)}」` : "已移出文件夹");
}

/** A new note in `folderId`, or by default in the folder being viewed. */
export async function newNote(folderId?: string | null) {
  const { folderId: current, section } = useUI.getState();
  const target = folderId !== undefined ? folderId : section === "notes" ? current : null;
  const id = await repo.createNote({ folderId: target });
  const ui = useUI.getState();
  if (folderId !== undefined) {
    if (ui.section !== "notes" || ui.tag || ui.folderId !== folderId) ui.showNotes({ folderId });
  } else if (section !== "notes") ui.showNotes({});
  else if (ui.tag) ui.showNotes({ folderId: ui.folderId });
  // A new note always gets its own tab, so what you were reading stays open.
  useUI.getState().openNote(id, { newTab: true });
  useUI.getState().bump();
}

function noteMenu(n: repo.NoteSummary, folders: repo.FolderTree, bump: () => void): MenuEntry[] {
  return [
    {
      label: n.pinned ? "取消置顶" : "置顶",
      icon: n.pinned ? PinOff : Pin,
      onClick: async () => {
        await repo.setNotePinned(n.id, !n.pinned);
        bump();
      },
    },
    { separator: true },
    ...folders.flat
      .filter((f) => f.id !== n.folder_id)
      .map((f) => ({
        label: `移到「${pathLabel(f)}」`,
        icon: FolderInput,
        onClick: () => moveNoteWithToast(n.id, f),
      })),
    ...(n.folder_id
      ? [
          {
            label: "移出文件夹",
            icon: FolderInput,
            onClick: () => moveNoteWithToast(n.id, null),
          },
        ]
      : []),
    { separator: true },
    {
      label: "移到回收站",
      icon: Trash2,
      danger: true,
      onClick: () => trashNoteWithUndo(n.id),
    },
  ];
}

/** Height the folders leave to the list below them; the stylesheet keeps the same. */
const FOLDERS_ROOM = 120;

/** Length for the row's meta line: 309 字 / 1.4万 字. */
function charsLabel(n: number): string {
  if (n < 10_000) return `${n} 字`;
  return `${(n / 10_000).toFixed(1).replace(/\.0$/, "")}万 字`;
}

export function NoteList() {
  const { folderId, tag, noteId, openNote, openSplit, selected, setSelected, bump, layout } = useUI();
  const notes = useAsync(() => repo.listNotes({ folderId, tag }), [folderId, tag], []);
  const folders = useAsync(repo.listFolders, [], EMPTY_TREE);
  const menu = useMenu();
  const batchRef = useRef<HTMLButtonElement>(null);
  const pickRef = useRef<HTMLButtonElement>(null);
  const anchor = useRef<string | null>(null);
  const [dragging, setDragging] = useState<string | null>(null);

  // First visit with no note open: show the newest, so the page isn't blank.
  const opened = useRef(false);
  useEffect(() => {
    if (opened.current || !notes.length) return;
    opened.current = true;
    const s = useUI.getState();
    if (!s.tabs.some((t) => t.kind === "note")) openNote(notes[0]!.id);
  }, [notes, openNote]);

  useListKeys(
    notes.map((n) => n.id),
    noteId,
    openNote,
  );

  // Esc drops a batch selection.
  useEffect(() => {
    if (selected.length < 2) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && !document.querySelector(".overlay") && setSelected([]);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [selected.length, setSelected]);

  const click = (e: React.MouseEvent, id: string) => {
    if (e.altKey) return openSplit({ kind: "note", id });
    if (e.metaKey || e.ctrlKey) {
      const base = selected.length ? selected : noteId ? [noteId] : [];
      anchor.current = id;
      return setSelected(base.includes(id) ? base.filter((x) => x !== id) : [...base, id]);
    }
    if (e.shiftKey) {
      const ids = notes.map((n) => n.id);
      const from = ids.indexOf(anchor.current ?? noteId ?? id);
      const to = ids.indexOf(id);
      return setSelected(ids.slice(Math.min(from, to), Math.max(from, to) + 1));
    }
    anchor.current = id;
    setSelected([]);
    openNote(id);
  };

  const batching = selected.length > 1;
  const total = notes.length;
  // The macOS layouts have no title bar to say which folder or tag this is.
  const folder = folderId ? folders.byId.get(folderId) : undefined;
  const title = layout === "console" ? "笔记" : tag ? `#${tag}` : (folder?.name ?? "全部笔记");

  return (
    <section className="col list-col">
      <ColHeader>
        <span className="col-title">{title}</span>
        <span className="col-count">{total}</span>
        <div className="spacer" />
        <button
          className="icon-btn sm"
          title={folder && !tag ? `在「${folder.name}」新建笔记  ⌘N` : "新建笔记  ⌘N"}
          onClick={() => newNote()}
        >
          <SquarePen size={15} />
        </button>
        {/* Outside a folder, ⌄ picks where the new note goes. */}
        {!folder && folders.flat.length > 0 && (
          <button
            ref={pickRef}
            className="icon-btn sm new-pick"
            title="新建到文件夹…"
            onClick={() =>
              menu.openBelow(pickRef.current!, [
                ...folders.flat.map((f) => ({
                  label: f.name,
                  icon: Folder,
                  indent: f.depth,
                  onClick: () => newNote(f.id),
                })),
                { separator: true },
                { label: "不放入文件夹", hint: "⌘N", onClick: () => newNote(null) },
              ])
            }
          >
            <ChevronDown size={12} />
          </button>
        )}
      </ColHeader>
      <div className="notes-panel">
        {/* The macOS layouts keep the folders in their sidebar. */}
        {layout === "console" && (
          <>
            <FolderNav />
            <Resizer
              axis="y"
              className="folders-resizer"
              cssVar="--folders-h"
              storageKey="dn-folders-h"
              scope={(h) => h.parentElement}
              min={60}
              max={(h) => Math.max(60, h.parentElement!.clientHeight - FOLDERS_ROOM)}
            />
          </>
        )}
        <div className="scroll dense" key={`${folderId}|${tag}`}>
          {notes.map((n) => {
            const folder = !folderId && n.folder_id ? folders.byId.get(n.folder_id) : undefined;
            const picked = batching && selected.includes(n.id);
            return (
              <button
                key={n.id}
                data-row-id={n.id}
                draggable
                className={
                  "dense-row" +
                  (n.id === noteId && !batching ? " active" : "") +
                  (picked ? " picked" : "") +
                  (dragging === n.id ? " dragging" : "")
                }
                title={n.snippet || undefined}
                onClick={(e) => click(e, n.id)}
                onAuxClick={(e) => e.button === 1 && openNote(n.id, { newTab: true })}
                onContextMenu={(e) => menu.open(e, noteMenu(n, folders, bump))}
                onDragStart={(e) => {
                  e.dataTransfer.setData(NOTE_DRAG_TYPE, n.id);
                  e.dataTransfer.effectAllowed = "move";
                  setDragging(n.id);
                }}
                onDragEnd={() => setDragging(null)}
              >
                <span className={"dense-title" + (n.title ? "" : " untitled")}>
                  {!!n.pinned && <Pin size={11} className="pin" />}
                  <span className="t">{n.title || "无标题"}</span>
                  <span className="dense-time">{relativeTime(n.updated_at)}</span>
                </span>
                <span className="dense-meta">
                  {folder && (
                    <span className="dense-folder">
                      <Folder size={11} />
                      <span>{folder.name}</span>
                    </span>
                  )}
                  {n.tags && (
                    <span className="dense-tags">
                      {n.tags
                        .split(" ")
                        .filter(Boolean)
                        .map((t) => `#${t}`)
                        .join(" ")}
                    </span>
                  )}
                  {n.chars > 0 && (
                    <span className="dense-chars" title={`${n.chars} 字`}>
                      {charsLabel(n.chars)}
                    </span>
                  )}
                </span>
              </button>
            );
          })}
          {!notes.length && (
            <Empty title={tag ? "没有带这个标签的笔记" : folder ? "文件夹是空的" : "还没有笔记"}>
              <button className="btn" onClick={() => newNote()}>
                <SquarePen size={14} /> 新建笔记
              </button>
            </Empty>
          )}
        </div>
        {batching && (
          <div className="batch-bar">
            <span className="batch-n">已选 {selected.length} 篇</span>
            <div className="spacer" />
            <button
              ref={batchRef}
              className="btn ghost"
              onClick={() =>
                menu.openBelow(batchRef.current!, [
                  ...folders.flat.map((f) => ({
                    label: f.name,
                    icon: Folder,
                    indent: f.depth,
                    onClick: async () => {
                      for (const id of selected) await repo.moveNote(id, f.id);
                      setSelected([]);
                      bump();
                      toast(`已将 ${selected.length} 篇移到「${pathLabel(f)}」`);
                    },
                  })),
                  ...(folders.flat.length ? [{ separator: true }] : []),
                  {
                    label: "移出文件夹",
                    onClick: async () => {
                      for (const id of selected) await repo.moveNote(id, null);
                      setSelected([]);
                      bump();
                      toast(`已将 ${selected.length} 篇移出文件夹`);
                    },
                  },
                ])
              }
            >
              <FolderInput size={13} /> 移动
            </button>
            <button
              className="btn ghost"
              onClick={async () => {
                for (const id of selected) await repo.setNotePinned(id, true);
                setSelected([]);
                bump();
              }}
            >
              <Pin size={13} /> 置顶
            </button>
            <button className="btn ghost danger" onClick={() => void trashNotesWithUndo(selected)}>
              <Trash2 size={13} /> 删除
            </button>
            <button className="icon-btn sm" title="取消选择  esc" onClick={() => setSelected([])}>
              <X size={13} />
            </button>
          </div>
        )}
      </div>
      {menu.node}
    </section>
  );
}

/** One note in a pane: the active tab (primary) or the split's right side. */
export function NoteDetail({ id, primary }: { id: string; primary: boolean }) {
  // Reload the editor when a sync replaces this note.
  const version = useSync((s) => s.versions[id] ?? 0);
  // The current note stays up until the next one has loaded, so switching
  // swaps documents in one step instead of blanking the pane in between.
  const loaded = useLoaded(`${id}:${version}`, async () => ({ id, note: (await repo.getNote(id)) ?? null }));
  if (!loaded) return <div className="pane-doc" />;
  const { id: shownId, note } = loaded.value;
  return <NoteDoc key={loaded.key} id={shownId} initial={note} primary={primary} />;
}

function NoteDoc({ id, initial, primary }: { id: string; initial: repo.Note | null; primary: boolean }) {
  const bump = useUI((s) => s.bump);
  const setDoc = useUI((s) => s.setDoc);
  const outline = useUI((s) => s.outline);
  const wide = useUI((s) => s.wideDoc);
  const [editor, setEditor] = useState<Editor | null>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const [note, setNote] = useState<repo.Note | null>(initial);
  const [title, setTitle] = useState(initial?.title ?? "");
  const [words, setWords] = useState(() => countWords(initial?.plain ?? ""));
  const [tags, setTags] = useState<string[]>(initial?.tags ? initial.tags.split(" ") : []);
  const folders = useAsync(repo.listFolders, [], EMPTY_TREE);
  const editorRef = useRef<Editor | null>(null);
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
  const [sharing, setSharing] = useState(false);

  // A note abandoned with no title and no text is not worth keeping. The
  // discard waits a tick: React's StrictMode unmounts and remounts every
  // component once in development, and that remount cancels it, so a note
  // isn't thrown away the moment it is created.
  const discardTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => {
    clearTimeout(discardTimer.current);
    return () => {
      discardTimer.current = setTimeout(() => {
        const l = live.current;
        if (!l.loaded || l.title.trim() || l.text.trim() || l.media) return;
        void repo.discardIfEmpty(id).then((gone) => {
          if (!gone) return;
          const ui = useUI.getState();
          ui.closeTabsFor((t) => t.kind === "note" && t.id === id);
          ui.bump();
        });
      }, 0);
    };
  }, [id]);

  const content = useSaver<EditorChange>(async (c) => {
    await repo.saveNoteContent(id, { content: c.json, plain: c.text, tags: c.tags, openTasks: c.openTasks });
    bump();
  });
  const titleSaver = useSaver<string>(async (t) => {
    await repo.setNoteTitle(id, t);
    bump();
  });

  const saving = content.status === "pending" || titleSaver.status === "pending";
  useEffect(() => {
    if (primary) setDoc({ words, saving });
  }, [primary, words, saving, setDoc]);

  if (note === null || note.deleted_at) return <Gone id={id} />;

  const folder = note.folder_id ? folders.byId.get(note.folder_id) : undefined;
  const reload = async () => {
    setNote((await repo.getNote(id)) ?? null);
    bump();
  };

  return (
    <div className="pane-doc">
      <div className="doc-actions">
        <button className="icon-btn sm" title={wide ? "窄版" : "宽版"} onClick={() => useUI.getState().toggleWideDoc()}>
          {wide ? <FoldHorizontal size={14} /> : <UnfoldHorizontal size={14} />}
        </button>
        <button
          className={"icon-btn sm" + (outline ? " on" : "")}
          title={outline ? "隐藏目录" : "显示目录"}
          onClick={() => useUI.getState().toggleOutline()}
        >
          <TableOfContents size={14} />
        </button>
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
          <button className="icon-btn sm on" title="已公开为网页（点击管理）" onClick={() => setSharing(true)}>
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
                onClick: () => setSharing(true),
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
                ? [
                    {
                      label: "在右侧打开",
                      icon: Columns2,
                      onClick: () => useUI.getState().openSplit({ kind: "note", id }),
                    },
                  ]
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
          <button className="icon-btn sm" title="关闭分屏  ⌥⌘\\" onClick={() => useUI.getState().openSplit(null)}>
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
              autoFocus={primary && !note.title && !note.plain}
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
      {sharing && <ShareDialog noteId={id} onClose={() => setSharing(false)} />}
    </div>
  );
}

/** Images, videos, files, HTML, spreadsheets: a note holding one is not empty. */
const hasBlocks = (json: string) => /"type":"(image|video|htmlBlock|sheet|pdf|attachment)"/.test(json);

/** Counts CJK characters individually and other words by whitespace. */
export function countWords(text: string): number {
  const cjk = text.match(/[㐀-鿿豈-﫿]/g)?.length ?? 0;
  const latin = text.replace(/[㐀-鿿豈-﫿]/g, " ").match(/[A-Za-z0-9_'-]+/g)?.length ?? 0;
  return cjk + latin;
}

/** The open note vanished (deleted elsewhere, or by sync): close its tabs. */
function Gone({ id }: { id: string }) {
  useEffect(() => useUI.getState().closeTabsFor((t) => t.kind === "note" && t.id === id), [id]);
  return <div className="pane-doc" />;
}
