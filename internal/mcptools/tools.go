package mcptools

// The tools agents get over MCP (src/mcp/tools.ts): everything a person can
// do in the app's notes, journal, todos, ledger and trips, through the same
// queries (internal/store) and the same document conversion (markdown.go)
// the screens use.
//
// Conventions for agents: money in yuan (or the trip currency's units) as
// decimal numbers, stored as integer hundredths; dates as YYYY-MM-DD in local
// time; note bodies as Markdown. Deleting only ever moves things to the trash
// or a tombstone, as the app's own delete does, so it can be undone there.

import (
	"math"

	"daily-notebook/internal/store"
)

// Effects is what a tool call changed, for the window: notes (by id) changed
// behind open editors, which must reload, and what to tell the person at the
// screen.
type Effects struct {
	Notes []string
	Said  []string
}

func (fx *Effects) note(id string) {
	for _, x := range fx.Notes {
		if x == id {
			return
		}
	}
	fx.Notes = append(fx.Notes, id)
}

func (fx *Effects) say(s string) { fx.Said = append(fx.Said, s) }

// call is one run of a tool.
type call struct {
	srv *Server
	st  *store.Store
	a   args
	fx  *Effects
}

type tool struct {
	name, title, description string
	inputSchema              obj
	annotations              obj
	run                      func(c *call) (any, error)
}

// reads reports a tool that changes nothing: its readOnlyHint, the one
// place that says so.
func (t *tool) reads() bool { return t.annotations.get("readOnlyHint") == true }

// ---------- JSON Schema shorthands ----------

func sStr(d string) obj { return obj{{"type", "string"}, {"description", d}} }

func sDate(d string) obj {
	return obj{{"type", "string"}, {"pattern", dateReSource}, {"description", d}}
}

func sNum(d string) obj { return obj{{"type", "number"}, {"description", d}} }

// sInt is S.int(description, minimum = 0, maximum?).
func sInt(d string, minMax ...int) obj {
	lo := 0
	var hi any = undef
	if len(minMax) > 0 {
		lo = minMax[0]
	}
	if len(minMax) > 1 {
		hi = minMax[1]
	}
	return obj{{"type", "integer"}, {"minimum", lo}, {"maximum", hi}, {"description", d}}
}

func sBool(d string) obj { return obj{{"type", "boolean"}, {"description", d}} }

func sNullable(d string) obj {
	return obj{{"type", []any{"string", "null"}}, {"description", d}}
}

func sStrs(d string) obj {
	return obj{{"type", "array"}, {"items", obj{{"type", "string"}}}, {"description", d}}
}

func sEnum(values []string, d string) obj {
	return obj{{"type", "string"}, {"enum", values}, {"description", d}}
}

func schema(props obj, required ...string) obj {
	if required == nil {
		required = []string{}
	}
	return obj{{"type", "object"}, {"properties", props}, {"required", required}, {"additionalProperties", false}}
}

var (
	annRead   = obj{{"readOnlyHint", true}, {"openWorldHint", false}}
	annWrite  = obj{{"readOnlyHint", false}, {"destructiveHint", false}, {"openWorldHint", false}}
	annRemove = obj{{"readOnlyHint", false}, {"destructiveHint", true}, {"idempotentHint", true}, {"openWorldHint", false}}
)

var downloadImagesSchema = sBool(
	"是否把这次写入的网络图片下载保存进笔记（离线可看、随笔记同步），默认 false 只引用网络地址。下载失败的保持网络图片，并在结果的 images.failed 里列出",
)

// withImages is the blocks with their web images stored, when the agent
// asked for download_images; images is undef otherwise.
func (c *call) withImages(blocks []*jnode) ([]*jnode, any, error) {
	if err := c.linkVideos(blocks); err != nil {
		return nil, nil, err
	}
	dl, err := c.a.flag("download_images")
	if err != nil || !dl {
		return blocks, undef, err
	}
	r := keepImages(blocks, c.srv.storeWebImage)
	failed := make([]any, len(r.Failed))
	for i, f := range r.Failed {
		failed[i] = obj{{"url", f.URL}, {"error", f.Error}}
	}
	return r.Blocks, obj{{"downloaded", r.Kept}, {"failed", failed}}, nil
}

