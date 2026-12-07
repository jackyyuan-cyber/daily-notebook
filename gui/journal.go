package gui

import (
	"fmt"
	"strconv"
	"strings"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

// The journal list (JournalList in src/features/journal/Journal.tsx): the
// month calendar, with a dot on the days that have an entry, and the recent
// entries. The day itself shows in the editor panes (DocArea).

func init() {
	registerSection(SecJournal, func(a *App) SectionView { return &journalSection{a: a} })
}

type journalSection struct {
	a *App
	// month is the calendar's month; it follows the open day.
	month    string
	followed string
}

func (s *journalSection) ListTitle() string { return "日记" }

func (s *journalSection) ListActions(c *ui.Context) {
	a := s.a
	t := today()
	if a.JournalDate != t {
		if nlGhostBtn(a, c.Key("jl-today"), "回到今天", "", false).Padding(0, 6).Tooltip("回到今天  ⌘J").Clicked() {
			a.OpenJournal(t, false)
		}
	}
}

func (s *journalSection) Page(c *ui.Context) { s.a.DocArea(c) }

func (s *journalSection) List(c *ui.Context) {
	a := s.a
	if s.followed != a.JournalDate {
		s.followed = a.JournalDate
		s.month = monthOf(a.JournalDate)
	}
	var entries []store.NoteSummary
	written := map[string]bool{}
	if a.Store != nil {
		entries = Load(a, "jl-entries", a.Store.ListJournal)
		month := s.month
		if w := Load(a, "jl-written:"+month, func() (map[string]bool, error) { return a.Store.JournalDatesInMonth(month) }); w != nil {
			written = w
		}
	}
	// Days that only exist because they were opened have nothing to list.
	var recent []store.NoteSummary
	for _, e := range entries {
		if (e.Snippet != "" || e.ImageCount > 0) && e.JournalDate != nil {
			recent = append(recent, e)
		}
	}
	if a.consoleMotion() {
		dates := make([]string, len(recent))
		for i, e := range recent {
			dates[i] = *e.JournalDate
		}
		if d, ok := trListKeys(a, c, dates, a.JournalDate); ok {
			a.OpenJournal(d, false)
		}
	}
	ui.Scroll(c.Key("jl-scroll")).Grow(1).MinHeight(0).Padding(4, 4, 16, 4).Children(func() {
		ui.Column(c).AlignItems(ui.Stretch).Children(func() {
			s.calendar(c, written)
			if len(recent) > 0 {
				Txt(c, "最近", FsSm, a.P().Text3).FontWeight(500).Padding(16, 8, 4, 8)
			}
			ui.Column(c).Gap(1).AlignItems(ui.Stretch).Children(func() {
				for _, e := range recent {
					s.row(c, e)
				}
			})
		})
	})
}

// calendar is .jcal: the month and its arrows, then the days, weeks
// starting on Monday.
func (s *journalSection) calendar(c *ui.Context, written map[string]bool) {
	a := s.a
	p := a.P()
	t := today()
	ui.Column(c).AlignItems(ui.Stretch).Padding(0, 0, 12, 0).Margin(0, 0, 4, 0).Children(func() {
		// Inset 10px like the rows' text below it.
		ui.Row(c).Height(32).Gap(2).Padding(0, 0, 0, 10).AlignItems(ui.Center).Children(func() {
			Txt(c, store.MonthLabel(s.month), Fs, p.Text).FontWeight(600).FontFeatures("tnum").Grow(1)
			if a.IconBtn(c.Key("jl-prev"), "chevron-left", "上个月", CtlSm).Clicked() {
				s.month = store.AddMonths(s.month, -1)
			}
			if a.IconBtn(c.Key("jl-next"), "chevron-right", "下个月", CtlSm).Clicked() {
				s.month = store.AddMonths(s.month, 1)
			}
		})
		first := store.ParseISODate(s.month + "-01")
		offset := (int(first.Weekday()) + 6) % 7
		cells := make([]string, offset)
		for d := 1; d <= store.DaysInMonth(s.month); d++ {
			cells = append(cells, fmt.Sprintf("%s-%02d", s.month, d))
		}
		for len(cells)%7 != 0 {
			cells = append(cells, "")
		}
		ui.Column(c).Gap(2).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Gap(2).Children(func() {
				for _, wd := range []string{"一", "二", "三", "四", "五", "六", "日"} {
					Txt(c, wd, FsXs, p.Text3).Grow(1).Basis(0).Height(24).FixedLineHeight(24).TextAlign(ui.Center)
				}
			})
			for w := 0; w < len(cells); w += 7 {
				ui.Row(c.Key(w)).Gap(2).Children(func() {
					for _, d := range cells[w : w+7] {
						if d == "" {
							ui.Box(c).Grow(1).Basis(0).Height(32)
							continue
						}
						s.day(c, d, t, written[d])
					}
				})
			}
		})
		// The rule under the calendar starts and ends with its content;
		// 液态玻璃 has none, the space before 最近 divides.
		if a.Layout() != LayoutGlass {
			ui.Box(c).Absolute().Left(10).Right(10).Bottom(0).Height(1).Background(p.Border).PassThrough()
		}
	})
}

