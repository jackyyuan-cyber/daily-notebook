// Written by ios/tools/brands.ts from src/features/ledger/brands.tsx; edit
// that table and run the tool again. Logos are simple-icons paths (CC0) as
// template images in Assets/Brands; the art-… images are the marks of
// src/features/ledger/brandMarks.ts, which says where each comes from. The
// marks belong to their owners.
extension Brand {
    /// The shelves the apps are picked from, in order.
    enum Kind: String, CaseIterable, Identifiable {
        case video, music, ai, cloud, tools, reading, social, shopping, game, other

        var id: String { rawValue }

        var label: String {
            switch self {
            case .video: "影视"
            case .music: "音乐"
            case .ai: "AI"
            case .cloud: "网盘"
            case .tools: "工具"
            case .reading: "阅读"
            case .social: "社交"
            case .shopping: "购物"
            case .game: "游戏"
            case .other: "其他"
            }
        }
    }

    static let all: [Brand] = [
        Brand("爱奇艺", ["爱奇艺", "iqiyi"], kind: .video, pick: true, bg: 0x00be06, art: "art-iqiyi", category: "vip"),
        Brand("腾讯视频", ["腾讯视频", "tencent video"], kind: .video, pick: true, bg: 0xff6a1a, art: "art-tencentvideo", category: "vip"),
        Brand("优酷", ["优酷", "youku"], kind: .video, bg: 0x1e9fff, art: "art-youku", category: "vip"),
        Brand("芒果 TV", ["芒果"], kind: .video, bg: 0xff7a00, art: "art-mgtv", category: "vip"),
        Brand("哔哩哔哩大会员", ["哔哩", "bilibili", "b站"], kind: .video, pick: true, bg: 0xffffff, fg: 0x00a1d6, logo: "bilibili", category: "vip"),
        Brand("网易云音乐", ["网易云"], kind: .music, pick: true, bg: 0xd43c33, logo: "neteasecloudmusic", full: .circle, back: 0xffffff, category: "vip"),
        Brand("QQ 音乐", ["qq音乐", "qq 音乐", "qqmusic"], kind: .music, pick: true, bg: 0x31c27c, fg: 0xffe14d, art: "art-qqmusic", category: "vip"),
        Brand("酷狗音乐", ["酷狗"], kind: .music, bg: 0x2c9eff, art: "art-kugou", category: "vip"),
        Brand("喜马拉雅", ["喜马拉雅"], kind: .music, bg: 0xf86442, symbol: "headphones", category: "vip"),
        Brand("QQ 会员", ["qq会员", "qq 会员", "超级会员", "qq vip"], kind: .social, bg: 0xffffff, fg: 0x1ebafc, logo: "qq", category: "vip"),
        Brand("微博会员", ["微博"], kind: .social, bg: 0xffffff, fg: 0xe6162d, logo: "sinaweibo", category: "vip"),
        Brand("微信读书", ["微信读书"], kind: .reading, pick: true, bg: 0x37a7ff, logo: "weread", full: .square, back: 0xffffff, category: "books"),
        Brand("知乎盐选", ["知乎", "盐选"], kind: .reading, bg: 0x0084ff, logo: "zhihu", full: .square, back: 0xffffff, category: "books"),
        Brand("百度网盘", ["百度网盘", "百度云"], kind: .cloud, pick: true, bg: 0xffffff, fg: 0x2932e1, logo: "baidu", category: "cloud"),
        Brand("阿里云盘", ["阿里云盘"], kind: .cloud, bg: 0x5b5bf6, art: "art-alipan", category: "cloud"),
        Brand("夸克网盘", ["夸克"], kind: .cloud, bg: 0x4b5cf0, art: "art-quark", category: "cloud"),
        Brand("华为云空间", ["华为"], kind: .cloud, bg: 0xffffff, fg: 0xff0000, logo: "huawei", category: "cloud"),
        Brand("小米云服务", ["小米"], kind: .cloud, bg: 0xff6900, logo: "xiaomi", full: .square, back: 0xffffff, category: "cloud"),
        Brand("阿里云", ["阿里云", "aliyun", "alibaba cloud"], kind: .tools, bg: 0xffffff, fg: 0xff6a00, logo: "alibabacloud", category: "software"),
        Brand("WPS 会员", ["wps"], kind: .tools, bg: 0xe33f2f, art: "art-wps", category: "software"),
        Brand("Kimi", ["kimi"], kind: .ai, bg: 0x000000, fg: 0xffffff, logo: "kimi", category: "software"),
        Brand("通义千问", ["通义", "qwen"], kind: .ai, bg: 0xffffff, fg: 0x6950ef, logo: "qwen", category: "software"),
        Brand("DeepSeek", ["deepseek"], kind: .ai, bg: 0xffffff, fg: 0x5786fe, logo: "deepseek", category: "software"),
        Brand("京东 PLUS", ["京东", "jd plus"], kind: .shopping, pick: true, bg: 0xe1251b, art: "art-jd", category: "shopping"),
        Brand("88VIP", ["88vip", "淘宝"], kind: .shopping, bg: 0xff5000, art: "art-taobao", category: "shopping"),
        Brand("山姆会员", ["山姆", "sam's club", "sams club"], kind: .shopping, bg: 0xffffff, fg: 0x0067a0, logo: "samsclub", category: "shopping"),
        Brand("美团会员", ["美团"], kind: .shopping, bg: 0xffd100, logo: "meituan", full: .square, back: 0x111111, category: "takeout"),
        Brand("饿了么超级吃货卡", ["饿了么", "吃货卡"], kind: .shopping, bg: 0x0097ff, art: "art-eleme", category: "takeout"),
        Brand("原神月卡", ["原神", "米哈游", "mihoyo", "崩坏", "星穹铁道"], kind: .game, bg: 0x4ea4dd, fg: 0xffffff, logo: "mihoyo", category: "game"),
        Brand("健身房", ["健身"], kind: .other, pick: true, bg: 0xff8a00, symbol: "dumbbell.fill", category: "sports"),
        Brand("iCloud+", ["icloud"], kind: .cloud, pick: true, bg: 0xffffff, fg: 0x3693f3, logo: "icloud", category: "cloud"),
        Brand("Apple Music", ["apple music", "applemusic"], kind: .music, pick: true, bg: 0xfa243c, logo: "applemusic", full: .square, back: 0xffffff, category: "vip"),
        Brand("Apple TV+", ["apple tv", "appletv"], kind: .video, bg: 0x000000, fg: 0xffffff, logo: "appletv", category: "vip"),
        Brand("Apple Arcade", ["apple arcade"], kind: .game, bg: 0x000000, fg: 0xffffff, logo: "applearcade", category: "game"),
        Brand("Apple One", ["apple one"], kind: .other, bg: 0x000000, fg: 0xffffff, logo: "apple", category: "software"),
        Brand("Netflix", ["netflix", "奈飞", "网飞"], kind: .video, pick: true, bg: 0x000000, fg: 0xe50914, logo: "netflix", category: "vip"),
        Brand("Spotify", ["spotify"], kind: .music, pick: true, bg: 0x1ed760, logo: "spotify", full: .circle, back: 0x000000, category: "vip"),
        Brand("YouTube Premium", ["youtube", "油管"], kind: .video, bg: 0xffffff, fg: 0xff0000, logo: "youtube", category: "vip"),
        Brand("YouTube Music", ["youtube music"], kind: .music, bg: 0xff0000, logo: "youtubemusic", full: .circle, back: 0xffffff, category: "vip"),
        Brand("Disney+", ["disney", "迪士尼"], kind: .video, bg: 0x0b1f5c, art: "art-disneyplus", category: "vip"),
        Brand("HBO Max", ["hbo"], kind: .video, bg: 0x000000, fg: 0xffffff, logo: "hbomax", category: "vip"),
        Brand("Paramount+", ["paramount"], kind: .video, bg: 0xffffff, fg: 0x0064ff, logo: "paramountplus", category: "vip"),
        Brand("Crunchyroll", ["crunchyroll"], kind: .video, bg: 0xffffff, fg: 0xff5e00, logo: "crunchyroll", category: "vip"),
        Brand("TIDAL", ["tidal"], kind: .music, bg: 0x000000, fg: 0xffffff, logo: "tidal", category: "vip"),
        Brand("Deezer", ["deezer"], kind: .music, bg: 0xffffff, fg: 0xa238ff, logo: "deezer", category: "vip"),
        Brand("Audible", ["audible"], kind: .reading, bg: 0xffffff, fg: 0xf8991c, logo: "audible", category: "books"),
        Brand("ChatGPT", ["chatgpt", "openai"], kind: .ai, pick: true, bg: 0xffffff, fg: 0x000000, art: "art-openai", category: "software", cur: "USD"),
        Brand("Claude", ["claude", "anthropic"], kind: .ai, pick: true, bg: 0xffffff, fg: 0xd97757, logo: "claude", category: "software", cur: "USD"),
        Brand("Gemini", ["gemini", "google ai"], kind: .ai, bg: 0xffffff, fg: 0x8e75b2, logo: "googlegemini", category: "software", cur: "USD"),
        Brand("Perplexity", ["perplexity"], kind: .ai, bg: 0xffffff, fg: 0x1fb8cd, logo: "perplexity", category: "software", cur: "USD"),
        Brand("GitHub Copilot", ["copilot", "github"], kind: .ai, bg: 0x000000, fg: 0xffffff, logo: "githubcopilot", category: "software", cur: "USD"),
        Brand("Cursor", ["cursor"], kind: .ai, bg: 0x000000, fg: 0xffffff, logo: "cursor", category: "software", cur: "USD"),
        Brand("Poe", ["poe"], kind: .ai, bg: 0xffffff, fg: 0x5d5cde, logo: "poe", category: "software", cur: "USD"),
        Brand("Notion", ["notion"], kind: .tools, bg: 0xffffff, fg: 0x000000, logo: "notion", category: "software"),
        Brand("Obsidian Sync", ["obsidian"], kind: .tools, bg: 0xffffff, fg: 0x7c3aed, logo: "obsidian", category: "software", cur: "USD"),
        Brand("Todoist", ["todoist"], kind: .tools, bg: 0xe44332, logo: "todoist", full: .square, back: 0xffffff, category: "software"),
        Brand("Evernote", ["evernote", "印象笔记"], kind: .tools, bg: 0xffffff, fg: 0x00a82d, logo: "evernote", category: "software"),
        Brand("Raycast Pro", ["raycast"], kind: .tools, bg: 0xffffff, fg: 0xff6363, logo: "raycast", category: "software", cur: "USD"),
        Brand("Setapp", ["setapp"], kind: .tools, bg: 0x1d1d1f, fg: 0xe6c3a5, logo: "setapp", category: "software", cur: "USD"),
        Brand("Linear", ["linear"], kind: .tools, bg: 0xffffff, fg: 0x5e6ad2, logo: "linear", category: "software", cur: "USD"),
        Brand("Figma", ["figma"], kind: .tools, bg: 0xffffff, fg: 0xf24e1e, logo: "figma", category: "software", cur: "USD"),
        Brand("Grammarly", ["grammarly"], kind: .tools, bg: 0x027e6f, logo: "grammarly", full: .circle, back: 0xffffff, category: "software", cur: "USD"),
        Brand("Zoom", ["zoom"], kind: .tools, bg: 0x0b5cff, fg: 0xffffff, logo: "zoom", category: "software", cur: "USD"),
        Brand("Microsoft 365", ["microsoft", "office 365", "微软"], kind: .tools, bg: 0xffffff, art: "art-microsoft", category: "software"),
        Brand("Google One", ["google one", "谷歌云盘"], kind: .cloud, bg: 0xffffff, art: "art-googleone", category: "cloud"),
        Brand("Dropbox", ["dropbox"], kind: .cloud, bg: 0xffffff, fg: 0x0061ff, logo: "dropbox", category: "cloud", cur: "USD"),
        Brand("1Password", ["1password"], kind: .tools, bg: 0x145fe4, logo: "1password", full: .circle, back: 0xffffff, category: "software", cur: "USD"),
        Brand("Bitwarden", ["bitwarden"], kind: .tools, bg: 0xffffff, fg: 0x175ddc, logo: "bitwarden", category: "software", cur: "USD"),
        Brand("Proton", ["proton"], kind: .tools, bg: 0xffffff, fg: 0x6d4aff, logo: "proton", category: "software", cur: "USD"),
        Brand("ExpressVPN", ["expressvpn"], kind: .tools, bg: 0xffffff, fg: 0xda3940, logo: "expressvpn", category: "software", cur: "USD"),
        Brand("NordVPN", ["nordvpn"], kind: .tools, bg: 0xffffff, fg: 0x4687ff, logo: "nordvpn", category: "software", cur: "USD"),
        Brand("Duolingo", ["duolingo", "多邻国"], kind: .other, bg: 0x58cc02, logo: "duolingo", full: .square, back: 0xffffff, category: "course"),
        Brand("Medium", ["medium"], kind: .reading, bg: 0x000000, fg: 0xffffff, art: "art-medium", category: "books", cur: "USD"),
        Brand("Patreon", ["patreon"], kind: .social, bg: 0x000000, fg: 0xffffff, logo: "patreon", category: "hobby", cur: "USD"),
        Brand("Twitch", ["twitch"], kind: .video, bg: 0xffffff, fg: 0x9146ff, logo: "twitch", category: "vip", cur: "USD"),
        Brand("Discord Nitro", ["discord", "nitro"], kind: .social, bg: 0xffffff, fg: 0x5865f2, logo: "discord", category: "software", cur: "USD"),
        Brand("Telegram Premium", ["telegram", "电报"], kind: .social, bg: 0x26a5e4, logo: "telegram", full: .circle, back: 0xffffff, category: "software", cur: "USD"),
        Brand("X Premium", ["x premium", "推特", "twitter"], kind: .social, bg: 0x000000, fg: 0xffffff, logo: "x", category: "software", cur: "USD"),
        Brand("PlayStation Plus", ["playstation", "ps plus", "psn"], kind: .game, bg: 0xffffff, fg: 0x0070d1, logo: "playstation", category: "game"),
        Brand("Xbox Game Pass", ["xbox", "game pass"], kind: .game, bg: 0x107c10, art: "art-xbox", category: "game"),
        Brand("Nintendo Switch Online", ["nintendo", "switch online", "任天堂"], kind: .game, bg: 0xe60012, art: "art-nintendoswitch", category: "game"),
    ]
}
