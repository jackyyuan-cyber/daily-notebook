package mcptools

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"daily-notebook/internal/store"
)

// Ported from src/mcp/subscriptions.test.ts: the subscription tools against
// an empty database, as an agent calls them.

type toolCaller struct {
	t   *testing.T
	srv *Server
	st  *store.Store
}

func newCaller(t *testing.T) *toolCaller {
	srv, st := newTestServer(t, nil)
	return &toolCaller{t, srv, st}
}

// call runs a tool; err is the message of what it threw.
func (c *toolCaller) call(name string, argsJSON string) (out map[string]any, said []string, err string) {
	c.t.Helper()
	var tl *tool
	for _, x := range c.srv.tools {
		if x.name == name {
			tl = x
		}
	}
	a, perr := parseArgs(json.RawMessage(argsJSON))
	if perr != nil {
		c.t.Fatal(perr)
	}
	fx := &Effects{}
	res, e := c.srv.run(tl, a, fx)
	if e != nil {
		return nil, fx.Said, e.Error()
	}
	if jerr := json.Unmarshal([]byte(stringify(res)), &out); jerr != nil {
		c.t.Fatal(jerr)
	}
	return out, fx.Said, ""
}

func (c *toolCaller) must(name, args string) (map[string]any, []string) {
	c.t.Helper()
	out, said, err := c.call(name, args)
	if err != "" {
		c.t.Fatalf("%s %s: %s", name, args, err)
	}
	return out, said
}

func (c *toolCaller) rejects(name, args, want string) {
	c.t.Helper()
	if _, _, err := c.call(name, args); !strings.Contains(err, want) {
		c.t.Errorf("%s %s: error %q, want it to mention %q", name, args, err, want)
	}
}

type chargeRow struct {
	Date       string
	Amount     int64
	Cur        any
	OrigAmount any
	DeletedAt  any
}

