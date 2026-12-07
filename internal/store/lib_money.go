package store

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Amounts are stored as integer cents (hundredths of their currency) to
// avoid floating point drift (lib/money.ts).

// groupDigits formats a non-negative amount of hundredths with thousands
// separators, as toLocaleString("zh-CN") does: "1,234.50", or "1,234"
// when fraction is false.
func groupDigits(abs int64, fraction bool) string {
	whole := abs / 100
	s := strconv.FormatInt(whole, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if fraction {
		frac := abs % 100
		b.WriteByte('.')
		if frac < 10 {
			b.WriteByte('0')
		}
		b.WriteString(strconv.FormatInt(frac, 10))
	}
	return b.String()
}

func absInt(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// FormatMoney formats cents as "1,234.50"; with sign, "+1,234.50" or
// "-1,234.50".
func FormatMoney(cents int64, sign bool) string {
	s := groupDigits(absInt(cents), true)
	if !sign {
		if cents < 0 {
			return "-" + s
		}
		return s
	}
	if cents < 0 {
		return "-" + s
	}
	return "+" + s
}

var moneyRe = regexp.MustCompile(`^\d+(\.\d{0,2})?$`)

// moneyStrip is JavaScript's /[,，\s¥￥]/g: \s there is Unicode white space.
var moneyStrip = regexp.MustCompile(`[,，\s\v\x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}¥￥]`)

// ParseMoney parses user input such as "12.5" or "1,200" into cents; false
// when invalid.
func ParseMoney(input string) (int64, bool) {
	cleaned := moneyStrip.ReplaceAllString(input, "")
	if !moneyRe.MatchString(cleaned) {
		return 0, false
	}
	f, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, false
	}
	return int64(jsRound(f * 100)), true
}

// Yuan formats cents as "¥1,234.50", the sign before the currency: "-¥72.50".
func Yuan(cents int64) string {
	if cents < 0 {
		return "-¥" + FormatMoney(-cents, false)
	}
	return "¥" + FormatMoney(cents, false)
}

// jsRound is JavaScript's Math.round: halves round up (toward +∞).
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
