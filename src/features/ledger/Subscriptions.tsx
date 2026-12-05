// Subscriptions: memberships, software and cloud plans charged on a schedule.
// Each charge is recorded on its day as an ordinary expense (see repo's
// chargeDue), so the monthly view counts it without anyone entering it.
import { useEffect, useMemo, useRef, useState } from "react";
import { ChartColumn, Pause, Pencil, Play, Plus } from "lucide-react";
import * as repo from "../../db/repo";
import { useUI } from "../../store/ui";
import { useAsync } from "../../lib/useAsync";
import { addDays, friendlyDate, monthOf, today, weekday } from "../../lib/date";
import { parseMoney, yuan } from "../../lib/money";
import { CURRENCIES, currency, formatCur, toCny } from "../../lib/split";
import {
  chargesBetween,
  CYCLES,
  cycleLabel,
  cycleShort,
  daysFrom,
  monthlyCost,
  nextCharge,
  since,
  upcomingCharge,
  yearlyCost,
  type Cycle,
} from "../../lib/subscription";
import { ColHeader, Empty, useListKeys } from "../../components/common";
import { toast, undoToast } from "../../components/Toast";
import { DateInput } from "../../components/DateInput";
import { fullLabel } from "./categories";
import { CatPicker } from "./CatPicker";
import { BrandTile, BRANDS, PICKS, SubIcon, suggestBrands, type Brand } from "./brands";
import { FormPage, LedgerViews } from "./Trips";

const md = (d: string) => `${Number(d.slice(5, 7))}月${Number(d.slice(8))}日`;
const amountText = (v: number) => (v / 100).toFixed(2).replace(/\.?0+$/, "");
type Priced = { amount: number; cur: string; rate: number } & Cycle;
/** One charge in CNY cents. */
const cny = (s: Priced) => toCny(s.amount, s.cur, s.rate);
/** "¥25/月", or "$20/月" in its own currency. */
const perCycle = (s: Priced) => `${s.cur ? formatCur(s.amount, s.cur) : yuan(s.amount)}/${cycleShort(s)}`;

/** Charges coming up this soon get the accent color in the list. */
const SOON_DAYS = 3;

function useSubs() {
  return useAsync(() => repo.listSubscriptions(), [], null as repo.SubscriptionSummary[] | null);
}

type Live = repo.SubscriptionSummary & { next: string };

/** Running ones by next charge, then stopped ones by when they stopped. */
function arrange(subs: repo.SubscriptionSummary[], t: string) {
  const live: Live[] = subs
    .filter((s) => !s.end_date)
    .map((s) => ({ ...s, next: upcomingCharge(s.start_date, s, t, s.last_date) }))
    .sort((a, b) => a.next.localeCompare(b.next) || a.name.localeCompare(b.name));
  const stopped = subs.filter((s) => s.end_date).sort((a, b) => b.end_date!.localeCompare(a.end_date!));
  return { live, stopped };
}

// ---------- List ----------

