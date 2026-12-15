import { createStore, entries, get, set, del } from "idb-keyval";
import { api } from "../api/client";

/** A play as the server stores it (sent again with the final listened time). */
export interface PlayReport {
  id: string;
  trackId: string;
  startedAt: string;
  msPlayed: number;
  completed: boolean;
  skipped: boolean;
  context: string;
}

// own database: idb-keyval opens one object store per database
const store = createStore("wavehouse-plays", "plays");
let flushing = false;

/** Keeps a play until the server has it (also across offline use). */
export async function queuePlay(p: PlayReport, send = true) {
  await set(p.id, p, store);
  if (send) void flushPlays();
}

/** Sends the kept plays; those changed meanwhile stay for the next time. */
export async function flushPlays() {
  if (flushing || !navigator.onLine) return;
  flushing = true;
  try {
    const all = (await entries<string, PlayReport>(store)).map(([, p]) => p);
    for (let i = 0; i < all.length; i += 200) {
      const chunk = all.slice(i, i + 200);
      await api.recordPlays(chunk);
      for (const p of chunk) {
        const cur = await get<PlayReport>(p.id, store);
        if (cur && cur.msPlayed === p.msPlayed && cur.completed === p.completed && cur.skipped === p.skipped) await del(p.id, store);
      }
    }
  } catch {
    /* offline or server error: try again later */
  } finally {
    flushing = false;
  }
}

/** Listening of the current song: counts time actually played (no seeks). */
export class PlaySession {
  private ms = 0;
  private last: number | null = null;
  private reported = false;
  readonly id = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join(""); // randomUUID exists only over HTTPS; this also works over plain HTTP (dev on the LAN)
  readonly startedAt = new Date().toISOString();

  constructor(
    readonly trackId: string,
    private readonly context: string,
  ) {}

  /** Called on every time update of the audio element. */
  tick(time: number, playing: boolean) {
    if (this.last !== null && playing) {
      const d = time - this.last;
      if (d > 0 && d < 1.5) this.ms += d * 1000;
    }
    this.last = time;
    if (this.ms >= 30_000 && !this.reported) {
      this.reported = true; // a play counts from 30 s (Spotify's rule)
      void queuePlay(this.report(false, false));
    }
  }

  /** The song ended (completed) or another one started (a skip below 30 s). */
  finish(completed: boolean) {
    if (completed || this.ms >= 30_000) void queuePlay(this.report(completed, false));
    else if (this.ms >= 1000) void queuePlay(this.report(false, true));
  }

  /** Keeps the listened time when the page goes away (sent on the next start). */
  save() {
    if (this.reported) void queuePlay(this.report(false, false), false);
  }

  private report(completed: boolean, skipped: boolean): PlayReport {
    return {
      id: this.id,
      trackId: this.trackId,
      startedAt: this.startedAt,
      msPlayed: Math.round(this.ms),
      completed,
      skipped,
      context: this.context,
    };
  }
}
