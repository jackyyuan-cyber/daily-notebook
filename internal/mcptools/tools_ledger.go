package mcptools

import (
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"daily-notebook/internal/categories"
	"daily-notebook/internal/store"
)

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

var (
	keysNamed = categories.KeysNamed
	fullLabel = categories.FullLabel
)

func searchHits(hits []store.SearchHit) []any {
	out := make([]any, len(hits))
	for i, h := range hits {
		o := obj{{"type", h.Type}, {"id", h.ID}, {"title", h.Title}, {"snippet", h.Snippet}, {"date", h.Date}}
		if h.Type == "transaction" {
			o = append(o, kv{"category", h.Category})
		}
		out[i] = o
	}
	return out
}

// ---------- Todos ----------

var priorityLabels = []string{"无", "低", "中", "高"}

func todoOut(t *store.Todo) obj {
	label := strconv.FormatInt(t.Priority, 10)
	if t.Priority >= 0 && t.Priority < int64(len(priorityLabels)) {
		label = priorityLabels[t.Priority]
	}
	return obj{
		{"id", t.ID}, {"title", t.Title}, {"note", t.Note}, {"done", t.Done != 0}, {"due_date", t.DueDate},
		{"priority", t.Priority}, {"priority_label", label}, {"completed", stampPtr(t.CompletedAt)}, {"created", stamp(t.CreatedAt)},
	}
}

func (c *call) priority() (*int64, error) {
	p, err := c.a.optNum("priority")
	if err != nil || p == nil {
		return nil, err
	}
	if *p != 0 && *p != 1 && *p != 2 && *p != 3 {
		return nil, terr("priority 只能是 0（无）、1（低）、2（中）、3（高）")
	}
	v := int64(*p)
	return &v, nil
}