export function SubList() {
  const subId = useUI((s) => s.subId);
  const openSub = useUI((s) => s.openSub);
  const subs = useSubs();
  const t = today();
  const { live, stopped } = useMemo(() => arrange(subs ?? [], t), [subs, t]);

  // One deleted here or by a sync gives way to the overview. Only one that was
  // listed and is gone: a just-added one is not in the list until it reloads.
  const seen = useRef(new Set<string>());
  useEffect(() => {
    if (!subs) return;
    const ids = new Set(subs.map((s) => s.id));
    if (subId && seen.current.has(subId) && !ids.has(subId)) openSub(null);
    seen.current = ids;
  }, [subs, subId, openSub]);

  useListKeys(
    [...live, ...stopped].map((s) => s.id),
    subId,
    (id) => openSub(id),
  );

  const row = (s: repo.SubscriptionSummary, next?: string) => {
    const soon = next !== undefined && next <= addDays(t, SOON_DAYS);
    return (
      <button
        key={s.id}
        data-row-id={s.id}
        className={"list-row sub-row" + (s.id === subId ? " active" : "") + (next ? "" : " stopped")}
        onClick={() => openSub(s.id)}
      >
        <SubIcon name={s.name} category={s.category} />
        <div className="sub-body">
          <div className="row-title">{s.name || "未命名订阅"}</div>
          <div className="row-meta">
            <span>{perCycle(s)}</span>
          </div>
        </div>
        <div className="sub-side">
          {next ? (
            <>
              <b className={soon ? "soon" : ""}>{daysFrom(t, next)}</b>
              <span>{md(next)}</span>
            </>
          ) : (
            <>
              <b>已停用</b>
              <span>{md(s.end_date!)}</span>
            </>
          )}
        </div>
      </button>
    );
  };

  return (
    <section className="col list-col">
      <ColHeader className="ledger-head">
        <span className="col-title">订阅</span>
        <div className="spacer" />
        <button className="btn primary add-tx" onClick={() => openSub("new")}>
          <Plus size={14} />
          <span className="add-tx-label">新订阅</span>
        </button>
      </ColHeader>
      <LedgerViews />
      <div className="scroll list-pad">
        {/* The totals live in the overview; this row brings it back. */}
        {subs && subs.length > 0 && (
          <button className={"list-row lg-overview" + (subId === null ? " active" : "")} onClick={() => openSub(null)}>
            <span className="lg-overview-ico">
              <ChartColumn size={14} />
            </span>
            <span className="row-title">概览</span>
          </button>
        )}
        {live.map((s) => row(s, s.next))}
        {stopped.length > 0 && <div className="list-section-label">已停用</div>}
        {stopped.map((s) => row(s))}
        {subs && !subs.length && <Empty title="没有订阅" />}
      </div>
    </section>
  );
}

// ---------- Page ----------

export function SubDetail() {
  const subId = useUI((s) => s.subId);
  const editing = useUI((s) => s.subEditing);
  const openSub = useUI((s) => s.openSub);
  if (subId === "new") return <SubForm onClose={(id) => openSub(id ?? null)} />;
  if (!subId) return <SubsOverview />;
  return <SubPage key={subId} id={subId} editing={editing} />;
}

