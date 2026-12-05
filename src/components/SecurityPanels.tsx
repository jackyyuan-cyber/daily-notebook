// Security UI inside the sync dialog: the move to end-to-end encryption, the
// change of its password, the security check, and the reminders to delete a
// copy left behind by either.
import { useEffect, useState } from "react";
import { AlertTriangle, ArrowLeft, Check, CircleAlert, Info, LoaderCircle, ShieldCheck, XCircle } from "lucide-react";
import { Cloud, type CheckItem } from "../mygo";
import {
  changePassphrase,
  enableEncryption,
  purgeOldLocation,
  purgePlaintext,
  useSync,
  verifyEncryption,
  type EncryptionCheck,
} from "../sync/service";
import { syncCounts } from "../db/repo";

// ---------- Encryption wizard ----------

type Step = "form" | "migrating" | "verifying" | "verified" | "failed" | "purging" | "done";

export function EncryptWizard({ onBack }: { onBack: () => void }) {
  const settings = useSync((s) => s.settings);
  const pushed = useSync((s) => s.pushed);
  const [step, setStep] = useState<Step>(settings?.plainLeft ? "verifying" : "form");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [understood, setUnderstood] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [total, setTotal] = useState(0);
  const [check, setCheck] = useState<EncryptionCheck | null>(null);
  const [purged, setPurged] = useState(0);

  const verify = async () => {
    setStep("verifying");
    setError(null);
    try {
      const c = await verifyEncryption();
      setCheck(c);
      setStep(c.ok ? "verified" : "failed");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setStep("failed");
    }
  };

  // Resuming after the switch (dialog reopened): go straight to verification.
  useEffect(() => {
    if (step === "verifying" && !check) void verify();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const start = async () => {
    setError(null);
    setTotal((await syncCounts()).records);
    setStep("migrating");
    try {
      await enableEncryption(pw);
      await verify();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setStep(useSync.getState().settings?.encrypted ? "failed" : "form");
    }
  };

  const purge = async () => {
    if (!confirm(`删除旧位置「${settings?.plainPrefix || "根目录"}」里的全部明文数据？此操作不可撤销。`)) return;
    setStep("purging");
    try {
      setPurged(await purgePlaintext());
      setStep("done");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setStep("verified");
    }
  };

  const valid = pw.length >= 8 && pw === pw2 && understood;
  const plainName = settings?.prefix ? settings.prefix.replace(/\/$/, "") : "根目录";

  return (
    <div className="modal-body">
      <button className="btn ghost sm back-link" onClick={onBack}>
        <ArrowLeft size={14} /> 返回
      </button>
      <ol className="steps">
        <li className={step === "form" ? "on" : "done"}>设置密码</li>
        <li className={step === "migrating" ? "on" : ["form"].includes(step) ? "" : "done"}>加密上传</li>
        <li className={step === "verifying" ? "on" : ["verified", "purging", "done"].includes(step) ? "done" : ""}>
          校验
        </li>
        <li className={step === "purging" ? "on" : step === "done" ? "done" : ""}>删除明文</li>
      </ol>

      {step === "form" && (
        <form
          className="form-stack"
          onSubmit={(e) => {
            e.preventDefault();
            if (valid) void start();
          }}
        >
          <p className="hint">
            所有数据在本机加密后上传到新位置「{plainName}-enc」。原位置「{plainName}」先保留，校验通过后由你确认删除
          </p>
          <div>
            <label className="label">加密密码（至少 8 位）</label>
            <input className="field" type="password" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />
          </div>
          <div>
            <label className="label">再输入一次</label>
            <input className="field" type="password" value={pw2} onChange={(e) => setPw2(e.target.value)} />
            {pw2 && pw !== pw2 && (
              <p className="hint error">
                两次输入不一致
              </p>
            )}
          </div>
          <label className="check-line">
            <input type="checkbox" checked={understood} onChange={(e) => setUnderstood(e.target.checked)} />
            我知道：忘记这个密码，云端数据将无法恢复（本机数据不受影响）
          </label>
          {error && <div className="form-error">{error}</div>}
          <div className="modal-actions">
            <button type="submit" className="btn primary" disabled={!valid}>
              开始加密
            </button>
          </div>
        </form>
      )}

      {step === "migrating" && (
        <div className="wizard-state">
          <LoaderCircle size={20} className="spin" />
          <div>
            <b>正在加密并上传</b>
            <span>
              已上传 {pushed}
              {total ? ` / 约 ${total}` : ""} 条，请保持应用打开
            </span>
            {total > 0 && (
              <span className="video-progress">
                <i style={{ width: `${Math.min(100, (pushed / total) * 100)}%` }} />
              </span>
            )}
          </div>
        </div>
      )}

      {step === "verifying" && (
        <div className="wizard-state">
          <LoaderCircle size={20} className="spin" />
          <div>
            <b>正在校验新位置</b>
            <span>核对数量，并抽样确认全部是密文且能解开</span>
          </div>
        </div>
      )}

      {check && ["verified", "failed", "purging", "done"].includes(step) && (
        <div className="sync-card">
          <div className="sync-card-row">
            <span className="k">记录</span>
            <span className="v">
              云端 {check.remote.records} / 本机 {check.local.records}
            </span>
          </div>
          <div className="sync-card-row">
            <span className="k">文件</span>
            <span className="v">
              云端 {check.remote.files} / 本机 {check.local.files}
            </span>
          </div>
          <div className="sync-card-row">
            <span className="k">抽样</span>
            <span className="v">
              {check.remote.sampled} 个对象{check.problems.length ? "" : "：全部是密文，且能正确解密"}
            </span>
          </div>
        </div>
      )}

      {step === "failed" && (
        <div className="form-error">
          {error ?? "校验没有通过："}
          {check?.problems.map((p) => (
            <div key={p}>· {p}</div>
          ))}
          <div className="form-error-note">明文位置没有删除，可以稍后重新校验</div>
        </div>
      )}

      {step === "verified" && (
        <>
          <div className="notice ok">
            <ShieldCheck size={14} />
            <span>校验通过。旧位置「{settings?.plainPrefix || "根目录"}」还有明文副本</span>
          </div>
          {error && <div className="form-error">{error}</div>}
          <div className="modal-actions">
            <button className="btn" onClick={() => void verify()}>
              重新校验
            </button>
            <button className="btn primary danger-fill" onClick={() => void purge()}>
              删除明文副本
            </button>
          </div>
        </>
      )}
      {step === "failed" && (
        <div className="modal-actions">
          <button className="btn primary" onClick={() => void verify()}>
            重新校验
          </button>
        </div>
      )}

      {step === "purging" && (
        <div className="wizard-state">
          <LoaderCircle size={20} className="spin" />
          <div>
            <b>正在删除明文副本</b>
            <span>只删除本应用写入的数据（sync.json、data/、files/）</span>
          </div>
        </div>
      )}

      {step === "done" && (
        <div className="notice ok">
          <Check size={14} />
          <span>已删除 {purged} 个明文对象，云端现在只有密文</span>
        </div>
      )}
    </div>
  );
}

// ---------- Changing the encryption password ----------

type RekeyStep = "form" | "migrating" | "verifying" | "verified" | "failed" | "purging" | "done";

const where = (p?: string) => (p ? p.replace(/\/$/, "") : "根目录");

export function RekeyWizard({ onBack }: { onBack: () => void }) {
  const settings = useSync((s) => s.settings);
  const pushed = useSync((s) => s.pushed);
  const [step, setStep] = useState<RekeyStep>(settings?.oldLeft ? "verifying" : "form");
  const [current, setCurrent] = useState("");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [understood, setUnderstood] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [total, setTotal] = useState(0);
  const [check, setCheck] = useState<EncryptionCheck | null>(null);
  const [purged, setPurged] = useState(0);
  const [oldPlace, setOldPlace] = useState(settings?.oldPrefix);

  const verify = async () => {
    setStep("verifying");
    setError(null);
    try {
      const c = await verifyEncryption();
      setCheck(c);
      setStep(c.ok ? "verified" : "failed");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setStep("failed");
    }
  };

  // Resuming after the switch (dialog reopened): go straight to verification.
  useEffect(() => {
    if (step === "verifying" && !check) void verify();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const start = async () => {
    setError(null);
    setTotal((await syncCounts()).records);
    setStep("migrating");
    try {
      await changePassphrase(current, pw);
      setOldPlace(useSync.getState().settings?.oldPrefix);
      await verify();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      // Before the switch nothing changed: back to the form. After it, the
      // upload continues with the next sync and can be verified again.
      setStep(useSync.getState().settings?.oldLeft ? "failed" : "form");
    }
  };

  const purge = async () => {
    if (!confirm(`删除旧位置「${where(oldPlace)}」里用旧密码加密的数据？此操作不可撤销。`)) return;
    setStep("purging");
    try {
      setPurged(await purgeOldLocation());
      setStep("done");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setStep("verified");
    }
  };

  const valid = current.length > 0 && pw.length >= 8 && pw === pw2 && pw !== current && understood;

  return (
    <div className="modal-body">
      <button className="btn ghost sm back-link" onClick={onBack}>
        <ArrowLeft size={14} /> 返回
      </button>
      <ol className="steps">
        <li className={step === "form" ? "on" : "done"}>新密码</li>
        <li className={step === "migrating" ? "on" : step === "form" ? "" : "done"}>重新加密上传</li>
        <li className={step === "verifying" ? "on" : ["verified", "purging", "done"].includes(step) ? "done" : ""}>
          校验
        </li>
        <li className={step === "purging" ? "on" : step === "done" ? "done" : ""}>删除旧数据</li>
      </ol>

      {step === "form" && (
        <form
          className="form-stack"
          onSubmit={(e) => {
            e.preventDefault();
            if (valid) void start();
          }}
        >
          <p className="hint">
            所有数据用新密码重新加密后上传到新位置。当前位置「{where(settings?.prefix)}」先保留，校验通过后由你确认删除。已被下载过的旧密文仍能用旧密码解开
          </p>
          <div>
            <label className="label">当前加密密码</label>
            <input className="field" type="password" autoFocus value={current} onChange={(e) => setCurrent(e.target.value)} />
          </div>
          <div>
            <label className="label">新密码（至少 8 位）</label>
            <input className="field" type="password" value={pw} onChange={(e) => setPw(e.target.value)} />
          </div>
          <div>
            <label className="label">再输入一次新密码</label>
            <input className="field" type="password" value={pw2} onChange={(e) => setPw2(e.target.value)} />
            {pw2 && pw !== pw2 && (
              <p className="hint error">
                两次输入不一致
              </p>
            )}
            {pw && pw === current && (
              <p className="hint error">
                新密码和当前密码相同
              </p>
            )}
          </div>
          <label className="check-line">
            <input type="checkbox" checked={understood} onChange={(e) => setUnderstood(e.target.checked)} />
            我知道：其他设备要输入新密码才能继续同步；忘记新密码，云端数据将无法恢复（本机数据不受影响）
          </label>
          {error && <div className="form-error">{error}</div>}
          <div className="modal-actions">
            <button type="submit" className="btn primary" disabled={!valid}>
              修改密码
            </button>
          </div>
        </form>
      )}

      {step === "migrating" && (
        <div className="wizard-state">
          <LoaderCircle size={20} className="spin" />
          <div>
            <b>正在用新密码加密并上传</b>
            <span>
              已上传 {pushed}
              {total ? ` / 约 ${total}` : ""} 条，请保持应用打开
            </span>
            {total > 0 && (
              <span className="video-progress">
                <i style={{ width: `${Math.min(100, (pushed / total) * 100)}%` }} />
              </span>
            )}
          </div>
        </div>
      )}

      {step === "verifying" && (
        <div className="wizard-state">
          <LoaderCircle size={20} className="spin" />
          <div>
            <b>正在校验新位置</b>
            <span>核对数量，并抽样确认全部是密文且能用新密码解开</span>
          </div>
        </div>
      )}

      {check && ["verified", "failed", "purging", "done"].includes(step) && (
        <div className="sync-card">
          <div className="sync-card-row">
            <span className="k">新位置</span>
            <span className="v">{where(settings?.prefix)}</span>
          </div>
          <div className="sync-card-row">
            <span className="k">记录</span>
            <span className="v">
              云端 {check.remote.records} / 本机 {check.local.records}
            </span>
          </div>
          <div className="sync-card-row">
            <span className="k">文件</span>
            <span className="v">
              云端 {check.remote.files} / 本机 {check.local.files}
            </span>
          </div>
          <div className="sync-card-row">
            <span className="k">抽样</span>
            <span className="v">
              {check.remote.sampled} 个对象{check.problems.length ? "" : "：全部是密文，且能用新密码解开"}
            </span>
          </div>
        </div>
      )}

      {step === "failed" && (
        <>
          <div className="form-error">
            {error ?? "校验没有通过："}
            {check?.problems.map((p) => (
              <div key={p}>· {p}</div>
            ))}
            <div className="form-error-note">新密码已经生效，旧位置没有删除，可以稍后重新校验</div>
          </div>
          <div className="modal-actions">
            <button className="btn primary" onClick={() => void verify()}>
              重新校验
            </button>
          </div>
        </>
      )}

      {step === "verified" && (
        <>
          <div className="notice ok">
            <ShieldCheck size={14} />
            <span>校验通过。旧位置「{where(oldPlace)}」还有用旧密码加密的数据</span>
          </div>
          {error && <div className="form-error">{error}</div>}
          <div className="modal-actions">
            <button className="btn" onClick={() => void verify()}>
              重新校验
            </button>
            <button className="btn primary danger-fill" onClick={() => void purge()}>
              删除旧数据
            </button>
          </div>
        </>
      )}

      {step === "purging" && (
        <div className="wizard-state">
          <LoaderCircle size={20} className="spin" />
          <div>
            <b>正在删除旧数据</b>
            <span>只删除本应用写入的数据（sync.json、data/、files/），并留下指向新位置的记录</span>
          </div>
        </div>
      )}

      {step === "done" && (
        <div className="notice ok">
          <Check size={14} />
          <span>已删除 {purged} 个旧对象。其他设备下次同步时会提示输入新密码</span>
        </div>
      )}
    </div>
  );
}

// ---------- Security check ----------

const ICONS = { ok: ShieldCheck, warn: AlertTriangle, fail: XCircle, info: Info } as const;

export function SecurityCheck({ onBack, onEncrypt }: { onBack: () => void; onEncrypt: () => void }) {
  const [items, setItems] = useState<CheckItem[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const run = () => {
    setItems(null);
    setError(null);
    Cloud.securityCheck().then(setItems, (e: unknown) => setError(e instanceof Error ? e.message : String(e)));
  };
  useEffect(run, []);
  const counts = items?.reduce<Record<string, number>>((m, i) => ({ ...m, [i.status]: (m[i.status] ?? 0) + 1 }), {});

  return (
    <div className="modal-body">
      <button className="btn ghost sm back-link" onClick={onBack}>
        <ArrowLeft size={14} /> 返回
      </button>
      {!items && !error && (
        <div className="wizard-state">
          <LoaderCircle size={20} className="spin" />
          <div>
            <b>正在检查</b>
            <span>以匿名身份访问存储桶，并读取权限和本机设置，不做任何修改</span>
          </div>
        </div>
      )}
      {error && <div className="form-error">{error}</div>}
      {items && (
        <>
          <div className="check-summary">
            {counts?.fail ? (
              <span className="fail">
                <CircleAlert size={14} /> {counts.fail} 项需要立即处理
              </span>
            ) : counts?.warn ? (
              <span className="warn">
                <AlertTriangle size={14} /> {counts.warn} 项建议处理
              </span>
            ) : (
              <span className="ok">
                <ShieldCheck size={14} /> 没有发现问题
              </span>
            )}
          </div>
          <ul className="check-list">
            {items.map((i) => {
              const Icon = ICONS[i.status as keyof typeof ICONS] ?? Info;
              return (
                <li key={i.id} className={i.status}>
                  <Icon size={14} />
                  <div>
                    <b>{i.label}</b>
                    <span>{i.detail}</span>
                    {i.id === "encryption" && i.status !== "ok" && (
                      <button className="btn sm" onClick={onEncrypt}>
                        开启端到端加密…
                      </button>
                    )}
                  </div>
                </li>
              );
            })}
          </ul>
          <div className="modal-actions">
            <button className="btn" onClick={run}>
              重新检查
            </button>
          </div>
        </>
      )}
    </div>
  );
}
