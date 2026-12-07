package store

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Calendar dates as YYYY-MM-DD strings in local time (lib/date.ts).

// ToISODate is t's calendar date as YYYY-MM-DD, in t's location (local for
// time.Now and time.UnixMilli).
func ToISODate(t time.Time) string {
	return fmt.Sprintf("%d-%02d-%02d", t.Year(), int(t.Month()), t.Day())
}

// jsNum is Number(s) for the integer parts of a date: blank is 0.
func jsNum(s string) int {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return int(f)
}

// ParseISODate is local midnight of YYYY-MM-DD; a missing month or day is 1.
func ParseISODate(s string) time.Time {
	parts := strings.Split(s, "-")
	y, m, d := jsNum(parts[0]), 1, 1
	if len(parts) > 1 {
		m = jsNum(parts[1])
	}
	if len(parts) > 2 {
		d = jsNum(parts[2])
	}
	return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.Local)
}

// Today is the local date.
func Today() string { return ToISODate(time.Now()) }

// AddDays moves a date by days (negative for earlier).
func AddDays(iso string, days int) string {
	d := ParseISODate(iso)
	return ToISODate(time.Date(d.Year(), d.Month(), d.Day()+days, 0, 0, 0, 0, time.Local))
}

// MonthOf is the YYYY-MM of a date.
func MonthOf(iso string) string {
	if len(iso) < 7 {
		return iso
	}
	return iso[:7]
}

// AddMonths moves a YYYY-MM month by delta months.
func AddMonths(month string, delta int) string {
	parts := strings.Split(month, "-")
	y, m := jsNum(parts[0]), 0
	if len(parts) > 1 {
		m = jsNum(parts[1])
	}
	d := time.Date(y, time.Month(m+delta), 1, 0, 0, 0, 0, time.Local)
	return fmt.Sprintf("%d-%02d", d.Year(), int(d.Month()))
}

// DaysInMonth is how many days a YYYY-MM month has.
func DaysInMonth(month string) int {
	parts := strings.Split(month, "-")
	y, m := jsNum(parts[0]), 0
	if len(parts) > 1 {
		m = jsNum(parts[1])
	}
	return time.Date(y, time.Month(m+1), 0, 0, 0, 0, 0, time.Local).Day()
}

var weekdays = [7]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// Weekday is a date's day of the week: 周一 … 周日.
func Weekday(iso string) string { return weekdays[ParseISODate(iso).Weekday()] }

// FriendlyDate is 今天 / 昨天 / 明天 / 11月3日 / 2024年11月3日.
func FriendlyDate(iso string) string { return friendlyDateAt(iso, time.Now()) }

func friendlyDateAt(iso string, now time.Time) string {
	t := ToISODate(now)
	switch iso {
	case t:
		return "今天"
	case AddDays(t, -1):
		return "昨天"
	case AddDays(t, 1):
		return "明天"
	}
	d := ParseISODate(iso)
	md := fmt.Sprintf("%d月%d日", int(d.Month()), d.Day())
	if d.Year() == now.Year() {
		return md
	}
	return fmt.Sprintf("%d年%s", d.Year(), md)
}

// LongDate is "2026年11月3日 周二".
func LongDate(iso string) string {
	d := ParseISODate(iso)
	return fmt.Sprintf("%d年%d月%d日 %s", d.Year(), int(d.Month()), d.Day(), Weekday(iso))
}

// RelativeTime is a time (epoch ms) for list rows: 刚刚 / 5 分钟前 / 14:32 /
// 昨天 / 11月3日.
func RelativeTime(ms int64) string { return relativeTimeAt(ms, time.Now()) }

func relativeTimeAt(ms int64, now time.Time) string {
	diff := now.UnixMilli() - ms
	if diff < 60_000 {
		return "刚刚"
	}
	if diff < 3_600_000 {
		return fmt.Sprintf("%d 分钟前", diff/60_000)
	}
	d := time.UnixMilli(ms).In(now.Location())
	iso := ToISODate(d)
	if iso == ToISODate(now) {
		return fmt.Sprintf("%02d:%02d", d.Hour(), d.Minute())
	}
	return friendlyDateAt(iso, now)
}

// MonthLabel is "2026年11月" for "2026-11".
func MonthLabel(month string) string {
	parts := strings.Split(month, "-")
	m := 0
	if len(parts) > 1 {
		m = jsNum(parts[1])
	}
	return fmt.Sprintf("%d年%d月", jsNum(parts[0]), m)
}

var (
	dayFull  = regexp.MustCompile(`^(\d{4})[-/.年](\d{1,2})[-/.月](\d{1,2})日?$`)
	dayShort = regexp.MustCompile(`^()(\d{1,2})[-/.月](\d{1,2})日?$`)
	relDays  = map[string]int{"今天": 0, "昨天": -1, "前天": -2, "明天": 1}
)

// ParseDay reads a day named in a query: 今天 / 昨天 / 前天 / 明天, 11-28,
// 11月28日, 2026-11-28. False when it names no valid day.
func ParseDay(q string) (string, bool) { return parseDayAt(q, time.Now()) }

func parseDayAt(q string, now time.Time) (string, bool) {
	s := strings.TrimSpace(q)
	today := ToISODate(now)
	if n, ok := relDays[s]; ok {
		return AddDays(today, n), true
	}
	m := dayFull.FindStringSubmatch(s)
	var y int
	if m != nil {
		y = jsNum(m[1])
	} else {
		y = jsNum(today[:4])
		m = dayShort.FindStringSubmatch(s)
	}
	if m == nil {
		return "", false
	}
	mon, dd := jsNum(m[2]), jsNum(m[3])
	d := time.Date(y, time.Month(mon), dd, 0, 0, 0, 0, time.Local)
	if int(d.Month()) != mon {
		return "", false
	}
	return ToISODate(d), true
}