func todoTools() []*tool {
	return []*tool{
		{
			name:        "list_todos",
			title:       "列出待办",
			description: "列出待办。filter：today 今天及已过期未完成的，upcoming 以后到期的，all 全部未完成（默认），done 已完成（最近 200 条）。include_note_tasks 同时返回笔记里未勾选的任务清单项（只读，在笔记里修改）。",
			inputSchema: schema(obj{
				{"filter", sEnum([]string{"today", "upcoming", "all", "done"}, "默认 all")},
				{"include_note_tasks", sBool("同时返回笔记和日记里未勾选的 - [ ] 项")},
			}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				f, err := c.a.optStr("filter")
				if err != nil {
					return nil, err
				}
				filter := or(f, "all")
				if !slices.Contains([]string{"today", "upcoming", "all", "done"}, filter) {
					return nil, terr("filter 只能是 today、upcoming、all、done")
				}
				rows, err := c.st.ListTodos(store.TodoFilter(filter))
				if err != nil {
					return nil, err
				}
				todos := make([]any, len(rows))
				for i := range rows {
					todos[i] = todoOut(&rows[i])
				}
				withTasks, err := c.a.flag("include_note_tasks")
				if err != nil {
					return nil, err
				}
				if !withTasks {
					return obj{{"today", store.Today()}, {"todos", todos}}, nil
				}
				tasks, err := c.st.ListOpenTasks()
				if err != nil {
					return nil, err
				}
				nt := make([]any, len(tasks))
				for i, t := range tasks {
					nt[i] = obj{{"note_id", t.NoteID}, {"note_title", t.NoteTitle}, {"journal_date", t.JournalDate}, {"text", t.Text}}
				}
				return obj{{"today", store.Today()}, {"todos", todos}, {"note_tasks", nt}}, nil
			},
		},
		{
			name:        "save_todo",
			title:       "新建或修改待办",
			description: "不传 id 时新建待办（需要 title）；传 id 时只修改给出的字段，done=true 标记完成。",
			inputSchema: schema(obj{
				{"id", sStr("要修改的待办 id；不传则新建")},
				{"title", sStr("标题")},
				{"note", sStr("备注")},
				{"due_date", obj{{"type", []any{"string", "null"}}, {"pattern", dateReSource}, {"description", "截止日期 YYYY-MM-DD；null 清除"}}},
				{"priority", sInt("优先级：0 无，1 低，2 中，3 高", 0, 3)},
				{"done", sBool("是否已完成")},
			}),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				idP, err := c.a.optStr("id")
				if err != nil {
					return nil, err
				}
				title, err := c.a.optStr("title")
				if err != nil {
					return nil, err
				}
				hasDue := c.a.has("due_date")
				var due *string
				if hasDue {
					if due, err = c.a.nullable("due_date"); err != nil {
						return nil, err
					}
				}
				if due != nil && !dateRe.test(*due) {
					return nil, terr("due_date 应为 YYYY-MM-DD 格式的日期")
				}
				var patch store.TodoPatch
				if c.a.has("note") {
					note, err := c.a.optStr("note")
					if err != nil {
						return nil, err
					}
					n := or(note, "")
					patch.Note = &n
				}
				p, err := c.priority()
				if err != nil {
					return nil, err
				}
				patch.Priority = p
				done, err := c.a.optBool("done")
				if err != nil {
					return nil, err
				}
				created := false
				id := or(idP, "")
				if id == "" {
					if title == nil || jsTrim(*title) == "" {
						return nil, terr("新建待办需要 title")
					}
					if id, err = c.st.CreateTodo(jsTrim(*title), due); err != nil {
						return nil, err
					}
					created = true
				} else {
					t, err := c.st.GetTodo(id)
					if err != nil {
						return nil, err
					}
					if t == nil || (t.DeletedAt != nil && *t.DeletedAt != 0) {
						return nil, terr("没有 id 为 " + id + " 的待办")
					}
					if title != nil {
						tt := jsTrim(*title)
						if tt == "" {
							return nil, terr("标题不能为空")
						}
						patch.Title = &tt
					}
					if hasDue {
						if due == nil {
							patch.DueDate = store.Null[string]()
						} else {
							patch.DueDate = store.Some(*due)
						}
					}
				}
				if err := c.st.UpdateTodo(id, patch); err != nil {
					return nil, err
				}
				if done != nil {
					if err := c.st.SetTodoDone(id, *done); err != nil {
						return nil, err
					}
				}
				t, err := c.st.GetTodo(id)
				if err != nil {
					return nil, err
				}
				switch {
				case created:
					c.fx.say("新建了待办" + quoted(t.Title))
				case done != nil && *done:
					c.fx.say("完成了待办" + quoted(t.Title))
				default:
					c.fx.say("修改了待办" + quoted(t.Title))
				}
				return todoOut(t), nil
			},
		},
		{
			name:        "delete_todo",
			title:       "删除待办",
			description: "删除一条待办。",
			inputSchema: schema(obj{{"id", sStr("待办 id")}}, "id"),
			annotations: annRemove,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				t, err := c.st.GetTodo(id)
				if err != nil {
					return nil, err
				}
				if t == nil {
					return nil, terr("没有 id 为 " + id + " 的待办")
				}
				if err := c.st.DeleteTodo(id); err != nil {
					return nil, err
				}
				c.fx.say("删除了待办" + quoted(t.Title))
				return obj{{"id", id}, {"deleted", true}}, nil
			},
		},
	}
}

// ---------- Ledger ----------

var categorySep = mustRe(`\s*[·/／>]\s*`, "g")

// jsSplit is String.prototype.split with a regular expression that cannot
// match empty text.
func jsSplit(s string, re *jsRegex) []string {
	var out []string
	last := 0
	for i := 0; i < len(s); {
		m := re.execAt(s, i)
		if m == nil {
			break
		}
		if m[1] == m[0] {
			i = m[1] + 1
			continue
		}
		out = append(out, s[last:m[0]])
		last, i = m[1], m[1]
	}
	return append(out, s[last:])
}

func typeName(t string) string {
	if t == "expense" {
		return "支出"
	}
	return "收入"
}

