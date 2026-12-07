package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
)

// Trip money math: currencies, AA shares and who owes whom (lib/split.ts).
// Pure functions, so the ledger rows (my share) and the trip page
// (everyone's) always agree.
//
// Amounts are integers in hundredths of their currency (cents for CNY, and
// likewise for JPY even though yen have no fraction), so ParseMoney works
// for every currency. A trip's rate is CNY per one unit of its currency.

// Me is the member id of the notebook's owner.
const Me = "me"

// Member is a trip member other than me.
type Member struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SplitMode is how an expense is shared.
type SplitMode string

const (
	// SplitEqual shares evenly among IDs.
	SplitEqual SplitMode = "equal"
	// SplitAmount gives explicit shares in the expense's currency, which sum
	// to its amount.
	SplitAmount SplitMode = "amount"
)

// MemberAmount is one member's amount, in an ordered list (the order
// decides who gets a remainder cent, as a JavaScript Map's did).
type MemberAmount struct {
	ID     string `json:"id"`
	Amount int64  `json:"amount"`
}

// Split is how an expense is shared. Its JSON is the TypeScript's:
// {"mode":"equal","ids":[…]} or {"mode":"amount","amounts":{id: n, …}},
// with the amounts' key order kept.
type Split struct {
	Mode SplitMode
	// IDs for SplitEqual.
	IDs []string
	// Amounts for SplitAmount, in the object's key order.
	Amounts []MemberAmount
}

// EqualSplit shares evenly among ids.
func EqualSplit(ids ...string) Split { return Split{Mode: SplitEqual, IDs: ids} }

// MarshalJSON writes the TypeScript's shape (JSON.stringify of a Split).
func (s Split) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	if s.Mode == SplitAmount {
		b.WriteString(`{"mode":"amount","amounts":{`)
		for i, a := range s.Amounts {
			if i > 0 {
				b.WriteByte(',')
			}
			k, _ := marshalNoEscape(a.ID)
			b.Write(k)
			b.WriteByte(':')
			b.WriteString(strconv.FormatInt(a.Amount, 10))
		}
		b.WriteString("}}")
		return b.Bytes(), nil
	}
	ids := s.IDs
	if ids == nil {
		ids = []string{}
	}
	idj, err := marshalNoEscape(ids)
	if err != nil {
		return nil, err
	}
	b.WriteString(`{"mode":`)
	m, _ := marshalNoEscape(string(s.Mode))
	b.Write(m)
	b.WriteString(`,"ids":`)
	b.Write(idj)
	b.WriteString("}")
	return b.Bytes(), nil
}

var errNotSplit = errors.New("not a split")

