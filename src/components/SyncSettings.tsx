import { useState } from "react";
import { useEnv } from "../lib/env";
import { Lock, LockOpen, RefreshCw, AlertTriangle, ShieldCheck, KeyRound } from "lucide-react";
import { connect, disconnect, syncNow, useSync } from "../sync/service";
import { relativeTime } from "../lib/date";
import { EncryptWizard, RekeyWizard, SecurityCheck } from "./SecurityPanels";

const REGIONS = [
  ["ap-beijing", "北京"],
  ["ap-shanghai", "上海"],
  ["ap-guangzhou", "广州"],
  ["ap-chengdu", "成都"],
  ["ap-chongqing", "重庆"],
  ["ap-nanjing", "南京"],
  ["ap-hongkong", "中国香港"],
  ["ap-singapore", "新加坡"],
  ["ap-tokyo", "东京"],
  ["na-siliconvalley", "硅谷"],
] as const;

/** The 同步 page of the settings: connect a storage, then its status. */
export function SyncPane() {
  const sync = useSync();
  const connected = !!sync.settings?.provider;
  const [editing, setEditing] = useState(!connected);
  const [view, setView] = useState<"main" | "encrypt" | "rekey" | "check">("main");

  if (sync.status === "unavailable") {
    return (
      <div className="modal-body">
        <p className="hint">同步仅在桌面应用中可用</p>
      </div>
    );
  }
  if (connected && !editing && view === "encrypt") return <EncryptWizard onBack={() => setView("main")} />;
  if (connected && !editing && view === "rekey") return <RekeyWizard onBack={() => setView("main")} />;
  if (connected && !editing && view === "check") {
    return <SecurityCheck onBack={() => setView("main")} onEncrypt={() => setView("encrypt")} />;
  }
  if (connected && !editing) {
    return (
      <Status
        onEdit={() => setEditing(true)}
        onEncrypt={() => setView("encrypt")}
        onRekey={() => setView("rekey")}
        onCheck={() => setView("check")}
      />
    );
  }
  return <SetupForm onCancel={connected ? () => setEditing(false) : undefined} onDone={() => setEditing(false)} />;
}

function Status({
  onEdit,
  onEncrypt,
  onRekey,
  onCheck,
}: {
  onEdit: () => void;
  onEncrypt: () => void;
  onRekey: () => void;
  onCheck: () => void;
}) {
  const { settings: s, status, lastSyncAt, lastResult, error, progress } = useSync();
  if (!s) return null;
  const r = lastResult;
  return (
    <div className="modal-body">
      <div className="sync-card">
        <div className="sync-card-row">
          <span className="k">存储</span>
          <span className="v">
            腾讯云 COS · {s.bucket}（{s.region}）{s.prefix ? ` / ${s.prefix}` : ""}
          </span>
        </div>
        <div className="sync-card-row">
          <span className="k">加密</span>
          <span className="v with-icon">
            {s.encrypted ? <Lock size={13} /> : <LockOpen size={13} />}
            {s.encrypted ? "端到端加密（AES-256-GCM）" : "未加密"}
          </span>
        </div>
        <div className="sync-card-row">
          <span className="k">上次同步</span>
          <span className="v">
            {status === "syncing"
              ? `同步中…${progress?.total ? ` ${progress.done}/${progress.total}` : ""}`
              : lastSyncAt
                ? relativeTime(lastSyncAt)
                : "尚未同步"}
          </span>
        </div>
        {r && status !== "syncing" && (
          <div className="sync-card-row">
            <span className="k">结果</span>
            <span className="v">
              上传 {r.pushed} · 下载 {r.pulled}
              {r.deleted ? ` · 删除 ${r.deleted}` : ""}
              {r.conflicts ? ` · 冲突 ${r.conflicts}（已保留副本）` : ""}
            </span>
          </div>
        )}
      </div>
      {status === "error" && error && <div className="form-error">{error}</div>}
      {s.plainLeft && (
        <div className="notice warn">
          <AlertTriangle size={14} />
          <span>
            旧位置「{s.plainPrefix || "根目录"}」还有加密前的明文数据
            <button className="link-btn" onClick={onEncrypt}>
              校验并删除…
            </button>
          </span>
        </div>
      )}
      {s.oldLeft && (
        <div className="notice warn">
          <AlertTriangle size={14} />
          <span>
            旧位置「{s.oldPrefix?.replace(/\/$/, "") || "根目录"}」还有用旧密码加密的数据
            <button className="link-btn" onClick={onRekey}>
              校验并删除…
            </button>
          </span>
        </div>
      )}
      <div className="security-row">
        <button className="btn" onClick={onCheck}>
          <ShieldCheck size={14} /> 安全检查
        </button>
        {!s.encrypted && (
          <button className="btn" onClick={onEncrypt}>
            <Lock size={14} /> 开启端到端加密…
          </button>
        )}
        {s.encrypted && !s.plainLeft && !s.oldLeft && (
          <button className="btn" onClick={onRekey}>
            <KeyRound size={14} /> 修改加密密码…
          </button>
        )}
      </div>
      <p className="hint">编辑后约 15 秒、每 5 分钟和切回窗口时自动同步</p>
      <div className="modal-actions">
        <button
          className="btn ghost danger aside"
          onClick={async () => {
            if (confirm("停止同步并从钥匙串删除密钥？本机和云端的数据都会保留。")) await disconnect();
          }}
        >
          断开
        </button>
        <button className="btn" onClick={onEdit}>
          修改设置
        </button>
        <button className="btn primary" disabled={status === "syncing"} onClick={() => void syncNow()}>
          <RefreshCw size={14} className={status === "syncing" ? "spin" : ""} />
          立即同步
        </button>
      </div>
    </div>
  );
}

