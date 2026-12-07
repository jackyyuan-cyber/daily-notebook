// App tiles for well-known subscriptions, recognized by name: the app's logo
// (from simple-icons, CC0 paths; the marks belong to their owners) where it
// has one, a mark from brandMarks.ts where simple-icons has none, else the
// brand's color with a glyph.
import type { ComponentType, CSSProperties } from "react";
import {
  si1password,
  siAlibabacloud,
  siApple,
  siApplearcade,
  siApplemusic,
  siAppletv,
  siAudible,
  siBaidu,
  siBilibili,
  siBitwarden,
  siClaude,
  siCrunchyroll,
  siCursor,
  siDeepseek,
  siDeezer,
  siDiscord,
  siDropbox,
  siDuolingo,
  siEvernote,
  siExpressvpn,
  siFigma,
  siGithubcopilot,
  siGooglegemini,
  siGrammarly,
  siHbomax,
  siHuawei,
  siIcloud,
  siKimi,
  siLinear,
  siMeituan,
  siMihoyo,
  siNeteasecloudmusic,
  siNetflix,
  siNordvpn,
  siNotion,
  siObsidian,
  siParamountplus,
  siPatreon,
  siPerplexity,
  siPlaystation,
  siPoe,
  siProton,
  siQq,
  siQwen,
  siRaycast,
  siSamsclub,
  siSetapp,
  siSinaweibo,
  siSpotify,
  siTelegram,
  siTidal,
  siTodoist,
  siTwitch,
  siWeread,
  siX,
  siXiaomi,
  siYoutube,
  siYoutubemusic,
  siZhihu,
  siZoom,
  type SimpleIcon,
} from "simple-icons";
import { Dumbbell, Headphones } from "lucide-react";
import {
  alipanArt,
  disneyplusArt,
  elemeArt,
  googleoneArt,
  iqiyiArt,
  jdArt,
  kugouArt,
  mediumArt,
  mgtvArt,
  microsoftArt,
  nintendoswitchArt,
  openaiArt,
  qqmusicArt,
  quarkArt,
  taobaoArt,
  tencentvideoArt,
  wpsArt,
  xboxArt,
  youkuArt,
  type Art,
} from "./brandMarks";
import { CatIcon } from "./CatIcon";

type Glyph = ComponentType<{ size?: number; strokeWidth?: number }>;

/** The shelves the apps are picked from, in order. */
export const KINDS = [
  { key: "video", label: "影视" },
  { key: "music", label: "音乐" },
  { key: "ai", label: "AI" },
  { key: "cloud", label: "网盘" },
  { key: "tools", label: "工具" },
  { key: "reading", label: "阅读" },
  { key: "social", label: "社交" },
  { key: "shopping", label: "购物" },
  { key: "game", label: "游戏" },
  { key: "other", label: "其他" },
] as const;

export interface Brand {
  name: string;
  /** Lowercase pieces of a name that mean this app; the longest match wins. */
  match: string[];
  region: "cn" | "intl";
  /** Its shelf in the iOS app's picker; here the apps are listed by region. */
  kind: (typeof KINDS)[number]["key"];
  /** Offered first, before 更多. */
  pick?: boolean;
  bg: string;
  fg?: string;
  /**
   * The logo, drawn in `fg` on a `bg` tile. A logo that is itself a tile or a
   * disc (`full`) becomes the tile: the tile takes its color, `bg`, and what
   * the logo cuts out (a note, a play triangle) shows in `back`.
   */
  logo?: SimpleIcon;
  full?: "square" | "circle";
  back?: string;
  /** A mark simple-icons does not carry, sized like a logo. */
  art?: Art;
  /** Without a mark of its own: a glyph. */
  icon?: Glyph;
  /** Where its charges go by default. */
  category: string;
  /** The currency it is usually billed in, when not CNY. */
  cur?: string;
}

const W = "#fff";
const K = "#000";
const hex = (l: SimpleIcon) => "#" + l.hex;
/** A logo on a white tile, in its color. */
const onWhite = (logo: SimpleIcon) => ({ logo, bg: W, fg: hex(logo) });
/** A black logo on a black tile, in white. */
const onBlack = (logo: SimpleIcon) => ({ logo, bg: K, fg: W });
/** A logo that is its own tile or disc. */
const own = (logo: SimpleIcon, full: "square" | "circle", back = W) => ({ logo, full, back, bg: hex(logo) });

