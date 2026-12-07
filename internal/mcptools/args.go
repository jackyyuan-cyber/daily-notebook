package mcptools

// Reading a tool's arguments the way tools.ts does: the same checks, in the
// same order, with the same messages.

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// toolError is a mistake in the arguments (tools.ts ToolError): reported to
// the agent as the tool's result, marked as an error.
type toolError struct{ msg string }

func (e *toolError) Error() string { return e.msg }

func terr(msg string) error { return &toolError{msg} }

// args is a tool call's arguments, a JSON object (key order kept).
type args []attrKV

func parseArgs(raw json.RawMessage) (args, error) {
	kvs, err := decodeObject(raw)
	return args(kvs), err
}

// get is a[k]: the last value given for k (as JSON.parse keeps it).
func (a args) get(k string) (json.RawMessage, bool) {
	for i := len(a) - 1; i >= 0; i-- {
		if a[i].Key == k {
			return a[i].Val, true
		}
	}
	return nil, false
}

// has is tools.ts has: present (null counts; JSON has no undefined).
func (a args) has(k string) bool {
	_, ok := a.get(k)
	return ok
}

func jsonKind(v json.RawMessage) byte {
	if len(v) == 0 {
		return 'u'
	}
	switch v[0] {
	case '"':
		return 's'
	case 't', 'f':
		return 'b'
	case 'n':
		return 'n'
	case '[':
		return 'a'
	case '{':
		return 'o'
	}
	return '0'
}

func isNullish(v json.RawMessage, ok bool) bool { return !ok || jsonKind(v) == 'n' }

func rawString(v json.RawMessage) string {
	var s string
	_ = json.Unmarshal(v, &s)
	return s
}

func rawFloat(v json.RawMessage) float64 {
	f, err := strconv.ParseFloat(string(v), 64)
	if err != nil {
		var x float64
		_ = json.Unmarshal(v, &x)
		return x
	}
	return f
}

// optStr is str(a, k): nil when absent or null.
func (a args) optStr(k string) (*string, error) {
	v, ok := a.get(k)
	if isNullish(v, ok) {
		return nil, nil
	}
	if jsonKind(v) != 's' {
		return nil, terr(k + " 应为字符串")
	}
	s := rawString(v)
	return &s, nil
}

// reqStr is str(a, k, true).
func (a args) reqStr(k string) (string, error) {
	s, err := a.optStr(k)
	if err != nil {
		return "", err
	}
	if s == nil {
		return "", terr("缺少参数 " + k)
	}
	return *s, nil
}

// nullable is a string that may be null (or "") to clear the field.
func (a args) nullable(k string) (*string, error) {
	v, ok := a.get(k)
	if ok && jsonKind(v) == 'n' {
		return nil, nil
	}
	if !ok || jsonKind(v) != 's' {
		return nil, terr(k + " 应为字符串或 null")
	}
	s := rawString(v)
	if s == "" {
		return nil, nil
	}
	return &s, nil
}

var numStrip = mustRe(`[,，¥￥\s]`, "g")

// optNum is num(a, k).
func (a args) optNum(k string) (*float64, error) {
	v, ok := a.get(k)
	if isNullish(v, ok) {
		return nil, nil
	}
	var f float64
	switch jsonKind(v) {
	case '0':
		f = rawFloat(v)
	case 's':
		s := rawString(v)
		if jsTrim(s) == "" {
			return nil, terr(k + " 应为数字")
		}
		f = jsToNumber(numStrip.replaceAll(s, ""))
	default:
		return nil, terr(k + " 应为数字")
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, terr(k + " 应为数字")
	}
	return &f, nil
}

func (a args) reqNum(k string) (float64, error) {
	f, err := a.optNum(k)
	if err != nil {
		return 0, err
	}
	if f == nil {
		return 0, terr("缺少参数 " + k)
	}
	return *f, nil
}

