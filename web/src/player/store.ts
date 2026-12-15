import { create } from "zustand";
import type { Track } from "../api/types";

export type Repeat = "off" | "all" | "one";

export interface PlayerState {
  queue: Track[];
  /** order before shuffling, to restore it */
  original: Track[];
  index: number;
  playing: boolean;
  shuffle: boolean;
  repeat: Repeat;
  volume: number;
  muted: boolean;
  position: number; // seconds
  duration: number; // seconds
  /** where the queue came from, for the "playing from" line */
  context: { label: string; href: string } | null;
  /** increases when the audio element must seek (user action) */
  seekTo: { at: number; n: number } | null;
    nowPlayingOpen: boolean;
    /** the full-screen player shows the lyrics instead of the cover */
    lyricsOpen: boolean;

  play: (tracks: Track[], start?: number, context?: PlayerState["context"]) => void;
  toggle: () => void;
  setPlaying: (p: boolean) => void;
  next: (auto?: boolean) => void;
  prev: () => void;
  jump: (i: number) => void;
  seek: (sec: number) => void;
  setTime: (position: number, duration: number) => void;
  setVolume: (v: number) => void;
  toggleMute: () => void;
  toggleShuffle: () => void;
  cycleRepeat: () => void;
  playNext: (tracks: Track[]) => void;
  enqueue: (tracks: Track[]) => void;
  removeAt: (i: number) => void;
  updateTrack: (t: Partial<Track> & { id: string }) => void;
    setNowPlaying: (open: boolean) => void;
    setLyrics: (open: boolean) => void;
  }

function shuffled<T>(list: T[]): T[] {
  const a = [...list];
  for (let i = a.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [a[i], a[j]] = [a[j], a[i]];
  }
  return a;
}

const saved = (() => {
  try {
    return JSON.parse(localStorage.getItem("wh-player") ?? "{}") as Partial<PlayerState>;
  } catch {
    return {};
  }
})();

let seekN = 0;

export const usePlayer = create<PlayerState>((set, get) => ({
  queue: [],
  original: [],
  index: 0,
  playing: false,
  shuffle: saved.shuffle ?? false,
  repeat: saved.repeat ?? "off",
  volume: saved.volume ?? 0.9,
  muted: false,
  position: 0,
  duration: 0,
  context: null,
  seekTo: null,
    nowPlayingOpen: false,
    lyricsOpen: false,

  play: (tracks, start = 0, context = null) => {
    if (tracks.length === 0) return;
    const first = tracks[start];
    let queue = tracks;
    let index = start;
    if (get().shuffle) {
      queue = [first, ...shuffled(tracks.filter((_, i) => i !== start))];
      index = 0;
    }
    set({ queue, original: tracks, index, playing: true, position: 0, duration: first.durationMs / 1000, context });
  },
  toggle: () => get().queue.length > 0 && set({ playing: !get().playing }),
  setPlaying: (playing) => set({ playing }),
  next: (auto = false) => {
    const { queue, index, repeat } = get();
    if (queue.length === 0) return;
    if (auto && repeat === "one") {
      get().seek(0);
      return;
    }
    if (index + 1 < queue.length) set({ index: index + 1, position: 0, playing: true });
    else if (repeat === "all" || !auto) set({ index: 0, position: 0, playing: repeat === "all" || get().playing });
    else set({ playing: false, position: 0, index: 0 });
  },
  prev: () => {
    const { index, position } = get();
    if (position > 3 || index === 0) get().seek(0);
    else set({ index: index - 1, position: 0, playing: true });
  },
  jump: (i) => set({ index: i, position: 0, playing: true }),
  seek: (at) => set({ seekTo: { at, n: ++seekN }, position: at }),
  setTime: (position, duration) => set({ position, duration }),
  setVolume: (volume) => set({ volume, muted: false }),
  toggleMute: () => set({ muted: !get().muted }),
  toggleShuffle: () => {
    const { shuffle, queue, original, index } = get();
    const current = queue[index];
    if (!current) {
      set({ shuffle: !shuffle });
      return;
    }
    if (!shuffle) {
      const rest = shuffled(queue.filter((_, i) => i !== index));
      set({ shuffle: true, queue: [current, ...rest], index: 0 });
    } else {
      const base = original.length ? original : queue;
      const i = base.findIndex((t) => t.id === current.id);
      set({ shuffle: false, queue: base, index: Math.max(0, i) });
    }
  },
  cycleRepeat: () => set({ repeat: ({ off: "all", all: "one", one: "off" } as const)[get().repeat] }),
  playNext: (tracks) => {
    const { queue, index } = get();
    if (queue.length === 0) return get().play(tracks);
    const q = [...queue.slice(0, index + 1), ...tracks, ...queue.slice(index + 1)];
    set({ queue: q, original: [...get().original, ...tracks] });
  },
  enqueue: (tracks) => {
    if (get().queue.length === 0) return get().play(tracks);
    set({ queue: [...get().queue, ...tracks], original: [...get().original, ...tracks] });
  },
  removeAt: (i) => {
    const { queue, index } = get();
    if (i === index) return;
    set({ queue: queue.filter((_, j) => j !== i), index: i < index ? index - 1 : index });
  },
  updateTrack: (t) =>
    set({
      queue: get().queue.map((q) => (q.id === t.id ? { ...q, ...t } : q)),
      original: get().original.map((q) => (q.id === t.id ? { ...q, ...t } : q)),
    }),
    setNowPlaying: (nowPlayingOpen) => set({ nowPlayingOpen }),
    setLyrics: (lyricsOpen) => set({ lyricsOpen }),
}));

usePlayer.subscribe((s) => {
  localStorage.setItem("wh-player", JSON.stringify({ shuffle: s.shuffle, repeat: s.repeat, volume: s.volume }));
});

export const currentTrack = (s: PlayerState) => s.queue[s.index] as Track | undefined;