// UnmarshalJSON accepts what ParseSplit accepts, and fails otherwise.
func (s *Split) UnmarshalJSON(data []byte) error {
	var raw struct {
		Mode    string          `json:"mode"`
		IDs     json.RawMessage `json:"ids"`
		Amounts json.RawMessage `json:"amounts"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Mode {
	case "equal":
		var ids []any
		if len(raw.IDs) == 0 || json.Unmarshal(raw.IDs, &ids) != nil || ids == nil {
			return errNotSplit
		}
		out := make([]string, 0, len(ids))
		for _, v := range ids {
			out = append(out, jsString(v))
		}
		*s = Split{Mode: SplitEqual, IDs: out}
		return nil
	case "amount":
		amounts, err := orderedAmounts(raw.Amounts)
		if err != nil {
			return errNotSplit
		}
		*s = Split{Mode: SplitAmount, Amounts: amounts}
		return nil
	}
	return errNotSplit
}

// jsString is how a JSON value reads as a Map key / id in the TypeScript.
func jsString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return jsNumber(x)
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// orderedAmounts reads a JSON object of numbers keeping JavaScript's
// property order: integer-like keys ascending first, then the others in
// insertion order. A key seen twice keeps its first place, last value.
func orderedAmounts(data []byte) ([]MemberAmount, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errNotSplit
	}
	var out []MemberAmount
	at := map[string]int{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key := kt.(string)
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		var n int64
		if num, ok := v.(json.Number); ok {
			f, _ := num.Float64()
			n = int64(math.Round(f))
		}
		if i, ok := at[key]; ok {
			out[i].Amount = n
			continue
		}
		at[key] = len(out)
		out = append(out, MemberAmount{ID: key, Amount: n})
	}
	index := func(k string) (uint64, bool) {
		n, err := strconv.ParseUint(k, 10, 32)
		if err != nil || n == math.MaxUint32 || strconv.FormatUint(n, 10) != k {
			return 0, false
		}
		return n, true
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, ai := index(out[i].ID)
		b, bi := index(out[j].ID)
		if ai && bi {
			return a < b
		}
		return ai && !bi
	})
	if out == nil {
		out = []MemberAmount{}
	}
	return out, nil
}

// Currency is a currency the trip page offers.
type Currency struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Symbol string `json:"symbol"`
	// Whole: no fractional unit in everyday use (¥1500, not ¥1500.00).
	Whole bool `json:"whole,omitempty"`
}

// Currencies are the foreign currencies offered, in menu order.
var Currencies = []Currency{
	{Code: "JPY", Label: "日元", Symbol: "円", Whole: true},
	{Code: "USD", Label: "美元", Symbol: "$"},
	{Code: "EUR", Label: "欧元", Symbol: "€"},
	{Code: "HKD", Label: "港币", Symbol: "HK$"},
	{Code: "MOP", Label: "澳门元", Symbol: "MOP$"},
	{Code: "TWD", Label: "新台币", Symbol: "NT$", Whole: true},
	{Code: "KRW", Label: "韩元", Symbol: "₩", Whole: true},
	{Code: "THB", Label: "泰铢", Symbol: "฿"},
	{Code: "SGD", Label: "新加坡元", Symbol: "S$"},
	{Code: "MYR", Label: "林吉特", Symbol: "RM"},
	{Code: "VND", Label: "越南盾", Symbol: "₫", Whole: true},
	{Code: "GBP", Label: "英镑", Symbol: "£"},
	{Code: "AUD", Label: "澳元", Symbol: "A$"},
	{Code: "CAD", Label: "加元", Symbol: "C$"},
	{Code: "CHF", Label: "瑞士法郎", Symbol: "CHF "},
}

var cny = Currency{Code: "", Label: "人民币", Symbol: "¥"}

// CurrencyOf is a currency by code; "" is CNY, an unknown code its own label.
func CurrencyOf(code string) Currency {
	if code == "" {
		return cny
	}
	for _, c := range Currencies {
		if c.Code == code {
			return c
		}
	}
	return Currency{Code: code, Label: code, Symbol: code + " "}
}

// FormatCur is an amount in its own currency: "1,500 円" / "$12.50" /
// "¥72.50".
func FormatCur(amount int64, code string) string {
	c := CurrencyOf(code)
	whole := c.Whole && amount%100 == 0
	s := groupDigits(absInt(amount), !whole)
	if c.Code == "JPY" {
		s += " 円"
	} else {
		s = c.Symbol + s
	}
	if amount < 0 {
		return "-" + s
	}
	return s
}

// ToCny is an amount in code as CNY cents at rate; CNY ("") passes through.
func ToCny(amount int64, code string, rate float64) int64 {
	if code == "" {
		return amount
	}
	return int64(jsRound(float64(amount) * rate))
}

// Allocate splits total into integer parts proportional to weights, summing
// to exactly total (largest remainder; ties go to the earlier weight).
func Allocate(total int64, weights []float64) []int64 {
	if len(weights) == 0 {
		return []int64{}
	}
	sum := 0.0
	for _, w := range weights {
		sum += w
	}
	parts := make([]int64, len(weights))
	if sum <= 0 {
		parts[0] = total
		return parts
	}
	type rem struct {
		i int
		r float64
	}
	order := make([]rem, len(weights))
	left := total
	for i, w := range weights {
		exact := float64(total) * w / sum
		f := math.Floor(exact)
		parts[i] = int64(f)
		left -= parts[i]
		order[i] = rem{i, exact - f}
	}
	sort.SliceStable(order, func(a, b int) bool {
		if order[a].r != order[b].r {
			return order[a].r > order[b].r
		}
		return order[a].i < order[b].i
	})
	for k := 0; left > 0; k, left = (k+1)%len(order), left-1 {
		parts[order[k].i]++
	}
	return parts
}

// SharesOf is each member's share of amount, in the expense's currency.
// Amount splits keep only positive shares.
func SharesOf(amount int64, split Split) []MemberAmount {
	if split.Mode == SplitAmount {
		out := []MemberAmount{}
		for _, a := range split.Amounts {
			if a.Amount > 0 {
				out = append(out, a)
			}
		}
		return out
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range split.IDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	w := make([]float64, len(ids))
	for i := range w {
		w[i] = 1
	}
	parts := Allocate(amount, w)
	out := make([]MemberAmount, len(ids))
	for i, id := range ids {
		out[i] = MemberAmount{ID: id, Amount: parts[i]}
	}
	return out
}

// CnySharesOf is each member's share in CNY cents; they sum to the
// expense's CNY total.
func CnySharesOf(amount int64, code string, rate float64, split Split) []MemberAmount {
	shares := SharesOf(amount, split)
	w := make([]float64, len(shares))
	for i, s := range shares {
		w[i] = float64(s.Amount)
	}
	parts := Allocate(ToCny(amount, code, rate), w)
	out := make([]MemberAmount, len(shares))
	for i, s := range shares {
		out[i] = MemberAmount{ID: s.ID, Amount: parts[i]}
	}
	return out
}

// ShareOf is id's amount in a list, 0 when absent.
func ShareOf(list []MemberAmount, id string) int64 {
	for _, a := range list {
		if a.ID == id {
			return a.Amount
		}
	}
	return 0
}

// SplitError says why a split is incomplete, "" when it is fine: a custom
// split is complete when its parts add up to the amount.
func SplitError(amount int64, split Split) string {
	if split.Mode == SplitEqual {
		if len(split.IDs) > 0 {
			return ""
		}
		return "至少选一个人分摊"
	}
	var sum int64
	for _, a := range split.Amounts {
		sum += a.Amount
	}
	if sum == 0 {
		return "填写每个人分摊的金额"
	}
	if sum != amount {
		if sum < amount {
			return "分摊合计少于总额"
		}
		return "分摊合计超过总额"
	}
	return ""
}

// ParseSplit reads a stored split; anything else (nil, bad JSON, another
// shape) is an equal split among fallback, [Me] when fallback is nil.
func ParseSplit(s *string, fallback []string) Split {
	if s != nil {
		var sp Split
		if json.Unmarshal([]byte(*s), &sp) == nil {
			return sp
		}
	}
	if fallback == nil {
		fallback = []string{Me}
	}
	return Split{Mode: SplitEqual, IDs: fallback}
}

// ParseMembers reads a trip's members JSON, dropping entries without a
// string id and me; anything unreadable is none.
func ParseMembers(s *string) []Member {
	src := "[]"
	if s != nil {
		src = *s
	}
	var raw []json.RawMessage
	if json.Unmarshal([]byte(src), &raw) != nil || raw == nil {
		return []Member{}
	}
	out := []Member{}
	for _, r := range raw {
		var m map[string]any
		if json.Unmarshal(r, &m) != nil || m == nil {
			continue
		}
		id, ok := m["id"].(string)
		if !ok || id == Me {
			continue
		}
		name, _ := m["name"].(string)
		out = append(out, Member{ID: id, Name: name})
	}
	return out
}

// SplitExpense is an expense for Balances.
type SplitExpense struct {
	Amount int64   `json:"amount"`
	Cur    *string `json:"cur"`
	Payer  string  `json:"payer"`
	Split  Split   `json:"split"`
}

// Settlement is money handed from one member to another, CNY cents.
type Settlement struct {
	FromID string `json:"from_id"`
	ToID   string `json:"to_id"`
	Amount int64  `json:"amount"`
}

// Balance is where a member stands.
type Balance struct {
	ID string `json:"id"`
	// Paid is what they paid for the group, CNY cents.
	Paid int64 `json:"paid"`
	// Owed is their share of everything, CNY cents.
	Owed int64 `json:"owed"`
	// Net: positive, the group owes them; negative, they owe. Settlements
	// included.
	Net int64 `json:"net"`
}

// Balances is each member's balance, ids first in their order, then anyone
// else met in the expenses or settlements.
func Balances(ids []string, expenses []SplitExpense, settlements []Settlement, rate float64) []Balance {
	var list []*Balance
	by := map[string]*Balance{}
	at := func(id string) *Balance {
		b := by[id]
		if b == nil {
			b = &Balance{ID: id}
			by[id] = b
			list = append(list, b)
		}
		return b
	}
	for _, id := range ids {
		at(id)
	}
	for _, e := range expenses {
		cur := ""
		if e.Cur != nil {
			cur = *e.Cur
		}
		at(e.Payer).Paid += ToCny(e.Amount, cur, rate)
		for _, s := range CnySharesOf(e.Amount, cur, rate, e.Split) {
			at(s.ID).Owed += s.Amount
		}
	}
	for _, b := range list {
		b.Net = b.Paid - b.Owed
	}
	for _, s := range settlements {
		at(s.FromID).Net += s.Amount
		at(s.ToID).Net -= s.Amount
	}
	out := make([]Balance, len(list))
	for i, b := range list {
		out[i] = *b
	}
	return out
}

// SettleUp is the fewest-ish transfers that zero every balance: the largest
// debtor pays the largest creditor until one side is even, repeated.
func SettleUp(list []Balance) []Settlement {
	type side struct {
		id string
		v  int64
	}
	var debt, cred []*side
	for _, b := range list {
		if b.Net < 0 {
			debt = append(debt, &side{b.ID, -b.Net})
		}
	}
	for _, b := range list {
		if b.Net > 0 {
			cred = append(cred, &side{b.ID, b.Net})
		}
	}
	out := []Settlement{}
	for len(debt) > 0 && len(cred) > 0 {
		sort.SliceStable(debt, func(i, j int) bool { return debt[i].v > debt[j].v })
		sort.SliceStable(cred, func(i, j int) bool { return cred[i].v > cred[j].v })
		d, c := debt[0], cred[0]
		v := min(d.v, c.v)
		out = append(out, Settlement{FromID: d.id, ToID: c.id, Amount: v})
		d.v -= v
		c.v -= v
		if d.v == 0 {
			debt = debt[1:]
		}
		if c.v == 0 {
			cred = cred[1:]
		}
	}
	return out
}

// marshalNoEscape is JSON.stringify's encoding: <, > and & stay as they are.
func marshalNoEscape(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// jsonString is JSON.stringify(v) as a string.
func jsonString(v any) string {
	b, err := marshalNoEscape(v)
	if err != nil {
		return "null"
	}
	return string(b)
}