func (s *journalSection) day(c *ui.Context, d, t string, written bool) {
	a := s.a
	p := a.P()
	selected := d == a.JournalDate
	b := ui.ButtonBase(c.Key(d)).Grow(1).Basis(0).Height(32).Radius(Radius).Center().Label(store.FriendlyDate(d))
	color, weight, dot := p.Text, 400, p.Text3
	if d > t {
		color = p.Text3
	}
	if d == t {
		color, weight, dot = p.Accent, 600, p.Accent
	}
	glass := a.Layout() == LayoutGlass
	switch {
	case glass:
		// The open day's tint glides from the day open before.
		b.Radius(RadiusLg)
		a.glassRowStates(b, selected)
		if selected {
			weight, dot = 600, p.Accent
		}
	case selected:
		// The open day: a tint with a hairline, no solid block.
		b.Background(p.Selected).InsetShadow(0, 0, 0, 1, p.AccentLine)
		weight, dot = 600, p.Accent
	case b.Hovered():
		b.Background(p.Hover)
	}
	b.Children(func() {
		if selected && glass {
			a.glassSelection(c, "calendar", RadiusLg)
		}
		n, _ := strconv.Atoi(d[8:])
		Txt(c, strconv.Itoa(n), Fs, color).FontWeight(weight).FontFeatures("tnum")
		if written {
			ui.Row(c).Absolute().Left(0).Right(0).Bottom(4).Justify(ui.Center).PassThrough().Children(func() {
				ui.Box(c).Size(4, 4).Radius(2).Background(dot)
			})
		}
	})
	if b.Clicked() {
		a.OpenJournal(d, false)
	}
}

// row is a recent entry: the day, its text or its pictures, a thumbnail.
func (s *journalSection) row(c *ui.Context, e store.NoteSummary) {
	a := s.a
	p := a.P()
	date := *e.JournalDate
	r := a.ListRow(c.Key(e.ID), date == a.JournalDate, func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Baseline).MinWidth(0).Children(func() {
					Txt(c, store.FriendlyDate(date), Fs, p.Text).FontWeight(500).NoWrap().Shrink(0)
					Txt(c, store.Weekday(date), FsSm, p.Text3).NoWrap()
				})
				if e.Snippet != "" {
					Txt(c, e.Snippet, FsSm, p.Text2).LineHeight(1.5).MaxLines(2).Margin(2, 0, 0, 0)
				} else {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Margin(2, 0, 0, 0).Children(func() {
						ui.Icon(c, Icon("image")).Size(12, 12).TextColor(p.Text3)
						Txt(c, fmt.Sprintf("%d 张图片", e.ImageCount), FsSm, p.Text3)
					})
				}
			})
			if e.Thumb != nil && *e.Thumb != "" {
				thumbView(a, c, *e.Thumb)
			}
		})
	}).Label(store.FriendlyDate(date))
	if r.Clicked() {
		if r.ClickModifiers()&ui.Alt != 0 {
			t := JournalTab(date)
			a.OpenSplit(&t)
		} else {
			a.OpenJournal(date, false)
		}
	}
	r.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp && ev.Button == 2 && !ev.Canceled {
			a.OpenJournal(date, true)
		}
	})
	r.ContextMenu(func(m *ui.Menu) {
		if nlIcon(m.Item("在右侧打开").ID("split"), "columns-2").Chosen() {
			t := JournalTab(date)
			a.OpenSplit(&t)
		}
		m.Separator()
		if nlIcon(m.Item("移到回收站").ID("trash").Danger(), "trash-2").Chosen() {
			jlTrash(a, c, e.ID)
		}
	})
}

// jlTrash moves a day's entry to the trash and offers undo. A pane showing
// that day starts over empty; writing there again begins a new entry.
func jlTrash(a *App, c *ui.Context, id string) {
	if a.Store == nil {
		return
	}
	if err := a.Store.TrashNote(id); err != nil {
		return
	}
	a.DocsReplaced([]string{id})
	a.Rev++
	c.ToastAction("日记已移到回收站", "撤销", func() {
		_ = a.Store.RestoreNote(id)
		a.DocsReplaced([]string{id})
		a.Rev++
	})
}

// thumbView is Thumb.tsx: a 48 square of a note's first image, an
// attachment ("att:<id>") decoded once in the background, or a web image.
func thumbView(a *App, c *ui.Context, ref string) {
	p := a.P()
	box := ui.Box(c.Key("thumb:"+ref)).Size(48, 48).Shrink(0).Radius(Radius).Clip().Background(p.Surface2).InsetShadow(0, 0, 0, 1, p.Border)
	box.Children(func() {
		if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
			netimage.Image(c, ref, netimage.Options{MaxSide: 144, Placeholder: p.Surface2}).Size(48, 48)
			return
		}
		if bmp := thumbBitmap(a, ref); bmp != nil {
			ui.Image(c, bmp).Size(48, 48).Fit(ui.Cover)
		}
	})
}

type thumbEntry struct {
	bmp     *ui.Bitmap
	loading bool
	// rev is the store revision of a failed load: a sync may bring the
	// image, so a later revision tries again.
	rev int
}

// thumbBitmap is an attachment's thumbnail, nil while it loads.
func thumbBitmap(a *App, ref string) *ui.Bitmap {
	id, ok := strings.CutPrefix(ref, "att:")
	if !ok || a.Store == nil {
		return nil
	}
	cache := Local(a, "thumbs", func() *map[string]*thumbEntry { m := map[string]*thumbEntry{}; return &m })
	e := (*cache)[id]
	if e == nil {
		e = &thumbEntry{rev: -1}
		(*cache)[id] = e
	}
	if e.bmp != nil || e.loading || e.rev == a.Rev {
		return e.bmp
	}
	e.loading = true
	st := a.Store
	go func() {
		var bmp *ui.Bitmap
		if att, err := st.GetAttachment(id); err == nil && att != nil && len(att.Data) > 0 {
			bmp, _ = ui.DecodeBitmapScaled(att.Data, 192)
		}
		a.Update(func() {
			e.loading = false
			e.bmp = bmp
			if bmp == nil {
				e.rev = a.Rev
			}
			a.Invalidate()
		})
	}()
	return nil
}