export const BRANDS: Brand[] = [
  // ---- 国内 ----
  { name: "爱奇艺", match: ["爱奇艺", "iqiyi"], region: "cn", pick: true, bg: "#00be06", art: iqiyiArt, kind: "video", category: "vip" },
  { name: "腾讯视频", match: ["腾讯视频", "tencent video"], region: "cn", pick: true, bg: "#ff6a1a", art: tencentvideoArt, kind: "video", category: "vip" },
  { name: "优酷", match: ["优酷", "youku"], region: "cn", bg: "#1e9fff", art: youkuArt, kind: "video", category: "vip" },
  { name: "芒果 TV", match: ["芒果"], region: "cn", bg: "#ff7a00", art: mgtvArt, kind: "video", category: "vip" },
  { name: "哔哩哔哩大会员", match: ["哔哩", "bilibili", "b站"], region: "cn", pick: true, ...onWhite(siBilibili), kind: "video", category: "vip" },
  { name: "网易云音乐", match: ["网易云"], region: "cn", pick: true, ...own(siNeteasecloudmusic, "circle"), kind: "music", category: "vip" },
  { name: "QQ 音乐", match: ["qq音乐", "qq 音乐", "qqmusic"], region: "cn", pick: true, bg: "#31c27c", fg: "#ffe14d", art: qqmusicArt, kind: "music", category: "vip" },
  { name: "酷狗音乐", match: ["酷狗"], region: "cn", bg: "#2c9eff", art: kugouArt, kind: "music", category: "vip" },
  { name: "喜马拉雅", match: ["喜马拉雅"], region: "cn", bg: "#f86442", icon: Headphones, kind: "music", category: "vip" },
  { name: "QQ 会员", match: ["qq会员", "qq 会员", "超级会员", "qq vip"], region: "cn", ...onWhite(siQq), kind: "social", category: "vip" },
  { name: "微博会员", match: ["微博"], region: "cn", ...onWhite(siSinaweibo), kind: "social", category: "vip" },
  { name: "微信读书", match: ["微信读书"], region: "cn", pick: true, ...own(siWeread, "square"), kind: "reading", category: "books" },
  { name: "知乎盐选", match: ["知乎", "盐选"], region: "cn", ...own(siZhihu, "square"), kind: "reading", category: "books" },
  { name: "百度网盘", match: ["百度网盘", "百度云"], region: "cn", pick: true, ...onWhite(siBaidu), kind: "cloud", category: "cloud" },
  { name: "阿里云盘", match: ["阿里云盘"], region: "cn", bg: "#5b5bf6", art: alipanArt, kind: "cloud", category: "cloud" },
  { name: "夸克网盘", match: ["夸克"], region: "cn", bg: "#4b5cf0", art: quarkArt, kind: "cloud", category: "cloud" },
  { name: "华为云空间", match: ["华为"], region: "cn", ...onWhite(siHuawei), kind: "cloud", category: "cloud" },
  { name: "小米云服务", match: ["小米"], region: "cn", ...own(siXiaomi, "square"), kind: "cloud", category: "cloud" },
  { name: "阿里云", match: ["阿里云", "aliyun", "alibaba cloud"], region: "cn", ...onWhite(siAlibabacloud), kind: "tools", category: "software" },
  { name: "WPS 会员", match: ["wps"], region: "cn", bg: "#e33f2f", art: wpsArt, kind: "tools", category: "software" },
  { name: "Kimi", match: ["kimi"], region: "cn", ...onBlack(siKimi), kind: "ai", category: "software" },
  { name: "通义千问", match: ["通义", "qwen"], region: "cn", ...onWhite(siQwen), kind: "ai", category: "software" },
  { name: "DeepSeek", match: ["deepseek"], region: "cn", ...onWhite(siDeepseek), kind: "ai", category: "software" },
  { name: "京东 PLUS", match: ["京东", "jd plus"], region: "cn", pick: true, bg: "#e1251b", art: jdArt, kind: "shopping", category: "shopping" },
  { name: "88VIP", match: ["88vip", "淘宝"], region: "cn", bg: "#ff5000", art: taobaoArt, kind: "shopping", category: "shopping" },
  { name: "山姆会员", match: ["山姆", "sam's club", "sams club"], region: "cn", ...onWhite(siSamsclub), kind: "shopping", category: "shopping" },
  { name: "美团会员", match: ["美团"], region: "cn", ...own(siMeituan, "square", "#111"), kind: "shopping", category: "takeout" },
  { name: "饿了么超级吃货卡", match: ["饿了么", "吃货卡"], region: "cn", bg: "#0097ff", art: elemeArt, kind: "shopping", category: "takeout" },
  { name: "原神月卡", match: ["原神", "米哈游", "mihoyo", "崩坏", "星穹铁道"], region: "cn", logo: siMihoyo, bg: "#4ea4dd", fg: W, kind: "game", category: "game" },
  { name: "健身房", match: ["健身"], region: "cn", pick: true, bg: "#ff8a00", icon: Dumbbell, kind: "other", category: "sports" },

  // ---- 国外 ----
  { name: "iCloud+", match: ["icloud"], region: "intl", pick: true, ...onWhite(siIcloud), kind: "cloud", category: "cloud" },
  { name: "Apple Music", match: ["apple music", "applemusic"], region: "intl", pick: true, ...own(siApplemusic, "square"), kind: "music", category: "vip" },
  { name: "Apple TV+", match: ["apple tv", "appletv"], region: "intl", ...onBlack(siAppletv), kind: "video", category: "vip" },
  { name: "Apple Arcade", match: ["apple arcade"], region: "intl", ...onBlack(siApplearcade), kind: "game", category: "game" },
  { name: "Apple One", match: ["apple one"], region: "intl", ...onBlack(siApple), kind: "other", category: "software" },
  { name: "Netflix", match: ["netflix", "奈飞", "网飞"], region: "intl", pick: true, logo: siNetflix, bg: K, fg: hex(siNetflix), kind: "video", category: "vip" },
  { name: "Spotify", match: ["spotify"], region: "intl", pick: true, ...own(siSpotify, "circle", K), kind: "music", category: "vip" },
  { name: "YouTube Premium", match: ["youtube", "油管"], region: "intl", ...onWhite(siYoutube), kind: "video", category: "vip" },
  { name: "YouTube Music", match: ["youtube music"], region: "intl", ...own(siYoutubemusic, "circle"), kind: "music", category: "vip" },
  { name: "Disney+", match: ["disney", "迪士尼"], region: "intl", bg: "#0b1f5c", art: disneyplusArt, kind: "video", category: "vip" },
  { name: "HBO Max", match: ["hbo"], region: "intl", ...onBlack(siHbomax), kind: "video", category: "vip" },
  { name: "Paramount+", match: ["paramount"], region: "intl", ...onWhite(siParamountplus), kind: "video", category: "vip" },
  { name: "Crunchyroll", match: ["crunchyroll"], region: "intl", ...onWhite(siCrunchyroll), kind: "video", category: "vip" },
  { name: "TIDAL", match: ["tidal"], region: "intl", ...onBlack(siTidal), kind: "music", category: "vip" },
  { name: "Deezer", match: ["deezer"], region: "intl", ...onWhite(siDeezer), kind: "music", category: "vip" },
  { name: "Audible", match: ["audible"], region: "intl", ...onWhite(siAudible), kind: "reading", category: "books" },
  { name: "ChatGPT", match: ["chatgpt", "openai"], region: "intl", pick: true, art: openaiArt, bg: W, fg: K, kind: "ai", category: "software", cur: "USD" },
  { name: "Claude", match: ["claude", "anthropic"], region: "intl", pick: true, ...onWhite(siClaude), kind: "ai", category: "software", cur: "USD" },
  { name: "Gemini", match: ["gemini", "google ai"], region: "intl", ...onWhite(siGooglegemini), kind: "ai", category: "software", cur: "USD" },
  { name: "Perplexity", match: ["perplexity"], region: "intl", ...onWhite(siPerplexity), kind: "ai", category: "software", cur: "USD" },
  { name: "GitHub Copilot", match: ["copilot", "github"], region: "intl", ...onBlack(siGithubcopilot), kind: "ai", category: "software", cur: "USD" },
  { name: "Cursor", match: ["cursor"], region: "intl", ...onBlack(siCursor), kind: "ai", category: "software", cur: "USD" },
  { name: "Poe", match: ["poe"], region: "intl", ...onWhite(siPoe), kind: "ai", category: "software", cur: "USD" },
  { name: "Notion", match: ["notion"], region: "intl", logo: siNotion, bg: W, fg: K, kind: "tools", category: "software" },
  { name: "Obsidian Sync", match: ["obsidian"], region: "intl", ...onWhite(siObsidian), kind: "tools", category: "software", cur: "USD" },
  { name: "Todoist", match: ["todoist"], region: "intl", ...own(siTodoist, "square"), kind: "tools", category: "software" },
  { name: "Evernote", match: ["evernote", "印象笔记"], region: "intl", ...onWhite(siEvernote), kind: "tools", category: "software" },
  { name: "Raycast Pro", match: ["raycast"], region: "intl", ...onWhite(siRaycast), kind: "tools", category: "software", cur: "USD" },
  { name: "Setapp", match: ["setapp"], region: "intl", logo: siSetapp, bg: "#1d1d1f", fg: hex(siSetapp), kind: "tools", category: "software", cur: "USD" },
  { name: "Linear", match: ["linear"], region: "intl", ...onWhite(siLinear), kind: "tools", category: "software", cur: "USD" },
  { name: "Figma", match: ["figma"], region: "intl", ...onWhite(siFigma), kind: "tools", category: "software", cur: "USD" },
  { name: "Grammarly", match: ["grammarly"], region: "intl", ...own(siGrammarly, "circle"), kind: "tools", category: "software", cur: "USD" },
  { name: "Zoom", match: ["zoom"], region: "intl", logo: siZoom, bg: "#0b5cff", fg: W, kind: "tools", category: "software", cur: "USD" },
  { name: "Microsoft 365", match: ["microsoft", "office 365", "微软"], region: "intl", bg: W, art: microsoftArt, kind: "tools", category: "software" },
  { name: "Google One", match: ["google one", "谷歌云盘"], region: "intl", bg: W, art: googleoneArt, kind: "cloud", category: "cloud" },
  { name: "Dropbox", match: ["dropbox"], region: "intl", ...onWhite(siDropbox), kind: "cloud", category: "cloud", cur: "USD" },
  { name: "1Password", match: ["1password"], region: "intl", ...own(si1password, "circle"), kind: "tools", category: "software", cur: "USD" },
  { name: "Bitwarden", match: ["bitwarden"], region: "intl", ...onWhite(siBitwarden), kind: "tools", category: "software", cur: "USD" },
  { name: "Proton", match: ["proton"], region: "intl", ...onWhite(siProton), kind: "tools", category: "software", cur: "USD" },
  { name: "ExpressVPN", match: ["expressvpn"], region: "intl", ...onWhite(siExpressvpn), kind: "tools", category: "software", cur: "USD" },
  { name: "NordVPN", match: ["nordvpn"], region: "intl", ...onWhite(siNordvpn), kind: "tools", category: "software", cur: "USD" },
  { name: "Duolingo", match: ["duolingo", "多邻国"], region: "intl", ...own(siDuolingo, "square"), kind: "other", category: "course" },
  { name: "Medium", match: ["medium"], region: "intl", art: mediumArt, bg: K, fg: W, kind: "reading", category: "books", cur: "USD" },
  { name: "Patreon", match: ["patreon"], region: "intl", ...onBlack(siPatreon), kind: "social", category: "hobby", cur: "USD" },
  { name: "Twitch", match: ["twitch"], region: "intl", ...onWhite(siTwitch), kind: "video", category: "vip", cur: "USD" },
  { name: "Discord Nitro", match: ["discord", "nitro"], region: "intl", ...onWhite(siDiscord), kind: "social", category: "software", cur: "USD" },
  { name: "Telegram Premium", match: ["telegram", "电报"], region: "intl", ...own(siTelegram, "circle"), kind: "social", category: "software", cur: "USD" },
  { name: "X Premium", match: ["x premium", "推特", "twitter"], region: "intl", ...onBlack(siX), kind: "social", category: "software", cur: "USD" },
  { name: "PlayStation Plus", match: ["playstation", "ps plus", "psn"], region: "intl", ...onWhite(siPlaystation), kind: "game", category: "game" },
  { name: "Xbox Game Pass", match: ["xbox", "game pass"], region: "intl", bg: "#107c10", art: xboxArt, kind: "game", category: "game" },
  { name: "Nintendo Switch Online", match: ["nintendo", "switch online", "任天堂"], region: "intl", bg: "#e60012", art: nintendoswitchArt, kind: "game", category: "game" },
];

