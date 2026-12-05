import type { CSSProperties } from "react";
import { category } from "./categories";

const SIZES = { xs: 11, sm: 12, md: 14 } as const;

/**
 * A category's icon in its group's color: on a tinted tile, or `bare` (just
 * the colored glyph) where it sits inside a chip or a line of text.
 */
export function CatIcon({ cat, size = "md", bare }: { cat: string; size?: keyof typeof SIZES; bare?: boolean }) {
  const c = category(cat);
  return (
    <span className={`cat-ico ${size}${bare ? " bare" : ""}`} style={{ "--c": c.color } as CSSProperties}>
      <c.icon size={SIZES[size]} strokeWidth={2} />
    </span>
  );
}
