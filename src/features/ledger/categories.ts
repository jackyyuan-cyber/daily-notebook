import {
  Activity,
  AppWindow,
  Apple,
  Award,
  Baby,
  Backpack,
  Banknote,
  Bath,
  BedDouble,
  Bike,
  Bone,
  BookOpen,
  Briefcase,
  BriefcaseBusiness,
  BrushCleaning,
  Building,
  Building2,
  Bus,
  CarTaxiFront,
  Carrot,
  Cat,
  ChartCandlestick,
  ChartPie,
  Clapperboard,
  Clock,
  Cloud,
  Coffee,
  Coins,
  Cookie,
  Droplet,
  Dumbbell,
  EggFried,
  Ellipsis,
  Flag,
  Flower2,
  Fuel,
  Gamepad2,
  Gavel,
  Gem,
  Gift,
  Glasses,
  GraduationCap,
  Hammer,
  Hand,
  HandCoins,
  HandHeart,
  HandPlatter,
  Heart,
  HeartHandshake,
  HeartPulse,
  Home,
  Hospital,
  IdCard,
  KeyRound,
  Landmark,
  Laptop,
  Lightbulb,
  Luggage,
  Mail,
  Mic,
  Milestone,
  Milk,
  Moon,
  Package,
  PackageOpen,
  PaintRoller,
  Palette,
  PartyPopper,
  PawPrint,
  PenLine,
  Pencil,
  PencilLine,
  Percent,
  Phone,
  Pill,
  PlaneTakeoff,
  Popcorn,
  Presentation,
  Puzzle,
  Receipt,
  ReceiptText,
  Recycle,
  Sandwich,
  Scale,
  School,
  Scissors,
  ShieldCheck,
  Shirt,
  ShoppingBag,
  ShoppingBasket,
  ShowerHead,
  Smartphone,
  Smile,
  Sofa,
  Soup,
  SquareParking,
  Stamp,
  Stethoscope,
  Syringe,
  Tablets,
  Tent,
  Ticket,
  ToyBrick,
  TrainFront,
  TramFront,
  TrendingUp,
  Trophy,
  Tv,
  Undo2,
  Utensils,
  UtensilsCrossed,
  Wifi,
  Wine,
  Wrench,
  Zap,
  type LucideIcon,
} from "lucide-react";
import type { TxType } from "../../db/repo";

/**
 * Two levels: a group (餐饮) and its subcategories (午餐). A record stores one
 * key, either a group's ("未细分") or a sub's. Keys are unique across both
 * levels and both types, and the old flat keys (food, snack, salary…) are kept
 * as groups or subs, so records saved before the split still resolve.
 */
export interface Category {
  key: string;
  label: string;
  /** Pinyin initials (and aliases), space-separated, for typing "wc" → 午餐. */
  py: string;
  icon: LucideIcon;
  color: string;
  type: TxType;
  /** Key of the group; equals `key` for a group. */
  group: string;
}

export interface CategoryGroup extends Category {
  subs: Category[];
}

type SubDef = [key: string, label: string, py: string, icon: LucideIcon];

function g(
  type: TxType,
  key: string,
  label: string,
  py: string,
  icon: LucideIcon,
  color: string,
  subs: SubDef[],
): CategoryGroup {
  const base = { icon, color, type, group: key };
  return {
    ...base,
    key,
    label,
    py,
    subs: subs.map(([k, l, p, i]) => ({ ...base, key: k, label: l, py: p, icon: i })),
  };
}

