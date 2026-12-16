package mcptools

import (
	"strings"
	"testing"
)

func TestMarkdownVideos(t *testing.T) {
	cases := []struct{ md, want string }{
		{`<video src="https://video.twimg.com/a/vid.mp4?tag=29&amp;x=1" width="1694" height="720" controls></video>`,
			`{"type":"video","attrs":{"src":"https://video.twimg.com/a/vid.mp4?tag=29&x=1","width":1694,"height":720}}`},
		{"<video controls title=\"预告片\">\n  <source src='https://e.com/t.webm' type=\"video/webm\">\n</video>",
			`{"type":"video","attrs":{"src":"https://e.com/t.webm","name":"预告片"}}`},
		{`<video src="https://www.youtube.com/watch?v=abc_12"></video>`,
			`{"type":"video","attrs":{"embed":"youtube","embedId":"abc_12"}}`},
		// As docToMarkdown writes them.
		{`[视频：预告片](https://e.com/t.mp4)`, `{"type":"video","attrs":{"src":"https://e.com/t.mp4","name":"预告片"}}`},
		{`[视频：video](https://player.bilibili.com/player.html?bvid=BV1xx&autoplay=0)`,
			`{"type":"video","attrs":{"embed":"bilibili","embedId":"BV1xx"}}`},
		{`[视频：a.mov](media:0abc.mov)`, `{"type":"video","attrs":{"file":"0abc.mov","name":"a.mov"}}`},
		{"> <video src=\"https://e.com/t.mp4\"></video>", `{"type":"blockquote","content":[{"type":"video","attrs":{"src":"https://e.com/t.mp4"}}]}`},
	}
	for _, c := range cases {
		blocks, err := markdownToBlocks(c.md)
		if err != nil {
			t.Fatalf("%q: %v", c.md, err)
		}
		if got := jsonOfNodes(blocks); got != "["+c.want+"]" {
			t.Errorf("%q\n got %s\nwant [%s]", c.md, got, c.want)
		}
	}
	// Not videos: a link among other text, one to a page, a script's URL.
	for _, md := range []string{
		`看 [视频：预告片](https://e.com/t.mp4) 吧`,
		`[预告片](https://e.com/t.mp4)`,
		`<video src="javascript:alert(1)"></video>`,
		`<video src="https://e.com/t.mp4"></video> 之后的字`,
	} {
		blocks, err := markdownToBlocks(md)
		if err != nil {
			t.Fatal(err)
		}
		if got := jsonOfNodes(blocks); strings.Contains(got, `"video"`) {
			t.Errorf("%q became a video: %s", md, got)
		}
	}
}

// A video read as Markdown and written back is the same video.
func TestMarkdownVideoRoundTrip(t *testing.T) {
	for _, md := range []string{
		`<video src="https://e.com/t.mp4" title="预告片"></video>`,
		`<video src="https://youtu.be/abc"></video>`,
		`<video src="https://www.bilibili.com/video/av170001"></video>`,
	} {
		blocks, err := markdownToBlocks(md)
		if err != nil {
			t.Fatal(err)
		}
		out := docToMarkdown(&jnode{Type: "doc", Content: blocks})
		again, err := markdownToBlocks(out)
		if err != nil {
			t.Fatal(err)
		}
		if a, b := jsonOfNodes(blocks), jsonOfNodes(again); a != b {
			t.Errorf("%q → %q\n got %s\nwant %s", md, out, b, a)
		}
	}
}
