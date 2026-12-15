// Mermaid diagrams: a block of code in the language "mermaid" shows as the
// diagram it describes. The page draws it under its code (codeBlock.ts); the
// native editor, which has no DOM to lay a diagram out in, asks this page for
// its picture (window.dnMermaid, gui/nativemermaid.go).
//
// The library is large and loads when the first diagram is drawn. Labels are
// SVG text, not HTML: an SVG holding a foreignObject taints the canvas its
// picture is made on in WebKit.
import type { Mermaid, MermaidConfig } from "mermaid";

const FONT = '-apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Hiragino Sans GB", "Helvetica Neue", sans-serif';

// The app's tokens (theme.css), as the diagram's colors: boxes of surface-2
// with strong borders, lines in text-3, and a quiet tint of blue, green and
// amber where a diagram needs more than one color.
const LIGHT = {
  background: "#ffffff",
  primaryColor: "#f2f3f5",
  primaryBorderColor: "#c3c7cd",
  primaryTextColor: "#17181a",
  secondaryColor: "#e8eef7",
  secondaryBorderColor: "#b9c8de",
  secondaryTextColor: "#17181a",
  tertiaryColor: "#f8f8f9",
  tertiaryBorderColor: "#e5e7ea",
  tertiaryTextColor: "#17181a",
  lineColor: "#868b93",
  textColor: "#17181a",
  mainBkg: "#f2f3f5",
  nodeBorder: "#c3c7cd",
  clusterBkg: "#f8f8f9",
  clusterBorder: "#e5e7ea",
  edgeLabelBackground: "#ffffff",
  titleColor: "#17181a",
  noteBkgColor: "#fbf3e0",
  noteBorderColor: "#e6d3a3",
  noteTextColor: "#17181a",
  actorBkg: "#f2f3f5",
  actorBorder: "#c3c7cd",
  actorLineColor: "#c3c7cd",
  signalColor: "#4a4e55",
  signalTextColor: "#17181a",
  labelBoxBkgColor: "#f2f3f5",
  labelBoxBorderColor: "#c3c7cd",
  activationBkgColor: "#e8eef7",
  activationBorderColor: "#b9c8de",
  pie1: "#3c6db0",
  pie2: "#2f8a52",
  pie3: "#b7791f",
  pie4: "#c9443a",
  pie5: "#7d5bc4",
  pie6: "#868b93",
  pie7: "#86a8d6",
  pie8: "#74c290",
  pieStrokeColor: "#ffffff",
  pieOuterStrokeColor: "#ffffff",
  pieSectionTextColor: "#ffffff",
  pieOpacity: "1",
  attributeBackgroundColorOdd: "#ffffff",
  attributeBackgroundColorEven: "#f8f8f9",
};

const DARK = {
  ...LIGHT,
  darkMode: true,
  background: "#1a1a1c",
  primaryColor: "#28282b",
  primaryBorderColor: "#4a4a50",
  primaryTextColor: "#ececef",
  secondaryColor: "#263243",
  secondaryBorderColor: "#3d5273",
  secondaryTextColor: "#ececef",
  tertiaryColor: "#202022",
  tertiaryBorderColor: "#2c2c30",
  tertiaryTextColor: "#ececef",
  lineColor: "#76767c",
  textColor: "#ececef",
  mainBkg: "#28282b",
  nodeBorder: "#4a4a50",
  clusterBkg: "#202022",
  clusterBorder: "#2c2c30",
  edgeLabelBackground: "#1a1a1c",
  titleColor: "#ececef",
  noteBkgColor: "#3a321d",
  noteBorderColor: "#5c4d24",
  noteTextColor: "#ececef",
  actorBkg: "#28282b",
  actorBorder: "#4a4a50",
  actorLineColor: "#4a4a50",
  signalColor: "#a3a3a9",
  signalTextColor: "#ececef",
  labelBoxBkgColor: "#28282b",
  labelBoxBorderColor: "#4a4a50",
  activationBkgColor: "#263243",
  activationBorderColor: "#3d5273",
  pie1: "#86a8d6",
  pie2: "#74c290",
  pie3: "#e5a03a",
  pie4: "#e8695d",
  pie5: "#b9a3e8",
  pie6: "#76767c",
  pie7: "#3c6db0",
  pie8: "#2f8a52",
  pieStrokeColor: "#1a1a1c",
  pieOuterStrokeColor: "#1a1a1c",
  pieSectionTextColor: "#1a1a1c",
  attributeBackgroundColorOdd: "#1a1a1c",
  attributeBackgroundColorEven: "#202022",
};