export const CATEGORIES: Record<TxType, CategoryGroup[]> = {
  expense: [
    g("expense", "food", "餐饮", "cy", Utensils, "#d97757", [
      ["breakfast", "早餐", "zc", EggFried],
      ["lunch", "午餐", "wc", Sandwich],
      ["dinner", "晚餐", "wc", Soup],
      ["latenight", "夜宵", "yx", Moon],
      ["takeout", "外卖", "wm", PackageOpen],
      ["feast", "聚餐", "jc", UtensilsCrossed],
      ["snack", "零食", "ls", Cookie],
      ["drink", "饮品咖啡", "yp kf nc", Coffee],
      ["fruit", "水果", "sg", Apple],
      ["grocery", "买菜", "mc cs", Carrot],
      ["alcohol", "酒水", "js", Wine],
    ]),
    g("expense", "transport", "交通", "jt", Bus, "#5b8fd1", [
      ["metro", "公交地铁", "gj dt gjdt", TramFront],
      ["taxi", "打车", "dc", CarTaxiFront],
      ["bike", "共享单车", "gxdc dc", Bike],
      ["fuel", "加油充电", "jy cd jycd", Fuel],
      ["parking", "停车", "tc", SquareParking],
      ["toll", "过路费", "glf", Milestone],
      ["train", "火车高铁", "hc gt hcgt", TrainFront],
      ["flight", "机票", "jp fj", PlaneTakeoff],
      ["carcare", "车辆保养", "by wx clby", Wrench],
    ]),
    g("expense", "shopping", "购物", "gw", ShoppingBag, "#c46a9a", [
      ["clothes", "服饰鞋包", "fs xb fsxb", Shirt],
      ["daily", "日用品", "ryp", ShoppingBasket],
      ["digital", "数码电器", "sm dq smdq", Laptop],
      ["homegoods", "家居家纺", "jj jf jjjf", Sofa],
      ["accessory", "饰品配件", "sp pj sppj", Gem],
      ["outdoor", "运动户外", "yd hw ydhw", Tent],
    ]),
    g("expense", "housing", "居住", "jz", Home, "#8a7fd0", [
      ["rent", "房租", "fz", KeyRound],
      ["mortgage", "房贷", "fd", Building],
      ["property", "物业费", "wyf wy", Building2],
      ["utilities", "水电燃气", "sd rq sdrq", Zap],
      ["repair", "维修", "wx", Hammer],
      ["cleaning", "家政保洁", "jz bj jzbj", BrushCleaning],
      ["renovation", "装修", "zx", PaintRoller],
    ]),
    g("expense", "phone", "通讯", "tx", Smartphone, "#7d8a99", [
      ["mobile", "话费", "hf", Phone],
      ["broadband", "宽带", "kd", Wifi],
      ["software", "软件订阅", "rj dy rjdy", AppWindow],
      ["cloud", "云存储", "ycc", Cloud],
    ]),
    g("expense", "fun", "娱乐", "yl", Popcorn, "#4fa69a", [
      ["movie", "电影演出", "dy yc dyyc", Clapperboard],
      ["game", "游戏", "yx", Gamepad2],
      ["vip", "影音会员", "hy yyhy", Tv],
      ["sports", "运动健身", "yd js ydjs", Dumbbell],
      ["bar", "KTV酒吧", "ktv jb", Mic],
      ["party", "聚会", "jh", PartyPopper],
      ["hobby", "兴趣爱好", "xq ah xqah", Palette],
    ]),
    g("expense", "travel", "旅行", "lx", Luggage, "#3fa7c4", [
      ["hotel", "酒店住宿", "jd zs jdzs", BedDouble],
      ["ticket", "景点门票", "jd mp jdmp", Ticket],
      ["tour", "跟团游", "gty", Flag],
      ["visa", "签证证件", "qz zj qzzj", IdCard],
      ["souvenir", "纪念品", "jnp", Stamp],
    ]),
    g("expense", "health", "医疗", "yl yiliao", HeartPulse, "#d0605a", [
      ["clinic", "挂号门诊", "gh mz ghmz", Stethoscope],
      ["medicine", "药品", "yp", Pill],
      ["hospital", "住院", "zy", Hospital],
      ["checkup", "体检", "tj", Activity],
      ["dental", "牙科", "yk", Smile],
      ["supplement", "保健品", "bjp", Tablets],
      ["glasses", "眼镜", "yj", Glasses],
    ]),
    g("expense", "learning", "学习", "xx", GraduationCap, "#6b9a4f", [
      ["books", "书籍", "sj", BookOpen],
      ["course", "课程培训", "kc px kcpx", Presentation],
      ["exam", "考试报名", "ks bm ksbm", PencilLine],
      ["tuition", "学费", "xf", School],
      ["stationery", "文具", "wj", Pencil],
    ]),
    g("expense", "care", "个护", "gh", Flower2, "#b77fc9", [
      ["haircut", "理发", "lf", Scissors],
      ["beauty", "美妆护肤", "mz hf mzhf", Droplet],
      ["salon", "美容美甲", "mr mj mrmj", Hand],
      ["spa", "洗浴按摩", "xy am xyam", Bath],
    ]),
    g("expense", "kids", "育儿", "ye", Baby, "#9cb84a", [
      ["formula", "奶粉辅食", "nf fs nffs", Milk],
      ["diaper", "尿布用品", "nb nbyp", Package],
      ["toys", "玩具", "wj", ToyBrick],
      ["kidclothes", "童装", "tz", Shirt],
      ["kidclass", "早教兴趣", "zj zjxq", Puzzle],
      ["childcare", "托育学费", "ty tyxf", Backpack],
    ]),
    g("expense", "pet", "宠物", "cw", PawPrint, "#c58f5a", [
      ["petfood", "宠物食品", "cwsp sp", Bone],
      ["petgoods", "宠物用品", "cwyp yp", Cat],
      ["petvet", "宠物医疗", "cwyl yl", Syringe],
      ["petgroom", "洗护美容", "xh mr xhmr", ShowerHead],
    ]),
    g("expense", "gift", "人情", "rq", HeartHandshake, "#d4a03f", [
      ["present", "送礼", "sl", Gift],
      ["redpacket", "红包礼金", "hb lj hblj", Mail],
      ["treat", "请客", "qk", HandPlatter],
      ["parents", "孝敬长辈", "xj zb xjzb", Heart],
      ["charity", "慈善捐赠", "cs jz csjz", HandHeart],
    ]),
    g("expense", "finance", "金融", "jr", Landmark, "#6f86a8", [
      ["insurance", "保险", "bx", ShieldCheck],
      ["interest", "贷款利息", "dk lx dklx", Percent],
      ["fee", "手续费", "sxf", Receipt],
      ["tax", "税费", "sf", Scale],
      ["fine", "罚款", "fk", Gavel],
    ]),
    g("expense", "other", "其他", "qt", Ellipsis, "#9a958b", []),
  ],
  income: [
    g("income", "work", "工作", "gz", Briefcase, "#4f9a6a", [
      ["salary", "工资", "gz", Banknote],
      ["bonus", "奖金", "jj", Award],
      ["overtime", "加班费", "jbf", Clock],
      ["allowance", "补贴", "bt", Coins],
      ["reimburse", "报销", "bx", ReceiptText],
    ]),
    g("income", "invest", "理财", "lc", TrendingUp, "#5b8fd1", [
      ["interest-in", "利息", "lx", Percent],
      ["stock", "股票基金", "gp jj gpjj", ChartCandlestick],
      ["dividend", "分红", "fh", ChartPie],
      ["rent-in", "租金", "zj", KeyRound],
    ]),
    g("income", "side", "副业", "fy", Lightbulb, "#c58f5a", [
      ["parttime", "兼职", "jz", BriefcaseBusiness],
      ["royalty", "稿费版税", "gf bs gfbs", PenLine],
      ["resale", "二手转卖", "es zm eszm", Recycle],
    ]),
    g("income", "gift-in", "人情", "rq", HandCoins, "#d4a03f", [
      ["redpacket-in", "红包", "hb", Mail],
      ["cashgift-in", "礼金", "lj", Banknote],
    ]),
    g("income", "other-in", "其他", "qt", Ellipsis, "#9a958b", [
      ["refund", "退款", "tk", Undo2],
      ["prize", "中奖", "zj", Trophy],
    ]),
  ],
};

