// Trips and other budgeted occasions: a plan, the bills as they come (split
// AA when travelling with others), and who owes whom at the end. My share of
// each bill is an ordinary ledger record, so the monthly view counts it.
import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowRight, Check, Pencil, Plane, Plus, Trash2, X } from "lucide-react";
import * as repo from "../../db/repo";
import { useUI, type TripItem } from "../../store/ui";
import { useAsync } from "../../lib/useAsync";
import { friendlyDate, monthOf, parseISODate, today } from "../../lib/date";
import { formatMoney, parseMoney, yuan } from "../../lib/money";
import { newId } from "../../lib/id";
import {
  balances,
  CURRENCIES,
  cnySharesOf,
  currency,
  formatCur,
  ME,
  parseMembers,
  parseSplit,
  settleUp,
  splitError,
  toCny,
  type Member,
  type Split,
} from "../../lib/split";
import { ColHeader, Empty, useListKeys } from "../../components/common";
import { toast, undoToast } from "../../components/Toast";
import { DateInput } from "../../components/DateInput";
import { category } from "./categories";
import { CatPicker } from "./CatPicker";
import { CatIcon } from "./CatIcon";

const everyone = (trip: repo.Trip): Member[] => [{ id: ME, name: "我" }, ...parseMembers(trip.members)];

function nameIn(members: Member[], id: string) {
  return members.find((m) => m.id === id)?.name ?? "已移除的成员";
}

/** "12/20 – 12/27 · 8 天", or what there is of it. */
function dateRange(t: Pick<repo.Trip, "start_date" | "end_date">): string {
  const md = (d: string) => `${Number(d.slice(5, 7))}/${Number(d.slice(8))}`;
  if (!t.start_date) return "";
  if (!t.end_date || t.end_date === t.start_date) return md(t.start_date);
  const days = Math.round((+parseISODate(t.end_date) - +parseISODate(t.start_date)) / 86400000) + 1;
  return `${md(t.start_date)} – ${md(t.end_date)} · ${days} 天`;
}

/** Text for an amount input: 1250 → "12.5". */
const amountText = (v: number) => (v / 100).toFixed(2).replace(/\.?0+$/, "");

// ---------- List ----------

/** 月度 | 事项预算 | 订阅: the ways into the ledger, atop its list. */
export function LedgerViews() {
  const view = useUI((s) => s.ledgerView);
  const setView = useUI((s) => s.setLedgerView);
  return (
    <div className="lg-views">
      <div className="seg">
        <button className={view === "month" ? "on" : ""} onClick={() => setView("month")}>
          月度
        </button>
        <button className={view === "trips" ? "on" : ""} onClick={() => setView("trips")}>
          事项预算
        </button>
        <button className={view === "subs" ? "on" : ""} onClick={() => setView("subs")}>
          订阅
        </button>
      </div>
    </div>
  );
}

export function TripList() {
  const tripId = useUI((s) => s.tripId);
  const openTrip = useUI((s) => s.openTrip);
  const trips = useAsync(() => repo.listTrips(), [], null as repo.TripSummary[] | null);

  // A trip deleted (here or by sync) gives way to the first one left.
  useEffect(() => {
    if (!trips || tripId === "new") return;
    if (!trips.some((t) => t.id === tripId)) openTrip(trips[0]?.id ?? null);
  }, [trips, tripId, openTrip]);

  const live = trips?.filter((t) => !t.archived) ?? [];
  const done = trips?.filter((t) => t.archived) ?? [];
  useListKeys(
    [...live, ...done].map((t) => t.id),
    tripId,
    (id) => openTrip(id),
  );

  const row = (t: repo.TripSummary) => {
    const over = t.budget > 0 && t.spent > t.budget;
    return (
      <button
        key={t.id}
        data-row-id={t.id}
        className={"list-row trip-row" + (t.id === tripId ? " active" : "")}
        onClick={() => openTrip(t.id)}
      >
        <div className="row-title">{t.name || "未命名事项"}</div>
        <div className="row-meta">
          {dateRange(t) && <span>{dateRange(t)}</span>}
          <span className="trip-row-amt">
            {t.budget > 0 ? (
              <>
                <b className={over ? "neg" : ""}>{yuan(t.spent)}</b> / {yuan(t.budget)}
              </>
            ) : (
              <b>{yuan(t.spent)}</b>
            )}
          </span>
        </div>
        {t.budget > 0 && <Meter value={t.spent} plan={t.planned} max={t.budget} thin />}
      </button>
    );
  };

  return (
    <section className="col list-col">
      <ColHeader className="ledger-head">
        <span className="col-title">事项预算</span>
        <div className="spacer" />
        <button className="btn primary add-tx" onClick={() => openTrip("new", { kind: "edit" })}>
          <Plus size={14} />
          <span className="add-tx-label">新事项</span>
        </button>
      </ColHeader>
      <LedgerViews />
      <div className="scroll list-pad">
        {live.map(row)}
        {done.length > 0 && <div className="list-section-label">已结束</div>}
        {done.map(row)}
        {trips && !trips.length && <Empty title="没有事项" />}
      </div>
    </section>
  );
}

