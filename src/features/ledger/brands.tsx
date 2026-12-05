// App tiles for well-known subscriptions, recognized by name: the app's logo
// (from simple-icons, CC0 paths; the marks belong to their owners) where it
// has one, the OpenAI mark drawn here (simple-icons no longer carries it),
// else the brand's color with a glyph or a short mark.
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
  siMedium,
  siMeituan,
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
  type SimpleIcon,
} from "simple-icons";
import { Dumbbell, Music2, Play, Video } from "lucide-react";
import { CatIcon } from "./CatIcon";

type Glyph = ComponentType<{ size?: number; strokeWidth?: number }>;

/**
 * The OpenAI mark: six interlocking links around a hexagon, one hairpin
 * band repeated every 60°. Drawn in currentColor.
 */
export function OpenAIMark({ size = 16 }: { size?: number }) {
  const band = "M18.1 11.5L18.1 6.3A3.5 3.5 0 0 0 11.1 6.3L11.1 11.5";
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round">
      {[0, 60, 120, 180, 240, 300].map((a) => (
        <path key={a} d={band} transform={`rotate(${a} 12 12)`} />
      ))}
    </svg>
  );
}

export interface Brand {
  name: string;
  /** Lowercase pieces of a name that mean this app; the longest match wins. */
  match: string[];
  region: "cn" | "intl";
  /** Offered first, before 更多. */
  pick?: boolean;
  bg: string;
  fg?: string;
  /**
   * The logo, drawn in `fg` on a `bg` tile. A logo that is itself a tile or a
   * disc (`full`) fills the tile instead, in `bg`, over a `back` patch that
   * keeps its cut-out (a note, a play triangle) visible on any background.
   */
  logo?: SimpleIcon;
  full?: "square" | "circle";
  back?: string;
  /** A mark drawn here, sized like a logo. */
  drawn?: Glyph;
  /** Without a logo: a glyph, or else a mark of one or two characters. */
  icon?: Glyph;
  mark?: string;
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
const own = (logo: SimpleIcon, full: "square" | "circle", back = W, color = hex(logo)) => ({ logo, full, back, bg: color });

export const BRANDS: Brand[] = [
  // ---- 国内 ----
  { name: "爱奇艺", match: ["爱奇艺", "iqiyi"], region: "cn", pick: true, bg: "#00be06", mark: "iQ", category: "vip" },
  { name: "腾讯视频", match: ["腾讯视频", "tencent video"], region: "cn", pick: true, bg: "#ff6a1a", icon: Play, category: "vip" },
  { name: "优酷", match: ["优酷", "youku"], region: "cn", bg: "#1e9fff", mark: "优", category: "vip" },
  { name: "芒果 TV", match: ["芒果"], region: "cn", bg: "#ff7a00", mark: "芒", category: "vip" },
  { name: "哔哩哔哩大会员", match: ["哔哩", "bilibili", "b站"], region: "cn", pick: true, ...onWhite(siBilibili), category: "vip" },
  { name: "网易云音乐", match: ["网易云"], region: "cn", pick: true, ...own(siNeteasecloudmusic, "circle"), category: "vip" },
  { name: "QQ 音乐", match: ["qq音乐", "qq 音乐", "qqmusic"], region: "cn", pick: true, bg: "#31c27c", fg: "#ffe14d", icon: Music2, category: "vip" },
  { name: "酷狗音乐", match: ["酷狗"], region: "cn", bg: "#2c9eff", mark: "酷", category: "vip" },
  { name: "喜马拉雅", match: ["喜马拉雅"], region: "cn", bg: "#f86442", mark: "喜", category: "vip" },
  { name: "QQ 会员", match: ["qq会员", "qq 会员", "超级会员", "qq vip"], region: "cn", ...onWhite(siQq), category: "vip" },
  { name: "微博会员", match: ["微博"], region: "cn", ...onWhite(siSinaweibo), category: "vip" },
  { name: "微信读书", match: ["微信读书"], region: "cn", pick: true, ...own(siWeread, "square"), category: "books" },
  { name: "知乎盐选", match: ["知乎", "盐选"], region: "cn", ...own(siZhihu, "square"), category: "books" },
  { name: "百度网盘", match: ["百度网盘", "百度云"], region: "cn", pick: true, ...onWhite(siBaidu), category: "cloud" },
  { name: "阿里云盘", match: ["阿里云盘"], region: "cn", bg: "#5b5bf6", mark: "阿", category: "cloud" },
  { name: "夸克网盘", match: ["夸克"], region: "cn", bg: "#4b5cf0", mark: "夸", category: "cloud" },
  { name: "华为云空间", match: ["华为"], region: "cn", ...onWhite(siHuawei), category: "cloud" },
  { name: "小米云服务", match: ["小米"], region: "cn", ...own(siXiaomi, "square"), category: "cloud" },
  { name: "阿里云", match: ["阿里云", "aliyun", "alibaba cloud"], region: "cn", ...onWhite(siAlibabacloud), category: "software" },
  { name: "WPS 会员", match: ["wps"], region: "cn", bg: "#e33f2f", mark: "W", category: "software" },
  { name: "Kimi", match: ["kimi"], region: "cn", ...onBlack(siKimi), category: "software" },
  { name: "通义千问", match: ["通义", "qwen"], region: "cn", ...onWhite(siQwen), category: "software" },
  { name: "DeepSeek", match: ["deepseek"], region: "cn", ...onWhite(siDeepseek), category: "software" },
  { name: "京东 PLUS", match: ["京东", "jd plus"], region: "cn", pick: true, bg: "#e1251b", mark: "JD", category: "shopping" },
  { name: "88VIP", match: ["88vip", "淘宝"], region: "cn", bg: "#ff5000", mark: "88", category: "shopping" },
  { name: "山姆会员", match: ["山姆", "sam's club", "sams club"], region: "cn", ...onWhite(siSamsclub), category: "shopping" },
  { name: "美团会员", match: ["美团"], region: "cn", ...own(siMeituan, "square", "#111"), category: "takeout" },
  { name: "饿了么超级吃货卡", match: ["饿了么", "吃货卡"], region: "cn", bg: "#0097ff", mark: "饿", category: "takeout" },
  { name: "原神月卡", match: ["原神", "米哈游", "mihoyo", "崩坏", "星穹铁道"], region: "cn", bg: "#4ea4dd", mark: "原", category: "game" },
  { name: "健身房", match: ["健身"], region: "cn", pick: true, bg: "#ff8a00", icon: Dumbbell, category: "sports" },

  // ---- 国外 ----
  { name: "iCloud+", match: ["icloud"], region: "intl", pick: true, ...onWhite(siIcloud), category: "cloud" },
  { name: "Apple Music", match: ["apple music", "applemusic"], region: "intl", pick: true, ...own(siApplemusic, "square"), category: "vip" },
  { name: "Apple TV+", match: ["apple tv", "appletv"], region: "intl", ...onBlack(siAppletv), category: "vip" },
  { name: "Apple Arcade", match: ["apple arcade"], region: "intl", ...onBlack(siApplearcade), category: "game" },
  { name: "Apple One", match: ["apple one"], region: "intl", ...onBlack(siApple), category: "software" },
  { name: "Netflix", match: ["netflix", "奈飞", "网飞"], region: "intl", pick: true, logo: siNetflix, bg: K, fg: hex(siNetflix), category: "vip" },
  { name: "Spotify", match: ["spotify"], region: "intl", pick: true, ...own(siSpotify, "circle", K), category: "vip" },
  { name: "YouTube Premium", match: ["youtube", "油管"], region: "intl", ...own(siYoutube, "square"), category: "vip" },
  { name: "YouTube Music", match: ["youtube music"], region: "intl", ...own(siYoutubemusic, "circle"), category: "vip" },
  { name: "Disney+", match: ["disney", "迪士尼"], region: "intl", bg: "#0b1f5c", mark: "D+", category: "vip" },
  { name: "HBO Max", match: ["hbo"], region: "intl", ...onBlack(siHbomax), category: "vip" },
  { name: "Paramount+", match: ["paramount"], region: "intl", ...onWhite(siParamountplus), category: "vip" },
  { name: "Crunchyroll", match: ["crunchyroll"], region: "intl", ...onWhite(siCrunchyroll), category: "vip" },
  { name: "TIDAL", match: ["tidal"], region: "intl", ...onBlack(siTidal), category: "vip" },
  { name: "Deezer", match: ["deezer"], region: "intl", ...onWhite(siDeezer), category: "vip" },
  { name: "Audible", match: ["audible"], region: "intl", ...onWhite(siAudible), category: "books" },
  { name: "ChatGPT", match: ["chatgpt", "openai"], region: "intl", pick: true, drawn: OpenAIMark, bg: W, fg: K, category: "software", cur: "USD" },
  { name: "Claude", match: ["claude", "anthropic"], region: "intl", pick: true, ...onWhite(siClaude), category: "software", cur: "USD" },
  { name: "Gemini", match: ["gemini", "google ai"], region: "intl", ...onWhite(siGooglegemini), category: "software", cur: "USD" },
  { name: "Perplexity", match: ["perplexity"], region: "intl", ...onWhite(siPerplexity), category: "software", cur: "USD" },
  { name: "GitHub Copilot", match: ["copilot", "github"], region: "intl", ...onBlack(siGithubcopilot), category: "software", cur: "USD" },
  { name: "Cursor", match: ["cursor"], region: "intl", ...onBlack(siCursor), category: "software", cur: "USD" },
  { name: "Poe", match: ["poe"], region: "intl", ...onWhite(siPoe), category: "software", cur: "USD" },
  { name: "Notion", match: ["notion"], region: "intl", logo: siNotion, bg: W, fg: K, category: "software" },
  { name: "Obsidian Sync", match: ["obsidian"], region: "intl", ...onWhite(siObsidian), category: "software", cur: "USD" },
  { name: "Todoist", match: ["todoist"], region: "intl", ...own(siTodoist, "square"), category: "software" },
  { name: "Evernote", match: ["evernote", "印象笔记"], region: "intl", ...onWhite(siEvernote), category: "software" },
  { name: "Raycast Pro", match: ["raycast"], region: "intl", ...onWhite(siRaycast), category: "software", cur: "USD" },
  { name: "Setapp", match: ["setapp"], region: "intl", logo: siSetapp, bg: "#1d1d1f", fg: hex(siSetapp), category: "software", cur: "USD" },
  { name: "Linear", match: ["linear"], region: "intl", ...onWhite(siLinear), category: "software", cur: "USD" },
  { name: "Figma", match: ["figma"], region: "intl", ...onWhite(siFigma), category: "software", cur: "USD" },
  { name: "Grammarly", match: ["grammarly"], region: "intl", ...own(siGrammarly, "circle"), category: "software", cur: "USD" },
  { name: "Zoom", match: ["zoom"], region: "intl", bg: "#0b5cff", icon: Video, category: "software", cur: "USD" },
  { name: "Microsoft 365", match: ["microsoft", "office 365", "微软"], region: "intl", bg: "#d83b01", mark: "M", category: "software" },
  { name: "Google One", match: ["google one", "谷歌云盘"], region: "intl", bg: W, fg: "#4285f4", mark: "1", category: "cloud" },
  { name: "Dropbox", match: ["dropbox"], region: "intl", ...onWhite(siDropbox), category: "cloud", cur: "USD" },
  { name: "1Password", match: ["1password"], region: "intl", ...own(si1password, "circle"), category: "software", cur: "USD" },
  { name: "Bitwarden", match: ["bitwarden"], region: "intl", ...onWhite(siBitwarden), category: "software", cur: "USD" },
  { name: "Proton", match: ["proton"], region: "intl", ...onWhite(siProton), category: "software", cur: "USD" },
  { name: "ExpressVPN", match: ["expressvpn"], region: "intl", ...onWhite(siExpressvpn), category: "software", cur: "USD" },
  { name: "NordVPN", match: ["nordvpn"], region: "intl", ...onWhite(siNordvpn), category: "software", cur: "USD" },
  { name: "Duolingo", match: ["duolingo", "多邻国"], region: "intl", ...own(siDuolingo, "square"), category: "course" },
  { name: "Medium", match: ["medium"], region: "intl", ...own(siMedium, "square", W, K), category: "books", cur: "USD" },
  { name: "Patreon", match: ["patreon"], region: "intl", ...onBlack(siPatreon), category: "hobby", cur: "USD" },
  { name: "Twitch", match: ["twitch"], region: "intl", ...onWhite(siTwitch), category: "vip", cur: "USD" },
  { name: "Discord Nitro", match: ["discord", "nitro"], region: "intl", ...onWhite(siDiscord), category: "software", cur: "USD" },
  { name: "Telegram Premium", match: ["telegram", "电报"], region: "intl", ...own(siTelegram, "circle"), category: "software", cur: "USD" },
  { name: "X Premium", match: ["x premium", "推特", "twitter"], region: "intl", ...onBlack(siX), category: "software", cur: "USD" },
  { name: "PlayStation Plus", match: ["playstation", "ps plus", "psn"], region: "intl", ...onWhite(siPlaystation), category: "game" },
  { name: "Xbox Game Pass", match: ["xbox", "game pass"], region: "intl", bg: "#107c10", mark: "X", category: "game" },
  { name: "Nintendo Switch Online", match: ["nintendo", "switch online", "任天堂"], region: "intl", bg: "#e60012", mark: "N", category: "game" },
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

export function BrandTile({ brand, size = "md" }: { brand: Brand; size?: keyof typeof GLYPH }) {
  const { logo } = brand;
  if (logo && brand.full) {
    const px = TILE[size];
    return (
      <svg className={`brand-ico full ${size}`} width={px} height={px} viewBox="0 0 24 24" aria-hidden>
        {brand.full === "circle" ? (
          <circle cx="12" cy="12" r="8.5" fill={brand.back} />
        ) : (
          <rect x="5" y="5" width="14" height="14" fill={brand.back} />
        )}
        <path d={logo.path} fill={brand.bg} />
      </svg>
    );
  }
  const style = { "--bg": brand.bg, "--fg": brand.fg ?? "#fff" } as CSSProperties;
  return (
    <span className={`brand-ico ${size}`} style={style} aria-hidden>
      {logo ? (
        <svg width={LOGO[size]} height={LOGO[size]} viewBox="0 0 24 24">
          <path d={logo.path} fill="currentColor" />
        </svg>
      ) : brand.drawn ? (
        <brand.drawn size={LOGO[size]} />
      ) : brand.icon ? (
        <brand.icon size={GLYPH[size]} strokeWidth={2.4} />
      ) : (
        <b>{brand.mark}</b>
      )}
    </span>
  );
}

/** A subscription's tile: its app's, when the name is one we know, else its category's. */
export function SubIcon({ name, category, size = "md" }: { name: string; category: string; size?: keyof typeof GLYPH }) {
  const b = brandOf(name);
  return b ? <BrandTile brand={b} size={size} /> : <CatIcon cat={category} size={size} />;
}
