import { useEffect, useMemo, useRef, useState } from "react";
import { ChartColumn, ChevronLeft, ChevronRight, ListFilter, Plane, Plus, Trash2, X } from "lucide-react";
import * as repo from "../../db/repo";
import { useUI } from "../../store/ui";
import { useAsync, useLoaded } from "../../lib/useAsync";
import { addMonths, daysInMonth, friendlyDate, monthLabel, monthOf, today, weekday } from "../../lib/date";
import { formatMoney, parseMoney, yuan } from "../../lib/money";
import { ColHeader, Empty, Tabs, useListKeys, useMenu } from "../../components/common";
import { toast, undoToast } from "../../components/Toast";
import { DateInput } from "../../components/DateInput";
import { exitRow } from "../../lib/motion";
import { CATEGORIES, category, fullLabel, groupOf, inCategory, ofType, unsorted } from "./categories";
import { CatPicker } from "./CatPicker";
import { CatIcon } from "./CatIcon";
import { LedgerViews, TripDetail, TripExpenseEditor, TripList } from "./Trips";
import { SubDetail, SubList } from "./Subscriptions";

function totals(txs: repo.Transaction[]) {
  let income = 0;
  let expense = 0;
  for (const t of txs) t.type === "income" ? (income += t.amount) : (expense += t.amount);
  return { income, expense, balance: income - expense };
}

export function LedgerList() {
  const view = useUI((s) => s.ledgerView);
  return view === "trips" ? <TripList /> : view === "subs" ? <SubList /> : <MonthList />;
}

const scopeKey = (s: repo.TxScope) => (typeof s === "object" ? s.trip : s);

