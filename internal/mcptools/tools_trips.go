package mcptools

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"daily-notebook/internal/store"
)

// ---------- Subscriptions ----------

func (c *call) liveSub(id string) (*store.Subscription, error) {
	s, err := c.st.GetSubscription(id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, terr("没有 id 为 " + id + " 的订阅，用 list_subscriptions 查看")
	}
	return s, nil
}

// subOut is a subscription for the agent; money in CNY yuan, plus the
// original when it is charged in a foreign currency. sum is nil for a
// subscription read without its charges' totals.
func subOut(s store.Subscription, sum *store.SubscriptionSummary, t string) obj {
	cny := store.ToCny(s.Amount, s.Cur, s.Rate)
	cy := s.Cycle()
	o := obj{{"id", s.ID}, {"name", s.Name}, {"amount", money(cny)}}
	if s.Cur != "" {
		o = append(o, kv{"original_amount", money(s.Amount)}, kv{"currency", s.Cur}, kv{"rate", s.Rate})
	}
	var next any
	if s.EndDate == nil || *s.EndDate == "" {
		last := ""
		if sum != nil && sum.LastDate != nil {
			last = *sum.LastDate
		}
		next = store.UpcomingCharge(s.StartDate, cy, t, last)
	}
	var count, paid any = undef, undef
	if sum != nil {
		count, paid = sum.Count, money(sum.Paid)
	}
	var note any = undef
	if s.Note != "" {
		note = s.Note
	}
	return append(o,
		kv{"cycle", store.CycleLabel(cy)},
		kv{"unit", string(s.Unit)},
		kv{"every", s.Every},
		kv{"category", s.Category},
		kv{"category_label", fullLabel(s.Category)},
		kv{"per_month", money(store.MonthlyCost(cny, cy))},
		kv{"per_year", money(store.YearlyCost(cny, cy))},
		kv{"start_date", s.StartDate},
		kv{"next_charge", next},
		kv{"stopped_on", s.EndDate},
		kv{"charges_recorded", count},
		kv{"paid_total", paid},
		kv{"note", note},
	)
}

var units = map[string]store.CycleUnit{"week": store.UnitWeek, "month": store.UnitMonth, "year": store.UnitYear}

var cnyRe = regexp.MustCompile(`(?i)^(cny|rmb)$`)

// curCode is a subscription's currency from what an agent wrote; nil when absent.
func curCode(input *string) (*string, error) {
	if input == nil {
		return nil, nil
	}
	s := jsTrim(*input)
	empty := ""
	if s == "" || cnyRe.MatchString(s) || s == "人民币" {
		return &empty, nil
	}
	for _, x := range store.Currencies {
		if x.Code == strings.ToUpper(s) || x.Label == s {
			code := x.Code
			return &code, nil
		}
	}
	list := make([]string, len(store.Currencies))
	for i, x := range store.Currencies {
		list[i] = x.Code + "（" + x.Label + "）"
	}
	return nil, terr("不支持的币种「" + s + "」，可用：" + strings.Join(list, "、"))
}

func currencyCodes() string {
	codes := make([]string, len(store.Currencies))
	for i, x := range store.Currencies {
		codes[i] = x.Code
	}
	return strings.Join(codes, " ")
}

type chargeLine struct {
	ID, Date string
	Amount   int64
}

func chargesOut(cs []chargeLine) []any {
	out := make([]any, len(cs))
	for i, c := range cs {
		out[i] = obj{{"id", c.ID}, {"date", c.Date}, {"amount", money(c.Amount)}}
	}
	return out
}

func sumCharges(cs []chargeLine) string {
	var n int64
	for _, c := range cs {
		n += c.Amount
	}
	return fixed2(n)
}

