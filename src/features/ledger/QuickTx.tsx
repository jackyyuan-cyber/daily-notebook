import { useMemo, useRef, useState } from "react";
import { Plane, X } from "lucide-react";
import * as repo from "../../db/repo";
import { useUI } from "../../store/ui";
import { useAsync } from "../../lib/useAsync";
import { friendlyDate, monthOf, parseDay, today } from "../../lib/date";
import { parseMoney, yuan } from "../../lib/money";
import { cnySharesOf, currency, formatCur, ME, parseMembers, toCny, type Split } from "../../lib/split";
import { undoToast } from "../../components/Toast";
import { CATEGORIES, category, fullLabel, groupOf, isGroup, ofType, searchCategories, type Category } from "./categories";
import { matchTrips, mentionIn } from "./mention";
import { CatIcon } from "./CatIcon";

/**
 * ⌘⇧L: one line, Tab through 金额 → 分类 → 日期 → 备注, ↵ to save.
 * A leading "+" makes it income; "@东京" in the note files it under a trip
 * (paid by me, split evenly among its members).
 */
export function QuickTx() {
  const { setQuickTxOpen, bump } = useUI();
  const trips = useAsync(() => repo.listTrips(), [], [] as repo.TripSummary[]);
  // On a trip's page, a new record most likely belongs to that trip.
  const [tripId, setTripId] = useState<string | null>(() => {
    const ui = useUI.getState();
    return ui.section === "ledger" && ui.ledgerView === "trips" && ui.tripId !== "new" ? ui.tripId : null;
  });
  const trip = trips.find((t) => t.id === tripId) ?? null;
  // Typed in the trip's currency unless switched to CNY.
  const [inCny, setInCny] = useState(false);
  const cur = trip?.cur && !inCny ? trip.cur : "";
  const [noteFocus, setNoteFocus] = useState(false);
  const [tripIndex, setTripIndex] = useState(0);
  const noteRef = useRef<HTMLInputElement>(null);
  const [amount, setAmount] = useState("");
  const [catQuery, setCatQuery] = useState("");
  const [catKey, setCatKey] = useState<string | null>(null);
  const [catIndex, setCatIndex] = useState(0);
  const [catOpen, setCatOpen] = useState(false);
  const [dateText, setDateText] = useState("今天");
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);
  const amountRef = useRef<HTMLInputElement>(null);

  const income = amount.trim().startsWith("+");
  const cents = parseMoney(amount.trim().replace(/^[+-]/, ""));
  const type: repo.TxType = income ? "income" : "expense";
  // Typing "cy" lists 餐饮 and its subs; "wc" goes straight to 午餐/晚餐.
  const options = useMemo(() => searchCategories(type, catQuery), [type, catQuery]);
  const picked = catKey && ofType(catKey, type) ? category(catKey) : null;
  const date = parseDay(dateText);

  const mention = mentionIn(note);
  const tripOptions = mention ? matchTrips(trips.filter((t) => !t.archived), mention.query) : [];
  const tripOpen = noteFocus && !!mention;
  const members = trip ? [ME, ...parseMembers(trip.members).map((m) => m.id)] : [ME];
  const split: Split = { mode: "equal", ids: members };
  const mine = trip && cents ? (cnySharesOf(cents, cur, trip.rate, split).get(ME) ?? 0) : 0;

  const pickTrip = (t: repo.TripSummary) => {
    setTripId(t.id);
    setInCny(false);
    setNote(mention?.rest ?? note);
    setTripIndex(0);
    setError(null);
  };

  const close = () => setQuickTxOpen(false);

  const save = async (again: boolean) => {
    if (cents === null || cents <= 0) return fail("金额要大于 0，最多两位小数", amountRef.current);
    const cat: Category = picked ?? options[0] ?? CATEGORIES[type].at(-1)!;
    if (!date) return fail("日期认不出来，试试 今天、昨天、11-28");
    // An @token left unpicked goes to its first match, like the category filter.
    const toTrip = trip ?? (mention && mention.query ? tripOptions[0] : undefined) ?? null;
    const text = (toTrip && !trip ? mention!.rest : note).trim();
    if (toTrip && income) return fail("事项只记支出，去掉开头的 +", amountRef.current);
    const tripCur = toTrip?.cur && !(trip && inCny) ? toTrip.cur : "";
    const id = toTrip
      ? await repo.saveTripExpense({
          trip_id: toTrip.id,
          plan_id: null,
          category: cat.key,
          note: text,
          date,
          cur: tripCur,
          orig_amount: cents,
          payer: ME,
          split: { mode: "equal", ids: [ME, ...parseMembers(toTrip.members).map((m) => m.id)] },
        })
      : await repo.saveTransaction({ type, amount: cents, category: cat.key, note: text, date });
    const ui = useUI.getState();
    if (ui.section === "ledger" && monthOf(date) !== ui.ledgerMonth) ui.setLedgerMonth(monthOf(date));
    bump();
    const amountLabel = toTrip ? `-${tripCur ? formatCur(cents, tripCur) : yuan(cents)}` : `${income ? "+" : "-"}${yuan(cents)}`;
    undoToast(
      `已记 ${toTrip ? `${toTrip.name} · ` : ""}${fullLabel(cat.key)} ${amountLabel}${date !== today() ? ` · ${friendlyDate(date)}` : ""}`,
      async () => {
        await repo.deleteTransaction(id);
        useUI.getState().bump();
      },
    );
    if (!again) return close();
    // Another record for the same trip is the likely next one.
    if (toTrip && !trip) setTripId(toTrip.id);
    setAmount("");
    setNote("");
    setCatKey(null);
    setCatQuery("");
    amountRef.current?.focus();
  };

  const fail = (msg: string, el?: HTMLElement | null) => {
    setError(msg);
    el?.focus();
  };

  const onKey = (e: React.KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === "Escape") {
      e.preventDefault();
      if (catOpen) setCatOpen(false);
      else if (tripOpen) setNote(mention!.rest);
      else close();
    }
    const picking =
      e.target instanceof HTMLInputElement &&
      ((catOpen && e.target.name === "cat") || (tripOpen && tripOptions.length > 0 && e.target.name === "note"));
    if (e.key === "Enter" && !picking) {
      e.preventDefault();
      void save(e.shiftKey);
    }
  };

  const pickCat = (c: Category) => {
    setCatKey(c.key);
    setCatQuery(c.label);
    setCatOpen(false);
  };

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && close()}>
      <div className="quicktx" onKeyDown={onKey}>
        <div className="qt-row">
          <label className="qt-field qt-amount">
            <span className="qt-label">
              {income ? "收入" : "支出"}
              {trip?.cur && (
                <button
                  type="button"
                  className="qt-cur"
                  title="切换币种"
                  tabIndex={-1}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => setInCny(!inCny)}
                >
                  {currency(cur).label} ⇄
                </button>
              )}
            </span>
            <input
              ref={amountRef}
              autoFocus
              inputMode="decimal"
              title="+ 开头记为收入"
              placeholder={cur && currency(cur).whole ? "0" : "0.00"}
              value={amount}
              onChange={(e) => {
                setError(null);
                // Keep at most two decimals as you type.
                const v = e.target.value.replace(/[^\d.+-]/g, "");
                if (/^[+-]?\d*(\.\d{0,2})?$/.test(v)) setAmount(v);
              }}
            />
          </label>
          <label className="qt-field qt-cat">
            <span className="qt-label">分类</span>
            <input
              name="cat"
              placeholder={options[0]?.label ?? "分类"}
              value={catQuery}
              onFocus={() => setCatOpen(true)}
              onBlur={() => {
                setTimeout(() => setCatOpen(false), 120);
                // Leaving with a filter picks its first match.
                if (!picked && options[0] && catQuery) pickCat(options[catIndex] ?? options[0]);
              }}
              onChange={(e) => {
                setCatQuery(e.target.value);
                setCatKey(null);
                setCatIndex(0);
                setCatOpen(true);
              }}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing) return;
                if (e.key === "ArrowDown") {
                  e.preventDefault();
                  setCatIndex((i) => Math.min(i + 1, options.length - 1));
                }
                if (e.key === "ArrowUp") {
                  e.preventDefault();
                  setCatIndex((i) => Math.max(i - 1, 0));
                }
                if ((e.key === "Enter" || e.key === "Tab") && catOpen && options[catIndex]) {
                  pickCat(options[catIndex]!);
                  if (e.key === "Enter") e.preventDefault();
                }
              }}
            />
            {catOpen && (
              <div className="qt-cats">
                {options.map((c, i) => {
                  const sub = !isGroup(c.key);
                  const underGroup = sub && options.some((o) => o.key === c.group);
                  return (
                    <button
                      key={c.key}
                      type="button"
                      ref={i === catIndex ? (el) => el?.scrollIntoView({ block: "nearest" }) : undefined}
                      className={"qt-cat-opt" + (underGroup ? " sub" : "") + (i === catIndex ? " active" : "")}
                      onMouseDown={(e) => {
                        e.preventDefault();
                        pickCat(c);
                      }}
                    >
                      <CatIcon cat={c.key} size="xs" />
                      {c.label}
                      {sub && !underGroup && (
                        <span className="qt-group">{groupOf(c.key).label}</span>
                      )}
                      <span className="qt-py">{c.py.split(" ")[0]}</span>
                    </button>
                  );
                })}
                {!options.length && <div className="qt-none">没有这个分类</div>}
              </div>
            )}
          </label>
          <label className="qt-field qt-date">
            <span className="qt-label">日期</span>
            <input
              value={dateText}
              onChange={(e) => {
                setError(null);
                setDateText(e.target.value);
              }}
            />
          </label>
          <label className="qt-field qt-note">
            <span className="qt-label">备注</span>
            <span className="qt-note-line">
              {trip && (
                <span className="qt-trip" title="记到这个事项（我付，所有成员均分）">
                  <Plane size={12} />
                  {trip.name}
                  <button
                    type="button"
                    title="不记到事项（备注为空时按 ⌫）"
                    tabIndex={-1}
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => setTripId(null)}
                  >
                    <X size={10} />
                  </button>
                </span>
              )}
              <input
                ref={noteRef}
                name="note"
                placeholder={trip ? "可不填" : "可不填，@ 记到事项"}
                value={note}
                onFocus={() => setNoteFocus(true)}
                onBlur={() => setTimeout(() => setNoteFocus(false), 120)}
                onChange={(e) => {
                  setNote(e.target.value);
                  setTripIndex(0);
                }}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing) return;
                  if (e.key === "Backspace" && trip && !note) setTripId(null);
                  if (!tripOpen || !tripOptions.length) return;
                  if (e.key === "ArrowDown") {
                    e.preventDefault();
                    setTripIndex((i) => Math.min(i + 1, tripOptions.length - 1));
                  }
                  if (e.key === "ArrowUp") {
                    e.preventDefault();
                    setTripIndex((i) => Math.max(i - 1, 0));
                  }
                  if (e.key === "Enter" || e.key === "Tab") {
                    e.preventDefault();
                    pickTrip(tripOptions[tripIndex] ?? tripOptions[0]!);
                  }
                }}
              />
            </span>
            {tripOpen && (
              <div className="qt-cats">
                {tripOptions.map((t, i) => (
                  <button
                    key={t.id}
                    type="button"
                    className={"qt-cat-opt" + (i === tripIndex ? " active" : "")}
                    onMouseDown={(e) => {
                      e.preventDefault();
                      pickTrip(t);
                      noteRef.current?.focus();
                    }}
                  >
                    <Plane size={12} />
                    {t.name}
                    <span className="qt-py">{t.cur ? currency(t.cur).label : ""}</span>
                  </button>
                ))}
                {!tripOptions.length && <div className="qt-none">没有这个事项，会当作普通备注</div>}
              </div>
            )}
          </label>
        </div>
        <div className="qt-foot">
          {error ? (
            <span className="qt-error">{error}</span>
          ) : (
            <span className="qt-preview">
              {[
                cents
                  ? `${income ? "+" : "-"}${cur ? formatCur(cents, cur) : yuan(cents)}${cur ? ` ≈ ${yuan(toCny(cents, cur, trip!.rate))}` : ""}`
                  : trip && `记到 ${trip.name}`,
                fullLabel((picked ?? options[0])?.key ?? "other"),
                date ? friendlyDate(date) : "日期无效",
                trip && cents && !income && members.length > 1 && `${members.length} 人均分，我的份额 ${yuan(mine)}`,
              ]
                .filter(Boolean)
                .join(" · ")}
            </span>
          )}
          <span className="spacer" />
          <span>
            <kbd>↵</kbd> 保存
          </span>
          <span>
            <kbd>⇧↵</kbd> 再记一笔
          </span>
        </div>
      </div>
    </div>
  );
}