function SetupForm({ onCancel, onDone }: { onCancel?: () => void; onDone: () => void }) {
  const saved = useSync((s) => s.settings);
  const [secretId, setSecretId] = useState(saved?.secretId ?? "");
  const [secretKey, setSecretKey] = useState("");
  const [bucket, setBucket] = useState(saved?.bucket ?? "");
  const [region, setRegion] = useState(saved?.region || "ap-shanghai");
  const env = useEnv((s) => s.env);
  // Dev and test profiles default to a location of their own (env.go refuses the release app's).
  const [prefix, setPrefix] = useState(saved?.prefix ?? (env && env.kind !== "release" ? "daily-notebook-dev" : "daily-notebook"));
  const [passphrase, setPassphrase] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // After a move the SecretKey is still in this device's Keychain.
  const hasSavedKey = saved?.provider === "cos" || !!saved?.moved;

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      await connect({ provider: "cos", secretId, secretKey, bucket, region, prefix, passphrase });
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form
      className="modal-body"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      {saved?.moved && (
        <div className="notice warn">
          <AlertTriangle size={14} />
          <span>
            加密密码已在另一台设备上修改，数据迁到了「{saved.prefix?.replace(/\/$/, "")}」。输入新密码重新连接，本机的改动会合并上传
          </span>
        </div>
      )}
      {saved?.needsKey && !saved.moved && (
        <div className="notice warn">
          <AlertTriangle size={14} />
          <span>
            这个版本的钥匙串里还没有密钥。重新输入 SecretKey{saved.encrypted ? " 和加密密码" : ""} 即可，不会重新上传或删除数据
          </span>
        </div>
      )}
      <div className="form-stack">
        <div className="form-2">
          <div>
            <label className="label">存储桶（含 APPID）</label>
            <input
              className="field"
              placeholder="notes-1250000000"
              value={bucket}
              onChange={(e) => setBucket(e.target.value)}
            />
          </div>
          <div>
            <label className="label">地域</label>
            <select className="field" value={region} onChange={(e) => setRegion(e.target.value)}>
              {REGIONS.map(([v, l]) => (
                <option key={v} value={v}>
                  {l} · {v}
                </option>
              ))}
              {!REGIONS.some(([v]) => v === region) && <option value={region}>{region}</option>}
            </select>
          </div>
        </div>
        <div>
          <label className="label">SecretId</label>
          <input
            className="field mono"
            autoComplete="off"
            spellCheck={false}
            value={secretId}
            onChange={(e) => setSecretId(e.target.value)}
          />
        </div>
        <div>
          <label className="label">SecretKey</label>
          <input
            className="field mono"
            type="password"
            autoComplete="off"
            placeholder={hasSavedKey ? "已保存，留空则不修改" : ""}
            value={secretKey}
            onChange={(e) => setSecretKey(e.target.value)}
          />
        </div>
        <div>
          <label className="label">路径前缀</label>
          <input className="field mono" value={prefix} onChange={(e) => setPrefix(e.target.value)} />
        </div>
        <p className="hint">建议用只能读写这个存储桶的子用户密钥，存储桶保持私有。SecretKey 只存在本机钥匙串</p>
        <div>
          <label className="label">
            加密密码 <span className="opt">可选</span>
          </label>
          <input
            className="field"
            type="password"
            autoComplete="new-password"
            placeholder={saved?.encrypted ? "云端已加密，输入密码" : "留空则不加密"}
            value={passphrase}
            onChange={(e) => setPassphrase(e.target.value)}
          />
          <p className="hint">
            数据在本机加密后再上传，其他设备需输入同一密码。<b>忘记密码将无法恢复云端数据</b>
          </p>
        </div>
      </div>

      {error && <div className="form-error">{error}</div>}

      <div className="modal-actions">
        {onCancel && (
          <button type="button" className="btn" onClick={onCancel}>
            取消
          </button>
        )}
        <button type="submit" className="btn primary" disabled={busy}>
          {busy && <RefreshCw size={14} className="spin" />}
          {busy ? "连接中…" : "连接并同步"}
        </button>
      </div>
    </form>
  );
}