func subscriptionTools() []*tool {
	return []*tool{
		{
			name:        "list_subscriptions",
			title:       "列出订阅",
			description: "列出订阅（会员、软件、云服务等定期扣款）：金额、周期、折合每月/每年、下次扣款日、已记录的扣款合计。到期的扣款会自动记成支出。金额单位为人民币元；外币订阅另给 original_amount、currency 和 rate。",
			inputSchema: schema(obj{{"include_stopped", sBool("包括已停用的，默认 true")}}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				t := store.Today()
				rows, err := c.st.ListSubscriptions()
				if err != nil {
					return nil, err
				}
				var monthly, yearly int64
				for _, s := range rows {
					if s.EndDate == nil || *s.EndDate == "" {
						cny := store.ToCny(s.Amount, s.Cur, s.Rate)
						monthly += store.MonthlyCost(cny, s.Cycle())
						yearly += store.YearlyCost(cny, s.Cycle())
					}
				}
				subs := []any{}
				for i := range rows {
					s := &rows[i]
					// bool() runs per row, as the filter calls it.
					inc, err := c.a.optBool("include_stopped")
					if err != nil {
						return nil, err
					}
					if or(inc, true) || s.EndDate == nil || *s.EndDate == "" {
						subs = append(subs, subOut(s.Subscription, s, t))
					}
				}
				return obj{{"monthly_total", money(monthly)}, {"yearly_total", money(yearly)}, {"subscriptions", subs}}, nil
			},
		},
		{
			name:  "save_subscription",
			title: "新建或修改订阅",
			description: "不传 id 时新建订阅（需要 name 和 amount）；传 id 时只修改给出的字段。到扣款日会自动记一笔支出，计入月度记账。" +
				"周期用 unit（week / month / year）和 every 表示：每月 month×1，每季度 month×3，每半年 month×6，每年 year×1。" +
				"start_date 是首次扣款日，之后按周期顺延（默认今天；今天就扣的会立刻记一笔）。新建时 start_date 在过去的，默认只从下次扣款开始记，backfill=true 才补记过去的扣款。" +
				"外币订阅（如美元付费的软件）给 currency 和 rate（1 单位外币 = 多少人民币），amount 按外币填，扣款按汇率折成人民币记账；改汇率只影响以后的扣款。" +
				"停用：stopped_on 填停用日期（这天及之后不再记账；早于今天时，那之后已自动记的扣款会删掉）；恢复：stopped_on 传 null，从今天起继续记，停用期间的不补。" +
				"改周期或首次扣款日不会改动已记的扣款，从今天起按新日程记。",
			inputSchema: schema(obj{
				{"id", sStr("要修改的订阅 id；不传则新建")},
				{"name", sStr("名称，如 Netflix、iCloud+")},
				{"amount", sNum("每次扣款金额（currency 的单位，默认人民币元）")},
				{"currency", sStr("币种，默认 CNY。可用：" + currencyCodes())},
				{"rate", sNum("汇率：1 单位外币 = 多少人民币（用外币时必填）")},
				{"unit", sEnum([]string{"week", "month", "year"}, "周期单位，新建默认 month")},
				{"every", sInt("每几个 unit 扣一次，默认 1", 1, 120)},
				{"category", sStr("记到哪个支出分类（key 或名称），新建默认「软件订阅」")},
				{"start_date", sDate("首次扣款日，新建默认今天")},
				{"backfill", sBool("新建时补记 start_date 到昨天之间的扣款，默认 false")},
				{"stopped_on", obj{{"type", []any{"string", "null"}}, {"pattern", dateReSource}, {"description", "停用日期；null 表示恢复"}}},
				{"note", sStr("备注")},
			}),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				idP, err := c.a.optStr("id")
				if err != nil {
					return nil, err
				}
				var old *store.Subscription
				if idP != nil && *idP != "" {
					if old, err = c.liveSub(*idP); err != nil {
						return nil, err
					}
				}
				if old != nil && c.a.has("backfill") {
					return nil, terr("backfill 只用于新建；要补记已有订阅的扣款请用 save_transaction")
				}
				nameP, err := c.a.optStr("name")
				if err != nil {
					return nil, err
				}
				name := ""
				if nameP != nil {
					name = *nameP
				} else if old != nil {
					name = old.Name
				}
				name = jsTrim(name)
				if name == "" {
					return nil, terr("需要 name")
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
				curIn, err := c.a.optStr("currency")
				if err != nil {
					return nil, err
				}
				curP, err := curCode(curIn)
				if err != nil {
					return nil, err
				}
				cur := ""
				if curP != nil {
					cur = *curP
				} else if old != nil {
					cur = old.Cur
				}
				rate := 1.0
				if cur != "" {
					r, err := c.a.optNum("rate")
					if err != nil {
						return nil, err
					}
					switch {
					case r != nil:
						rate = *r
					case old != nil && old.Cur == cur:
						rate = old.Rate
					default:
						rate = 0
					}
				}
				if !(rate > 0) {
					return nil, terr("用外币时需要大于 0 的 rate（1 单位外币 = 多少人民币）")
				}
				unitIn, err := c.a.optStr("unit")
				if err != nil {
					return nil, err
				}
				if unitIn != nil {
					if _, ok := units[*unitIn]; !ok {
						return nil, terr("unit 只能是 week、month 或 year")
					}
				}
				unit := store.UnitMonth
				if unitIn != nil && *unitIn != "" {
					unit = units[*unitIn]
				} else if old != nil {
					unit = old.Unit
				}
				everyP, err := c.a.optNum("every")
				if err != nil {
					return nil, err
				}
				every := 1.0
				if everyP != nil {
					every = *everyP
				} else if old != nil {
					every = float64(old.Every)
				}
				if every != float64(int64(every)) || every < 1 || every > 120 {
					return nil, terr("every 应为 1 到 120 的整数")
				}
				catIn, err := c.a.optStr("category")
				if err != nil {
					return nil, err
				}
				category := "software"
				if catIn != nil {
					if category, err = resolveCategory(*catIn, "expense"); err != nil {
						return nil, err
					}
				} else if old != nil {
					category = old.Category
				}
				t := store.Today()
				startP, err := c.a.optDate("start_date")
				if err != nil {
					return nil, err
				}
				start := t
				if startP != nil {
					start = *startP
				} else if old != nil {
					start = old.StartDate
				}
				var end *string
				if old != nil {
					end = old.EndDate
				}
				if c.a.has("stopped_on") {
					if end, err = c.a.nullable("stopped_on"); err != nil {
						return nil, err
					}
					if end != nil && !dateRe.test(*end) {
						return nil, terr("stopped_on 应为 YYYY-MM-DD 格式的日期，或 null")
					}
				}
				if end != nil && *end != "" && *end < start {
					return nil, terr("stopped_on 不能早于 start_date")
				}

				before := map[string]chargeLine{}
				var beforeOrder []string
				if old != nil {
					cs, err := c.st.SubscriptionCharges(old.ID)
					if err != nil {
						return nil, err
					}
					for _, ch := range cs {
						if _, ok := before[ch.ID]; !ok {
							beforeOrder = append(beforeOrder, ch.ID)
						}
						before[ch.ID] = chargeLine{ch.ID, ch.Date, ch.Amount}
					}
				}
				in := store.SubscriptionInput{
					Name: name, Amount: amount, Cur: cur, Rate: rate, Category: category,
					Unit: unit, Every: int64(every), StartDate: start, EndDate: end,
				}
				if old == nil {
					backfill, err := c.a.flag("backfill")
					if err != nil {
						return nil, err
					}
					in.TrackFrom = t
					if backfill {
						in.TrackFrom = start
					}
				}
				note, err := c.a.optStr("note")
				if err != nil {
					return nil, err
				}
				switch {
				case note != nil:
					in.Note = *note
				case old != nil:
					in.Note = old.Note
				}
				oldID := ""
				if old != nil {
					oldID = old.ID
				}
				nid, err := c.st.SaveSubscription(in, oldID)
				if err != nil {
					return nil, err
				}
				after, err := c.st.SubscriptionCharges(nid)
				if err != nil {
					return nil, err
				}
				afterIDs := map[string]bool{}
				var recorded []chargeLine
				for _, ch := range after {
					afterIDs[ch.ID] = true
					if _, ok := before[ch.ID]; !ok {
						recorded = append(recorded, chargeLine{ch.ID, ch.Date, ch.Amount})
					}
				}
				var removed []chargeLine
				for _, id := range beforeOrder {
					if !afterIDs[id] {
						removed = append(removed, before[id])
					}
				}
				oldestFirst := func(cs []chargeLine) {
					sort.SliceStable(cs, func(i, j int) bool { return cs[i].Date < cs[j].Date })
				}
				oldestFirst(recorded)
				oldestFirst(removed)

				price := "¥" + fixed2(amount)
				if cur != "" {
					price = store.FormatCur(amount, cur)
				}
				price += "/" + store.CycleShort(store.Cycle{Unit: unit, Every: int64(every)})
				hasEnd := end != nil && *end != ""
				oldEnd := old != nil && old.EndDate != nil && *old.EndDate != ""
				switch {
				case old == nil:
					c.fx.say("新建了订阅" + quoted(name) + "（" + price + "）")
				case hasEnd && !oldEnd:
					c.fx.say("停用了订阅" + quoted(name) + "（" + *end + " 起）")
				case !hasEnd && oldEnd:
					c.fx.say("恢复了订阅" + quoted(name))
				default:
					c.fx.say("修改了订阅" + quoted(name))
				}
				if len(recorded) > 0 {
					c.fx.say("记了 " + itoa(len(recorded)) + " 笔扣款，共 ¥" + sumCharges(recorded))
				}
				if len(removed) > 0 {
					c.fx.say("删掉了停用日之后的 " + itoa(len(removed)) + " 笔扣款，共 ¥" + sumCharges(removed))
				}

				list, err := c.st.ListSubscriptions()
				if err != nil {
					return nil, err
				}
				var out obj
				for i := range list {
					if list[i].ID == nid {
						out = subOut(list[i].Subscription, &list[i], t)
						break
					}
				}
				if out == nil {
					s, err := c.liveSub(nid)
					if err != nil {
						return nil, err
					}
					out = subOut(*s, nil, t)
				}
				return append(out, kv{"recorded_charges", chargesOut(recorded)}, kv{"removed_charges", chargesOut(removed)}), nil
			},
		},
		{
			name:        "delete_subscription",
			title:       "删除订阅",
			description: "删除订阅，连同它已记的所有扣款（在应用里删除可撤销，这里删除后需在应用中处理）。只是不再续费、想保留扣款记录的，用 save_subscription 的 stopped_on 停用。",
			inputSchema: schema(obj{{"id", sStr("订阅 id")}}, "id"),
			annotations: annRemove,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				sub, err := c.liveSub(id)
				if err != nil {
					return nil, err
				}
				charges, err := c.st.SubscriptionCharges(sub.ID)
				if err != nil {
					return nil, err
				}
				if _, err := c.st.DeleteSubscription(sub.ID); err != nil {
					return nil, err
				}
				extra := ""
				if len(charges) > 0 {
					extra = "及其 " + itoa(len(charges)) + " 笔扣款"
				}
				c.fx.say("删除了订阅" + quoted(sub.Name) + extra)
				return obj{{"id", sub.ID}, {"deleted", true}, {"charges_deleted", len(charges)}}, nil
			},
		},
	}
}

