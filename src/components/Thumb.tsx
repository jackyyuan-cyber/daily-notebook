import { useEffect, useRef, useState } from "react";
import { thumbnailUrl } from "../lib/images";
import { useSync } from "../sync/service";

/** A square image thumbnail for list rows, loaded only once it scrolls into view. */
export function Thumb({ value }: { value: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  const [visible, setVisible] = useState(false);
  const [url, setUrl] = useState<string | null | undefined>(undefined);
  const attachment = value.startsWith("att:") ? value.slice(4) : null;
  // When a sync brings the image, try again.
  const version = useSync((s) => (attachment ? (s.versions[attachment] ?? 0) : 0));

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setVisible(true);
          io.disconnect();
        }
      },
      { rootMargin: "200px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, []);

  useEffect(() => {
    if (!visible) return;
    let alive = true;
    void thumbnailUrl(value).then((u) => alive && setUrl(u));
    return () => {
      alive = false;
    };
  }, [visible, value, version]);

  return (
    <span ref={ref} className={"thumb" + (url ? " loaded" : "")} aria-hidden>
      {url && <img src={url} alt="" draggable={false} />}
    </span>
  );
}
