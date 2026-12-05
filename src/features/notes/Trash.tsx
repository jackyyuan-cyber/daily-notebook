import { useEffect, useState } from "react";
import { RotateCcw } from "lucide-react";
import * as repo from "../../db/repo";
import { useUI } from "../../store/ui";
import { useAsync } from "../../lib/useAsync";
import { friendlyDate, relativeTime } from "../../lib/date";
import { ColHeader, Empty } from "../../components/common";
import { NoteEditor } from "../../components/editor/Editor";
import { toast } from "../../components/Toast";
import { exitRow } from "../../lib/motion";

export function TrashList() {
  const { trashId: noteId, openTrashItem: openNote, bump } = useUI();
  const notes = useAsync(() => repo.listNotes({ trash: true }), [], []);
  return (
    <section className="col list-col">
      <ColHeader>
        <span className="col-title">回收站</span>
        {!!notes.length && <span className="col-count">{notes.length}</span>}
        <div className="spacer" />
        {!!notes.length && (
          <button
            className="btn ghost danger sm"
            onClick={async () => {
              if (!confirm(`永久删除回收站中的 ${notes.length} 篇内容？此操作无法撤销。`)) return;
              await repo.emptyTrash();
              openNote(null);
              bump();
            }}
          >
            清空
          </button>
        )}
      </ColHeader>
      <div className="scroll list-pad">
        {notes.map((n) => (
          <button
            key={n.id}
            data-row-id={n.id}
            className={"list-row" + (n.id === noteId ? " active" : "")}
            onClick={() => openNote(n.id)}
          >
            <div className={"row-title" + (n.title || n.journal_date ? "" : " untitled")}>
              {n.kind === "journal" ? `日记 · ${friendlyDate(n.journal_date!)}` : n.title || "无标题"}
            </div>
            {n.snippet && <div className="row-snippet">{n.snippet}</div>}
            <div className="row-meta">删除于 {relativeTime(n.updated_at)}</div>
          </button>
        ))}
        {!notes.length && <Empty title="回收站是空的" />}
      </div>
    </section>
  );
}

export function TrashDetail() {
  const { trashId: noteId, openTrashItem: openNote, bump } = useUI();
  const [note, setNote] = useState<repo.Note | undefined>();
  useEffect(() => {
    if (noteId) void repo.getNote(noteId).then(setNote);
    else setNote(undefined);
  }, [noteId]);

  if (!note || !note.deleted_at) {
    return (
      <main className="col main-col">
        <ColHeader>
          <div className="spacer" />
        </ColHeader>
        <Empty title="未选择" />
      </main>
    );
  }
  return (
    <main className="col main-col">
      <ColHeader>
        <span className="col-subtitle">只读</span>
        <div className="spacer" />
        <button
          className="btn sm"
          onClick={async () => {
            await exitRow(note.id);
            await repo.restoreNote(note.id);
            openNote(null);
            bump();
            toast(note.kind === "journal" ? "日记已恢复" : "笔记已恢复");
          }}
        >
          <RotateCcw size={13} /> 恢复
        </button>
        <button
          className="btn ghost danger sm"
          onClick={async () => {
            if (!confirm("永久删除这篇内容？此操作无法撤销。")) return;
            await exitRow(note.id);
            await repo.purgeNote(note.id);
            openNote(null);
            bump();
          }}
        >
          永久删除
        </button>
      </ColHeader>
      <div className="scroll">
        <div className="doc">
          <div className="doc-title" style={{ marginBottom: 24 }}>
            {note.kind === "journal" ? friendlyDate(note.journal_date!) : note.title || "无标题"}
          </div>
          <NoteEditor key={note.id} content={note.content} editable={false} />
        </div>
      </div>
    </main>
  );
}
