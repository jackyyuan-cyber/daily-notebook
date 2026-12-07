package store

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/plugins/sqlite"
)

// Row is a database row by column name, as the sync engine moves rows
// generically. Values are what the SQLite plugin returns: nil, int64,
// float64, string or []byte.
type Row map[string]any

// rowsToMaps turns query results into Rows.
func rowsToMaps(r sqlite.Rows) []Row {
	out := make([]Row, 0, len(r.Values))
	for _, vals := range r.Values {
		m := make(Row, len(r.Columns))
		for i, c := range r.Columns {
			m[c] = vals[i]
		}
		out = append(out, m)
	}
	return out
}

// fieldIndex maps a struct type's json names to field index paths, so
// columns decode into the field whose json tag is the column's name
// (embedded structs included, the outer field winning).
var fieldIndex sync.Map // reflect.Type -> map[string][]int

func fieldsOf(t reflect.Type) map[string][]int {
	if m, ok := fieldIndex.Load(t); ok {
		return m.(map[string][]int)
	}
	m := map[string][]int{}
	var walk func(t reflect.Type, prefix []int, depth int)
	walk = func(t reflect.Type, prefix []int, depth int) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			idx := append(append([]int{}, prefix...), i)
			if f.Anonymous && f.Type.Kind() == reflect.Struct {
				walk(f.Type, idx, depth+1)
				continue
			}
			if !f.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			if old, ok := m[name]; !ok || len(old) > len(idx) {
				m[name] = idx
			}
		}
	}
	walk(t, nil, 0)
	fieldIndex.Store(t, m)
	return m
}

// scanAll decodes rows into structs of type T by json tag. Columns with no
// field are ignored; NULL leaves a non-pointer field at its zero value.
func scanAll[T any](r sqlite.Rows) ([]T, error) {
	var zero T
	t := reflect.TypeOf(zero)
	fields := fieldsOf(t)
	idx := make([][]int, len(r.Columns))
	for i, c := range r.Columns {
		idx[i] = fields[c]
	}
	out := make([]T, len(r.Values))
	for n, vals := range r.Values {
		v := reflect.ValueOf(&out[n]).Elem()
		for i, path := range idx {
			if path == nil {
				continue
			}
			if err := assign(v.FieldByIndex(path), vals[i]); err != nil {
				return nil, fmt.Errorf("store: column %s: %w", r.Columns[i], err)
			}
		}
	}
	return out, nil
}

// assign sets a field from a SQLite value, converting between the storage
// classes the way JavaScript's loose numbers did (an INTEGER column holding
// a REAL, a REAL holding an integer).
func assign(f reflect.Value, v any) error {
	if f.Kind() == reflect.Pointer {
		if v == nil {
			f.SetZero()
			return nil
		}
		p := reflect.New(f.Type().Elem())
		if err := assign(p.Elem(), v); err != nil {
			return err
		}
		f.Set(p)
		return nil
	}
	if v == nil {
		f.SetZero()
		return nil
	}
	switch f.Kind() {
	case reflect.String:
		switch x := v.(type) {
		case string:
			f.SetString(x)
		case []byte:
			f.SetString(string(x))
		case int64:
			f.SetString(strconv.FormatInt(x, 10))
		case float64:
			f.SetString(jsNumber(x))
		default:
			return fmt.Errorf("cannot store %T in string", v)
		}
	case reflect.Int, reflect.Int64, reflect.Int32:
		switch x := v.(type) {
		case int64:
			f.SetInt(x)
		case float64:
			f.SetInt(int64(math.Round(x)))
		case string:
			n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if err != nil {
				n = 0
			}
			f.SetInt(int64(math.Round(n)))
		default:
			return fmt.Errorf("cannot store %T in integer", v)
		}
	case reflect.Float64, reflect.Float32:
		switch x := v.(type) {
		case int64:
			f.SetFloat(float64(x))
		case float64:
			f.SetFloat(x)
		case string:
			n, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
			f.SetFloat(n)
		default:
			return fmt.Errorf("cannot store %T in float", v)
		}
	case reflect.Bool:
		switch x := v.(type) {
		case int64:
			f.SetBool(x != 0)
		case float64:
			f.SetBool(x != 0)
		default:
			return fmt.Errorf("cannot store %T in bool", v)
		}
	case reflect.Slice:
		if f.Type().Elem().Kind() != reflect.Uint8 {
			return fmt.Errorf("cannot store %T in %s", v, f.Type())
		}
		switch x := v.(type) {
		case []byte:
			f.SetBytes(x)
		case string:
			f.SetBytes([]byte(x))
		default:
			return fmt.Errorf("cannot store %T in bytes", v)
		}
	default:
		return fmt.Errorf("unsupported field type %s", f.Type())
	}
	return nil
}

// jsNumber formats a float the way JavaScript's String(n) does for the
// values a database holds.
func jsNumber(x float64) string {
	if x == math.Trunc(x) && math.Abs(x) < 1e21 {
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return strconv.FormatFloat(x, 'g', -1, 64)
}

// bindArgs dereferences pointer parameters (nil pointers bind NULL), which
// the plugin does not accept as they are.
func bindArgs(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		switch x := a.(type) {
		case *string:
			if x == nil {
				out[i] = nil
			} else {
				out[i] = *x
			}
		case *int64:
			if x == nil {
				out[i] = nil
			} else {
				out[i] = *x
			}
		case *float64:
			if x == nil {
				out[i] = nil
			} else {
				out[i] = *x
			}
		case *int:
			if x == nil {
				out[i] = nil
			} else {
				out[i] = *x
			}
		default:
			out[i] = a
		}
	}
	return out
}