function MonthList() {
  const { ledgerMonth, setLedgerMonth, txId, openTx, setQuickTxOpen, ledgerCat, setLedgerCat } = useUI();
  const scope = useUI((s) => s.ledgerScope);
  const setScope = useUI((s) => s.setLedgerScope);
  const all = useAsync(() => repo.listTransactions(ledgerMonth, scope), [ledgerMonth, scopeKey(scope)], []);
  const monthTrips = useAsync(() => repo.tripsInMonth(ledgerMonth), [ledgerMonth], []);
  const menu = useMenu();
  const scopeLabel =
    scope === "daily"
      ? "不含事项"
      : typeof scope === "object"
        ? (monthTrips.find((t) => t.id === scope.trip)?.name ?? "事项")
        : null;
  // The stats table can narrow the list to one category.
  const txs = ledgerCat ? all.filter((t) => inCategory(t.category, ledgerCat)) : all;
  const isCurrent = ledgerMonth === monthOf(today());

  const days = useMemo(() => {
    const m = new Map<string, repo.Transaction[]>();
    for (const t of txs) m.set(t.date, [...(m.get(t.date) ?? []), t]);
    return [...m];
  }, [txs]);

  useListKeys(
    txs.map((t) => t.id),
    txId,
    openTx,
  );

  return (
    <section className="col list-col">
      <ColHeader className="ledger-head">
        <div className="month-nav">
          <button className="icon-btn sm" onClick={() => setLedgerMonth(addMonths(ledgerMonth, -1))} title="上个月">
            <ChevronLeft size={15} />
          </button>
          <button
            className="col-title month-label"
            disabled={isCurrent}
            title={isCurrent ? undefined : "回到本月"}
            onClick={() => setLedgerMonth(monthOf(today()))}
          >
            {monthLabel(ledgerMonth)}
          </button>
          <button className="icon-btn sm" onClick={() => setLedgerMonth(addMonths(ledgerMonth, 1))} title="下个月">
            <ChevronRight size={15} />
          </button>
        </div>
        {!isCurrent && (
          <button className="btn ghost back-to-now" onClick={() => setLedgerMonth(monthOf(today()))}>
            本月
          </button>
        )}
        <button
          className={"icon-btn sm ledger-filter" + (scopeLabel ? " on" : "")}
          title="筛选：全部 / 不含事项 / 某个事项"
          onClick={(e) =>
            menu.openBelow(e.currentTarget, [
              { label: "全部记录", hint: scope === "all" ? "✓" : undefined, onClick: () => setScope("all") },
              { label: "不含事项", hint: scope === "daily" ? "✓" : undefined, onClick: () => setScope("daily") },
              ...(monthTrips.length ? [{ separator: true }] : []),
              ...monthTrips.map((t) => ({
                label: t.name,
                icon: Plane,
                hint: typeof scope === "object" && scope.trip === t.id ? "✓" : yuan0(t.total),
                onClick: () => setScope({ trip: t.id }),
              })),
            ])
          }
        >
          <ListFilter size={14} />
        </button>
        {menu.node}
        <button className="btn primary add-tx" onClick={() => setQuickTxOpen(true)} title="记一笔  ⌘⇧L">
          <Plus size={14} />
          <span className="add-tx-label">记一笔</span>
        </button>
      </ColHeader>
      <LedgerViews />
      <div className="scroll list-pad">
        {/* The totals live in the stats pane; this row brings it back. */}
        <button className={"list-row lg-overview" + (txId === null ? " active" : "")} onClick={() => openTx(null)}>
          <span className="lg-overview-ico">
            <ChartColumn size={14} />
          </span>
          <span className="row-title">概览</span>
        </button>

        {scopeLabel && (
          <div className="filter-chip">
            {typeof scope === "object" && <Plane size={12} />}
            {scopeLabel}
            <button className="icon-btn sm" title="清除筛选" onClick={() => setScope("all")}>
              <X size={12} />
            </button>
          </div>
        )}
        {ledgerCat && (
          <div className="filter-chip">
            <CatIcon cat={ledgerCat} size="xs" bare />
            {fullLabel(ledgerCat)}
            <button className="icon-btn sm" title="清除筛选" onClick={() => setLedgerCat(null)}>
              <X size={12} />
            </button>
          </div>
        )}
        {days.map(([date, items]) => {
          const d = totals(items);
          return (
            <div key={date}>
              <div className="list-section-label day-head">
                <span className="day-date">
                  {friendlyDate(date)} · {weekday(date)}
                </span>
                <span className="day-sums">
                  {d.expense > 0 && <span>支 {formatMoney(d.expense)}</span>}
                  {d.income > 0 && <span>收 {formatMoney(d.income)}</span>}
                </span>
              </div>
              {items.map((t) => {
                const c = category(t.category);
                return (
                  <button
                    key={t.id}
                    data-row-id={t.id}
                    className={"list-row tx-row" + (t.id === txId ? " active" : "")}
                    onClick={() => openTx(t.id)}
                  >
                    <CatIcon cat={t.category} />
                    <span className="tx-text">
                      <span className="row-title">{c.label}</span>
                      {t.note && <span className="tx-note">{t.note}</span>}
                      {t.trip_name && (
                        <span className="tx-trip" title={`事项：${t.trip_name}（我的份额）`}>
                          {t.trip_name}
                        </span>
                      )}
                      {t.sub_id && (
                        <span className="tx-trip" title={`订阅自动扣款${t.sub_name ? `：${t.sub_name}` : ""}`}>
                          订阅
                        </span>
                      )}
                    </span>
                    <span className={"tx-amount" + (t.type === "income" ? " pos" : "")}>
                      {t.type === "income" ? "+" : "-"}
                      {formatMoney(t.amount)}
                    </span>
                  </button>
                );
              })}
            </div>
          );
        })}
        {!all.length && <Empty title="没有记录" />}
      </div>
    </section>
  );
}

export function LedgerDetail() {
  const view = useUI((s) => s.ledgerView);
  return view === "trips" ? <TripDetail /> : view === "subs" ? <SubDetail /> : <MonthDetail />;
}

