package store

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func eq[T any](t *testing.T, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

// ---------- folderTree.test.ts ----------

func frow(id string, parent ...string) FolderRow {
	r := FolderRow{ID: id, Name: strings.ToUpper(id)}
	if len(parent) > 0 {
		p := parent[0]
		r.ParentID = &p
	}
	return r
}

func ids(ns []*FolderNode) []string {
	out := []string{}
	for _, n := range ns {
		out = append(out, n.ID)
	}
	return out
}

func idDepths(ns []*FolderNode) []string {
	out := []string{}
	for _, n := range ns {
		out = append(out, n.ID+":"+string(rune('0'+n.Depth)))
	}
	return out
}

func TestBuildTree(t *testing.T) {
	t.Run("nests children under parents, parents first", func(t *testing.T) {
		tr := BuildTree([]FolderRow{frow("c", "b"), frow("a"), frow("b", "a"), frow("d")})
		eq(t, ids(tr.Roots), []string{"a", "d"})
		eq(t, idDepths(tr.Flat), []string{"a:0", "b:1", "c:2", "d:0"})
		eq(t, tr.ByID["c"].PathLabel(), "A / B / C")
	})
	t.Run("a folder whose parent is gone becomes top level", func(t *testing.T) {
		tr := BuildTree([]FolderRow{frow("a", "deleted"), frow("b", "b")})
		eq(t, ids(tr.Roots), []string{"a", "b"})
		if tr.ByID["a"].Parent != nil {
			t.Fatal("parent should be nil")
		}
	})
	t.Run("a cycle is cut at its smallest id, whatever the row order", func(t *testing.T) {
		// Two devices moved x into y and y into x; z hangs below the cycle.
		for _, rows := range [][]FolderRow{
			{frow("y", "x"), frow("x", "y"), frow("z", "y")},
			{frow("z", "y"), frow("x", "y"), frow("y", "x")},
		} {
			tr := BuildTree(rows)
			eq(t, ids(tr.Roots), []string{"x"})
			eq(t, ids(tr.Flat), []string{"x", "y", "z"})
		}
	})
	t.Run("longer cycles are cut too", func(t *testing.T) {
		tr := BuildTree([]FolderRow{frow("c", "b"), frow("b", "a"), frow("a", "c")})
		eq(t, idDepths(tr.Flat), []string{"a:0", "b:1", "c:2"})
	})
}

func sp(s string) *string { return &s }

func TestCanMoveFolder(t *testing.T) {
	tr := BuildTree([]FolderRow{frow("a"), frow("b", "a"), frow("c", "b"), frow("d")})
	// refuses moving into itself or below itself
	eq(t, tr.CanMoveFolder("a", sp("a")), false)
	eq(t, tr.CanMoveFolder("a", sp("c")), false)
	// refuses a no-op move
	eq(t, tr.CanMoveFolder("b", sp("a")), false)
	eq(t, tr.CanMoveFolder("a", nil), false)
	// allows other moves
	eq(t, tr.CanMoveFolder("c", nil), true)
	eq(t, tr.CanMoveFolder("d", sp("c")), true)
	eq(t, tr.CanMoveFolder("b", sp("d")), true)
}

func TestSubtreeIDs(t *testing.T) {
	tr := BuildTree([]FolderRow{frow("a"), frow("b", "a"), frow("c", "b"), frow("e", "a"), frow("d")})
	eq(t, tr.SubtreeIDs("a"), []string{"a", "b", "c", "e"})
	eq(t, tr.SubtreeIDs("b"), []string{"b", "c"})
	eq(t, tr.SubtreeIDs("d"), []string{"d"})
	eq(t, tr.SubtreeIDs("zz"), []string{})
}

// ---------- split.test.ts ----------

func amounts(xs []MemberAmount) []int64 {
	out := []int64{}
	for _, x := range xs {
		out = append(out, x.Amount)
	}
	return out
}

func TestAllocate(t *testing.T) {
	eq(t, Allocate(100, []float64{1, 1, 1}), []int64{34, 33, 33})
	eq(t, Allocate(300000, []float64{1, 1, 1}), []int64{100000, 100000, 100000})
	eq(t, Allocate(1000, []float64{1, 3}), []int64{250, 750})
	eq(t, Allocate(7, []float64{0, 0}), []int64{7, 0})
}

func TestShares(t *testing.T) {
	t.Run("equal split among the picked members", func(t *testing.T) {
		eq(t, amounts(SharesOf(300000, EqualSplit(Me, "a", "b"))), []int64{100000, 100000, 100000})
	})
	t.Run("custom split must add up", func(t *testing.T) {
		eq(t, SplitError(1000, Split{Mode: SplitAmount, Amounts: []MemberAmount{{Me, 400}, {"a", 600}}}), "")
		eq(t, SplitError(1000, Split{Mode: SplitAmount, Amounts: []MemberAmount{{Me, 400}}}), "分摊合计少于总额")
		eq(t, SplitError(1000, EqualSplit()), "至少选一个人分摊")
	})
	t.Run("foreign currency shares convert and still sum to the CNY total", func(t *testing.T) {
		// 10,000 円 at 0.0479 = ¥479.00, three ways.
		parts := amounts(CnySharesOf(1000000, "JPY", 0.0479, EqualSplit(Me, "a", "b")))
		var sum int64
		for _, p := range parts {
			sum += p
		}
		eq(t, sum, ToCny(1000000, "JPY", 0.0479))
		eq(t, parts, []int64{15967, 15967, 15966})
	})
}

func TestSettlingUp(t *testing.T) {
	t.Run("friend paid the hotel, I paid dinner", func(t *testing.T) {
		list := Balances([]string{Me, "a", "b"}, []SplitExpense{
			{Amount: 300000, Payer: "a", Split: EqualSplit(Me, "a", "b")},
			{Amount: 60000, Payer: Me, Split: EqualSplit(Me, "a", "b")},
		}, nil, 1)
		by := map[string]int64{}
		for _, b := range list {
			by[b.ID] = b.Net
		}
		eq(t, by, map[string]int64{"me": -60000, "a": 180000, "b": -120000})
		eq(t, SettleUp(list), []Settlement{{"b", "a", 120000}, {Me, "a", 60000}})
	})
	t.Run("recorded settlements clear the balance", func(t *testing.T) {
		list := Balances([]string{Me, "a"},
			[]SplitExpense{{Amount: 1000, Payer: "a", Split: EqualSplit(Me, "a")}},
			[]Settlement{{FromID: Me, ToID: "a", Amount: 500}}, 1)
		for _, b := range list {
			if b.Net != 0 {
				t.Fatalf("net %v", b)
			}
		}
		eq(t, SettleUp(list), []Settlement{})
	})
}

func TestFormatCur(t *testing.T) {
	eq(t, FormatCur(150000, "JPY"), "1,500 円")
	eq(t, FormatCur(1250, "USD"), "$12.50")
	eq(t, FormatCur(7250, ""), "¥72.50")
	eq(t, FormatCur(-123456789, "EUR"), "-€1,234,567.89")
	eq(t, FormatCur(150050, "JPY"), "1,500.50 円")
}

func TestSplitJSON(t *testing.T) {
	eq(t, jsonString(EqualSplit(Me, "a<b")), `{"mode":"equal","ids":["me","a<b"]}`)
	eq(t, jsonString(EqualSplit()), `{"mode":"equal","ids":[]}`)
	// Amount keys keep JavaScript's order: integer-like keys first, ascending.
	s := ParseSplit(sp(`{"mode":"amount","amounts":{"me":400,"b":100,"2":5,"1":7,"me":300}}`), nil)
	eq(t, s.Mode, SplitAmount)
	eq(t, s.Amounts, []MemberAmount{{"1", 7}, {"2", 5}, {"me", 300}, {"b", 100}})
	eq(t, jsonString(s), `{"mode":"amount","amounts":{"1":7,"2":5,"me":300,"b":100}}`)
	// Anything else is an equal split among the fallback.
	for _, bad := range []*string{nil, sp(""), sp("null"), sp(`{"mode":"equal"}`), sp(`{"mode":"equal","ids":null}`), sp(`{"mode":"x"}`), sp("[1]")} {
		eq(t, ParseSplit(bad, nil), EqualSplit(Me))
	}
	eq(t, ParseSplit(nil, []string{"a"}), EqualSplit("a"))
	eq(t, ParseMembers(sp(`[{"id":"a","name":"A"},{"id":"me","name":"Me"},{"name":"x"},null,3]`)), []Member{{"a", "A"}})
	eq(t, ParseMembers(sp(`{}`)), []Member{})
	eq(t, ParseMembers(nil), []Member{})
}

// ---------- subscription.test.ts ----------

var monthly = Cycle{Unit: UnitMonth, Every: 1}

func TestChargeDate(t *testing.T) {
	t.Run("month ends clamp, then come back", func(t *testing.T) {
		var got []string
		for k := 0; k < 4; k++ {
			got = append(got, ChargeDate("2026-01-31", monthly, k))
		}
		eq(t, got, []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30"})
	})
	t.Run("quarters cross the year", func(t *testing.T) {
		eq(t, ChargeDate("2026-11-15", Cycle{UnitMonth, 3}, 1), "2027-02-15")
	})
	t.Run("leap day yearly", func(t *testing.T) {
		eq(t, ChargeDate("2028-02-29", Cycle{UnitYear, 1}, 1), "2029-02-28")
		eq(t, ChargeDate("2028-02-29", Cycle{UnitYear, 1}, 4), "2032-02-29")
	})
	t.Run("weeks", func(t *testing.T) {
		eq(t, ChargeDate("2026-12-28", Cycle{UnitWeek, 2}, 1), "2027-01-11")
	})
}

func TestChargesBetweenAndNextCharge(t *testing.T) {
	eq(t, ChargesBetween("2026-09-10", monthly, "2026-10-01", "2026-12-10"), []string{"2026-10-10", "2026-11-10", "2026-12-10"})
	eq(t, NextCharge("2026-09-10", monthly, "2026-12-02"), "2026-12-10")
	eq(t, NextCharge("2026-09-10", monthly, "2026-12-10"), "2026-12-10")
	eq(t, NextCharge("2027-01-01", monthly, "2026-12-02"), "2027-01-01")
	eq(t, UpcomingCharge("2026-09-10", monthly, "2026-12-10", "2026-12-10"), "2027-01-10")
	eq(t, UpcomingCharge("2026-09-10", monthly, "2026-12-10", ""), "2026-12-10")
}

func TestDueCharges(t *testing.T) {
	s := Schedule{Cycle: monthly, StartDate: "2026-09-10", TrackFrom: "2026-09-01"}
	eq(t, DueCharges(s, "", "2026-12-02"), []string{"2026-09-10", "2026-10-10", "2026-11-10"})
	eq(t, DueCharges(s, "2026-10-10", "2026-12-02"), []string{"2026-11-10"})
	eq(t, DueCharges(s, "2026-11-10", "2026-12-02"), []string{})
	s2 := s
	s2.TrackFrom = "2026-11-01"
	eq(t, DueCharges(s2, "", "2026-12-02"), []string{"2026-11-10"})
	s3 := s
	s3.EndDate = sp("2026-11-10")
	eq(t, DueCharges(s3, "", "2026-12-02"), []string{"2026-09-10", "2026-10-10"})
	eq(t, DueCharges(s, "2026-11-10", "2026-12-10"), []string{"2026-12-10"})
}

func TestCosts(t *testing.T) {
	eq(t, MonthlyCost(1200, Cycle{UnitYear, 1}), int64(100))
	eq(t, MonthlyCost(3000, Cycle{UnitMonth, 3}), int64(1000))
	eq(t, YearlyCost(1000, Cycle{UnitWeek, 1}), int64(52000))
	eq(t, YearlyCost(2500, monthly), int64(30000))
}

func TestSince(t *testing.T) {
	eq(t, Since("2024-10-05", "2026-12-02"), "2 年 1 个月")
	eq(t, Since("2026-11-20", "2026-12-02"), "12 天")
	eq(t, Since("2025-12-02", "2026-12-02"), "1 年")
	eq(t, DaysFrom("2026-12-02", "2026-12-02"), "今天")
	eq(t, DaysFrom("2026-12-02", "2026-12-03"), "明天")
	eq(t, DaysFrom("2026-12-02", "2027-01-02"), "31 天后")
	eq(t, DaysFrom("2026-12-02", "2026-11-20"), "12 天前")
}

func TestChargeIDIsASyncKey(t *testing.T) {
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(ChargeID("mabc123", "2026-12-02")) {
		t.Fatal("bad charge id")
	}
	eq(t, ChargeID("mabc123", "2026-12-02"), "mabc123-20261202")
	eq(t, CycleLabel(Cycle{UnitMonth, 3}), "每季度")
	eq(t, CycleLabel(Cycle{UnitWeek, 2}), "每 2 周")
	eq(t, CycleShort(Cycle{UnitMonth, 6}), "半年")
	eq(t, CycleShort(Cycle{UnitMonth, 2}), "2个月")
}

// ---------- date.ts, money.ts, docImages.ts, id.ts ----------

func TestDates(t *testing.T) {
	eq(t, AddDays("2026-12-31", 1), "2027-01-01")
	eq(t, AddDays("2026-03-01", -1), "2026-02-28")
	eq(t, AddMonths("2026-12", 1), "2027-01")
	eq(t, AddMonths("2026-01", -13), "2024-12")
	eq(t, DaysInMonth("2028-02"), 29)
	eq(t, MonthOf("2026-12-06"), "2026-12")
	eq(t, MonthLabel("2026-03"), "2026年3月")
	eq(t, Weekday("2026-12-06"), "周日")
	eq(t, LongDate("2026-12-06"), "2026年12月6日 周日")
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, time.Local)
	eq(t, friendlyDateAt("2026-12-06", now), "今天")
	eq(t, friendlyDateAt("2026-12-05", now), "昨天")
	eq(t, friendlyDateAt("2026-12-07", now), "明天")
	eq(t, friendlyDateAt("2026-11-03", now), "11月3日")
	eq(t, friendlyDateAt("2024-11-03", now), "2024年11月3日")
	eq(t, relativeTimeAt(now.UnixMilli()-30_000, now), "刚刚")
	eq(t, relativeTimeAt(now.UnixMilli()-5*60_000, now), "5 分钟前")
	eq(t, relativeTimeAt(time.Date(2026, 12, 6, 9, 5, 0, 0, time.Local).UnixMilli(), now), "09:05")
	eq(t, relativeTimeAt(time.Date(2026, 12, 5, 9, 5, 0, 0, time.Local).UnixMilli(), now), "昨天")
	for q, want := range map[string]string{
		"今天": "2026-12-06", "前天": "2026-12-04", " 明天 ": "2026-12-07", "11-28": "2026-11-28",
		"11月28日": "2026-11-28", "2025-02-03": "2025-02-03", "2025年2月3日": "2025-02-03", "2026/1/5": "2026-01-05",
	} {
		got, ok := parseDayAt(q, now)
		if !ok || got != want {
			t.Fatalf("parseDay(%q) = %q %v, want %q", q, got, ok, want)
		}
	}
	for _, q := range []string{"2-30", "13-01", "0-5", "abc", "2026-02-29"} {
		if _, ok := parseDayAt(q, now); ok {
			t.Fatalf("parseDay(%q) should fail", q)
		}
	}
}

func TestMoney(t *testing.T) {
	eq(t, FormatMoney(123450, false), "1,234.50")
	eq(t, FormatMoney(-5, false), "-0.05")
	eq(t, FormatMoney(5, true), "+0.05")
	eq(t, FormatMoney(0, true), "+0.00")
	eq(t, Yuan(-7250), "-¥72.50")
	eq(t, Yuan(100000000), "¥1,000,000.00")
	for in, want := range map[string]int64{"12.5": 1250, "1,200": 120000, "¥ 3": 300, "0.07": 7, "1.005": -1, "abc": -1, "": -1, "１": -1, "1　": 100} {
		got, ok := ParseMoney(in)
		if want < 0 {
			if ok {
				t.Fatalf("ParseMoney(%q) should fail", in)
			}
			continue
		}
		if !ok || got != want {
			t.Fatalf("ParseMoney(%q) = %d %v, want %d", in, got, ok, want)
		}
	}
	eq(t, jsRound(2.5), 3.0)
	eq(t, jsRound(-2.5), -2.0)
}

func TestImagesOf(t *testing.T) {
	th, n := ImagesOf(`{"type":"doc","content":[{"type":"paragraph"},{"type":"image","attrs":{"src":"https://x/y.png"}},{"type":"image","attrs":{"attachment":"abc"}}]}`)
	eq(t, *th, "https://x/y.png")
	eq(t, n, int64(2))
	th, n = ImagesOf(`{"type":"doc","content":[{"type":"image","attrs":{"attachment":null,"src":""}},{"type":"image","attrs":{"attachment":"abc"}}]}`)
	eq(t, *th, "att:abc")
	eq(t, n, int64(2))
	th, n = ImagesOf(`{"type":"doc","content":[{"type":"paragraph"}]}`)
	if th != nil || n != 0 {
		t.Fatal("no images expected")
	}
	th, n = ImagesOf(`{"type":"image"`)
	if th != nil || n != 0 {
		t.Fatal("bad JSON has none")
	}
	th, n = ImagesOf(`{"type":"doc","content":[{"type":"image"},null]}`)
	if th != nil || n != 0 {
		t.Fatal("a throwing walk has none")
	}
}

func TestNewID(t *testing.T) {
	a := newIDAt(time.UnixMilli(1764979200000))
	if !regexp.MustCompile(`^[0-9a-z]{21}$`).MatchString(a) || !strings.HasPrefix(a, "0"+strconv.FormatInt(1764979200000, 36)) {
		t.Fatalf("bad id %q", a)
	}
	b, c := NewID(), NewID()
	if b == c || len(b) != 21 {
		t.Fatalf("ids %q %q", b, c)
	}
}