/** Every subscription at once: what they cost, and what is coming up. */
function SubsOverview() {
  const openSub = useUI((s) => s.openSub);
  const subs = useSubs();
  const t = today();
  const month = monthOf(t);
  const monthTx = useAsync(() => repo.listTransactions(month), [month], []);
  const { live } = useMemo(() => arrange(subs ?? [], t), [subs, t]);

  // With none at all, the list already says so.
  if (!subs || !subs.length) return <main className="col main-col" />;

  const monthly = live.reduce((a, s) => a + monthlyCost(cny(s), s), 0);
  const yearly = live.reduce((a, s) => a + yearlyCost(cny(s), s), 0);
  const charged = monthTx.filter((x) => x.sub_id);
  const chargedSum = charged.reduce((a, x) => a + x.amount, 0);
  const horizon = addDays(t, 60);
  const upcoming = live
    .flatMap((s) => {
      const first = upcomingCharge(s.start_date, s, t, s.last_date);
      return chargesBetween(s.start_date, s, first, horizon).map((date) => ({ s, date }));
    })
    .sort((a, b) => a.date.localeCompare(b.date) || cny(b.s) - cny(a.s));
  const in30 = upcoming.filter((u) => u.date <= addDays(t, 30)).reduce((a, u) => a + cny(u.s), 0);
  const byCost = [...live].sort((a, b) => monthlyCost(cny(b), b) - monthlyCost(cny(a), a));
  const maxCost = byCost[0] ? monthlyCost(cny(byCost[0]), byCost[0]) : 1;

  return (
    <main className="col main-col">
      <ColHeader className="ledger-head">
        <span className="col-title">订阅</span>
        <span className="col-count lg-count">
          {live.length} 个在用{subs.length > live.length ? ` · ${subs.length - live.length} 个已停用` : ""}
        </span>
      </ColHeader>
      <div className="scroll lg">
        <div className="lg-sum four">
          <div>
            <div className="k">折合每月</div>
            <div className="v">{yuan(monthly)}</div>
          </div>
          <div>
            <div className="k">折合每年</div>
            <div className="v">{yuan(yearly)}</div>
          </div>
          <div>
            <div className="k">本月已扣</div>
            <div className="v">
              {yuan(chargedSum)}
              <small>{charged.length} 笔</small>
            </div>
          </div>
          <div>
            <div className="k">未来 30 天</div>
            <div className="v">{yuan(in30)}</div>
          </div>
        </div>

        <div className="lg-sec">
          <h2>即将扣款</h2>
          <span>未来 60 天</span>
        </div>
        <table className="dtab">
          <thead>
            <tr>
              <th>日期</th>
              <th>订阅</th>
              <th className="r">金额</th>
              <th className="r">距今</th>
            </tr>
          </thead>
          <tbody>
            {upcoming.map(({ s, date }) => (
              <tr key={s.id + date} className="hv" onClick={() => openSub(s.id)}>
                <td className="num dim">
                  {date.slice(5)} {weekday(date)}
                </td>
                <td>
                  <span className="dcat">
                    <SubIcon name={s.name} category={s.category} size="xs" />
                    {s.name}
                  </span>
                </td>
                <td className="r num">
                  {s.cur && <span className="dim">{formatCur(s.amount, s.cur)} </span>}
                  {yuan(cny(s))}
                </td>
                <td className={"r num" + (date <= addDays(t, SOON_DAYS) ? " soon" : " dim")}>{daysFrom(t, date)}</td>
              </tr>
            ))}
            {!upcoming.length && (
              <tr>
                <td colSpan={4} className="dim">
                  60 天内没有扣款
                </td>
              </tr>
            )}
          </tbody>
        </table>

        <div className="lg-sec">
          <h2>每月成本</h2>
        </div>
        <table className="dtab">
          <thead>
            <tr>
              <th>订阅</th>
              <th className="r">周期金额</th>
              <th className="r">折合每月</th>
              <th>占比</th>
              <th className="r">累计已付</th>
            </tr>
          </thead>
          <tbody>
            {byCost.map((s) => {
              const m = monthlyCost(cny(s), s);
              return (
                <tr key={s.id} className="hv" onClick={() => openSub(s.id)}>
                  <td>
                    <span className="dcat">
                      <SubIcon name={s.name} category={s.category} size="xs" />
                      {s.name}
                    </span>
                  </td>
                  <td className="r num dim">{perCycle(s)}</td>
                  <td className="r num">{yuan(m)}</td>
                  <td>
                    <span className="share">
                      <i style={{ width: Math.max(2, (m / maxCost) * 64) }} />
                      {((m / Math.max(monthly, 1)) * 100).toFixed(1)}%
                    </span>
                  </td>
                  <td className="r num dim">{yuan(s.paid)}</td>
                </tr>
              );
            })}
            {byCost.length > 0 && (
              <tr className="total">
                <td>合计</td>
                <td />
                <td />
                <td />
                <td className="r num">{yuan(byCost.reduce((a, s) => a + s.paid, 0))}</td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </main>
  );
}

function SubPage({ id, editing }: { id: string; editing: boolean }) {
  const openSub = useUI((s) => s.openSub);
  const bump = useUI((s) => s.bump);
  const data = useAsync(
    async () => {
      const [sub, charges] = await Promise.all([repo.getSubscription(id), repo.subscriptionCharges(id)]);
      return sub ? { sub, charges } : null;
    },
    [id],
    undefined as { sub: repo.Subscription; charges: Awaited<ReturnType<typeof repo.subscriptionCharges>> } | null | undefined,
  );
  if (data === undefined) return <main className="col main-col" />;
  if (!data) {
    return (
      <main className="col main-col">
        <Empty title="这个订阅已删除" />
      </main>
    );
  }
  const { sub, charges } = data;
  if (editing) return <SubForm sub={sub} charges={charges.length} onClose={() => openSub(id)} />;

  const t = today();
  const next = sub.end_date ? null : upcomingCharge(sub.start_date, sub, t, charges[0]?.date);
  const paid = charges.reduce((a, c) => a + c.amount, 0);
  const firstRecorded = charges[charges.length - 1]?.date;

  const toggle = async () => {
    const stop = !sub.end_date;
    await repo.setSubscriptionStopped(id, stop);
    bump();
    toast(stop ? `已停用「${sub.name}」，之后不再自动记账` : `已恢复「${sub.name}」，从下次扣款开始记账`);
  };

  const openCharge = (c: { id: string; date: string }) => {
    const ui = useUI.getState();
    ui.setLedgerView("month");
    ui.setLedgerMonth(monthOf(c.date));
    ui.openTx(c.id);
  };

  return (
    <main className="col main-col">
      <ColHeader className="ledger-head">
        <SubIcon name={sub.name} category={sub.category} size="sm" />
        <span className="col-title">{sub.name || "未命名订阅"}</span>
        <span className="col-count lg-count">
          {cycleLabel(sub)} · {fullLabel(sub.category)}
          {sub.cur ? ` · 1 ${currency(sub.cur).label} = ¥${sub.rate}` : ""}
          {sub.end_date ? " · 已停用" : ""}
        </span>
        <div className="spacer" />
        <button className="icon-btn sm" title="编辑订阅" onClick={() => openSub(id, true)}>
          <Pencil size={14} />
        </button>
        <button className="btn sm" onClick={() => void toggle()}>
          {sub.end_date ? (
            <>
              <Play size={13} /> 恢复
            </>
          ) : (
            <>
              <Pause size={13} /> 停用
            </>
          )}
        </button>
      </ColHeader>
      <div className="scroll lg">
        <div className="lg-sum">
          <div>
            <div className="k">每次扣款</div>
            <div className="v">
              {perCycle(sub)}
              {sub.cur && <small>≈ {yuan(cny(sub))}</small>}
            </div>
          </div>
          <div>
            <div className="k">折合每月</div>
            <div className="v">{yuan(monthlyCost(cny(sub), sub))}</div>
          </div>
          <div>
            <div className="k">{next ? "下次扣款" : "停用于"}</div>
            <div className="v">
              {md(next ?? sub.end_date!)}
              <small>{next ? daysFrom(t, next) : friendlyDate(sub.end_date!)}</small>
            </div>
          </div>
          <div>
            <div className="k">已订阅</div>
            <div className="v">
              {sub.start_date > t ? "未开始" : sub.start_date === t ? "今天开始" : since(sub.start_date, sub.end_date ?? t)}
              <small>自 {sub.start_date}</small>
            </div>
          </div>
          <div>
            <div className="k">累计已付</div>
            <div className="v">
              {yuan(paid)}
              <small>{charges.length} 笔</small>
            </div>
          </div>
        </div>
        {sub.note && <div className="sub-note">{sub.note}</div>}

        <div className="lg-sec">
          <h2>扣款记录</h2>
          {sub.track_from > sub.start_date && (!firstRecorded || firstRecorded >= sub.track_from) && (
            <span>{md(sub.track_from)}之前未记录</span>
          )}
        </div>
        <table className="dtab">
          <thead>
            <tr>
              <th>日期</th>
              <th>备注</th>
              <th className="r">金额</th>
            </tr>
          </thead>
          <tbody>
            {charges.map((c) => (
              <tr key={c.id} className="hv" title="在月度中编辑" onClick={() => openCharge(c)}>
                <td className="num dim">
                  {c.date} {weekday(c.date)}
                </td>
                <td>
                  <span className="dcat">
                    <SubIcon name={sub.name} category={c.category} size="xs" />
                    {c.note || sub.name}
                  </span>
                </td>
                <td className="r num">
                  {c.cur && c.orig_amount !== null && <span className="dim">{formatCur(c.orig_amount, c.cur)} </span>}
                  {yuan(c.amount)}
                </td>
              </tr>
            ))}
            {!charges.length && (
              <tr>
                <td colSpan={3} className="dim">
                  没有扣款
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </main>
  );
}

// ---------- Form ----------

/**
 * Quick picks under the name field: the common apps, and 更多 for all of them
 * by 国内 / 国外; once something is typed, the apps it could be.
 */
function BrandPicks({ typed, onPick }: { typed: string; onPick: (b: Brand) => void }) {
  const [all, setAll] = useState(false);
  const chip = (b: Brand) => (
    <button type="button" key={b.name} className="chip-btn" onClick={() => onPick(b)}>
      <BrandTile brand={b} size="xs" />
      {b.name}
    </button>
  );
  if (typed.trim()) {
    const hits = suggestBrands(typed);
    return hits.length ? <div className="chips sub-presets">{hits.map(chip)}</div> : null;
  }
  if (!all) {
    return (
      <div className="chips sub-presets">
        {PICKS.map(chip)}
        <button type="button" className="chip-btn more" onClick={() => setAll(true)}>
          更多 {BRANDS.length - PICKS.length} 个…
        </button>
      </div>
    );
  }
  return (
    <div className="sub-brands">
      {(["cn", "intl"] as const).map((r) => (
        <div key={r}>
          <div className="sub-brands-head">{r === "cn" ? "国内" : "国外"}</div>
          <div className="chips sub-presets">{BRANDS.filter((b) => b.region === r).map(chip)}</div>
        </div>
      ))}
      <button type="button" className="link-btn" onClick={() => setAll(false)}>
        收起
      </button>
    </div>
  );
}

function SubForm({
  sub,
  charges = 0,
  onClose,
}: {
  sub?: repo.Subscription;
  charges?: number;
  onClose: (id?: string) => void;
}) {
  const bump = useUI((s) => s.bump);
  const openSub = useUI((s) => s.openSub);
  const t = today();
  const [name, setName] = useState(sub?.name ?? "");
  const [amount, setAmount] = useState(sub ? amountText(sub.amount) : "");
  const [cur, setCur] = useState(sub?.cur ?? "");
  const [rate, setRate] = useState(sub?.cur ? String(sub.rate) : "");
  const [cycle, setCycle] = useState<Cycle>(sub ? { unit: sub.unit, every: sub.every } : { unit: "month", every: 1 });
  const [cat, setCat] = useState(sub?.category ?? "software");
  const [start, setStart] = useState(sub?.start_date ?? t);
  const [end, setEnd] = useState(sub?.end_date ?? "");
  const [note, setNote] = useState(sub?.note ?? "");
  const [backfill, setBackfill] = useState(false);
  const nameRef = useRef<HTMLInputElement>(null);

  useEffect(() => nameRef.current?.focus(), []);

  // The rate last used for each currency by another subscription, to start from.
  const others = useSubs();
  const knownRate = (code: string) => others?.find((x) => x.cur === code && x.id !== sub?.id)?.rate;
  const pickCur = (code: string) => {
    setCur(code);
    if (code && code !== cur) setRate(String(knownRate(code) ?? ""));
  };

  const cents = parseMoney(amount);
  const rateNum = Number(rate);
  const rateOk = !cur || (rate.trim() !== "" && Number.isFinite(rateNum) && rateNum > 0);
  /** One charge in CNY, once the amount (and rate) make sense. */
  const charge = cents !== null && cents > 0 && rateOk ? toCny(cents, cur, cur ? rateNum : 1) : null;
  const valid = name.trim() !== "" && charge !== null && !!start && (!sub?.end_date || !!end);
  // Charges before today that a new one could record right away.
  const past = !sub && start < t ? chargesBetween(start, cycle, start, addDays(t, -1)) : [];
  const next = start ? nextCharge(start, cycle, t) : null;
  const rescheduled = !!sub && (sub.unit !== cycle.unit || sub.every !== cycle.every || sub.start_date !== start);

  const save = async () => {
    if (!valid) return nameRef.current?.focus();
    const id = await repo.saveSubscription(
      {
        name: name.trim(),
        amount: cents!,
        cur,
        rate: cur ? rateNum : 1,
        category: cat,
        unit: cycle.unit,
        every: cycle.every,
        start_date: start,
        track_from: sub ? undefined : backfill ? start : t,
        end_date: sub?.end_date ? end : null,
        note: note.trim(),
      },
      sub?.id,
    );
    bump();
    if (!sub && backfill && past.length) toast(`已补记 ${past.length} 笔扣款，共 ${yuan(past.length * charge!)}`);
    onClose(id);
  };

  const remove = async () => {
    if (!sub) return;
    const stamp = await repo.deleteSubscription(sub.id);
    openSub(null);
    bump();
    undoToast(`已删除「${sub.name}」${charges ? `及其 ${charges} 笔扣款` : ""}`, async () => {
      await repo.restoreSubscription(sub.id, stamp);
      useUI.getState().openSub(sub.id);
      useUI.getState().bump();
    });
  };

  const sameCycle = (c: Cycle) => c.unit === cycle.unit && c.every === cycle.every;

  return (
    <FormPage
      title={sub ? "编辑订阅" : "新订阅"}
      onClose={() => onClose(sub?.id)}
      onDelete={sub ? () => void remove() : undefined}
    >
      <form
        className="doc trip-fm trip-form"
        style={{ maxWidth: 560 }}
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="label">名称</label>
        <input
          ref={nameRef}
          className="field"
          placeholder="比如：iCloud+ 200GB"
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        {!sub && (
          <BrandPicks
            typed={name}
            onPick={(b) => {
              setName(b.name);
              setCat(b.category);
              pickCur(b.cur ?? "");
            }}
          />
        )}

        <label className="label">每次扣款</label>
        <div className="amount-input">
          <span className="currency">{cur ? currency(cur).symbol.trim() : "¥"}</span>
          <input
            inputMode="decimal"
            placeholder={cur && currency(cur).whole ? "0" : "0.00"}
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
          />
          {cur && charge !== null && <span className="amount-cny">≈ {yuan(charge)}</span>}
        </div>

        <div className="form-2">
          <div>
            <label className="label">币种</label>
            <select className="field" value={cur} onChange={(e) => pickCur(e.target.value)}>
              <option value="">人民币 CNY</option>
              {CURRENCIES.map((c) => (
                <option key={c.code} value={c.code}>
                  {c.label} {c.code}
                </option>
              ))}
            </select>
          </div>
          {cur && (
            <div>
              <label className="label">汇率：1 {currency(cur).label} = ? 元</label>
              <input
                className="field amt"
                inputMode="decimal"
                placeholder={cur === "USD" ? "7.2" : ""}
                value={rate}
                onChange={(e) => setRate(e.target.value)}
              />
              {sub && <div className="field-hint">改了只影响以后的扣款</div>}
            </div>
          )}
        </div>

        <label className="label">周期</label>
        <div className="seg sub-cycles">
          {CYCLES.map((c) => (
            <button
              type="button"
              key={c.label}
              className={sameCycle(c) ? "on" : ""}
              onClick={() => setCycle({ unit: c.unit, every: c.every })}
            >
              {c.label}
            </button>
          ))}
          {!CYCLES.some(sameCycle) && <button className="on">{cycleLabel(cycle)}</button>}
        </div>
        {charge !== null && (
          <div className="field-hint">
            折合每月 {yuan(monthlyCost(charge, cycle))} · 每年 {yuan(yearlyCost(charge, cycle))}
          </div>
        )}

        <div className="form-2">
          <div>
            <label className="label">首次扣款日</label>
            <DateInput value={start} onChange={setStart} />
            {next && !sub?.end_date && (
              <div className="field-hint">
                下次扣款 {md(next)}（{daysFrom(t, next)}）
              </div>
            )}
          </div>
          {sub?.end_date ? (
            <div>
              <label className="label">停用于</label>
              <DateInput value={end} min={start} onChange={setEnd} clearable />
              <div className="field-hint">这天及之后不再记账</div>
            </div>
          ) : (
            <div>
              <label className="label">备注</label>
              <input className="field" placeholder="比如：家庭共享" value={note} onChange={(e) => setNote(e.target.value)} />
            </div>
          )}
        </div>
        {sub?.end_date && (
          <>
            <label className="label">备注</label>
            <input className="field" value={note} onChange={(e) => setNote(e.target.value)} />
          </>
        )}

        <label className="label">分类</label>
        <CatPicker type="expense" value={cat} onChange={setCat} />

        {past.length > 0 && charge !== null && (
          <label className="check-line">
            <input type="checkbox" checked={backfill} onChange={(e) => setBackfill(e.target.checked)} />
            补记之前的 {past.length} 笔扣款（共 {yuan(past.length * charge)}，{past.length > 1 ? `${md(past[0]!)} 起` : md(past[0]!)}）
          </label>
        )}
        {past.length > 0 && !backfill && <div className="field-hint">不补记的话，从{md(next!)}那次开始记</div>}
        {rescheduled && charges > 0 && (
          <div className="field-hint">已记的 {charges} 笔不变，从今天起按新日程记账</div>
        )}

        <div style={{ display: "flex", gap: 8, marginTop: 24 }}>
          <button type="submit" className="btn primary" disabled={!valid}>
            {sub ? "保存" : "添加"}
          </button>
        </div>
      </form>
    </FormPage>
  );
}