function MonthDetail() {
  const txId = useUI((s) => s.txId);
  const openTx = useUI((s) => s.openTx);
  // The shown record (or the stats) stays up until the next one has loaded.
  const loaded = useLoaded(txId ?? "", async () => ({
    txId,
    tx: txId && txId !== "new" ? ((await repo.getTransaction(txId)) ?? null) : null,
  }));
  const missing = !!loaded && loaded.value.txId !== null && loaded.value.txId !== "new" && !loaded.value.tx;
  useEffect(() => {
    if (missing) openTx(null);
  }, [missing, openTx]);

  if (!loaded) return txId ? <main className="col main-col" /> : <LedgerStats />;
  const { txId: shown, tx } = loaded.value;
  if (!shown || missing) return <LedgerStats />;
  if (tx?.trip_id) return <TripExpenseEditor key={loaded.key} txId={tx.id} tripId={tx.trip_id} />;
  return <TxForm key={loaded.key} id={shown === "new" ? undefined : shown} initial={tx ?? undefined} />;
}

function TxForm({ id, initial }: { id?: string; initial?: repo.Transaction }) {
  const { openTx, bump, ledgerMonth, setLedgerMonth } = useUI();
  const [type, setType] = useState<repo.TxType>(initial?.type ?? "expense");
  const [amount, setAmount] = useState(initial ? (initial.amount / 100).toFixed(2).replace(/\.00$/, "") : "");
  const [cat, setCat] = useState(initial?.category ?? "food");
  const [note, setNote] = useState(initial?.note ?? "");
  const [date, setDate] = useState(
    () => initial?.date ?? (ledgerMonth === monthOf(today()) ? today() : `${ledgerMonth}-01`),
  );
  const amountRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    amountRef.current?.focus();
  }, []);

  const cents = parseMoney(amount);
  const valid = cents !== null && cents > 0;

  const save = async (again = false) => {
    if (!valid) return amountRef.current?.focus();
    await repo.saveTransaction({ type, amount: cents!, category: cat, note: note.trim(), date }, id);
    if (monthOf(date) !== ledgerMonth) setLedgerMonth(monthOf(date));
    bump();
    if (again) {
      toast(`已记录${type === "income" ? "收入" : "支出"} ${yuan(cents!)}`);
      setAmount("");
      setNote("");
      amountRef.current?.focus();
    } else {
      openTx(null);
    }
  };

  const switchType = (t: repo.TxType) => {
    setType(t);
    if (!ofType(cat, t)) setCat(CATEGORIES[t][0]!.key);
  };

  return (
    <main className="col main-col">
      <ColHeader className="ledger-head">
        <span className="col-title">{id ? "编辑记录" : "记一笔"}</span>
        <div className="spacer" />
        {id && (
          <button
            className="icon-btn"
            title="删除"
            onClick={async () => {
              await exitRow(id);
              await repo.deleteTransaction(id);
              openTx(null);
              bump();
              undoToast("已删除记录", async () => {
                await repo.restoreTransaction(id);
                useUI.getState().bump();
              });
            }}
          >
            <Trash2 size={15} />
          </button>
        )}
        <button className="icon-btn" title="关闭" onClick={() => openTx(null)}>
          <X size={16} />
        </button>
      </ColHeader>
      <div className="scroll">
        <form
          className="doc tx-form"
          style={{ maxWidth: 560 }}
          onSubmit={(e) => {
            e.preventDefault();
            void save(false);
          }}
        >
          {initial?.sub_id && (
            <div className="tx-sub-hint">
              订阅自动记的扣款，改动只影响这一笔 ·{" "}
              <button
                type="button"
                className="link-btn"
                onClick={() => {
                  const ui = useUI.getState();
                  ui.setLedgerView("subs");
                  ui.openSub(initial.sub_id);
                }}
              >
                查看订阅
              </button>
            </div>
          )}
          <Tabs
            value={type}
            onChange={switchType}
            items={[
              { key: "expense", label: "支出" },
              { key: "income", label: "收入" },
            ]}
          />

          <div className="amount-input">
            <span className="currency">¥</span>
            <input
              ref={amountRef}
              inputMode="decimal"
              placeholder="0.00"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
          </div>

          <label className="label">分类</label>
          <CatPicker type={type} value={cat} onChange={setCat} />

          <div style={{ display: "grid", gridTemplateColumns: "160px 1fr", gap: 12, marginTop: 16 }}>
            <div>
              <label className="label">日期</label>
              <DateInput value={date} onChange={setDate} />
            </div>
            <div>
              <label className="label">备注</label>
              <input
                className="field"
                placeholder="比如：和朋友吃火锅"
                value={note}
                onChange={(e) => setNote(e.target.value)}
              />
            </div>
          </div>

          <div style={{ display: "flex", gap: 8, marginTop: 24 }}>
            <button type="submit" className="btn primary" disabled={!valid}>
              保存
            </button>
            {!id && (
              <button type="button" className="btn" disabled={!valid} onClick={() => void save(true)}>
                保存并继续
              </button>
            )}
          </div>
        </form>
      </div>
    </main>
  );
}

