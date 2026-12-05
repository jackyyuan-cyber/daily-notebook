// The 分享 page of the settings: the share server, and every shared note.
import { useEffect, useState, type FormEvent } from "react";
import { isMyGo } from "mygo-runtime";
import { Copy, ExternalLink, Globe, Lock, RefreshCw } from "lucide-react";
import * as repo from "../db/repo";
import { longDate, relativeTime } from "../lib/date";
import { copyText } from "../lib/clipboard";
import { useUI } from "../store/ui";
import {
  connectShare,
  disconnectShare,
  loadShareSettings,
  shareUrl,
  unpublishNote,
  useShare,
} from "../share/service";
import { toast } from "./Toast";

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function SharePane() {
  const settings = useShare((s) => s.settings);
  const [editing, setEditing] = useState(false);

  useEffect(() => {
    void loadShareSettings();
  }, []);

  if (!isMyGo()) {
    return (
      <div className="modal-body">
        <p className="hint">分享仅在桌面应用中可用</p>
      </div>
    );
  }
  if (!settings) return <div className="modal-body" />;
  if (!settings.connected || editing) {
    return <ConnectForm initialUrl={settings.url} onCancel={settings.connected ? () => setEditing(false) : undefined} onDone={() => setEditing(false)} />;
  }

  return (
    <div className="modal-body">
      <div className="sync-card">
        <div className="sync-card-row">
          <span className="k">服务器</span>
          <span className="v mono-v">{settings.url}</span>
        </div>
        <div className="sync-card-row">
          <span className="k">令牌</span>
          <span className="v">已保存在钥匙串</span>
        </div>
      </div>
      <p className="hint">在笔记的「⋯ → 分享…」里公开为网页。公开的内容以明文存在服务器上，设为私有会从服务器删除</p>
      <ShareList />
      <div className="modal-actions">
        <button
          className="btn ghost danger aside"
          onClick={async () => {
            if (confirm("断开分享服务器并从钥匙串删除令牌？已公开的网页仍然在服务器上，重新连接后可以再设为私有。"))
              await disconnectShare();
          }}
        >
          断开
        </button>
        <button className="btn" onClick={() => setEditing(true)}>
          修改设置
        </button>
      </div>
    </div>
  );
}

function ShareList() {
  const rev = useUI((s) => s.rev);
  const busy = useShare((s) => s.busy);
  const [items, setItems] = useState<repo.ShareListItem[] | null>(null);
  useEffect(() => {
    let live = true;
    void repo.listShares().then((v) => live && setItems(v));
    return () => {
      live = false;
    };
  }, [rev, busy]);

  if (!items) return null;
  const shown = items.filter((s) => s.public || s.note_state === "live");
  return (
    <div className="share-list">
      <div className="settings-group">已分享的笔记</div>
      {!shown.length && <p className="hint">还没有分享过笔记</p>}
      {shown.map((s) => {
        const title = s.title.trim() || (s.kind === "journal" && s.journal_date ? longDate(s.journal_date) : "无标题");
        const url = shareUrl(s.slug);
        const open = () => {
          if (s.note_state !== "live") return;
          const ui = useUI.getState();
          ui.openSettings(null);
          if (s.kind === "journal" && s.journal_date) ui.openJournal(s.journal_date);
          else ui.openNote(s.id);
        };
        return (
          <div key={s.id} className="share-item">
            {s.public ? <Globe size={14} className="share-on" /> : <Lock size={14} className="share-off" />}
            <button className="share-title" onClick={open} title={s.note_state === "live" ? "打开笔记" : undefined}>
              {title}
            </button>
            <span className="share-meta">
              {busy[s.id] ? (
                <RefreshCw size={12} className="spin" />
              ) : s.public ? (
                s.note_state !== "live" ? (
                  "笔记已删除，即将撤下"
                ) : (
                  `公开${s.published_at ? ` · ${relativeTime(s.published_at)}` : ""}`
                )
              ) : (
                "私有"
              )}
            </span>
            {s.public && url ? (
              <>
                <button
                  className="icon-btn sm"
                  title="复制链接"
                  onClick={async () => {
                    await copyText(url);
                    toast("链接已复制");
                  }}
                >
                  <Copy size={13} />
                </button>
                <button className="icon-btn sm" title="在浏览器打开" onClick={() => window.open(url, "_blank", "noopener")}>
                  <ExternalLink size={13} />
                </button>
                <button
                  className="btn sm"
                  disabled={!!busy[s.id]}
                  onClick={() =>
                    void unpublishNote(s.id).then(
                      () => toast("已设为私有"),
                      (e) => toast(message(e), { tone: "error" }),
                    )
                  }
                >
                  设为私有
                </button>
              </>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}

function ConnectForm({ initialUrl, onCancel, onDone }: { initialUrl: string; onCancel?: () => void; onDone: () => void }) {
  const [url, setUrl] = useState(initialUrl);
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await connectShare(url, token);
      toast("已连接分享服务器");
      onDone();
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className="modal-body" onSubmit={submit}>
      <div className="form-stack">
        <div>
          <label className="label">服务器地址</label>
          <input
            className="field mono"
            placeholder="https://share.example.com"
            autoComplete="off"
            spellCheck={false}
            value={url}
            onChange={(e) => setUrl(e.target.value)}
          />
        </div>
        <div>
          <label className="label">上传令牌</label>
          <input
            className="field mono"
            type="password"
            autoComplete="off"
            value={token}
            onChange={(e) => setToken(e.target.value)}
          />
        </div>
        <p className="hint">
          服务端是项目里的 <code>cmd/share-server</code>，部署在你自己的服务器上。令牌只存在本机钥匙串，服务器只存哈希
        </p>
      </div>
      {error && <div className="form-error">{error}</div>}
      <div className="modal-actions">
        {onCancel && (
          <button type="button" className="btn" onClick={onCancel}>
            取消
          </button>
        )}
        <button type="submit" className="btn primary" disabled={busy || !url.trim() || !token.trim()}>
          {busy && <RefreshCw size={14} className="spin" />}
          {busy ? "连接中…" : "连接"}
        </button>
      </div>
    </form>
  );
}
