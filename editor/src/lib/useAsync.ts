import { useEffect, useState, type DependencyList } from "react";
import { useUI } from "../store/ui";

/**
 * Runs an async query and re-runs it when deps change or after any write
 * (the store's rev). The previous value stays on screen until the new one
 * arrives — after a write and after a deps change alike — so switching a
 * folder or filter swaps the list in one step instead of flashing it empty
 * (and through its empty state) for a frame. `initial` only shows before the
 * very first result.
 */
export function useAsync<T>(fn: () => Promise<T>, deps: DependencyList, initial: T): T {
  const rev = useUI((s) => s.rev);
  const key = JSON.stringify(deps);
  const [value, setValue] = useState<T>(initial);
  useEffect(() => {
    let alive = true;
    fn().then(
      (v) => alive && setValue(() => v),
      (e) => console.error(e),
    );
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, rev]);
  return value;
}

/**
 * Loads `fn` for `key` and keeps the last loaded result until the next one
 * lands, so a detail pane can hold the previous document on screen instead of
 * blanking while the next one loads. Null only before the first load.
 */
export function useLoaded<T>(key: string, fn: () => Promise<T>): { key: string; value: T } | null {
  const [state, setState] = useState<{ key: string; value: T } | null>(null);
  useEffect(() => {
    let alive = true;
    fn().then(
      (value) => alive && setState({ key, value }),
      (e) => console.error(e),
    );
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  return state;
}