/** The quick picks under the name field, before 更多. */
export const PICKS = BRANDS.filter((b) => b.pick);

export function brandOf(name: string): Brand | undefined {
  const s = name.trim().toLowerCase();
  if (!s) return undefined;
  let best: Brand | undefined;
  let len = 0;
  for (const b of BRANDS) {
    for (const m of b.match) {
      if (m.length > len && s.includes(m)) {
        best = b;
        len = m.length;
      }
    }
  }
  return best;
}

/** Apps to suggest while a name is being typed: those whose name or keywords it is part of. */
export function suggestBrands(typed: string, limit = 8): Brand[] {
  const s = typed.trim().toLowerCase();
  if (!s) return [];
  return BRANDS.filter(
    (b) => b.name.toLowerCase() !== s && (b.name.toLowerCase().includes(s) || b.match.some((m) => m.includes(s) || s.includes(m))),
  ).slice(0, limit);
}

// Same glyph sizes as CatIcon, so brand and category tiles match.
const GLYPH = { xs: 11, sm: 12, md: 14 } as const;
const TILE = { xs: 16, sm: 20, md: 24 } as const;
const LOGO = { xs: 11, sm: 14, md: 16 } as const;

/** How much of the tile a logo that is its own tile or disc takes. */
export const FULL = { square: 0.92, circle: 0.82 } as const;

