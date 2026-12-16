import { Search, X } from "lucide-react";
import { useContext, useEffect, useState } from "react";
import { haptic } from "../lib/haptics";
import { ScrollContext } from "./TrackList";

/**
 * Phones: the search field of a song list is hidden until the page is pulled
 * down at the top, like Spotify. Returns whether it is shown; it hides again
 * when resetKey changes (another list).
 */
export function useFindOnPull(resetKey: string): boolean {
  const [find, setFind] = useState(false);
  useEffect(() => setFind(false), [resetKey]);
  const scrollEl = useContext(ScrollContext);
  useEffect(() => {
    if (!scrollEl || find) return;
    let y0: number | null = null;
    const start = (e: TouchEvent) => {
      y0 = scrollEl.scrollTop <= 0 ? e.touches[0].clientY : null;
    };
    const move = (e: TouchEvent) => {
      if (y0 !== null && e.touches[0].clientY - y0 > 60) {
        y0 = null;
        haptic();
        setFind(true);
      }
    };
    scrollEl.addEventListener("touchstart", start, { passive: true });
    scrollEl.addEventListener("touchmove", move, { passive: true });
    return () => {
      scrollEl.removeEventListener("touchstart", start);
      scrollEl.removeEventListener("touchmove", move);
    };
  }, [scrollEl, find]);
  return find;
}

/** Search field above a song list. */
export function SearchField({
  value,
  onChange,
  placeholder,
  clearLabel,
}: {
  value: string;
  onChange: (v: string) => void;
  placeholder: string;
  clearLabel: string;
}) {
  return (
    <div className="relative flex-1 md:max-w-xs">
      <Search className="pointer-events-none absolute top-1/2 left-3.5 size-[18px] -translate-y-1/2 text-faint md:left-3 md:size-4" />
      <input
        type="text"
        role="searchbox"
        enterKeyHint="search"
        className="field rounded-full py-2.5 pr-9 pl-10 md:py-1.5 md:pr-8 md:pl-9"
        placeholder={placeholder}
        aria-label={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => e.key === "Escape" && onChange("")}
      />
      {value && (
        <button className="icon-btn absolute top-1/2 right-1 size-8 -translate-y-1/2 md:right-0.5 md:size-7" aria-label={clearLabel} onClick={() => onChange("")}>
          <X className="size-3.5" />
        </button>
      )}
    </div>
  );
}