// linkVideos gives the videos of this notebook's files written back
// ([视频：…](media:file)) the ID of their media row, which keeps the file
// from being retired as unused (store.RetireUnusedMedia).
func (c *call) linkVideos(blocks []*jnode) error {
	for _, b := range blocks {
		if b.Type == "blockquote" {
			if err := c.linkVideos(b.Content); err != nil {
				return err
			}
			continue
		}
		file := b.Attrs.str("file")
		if b.Type != "video" || file == "" || b.Attrs.str("media") != "" {
			continue
		}
		id, err := c.st.MediaIDByFile(file)
		if err != nil {
			return err
		}
		if id == "" {
			return terr("找不到视频文件 media:" + file + "：只能写回笔记里已有的视频")
		}
		b.Attrs = b.Attrs.set("media", rawStr(id))
	}
	return nil
}

// jsSlice is the indexes of Array.prototype.slice(start, end) on n items.
func jsSlice(n int, start, end float64) (int, int) {
	idx := func(x float64) int {
		if math.IsNaN(x) {
			return 0
		}
		x = math.Trunc(x)
		if x < 0 {
			x += float64(n)
			if x < 0 {
				return 0
			}
		}
		if x > float64(n) {
			return n
		}
		return int(x)
	}
	s, e := idx(start), idx(end)
	if e < s {
		e = s
	}
	return s, e
}

func or[T comparable](v *T, fallback T) T {
	if v == nil {
		return fallback
	}
	return *v
}

func buildTools() []*tool {
	var all []*tool
	for _, group := range [][]*tool{generalTools(), noteTools(), journalTools(), todoTools(), ledgerTools(), subscriptionTools(), tripTools()} {
		all = append(all, group...)
	}
	return all
}

// ---------- Everything ----------

func generalTools() []*tool {
	return []*tool{
		{
			name:        "get_overview",
			title:       "概览",
			description: "今天的日期，以及笔记、日记、待办、本月收支、进行中事项的概况。适合在开始时调用一次。",
			inputSchema: schema(obj{}),
			annotations: annRead,
			run: func(c *call) (any, error) {
				t := store.Today()
				m := store.MonthOf(t)
				counts, err := c.st.Counts()
				if err != nil {
					return nil, err
				}
				todos, err := c.st.TodoCounts()
				if err != nil {
					return nil, err
				}
				totals, err := c.st.MonthlyTotals(m, m, store.ScopeAll)
				if err != nil {
					return nil, err
				}
				journal, err := c.st.JournalDatesInMonth(m)
				if err != nil {
					return nil, err
				}
				todayEntry, err := c.st.FindJournal(t)
				if err != nil {
					return nil, err
				}
				trips, err := c.st.ListTrips()
				if err != nil {
					return nil, err
				}
				folders, err := c.st.ListFolders()
				if err != nil {
					return nil, err
				}
				var month store.MonthTotal
				if len(totals) > 0 {
					month = totals[0]
				}
				active := []any{}
				for _, x := range trips {
					if x.Archived == 0 {
						active = append(active, obj{{"id", x.ID}, {"name", x.Name}, {"start_date", x.StartDate}, {"end_date", x.EndDate}})
					}
				}
				return obj{
					{"today", t},
					{"weekday", store.Weekday(t)},
					{"notes", counts.Notes},
					{"folders", len(folders.Flat)},
					{"trash", counts.Trash},
					{"journal_days_this_month", len(journal)},
					{"journal_today", todayEntry != nil && jsTrim(todayEntry.Plain) != ""},
					{"todos", obj{{"due_today_or_overdue", todos.Today}, {"upcoming", todos.Upcoming}, {"open", todos.All}, {"done", todos.Done}}},
					{"this_month", obj{{"month", m}, {"income", money(month.Income)}, {"expense", money(month.Expense)}, {"balance", money(month.Income - month.Expense)}}},
					{"active_trips", active},
				}, nil
			},
		},
		{
			name:        "search",
			title:       "搜索",
			description: "在笔记、日记、待办和账目里搜索文字（账目也按分类名匹配）。返回 type、id、标题、片段和日期。",
			inputSchema: schema(obj{{"query", sStr("要搜索的文字")}}, "query"),
			annotations: annRead,
			run: func(c *call) (any, error) {
				q, err := c.a.reqStr("query")
				if err != nil {
					return nil, err
				}
				q = jsTrim(q)
				if q == "" {
					return nil, terr("query 不能为空")
				}
				hits, err := c.st.Search(q, keysNamed(q), fullLabel)
				if err != nil {
					return nil, err
				}
				return obj{{"results", searchHits(hits)}}, nil
			},
		},
	}
}
