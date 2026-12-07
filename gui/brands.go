package gui

import (
	"embed"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// App tiles for well-known subscriptions, recognized by name
// (src/features/ledger/brands.tsx): the app's logo from simple-icons where it
// has one, a mark of brandMarks.ts (brands/art-*.svg) where simple-icons has
// none, else the brand's color with a lucide glyph. The SVG files in brands/
// are the same set the iOS app carries (ios/…/Assets.xcassets/Brands).

//go:embed brands/*.svg
var brandFiles embed.FS

// Brand is an app a subscription can be.
type Brand struct {
	Name string
	// Match are lowercase pieces of a name that mean this app; the longest match wins.
	Match []string
	// Region is "cn" (国内) or "intl" (国外).
	Region string
	// Kind is its shelf in the iOS app's picker.
	Kind string
	// Pick: offered first, before 更多.
	Pick bool
	// Bg is the tile's color, Fg the logo's.
	Bg, Fg string
	// Logo is a simple-icons slug (brands/<slug>.svg). With Full, the logo is
	// itself a tile ("square") or a disc ("circle"): it becomes the tile, in
	// Bg, and what it cuts out shows in Back.
	Logo, Full, Back string
	// Art is a mark simple-icons does not carry (brands/art-<slug>.svg).
	Art string
	// Glyph is a lucide icon, for an app without a mark of its own.
	Glyph string
	// Category is where its charges go by default; Cur the currency it is
	// usually billed in, when not CNY.
	Category, Cur string
}

const (
	brandW = "#ffffff"
	brandK = "#000000"
)

// onWhite is a logo on a white tile, in its color.
func brandOnWhite(slug, hex string) Brand { return Brand{Logo: slug, Bg: brandW, Fg: hex} }

// onBlack is a black logo on a black tile, in white.
func brandOnBlack(slug string) Brand { return Brand{Logo: slug, Bg: brandK, Fg: brandW} }

// own is a logo that is its own tile or disc.
func brandOwn(slug, hex, full, back string) Brand {
	if back == "" {
		back = brandW
	}
	return Brand{Logo: slug, Full: full, Back: back, Bg: hex}
}

func mkBrand(name string, match []string, region, kind string, pick bool, look Brand, category, cur string) Brand {
	look.Name, look.Match, look.Region, look.Kind, look.Pick, look.Category, look.Cur = name, match, region, kind, pick, category, cur
	return look
}

func brandMatch(s ...string) []string { return s }

// Brands are the apps known by name, 国内 then 国外.
var Brands = []Brand{
	// ---- 国内 ----
	mkBrand("爱奇艺", brandMatch("爱奇艺", "iqiyi"), "cn", "video", true, Brand{Bg: "#00be06", Art: "iqiyi"}, "vip", ""),
	mkBrand("腾讯视频", brandMatch("腾讯视频", "tencent video"), "cn", "video", true, Brand{Bg: "#ff6a1a", Art: "tencentvideo"}, "vip", ""),
	mkBrand("优酷", brandMatch("优酷", "youku"), "cn", "video", false, Brand{Bg: "#1e9fff", Art: "youku"}, "vip", ""),
	mkBrand("芒果 TV", brandMatch("芒果"), "cn", "video", false, Brand{Bg: "#ff7a00", Art: "mgtv"}, "vip", ""),
	mkBrand("哔哩哔哩大会员", brandMatch("哔哩", "bilibili", "b站"), "cn", "video", true, brandOnWhite("bilibili", "#00a1d6"), "vip", ""),
	mkBrand("网易云音乐", brandMatch("网易云"), "cn", "music", true, brandOwn("neteasecloudmusic", "#d43c33", "circle", ""), "vip", ""),
	mkBrand("QQ 音乐", brandMatch("qq音乐", "qq 音乐", "qqmusic"), "cn", "music", true, Brand{Bg: "#31c27c", Fg: "#ffe14d", Art: "qqmusic"}, "vip", ""),
	mkBrand("酷狗音乐", brandMatch("酷狗"), "cn", "music", false, Brand{Bg: "#2c9eff", Art: "kugou"}, "vip", ""),
	mkBrand("喜马拉雅", brandMatch("喜马拉雅"), "cn", "music", false, Brand{Bg: "#f86442", Glyph: "headphones"}, "vip", ""),
	mkBrand("QQ 会员", brandMatch("qq会员", "qq 会员", "超级会员", "qq vip"), "cn", "social", false, brandOnWhite("qq", "#1ebafc"), "vip", ""),
	mkBrand("微博会员", brandMatch("微博"), "cn", "social", false, brandOnWhite("sinaweibo", "#e6162d"), "vip", ""),
	mkBrand("微信读书", brandMatch("微信读书"), "cn", "reading", true, brandOwn("weread", "#37a7ff", "square", ""), "books", ""),
	mkBrand("知乎盐选", brandMatch("知乎", "盐选"), "cn", "reading", false, brandOwn("zhihu", "#0084ff", "square", ""), "books", ""),
	mkBrand("百度网盘", brandMatch("百度网盘", "百度云"), "cn", "cloud", true, brandOnWhite("baidu", "#2932e1"), "cloud", ""),
	mkBrand("阿里云盘", brandMatch("阿里云盘"), "cn", "cloud", false, Brand{Bg: "#5b5bf6", Art: "alipan"}, "cloud", ""),
	mkBrand("夸克网盘", brandMatch("夸克"), "cn", "cloud", false, Brand{Bg: "#4b5cf0", Art: "quark"}, "cloud", ""),
	mkBrand("华为云空间", brandMatch("华为"), "cn", "cloud", false, brandOnWhite("huawei", "#ff0000"), "cloud", ""),
	mkBrand("小米云服务", brandMatch("小米"), "cn", "cloud", false, brandOwn("xiaomi", "#ff6900", "square", ""), "cloud", ""),
	mkBrand("阿里云", brandMatch("阿里云", "aliyun", "alibaba cloud"), "cn", "tools", false, brandOnWhite("alibabacloud", "#ff6a00"), "software", ""),
	mkBrand("WPS 会员", brandMatch("wps"), "cn", "tools", false, Brand{Bg: "#e33f2f", Art: "wps"}, "software", ""),
	mkBrand("Kimi", brandMatch("kimi"), "cn", "ai", false, brandOnBlack("kimi"), "software", ""),
	mkBrand("通义千问", brandMatch("通义", "qwen"), "cn", "ai", false, brandOnWhite("qwen", "#6950ef"), "software", ""),
	mkBrand("DeepSeek", brandMatch("deepseek"), "cn", "ai", false, brandOnWhite("deepseek", "#5786fe"), "software", ""),
	mkBrand("京东 PLUS", brandMatch("京东", "jd plus"), "cn", "shopping", true, Brand{Bg: "#e1251b", Art: "jd"}, "shopping", ""),
	mkBrand("88VIP", brandMatch("88vip", "淘宝"), "cn", "shopping", false, Brand{Bg: "#ff5000", Art: "taobao"}, "shopping", ""),
	mkBrand("山姆会员", brandMatch("山姆", "sam's club", "sams club"), "cn", "shopping", false, brandOnWhite("samsclub", "#0067a0"), "shopping", ""),
	mkBrand("美团会员", brandMatch("美团"), "cn", "shopping", false, brandOwn("meituan", "#ffd100", "square", "#111111"), "takeout", ""),
	mkBrand("饿了么超级吃货卡", brandMatch("饿了么", "吃货卡"), "cn", "shopping", false, Brand{Bg: "#0097ff", Art: "eleme"}, "takeout", ""),
	mkBrand("原神月卡", brandMatch("原神", "米哈游", "mihoyo", "崩坏", "星穹铁道"), "cn", "game", false, Brand{Logo: "mihoyo", Bg: "#4ea4dd", Fg: brandW}, "game", ""),
	mkBrand("健身房", brandMatch("健身"), "cn", "other", true, Brand{Bg: "#ff8a00", Glyph: "dumbbell"}, "sports", ""),

	// ---- 国外 ----
	mkBrand("iCloud+", brandMatch("icloud"), "intl", "cloud", true, brandOnWhite("icloud", "#3693f3"), "cloud", ""),
	mkBrand("Apple Music", brandMatch("apple music", "applemusic"), "intl", "music", true, brandOwn("applemusic", "#fa243c", "square", ""), "vip", ""),
	mkBrand("Apple TV+", brandMatch("apple tv", "appletv"), "intl", "video", false, brandOnBlack("appletv"), "vip", ""),
	mkBrand("Apple Arcade", brandMatch("apple arcade"), "intl", "game", false, brandOnBlack("applearcade"), "game", ""),
	mkBrand("Apple One", brandMatch("apple one"), "intl", "other", false, brandOnBlack("apple"), "software", ""),
	mkBrand("Netflix", brandMatch("netflix", "奈飞", "网飞"), "intl", "video", true, Brand{Logo: "netflix", Bg: brandK, Fg: "#e50914"}, "vip", ""),
	mkBrand("Spotify", brandMatch("spotify"), "intl", "music", true, brandOwn("spotify", "#1ed760", "circle", brandK), "vip", ""),
	mkBrand("YouTube Premium", brandMatch("youtube", "油管"), "intl", "video", false, brandOnWhite("youtube", "#ff0000"), "vip", ""),
	mkBrand("YouTube Music", brandMatch("youtube music"), "intl", "music", false, brandOwn("youtubemusic", "#ff0000", "circle", ""), "vip", ""),
	mkBrand("Disney+", brandMatch("disney", "迪士尼"), "intl", "video", false, Brand{Bg: "#0b1f5c", Art: "disneyplus"}, "vip", ""),
	mkBrand("HBO Max", brandMatch("hbo"), "intl", "video", false, brandOnBlack("hbomax"), "vip", ""),
	mkBrand("Paramount+", brandMatch("paramount"), "intl", "video", false, brandOnWhite("paramountplus", "#0064ff"), "vip", ""),
	mkBrand("Crunchyroll", brandMatch("crunchyroll"), "intl", "video", false, brandOnWhite("crunchyroll", "#ff5e00"), "vip", ""),
	mkBrand("TIDAL", brandMatch("tidal"), "intl", "music", false, brandOnBlack("tidal"), "vip", ""),
	mkBrand("Deezer", brandMatch("deezer"), "intl", "music", false, brandOnWhite("deezer", "#a238ff"), "vip", ""),
	mkBrand("Audible", brandMatch("audible"), "intl", "reading", false, brandOnWhite("audible", "#f8991c"), "books", ""),
	mkBrand("ChatGPT", brandMatch("chatgpt", "openai"), "intl", "ai", true, Brand{Art: "openai", Bg: brandW, Fg: brandK}, "software", "USD"),
	mkBrand("Claude", brandMatch("claude", "anthropic"), "intl", "ai", true, brandOnWhite("claude", "#d97757"), "software", "USD"),
	mkBrand("Gemini", brandMatch("gemini", "google ai"), "intl", "ai", false, brandOnWhite("googlegemini", "#8e75b2"), "software", "USD"),
	mkBrand("Perplexity", brandMatch("perplexity"), "intl", "ai", false, brandOnWhite("perplexity", "#1fb8cd"), "software", "USD"),
	mkBrand("GitHub Copilot", brandMatch("copilot", "github"), "intl", "ai", false, brandOnBlack("githubcopilot"), "software", "USD"),
	mkBrand("Cursor", brandMatch("cursor"), "intl", "ai", false, brandOnBlack("cursor"), "software", "USD"),
	mkBrand("Poe", brandMatch("poe"), "intl", "ai", false, brandOnWhite("poe", "#5d5cde"), "software", "USD"),
	mkBrand("Notion", brandMatch("notion"), "intl", "tools", false, Brand{Logo: "notion", Bg: brandW, Fg: brandK}, "software", ""),
	mkBrand("Obsidian Sync", brandMatch("obsidian"), "intl", "tools", false, brandOnWhite("obsidian", "#7c3aed"), "software", "USD"),
	mkBrand("Todoist", brandMatch("todoist"), "intl", "tools", false, brandOwn("todoist", "#e44332", "square", ""), "software", ""),
	mkBrand("Evernote", brandMatch("evernote", "印象笔记"), "intl", "tools", false, brandOnWhite("evernote", "#00a82d"), "software", ""),
	mkBrand("Raycast Pro", brandMatch("raycast"), "intl", "tools", false, brandOnWhite("raycast", "#ff6363"), "software", "USD"),
	mkBrand("Setapp", brandMatch("setapp"), "intl", "tools", false, Brand{Logo: "setapp", Bg: "#1d1d1f", Fg: "#e6c3a5"}, "software", "USD"),
	mkBrand("Linear", brandMatch("linear"), "intl", "tools", false, brandOnWhite("linear", "#5e6ad2"), "software", "USD"),
	mkBrand("Figma", brandMatch("figma"), "intl", "tools", false, brandOnWhite("figma", "#f24e1e"), "software", "USD"),
	mkBrand("Grammarly", brandMatch("grammarly"), "intl", "tools", false, brandOwn("grammarly", "#027e6f", "circle", ""), "software", "USD"),
	mkBrand("Zoom", brandMatch("zoom"), "intl", "tools", false, Brand{Logo: "zoom", Bg: "#0b5cff", Fg: brandW}, "software", "USD"),
	mkBrand("Microsoft 365", brandMatch("microsoft", "office 365", "微软"), "intl", "tools", false, Brand{Bg: brandW, Art: "microsoft"}, "software", ""),
	mkBrand("Google One", brandMatch("google one", "谷歌云盘"), "intl", "cloud", false, Brand{Bg: brandW, Art: "googleone"}, "cloud", ""),
	mkBrand("Dropbox", brandMatch("dropbox"), "intl", "cloud", false, brandOnWhite("dropbox", "#0061ff"), "cloud", "USD"),
	mkBrand("1Password", brandMatch("1password"), "intl", "tools", false, brandOwn("1password", "#145fe4", "circle", ""), "software", "USD"),
	mkBrand("Bitwarden", brandMatch("bitwarden"), "intl", "tools", false, brandOnWhite("bitwarden", "#175ddc"), "software", "USD"),
	mkBrand("Proton", brandMatch("proton"), "intl", "tools", false, brandOnWhite("proton", "#6d4aff"), "software", "USD"),
	mkBrand("ExpressVPN", brandMatch("expressvpn"), "intl", "tools", false, brandOnWhite("expressvpn", "#da3940"), "software", "USD"),
	mkBrand("NordVPN", brandMatch("nordvpn"), "intl", "tools", false, brandOnWhite("nordvpn", "#4687ff"), "software", "USD"),
	mkBrand("Duolingo", brandMatch("duolingo", "多邻国"), "intl", "other", false, brandOwn("duolingo", "#58cc02", "square", ""), "course", ""),
	mkBrand("Medium", brandMatch("medium"), "intl", "reading", false, Brand{Art: "medium", Bg: brandK, Fg: brandW}, "books", "USD"),
	mkBrand("Patreon", brandMatch("patreon"), "intl", "social", false, brandOnBlack("patreon"), "hobby", "USD"),
	mkBrand("Twitch", brandMatch("twitch"), "intl", "video", false, brandOnWhite("twitch", "#9146ff"), "vip", "USD"),
	mkBrand("Discord Nitro", brandMatch("discord", "nitro"), "intl", "social", false, brandOnWhite("discord", "#5865f2"), "software", "USD"),
	mkBrand("Telegram Premium", brandMatch("telegram", "电报"), "intl", "social", false, brandOwn("telegram", "#26a5e4", "circle", ""), "software", "USD"),
	mkBrand("X Premium", brandMatch("x premium", "推特", "twitter"), "intl", "social", false, brandOnBlack("x"), "software", "USD"),
	mkBrand("PlayStation Plus", brandMatch("playstation", "ps plus", "psn"), "intl", "game", false, brandOnWhite("playstation", "#0070d1"), "game", ""),
	mkBrand("Xbox Game Pass", brandMatch("xbox", "game pass"), "intl", "game", false, Brand{Bg: "#107c10", Art: "xbox"}, "game", ""),
	mkBrand("Nintendo Switch Online", brandMatch("nintendo", "switch online", "任天堂"), "intl", "game", false, Brand{Bg: "#e60012", Art: "nintendoswitch"}, "game", ""),
}

// BrandPicks are the quick picks under the name field, before 更多.
var BrandPicks = func() []Brand {
	var out []Brand
	for _, b := range Brands {
		if b.Pick {
			out = append(out, b)
		}
	}
	return out
}()

// BrandOf is the app a subscription's name means, nil for none.
func BrandOf(name string) *Brand {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "" {
		return nil
	}
	var best *Brand
	n := 0
	for i := range Brands {
		for _, mt := range Brands[i].Match {
			if len(mt) > n && strings.Contains(s, mt) {
				best, n = &Brands[i], len(mt)
			}
		}
	}
	return best
}

// SuggestBrands are the apps to suggest while a name is typed: those whose
// name or keywords it is part of, at most limit.
func SuggestBrands(typed string, limit int) []Brand {
	s := strings.ToLower(strings.TrimSpace(typed))
	if s == "" {
		return nil
	}
	var out []Brand
	for _, b := range Brands {
		name := strings.ToLower(b.Name)
		if name == s {
			continue
		}
		hit := strings.Contains(name, s)
		for _, mt := range b.Match {
			hit = hit || strings.Contains(mt, s) || strings.Contains(s, mt)
		}
		if hit {
			out = append(out, b)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

// Tile, logo and glyph sizes by "xs" / "sm" / "md", the same as CatIcon's,
// so brand and category tiles match.
var (
	brandTile   = map[string]float32{"xs": 16, "sm": 20, "md": 24}
	brandRadius = map[string]float32{"xs": 4, "sm": 5, "md": 6}
	brandLogo   = map[string]float32{"xs": 11, "sm": 14, "md": 16}
	brandGlyph  = map[string]float32{"xs": 11, "sm": 12, "md": 14}
)

// How much of the tile a logo that is its own tile or disc takes.
var brandFull = map[string]float32{"square": 0.92, "circle": 0.82}

var brandSVGs sync.Map // file or composed key → *ui.SVG

var brandSVGPath = regexp.MustCompile(`\bd="([^"]+)"`)

func brandFile(name string) []byte {
	b, err := brandFiles.ReadFile("brands/" + name + ".svg")
	if err != nil {
		log.Printf("gui: no brand mark %q", name)
		return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"></svg>`)
	}
	return b
}

// brandSVG is a brand's mark, parsed once: the logo or art as it is, or, for
// a logo that is its own tile or disc, the tile drawn in its colors.
func brandSVG(b *Brand) *ui.SVG {
	key := b.Name
	if s, ok := brandSVGs.Load(key); ok {
		return s.(*ui.SVG)
	}
	var data []byte
	switch {
	case b.Logo != "" && b.Full != "":
		d := ""
		if mt := brandSVGPath.FindSubmatch(brandFile(b.Logo)); mt != nil {
			d = string(mt[1])
		}
		back := `<rect x="2" y="2" width="20" height="20" rx="4" fill="` + b.Back + `"/>`
		if b.Full == "circle" {
			back = `<circle cx="12" cy="12" r="8.5" fill="` + b.Back + `"/>`
		}
		data = fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g transform="translate(12 12) scale(%g) translate(-12 -12)">%s<path d="%s" fill="%s"/></g></svg>`,
			brandFull[b.Full], back, d, b.Bg)
	case b.Logo != "":
		data = brandFile(b.Logo)
	case b.Art != "":
		data = brandFile("art-" + b.Art)
	default:
		return nil
	}
	s, err := ui.ParseSVG(data)
	if err != nil {
		log.Printf("gui: brand %q: %v", b.Name, err)
		s = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"></svg>`))
	}
	brandSVGs.Store(key, s)
	return s
}

// BrandTile is an app's own tile (.brand-ico): its logo in its colors on a
// tile rounded like a category's, size "xs" / "sm" / "md".
func (a *App) BrandTile(c *ui.Context, b *Brand, size string) ui.Element {
	if _, ok := brandTile[size]; !ok {
		size = "md"
	}
	px, r := brandTile[size], brandRadius[size]
	fg := ui.Hex(brandW)
	if b.Fg != "" {
		fg = ui.Hex(b.Fg)
	}
	tile := ui.Row(c).Size(px, px).Shrink(0).Center().Radius(r).Background(ui.Hex(b.Bg)).
		InsetShadow(0, 0, 0, 1, ui.RGBA(128, 128, 128, 0.22))
	tile.Children(func() {
		switch {
		case b.Logo != "" && b.Full != "":
			ui.Image(c, brandSVG(b)).Size(px, px)
		case b.Logo != "":
			l := brandLogo[size]
			ui.Icon(c, brandSVG(b)).Size(l, l).TextColor(fg)
		case b.Art != "":
			l := brandLogo[size]
			ui.Image(c, brandSVG(b)).Size(l, l).TextColor(fg)
		case b.Glyph != "":
			g := brandGlyph[size]
			ui.Icon(c, Icon(b.Glyph)).Size(g, g).TextColor(fg)
		}
	})
	if b.Full != "" {
		tile.Clip()
	}
	return tile
}

// SubIcon is a subscription's tile: its app's, when the name is one we know,
// else its category's.
func (a *App) SubIcon(c *ui.Context, name, category, size string) ui.Element {
	if b := BrandOf(name); b != nil {
		return a.BrandTile(c, b, size)
	}
	return a.CatIcon(c, category, size, false)
}