func itoa(n int) string { return itoa64(int64(n)) }

// ---------- Trips ----------

func everyone(trip *store.Trip) []store.Member {
	return append([]store.Member{{ID: store.Me, Name: "我"}}, store.ParseMembers(&trip.Members)...)
}

func memberNames(ms []store.Member) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.Name
	}
	return out
}

func (c *call) liveTrip(id string) (*store.Trip, error) {
	t, err := c.st.GetTrip(id)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, terr("没有 id 为 " + id + " 的事项，用 list_trips 查看")
	}
	return t, nil
}

// memberID is a member by name ("我" is me), or by id.
func memberID(trip *store.Trip, name string) (string, error) {
	s := jsTrim(name)
	if s == "我" || strings.ToLower(s) == "me" {
		return store.Me, nil
	}
	all := everyone(trip)
	for _, m := range all {
		if m.Name == s || m.ID == s {
			return m.ID, nil
		}
	}
	return "", terr("事项「" + trip.Name + "」里没有「" + s + "」，成员有：" + strings.Join(memberNames(all), "、"))
}

// curOf is "" for CNY, else the trip's currency; anything else is refused.
func curOf(trip *store.Trip, input *string, fallback string) (string, error) {
	if input == nil {
		return fallback, nil
	}
	t := jsTrim(*input)
	s := strings.ToUpper(t)
	if s == "" || s == "CNY" || s == "RMB" || t == "人民币" {
		return "", nil
	}
	if trip.Cur != "" && (s == trip.Cur || t == store.CurrencyOf(trip.Cur).Label) {
		return trip.Cur, nil
	}
	if trip.Cur != "" {
		return "", terr("这个事项只能用人民币或" + store.CurrencyOf(trip.Cur).Label + "（" + trip.Cur + "）")
	}
	return "", terr("这个事项没有设外币，只能用人民币")
}

