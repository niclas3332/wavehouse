import { useRef, type RefObject } from "react";
import type { Track } from "../api/types";
import { Cover } from "../components/ui";
import { haptic } from "../lib/haptics";
import { usePlayer } from "./store";

const SIDE = 80; // px sideways for the next/previous song
const DOWN = 120; // px down to close the player
const FLICK = 0.5; // px/ms: a fast short swipe counts too

/**
 * Cover of the full-screen player on the phone: swipe down closes the player,
 * left plays the next song, right the previous one. Follows the finger.
 */
export function SwipeCover({ track, dialog, onClose, className }: {
  track: Track;
  dialog: RefObject<HTMLDivElement | null>;
  onClose: () => void;
  className?: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const g = useRef<{ x: number; y: number; t: number; id: number; axis: "x" | "y" | "none" | null } | null>(null);

  const move = (el: HTMLElement | null | undefined, transform: string, ms = 0, opacity = "") => {
    if (!el) return;
    el.style.transition = ms ? `transform ${ms}ms ease-out, opacity ${ms}ms ease-out` : "none";
    el.style.transform = transform;
    el.style.opacity = opacity;
  };

  const end = (e: React.PointerEvent, cancelled: boolean) => {
    const s = g.current;
    g.current = null;
    if (!s || e.pointerId !== s.id || !s.axis || s.axis === "none") return;
    const dx = e.clientX - s.x;
    const dy = e.clientY - s.y;
    const dt = Math.max(1, performance.now() - s.t);
    if (s.axis === "y") {
      if (!cancelled && (dy > DOWN || (dy > 30 && dy / dt > FLICK))) {
        haptic(true);
        move(dialog.current, "translateY(100%)", 220);
        setTimeout(onClose, 200);
      } else move(dialog.current, "", 200);
      return;
    }
    const width = window.innerWidth;
    if (cancelled || !(Math.abs(dx) > SIDE || (Math.abs(dx) > 30 && Math.abs(dx) / dt > FLICK))) {
      move(ref.current, "", 200);
      return;
    }
    haptic(true);
    const next = dx < 0;
    move(ref.current, `translateX(${next ? -width : width}px)`, 160, "0");
    setTimeout(() => {
      const p = usePlayer.getState();
      if (next) p.next();
      else if (p.index > 0) p.jump(p.index - 1);
      else p.seek(0);
      // the new cover comes in from the other side
      move(ref.current, `translateX(${next ? width : -width}px)`, 0, "0");
      requestAnimationFrame(() => requestAnimationFrame(() => move(ref.current, "", 200)));
    }, 160);
  };

  return (
    <div
      ref={ref}
      className="touch-none select-none"
      onPointerDown={(e) => {
        if (e.pointerType === "mouse") return;
        g.current = { x: e.clientX, y: e.clientY, t: performance.now(), id: e.pointerId, axis: null };
      }}
      onPointerMove={(e) => {
        const s = g.current;
        if (!s || e.pointerId !== s.id || s.axis === "none") return;
        const dx = e.clientX - s.x;
        const dy = e.clientY - s.y;
        if (!s.axis) {
          if (Math.hypot(dx, dy) < 10) return;
          s.axis = Math.abs(dy) > Math.abs(dx) ? (dy > 0 ? "y" : "none") : "x";
          if (s.axis !== "none") {
            try {
              ref.current?.setPointerCapture(e.pointerId); // keep the finger when it leaves the cover
            } catch {
              /* pointer already gone */
            }
          }
          return;
        }
        if (s.axis === "y") move(dialog.current, `translateY(${Math.max(0, dy)}px)`);
        else move(ref.current, `translateX(${dx}px)`, 0, String(Math.max(0.3, 1 - Math.abs(dx) / 500)));
      }}
      onPointerUp={(e) => end(e, false)}
      onPointerCancel={(e) => end(e, true)}
    >
      <Cover trackId={track.hasCover ? track.id : null} className={className} />
    </div>
  );
}
