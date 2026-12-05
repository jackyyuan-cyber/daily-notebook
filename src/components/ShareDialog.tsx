// 分享 for one note or journal day: public / private, the link, updating
// the page, and a fresh link that retires the old one.
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { AlertTriangle, Copy, ExternalLink, Globe, Lock, RefreshCw, X } from "lucide-react";
import * as repo from "../db/repo";
import { relativeTime } from "../lib/date";
import { copyText } from "../lib/clipboard";
import { useUI } from "../store/ui";
import {
  loadShareSettings,
  publishNote,
  shareAvailable,
  rotateLink,
  setAutoUpdate,
  shareUrl,
  unpublishNote,
  useShare,
} from "../share/service";
import { toast } from "./Toast";
import { SettingRow, Switch } from "./common";

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function ShareDialog({ noteId, onClose }: { noteId: string; onClose: () => void }) {
  const settings = useShare((s) => s.settings);
  const busy = useShare((s) => !!s.busy[noteId]);
  const rev = useUI((s) => s.rev);
  const [share, setShare] = useState<repo.Share | null | undefined>(undefined);
  const [note, setNote] = useState<repo.Note | undefined>();
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!settings) void loadShareSettings();
  }, [settings]);
  useEffect(() => {
    let live = true;
    void Promise.all([repo.getShare(noteId), repo.getNote(noteId)]).then(([s, n]) => {
      if (!live) return;
      setShare(s ?? null);
      setNote(n);
    });
    return () => {
      live = false;
    };
  }, [noteId, rev, busy]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const run = async (fn: () => Promise<unknown>) => {
    setError(null);
    try {
      await fn();
    } catch (e) {
      setError(message(e));
    }
  };

  const isPublic = !!share?.public;
  const url = share?.slug ? shareUrl(share.slug) : null;
  const stale = isPublic && note && share?.published_at != null && note.updated_at > share.published_at;

  const goPublic = () =>
    run(async () => {
      const link = await publishNote(noteId);
      await copyText(link);
      toast("已公开，链接已复制");
    });
  const goPrivate = () =>
    run(async () => {
      await unpublishNote(noteId);
      toast("已设为私有，链接已失效");
    });

  let body;
  if (!shareAvailable()) {
    body = (
      <div className="modal-body">
        <p className="hint">分享仅在桌面应用中可用</p>
      </div>
    );
  } else if (!settings) {
    body = <div className="modal-body" />;
  } else if (!settings.connected) {
    body = (
      <div className="modal-body">
        <p className="hint">分享会把笔记生成网页上传到你自己的服务器，拿到链接的人都能打开。先连接分享服务器</p>
        <div className="modal-actions">
          <button className="btn" onClick={onClose}>
            取消
          </button>
          <button
            className="btn primary"
            onClick={() => {
              onClose();
              useUI.getState().openSettings("share");
            }}
          >
            连接分享服务器…
          </button>
        </div>
      </div>
    );
  } else {
    body = (
      <div className="modal-body">
        <SettingRow
          label="谁可以查看"
          hint={isPublic ? "拿到链接的人都能打开" : share?.slug ? "已从服务器删除" : undefined}
        >
          <div className="seg" role="radiogroup" aria-label="谁可以查看">
            <button
              role="radio"
              aria-checked={!isPublic}
              className={!isPublic ? "on" : ""}
              disabled={busy || share === undefined}
              onClick={() => isPublic && void goPrivate()}
            >
              <Lock size={12} /> 私有
            </button>
            <button
              role="radio"
              aria-checked={isPublic}
              className={isPublic ? "on" : ""}
              disabled={busy || share === undefined}
              onClick={() => !isPublic && void goPublic()}
            >
              <Globe size={12} /> 公开
            </button>
          </div>
        </SettingRow>

        {busy && (
          <p className="hint share-busy">
            <RefreshCw size={12} className="spin" /> 正在处理…
          </p>
        )}

        {isPublic && url && (
          <>
            <div className="share-link">
              <input className="field mono" readOnly value={url} onFocus={(e) => e.currentTarget.select()} />
              <button
                className="btn square"
                title="复制链接"
                onClick={async () => {
                  await copyText(url);
                  toast("链接已复制");
                }}
              >
                <Copy size={14} />
              </button>
              <button className="btn square" title="在浏览器打开" onClick={() => window.open(url, "_blank", "noopener")}>
                <ExternalLink size={14} />
              </button>
            </div>
            <div className="share-status">
              <span>
                {share?.published_at ? `${relativeTime(share.published_at)} 发布` : "已发布"}
                {stale && "，之后笔记有改动"}
              </span>
              <button className="link-btn" disabled={busy} onClick={() => void run(() => publishNote(noteId))}>
                更新网页
              </button>
            </div>
            <SettingRow label="编辑后自动更新网页" hint="停止编辑约半分钟后上传">
              <Switch
                label="编辑后自动更新网页"
                checked={!!share?.auto}
                disabled={busy}
                onChange={(v) => void run(() => setAutoUpdate(noteId, v))}
              />
            </SettingRow>
          </>
        )}

        {error && <div className="form-error">{error}</div>}

        <div className="notice warn">
          <AlertTriangle size={14} />
          <span>公开的内容以明文存放在你的服务器上，不受同步加密保护。设为私有会立即删除，但看过的人可能已保存副本</span>
        </div>

        <div className="modal-actions">
          {share?.slug && (
            <button
              className="btn ghost aside"
              disabled={busy}
              title="旧链接永久失效，换成一个新链接"
              onClick={() =>
                void run(async () => {
                  if (!confirm("换一个新链接？旧链接将永久失效，发给别人的旧链接都打不开了。")) return;
                  const link = await rotateLink(noteId);
                  if (link) {
                    await copyText(link);
                    toast("已换成新链接，并已复制");
                  } else toast("已换成新链接，公开后生效");
                })
              }
            >
              更换链接
            </button>
          )}
          <button className="btn primary" onClick={onClose}>
            完成
          </button>
        </div>
      </div>
    );
  }

  return createPortal(
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal share-dialog" role="dialog" aria-label="分享">
        <div className="modal-head">
          <h2>分享到网页</h2>
          <button className="icon-btn" onClick={onClose} title="关闭  esc">
            <X size={16} />
          </button>
        </div>
        {body}
      </div>
    </div>,
    document.body,
  );
}