func nameIn(members []store.Member, id string) string {
	for _, m := range members {
		if m.ID == id {
			return m.Name
		}
	}
	return "已移除的成员"
}

func splitOut(split store.Split, members []store.Member, cur *string) obj {
	if split.Mode == store.SplitEqual {
		among := make([]string, len(split.IDs))
		for i, id := range split.IDs {
			among[i] = nameIn(members, id)
		}
		return obj{{"mode", "equal"}, {"among", among}}
	}
	amounts := obj{}
	for _, a := range split.Amounts {
		amounts = amounts.with(nameIn(members, a.ID), money(a.Amount))
	}
	return obj{{"mode", "amount"}, {"amounts", amounts}, {"currency", curOrCNY(cur)}}
}

func strP(s string) *string { return &s }

func tripTools() []*tool {
	return []*tool{
		{
			name:        "list_trips",
			title:       "列出事项",
			description: "列出事项预算（旅行、装修等）：日期、预算、已花（全组）、我的份额、计划合计、外币与汇率、成员。金额单位为人民币元。",
			inputSchema: schema(obj{{"include_archived", sBool("包括已归档的，默认 true")}}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				rows, err := c.st.ListTrips()
				if err != nil {
					return nil, err
				}
				trips := []any{}
				for i := range rows {
					t := &rows[i]
					inc, err := c.a.optBool("include_archived")
					if err != nil {
						return nil, err
					}
					if !or(inc, true) && t.Archived != 0 {
						continue
					}
					var rate any = undef
					if t.Cur != "" {
						rate = t.Rate
					}
					trips = append(trips, obj{
						{"id", t.ID}, {"name", t.Name}, {"start_date", t.StartDate}, {"end_date", t.EndDate},
						{"budget", money(t.Budget)}, {"planned", money(t.Planned)}, {"spent", money(t.Spent)},
						{"my_share", money(t.Mine)}, {"records", t.Count}, {"currency", curOrCNY(&t.Cur)}, {"rate", rate},
						{"members", memberNames(everyone(&t.Trip))}, {"archived", t.Archived != 0}, {"note", t.Note},
					})
				}
				return obj{{"trips", trips}}, nil
			},
		},
		{
			name:        "get_trip",
			title:       "读取事项",
			description: "读取一个事项的全部内容：计划（及每条的实际花费）、支出（谁付、怎么分）、结算记录、每人余额和建议的结算转账。",
			inputSchema: schema(obj{{"id", sStr("事项 id")}}, "id"),
			annotations: annRead,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				trip, err := c.liveTrip(id)
				if err != nil {
					return nil, err
				}
				plans, err := c.st.ListPlans(trip.ID)
				if err != nil {
					return nil, err
				}
				expenses, err := c.st.ListTripExpenses(trip.ID)
				if err != nil {
					return nil, err
				}
				settlements, err := c.st.ListSettlements(trip.ID)
				if err != nil {
					return nil, err
				}
				members := everyone(trip)
				rate := trip.Rate
				cny := func(amount int64, cur *string) int64 {
					if cur != nil && *cur != "" {
						return int64(jsRound(float64(amount) * rate))
					}
					return amount
				}
				ids := make([]string, len(members))
				for i, m := range members {
					ids[i] = m.ID
				}
				payerOf := func(p string) string {
					if p == "" {
						return store.Me
					}
					return p
				}
				exps := make([]store.SplitExpense, len(expenses))
				for i, e := range expenses {
					exps[i] = store.SplitExpense{Amount: e.OrigAmount, Cur: e.Cur, Payer: payerOf(e.Payer), Split: store.ParseSplit(strP(e.Split), nil)}
				}
				sets := make([]store.Settlement, len(settlements))
				for i, s := range settlements {
					sets[i] = store.Settlement{FromID: s.FromID, ToID: s.ToID, Amount: s.Amount}
				}
				bal := store.Balances(ids, exps, sets, rate)

				planOut := make([]any, len(plans))
				for i, p := range plans {
					var actual int64
					for _, e := range expenses {
						if e.PlanID != nil && *e.PlanID == p.ID {
							actual += cny(e.OrigAmount, e.Cur)
						}
					}
					planOut[i] = obj{
						{"id", p.ID}, {"title", p.Title}, {"category", p.Category}, {"category_label", fullLabel(p.Category)},
						{"amount", money(p.Amount)}, {"currency", curOrCNY(&p.Cur)}, {"amount_cny", money(cny(p.Amount, &p.Cur))},
						{"actual_cny", money(actual)},
					}
				}
				expOut := make([]any, len(expenses))
				for i, e := range expenses {
					expOut[i] = obj{
						{"id", e.ID}, {"date", e.Date}, {"category", e.Category}, {"category_label", fullLabel(e.Category)},
						{"note", e.Note}, {"amount", money(e.OrigAmount)}, {"currency", curOrCNY(e.Cur)},
						{"amount_cny", money(cny(e.OrigAmount, e.Cur))}, {"my_share_cny", money(e.Amount)},
						{"payer", nameIn(members, payerOf(e.Payer))}, {"split", splitOut(store.ParseSplit(strP(e.Split), nil), members, e.Cur)},
						{"plan_id", e.PlanID},
					}
				}
				setOut := make([]any, len(settlements))
				for i, s := range settlements {
					setOut[i] = obj{{"id", s.ID}, {"date", s.Date}, {"from", nameIn(members, s.FromID)}, {"to", nameIn(members, s.ToID)}, {"amount_cny", money(s.Amount)}}
				}
				balOut := make([]any, len(bal))
				for i, b := range bal {
					balOut[i] = obj{{"member", nameIn(members, b.ID)}, {"paid_cny", money(b.Paid)}, {"share_cny", money(b.Owed)}, {"net_cny", money(b.Net)}}
				}
				transfers := store.SettleUp(bal)
				trOut := make([]any, len(transfers))
				for i, s := range transfers {
					trOut[i] = obj{{"from", nameIn(members, s.FromID)}, {"to", nameIn(members, s.ToID)}, {"amount_cny", money(s.Amount)}}
				}
				var rateOut any = undef
				if trip.Cur != "" {
					rateOut = rate
				}
				return obj{
					{"id", trip.ID}, {"name", trip.Name}, {"start_date", trip.StartDate}, {"end_date", trip.EndDate},
					{"budget", money(trip.Budget)}, {"currency", curOrCNY(&trip.Cur)}, {"rate", rateOut},
					{"members", memberNames(members)}, {"note", trip.Note}, {"archived", trip.Archived != 0},
					{"plans", planOut}, {"expenses", expOut}, {"settlements", setOut}, {"balances", balOut},
					{"suggested_transfers", trOut},
				}, nil
			},
		},
		{
			name:        "save_trip",
			title:       "新建或修改事项",
			description: "不传 id 时新建事项（需要 name）；传 id 时只修改给出的字段。budget 为全组总预算（人民币元）。可设一种外币 currency（如 JPY）和汇率 rate（1 单位外币 = 多少人民币），改汇率会重算所有外币账目。members 是同行的人的名字（不含「我」），修改时给出完整名单。",
			inputSchema: schema(obj{
				{"id", sStr("要修改的事项 id；不传则新建")},
				{"name", sStr("名称")},
				{"start_date", obj{{"type", []any{"string", "null"}}, {"pattern", dateReSource}, {"description", "开始日期"}}},
				{"end_date", obj{{"type", []any{"string", "null"}}, {"pattern", dateReSource}, {"description", "结束日期"}}},
				{"budget", sNum("全组总预算（人民币元），0 表示不设")},
				{"currency", sStr(`外币代码，"" 或 CNY 表示不用外币。可用：` + currencyCodes())},
				{"rate", sNum("汇率：1 单位外币 = 多少人民币")},
				{"members", sStrs("同行的人（不含「我」）")},
				{"note", sStr("备注")},
				{"archived", sBool("是否归档")},
			}),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				idP, err := c.a.optStr("id")
				if err != nil {
					return nil, err
				}
				id := or(idP, "")
				var old *store.Trip
				if id != "" {
					if old, err = c.liveTrip(id); err != nil {
						return nil, err
					}
				}
				nameP, err := c.a.optStr("name")
				if err != nil {
					return nil, err
				}
				name := ""
				if nameP != nil {
					name = *nameP
				} else if old != nil {
					name = old.Name
				}
				name = jsTrim(name)
				if name == "" {
					return nil, terr("需要 name")
				}
				curIn, err := c.a.optStr("currency")
				if err != nil {
					return nil, err
				}
				curP, err := curCode(curIn)
				if err != nil {
					return nil, err
				}
				cur := ""
				if curP != nil {
					cur = *curP
				} else if old != nil {
					cur = old.Cur
				}
				rateP, err := c.a.optNum("rate")
				if err != nil {
					return nil, err
				}
				var rate float64
				switch {
				case rateP != nil:
					rate = *rateP
				case old != nil && old.Cur == cur:
					rate = old.Rate
				}
				if cur != "" && !(rate > 0) {
					return nil, terr("用外币时需要大于 0 的 rate（1 单位外币 = 多少人民币）")
				}
				if old != nil && old.Cur != "" && cur != old.Cur {
					plans, err := c.st.ListPlans(old.ID)
					if err != nil {
						return nil, err
					}
					expenses, err := c.st.ListTripExpenses(old.ID)
					if err != nil {
						return nil, err
					}
					used := false
					for _, p := range plans {
						used = used || p.Cur != ""
					}
					for _, e := range expenses {
						used = used || (e.Cur != nil && *e.Cur != "")
					}
					if used {
						return nil, terr("已经有" + store.CurrencyOf(old.Cur).Label + "的记录，不能更换币种")
					}
				}
				members := []store.Member{}
				if old != nil {
					members = store.ParseMembers(&old.Members)
				}
				if c.a.has("members") {
					raw, _ := c.a.get("members")
					var names []string
					if jsonKind(raw) != 'a' || decodeStrings(raw, &names) != nil {
						return nil, terr("members 应为名字列表")
					}
					var wanted []string
					seen := map[string]bool{}
					for _, n := range names {
						n = jsTrim(n)
						if n != "" && n != "我" && !seen[n] {
							seen[n] = true
							wanted = append(wanted, n)
						}
					}
					next := make([]store.Member, len(wanted))
					for i, n := range wanted {
						next[i] = store.Member{ID: store.NewID(), Name: n}
						for _, m := range members {
							if m.Name == n {
								next[i] = m
								break
							}
						}
					}
					if old != nil {
						var gone []store.Member
						for _, m := range members {
							kept := false
							for _, x := range next {
								kept = kept || x.ID == m.ID
							}
							if !kept {
								gone = append(gone, m)
							}
						}
						if len(gone) > 0 {
							expenses, err := c.st.ListTripExpenses(old.ID)
							if err != nil {
								return nil, err
							}
							settlements, err := c.st.ListSettlements(old.ID)
							if err != nil {
								return nil, err
							}
							used := map[string]bool{}
							for _, e := range expenses {
								used[e.Payer] = true
								s := store.ParseSplit(strP(e.Split), nil)
								if s.Mode == store.SplitEqual {
									for _, k := range s.IDs {
										used[k] = true
									}
								} else {
									for _, a := range s.Amounts {
										used[a.ID] = true
									}
								}
							}
							for _, s := range settlements {
								used[s.FromID], used[s.ToID] = true, true
							}
							var blocked []string
							for _, m := range gone {
								if used[m.ID] {
									blocked = append(blocked, m.Name)
								}
							}
							if len(blocked) > 0 {
								return nil, terr(strings.Join(blocked, "、") + " 已有账目或结算，不能移除")
							}
						}
					}
					members = next
				}
				var startIn, endIn *string
				hasStart, hasEnd := c.a.has("start_date"), c.a.has("end_date")
				if hasStart {
					if startIn, err = c.a.nullable("start_date"); err != nil {
						return nil, err
					}
				}
				if hasEnd {
					if endIn, err = c.a.nullable("end_date"); err != nil {
						return nil, err
					}
				}
				for _, d := range []*string{startIn, endIn} {
					if d != nil && !dateRe.test(*d) {
						return nil, terr("日期应为 YYYY-MM-DD")
					}
				}
				in := store.TripInput{Name: name, Cur: cur, Members: members}
				switch {
				case hasStart:
					in.StartDate = startIn
				case old != nil:
					in.StartDate = old.StartDate
				}
				switch {
				case hasEnd:
					in.EndDate = endIn
				case old != nil:
					in.EndDate = old.EndDate
				}
				budget, err := c.a.optCents("budget")
				if err != nil {
					return nil, err
				}
				switch {
				case budget != nil:
					in.Budget = *budget
				case old != nil:
					in.Budget = old.Budget
				}
				in.Rate = 1
				if cur != "" {
					in.Rate = rate
				}
				note, err := c.a.optStr("note")
				if err != nil {
					return nil, err
				}
				switch {
				case note != nil:
					in.Note = *note
				case old != nil:
					in.Note = old.Note
				}
				archived, err := c.a.optBool("archived")
				if err != nil {
					return nil, err
				}
				in.Archived = or(archived, old != nil && old.Archived != 0)
				nid, err := c.st.SaveTrip(in, id)
				if err != nil {
					return nil, err
				}
				verb := "新建"
				if id != "" {
					verb = "修改"
				}
				c.fx.say(verb + "了事项" + quoted(name))
				return obj{{"id", nid}, {"name", name}}, nil
			},
		},
		{
			name:        "delete_trip",
			title:       "删除事项",
			description: "删除事项，连同它的计划、支出和结算（在应用里删除后可撤销，这里删除后需在应用中处理）。",
			inputSchema: schema(obj{{"id", sStr("事项 id")}}, "id"),
			annotations: annRemove,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				trip, err := c.liveTrip(id)
				if err != nil {
					return nil, err
				}
				if _, err := c.st.DeleteTrip(trip.ID); err != nil {
					return nil, err
				}
				c.fx.say("删除了事项" + quoted(trip.Name))
				return obj{{"id", trip.ID}, {"deleted", true}}, nil
			},
		},
		{
			name:        "save_trip_expense",
			title:       "记事项支出",
			description: "在事项里记一笔支出（或传 id 修改）。amount 是整单金额，单位为 currency（默认事项的外币，没有外币则人民币）。payer 是谁付的（默认「我」），默认在所有成员中均分；split_among 指定在哪些人中均分，split_amounts 逐人指定金额（合计须等于 amount）。我的份额会自动计入月度账目。",
			inputSchema: schema(obj{
				{"id", sStr("要修改的支出 id；不传则新建")},
				{"trip_id", sStr("事项 id")},
				{"amount", sNum("整单金额")},
				{"currency", sStr("CNY 或事项的外币代码")},
				{"category", sStr("支出分类 key 或名称")},
				{"note", sStr("备注")},
				{"date", sDate("日期，默认今天")},
				{"plan_id", obj{{"type", []any{"string", "null"}}, {"description", "对应的计划 id（「记实际」），null 表示计划外"}}},
				{"payer", sStr("付款人名字，「我」表示自己")},
				{"split_among", sStrs("在这些人中均分（名字，「我」表示自己）")},
				{"split_amounts", obj{{"type", "object"}, {"additionalProperties", obj{{"type", "number"}}}, {"description", `逐人金额，如 {"我": 100, "小王": 50}`}}},
			}, "trip_id"),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				tripID, err := c.a.reqStr("trip_id")
				if err != nil {
					return nil, err
				}
				trip, err := c.liveTrip(tripID)
				if err != nil {
					return nil, err
				}
				idP, err := c.a.optStr("id")
				if err != nil {
					return nil, err
				}
				id := or(idP, "")
				var old *store.TripExpense
				if id != "" {
					list, err := c.st.ListTripExpenses(trip.ID)
					if err != nil {
						return nil, err
					}
					for i := range list {
						if list[i].ID == id {
							old = &list[i]
							break
						}
					}
					if old == nil {
						return nil, terr("事项「" + trip.Name + "」里没有 id 为 " + id + " 的支出")
					}
				}
				curIn, err := c.a.optStr("currency")
				if err != nil {
					return nil, err
				}
				fallback := trip.Cur
				if old != nil {
					fallback = or(old.Cur, "")
				}
				cur, err := curOf(trip, curIn, fallback)
				if err != nil {
					return nil, err
				}
				amountP, err := c.a.optCents("amount")
				if err != nil {
					return nil, err
				}
				var amount int64
				if amountP != nil {
					amount = *amountP
				} else if old != nil {
					amount = old.OrigAmount
				}
				if amount == 0 {
					return nil, terr("需要大于 0 的 amount")
				}
				catIn, err := c.a.optStr("category")
				if err != nil {
					return nil, err
				}
				cat := "other"
				if catIn != nil {
					if cat, err = resolveCategory(*catIn, "expense"); err != nil {
						return nil, err
					}
				} else if old != nil {
					cat = old.Category
				}
				var planID *string
				if old != nil {
					planID = old.PlanID
				}
				if c.a.has("plan_id") {
					if planID, err = c.a.nullable("plan_id"); err != nil {
						return nil, err
					}
					if planID != nil {
						plans, err := c.st.ListPlans(trip.ID)
						if err != nil {
							return nil, err
						}
						found := false
						for _, p := range plans {
							found = found || p.ID == *planID
						}
						if !found {
							return nil, terr("没有 id 为 " + *planID + " 的计划")
						}
					}
				}
				payerIn, err := c.a.optStr("payer")
				if err != nil {
					return nil, err
				}
				payer := store.Me
				if payerIn != nil {
					if payer, err = memberID(trip, *payerIn); err != nil {
						return nil, err
					}
				} else if old != nil && old.Payer != "" {
					payer = old.Payer
				}
				var split store.Split
				if old != nil {
					split = store.ParseSplit(strP(old.Split), nil)
				} else {
					var ids []string
					for _, m := range everyone(trip) {
						ids = append(ids, m.ID)
					}
					split = store.EqualSplit(ids...)
				}
				if c.a.has("split_amounts") {
					raw, _ := c.a.get("split_amounts")
					if jsonKind(raw) != 'o' {
						return nil, terr("split_amounts 应为 {名字: 金额}")
					}
					kvs, err := decodeObject(raw)
					if err != nil {
						return nil, terr("split_amounts 应为 {名字: 金额}")
					}
					var amounts []store.MemberAmount
					for _, e := range jsObjectEntries(kvs) {
						if jsonKind(e.Val) != '0' || rawFloat(e.Val) < 0 {
							return nil, terr("split_amounts 的金额应为非负数")
						}
						mid, err := memberID(trip, e.Key)
						if err != nil {
							return nil, err
						}
						v := int64(jsRound(rawFloat(e.Val) * 100))
						replaced := false
						for i := range amounts {
							if amounts[i].ID == mid {
								amounts[i].Amount, replaced = v, true
							}
						}
						if !replaced {
							amounts = append(amounts, store.MemberAmount{ID: mid, Amount: v})
						}
					}
					split = store.Split{Mode: store.SplitAmount, Amounts: amounts}
				} else if c.a.has("split_among") {
					raw, _ := c.a.get("split_among")
					var items []json.RawMessage
					if jsonKind(raw) != 'a' || json.Unmarshal(raw, &items) != nil || len(items) == 0 {
						return nil, terr("split_among 应为非空的名字列表")
					}
					var ids []string
					seen := map[string]bool{}
					for _, it := range items {
						mid, err := memberID(trip, rawJSString(it))
						if err != nil {
							return nil, err
						}
						if !seen[mid] {
							seen[mid] = true
							ids = append(ids, mid)
						}
					}
					split = store.EqualSplit(ids...)
				} else if old != nil && c.a.has("amount") && split.Mode == store.SplitAmount {
					return nil, terr("这笔是逐人指定金额的，改总额时请同时给出 split_amounts")
				}
				if msg := store.SplitError(amount, split); msg != "" {
					return nil, terr(msg)
				}
				note, err := c.a.optStr("note")
				if err != nil {
					return nil, err
				}
				d, err := c.a.optDate("date")
				if err != nil {
					return nil, err
				}
				in := store.TripExpenseInput{TripID: trip.ID, PlanID: planID, Category: cat, Cur: cur, OrigAmount: amount, Payer: payer, Split: split}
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
				nid, err := c.st.SaveTripExpense(in, id)
				if err != nil {
					return nil, err
				}
				saved, err := c.st.GetTransaction(nid)
				if err != nil {
					return nil, err
				}
				var share int64
				if saved != nil {
					share = saved.Amount
				}
				verb := "记"
				if id != "" {
					verb = "修改"
				}
				c.fx.say("在事项" + quoted(trip.Name) + "里" + verb + "了一笔支出：" + fullLabel(cat))
				return obj{{"id", nid}, {"trip_id", trip.ID}, {"amount", money(amount)}, {"currency", curOrCNY(&cur)}, {"my_share_cny", money(share)}}, nil
			},
		},
		{
			name:        "save_trip_plan",
			title:       "新建或修改事项计划",
			description: "在事项的计划里加一条预计花费（或传 id 修改）。amount 单位为 currency（默认人民币；事项有外币时可用外币）。",
			inputSchema: schema(obj{
				{"id", sStr("要修改的计划 id；不传则新建")},
				{"trip_id", sStr("事项 id")},
				{"title", sStr("计划内容，如「东京酒店 3 晚」")},
				{"category", sStr("支出分类 key 或名称")},
				{"amount", sNum("预计金额")},
				{"currency", sStr("CNY 或事项的外币代码")},
			}, "trip_id"),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				tripID, err := c.a.reqStr("trip_id")
				if err != nil {
					return nil, err
				}
				trip, err := c.liveTrip(tripID)
				if err != nil {
					return nil, err
				}
				idP, err := c.a.optStr("id")
				if err != nil {
					return nil, err
				}
				id := or(idP, "")
				var old *store.TripPlan
				if id != "" {
					plans, err := c.st.ListPlans(trip.ID)
					if err != nil {
						return nil, err
					}
					for i := range plans {
						if plans[i].ID == id {
							old = &plans[i]
							break
						}
					}
					if old == nil {
						return nil, terr("事项「" + trip.Name + "」里没有 id 为 " + id + " 的计划")
					}
				}
				titleP, err := c.a.optStr("title")
				if err != nil {
					return nil, err
				}
				title := ""
				if titleP != nil {
					title = *titleP
				} else if old != nil {
					title = old.Title
				}
				title = jsTrim(title)
				if title == "" {
					return nil, terr("需要 title")
				}
				catIn, err := c.a.optStr("category")
				if err != nil {
					return nil, err
				}
				in := store.PlanInput{TripID: trip.ID, Title: title, Category: "other"}
				if catIn != nil {
					if in.Category, err = resolveCategory(*catIn, "expense"); err != nil {
						return nil, err
					}
				} else if old != nil {
					in.Category = old.Category
				}
				curIn, err := c.a.optStr("currency")
				if err != nil {
					return nil, err
				}
				fallback := ""
				if old != nil {
					fallback = old.Cur
				}
				if in.Cur, err = curOf(trip, curIn, fallback); err != nil {
					return nil, err
				}
				amount, err := c.a.optCents("amount")
				if err != nil {
					return nil, err
				}
				switch {
				case amount != nil:
					in.Amount = *amount
				case old != nil:
					in.Amount = old.Amount
				}
				nid, err := c.st.SavePlan(in, id)
				if err != nil {
					return nil, err
				}
				verb := "加"
				if id != "" {
					verb = "修改"
				}
				c.fx.say("在事项" + quoted(trip.Name) + "的计划里" + verb + "了" + quoted(title))
				return obj{{"id", nid}, {"title", title}}, nil
			},
		},
		{
			name:        "delete_trip_plan",
			title:       "删除事项计划",
			description: "删除事项里的一条计划；对应它记的支出会变成计划外。",
			inputSchema: schema(obj{{"id", sStr("计划 id")}}, "id"),
			annotations: annRemove,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				if err := c.st.DeletePlan(id); err != nil {
					return nil, err
				}
				c.fx.say("删除了一条事项计划")
				return obj{{"id", id}, {"deleted", true}}, nil
			},
		},
		{
			name:        "record_trip_settlement",
			title:       "记录结算",
			description: "记下事项成员之间的一次转账结清（不算支出），amount 为人民币元。get_trip 的 suggested_transfers 给出建议的转账。",
			inputSchema: schema(obj{
				{"trip_id", sStr("事项 id")},
				{"from", sStr("付钱的人（名字，「我」表示自己）")},
				{"to", sStr("收钱的人")},
				{"amount", sNum("金额（人民币元）")},
				{"date", sDate("日期，默认今天")},
			}, "trip_id", "from", "to", "amount"),
			annotations: annWrite,
			run: func(c *call) (any, error) {
				tripID, err := c.a.reqStr("trip_id")
				if err != nil {
					return nil, err
				}
				trip, err := c.liveTrip(tripID)
				if err != nil {
					return nil, err
				}
				fromIn, err := c.a.reqStr("from")
				if err != nil {
					return nil, err
				}
				from, err := memberID(trip, fromIn)
				if err != nil {
					return nil, err
				}
				toIn, err := c.a.reqStr("to")
				if err != nil {
					return nil, err
				}
				to, err := memberID(trip, toIn)
				if err != nil {
					return nil, err
				}
				if from == to {
					return nil, terr("付钱和收钱的不能是同一个人")
				}
				amount, err := c.a.reqCents("amount")
				if err != nil {
					return nil, err
				}
				if amount == 0 {
					return nil, terr("需要大于 0 的 amount")
				}
				d, err := c.a.optDate("date")
				if err != nil {
					return nil, err
				}
				id, err := c.st.AddSettlement(store.SettlementInput{TripID: trip.ID, FromID: from, ToID: to, Amount: amount, Date: or(d, store.Today())})
				if err != nil {
					return nil, err
				}
				members := everyone(trip)
				c.fx.say("记录了结算：" + nameIn(members, from) + " → " + nameIn(members, to) + " ¥" + fixed2(amount))
				return obj{{"id", id}}, nil
			},
		},
		{
			name:        "delete_trip_settlement",
			title:       "删除结算记录",
			description: "删除事项里的一条结算记录。",
			inputSchema: schema(obj{{"id", sStr("结算记录 id")}}, "id"),
			annotations: annRemove,
			run: func(c *call) (any, error) {
				id, err := c.a.reqStr("id")
				if err != nil {
					return nil, err
				}
				if err := c.st.DeleteSettlement(id); err != nil {
					return nil, err
				}
				c.fx.say("删除了一条结算记录")
				return obj{{"id", id}, {"deleted", true}}, nil
			},
		},
	}
}

