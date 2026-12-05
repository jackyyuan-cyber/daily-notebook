import { useEffect, useState } from "react";
import { AlertCircle, ArrowUpCircle, Cloud, CloudOff, RefreshCw } from "lucide-react";
import { useUI } from "../store/ui";
import { useSync } from "../sync/service";
import { relativeTime } from "../lib/date";
import { useUpdates } from "../lib/updates";

/** The 24px strip along the bottom: state only (sync, the document's count and save, updates). */
export function StatusBar() {
  const section = useUI((s) => s.section);
  const doc = useUI((s) => s.doc);
  const showDoc = (section === "notes" || section === "journal") && doc;
  return (
    <footer className="statusbar">
      <SyncStatus />
      {showDoc && (
        <span className="sb-item">
          {doc.words} 字 · {doc.saving ? "保存中…" : "已保存"}
        </span>
      )}
      <div className="spacer" />
      <UpdateBadge />
    </footer>
  );
}

export function SyncStatus() {
  const { status, lastSyncAt, progress, error, settings } = useSync();
  // Re-render each minute so "x 分钟前" stays current.
  const [, tick] = useState(0);
  useEffect(() => {
    const t = setInterval(() => tick((n) => n + 1), 60_000);
    return () => clearInterval(t);
  }, []);

  let Icon = CloudOff;
  let text = "未开启同步";
  let title = "同步设置  ·  立即同步  ⌥⌘S";
  if (status === "unavailable") {
    text = "浏览器预览";
    title = "数据只存在这个浏览器的 localStorage 里";
  }
  if (status === "off" && settings?.needsKey) {
    Icon = AlertCircle;
    text = settings.moved ? "同步需要新的加密密码" : "同步需要重新输入密钥";
  }
  if (status === "idle") {
    Icon = Cloud;
    text = lastSyncAt ? `已同步 · ${relativeTime(lastSyncAt)}` : "已开启同步";
  }
  if (status === "syncing") {
    Icon = RefreshCw;
    text = progress?.total ? `同步中 ${progress.done}/${progress.total}` : "同步中…";
  }
  if (status === "error") {
    Icon = AlertCircle;
    text = "同步失败";
  }
  return (
    <button
      className={"sb-item sb-btn" + (status === "error" ? " error" : "")}
      title={status === "error" ? (error ?? "") : title}
      onClick={() => useUI.getState().openSettings("sync")}
    >
      <Icon size={12} className={status === "syncing" ? "spin" : ""} />
      <span className="sb-text">{text}</span>
    </button>
  );
}

/** Shown only when a newer version is waiting: found, downloading or ready. */
export function UpdateBadge() {
  const s = useUpdates((u) => u.state);
  if (!s || !s.version || !["available", "downloading", "ready"].includes(s.status)) return null;
  const text =
    s.status === "ready"
      ? `重启以更新到 ${s.version}`
      : s.status === "downloading"
        ? `下载更新 ${s.total ? Math.floor((s.downloaded / s.total) * 100) : 0}%`
        : `新版本 ${s.version}`;
  return (
    <button className="sb-item sb-btn sb-update" title="版本与更新" onClick={() => useUI.getState().openSettings("update")}>
      <ArrowUpCircle size={12} />
      {text}
    </button>
  );
}