/** Spent against the budget, with a tick where the plan ends. */
function Meter({ value, plan, max, thin }: { value: number; plan: number; max: number; thin?: boolean }) {
  const pct = (v: number) => `${Math.min(100, (v / Math.max(max, 1)) * 100)}%`;
  return (
    <div className={"meter" + (thin ? " thin" : "")}>
      <i className={value > max ? "over" : ""} style={{ width: pct(value) }} />
      {plan > 0 && <b style={{ left: pct(plan) }} title={`计划 ${yuan(plan)}`} />}
    </div>
  );
}

// ---------- Page ----------

function useTripData(tripId: string | null) {
  return useAsync(
    async () => {
      if (!tripId || tripId === "new") return null;
      const [trip, plans, expenses, settlements] = await Promise.all([
        repo.getTrip(tripId),
        repo.listPlans(tripId),
        repo.listTripExpenses(tripId),
        repo.listSettlements(tripId),
      ]);
      return trip ? { trip, plans, expenses, settlements } : null;
    },
    [tripId],
    null,
  );
}

type TripData = NonNullable<ReturnType<typeof useTripData>>;

export function TripDetail() {
  const tripId = useUI((s) => s.tripId);
  const item = useUI((s) => s.tripItem);
  const openTrip = useUI((s) => s.openTrip);
  const openTripItem = useUI((s) => s.openTripItem);
  const data = useTripData(tripId);

  if (tripId === "new") return <TripForm onClose={(id) => openTrip(id ?? null)} />;
  // With no trip open (only when there are none) the list already says so.
  if (!data || data.trip.id !== tripId) return <main className="col main-col" />;
  const close = () => openTripItem(null);
  const key = (it: TripItem) => JSON.stringify(it);
  if (item?.kind === "edit") return <TripForm key={data.trip.id} data={data} onClose={close} />;
  if (item?.kind === "plan") return <PlanForm key={key(item)} data={data} id={item.id} onClose={close} />;
  if (item?.kind === "expense") {
    return (
      <ExpenseForm
        key={key(item)}
        data={data}
        id={item.id}
        planId={item.planId}
        onClose={close}
        onOpenPlan={(id) => openTripItem({ kind: "plan", id })}
      />
    );
  }
  return <TripOverview data={data} />;
}

/** A trip bill opened from the monthly ledger: edited in place there. */
export function TripExpenseEditor({ txId, tripId }: { txId: string; tripId: string }) {
  const openTx = useUI((s) => s.openTx);
  const data = useTripData(tripId);
  if (!data) return <main className="col main-col" />;
  return (
    <ExpenseForm
      key={txId}
      data={data}
      id={txId}
      onClose={() => openTx(null)}
      onOpenTrip={() => {
        const ui = useUI.getState();
        ui.setLedgerView("trips");
        ui.openTrip(tripId);
      }}
    />
  );
}