// decodeStrings reads a JSON array of strings; any other element fails.
func decodeStrings(raw json.RawMessage, out *[]string) error {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return err
	}
	for _, it := range items {
		if jsonKind(it) != 's' {
			return errNotString
		}
		*out = append(*out, rawString(it))
	}
	return nil
}

var errNotString = errors.New("not a string")

// jsObjectEntries is Object.entries of a parsed JSON object: a repeated key
// keeps its first place and last value, and integer keys come first, in
// ascending order.
func jsObjectEntries(kvs []attrKV) []attrKV {
	var ints, rest []attrKV
	pos := map[string]int{}
	for _, e := range kvs {
		list := &rest
		if isArrayIndex(e.Key) {
			list = &ints
		}
		if i, ok := pos[e.Key]; ok {
			(*list)[i].Val = e.Val
			continue
		}
		pos[e.Key] = len(*list)
		*list = append(*list, e)
	}
	sort.SliceStable(ints, func(i, j int) bool {
		a, _ := strconv.ParseUint(ints[i].Key, 10, 64)
		b, _ := strconv.ParseUint(ints[j].Key, 10, 64)
		return a < b
	})
	return append(ints, rest...)
}

func isArrayIndex(k string) bool {
	if k == "" || (len(k) > 1 && k[0] == '0') {
		return false
	}
	n, err := strconv.ParseUint(k, 10, 64)
	return err == nil && n < 1<<32-1
}
