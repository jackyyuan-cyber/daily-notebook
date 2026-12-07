package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"daily-notebook/internal/store"
)

// testdata/tools.json is testdata/tools_scenario.json run through the
// TypeScript server (src/mcp/server.ts) under bun (testdata/gen/tools.ts).
// The same steps run here must give the same replies and toasts, once ids,
// times and today's date are normalized.

type scenarioStep struct {
	Raw      string            `json:"raw"`
	Tool     string            `json:"tool"`
	Args     json.RawMessage   `json:"args"`
	Capture  map[string]string `json:"capture"`
	Volatile bool              `json:"volatile"`
}

type goldenStep struct {
	Line  string  `json:"line"`
	Reply string  `json:"reply"`
	Toast *string `json:"toast"`
}

func testPNG(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

// newTestServer is a server on an empty database; toast receives what the
// app would show.
func newTestServer(t *testing.T, toast *string) (*Server, *store.Store) {
	t.Helper()
	st, err := store.OpenIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := New(st, Options{
		// The page waited 60 ms for editors before each write: changes made
		// back to back never share a millisecond, which orders lists.
		BeforeWrite: func() { time.Sleep(2 * time.Millisecond) },
		Announce: func(fx Effects) {
			if toast != nil && len(fx.Said) > 0 {
				*toast = "AI 助手" + fx.Said[len(fx.Said)-1]
			}
		},
		FetchImage: func(_ context.Context, url string) (string, []byte, error) {
			if strings.Contains(url, "gone") {
				return "", nil, errors.New("网站返回 404 Not Found")
			}
			return "image/png", testPNG(10, 20), nil
		},
	})
	return srv, st
}

var (
	idRe    = regexp.MustCompile(`\b[0-9a-z]{21}\b`)
	stampRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2} \d{2}:\d{2}`)
	clockRe = regexp.MustCompile(`\d{2}:\d{2}`)
)

type normalizer struct {
	ids   map[string]string
	today string
}

func (n *normalizer) apply(s string, volatile bool) string {
	s = idRe.ReplaceAllStringFunc(s, func(id string) string {
		if _, ok := n.ids[id]; !ok {
			n.ids[id] = "<id" + itoa(len(n.ids)+1) + ">"
		}
		return n.ids[id]
	})
	s = stampRe.ReplaceAllString(s, "<stamp>")
	s = clockRe.ReplaceAllString(s, "<hh:mm>")
	if volatile {
		s = strings.ReplaceAll(s, n.today, "<today>")
		s = strings.ReplaceAll(s, store.MonthOf(n.today), "<month>")
		s = strings.ReplaceAll(s, `\"weekday\": \"`+store.Weekday(n.today)+`\"`, `\"weekday\": \"<weekday>\"`)
	}
	return s
}

var varRe = regexp.MustCompile(`"\$(\w+)"`)

func TestToolsGolden(t *testing.T) {
	var steps []scenarioStep
	b, err := os.ReadFile("testdata/tools_scenario.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &steps); err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Today string       `json:"today"`
		Steps []goldenStep `json:"steps"`
	}
	b, err = os.ReadFile("testdata/tools.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &golden); err != nil {
		t.Fatal(err)
	}
	if len(golden.Steps) != len(steps) {
		t.Fatalf("golden has %d steps, scenario %d: regenerate it", len(golden.Steps), len(steps))
	}
	var toast string
	srv, _ := newTestServer(t, &toast)
	vars := map[string]string{}
	goN := &normalizer{ids: map[string]string{}, today: store.Today()}
	tsN := &normalizer{ids: map[string]string{}, today: golden.Today}
	id := 100
	for i, s := range steps {
		line := s.Raw
		if line == "" {
			id++
			a := varRe.ReplaceAllStringFunc(string(s.Args), func(m string) string {
				return jsQuote(vars[m[2:len(m)-1]])
			})
			line = `{"jsonrpc":"2.0","id":` + itoa(id) + `,"method":"tools/call","params":{"name":` + jsQuote(s.Tool) + `,"arguments":` + a + `}}`
		}
		toast = ""
		reply := string(srv.HandleLine([]byte(line)))
		if s.Capture != nil {
			var r struct {
				Result struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"result"`
			}
			var out map[string]any
			if json.Unmarshal([]byte(reply), &r) != nil || len(r.Result.Content) == 0 || json.Unmarshal([]byte(r.Result.Content[0].Text), &out) != nil {
				t.Fatalf("step %d: no result to capture from: %s", i, reply)
			}
			for k, path := range s.Capture {
				vars[k], _ = out[path].(string)
			}
		}
		g := golden.Steps[i]
		want := tsN.apply(g.Reply, s.Volatile)
		if strings.HasPrefix(g.Reply, "<threw") {
			// handleLine rejected; mcp.go answered a rejection only for a
			// request it could read an id from, which these are not.
			want = ""
		}
		got := goN.apply(reply, s.Volatile)
		if got != want {
			t.Errorf("step %d %s\n got %s\nwant %s", i, line, got, want)
		}
		wantToast := ""
		if g.Toast != nil {
			wantToast = tsN.apply(*g.Toast, s.Volatile)
		}
		if gotToast := goN.apply(toast, s.Volatile); gotToast != wantToast {
			t.Errorf("step %d %s: toast %q, want %q", i, line, gotToast, wantToast)
		}
	}
}