const GROUPS = new Map([...CATEGORIES.expense, ...CATEGORIES.income].map((c) => [c.key, c]));
const ALL = new Map<string, Category>();
for (const grp of GROUPS.values()) {
  ALL.set(grp.key, grp);
  for (const s of grp.subs) ALL.set(s.key, s);
}

const OTHER = GROUPS.get("other")!;

/**
 * A list filter is a key, or "=" + a group's key for only the records left at
 * the group itself (未细分) — the bare group key means the whole group.
 */
export const unsorted = (group: string) => "=" + group;
const bare = (key: string) => (key.startsWith("=") ? key.slice(1) : key);

/** Any key, group or sub; an unknown one shows as its own key under 其他. */
export function category(key: string): Category {
  return ALL.get(bare(key)) ?? { ...OTHER, key, label: key, py: "" };
}

/** The group a key belongs to (itself, for a group). */
export function groupOf(key: string): CategoryGroup {
  return GROUPS.get(category(key).group) ?? OTHER;
}

export const isGroup = (key: string) => GROUPS.has(key);

/** "餐饮 · 午餐", or just "餐饮" for a group. */
export function fullLabel(key: string): string {
  const c = category(key);
  if (key.startsWith("=")) return `${c.label} · 未细分`;
  return isGroup(key) || !ALL.has(key) ? c.label : `${groupOf(key).label} · ${c.label}`;
}

/** Whether a record's key falls under a list filter (see `unsorted`). */
export const inCategory = (key: string, filter: string) =>
  key === bare(filter) || (isGroup(filter) && groupOf(key).key === filter);

/** Whether a key can be used for this type of record. */
export const ofType = (key: string, type: TxType) => ALL.get(key)?.type === type;

/**
 * Every key whose name contains `q`, for full-text search over records. A
 * matching group brings its subs, so "餐饮" also finds 午餐 records.
 */
export function keysNamed(q: string): string[] {
  const s = q.trim().toLowerCase();
  if (!s) return [];
  const out = new Set<string>();
  for (const grp of GROUPS.values()) {
    const all = grp.label.toLowerCase().includes(s);
    if (all) out.add(grp.key);
    for (const c of grp.subs) if (all || c.label.toLowerCase().includes(s)) out.add(c.key);
  }
  return [...out];
}

const words = (c: Category) => c.py.split(" ");
const hit = (c: Category, s: string) => c.label.toLowerCase().includes(s) || words(c).some((w) => w.startsWith(s));

/**
 * Flat, ordered matches for a typed filter. Empty → just the groups. A group
 * that matches brings all its subs along, so "cy" lists 餐饮 and everything in it.
 */
export function searchCategories(type: TxType, query: string): Category[] {
  const s = query.trim().toLowerCase();
  const out: Category[] = [];
  for (const grp of CATEGORIES[type]) {
    if (!s) {
      out.push(grp);
      continue;
    }
    if (hit(grp, s)) out.push(grp, ...grp.subs);
    else out.push(...grp.subs.filter((c) => hit(c, s)));
  }
  return out;
}