// optBool is bool(a, k).
func (a args) optBool(k string) (*bool, error) {
	v, ok := a.get(k)
	if isNullish(v, ok) {
		return nil, nil
	}
	if jsonKind(v) != 'b' {
		return nil, terr(k + " 应为 true 或 false")
	}
	b := string(v) == "true"
	return &b, nil
}

// flag is bool(a, k) used as a condition (absent is false).
func (a args) flag(k string) (bool, error) {
	b, err := a.optBool(k)
	return b != nil && *b, err
}

var (
	dateRe  = mustRe(`^\d{4}-\d{2}-\d{2}$`, "")
	monthRe = mustRe(`^\d{4}-\d{2}$`, "")
)

const (
	dateReSource  = `^\d{4}-\d{2}-\d{2}$`
	monthReSource = `^\d{4}-\d{2}$`
)

func (a args) optDate(k string) (*string, error) {
	v, err := a.optStr(k)
	if err != nil || v == nil {
		return nil, err
	}
	if !dateRe.test(*v) {
		return nil, terr(k + " 应为 YYYY-MM-DD 格式的日期")
	}
	return v, nil
}

func (a args) optMonth(k string) (*string, error) {
	v, err := a.optStr(k)
	if err != nil || v == nil {
		return nil, err
	}
	if !monthRe.test(*v) {
		return nil, terr(k + " 应为 YYYY-MM 格式的月份")
	}
	return v, nil
}

// optCents is cents(a, k): yuan (or units of another currency) as integer hundredths.
func (a args) optCents(k string) (*int64, error) {
	v, err := a.optNum(k)
	if err != nil || v == nil {
		return nil, err
	}
	return centsOf(k, *v)
}

func (a args) reqCents(k string) (int64, error) {
	v, err := a.reqNum(k)
	if err != nil {
		return 0, err
	}
	c, err := centsOf(k, v)
	if err != nil {
		return 0, err
	}
	return *c, nil
}

func centsOf(k string, v float64) (*int64, error) {
	if v < 0 {
		return nil, terr(k + " 不能为负数")
	}
	c := int64(jsRound(v * 100))
	return &c, nil
}

// jsRound is Math.round.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	return r
}

// money is hundredths as a decimal number (yuan).
func money(c int64) float64 { return float64(c) / 100 }

func moneyPtr(c *int64) float64 {
	if c == nil {
		return 0
	}
	return money(*c)
}

// fixed2 is money(c).toFixed(2).
func fixed2(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return sign + strconv.FormatInt(c/100, 10) + "." + pad2(int(c%100))
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// stamp is a time (epoch ms) as "YYYY-MM-DD HH:MM" local; null for none.
func stamp(ms int64) any {
	if ms == 0 {
		return nil
	}
	d := time.UnixMilli(ms)
	return strconv.Itoa(d.Year()) + "-" + pad2(int(d.Month())) + "-" + pad2(d.Day()) + " " + pad2(d.Hour()) + ":" + pad2(d.Minute())
}

func stampPtr(ms *int64) any {
	if ms == nil {
		return nil
	}
	return stamp(*ms)
}

func tagList(tags string) []string {
	out := []string{}
	for _, t := range strings.Split(tags, " ") {
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func quoted(s string) string { return quotedOr(s, "无标题") }

func quotedOr(s, fallback string) string {
	t := jsTrim(s)
	if t == "" {
		t = fallback
	}
	return "「" + t + "」"
}

// jsToNumber is Number(string).
func jsToNumber(s string) float64 {
	s = jsTrim(s)
	if s == "" {
		return 0
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(s) > 2 && s[0] == '0' {
		base := 0
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			n, err := strconv.ParseUint(s[2:], base, 64)
			if err != nil {
				return math.NaN()
			}
			return float64(n)
		}
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-') {
			return math.NaN()
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f
		}
		return math.NaN()
	}
	return f
}

// optP is a pointer's value or JavaScript's null.
func optP[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}
