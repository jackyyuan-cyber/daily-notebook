package gui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// seedJournal writes entries: today, two days ago with a picture, and a
// day last month; it returns the dates.
func seedJournal(t *testing.T, a *App) []string {
	t.Helper()
	st := a.Store
	img := image.NewRGBA(image.Rect(0, 0, 64, 40))
	for y := range 40 {
		for x := range 64 {
			img.Set(x, y, color.RGBA{uint8(80 + x*2), uint8(120 + y), 180, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	att, err := st.SaveAttachment(store.AttachmentInput{Mime: "image/png", Data: buf.Bytes(), Width: 64, Height: 40})
	if err != nil {
		t.Fatal(err)
	}
	day := today()
	dates := []string{day, store.AddDays(day, -2), store.AddDays(day, -35)}
	contents := []struct{ content, plain string }{
		{`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"早上跑步五公里，下午整理同步方案"}]}]}`, "早上跑步五公里，下午整理同步方案"},
		{`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"和朋友去看展"}]},{"type":"image","attrs":{"attachment":"` + att + `"}}]}`, "和朋友去看展"},
		{`{"type":"doc","content":[{"type":"image","attrs":{"attachment":"` + att + `"}}]}`, ""},
	}
	for i, d := range dates {
		id, err := st.EnsureJournal(d)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SaveNoteContent(id, store.NoteContentPatch{Content: contents[i].content, Plain: contents[i].plain, Tags: []string{}, OpenTasks: []string{}}); err != nil {
			t.Fatal(err)
		}
	}
	return dates
}

func TestJournalListLayouts(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a := newTestApp(t, l, theme)
			dates := seedJournal(t, a)
			a.Go(SecJournal)
			a.OpenJournal(dates[1], false)
			tt := newTester(a)
			tt.Frame()
			waitThumbs(tt)
			if !tt.HasText(store.MonthLabel(monthOf(dates[1]))) || !tt.HasText("最近") || !tt.HasText("和朋友去看展") {
				t.Fatalf("%s: %q", l, tt.Texts())
			}
			if !tt.HasText("回到今天") || !tt.HasText("1 张图片") {
				t.Errorf("%s: %q", l, tt.Texts())
			}
			snapshot(t, tt, "journal-"+string(l)+"-"+theme)
		}
	}
}

// waitThumbs lets the thumbnails decoding in the background come in.
func waitThumbs(tt *ui.Tester) {
	for range 20 {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
}

func TestJournalCalendar(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	dates := seedJournal(t, a)
	a.Go(SecJournal)
	tt := newTester(a)
	tt.Frame()
	if tt.HasText("回到今天") {
		t.Error("回到今天 shows on today")
	}
	month := monthOf(today())
	if err := tt.Click("上个月"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(store.MonthLabel(store.AddMonths(month, -1))) {
		t.Fatalf("month did not move back: %q", tt.Texts())
	}
	// Clicking a day of that month opens it.
	prev := store.AddMonths(month, -1) + "-15"
	if err := tt.Click(store.FriendlyDate(prev)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.JournalDate != prev {
		t.Errorf("opened %q, want %q", a.JournalDate, prev)
	}
	if err := tt.Click("回到今天"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.JournalDate != today() || !tt.HasText(store.MonthLabel(month)) {
		t.Errorf("回到今天: %q, %q", a.JournalDate, tt.Texts())
	}
	// A recent row opens its day; its menu trashes it, with undo.
	if err := tt.Click("和朋友去看展"); err != nil {
		t.Fatal(err)
	}
	if a.JournalDate != dates[1] {
		t.Errorf("row opened %q", a.JournalDate)
	}
	if err := tt.RightClick("和朋友去看展"); err != nil {
		t.Fatal(err)
	}
	if m := tt.Menu(); !slices.Contains(m, "在右侧打开") || !slices.Contains(m, "移到回收站") {
		t.Fatalf("menu %q", m)
	}
	if err := tt.ChooseMenuItem("移到回收站"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("和朋友去看展") || !tt.HasText("日记已移到回收站") {
		t.Fatalf("not trashed: %q", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("和朋友去看展") {
		t.Error("undo did not bring it back")
	}
}