// resolveCategory is a category from what an agent wrote: a key ("lunch"),
// a name ("午餐"), or "餐饮 · 午餐" / "餐饮/午餐". The type narrows names
// that both sides use.
func resolveCategory(input, typ string) (string, error) {
	s := jsTrim(input)
	if categories.OfType(s, typ) {
		return s, nil
	}
	groups := categories.Of(typ)
	var parts []string
	for _, p := range jsSplit(s, categorySep) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 2 {
		for _, g := range groups {
			if g.Label == parts[0] {
				for _, c := range g.Subs {
					if c.Label == parts[1] {
						return c.Key, nil
					}
				}
				break
			}
		}
	}
	for _, g := range groups {
		if g.Label == s {
			return g.Key, nil
		}
	}
	var subs []string
	for _, g := range groups {
		for _, c := range g.Subs {
			if c.Label == s {
				subs = append(subs, c.Key)
			}
		}
	}
	if len(subs) == 1 {
		return subs[0], nil
	}
	if len(subs) > 1 {
		labels := make([]string, len(subs))
		for i, k := range subs {
			labels[i] = fullLabel(k)
		}
		return "", terr("「" + s + "」有多个：" + strings.Join(labels, "、") + "，请写清楚")
	}
	var near []string
	for _, k := range keysNamed(s) {
		if categories.OfType(k, typ) {
			near = append(near, k)
		}
	}
	if len(near) == 1 {
		return near[0], nil
	}
	msg := "没有叫「" + s + "」的" + typeName(typ) + "分类"
	if len(near) > 0 {
		n := near[:min(8, len(near))]
		labels := make([]string, len(n))
		for i, k := range n {
			labels[i] = fullLabel(k)
		}
		msg += "，可能是：" + strings.Join(labels, "、")
	} else {
		msg += "，用 list_categories 查看"
	}
	return "", terr(msg)
}

// categoryFilter is the keys a category filter covers: a group brings its
// subcategories.
func categoryFilter(input string, typ *string) ([]string, error) {
	types := []string{"expense", "income"}
	if typ != nil && *typ != "" {
		types = []string{*typ}
	}
	for _, t := range types {
		if t != "expense" && t != "income" {
			continue // CATEGORIES[t] is undefined: resolving throws, and is skipped
		}
		key, err := resolveCategory(input, t)
		if err != nil {
			continue
		}
		if categories.IsGroup(key) {
			out := []string{key}
			for _, c := range categories.GroupOf(key).Subs {
				out = append(out, c.Key)
			}
			return out, nil
		}
		return []string{key}, nil
	}
	keys := keysNamed(input)
	if len(keys) == 0 {
		return nil, terr("没有叫「" + input + "」的分类，用 list_categories 查看")
	}
	return keys, nil
}

// txLike is a record for txOut.
type txLike struct {
	ID, Type, Category, Note, Date string
	Amount                         int64
	TripID, TripName               *string
	OrigAmount                     *int64
	Cur                            *string
	SubID, SubName                 *string
}

func txOut(t txLike) obj {
	o := obj{
		{"id", t.ID}, {"type", t.Type}, {"amount", money(t.Amount)}, {"category", t.Category},
		{"category_label", fullLabel(t.Category)}, {"note", t.Note}, {"date", t.Date},
	}
	if t.TripID != nil && *t.TripID != "" {
		o = append(o, kv{"trip_id", *t.TripID}, kv{"trip", t.TripName}, kv{"bill_total", moneyPtr(t.OrigAmount)}, kv{"bill_currency", curOrCNY(t.Cur)})
	}
	if t.SubID != nil && *t.SubID != "" {
		o = append(o, kv{"subscription_id", *t.SubID}, kv{"subscription", t.SubName})
	}
	return o
}

func curOrCNY(c *string) string {
	if c == nil || *c == "" {
		return "CNY"
	}
	return *c
}

func monthRange(m string) (string, string) { return m + "-01", m + "-31" }

func categoriesOut(t string) []any {
	gs := categories.Of(t)
	out := make([]any, len(gs))
	for i, g := range gs {
		subs := make([]any, len(g.Subs))
		for j, c := range g.Subs {
			subs[j] = obj{{"key", c.Key}, {"label", c.Label}}
		}
		out[i] = obj{{"key", g.Key}, {"label", g.Label}, {"subs", subs}}
	}
	return out
}

func scopeOf(daily bool) store.TxScope {
	if daily {
		return store.ScopeDaily
	}
	return store.ScopeAll
}

