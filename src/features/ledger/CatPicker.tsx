import type { TxType } from "../../db/repo";
import { CATEGORIES, groupOf, ofType } from "./categories";
import { CatIcon } from "./CatIcon";

/**
 * Pick a group, then optionally narrow it to one of its subs. Picking a group
 * alone saves it as 未细分; clicking the chosen sub again goes back to that.
 */
export function CatPicker({ type, value, onChange }: { type: TxType; value: string; onChange: (key: string) => void }) {
  const active = ofType(value, type) ? groupOf(value) : null;
  return (
    <>
      <div className="cat-grid">
        {CATEGORIES[type].map((c) => (
          <button
            type="button"
            key={c.key}
            className={"cat-btn" + (active?.key === c.key ? " on" : "")}
            onClick={() => onChange(c.key)}
          >
            <CatIcon cat={c.key} size="sm" />
            {c.label}
          </button>
        ))}
      </div>
      {active && active.subs.length > 0 && (
        <div className="cat-subs">
          {active.subs.map((s) => (
            <button
              type="button"
              key={s.key}
              className={"chip-btn" + (value === s.key ? " on" : "")}
              onClick={() => onChange(value === s.key ? active.key : s.key)}
            >
              <CatIcon cat={s.key} size="sm" bare />
              {s.label}
            </button>
          ))}
        </div>
      )}
    </>
  );
}
