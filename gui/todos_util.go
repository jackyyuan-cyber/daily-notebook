package gui

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Date words and the quick-add parser of Todos.tsx, with the date helpers of
// src/lib/date.ts it uses (friendlyDate, relativeTime, addDays), prefixed
// so as not to clash with other modules' copies.

const isoDay = "2006-01-02"

func todoParseDay(iso string) time.Time {
	d, err := time.ParseInLocation(isoDay, iso, time.Local)
	if err != nil {
		return time.Now()
	}
	return d
}

// todoAddDays is addDays: the day n days after iso.
func todoAddDays(iso string, n int) string {
	return todoParseDay(iso).AddDate(0, 0, n).Format(isoDay)
}

// todoFriendlyDate is friendlyDate: 今天 / 昨天 / 明天, else 12月5日, with
// the year when it is not this year's.
func todoFriendlyDate(iso string) string {
	t := today()
	switch iso {
	case t:
		return "今天"
	case todoAddDays(t, -1):
		return "昨天"
	case todoAddDays(t, 1):
		return "明天"
	}
	d := todoParseDay(iso)
	md := fmt.Sprintf("%d月%d日", int(d.Month()), d.Day())
	if d.Year() == time.Now().Year() {
		return md
	}
	return fmt.Sprintf("%d年%s", d.Year(), md)
}

// todoRelativeTime is relativeTime: 刚刚 / 5 分钟前 / 14:32 / 昨天 / 11月3日.
func todoRelativeTime(ms int64) string {
	at := time.UnixMilli(ms)
	diff := time.Since(at)
	if diff < time.Minute {
		return "刚刚"
	}
	if diff < time.Hour {
		return fmt.Sprintf("%d 分钟前", int(diff/time.Minute))
	}
	iso := at.Format(isoDay)
	if iso == today() {
		return at.Format("15:04")
	}
	return todoFriendlyDate(iso)
}

var todoWeekdays = []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// todoDateLabel is the date field's text: 12月2日 周三, with the year when
// it is not this year's (DateInput.tsx label).
func todoDateLabel(iso string) string {
	d := todoParseDay(iso)
	md := fmt.Sprintf("%d月%d日 %s", int(d.Month()), d.Day(), todoWeekdays[d.Weekday()])
	if d.Year() == time.Now().Year() {
		return md
	}
	return fmt.Sprintf("%d年%s", d.Year(), md)
}

// The words of a quick-add line: a whole word each, between spaces or the
// line's ends (the TSX's lookahead, which RE2 lacks, is the third group).
var (
	quickDueRe = regexp.MustCompile(`(^|\s)(今天|明天|后天|下周|(?:下)?(?:周|星期)[一二三四五六日天])(\s|$)`)
	quickPrRe  = regexp.MustCompile(`(^|\s)[!！](高|中|低|[123])(\s|$)`)
	spacesRe   = regexp.MustCompile(`\s+`)
)

// quickTodo is a parsed quick-add line.
type quickTodo struct {
	Title    string
	Due      string // "" for none
	Priority int64
}

// parseQuickTodo reads 今天 / 明天 / 后天 / 下周 / 周一…周日 (下周五, 星期天)
// and !高 / !中 / !低 (or !1–3) out of a quick-add line (parseQuickTodo).
func parseQuickTodo(input, base string) quickTodo {
	var q quickTodo
	title := input
	if m := quickDueRe.FindStringSubmatchIndex(title); m != nil {
		w := title[m[4]:m[5]]
		rel := map[string]int{"今天": 0, "明天": 1, "后天": 2, "下周": 7}
		if n, ok := rel[w]; ok {
			q.Due = todoAddDays(base, n)
		} else {
			next := strings.HasPrefix(w, "下")
			r := []rune(w)
			last := string(r[len(r)-1])
			if last == "天" {
				last = "日"
			}
			target := (strings.Index("一二三四五六日", last)/len("一") + 1) % 7 // Sunday is 0
			cur := int(todoParseDay(base).Weekday())
			diff := (target - cur + 7) % 7
			if diff == 0 {
				diff = 7
			}
			if next && diff < 7 {
				diff += 7
			}
			q.Due = todoAddDays(base, diff)
		}
		title = title[:m[3]] + title[m[6]:]
	}
	if m := quickPrRe.FindStringSubmatchIndex(title); m != nil {
		switch p := title[m[4]:m[5]]; p {
		case "低", "1":
			q.Priority = 1
		case "中", "2":
			q.Priority = 2
		case "高", "3":
			q.Priority = 3
		}
		title = title[:m[3]] + title[m[6]:]
	}
	q.Title = strings.TrimSpace(spacesRe.ReplaceAllString(title, " "))
	return q
}
