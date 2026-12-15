package gui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// shareChartWait is how long a shared page waits for one diagram.
const shareChartWait = 20 * time.Second

// ShareChart draws the diagram code describes for a shared page
// (internal/sharerender), in the light look or the dark one, on the editor
// page that draws the native editor's (pageChart): a PNG, and its size in
// CSS pixels. No picture and no error is code that describes no diagram; an
// error is that there is no page to draw on now, as when the window is
// closed. It is called off the window's thread.
func (a *App) ShareChart(code string, dark bool) (png []byte, width, height float64, err error) {
	if a.editors == nil || a.editors.main == nil || a.editors.main.IsDestroyed() {
		return nil, 0, 0, errors.New("no editor page")
	}
	page := a.editors.main.Page()
	if page == nil {
		return nil, 0, 0, errors.New("no editor page")
	}
	ctx, cancel := context.WithTimeout(context.Background(), shareChartWait)
	defer cancel()
	src, _ := json.Marshal(code)
	v, err := page.EvalContext(ctx, fmt.Sprintf(
		"for (let i = 0; !window.dnMermaid && i < 100; i++) await new Promise((r) => setTimeout(r, 100));\n"+
			"return await window.dnMermaid.png(%s, %t, %d);", src, dark, chartScale))
	if err != nil {
		return nil, 0, 0, err
	}
	var res chartDrawn
	if raw, err := json.Marshal(v); err != nil || json.Unmarshal(raw, &res) != nil {
		return nil, 0, 0, errors.New("no picture")
	}
	if res.Error != "" {
		return nil, 0, 0, nil
	}
	_, b64, ok := strings.Cut(res.PNG, ";base64,")
	if !ok || res.Width <= 0 || res.Height <= 0 {
		return nil, 0, 0, errors.New("no picture")
	}
	if png, err = base64.StdEncoding.DecodeString(b64); err != nil {
		return nil, 0, 0, err
	}
	return png, float64(res.Width), float64(res.Height), nil
}