// charges is every subscription charge, deleted ones included, oldest first.
func (c *toolCaller) charges() []chargeRow {
	rows, err := c.st.RowsChangedSince("transactions", -1)
	if err != nil {
		c.t.Fatal(err)
	}
	var out []chargeRow
	for _, r := range rows {
		if r["sub_id"] == nil {
			continue
		}
		out = append(out, chargeRow{r["date"].(string), r["amount"].(int64), r["cur"], r["orig_amount"], r["deleted_at"]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

func monthsAgo(n int) string { return store.AddMonths(store.MonthOf(store.Today()), -n) + "-01" }

func TestSubscriptionStartingToday(t *testing.T) {
	c := newCaller(t)
	today := store.Today()
	out, said := c.must("save_subscription", `{"name":"iCloud+","amount":21,"category":"云存储"}`)
	if out["amount"] != 21.0 || out["cycle"] != "每月" || out["category"] != "cloud" {
		t.Errorf("out = %v", out)
	}
	rec, _ := out["recorded_charges"].([]any)
	if len(rec) != 1 || rec[0].(map[string]any)["date"] != today || rec[0].(map[string]any)["amount"] != 21.0 {
		t.Errorf("recorded = %v", rec)
	}
	if next, _ := out["next_charge"].(string); !(next > today) {
		t.Errorf("next_charge = %v", out["next_charge"])
	}
	if said[0] != "新建了订阅「iCloud+」（¥21.00/月）" {
		t.Errorf("said %q", said)
	}
}

func TestSubscriptionPastStart(t *testing.T) {
	today := store.Today()
	start := monthsAgo(3)
	due := store.ChargesBetween(start, store.Cycle{Unit: store.UnitMonth, Every: 1}, start, today)
	c := newCaller(t)
	c.must("save_subscription", `{"name":"A","amount":10,"start_date":"`+start+`"}`)
	var got, want []string
	for _, ch := range c.charges() {
		got = append(got, ch.Date)
	}
	for _, d := range due {
		if d >= today {
			want = append(want, d)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("without backfill: %v, want %v", got, want)
	}

	c = newCaller(t)
	out, _ := c.must("save_subscription", `{"name":"B","amount":10,"start_date":"`+start+`","backfill":true}`)
	got = nil
	for _, r := range out["recorded_charges"].([]any) {
		got = append(got, r.(map[string]any)["date"].(string))
	}
	if !reflect.DeepEqual(got, due) {
		t.Errorf("with backfill: %v, want %v", got, due)
	}
}

func TestSubscriptionForeignCurrency(t *testing.T) {
	c := newCaller(t)
	out, said := c.must("save_subscription", `{"name":"Claude","amount":20,"currency":"usd","rate":7.2}`)
	for k, v := range map[string]any{"amount": 144.0, "original_amount": 20.0, "currency": "USD", "rate": 7.2, "per_month": 144.0} {
		if out[k] != v {
			t.Errorf("%s = %v, want %v", k, out[k], v)
		}
	}
	ch := c.charges()
	if len(ch) != 1 || ch[0].Date != store.Today() || ch[0].Amount != 14400 || ch[0].Cur != "USD" || ch[0].OrigAmount != int64(2000) || ch[0].DeletedAt != nil {
		t.Errorf("charges = %+v", ch)
	}
	if said[0] != "新建了订阅「Claude」（$20.00/月）" {
		t.Errorf("said %q", said)
	}
	c.rejects("save_subscription", `{"name":"X","amount":5,"currency":"USD"}`, "rate")
}

func TestSubscriptionPartialUpdate(t *testing.T) {
	c := newCaller(t)
	a, _ := c.must("save_subscription", `{"name":"Netflix","amount":30,"unit":"month","every":3,"note":"家庭"}`)
	b, said := c.must("save_subscription", `{"id":"`+a["id"].(string)+`","amount":35}`)
	if b["name"] != "Netflix" || b["amount"] != 35.0 || b["cycle"] != "每季度" || b["note"] != "家庭" {
		t.Errorf("b = %v", b)
	}
	if !reflect.DeepEqual(said, []string{"修改了订阅「Netflix」"}) {
		t.Errorf("said %q", said)
	}
}

func TestSubscriptionStopAndResume(t *testing.T) {
	c := newCaller(t)
	today := store.Today()
	start := monthsAgo(3)
	a, _ := c.must("save_subscription", `{"name":"Spotify","amount":15,"start_date":"`+start+`","backfill":true}`)
	id := a["id"].(string)
	stop := monthsAgo(1)
	b, said := c.must("save_subscription", `{"id":"`+id+`","stopped_on":"`+stop+`"}`)
	if b["stopped_on"] != stop || b["next_charge"] != nil {
		t.Errorf("b = %v", b)
	}
	removed := b["removed_charges"].([]any)
	if len(removed) == 0 {
		t.Error("nothing removed")
	}
	for _, r := range removed {
		if r.(map[string]any)["date"].(string) < stop {
			t.Errorf("removed %v before the stop", r)
		}
	}
	if said[0] != "停用了订阅「Spotify」（"+stop+" 起）" {
		t.Errorf("said %q", said)
	}
	for _, ch := range c.charges() {
		if ch.DeletedAt == nil && ch.Date >= stop {
			t.Errorf("charge %v kept after the stop", ch)
		}
	}
	r, said2 := c.must("save_subscription", `{"id":"`+id+`","stopped_on":null}`)
	if r["stopped_on"] != nil || said2[0] != "恢复了订阅「Spotify」" {
		t.Errorf("resume: %v %q", r, said2)
	}
	for _, x := range r["recorded_charges"].([]any) {
		if x.(map[string]any)["date"].(string) < today {
			t.Errorf("a stopped month came back: %v", x)
		}
	}
}

func TestSubscriptionRejects(t *testing.T) {
	c := newCaller(t)
	c.rejects("save_subscription", `{"amount":5}`, "name")
	c.rejects("save_subscription", `{"name":"X"}`, "amount")
	c.rejects("save_subscription", `{"name":"X","amount":5,"unit":"day"}`, "unit")
	c.rejects("save_subscription", `{"name":"X","amount":5,"every":0}`, "every")
	c.rejects("save_subscription", `{"id":"nope","name":"X"}`, "list_subscriptions")
	out, _ := c.must("save_subscription", `{"name":"X","amount":5,"start_date":"`+store.AddDays(store.Today(), 10)+`"}`)
	id := out["id"].(string)
	c.rejects("save_subscription", `{"id":"`+id+`","backfill":true}`, "backfill")
	c.rejects("save_subscription", `{"id":"`+id+`","stopped_on":"`+store.AddDays(store.Today(), 1)+`"}`, "start_date")
}

func TestSubscriptionDeleteAndTotals(t *testing.T) {
	c := newCaller(t)
	c.must("save_subscription", `{"name":"Apple Music","amount":11}`)
	y, _ := c.must("save_subscription", `{"name":"Claude","amount":240,"currency":"USD","rate":7,"unit":"year"}`)
	list, _ := c.must("list_subscriptions", `{}`)
	if list["monthly_total"] != 151.0 || list["yearly_total"] != 1812.0 {
		t.Errorf("totals %v %v", list["monthly_total"], list["yearly_total"])
	}
	out, said := c.must("delete_subscription", `{"id":"`+y["id"].(string)+`"}`)
	if !reflect.DeepEqual(out, map[string]any{"id": y["id"], "deleted": true, "charges_deleted": 1.0}) {
		t.Errorf("out = %v", out)
	}
	if said[0] != "删除了订阅「Claude」及其 1 笔扣款" {
		t.Errorf("said %q", said)
	}
	after, _ := c.must("list_subscriptions", `{}`)
	subs := after["subscriptions"].([]any)
	if len(subs) != 1 || subs[0].(map[string]any)["name"] != "Apple Music" {
		t.Errorf("left %v", subs)
	}
}