function TripOverview({ data }: { data: TripData }) {
  const { trip, plans, expenses, settlements } = data;
  const openTripItem = useUI((s) => s.openTripItem);
  const bump = useUI((s) => s.bump);
  const members = everyone(trip);
  const rate = trip.rate;
  const billCny = (e: repo.TripExpense) => toCny(e.orig_amount, e.cur, rate);

  const spent = expenses.reduce((a, e) => a + billCny(e), 0);
  const mine = expenses.reduce((a, e) => a + e.amount, 0);
  const planCny = (p: repo.TripPlan) => toCny(p.amount, p.cur, rate);
  const planned = plans.reduce((a, p) => a + planCny(p), 0);
  const left = trip.budget - spent;

  const byPlan = useMemo(() => {
    const m = new Map<string, number>();
    for (const e of expenses) {
      const k = e.plan_id && plans.some((p) => p.id === e.plan_id) ? e.plan_id : "";
      m.set(k, (m.get(k) ?? 0) + billCny(e));
    }
    return m;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [expenses, plans, rate]);
  const unplanned = byPlan.get("") ?? 0;

  const bal = useMemo(
    () =>
      balances(
        members.map((m) => m.id),
        expenses.map((e) => ({ amount: e.orig_amount, cur: e.cur, payer: e.payer || ME, split: parseSplit(e.split) })),
        settlements,
        rate,
      ),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [expenses, settlements, rate, trip.members],
  );
  const transfers = settleUp(bal);
  const group = members.length > 1;

  const settle = async (s: { from_id: string; to_id: string; amount: number }) => {
    const id = await repo.addSettlement({ trip_id: trip.id, ...s, date: today() });
    bump();
    undoToast(`已结清：${nameIn(members, s.from_id)} → ${nameIn(members, s.to_id)} ${yuan(s.amount)}`, async () => {
      await repo.deleteSettlement(id);
      useUI.getState().bump();
    });
  };

  const cur = currency(trip.cur);

  return (
    <main className="col main-col">
      <ColHeader className="ledger-head">
        <span className="col-title">{trip.name || "未命名事项"}</span>
        <span className="col-count lg-count">
          {[dateRange(trip), trip.cur && `1 ${cur.label} = ¥${rate}`, group && `${members.length} 人`]
            .filter(Boolean)
            .join(" · ")}
        </span>
        <div className="spacer" />
        <button className="icon-btn sm" title="编辑事项" onClick={() => openTripItem({ kind: "edit" })}>
          <Pencil size={14} />
        </button>
        <button className="btn sm" onClick={() => openTripItem({ kind: "plan" })}>
          <Plus size={13} /> 计划
        </button>
        <button className="btn primary sm" onClick={() => openTripItem({ kind: "expense" })}>
          <Plus size={13} /> 记一笔
        </button>
      </ColHeader>
      <div className="scroll lg">
        <div className="lg-sum">
          <div>
            <div className="k">预算</div>
            <div className="v">{trip.budget ? yuan(trip.budget) : "–"}</div>
          </div>
          <div>
            <div className="k">计划</div>
            <div className={"v" + (trip.budget && planned > trip.budget ? " neg" : "")}>{yuan(planned)}</div>
          </div>
          <div>
            <div className="k">{group ? "全组已花" : "已花"}</div>
            <div className="v">
              {yuan(spent)}
              <small>{expenses.length} 笔</small>
            </div>
          </div>
          <div>
            <div className="k">剩余预算</div>
            <div className={"v" + (trip.budget && left < 0 ? " neg" : "")}>{trip.budget ? yuan(left) : "–"}</div>
          </div>
          <div>
            <div className="k">我的份额</div>
            <div className="v">{yuan(mine)}</div>
          </div>
        </div>
        {trip.budget > 0 && (
          <div className="trip-meter">
            <Meter value={spent} plan={planned} max={trip.budget} />
            <span>
              已花 {Math.round((spent / trip.budget) * 100)}% · 计划 {Math.round((planned / trip.budget) * 100)}%
            </span>
          </div>
        )}

        <div className="lg-sec">
          <h2>计划</h2>
        </div>
        <table className="dtab">
          <thead>
            <tr>
              <th>项目</th>
              <th className="r">计划</th>
              <th className="r">实际</th>
              <th className="r">差额</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {plans.map((p) => {
              const c = category(p.category);
              const pc = planCny(p);
              const act = byPlan.get(p.id) ?? 0;
              return (
                <tr key={p.id} className="hv" onClick={() => openTripItem({ kind: "plan", id: p.id })}>
                  <td>
                    <span className="dcat">
                      <CatIcon cat={p.category} size="xs" />
                      {p.title || c.label}
                    </span>
                  </td>
                  <td className="r num">
                    {p.cur ? (
                      <>
                        <span className="dim">{formatCur(p.amount, p.cur)}</span> {yuan(pc)}
                      </>
                    ) : (
                      yuan(pc)
                    )}
                  </td>
                  <td className={"r num" + (act ? "" : " dim")}>{act ? yuan(act) : "–"}</td>
                  <td className={"r num" + (act > pc ? " neg" : " dim")}>{act ? yuan(pc - act) : ""}</td>
                  <td className="r">
                    <button
                      className="btn ghost tiny-btn"
                      onClick={(e) => {
                        e.stopPropagation();
                        openTripItem({ kind: "expense", planId: p.id });
                      }}
                    >
                      记实际
                    </button>
                  </td>
                </tr>
              );
            })}
            {unplanned > 0 && (
              <tr>
                <td className="dim">计划外</td>
                <td className="r num dim">–</td>
                <td className="r num">{yuan(unplanned)}</td>
                <td />
                <td />
              </tr>
            )}
            <tr className="hv add-row" onClick={() => openTripItem({ kind: "plan" })}>
              <td colSpan={5}>
                <Plus size={12} /> 添加计划
              </td>
            </tr>
          </tbody>
        </table>

        <div className="lg-sec">
          <h2>支出</h2>
        </div>
        <table className="dtab">
          <thead>
            <tr>
              <th>日期</th>
              <th>内容</th>
              <th className="r">金额</th>
              {group && <th>付款</th>}
              {group && <th className="r">我的份额</th>}
            </tr>
          </thead>
          <tbody>
            {expenses.map((e) => {
              const c = category(e.category);
              const plan = plans.find((p) => p.id === e.plan_id);
              return (
                <tr key={e.id} className="hv" onClick={() => openTripItem({ kind: "expense", id: e.id })}>
                  <td className="num dim">{e.date.slice(5)}</td>
                  <td>
                    <span className="dcat">
                      <CatIcon cat={e.category} size="xs" />
                      {e.note || plan?.title || c.label}
                    </span>
                  </td>
                  <td className="r num">
                    {e.cur && <span className="dim">{formatCur(e.orig_amount, e.cur)} </span>}
                    {yuan(billCny(e))}
                  </td>
                  {group && <td className="dim">{nameIn(members, e.payer || ME)}</td>}
                  {group && <td className={"r num" + (e.amount ? "" : " dim")}>{e.amount ? yuan(e.amount) : "不参与"}</td>}
                </tr>
              );
            })}
            {!expenses.length && (
              <tr>
                <td colSpan={group ? 5 : 3} className="dim">
                  没有支出
                </td>
              </tr>
            )}
          </tbody>
        </table>

        {group && (
          <>
            <div className="lg-sec">
              <h2>AA 结算</h2>
              {!transfers.length && expenses.length > 0 && <span>已两清</span>}
            </div>
            <table className="dtab">
              <thead>
                <tr>
                  <th>成员</th>
                  <th className="r">已付</th>
                  <th className="r">应摊</th>
                  <th className="r">待收 / 待付</th>
                </tr>
              </thead>
              <tbody>
                {bal.map((b) => (
                  <tr key={b.id}>
                    <td>{nameIn(members, b.id)}</td>
                    <td className="r num">{yuan(b.paid)}</td>
                    <td className="r num">{yuan(b.owed)}</td>
                    <td className={"r num" + (b.net > 0 ? " pos" : b.net < 0 ? " neg" : " dim")}>
                      {b.net === 0 ? "两清" : (b.net > 0 ? "收 " : "付 ") + yuan(Math.abs(b.net))}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {transfers.length > 0 && (
              <div className="settle-list">
                {transfers.map((s) => (
                  <div className="settle-row" key={`${s.from_id}>${s.to_id}`}>
                    <span>{nameIn(members, s.from_id)}</span>
                    <ArrowRight size={13} />
                    <span>{nameIn(members, s.to_id)}</span>
                    <b>{yuan(s.amount)}</b>
                    <div className="spacer" />
                    <button className="btn sm" onClick={() => void settle(s)}>
                      <Check size={13} /> 已结清
                    </button>
                  </div>
                ))}
              </div>
            )}
            {settlements.length > 0 && (
              <>
                <div className="lg-sec">
                  <h2>结清记录</h2>
                  <span>不计入支出</span>
                </div>
                <table className="dtab">
                  <tbody>
                    {settlements.map((s) => (
                      <tr key={s.id}>
                        <td className="num dim">{s.date.slice(5)}</td>
                        <td>
                          {nameIn(members, s.from_id)} → {nameIn(members, s.to_id)}
                        </td>
                        <td className="r num">{yuan(s.amount)}</td>
                        <td className="r">
                          <button
                            className="icon-btn sm"
                            title="删除这条结清"
                            onClick={async () => {
                              await repo.deleteSettlement(s.id);
                              bump();
                              undoToast("已删除结清记录", async () => {
                                await repo.restoreSettlement(s.id);
                                useUI.getState().bump();
                              });
                            }}
                          >
                            <X size={12} />
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </>
            )}
          </>
        )}
      </div>
    </main>
  );
}

// ---------- Forms ----------

export function FormPage({
  title,
  onClose,
  onDelete,
  children,
}: {
  title: string;
  onClose: () => void;
  onDelete?: () => void;
  children: React.ReactNode;
}) {
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !document.querySelector(".overlay, .menu")) onClose();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);
  return (
    <main className="col main-col">
      <ColHeader className="ledger-head">
        <span className="col-title">{title}</span>
        <div className="spacer" />
        {onDelete && (
          <button className="icon-btn" title="删除" onClick={onDelete}>
            <Trash2 size={15} />
          </button>
        )}
        <button className="icon-btn" title="关闭  esc" onClick={onClose}>
          <X size={16} />
        </button>
      </ColHeader>
      <div className="scroll">{children}</div>
    </main>
  );
}

/** 日元 | 人民币, when the trip has a foreign currency. */
function CurSwitch({ trip, value, onChange }: { trip: repo.Trip; value: string; onChange: (c: string) => void }) {
  if (!trip.cur) return null;
  return (
    <div className="seg">
      {[trip.cur, ""].map((c) => (
        <button type="button" key={c || "cny"} className={value === c ? "on" : ""} onClick={() => onChange(c)}>
          {currency(c).label}
        </button>
      ))}
    </div>
  );
}

function AmountInput({
  cur,
  value,
  onChange,
  inputRef,
  rate,
}: {
  cur: string;
  value: string;
  onChange: (v: string) => void;
  inputRef?: React.Ref<HTMLInputElement>;
  rate: number;
}) {
  const v = parseMoney(value);
  return (
    <>
      <div className="amount-input">
        <span className="currency">{cur ? currency(cur).symbol.trim() : "¥"}</span>
        <input
          ref={inputRef}
          inputMode="decimal"
          placeholder={cur && currency(cur).whole ? "0" : "0.00"}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
        {cur && v !== null && v > 0 && <span className="amount-cny">≈ {yuan(toCny(v, cur, rate))}</span>}
      </div>
    </>
  );
}

function CatGrid({ value, onChange }: { value: string; onChange: (k: string) => void }) {
  return <CatPicker type="expense" value={value} onChange={onChange} />;
}

function TripForm({ data, onClose }: { data?: TripData; onClose: (id?: string) => void }) {
  const trip = data?.trip;
  const bump = useUI((s) => s.bump);
  const openTrip = useUI((s) => s.openTrip);
  const [name, setName] = useState(trip?.name ?? "");
  const [start, setStart] = useState(trip?.start_date ?? "");
  const [end, setEnd] = useState(trip?.end_date ?? "");
  const [budget, setBudget] = useState(trip?.budget ? amountText(trip.budget) : "");
  const [cur, setCur] = useState(trip?.cur ?? "");
  const [rate, setRate] = useState(trip?.cur ? String(trip.rate) : "");
  const [members, setMembers] = useState<Member[]>(() => (trip ? parseMembers(trip.members) : []));
  const [newMember, setNewMember] = useState("");
  const [archived, setArchived] = useState(!!trip?.archived);
  const nameRef = useRef<HTMLInputElement>(null);

  useEffect(() => nameRef.current?.focus(), []);

  // Records in the trip currency would change meaning with another one.
  const curLocked = !!data && (data.expenses.some((e) => e.cur) || data.plans.some((p) => p.cur));
  const budgetCents = budget.trim() ? parseMoney(budget) : 0;
  const rateNum = Number(rate);
  const rateOk = !cur || (rate.trim() !== "" && Number.isFinite(rateNum) && rateNum > 0);
  const valid = name.trim() !== "" && budgetCents !== null && rateOk && (!start || !end || end >= start);

  const used = (id: string) =>
    !!data &&
    (data.expenses.some((e) => e.payer === id || sharesHas(parseSplit(e.split), id)) ||
      data.settlements.some((s) => s.from_id === id || s.to_id === id));

  const addMember = () => {
    const n = newMember.trim();
    if (!n) return;
    if (n === "我" || members.some((m) => m.name === n)) return toast(`已经有「${n}」了`);
    setMembers([...members, { id: newId(), name: n }]);
    setNewMember("");
  };

  const save = async () => {
    if (!valid) return nameRef.current?.focus();
    const id = await repo.saveTrip(
      {
        name: name.trim(),
        start_date: start || null,
        end_date: end || null,
        budget: budgetCents!,
        cur,
        rate: cur ? rateNum : 1,
        members,
        note: trip?.note ?? "",
        archived,
      },
      trip?.id,
    );
    bump();
    onClose(id);
  };

  const remove = async () => {
    if (!trip) return;
    const stamp = await repo.deleteTrip(trip.id);
    openTrip(null);
    bump();
    undoToast(`已删除「${trip.name}」及其 ${data!.expenses.length} 笔支出`, async () => {
      await repo.restoreTrip(trip.id, stamp);
      useUI.getState().openTrip(trip.id);
      useUI.getState().bump();
    });
  };

  return (
    <FormPage title={trip ? "编辑事项" : "新事项"} onClose={() => onClose(trip?.id)} onDelete={trip ? () => void remove() : undefined}>
      <form
        className="doc trip-fm trip-form"
        style={{ maxWidth: 560 }}
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="label">名称</label>
        <input ref={nameRef} className="field" placeholder="比如：东京 · 12 月" value={name} onChange={(e) => setName(e.target.value)} />

        <div className="form-2">
          <div>
            <label className="label">开始</label>
            <DateInput value={start} onChange={setStart} clearable placeholder="未定" />
          </div>
          <div>
            <label className="label">结束</label>
            <DateInput value={end} min={start || undefined} onChange={setEnd} clearable placeholder="未定" />
          </div>
        </div>

        <label className="label">总预算（全组，人民币）</label>
        <input className="field amt" inputMode="decimal" placeholder="可留空" value={budget} onChange={(e) => setBudget(e.target.value)} />

        <div className="form-2">
          <div>
            <label className="label">外币</label>
            <select className="field" value={cur} disabled={curLocked} onChange={(e) => setCur(e.target.value)}>
              <option value="">不用外币</option>
              {CURRENCIES.map((c) => (
                <option key={c.code} value={c.code}>
                  {c.label} {c.code}
                </option>
              ))}
            </select>
            {curLocked && <div className="field-hint">已有{currency(cur).label}记录，不能更换币种</div>}
          </div>
          {cur && (
            <div>
              <label className="label">汇率：1 {currency(cur).label} = ? 元</label>
              <input className="field amt" inputMode="decimal" placeholder="0.048" value={rate} onChange={(e) => setRate(e.target.value)} />
              {rateOk && (
                <div className="field-hint">
                  {currency(cur).whole ? `10,000 ${currency(cur).label} ≈ ${yuan(Math.round(1000000 * rateNum))}` : `100 ${currency(cur).label} ≈ ${yuan(Math.round(10000 * rateNum))}`}
                  {trip && "，改了会重算所有外币账目"}
                </div>
              )}
            </div>
          )}
        </div>

        <label className="label">同行的人（AA 用，可不填）</label>
        <div className="chips">
          <span className="chip-btn on">我</span>
          {members.map((m) => (
            <span className="chip-btn" key={m.id}>
              {m.name}
              <button
                type="button"
                className="chip-x"
                title="移除"
                onClick={() =>
                  used(m.id) ? toast(`${m.name}还有账目，不能移除`) : setMembers(members.filter((x) => x.id !== m.id))
                }
              >
                <X size={11} />
              </button>
            </span>
          ))}
          <input
            className="field chip-input"
            placeholder="添加成员 ↵"
            value={newMember}
            onChange={(e) => setNewMember(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                addMember();
              }
            }}
            onBlur={addMember}
          />
        </div>

        {trip && (
          <label className="check-line">
            <input type="checkbox" checked={archived} onChange={(e) => setArchived(e.target.checked)} />
            已结束
          </label>
        )}

        <div style={{ display: "flex", gap: 8, marginTop: 24 }}>
          <button type="submit" className="btn primary" disabled={!valid}>
            {trip ? "保存" : "创建"}
          </button>
        </div>
      </form>
    </FormPage>
  );
}

const sharesHas = (s: Split, id: string) => (s.mode === "equal" ? s.ids.includes(id) : (s.amounts[id] ?? 0) > 0);

function PlanForm({ data, id, onClose }: { data: TripData; id?: string; onClose: () => void }) {
  const { trip, plans, expenses } = data;
  const initial = id ? plans.find((p) => p.id === id) : undefined;
  const bump = useUI((s) => s.bump);
  const openTripItem = useUI((s) => s.openTripItem);
  const [title, setTitle] = useState(initial?.title ?? "");
  const [cur, setCur] = useState(initial ? initial.cur : "");
  const [amount, setAmount] = useState(initial ? amountText(initial.amount) : "");
  const [cat, setCat] = useState(initial?.category ?? "transport");
  const titleRef = useRef<HTMLInputElement>(null);
  useEffect(() => titleRef.current?.focus(), []);

  const cents = parseMoney(amount);
  const valid = cents !== null && cents > 0;
  const linked = initial ? expenses.filter((e) => e.plan_id === initial.id) : [];

  const save = async (again: boolean) => {
    if (!valid) return;
    await repo.savePlan({ trip_id: trip.id, title: title.trim(), category: cat, cur, amount: cents! }, initial?.id);
    bump();
    if (!again) return onClose();
    toast(`已添加计划 ${title.trim() || category(cat).label}`);
    setTitle("");
    setAmount("");
    titleRef.current?.focus();
  };

  const remove = async () => {
    if (!initial) return;
    await repo.deletePlan(initial.id);
    onClose();
    bump();
    undoToast(`已删除计划「${initial.title || category(initial.category).label}」`, async () => {
      await repo.restorePlan(initial.id);
      useUI.getState().bump();
    });
  };

  return (
    <FormPage title={initial ? "编辑计划" : "添加计划"} onClose={onClose} onDelete={initial ? () => void remove() : undefined}>
      <form
        className="doc trip-fm"
        style={{ maxWidth: 560 }}
        onSubmit={(e) => {
          e.preventDefault();
          void save(!initial);
        }}
      >
        <label className="label">项目</label>
        <input ref={titleRef} className="field" placeholder="比如：往返机票" value={title} onChange={(e) => setTitle(e.target.value)} />

        <div className="amount-head">
          <label className="label">预计金额（全组）</label>
          <CurSwitch trip={trip} value={cur} onChange={setCur} />
        </div>
        <AmountInput cur={cur} value={amount} onChange={setAmount} rate={trip.rate} />

        <label className="label">分类</label>
        <CatGrid value={cat} onChange={setCat} />

        {linked.length > 0 && (
          <>
            <label className="label" style={{ marginTop: 16 }}>
              已记的实际支出
            </label>
            <div className="linked-list">
              {linked.map((e) => (
                <button type="button" key={e.id} className="linked-row" onClick={() => openTripItem({ kind: "expense", id: e.id })}>
                  <span className="num dim">{e.date.slice(5)}</span>
                  <span>{e.note || category(e.category).label}</span>
                  <span className="spacer" />
                  <span className="num">{e.cur ? formatCur(e.orig_amount, e.cur) : yuan(e.orig_amount)}</span>
                </button>
              ))}
            </div>
          </>
        )}

        <div style={{ display: "flex", gap: 8, marginTop: 24 }}>
          <button type="button" className="btn primary" disabled={!valid} onClick={() => void save(false)}>
            保存
          </button>
          {!initial && (
            <button type="submit" className="btn" disabled={!valid} title="↵">
              保存并继续
            </button>
          )}
          {initial && (
            <button type="button" className="btn" onClick={() => openTripItem({ kind: "expense", planId: initial.id })}>
              记实际
            </button>
          )}
        </div>
      </form>
    </FormPage>
  );
}

function ExpenseForm({
  data,
  id,
  planId,
  onClose,
  onOpenPlan,
  onOpenTrip,
}: {
  data: TripData;
  id?: string;
  planId?: string;
  onClose: () => void;
  onOpenPlan?: (id: string) => void;
  onOpenTrip?: () => void;
}) {
  const { trip, plans, expenses } = data;
  const initial = id ? expenses.find((e) => e.id === id) : undefined;
  const plan = plans.find((p) => p.id === (initial?.plan_id ?? planId));
  const members = everyone(trip);
  const group = members.length > 1;
  const bump = useUI((s) => s.bump);
  const initialSplit = initial ? parseSplit(initial.split) : null;

  const [cur, setCur] = useState(initial ? (initial.cur ?? "") : plan ? plan.cur : trip.cur);
  const [amount, setAmount] = useState(initial ? amountText(initial.orig_amount) : plan ? amountText(plan.amount) : "");
  const [note, setNote] = useState(initial?.note ?? (plan && !initial ? plan.title : ""));
  const [cat, setCat] = useState(initial?.category ?? plan?.category ?? "food");
  const [pid, setPid] = useState<string>(initial?.plan_id ?? planId ?? "");
  const [date, setDate] = useState(initial?.date ?? today());
  const [payer, setPayer] = useState(initial?.payer || ME);
  const [mode, setMode] = useState<Split["mode"]>(initialSplit?.mode ?? "equal");
  const [ids, setIds] = useState<string[]>(
    initialSplit?.mode === "equal" ? initialSplit.ids : members.map((m) => m.id),
  );
  const [custom, setCustom] = useState<Record<string, string>>(() =>
    initialSplit?.mode === "amount"
      ? Object.fromEntries(Object.entries(initialSplit.amounts).map(([k, v]) => [k, amountText(v)]))
      : {},
  );
  const amountRef = useRef<HTMLInputElement>(null);
  useEffect(() => amountRef.current?.focus(), []);

  const total = parseMoney(amount);
  const split: Split = !group
    ? { mode: "equal", ids: [ME] }
    : mode === "equal"
      ? { mode, ids: members.map((m) => m.id).filter((x) => ids.includes(x)) }
      : {
          mode,
          amounts: Object.fromEntries(
            Object.entries(custom)
              .map(([k, v]) => [k, parseMoney(v) ?? 0] as const)
              .filter(([k, v]) => v > 0 && members.some((m) => m.id === k)),
          ),
        };
  const badCustom = mode === "amount" && Object.values(custom).some((v) => v.trim() && parseMoney(v) === null);
  const err = total === null || total <= 0 ? "金额要大于 0，最多两位小数" : badCustom ? "分摊金额格式不对" : splitError(total, split);
  const shares = total && !err ? cnySharesOf(total, cur, trip.rate, split) : null;
  const mine = shares?.get(ME) ?? 0;
  const customSum = Object.values(custom).reduce((a, v) => a + (parseMoney(v) ?? 0), 0);

  const pickPlan = (v: string) => {
    setPid(v);
    const p = plans.find((x) => x.id === v);
    if (p && !id) {
      setCat(p.category);
      if (!note.trim()) setNote(p.title);
    }
  };

  const save = async (again: boolean) => {
    if (err) return amountRef.current?.focus();
    await repo.saveTripExpense(
      { trip_id: trip.id, plan_id: pid || null, category: cat, note: note.trim(), date, cur, orig_amount: total!, payer, split },
      id,
    );
    const ui = useUI.getState();
    if (ui.ledgerView === "month" && monthOf(date) !== ui.ledgerMonth) ui.setLedgerMonth(monthOf(date));
    bump();
    if (!again) return onClose();
    toast(`已记 ${note.trim() || category(cat).label} ${cur ? formatCur(total!, cur) : yuan(total!)}`);
    setAmount("");
    setNote("");
    setPid("");
    amountRef.current?.focus();
  };

  const remove = async () => {
    if (!id) return;
    await repo.deleteTransaction(id);
    onClose();
    bump();
    undoToast("已删除支出", async () => {
      await repo.restoreTransaction(id);
      useUI.getState().bump();
    });
  };

  return (
    <FormPage title={id ? "编辑支出" : plan ? `记实际 · ${plan.title || category(plan.category).label}` : "记一笔"} onClose={onClose} onDelete={id ? () => void remove() : undefined}>
      <form
        className="doc trip-fm"
        style={{ maxWidth: 600 }}
        onSubmit={(e) => {
          e.preventDefault();
          void save(false);
        }}
      >
        <div className="trip-tag-line">
          <Plane size={13} />
          {onOpenTrip ? (
            <button type="button" className="link-btn" onClick={onOpenTrip}>
              {trip.name}
            </button>
          ) : (
            <span>{trip.name}</span>
          )}
          {plan && onOpenPlan && (
            <>
              <span className="dim">·</span>
              <button type="button" className="link-btn" onClick={() => onOpenPlan(plan.id)}>
                计划 {plan.cur ? formatCur(plan.amount, plan.cur) : yuan(plan.amount)}
              </button>
            </>
          )}
          <div className="spacer" />
          <CurSwitch trip={trip} value={cur} onChange={setCur} />
        </div>
        <AmountInput cur={cur} value={amount} onChange={setAmount} inputRef={amountRef} rate={trip.rate} />

        <div className="form-2">
          <div>
            <label className="label">内容</label>
            <input className="field" placeholder="比如：一兰拉面" value={note} onChange={(e) => setNote(e.target.value)} />
          </div>
          <div>
            <label className="label">日期</label>
            <DateInput value={date} onChange={setDate} />
          </div>
        </div>

        <label className="label">分类</label>
        <CatGrid value={cat} onChange={setCat} />

        {plans.length > 0 && (
          <>
            <label className="label" style={{ marginTop: 16 }}>
              对应计划
            </label>
            <select className="field" value={pid} onChange={(e) => pickPlan(e.target.value)}>
              <option value="">计划外</option>
              {plans.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.title || category(p.category).label} · {p.cur ? formatCur(p.amount, p.cur) : yuan(p.amount)}
                </option>
              ))}
            </select>
          </>
        )}

        {group && (
          <div className="aa-box">
            <div className="aa-line">
              <span className="label">谁付的</span>
              <div className="chips">
                {members.map((m) => (
                  <button type="button" key={m.id} className={"chip-btn" + (payer === m.id ? " on" : "")} onClick={() => setPayer(m.id)}>
                    {m.name}
                  </button>
                ))}
              </div>
            </div>
            <div className="aa-line">
              <span className="label">怎么分</span>
              <div className="seg">
                <button type="button" className={mode === "equal" ? "on" : ""} onClick={() => setMode("equal")}>
                  均分
                </button>
                <button
                  type="button"
                  className={mode === "amount" ? "on" : ""}
                  onClick={() => {
                    // Start from the even split, so only the odd one out needs typing.
                    if (mode === "equal" && total && !Object.keys(custom).length) {
                      const s = cnySharesOf(total, "", 1, { mode: "equal", ids: split.mode === "equal" ? split.ids : [] });
                      setCustom(Object.fromEntries([...s].map(([k, v]) => [k, amountText(v)])));
                    }
                    setMode("amount");
                  }}
                >
                  按金额
                </button>
              </div>
            </div>
            {mode === "equal" ? (
              <div className="aa-line">
                <span className="label">谁参与</span>
                <div className="chips">
                  {members.map((m) => {
                    const on = ids.includes(m.id);
                    return (
                      <button
                        type="button"
                        key={m.id}
                        className={"chip-btn" + (on ? " on" : "")}
                        onClick={() => setIds(on ? ids.filter((x) => x !== m.id) : [...ids, m.id])}
                      >
                        {on && <Check size={12} />}
                        {m.name}
                        {on && shares?.get(m.id) !== undefined && <span className="chip-amt">{formatMoney(shares.get(m.id)!)}</span>}
                      </button>
                    );
                  })}
                </div>
              </div>
            ) : (
              <div className="aa-custom">
                {members.map((m) => (
                  <label key={m.id} className="aa-cell">
                    <span>{m.name}</span>
                    <input
                      className="field amt"
                      inputMode="decimal"
                      placeholder="0"
                      value={custom[m.id] ?? ""}
                      onChange={(e) => setCustom({ ...custom, [m.id]: e.target.value })}
                    />
                  </label>
                ))}
                {total ? (
                  <div className={"field-hint" + (customSum !== total ? " neg" : "")}>
                    已分 {cur ? formatCur(customSum, cur) : yuan(customSum)} / {cur ? formatCur(total, cur) : yuan(total)}
                    {customSum !== total &&
                      `，${customSum < total ? "还差" : "多了"} ${cur ? formatCur(Math.abs(total - customSum), cur) : yuan(Math.abs(total - customSum))}`}
                  </div>
                ) : null}
              </div>
            )}
          </div>
        )}

        <div className="tx-foot">
          {total && total > 0 ? (
            err ? (
              <span className="neg">{err}</span>
            ) : (
              <span>
                {group ? (mine ? `我的份额 ${yuan(mine)}` : "我不参与这笔") : `${yuan(mine)}`}
                {mine ? `，计入 ${Number(date.slice(5, 7))} 月支出` : "，不计入我的月度支出"}
                {date !== today() && ` · ${friendlyDate(date)}`}
              </span>
            )
          ) : null}
        </div>

        <div style={{ display: "flex", gap: 8, marginTop: 12 }}>
          <button type="submit" className="btn primary" disabled={!!err}>
            保存
          </button>
          {!id && (
            <button type="button" className="btn" disabled={!!err} onClick={() => void save(true)}>
              保存并继续
            </button>
          )}
        </div>
      </form>
    </FormPage>
  );
}