/** A small trend line; the last point (the month in view) gets a dot. */
function Spark({ values, w = 72, h = 18 }: { values: number[]; w?: number; h?: number }) {
  if (values.length < 2) return null;
  const max = Math.max(...values, 1);
  const min = Math.min(...values);
  const pts = values.map((v, i) => [
    (i * (w - 4)) / (values.length - 1) + 2,
    h - 3 - ((v - min) / (max - min || 1)) * (h - 6),
  ]);
  const last = pts[pts.length - 1]!;
  return (
    <svg className="spark" width={w} height={h} aria-hidden>
      <path d={"M" + pts.map((p) => `${p[0]!.toFixed(1)} ${p[1]!.toFixed(1)}`).join("L")} />
      <circle cx={last[0]} cy={last[1]} r={2} />
    </svg>
  );
}

/**
 * The bar scale: the largest day, unless one or two big days (rent, a trip)
 * would flatten the rest; then the scale stops at a typical high day and
 * those bars are cut with their amount written on top.
 */
function barScale(daily: number[]): number {
  const spent = daily.filter((v) => v > 0).sort((a, b) => a - b);
  if (!spent.length) return 1;
  const max = spent[spent.length - 1]!;
  const p80 = spent[Math.floor((spent.length - 1) * 0.8)]!;
  if (spent.length >= 4 && max > p80 * 3) return niceCeil(p80 * 1.5);
  return niceCeil(max);
}

/** Rounds up to 1, 2 or 5 × a power of ten (in yuan), so gridlines read cleanly. */
function niceCeil(cents: number): number {
  const y = Math.max(cents / 100, 1);
  const p = 10 ** Math.floor(Math.log10(y));
  const step = [1, 2, 5, 10].find((m) => m * p >= y)!;
  return step * p * 100;
}

const yuan0 = (cents: number) => (cents < 0 ? "-" : "") + "¥" + Math.round(Math.abs(cents) / 100).toLocaleString("zh-CN");

