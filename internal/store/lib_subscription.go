package store

import (
	"fmt"
	"math"
	"strings"
)

// Subscriptions: a fixed amount charged on a schedule (lib/subscription.ts).
// Each charge becomes an ordinary ledger record (transactions.sub_id), so the
// monthly view counts it.

// CycleUnit is week, month or year.
type CycleUnit string

const (
	UnitWeek  CycleUnit = "week"
	UnitMonth CycleUnit = "month"
	UnitYear  CycleUnit = "year"
)

// Cycle is how often a subscription charges.
type Cycle struct {
	Unit CycleUnit `json:"unit"`
	// Every how many units: 3 months is a quarter.
	Every int64 `json:"every"`
}

// CyclePreset is a cycle the form offers.
type CyclePreset struct {
	Label string    `json:"label"`
	Unit  CycleUnit `json:"unit"`
	Every int64     `json:"every"`
}

// Cycles are the cycles the form offers.
var Cycles = []CyclePreset{
	{"每周", UnitWeek, 1},
	{"每月", UnitMonth, 1},
	{"每季度", UnitMonth, 3},
	{"每半年", UnitMonth, 6},
	{"每年", UnitYear, 1},
}

// CycleLabel is 每月 / 每季度 / "每 2 周".
func CycleLabel(c Cycle) string {
	for _, p := range Cycles {
		if p.Unit == c.Unit && p.Every == c.Every {
			return p.Label
		}
	}
	u := "年"
	switch c.Unit {
	case UnitWeek:
		u = "周"
	case UnitMonth:
		u = "个月"
	}
	return fmt.Sprintf("每 %d %s", c.Every, u)
}

// CycleShort is what one charge pays for, for "¥25/月": 月 / 季 / 年 / 2周.
func CycleShort(c Cycle) string {
	switch c.Unit {
	case UnitWeek:
		if c.Every == 1 {
			return "周"
		}
		return fmt.Sprintf("%d周", c.Every)
	case UnitYear:
		if c.Every == 1 {
			return "年"
		}
		return fmt.Sprintf("%d年", c.Every)
	}
	switch c.Every {
	case 1:
		return "月"
	case 3:
		return "季"
	case 6:
		return "半年"
	}
	return fmt.Sprintf("%d个月", c.Every)
}

// ChargeDate is the k-th charge (k = 0 is the first). Monthly and yearly
// charges keep the first one's day of month, falling back to the month's
// last day: a plan started on Jan 31 charges Feb 28, then Mar 31.
func ChargeDate(start string, c Cycle, k int) string {
	if c.Unit == UnitWeek {
		return AddDays(start, 7*int(c.Every)*k)
	}
	months := int(c.Every) * k
	if c.Unit == UnitYear {
		months *= 12
	}
	d := ParseISODate(start)
	total := int(d.Month()) - 1 + months
	y := d.Year() + int(math.Floor(float64(total)/12))
	m := total%12 + 1
	dd := min(d.Day(), DaysInMonth(fmt.Sprintf("%d-%02d", y, m)))
	return fmt.Sprintf("%d-%02d-%02d", y, m, dd)
}

// ChargesBetween is the charges from from through to, both included,
// oldest first.
func ChargesBetween(start string, c Cycle, from, to string) []string {
	out := []string{}
	for k := 0; k < 5000; k++ {
		d := ChargeDate(start, c, k)
		if d > to {
			break
		}
		if d >= from {
			out = append(out, d)
		}
	}
	return out
}

// NextCharge is the first charge on or after day.
func NextCharge(start string, c Cycle, day string) string {
	for k := 0; ; k++ {
		d := ChargeDate(start, c, k)
		if d >= day || k > 5000 {
			return d
		}
	}
}

// UpcomingCharge is the next charge still to come: from today on, but after
// last (the latest recorded one, "" for none), so a charge already recorded
// today points to the one after.
func UpcomingCharge(start string, c Cycle, today, last string) string {
	if last != "" && last >= today {
		return NextCharge(start, c, AddDays(last, 1))
	}
	return NextCharge(start, c, today)
}

// MonthlyCost is what a subscription costs per month on average, in cents.
func MonthlyCost(amount int64, c Cycle) int64 {
	per := float64(amount)
	switch c.Unit {
	case UnitWeek:
		per = float64(amount) * 52 / 12
	case UnitYear:
		per = float64(amount) / 12
	}
	return int64(jsRound(per / float64(c.Every)))
}

// YearlyCost is what a subscription costs per year, in cents.
func YearlyCost(amount int64, c Cycle) int64 {
	per := float64(amount) * 12
	switch c.Unit {
	case UnitWeek:
		per = float64(amount) * 52
	case UnitYear:
		per = float64(amount)
	}
	return int64(jsRound(per / float64(c.Every)))
}

// Schedule is a subscription's charging schedule.
type Schedule struct {
	Cycle
	StartDate string `json:"start_date"`
	// TrackFrom: charges before this day are not recorded automatically.
	TrackFrom string `json:"track_from"`
	// EndDate: stopped on this day, no charges on or after it; nil while
	// running.
	EndDate *string `json:"end_date"`
}

// DueCharges is the charges due by today and not recorded yet. last is the
// latest charge ever recorded for it ("" for none), deleted ones included,
// so a charge the user removed never comes back and a changed schedule
// never doubles up.
func DueCharges(s Schedule, last, today string) []string {
	from := max(s.StartDate, s.TrackFrom)
	to := today
	if s.EndDate != nil && *s.EndDate != "" && *s.EndDate <= to {
		to = AddDays(*s.EndDate, -1)
	}
	out := []string{}
	for _, d := range ChargesBetween(s.StartDate, s.Cycle, from, to) {
		if last == "" || d > last {
			out = append(out, d)
		}
	}
	return out
}

// ChargeID is the id of the record for one charge. The same on every
// device, so two devices recording the same charge before they sync make
// one row, not two.
func ChargeID(subID, date string) string {
	return subID + "-" + strings.ReplaceAll(date, "-", "")
}

// DaysFrom is 今天 / 明天 / "3 天后" / "12 天前".
func DaysFrom(today, day string) string {
	n := int(jsRound(float64(ParseISODate(day).Sub(ParseISODate(today)).Milliseconds()) / 86400000))
	switch {
	case n == 0:
		return "今天"
	case n == 1:
		return "明天"
	case n > 0:
		return fmt.Sprintf("%d 天后", n)
	}
	return fmt.Sprintf("%d 天前", -n)
}

// Since is how long since the first charge: "3 年 2 个月", "5 个月", "12 天".
func Since(start, today string) string {
	a, b := ParseISODate(start), ParseISODate(today)
	months := (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
	if b.Day() < a.Day() {
		months--
	}
	if months < 1 {
		days := int(jsRound(float64(b.Sub(a).Milliseconds()) / 86400000))
		return fmt.Sprintf("%d 天", max(0, days))
	}
	y, m := months/12, months%12
	var parts []string
	if y != 0 {
		parts = append(parts, fmt.Sprintf("%d 年", y))
	}
	if m != 0 {
		parts = append(parts, fmt.Sprintf("%d 个月", m))
	}
	return strings.Join(parts, " ")
}
