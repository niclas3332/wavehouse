import clsx from "clsx";
import { useEffect, useRef } from "react";
import { levels, useLevels } from "./levels";
import { isOutput, useConnect } from "./sync";

const reduced = () => window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;

/**
 * Three bars: lows, mids and highs of the song that plays on this device.
 * When the sound plays elsewhere (or cannot be measured) they move evenly.
 */
export function Equalizer({ playing }: { playing: boolean }) {
  const bars = useRef<(HTMLSpanElement | null)[]>([]);
  const output = useConnect(isOutput);
  const ready = useLevels((s) => s.ready);
  const live = playing && output && ready && !reduced();
  useEffect(() => {
    if (!live) return;
    let raf = 0;
    const tick = () => {
      const l = levels();
      if (l) l.forEach((v, i) => bars.current[i]?.style.setProperty("height", `${4 + v * 12}px`));
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => {
      cancelAnimationFrame(raf);
      bars.current.forEach((b) => b?.style.removeProperty("height"));
    };
  }, [live]);
  return (
    <span className="absolute inset-0 flex items-end justify-center gap-[3px] bg-night/55 pb-2.5">
      {[0, 1, 2].map((b) => (
        <span
          key={b}
          ref={(el) => {
            bars.current[b] = el;
          }}
          className={clsx(
            "w-[3px] rounded-full bg-accent",
            live ? "h-1 transition-[height] duration-75" : playing ? "animate-[eq_0.9s_ease-in-out_infinite]" : "h-1",
          )}
          style={live ? undefined : { animationDelay: `${b * 0.18}s`, height: playing ? undefined : 4 }}
        />
      ))}
    </span>
  );
}