function LedgerStats() {
  const month = useUI((s) => s.ledgerMonth);
  const ledgerCat = useUI((s) => s.ledgerCat);
  const setLedgerCat = useUI((s) => s.setLedgerCat);
  const setLedgerMonth = useUI((s) => s.setLedgerMonth);
  const setQuickTxOpen = useUI((s) => s.setQuickTxOpen);
  const scope = useUI((s) => s.ledgerScope);
  const from = addMonths(month, -5);
  const sk = scopeKey(scope);
  const txs = useAsync(() => repo.listTransactions(month, scope), [month, sk], []);
  const trend = useAsync(() => repo.monthlyTotals(from, month, scope), [month, sk], []);
  const catHist = useAsync(() => repo.categoryMonthly(from, month, scope), [month, sk], []);
  const [hoverDay, setHoverDay] = useState<number | null>(null);
  const sum = totals(txs);
  const t = today();
  const isCurrent = month === monthOf(t);

  const daily = useMemo(() => {
    const arr = Array<number>(daysInMonth(month)).fill(0);
    for (const x of txs) if (x.type === "expense") arr[Number(x.date.slice(8)) - 1]! += x.amount;
    return arr;
  }, [txs, month]);

  const monthKeys = Array.from({ length: 6 }, (_, i) => addMonths(month, i - 5));
  const months = monthKeys.map((m) => trend.find((r) => r.month === m) ?? { month: m, income: 0, expense: 0 });
  const prev = months[4]!;

  // Totals per group, and per key inside each group (a group's own key is its 未细分 part).
  const { cats, subsOf } = useMemo(() => {
    type Row = { total: number; count: number; hist: number[] };
    const add = (rows: Map<string, Row>, key: string, r: (typeof catHist)[number]) => {
      const row = rows.get(key) ?? { total: 0, count: 0, hist: Array<number>(6).fill(0) };
      const i = monthKeys.indexOf(r.month);
      if (i >= 0) row.hist[i]! += r.total;
      if (r.month === month) {
        row.total += r.total;
        row.count += r.count;
      }
      rows.set(key, row);
    };
    const groups = new Map<string, Row>();
    const subs = new Map<string, Map<string, Row>>();
    for (const r of catHist) {
      const g = groupOf(r.category).key;
      add(groups, g, r);
      if (!subs.has(g)) subs.set(g, new Map());
      add(subs.get(g)!, r.category, r);
    }
    const ranked = (rows: Map<string, Row>) =>
      [...rows].filter(([, r]) => r.total > 0).sort((a, b) => b[1].total - a[1].total);
    return {
      cats: ranked(groups),
      subsOf: (g: string) => {
        const rows = ranked(subs.get(g) ?? new Map());
        // Only worth a breakdown once something in the group was narrowed down.
        return rows.length === 1 && rows[0]![0] === g ? [] : rows;
      },
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [catHist, month]);
  const openGroup = ledgerCat ? groupOf(ledgerCat).key : null;

  if (!txs.length && !trend.some((r) => r.income || r.expense)) {
    // The list says there is nothing; here, only the way to add something.
    return (
      <main className="col main-col">
        <ColHeader className="ledger-head">
          <span className="col-title">{monthLabel(month)}</span>
        </ColHeader>
        <div className="empty">
          <button className="btn primary" onClick={() => setQuickTxOpen(true)} title="⌘⇧L">
            <Plus size={14} /> 记一笔
          </button>
        </div>
      </main>
    );
  }

  const days = daily.length;
  const elapsed = isCurrent ? Number(t.slice(8)) : days;
  const scale = barScale(daily);
  const capped = daily.some((v) => v > scale);
  const maxCat = cats[0]?.[1].total ?? 1;
  const change = prev.expense ? ((sum.expense - prev.expense) / prev.expense) * 100 : null;

  return (
    <main className="col main-col">
      <ColHeader className="ledger-head">
        <span className="col-title">{monthLabel(month)}</span>
        <span className="col-count lg-count">
          {isCurrent ? `截至 ${t.slice(5)} · ` : ""}
          {txs.length} 笔{scope === "daily" ? " · 不含事项" : typeof scope === "object" ? " · 仅事项" : ""}
        </span>
      </ColHeader>
      <div className="scroll lg">
        <div className="lg-sum">
          <div>
            <div className="k">收入</div>
            <div className="v pos">{yuan(sum.income)}</div>
          </div>
          <div>
            <div className="k">支出</div>
            <div className="v">{yuan(sum.expense)}</div>
          </div>
          <div>
            <div className="k">结余</div>
            <div className={"v" + (sum.balance < 0 ? " neg" : "")}>{yuan(sum.balance)}</div>
          </div>
          <div>
            <div className="k">日均支出</div>
            <div className="v">{yuan(Math.round(sum.expense / Math.max(elapsed, 1)))}</div>
          </div>
          <div>
            <div className="k">支出比上月</div>
            <div className="v">{change === null ? "–" : `${change > 0 ? "+" : ""}${change.toFixed(1)}%`}</div>
          </div>
        </div>

        <div className="lg-sec">
          <h2>每日支出</h2>
          <span>
            {hoverDay !== null
              ? `${Number(month.slice(5))}月${hoverDay + 1}日 · ${yuan(daily[hoverDay]!)}`
              : capped
                ? ""
                : `最高 ${yuan(Math.max(...daily))}`}
          </span>
        </div>
        <div className="dbars" onMouseLeave={() => setHoverDay(null)}>
          <div className="grid" style={{ bottom: "50%" }}>
            <span>{Math.round(scale / 200)}</span>
          </div>
          <div className="grid" style={{ top: 0 }}>
            <span>{Math.round(scale / 100)}</span>
          </div>
          {daily.map((v, i) => {
            const cap = v > scale;
            const date = `${month}-${String(i + 1).padStart(2, "0")}`;
            return (
              <div
                key={i}
                className={"db" + (date === t ? " today" : "") + (cap ? " cap" : "") + (date > t ? " future" : "")}
                onMouseEnter={() => setHoverDay(i)}
              >
                <i style={{ height: `${v ? Math.max(2, (Math.min(v, scale) / scale) * 100) : 0}%` }} />
                {cap && <span className="cv">{yuan0(v)}</span>}
              </div>
            );
          })}
        </div>
        <div className="dbars-x">
          {daily.map((_, i) => (
            <span key={i}>{i === 0 || (i + 1) % 5 === 0 ? i + 1 : ""}</span>
          ))}
        </div>

        <div className="lg-cols">
          <div>
            <div className="lg-sec">
              <h2>支出分类</h2>
            </div>
            <table className="dtab">
              <thead>
                <tr>
                  <th>分类</th>
                  <th className="r">金额</th>
                  <th>占比</th>
                  <th className="r">笔数</th>
                  <th className="r">6 个月</th>
                </tr>
              </thead>
              <tbody>
                {cats.flatMap(([key, r]) => {
                  const c = category(key);
                  // Clicking a sub again goes back to the whole group; the group again clears it.
                  const row = (k: string, x: typeof r, sub: boolean) => (
                    <tr
                      key={k}
                      className={"hv" + (sub ? " sub" : "") + (ledgerCat === k ? " on" : "")}
                      title={ledgerCat === k ? "取消筛选" : "筛选流水"}
                      onClick={() => setLedgerCat(ledgerCat === k ? (sub ? key : null) : k)}
                    >
                      <td>
                        <span className="dcat">
                          <CatIcon cat={sub && k.startsWith("=") ? key : k} size="xs" />
                          {sub ? (k.startsWith("=") ? "未细分" : category(k).label) : c.label}
                        </span>
                      </td>
                      <td className="r num">{yuan(x.total)}</td>
                      <td>
                        <span className="share">
                          <i style={{ width: Math.max(2, (x.total / maxCat) * 64) }} />
                          {((x.total / Math.max(sum.expense, 1)) * 100).toFixed(1)}%
                        </span>
                      </td>
                      <td className="r num dim">{x.count}</td>
                      <td className="r">
                        <Spark values={x.hist} />
                      </td>
                    </tr>
                  );
                  return [row(key, r, false), ...(openGroup === key ? subsOf(key).map(([k, x]) => row(k === key ? unsorted(key) : k, x, true)) : [])];
                })}
                {!cats.length && (
                  <tr>
                    <td colSpan={5} className="dim">
                      没有支出
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
          <div>
            <div className="lg-sec">
              <h2>近 6 个月</h2>
            </div>
            <table className="dtab">
              <thead>
                <tr>
                  <th>月份</th>
                  <th className="r">收入</th>
                  <th className="r">支出</th>
                  <th className="r">结余</th>
                </tr>
              </thead>
              <tbody>
                {months
                  .slice()
                  .reverse()
                  .map((m) => (
                    <tr
                      key={m.month}
                      className={"hv" + (m.month === month ? " on" : "")}
                      onClick={() => setLedgerMonth(m.month)}
                    >
                      <td className="num">{m.month}</td>
                      <td className="r num pos">{yuan0(m.income)}</td>
                      <td className="r num">{yuan0(m.expense)}</td>
                      <td className={"r num" + (m.income - m.expense < 0 ? " neg" : "")}>
                        {yuan0(m.income - m.expense)}
                      </td>
                    </tr>
                  ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </main>
  );
}
