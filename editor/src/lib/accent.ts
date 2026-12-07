// The accent color: one of the presets, or a custom "#rrggbb". Each preset
// has a light and a dark shade; theme.css picks one by data-theme and derives
// the hover, soft, line, selection and highlight tones from it.

export type AccentPreset = "amber" | "blue" | "purple" | "pink" | "red" | "orange" | "green" | "teal" | "graphite";
/** A preset id, or a custom color as "#rrggbb". */
export type Accent = AccentPreset | `#${string}`;

export const ACCENTS: { id: AccentPreset; label: string; light: string; dark: string }[] = [
  { id: "amber", label: "琥珀", light: "#b7791f", dark: "#e5a03a" },
  { id: "orange", label: "橙", light: "#c8601a", dark: "#f08a3e" },
  { id: "red", label: "红", light: "#c63c3c", dark: "#ef6a62" },
  { id: "pink", label: "粉", light: "#c93b78", dark: "#ef7aac" },
  { id: "purple", label: "紫", light: "#7d4fc4", dark: "#b18cf0" },
  { id: "blue", label: "蓝", light: "#1f6fd6", dark: "#5a9cf8" },
  { id: "teal", label: "青", light: "#12808a", dark: "#4cc2c6" },
  { id: "green", label: "绿", light: "#2f8a52", dark: "#62c088" },
  { id: "graphite", label: "石墨", light: "#5c636d", dark: "#a4a9b1" },
];

export const DEFAULT_ACCENT: Accent = "amber";
export const ACCENT_KEY = "dn-accent";

const HEX = /^#[0-9a-f]{6}$/i;

export function savedAccent(): Accent {
  const v = localStorage.getItem(ACCENT_KEY);
  if (v && (HEX.test(v) || ACCENTS.some((a) => a.id === v))) return v as Accent;
  return DEFAULT_ACCENT;
}

function rgb(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function toHex(c: number[]): string {
  return "#" + c.map((c) => Math.round(Math.min(255, Math.max(0, c))).toString(16).padStart(2, "0")).join("");
}

/** WCAG relative luminance. */
function luminance(hex: string): number {
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  const [r, g, b] = rgb(hex).map(lin) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

const contrast = (a: number, b: number) => (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);

/** Text on a filled accent button: white, or near-black when that reads better. */
export function textOn(hex: string): string {
  const l = luminance(hex);
  return contrast(l, 1) >= contrast(l, luminance("#17140e")) ? "#ffffff" : "#17140e";
}

/** Light and dark shades of `accent`: a preset's own, or a custom color brightened for dark. */
export function accentShades(accent: Accent): { light: string; dark: string } {
  const preset = ACCENTS.find((a) => a.id === accent);
  if (preset) return preset;
  const c = HEX.test(accent) ? accent : "#b7791f";
  const l = luminance(c);
  // Dark surfaces want a lighter shade; a color already light stays as it is.
  const dark = l < 0.18 ? toHex(rgb(c).map((v) => v + (255 - v) * 0.28)) : c;
  return { light: c, dark };
}

export function applyAccent(accent: Accent, root: HTMLElement = document.documentElement) {
  const { light, dark } = accentShades(accent);
  root.style.setProperty("--accent-l", light);
  root.style.setProperty("--accent-d", dark);
  // Every preset's light shade is deep enough for white text, as the design has it.
  const preset = ACCENTS.some((a) => a.id === accent);
  root.style.setProperty("--accent-text-l", preset ? "#ffffff" : textOn(light));
  root.style.setProperty("--accent-text-d", textOn(dark));
}