func ledgerTools() []*tool {
	return []*tool{
		{
			name:        "list_categories",
			title:       "列出记账分类",
			description: "列出记账分类：两级（大类和子类），每个都有 key 和名称。记账时 category 可以填 key 或名称。",
			inputSchema: schema(obj{{"type", sEnum([]string{"expense", "income"}, "只看支出或收入的分类")}}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				t, err := c.a.optStr("type")
				if err != nil {
					return nil, err
				}
				if t != nil && *t != "" {
					if *t != "expense" && *t != "income" {
						return nil, errors.New("type 只能是 expense 或 income")
					}
					return obj{{*t, categoriesOut(*t)}}, nil
				}
				return obj{{"expense", categoriesOut("expense")}, {"income", categoriesOut("income")}}, nil
			},
		},
		{
			name:        "list_transactions",
			title:       "查询账目",
			description: "查询记账流水，最新在前。金额单位为元。不给日期范围时默认本月。事项（旅行等）里的支出 amount 是我的份额，bill_total 是整单金额。",
			inputSchema: schema(obj{
				{"month", obj{{"type", "string"}, {"pattern", monthReSource}, {"description", "月份 YYYY-MM"}}},
				{"from", sDate("开始日期（含）")},
				{"to", sDate("结束日期（含）")},
				{"type", sEnum([]string{"expense", "income"}, "只看支出或收入")},
				{"category", sStr("分类 key 或名称；大类包含其子类")},
				{"trip_id", sStr("只看这个事项的")},
				{"exclude_trips", sBool("只看日常账目（不含事项）")},
				{"query", sStr("在备注里搜索")},
				{"limit", sInt("最多返回多少条，默认 200", 1, 2000)},
			}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				m, err := c.a.optMonth("month")
				if err != nil {
					return nil, err
				}
				from, err := c.a.optDate("from")
				if err != nil {
					return nil, err
				}
				to, err := c.a.optDate("to")
				if err != nil {
					return nil, err
				}
				if m != nil {
					f, t := monthRange(*m)
					from, to = &f, &t
				} else if (from == nil || *from == "") && (to == nil || *to == "") {
					f, t := monthRange(store.MonthOf(store.Today()))
					from, to = &f, &t
				}
				typ, err := c.a.optStr("type")
				if err != nil {
					return nil, err
				}
				cat, err := c.a.optStr("category")
				if err != nil {
					return nil, err
				}
				trip, err := c.a.optStr("trip_id")
				if err != nil {
					return nil, err
				}
				q := store.TxQuery{From: or(from, ""), To: or(to, ""), Type: store.TxType(or(typ, ""))}
				if cat != nil && *cat != "" {
					if q.Categories, err = categoryFilter(*cat, typ); err != nil {
						return nil, err
					}
				}
				if trip != nil && *trip != "" {
					q.Scope = store.ScopeTrip(*trip)
				} else {
					daily, err := c.a.flag("exclude_trips")
					if err != nil {
						return nil, err
					}
					q.Scope = scopeOf(daily)
				}
				text, err := c.a.optStr("query")
				if err != nil {
					return nil, err
				}
				q.Text = or(text, "")
				limit, err := c.a.optNum("limit")
				if err != nil {
					return nil, err
				}
				q.Limit = int(or(limit, 200))
				rows, err := c.st.QueryTransactions(q)
				if err != nil {
					return nil, err
				}
				var income, expense int64
				txs := make([]any, len(rows))
				for i, r := range rows {
					switch r.Type {
					case store.Income:
						income += r.Amount
					case store.Expense:
						expense += r.Amount
					}
					txs[i] = txOut(txLike{
						ID: r.ID, Type: string(r.Type), Category: r.Category, Note: r.Note, Date: r.Date, Amount: r.Amount,
						TripID: r.TripID, TripName: r.TripName, OrigAmount: r.OrigAmount, Cur: r.Cur, SubID: r.SubID, SubName: r.SubName,
					})
				}
				return obj{
					{"from", optP(from)}, {"to", optP(to)}, {"count", len(rows)},
					{"income", money(income)}, {"expense", money(expense)}, {"transactions", txs},
				}, nil
			},
		},
		{
			name:        "ledger_summary",
			title:       "月度收支统计",
			description: "某个月（默认本月）的收入、支出、结余、日均支出、与上月对比、按分类的支出构成，以及近几个月的收支趋势。金额单位为元。",
			inputSchema: schema(obj{
				{"month", obj{{"type", "string"}, {"pattern", monthReSource}, {"description", "月份 YYYY-MM，默认本月"}}},
				{"trend_months", sInt("趋势包含最近几个月，默认 6", 1, 36)},
				{"exclude_trips", sBool("只统计日常账目（不含事项）")},
			}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				mp, err := c.a.optMonth("month")
				if err != nil {
					return nil, err
				}
				today := store.Today()
				m := or(mp, store.MonthOf(today))
				daily, err := c.a.flag("exclude_trips")
				if err != nil {
					return nil, err
				}
				scope := scopeOf(daily)
				np, err := c.a.optNum("trend_months")
				if err != nil {
					return nil, err
				}
				n := int(or(np, 6))
				trend, err := c.st.MonthlyTotals(store.AddMonths(m, -(n-1)), m, scope)
				if err != nil {
					return nil, err
				}
				cur := store.MonthTotal{Month: m}
				for _, t := range trend {
					if t.Month == m {
						cur = t
						break
					}
				}
				pm := store.AddMonths(m, -1)
				prevRows, err := c.st.MonthlyTotals(pm, pm, scope)
				if err != nil {
					return nil, err
				}
				var prev store.MonthTotal
				if len(prevRows) > 0 {
					prev = prevRows[0]
				}
				cats, err := c.st.CategoryMonthly(m, m, scope)
				if err != nil {
					return nil, err
				}
				type subRow struct {
					key, label string
					amount     int64
					count      int64
				}
				type groupRow struct {
					key, label    string
					amount, count int64
					subs          []subRow
				}
				var groups []*groupRow
				byKey := map[string]*groupRow{}
				for _, ct := range cats {
					g := categories.GroupOf(ct.Category)
					row := byKey[g.Key]
					if row == nil {
						row = &groupRow{key: g.Key, label: g.Label}
						byKey[g.Key] = row
						groups = append(groups, row)
					}
					row.amount += ct.Total
					row.count += ct.Count
					label := categories.Get(ct.Category).Label
					if ct.Category == g.Key {
						label = "未细分"
					}
					row.subs = append(row.subs, subRow{ct.Category, label, ct.Total, ct.Count})
				}
				days := store.DaysInMonth(m)
				if m == store.MonthOf(today) {
					days, _ = strconv.Atoi(today[8:])
				}
				sort.SliceStable(groups, func(i, j int) bool { return groups[i].amount > groups[j].amount })
				byCat := make([]any, len(groups))
				for i, g := range groups {
					subs := g.subs
					sort.SliceStable(subs, func(i, j int) bool { return subs[i].amount > subs[j].amount })
					so := make([]any, len(subs))
					for j, s := range subs {
						so[j] = obj{{"key", s.key}, {"label", s.label}, {"amount", money(s.amount)}, {"count", s.count}}
					}
					share := 0.0
					if cur.Expense != 0 {
						share = jsRound(float64(g.amount)/float64(cur.Expense)*1000) / 10
					}
					byCat[i] = obj{{"key", g.key}, {"label", g.label}, {"amount", money(g.amount)}, {"count", g.count}, {"subs", so}, {"share", share}}
				}
				var trips any = undef
				if !daily {
					ts, err := c.st.TripsInMonth(m)
					if err != nil {
						return nil, err
					}
					out := make([]any, len(ts))
					for i, t := range ts {
						out[i] = obj{{"id", t.ID}, {"name", t.Name}, {"my_share", money(t.Total)}}
					}
					trips = out
				}
				tr := make([]any, len(trend))
				for i, t := range trend {
					tr[i] = obj{{"month", t.Month}, {"income", money(t.Income)}, {"expense", money(t.Expense)}}
				}
				return obj{
					{"month", m},
					{"income", money(cur.Income)},
					{"expense", money(cur.Expense)},
					{"balance", money(cur.Income - cur.Expense)},
					{"daily_average_expense", money(int64(jsRound(float64(cur.Expense) / float64(days))))},
					{"previous_month", obj{{"month", pm}, {"income", money(prev.Income)}, {"expense", money(prev.Expense)}}},
					{"by_category", byCat},
					{"trips", trips},
					{"trend", tr},
				}, nil
			},
		},
		{
			name:        "save_transaction",
			title:       "记一笔 / 修改账目",
			description: "不传 id 时记一笔新的收入或支出；传 id 时修改它（只传要改的字段）。amount 单位为元。category 填分类 key 或名称（如「午餐」「餐饮」「工资」）。事项里的支出请用 save_trip_expense。",
			inputSchema: schema(obj{
				{"id", sStr("要修改的账目 id；不传则新建")},
				{"type", sEnum([]string{"expense", "income"}, "支出或收入（新建时必填）")},
				{"amount", sNum("金额（元），正数")},
				{"category", sStr("分类 key 或名称（新建时必填）")},
				{"note", sStr("备注")},
				{"date", sDate("日期，默认今天")},
			}),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				idP, err := c.a.optStr("id")
				if err != nil {
					return nil, err
				}
				id := or(idP, "")
				var old *store.TransactionRow
				if id != "" {
					if old, err = c.st.GetTransaction(id); err != nil {
						return nil, err
					}
					if old == nil || (old.DeletedAt != nil && *old.DeletedAt != 0) {
						return nil, terr("没有 id 为 " + id + " 的账目")
					}
					if old.TripID != nil && *old.TripID != "" {
						return nil, terr("这是事项里的支出，请用 save_trip_expense 修改")
					}
				}
				tp, err := c.a.optStr("type")
				if err != nil {
					return nil, err
				}
				typ := ""
				if tp != nil {
					typ = *tp
				} else if old != nil {
					typ = string(old.Type)
				}
				if typ != "expense" && typ != "income" {
					return nil, terr("type 只能是 expense（支出）或 income（收入）")
				}
				amountP, err := c.a.optCents("amount")
				if err != nil {
					return nil, err
				}
				var amount int64
				if amountP != nil {
					amount = *amountP
				} else if old != nil {
					amount = old.Amount
				}
				if amount == 0 {
					return nil, terr("需要大于 0 的 amount")
				}
				catIn, err := c.a.optStr("category")
				if err != nil {
					return nil, err
				}
				cat := ""
				if catIn != nil {
					if cat, err = resolveCategory(*catIn, typ); err != nil {
						return nil, err
					}
				} else if old != nil {
					cat = old.Category
				}
				if cat == "" {
					return nil, terr("需要 category")
				}
				if catIn == nil && old != nil && typ != string(old.Type) {
					return nil, terr("改了收支类型，也请给出新的 category")
				}
				note, err := c.a.optStr("note")
				if err != nil {
					return nil, err
				}
				d, err := c.a.optDate("date")
				if err != nil {
					return nil, err
				}
				in := store.TxInput{Type: store.TxType(typ), Amount: amount, Category: cat}
				switch {
				case note != nil:
					in.Note = *note
				case old != nil:
					in.Note = old.Note
				}
				switch {
				case d != nil:
					in.Date = *d
				case old != nil:
					in.Date = old.Date
				default:
					in.Date = store.Today()
				}
				nid, err := c.st.SaveTransaction(in, id)
				if err != nil {
					return nil, err
				}
				verb := "记了"
				if id != "" {
					verb = "修改了"
				}
				c.fx.say(verb + "一笔" + typeName(typ) + "：" + fullLabel(cat) + " ¥" + fixed2(amount))
				var subID *string
				if old != nil {
					subID = old.SubID
				}
				return txOut(txLike{ID: nid, Type: typ, Amount: amount, Category: cat, Note: in.Note, Date: in.Date, SubID: subID}), nil
			},
		},
		{
			name:        "delete_transaction",
			title:       "删除账目",
			description: "删除一笔账目（包括事项里的支出）。",
			inputSchema: schema(obj{{"id", sStr("账目 id")}}, "id"),
			annotations: annRemove,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				t, err := c.st.GetTransaction(id)
				if err != nil {
					return nil, err
				}
				if t == nil {
					return nil, terr("没有 id 为 " + id + " 的账目")
				}
				if err := c.st.DeleteTransaction(id); err != nil {
					return nil, err
				}
				c.fx.say("删除了一笔账目：" + fullLabel(t.Category) + " ¥" + fixed2(t.Amount))
				return obj{{"id", id}, {"deleted", true}}, nil
			},
		},
	}
}