export function BrandTile({ brand, size = "md" }: { brand: Brand; size?: keyof typeof GLYPH }) {
  const { logo, art } = brand;
  const style = { "--bg": brand.bg, "--fg": brand.fg ?? "#fff" } as CSSProperties;
  if (logo && brand.full) {
    const px = TILE[size];
    const k = FULL[brand.full];
    return (
      <span className={`brand-ico full ${size}`} style={style} aria-hidden>
        <svg width={px} height={px} viewBox="0 0 24 24">
          <g transform={`translate(12 12) scale(${k}) translate(-12 -12)`}>
            {brand.full === "circle" ? (
              <circle cx="12" cy="12" r="8.5" fill={brand.back} />
            ) : (
              <rect x="2" y="2" width="20" height="20" rx="4" fill={brand.back} />
            )}
            <path d={logo.path} fill={brand.bg} />
          </g>
        </svg>
      </span>
    );
  }
  return (
    <span className={`brand-ico ${size}`} style={style} aria-hidden>
      {logo ? (
        <svg width={LOGO[size]} height={LOGO[size]} viewBox="0 0 24 24">
          <path d={logo.path} fill="currentColor" />
        </svg>
      ) : art ? (
        <svg
          width={LOGO[size]}
          height={LOGO[size]}
          viewBox={`0 0 ${art.width} ${art.height}`}
          dangerouslySetInnerHTML={{ __html: art.body }}
        />
      ) : brand.icon ? (
        <brand.icon size={GLYPH[size]} strokeWidth={2.4} />
      ) : null}
    </span>
  );
}

/** A subscription's tile: its app's, when the name is one we know, else its category's. */
export function SubIcon({ name, category, size = "md" }: { name: string; category: string; size?: keyof typeof GLYPH }) {
  const b = brandOf(name);
  return b ? <BrandTile brand={b} size={size} /> : <CatIcon cat={category} size={size} />;
}
