package gui

import (
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// seedSubs adds a few subscriptions, one in dollars and one stopped, with
// their past charges recorded; it returns the dollar one's id.
func seedSubs(t *testing.T, st *store.Store) string {
	t.Helper()
	td := store.Today()
	add := func(in store.SubscriptionInput) string {
		in.TrackFrom = in.StartDate
		id, err := st.SaveSubscription(in, "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	add(store.SubscriptionInput{Name: "iCloud+ 200GB", Amount: 2100, Category: "cloud", Unit: store.UnitMonth, Every: 1, StartDate: store.AddDays(td, -80)})
	add(store.SubscriptionInput{Name: "Netflix 高级版", Amount: 6800, Category: "vip", Unit: store.UnitMonth, Every: 1, StartDate: store.AddDays(td, -29)})
	gpt := add(store.SubscriptionInput{Name: "ChatGPT Plus", Amount: 2000, Cur: "USD", Rate: 7.2, Category: "software", Unit: store.UnitMonth, Every: 1,
		StartDate: store.AddDays(td, -40), Note: "工作用"})
	add(store.SubscriptionInput{Name: "网易云音乐", Amount: 8800, Category: "vip", Unit: store.UnitYear, Every: 1, StartDate: store.AddDays(td, -200)})
	add(store.SubscriptionInput{Name: "房租", Amount: 450000, Category: "housing", Unit: store.UnitMonth, Every: 3, StartDate: store.AddDays(td, -10)})
	gym := add(store.SubscriptionInput{Name: "健身房", Amount: 30000, Category: "sports", Unit: store.UnitMonth, Every: 1, StartDate: store.AddDays(td, -100)})
	if err := st.SetSubscriptionStopped(gym, true); err != nil {
		t.Fatal(err)
	}
	return gpt
}

func TestSubsSnapshots(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a := ledgerViewApp(t, l, theme, LedgerSubs)
			gpt := seedSubs(t, a.Store)
			tt := newTester(a)
			tt.Frame()
			name := string(l) + "-" + theme + "-subs"
			snapshot(t, tt, name)
			a.OpenSub(gpt, false)
			tt.Frame()
			snapshot(t, tt, name+"-detail")
			a.OpenSub(gpt, true)
			tt.Frame()
			snapshot(t, tt, name+"-edit")
			a.OpenSub("new", false)
			tt.Frame()
			snapshot(t, tt, name+"-new")
		}
	}
}

func TestSubsEmpty(t *testing.T) {
	a := ledgerViewApp(t, LayoutConsole, "light", LedgerSubs)
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("没有订阅") || tt.HasText("概览") {
		t.Errorf("empty: %q", tt.Texts())
	}
}

func TestSubAddFromBrand(t *testing.T) {
	a := ledgerViewApp(t, LayoutConsole, "light", LedgerSubs)
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("新订阅"); err != nil {
		t.Fatal(err)
	}
	if a.SubID != "new" {
		t.Fatalf("new: %q", a.SubID)
	}
	if err := tt.Click("Claude"); err != nil {
		t.Fatal(err)
	}
	f := a.LedgerViewOf(LedgerSubs).(*subsView).form
	if f.name != "Claude" || f.cur != "USD" || f.cat != "software" {
		t.Fatalf("picked: %+v", f)
	}
	f.rate = "7.2"
	if err := tt.Click("金额"); err != nil {
		t.Fatal(err)
	}
	tt.Type("20")
	tt.Frame()
	if !tt.HasText("≈ ¥144.00") {
		t.Errorf("CNY: %q", tt.Texts())
	}
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	subs, _ := a.Store.ListSubscriptions()
	if len(subs) != 1 || subs[0].Name != "Claude" || subs[0].Amount != 2000 || subs[0].Cur != "USD" || subs[0].Rate != 7.2 || a.SubID != subs[0].ID {
		t.Fatalf("saved: %+v, open %q", subs, a.SubID)
	}
	tt.Frame()
	if !tt.HasText("$20.00/月") {
		t.Errorf("detail: %q", tt.Texts())
	}
}

func TestSubStopDeleteUndo(t *testing.T) {
	a := ledgerViewApp(t, LayoutConsole, "light", LedgerSubs)
	gpt := seedSubs(t, a.Store)
	tt := newTester(a)
	a.OpenSub(gpt, false)
	tt.Frame()
	if err := tt.Click("停用"); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.Store.GetSubscription(gpt); s.EndDate == nil {
		t.Fatal("not stopped")
	}
	tt.Frame()
	if err := tt.Click("恢复"); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.Store.GetSubscription(gpt); s.EndDate != nil {
		t.Fatal("not resumed")
	}
	if err := tt.Click("编辑订阅"); err != nil {
		t.Fatal(err)
	}
	if !a.SubEditing {
		t.Fatal("editing")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.Store.GetSubscription(gpt); s != nil || a.SubID != "" {
		t.Fatalf("deleted: %+v, open %q", s, a.SubID)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.Store.GetSubscription(gpt); s == nil || a.SubID != gpt {
		t.Fatalf("restored: %+v, open %q", s, a.SubID)
	}
}

func TestSubsListKeysAndEscape(t *testing.T) {
	a := ledgerViewApp(t, LayoutConsole, "light", LedgerSubs)
	seedSubs(t, a.Store)
	tt := newTester(a)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	if a.SubID == "" {
		t.Fatal("down picks the first")
	}
	first := a.SubID
	tt.Key(0, ui.KeyDown)
	if a.SubID == first {
		t.Error("down moves on")
	}
	a.OpenSub(first, true)
	tt.Frame()
	// Escape closes the menu open over the form first, then the form.
	if err := tt.Click("人民币 CNY"); err != nil {
		t.Fatal(err)
	}
	if len(tt.Menu()) == 0 && !tt.HasText("美元 USD") {
		t.Logf("no menu open: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !a.SubEditing {
		t.Fatal("escape in the menu closed the form")
	}
	tt.Key(0, ui.KeyEscape)
	if a.SubEditing || a.SubID != first {
		t.Errorf("escape closes the form: %q %v", a.SubID, a.SubEditing)
	}
}

func TestBrands(t *testing.T) {
	of := func(n string) string {
		if b := BrandOf(n); b != nil {
			return b.Name
		}
		return ""
	}
	for in, want := range map[string]string{
		"Netflix 高级版": "Netflix", "YouTube Music 家庭": "YouTube Music", "youtube premium": "YouTube Premium",
		"QQ音乐 豪华绿钻": "QQ 音乐", "QQ 超级会员": "QQ 会员", "阿里云盘": "阿里云盘", "阿里云 ECS": "阿里云",
		"ChatGPT Plus": "ChatGPT", "Claude Max": "Claude", "房租": "",
	} {
		if got := of(in); got != want {
			t.Errorf("BrandOf(%q) = %q, want %q", in, got, want)
		}
	}
	seen := map[string]bool{}
	for i := range Brands {
		b := &Brands[i]
		if of(b.Name) != b.Name || seen[b.Name] {
			t.Errorf("%q does not find itself, or repeats", b.Name)
		}
		seen[b.Name] = true
		if b.Logo == "" && b.Art == "" && b.Glyph == "" {
			t.Errorf("%q has no mark", b.Name)
		}
		if b.Logo != "" || b.Art != "" {
			if s := brandSVG(b); s == nil || len(s.Unsupported()) > 0 {
				t.Errorf("%q: mark %v", b.Name, s.Unsupported())
			}
		}
		if b.Glyph != "" && !HasIcon(b.Glyph) {
			t.Errorf("%q: no icon %q", b.Name, b.Glyph)
		}
	}
	if len(BrandPicks) <= 10 {
		t.Errorf("picks: %d", len(BrandPicks))
	}
	names := func(bs []Brand) []string {
		var out []string
		for _, b := range bs {
			out = append(out, b.Name)
		}
		return out
	}
	if got := names(SuggestBrands("apple", 8)); len(got) != 4 || got[0] != "Apple Music" || got[3] != "Apple One" {
		t.Errorf("apple: %q", got)
	}
	if got := names(SuggestBrands("网盘", 8)); len(got) != 2 || got[0] != "百度网盘" || got[1] != "夸克网盘" {
		t.Errorf("网盘: %q", got)
	}
	if got := SuggestBrands("Netflix", 8); len(got) != 0 {
		t.Errorf("Netflix: %q", names(got))
	}
}

// TestBrandTiles draws every brand's tile, in each size, to look at.
func TestBrandTiles(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		a := newTestApp(t, LayoutConsole, theme)
		view := func(c *ui.Context) {
			a.pal = NewPalette(theme == "dark", a.Prefs.Accent, a.Prefs.Layout)
			ui.Column(c).Fill().Padding(16).Gap(8).Background(a.P().BgMain).Children(func() {
				for _, size := range []string{"md", "sm", "xs"} {
					ui.Row(c.Key(size)).Wrap().Gap(6).Children(func() {
						for i := range Brands {
							a.BrandTile(c.Key(i), &Brands[i], size)
						}
					})
				}
			})
		}
		tt := ui.NewTesterWith(view, 900, 300, ui.TesterOptions{Dark: theme == "dark"})
		tt.Frame()
		snapshot(t, tt, "brands-"+theme)
	}
}
