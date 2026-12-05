import { useEffect, useRef, useState } from "react";
import { useUI, type Tab } from "../store/ui";
import { TabBar } from "../components/TabBar";
import { DocState, DocViewButtons, MailPathBar } from "../components/MacBars";
import { Empty } from "../components/common";
import { NoteDetail } from "./notes/Notes";
import { JournalDetail } from "./journal/Journal";

const SPLIT_KEY = "dn-split-ratio";

function TabView({ t, primary }: { t: Tab; primary: boolean }) {
  return t.kind === "note" ? (
    <NoteDetail id={t.id} primary={primary} />
  ) : (
    <JournalDetail date={t.date} primary={primary} />
  );
}

/**
 * The editor area for notes and journal: the tab strip, the active document,
 * and optionally a second one to its right with a draggable divider.
 */
export function DocArea() {
  const { tabs, tab, split, section, setDoc, focus, setFocus, layout } = useUI();
  const active = tabs[tab];
  // A tab of the other kind stays in the strip but this section shows its own.
  const shown = active && (active.kind === "note") === (section === "notes") ? active : undefined;
  const [ratio, setRatio] = useState(() => Number(localStorage.getItem(SPLIT_KEY)) || 0.5);
  const panes = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!shown) setDoc(null);
  }, [shown, setDoc]);

  // Focus mode hides every way out; with nothing left to write in, leave it.
  useEffect(() => {
    if (focus && !shown) setFocus(false);
  }, [focus, shown, setFocus]);

  const startDrag = (e: React.PointerEvent) => {
    const box = panes.current?.getBoundingClientRect();
    if (!box) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    const move = (ev: PointerEvent) => {
      const r = Math.min(0.75, Math.max(0.25, (ev.clientX - box.left) / box.width));
      setRatio(r);
    };
    const up = (ev: PointerEvent) => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      const r = Math.min(0.75, Math.max(0.25, (ev.clientX - box.left) / box.width));
      localStorage.setItem(SPLIT_KEY, String(r));
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  return (
    <main className="col main-col">
      {layout === "mac" ? (
        // 备忘录: one toolbar with the tabs, then what the console's title bar
        // and status bar hold for the document.
        <div className="mac-docbar">
          <TabBar />
          <div className="mac-doc-actions">
            <DocState />
            <DocViewButtons />
          </div>
        </div>
      ) : layout === "glass" ? (
        // 液态玻璃: the tabs and the buttons in capsules over the page.
        <div className="glass-docbar">
          <div className="capsule capsule-tabs">
            <TabBar />
          </div>
          <div className="spacer" />
          <DocState />
          <div className="capsule">
            <DocViewButtons />
          </div>
        </div>
      ) : (
        // The console, and 邮件 whose toolbar sits above the tabs.
        <TabBar />
      )}
      <div className="panes" ref={panes}>
        <div className="pane" style={split ? { flexBasis: `${ratio * 100}%` } : undefined}>
          {shown ? (
            <TabView t={shown} primary />
          ) : (
            <Empty title={section === "journal" ? "没有打开的日记" : "没有打开的笔记"} />
          )}
        </div>
        {split && (
          <>
            <div
              className="pane-divider"
              role="separator"
              title="拖动调整宽度，双击复原"
              onPointerDown={startDrag}
              onDoubleClick={() => {
                setRatio(0.5);
                localStorage.setItem(SPLIT_KEY, "0.5");
              }}
            />
            <div className="pane split" style={{ flexBasis: `${(1 - ratio) * 100}%` }}>
              <TabView t={split} primary={false} />
            </div>
          </>
        )}
      </div>
      {layout === "mail" && <MailPathBar shown={shown} />}
    </main>
  );
}