function config(dark: boolean): MermaidConfig {
  return {
    startOnLoad: false,
    // Notes come from anywhere, as a sync or a paste: no scripts, no clicks.
    securityLevel: "strict",
    suppressErrorRendering: true,
    htmlLabels: false,
    // Flat: no shadows under the boxes.
    look: "classic",
    theme: "base",
    themeVariables: { ...(dark ? DARK : LIGHT), dropShadow: "none", fontFamily: FONT, fontSize: "14px" },
    fontFamily: FONT,
  };
}

/** A diagram drawn: its SVG, and its size in CSS pixels. */
export interface Chart {
  svg: string;
  width: number;
  height: number;
}

let lib: Promise<Mermaid> | undefined;
let last: Promise<unknown> = Promise.resolve();
let seq = 0;

/** The size the SVG says it has: its viewBox, or its width and height. */
function sizeOf(el: SVGSVGElement): [number, number] {
  const [, , bw = 0, bh = 0] = (el.getAttribute("viewBox") ?? "").split(/[\s,]+/).map(Number);
  if (bw > 0 && bh > 0) return [bw, bh];
  const w = parseFloat(el.getAttribute("width") ?? "");
  const h = parseFloat(el.getAttribute("height") ?? "");
  return w > 0 && h > 0 ? [w, h] : [0, 0];
}

async function draw(code: string, dark: boolean): Promise<Chart> {
  lib ??= import("mermaid").then((m) => m.default);
  const mermaid = await lib;
  // The library keeps one configuration: set for each diagram, as the two
  // themes are asked for in turn.
  mermaid.initialize(config(dark));
  const id = `dn-mermaid-${++seq}`;
  try {
    const { svg } = await mermaid.render(id, code);
    const el = new DOMParser().parseFromString(svg, "image/svg+xml").documentElement as unknown as SVGSVGElement;
    const [width, height] = sizeOf(el);
    if (!(width > 0 && height > 0)) throw new Error("图表没有内容");
    // Its own size, not the width of what holds it: a picture of it has no
    // such width, and under its code it is centered at its size.
    el.setAttribute("width", String(width));
    el.setAttribute("height", String(height));
    el.style.maxWidth = "100%";
    return { svg: new XMLSerializer().serializeToString(el), width, height };
  } finally {
    // What a failed drawing leaves in the page.
    document.getElementById(id)?.remove();
    document.getElementById("d" + id)?.remove();
  }
}

/** Draws the diagram code describes; rejects with what is wrong with it.
 *  One at a time: the library lays a diagram out in the page itself. */
export function renderChart(code: string, dark: boolean): Promise<Chart> {
  const next = last.then(
    () => draw(code, dark),
    () => draw(code, dark),
  );
  last = next.catch(() => undefined);
  return next;
}

/** What is wrong with a diagram's code, in a few lines. */
export function chartError(e: unknown): string {
  const s = e instanceof Error ? e.message : String(e);
  return s.trim() || "图表画不出来";
}

// The longest side of a picture, in pixels.
const MAX_SIDE = 4096;

/** The diagram as a PNG (a data: URL) of scale pixels to the CSS pixel, with
 *  its size in CSS pixels, or what is wrong with its code. Never rejects. */
export async function chartPng(
  code: string,
  dark: boolean,
  scale: number,
): Promise<{ png?: string; width?: number; height?: number; error?: string }> {
  try {
    const { svg, width, height } = await renderChart(code, dark);
    const k = Math.min(scale, MAX_SIDE / width, MAX_SIDE / height);
    const img = new Image();
    img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
    await img.decode();
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(width * k));
    canvas.height = Math.max(1, Math.round(height * k));
    canvas.getContext("2d")!.drawImage(img, 0, 0, canvas.width, canvas.height);
    return { png: canvas.toDataURL("image/png"), width, height };
  } catch (e) {
    return { error: chartError(e) };
  }
}

/** Whether a block of code in language lang is a diagram. */
export const isMermaid = (lang: unknown) => typeof lang === "string" && lang.trim().toLowerCase() === "mermaid";

declare global {
  interface Window {
    dnMermaid?: { png: typeof chartPng };
  }
}

/** Lets the native editor ask this page for diagrams. */
export function installMermaid() {
  window.dnMermaid = { png: chartPng };
}
