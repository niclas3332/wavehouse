import { create } from "zustand";
import { createStore, del, entries, set as idbSet, clear } from "idb-keyval";
import { api, coverUrl, streamUrl } from "../api/client";
import { queryClient } from "./queryClient";
import type { Track } from "../api/types";

/** Cache Storage name for offline audio and covers. The service worker reads it. */
export const AUDIO_CACHE = "wh-audio";

const store = createStore("wavehouse", "offline-tracks");

interface OfflineState {
  tracks: Record<string, Track>;
  busy: Record<string, true>;
  loaded: boolean;
  load: () => Promise<void>;
  save: (tracks: Track[], onError?: (t: Track) => void) => Promise<number>;
  remove: (ids: string[]) => Promise<void>;
  removeAll: () => Promise<void>;
}

export const useOffline = create<OfflineState>((set, get) => ({
  tracks: {},
  busy: {},
  loaded: false,
  load: async () => {
    const all = await entries<string, Track>(store);
    set({ tracks: Object.fromEntries(all), loaded: true });
  },
  save: async (tracks, onError) => {
    keepPagesForOffline();
    const todo = tracks.filter((t) => !get().tracks[t.id] && !get().busy[t.id]);
    if (todo.length === 0) return 0;
    void navigator.storage?.persist?.();
    set({ busy: { ...get().busy, ...Object.fromEntries(todo.map((t) => [t.id, true as const])) } });
    const cache = await caches.open(AUDIO_CACHE);
    let saved = 0;
    // three at a time: fast, but does not block streaming
    const queue = [...todo];
    const worker = async () => {
      for (let t = queue.shift(); t; t = queue.shift()) {
        try {
          await cache.add(streamUrl(t.id));
          if (t.hasCover) await cache.add(coverUrl(t.id)).catch(() => undefined);
          await idbSet(t.id, t, store);
          saved++;
          set({ tracks: { ...get().tracks, [t.id]: t } });
        } catch {
          onError?.(t);
        } finally {
          const busy = { ...get().busy };
          delete busy[t.id];
          set({ busy });
        }
      }
    };
    await Promise.all([worker(), worker(), worker()]);
    return saved;
  },
  remove: async (ids) => {
    const cache = await caches.open(AUDIO_CACHE);
    const tracks = { ...get().tracks };
    for (const id of ids) {
      await cache.delete(streamUrl(id));
      await cache.delete(coverUrl(id));
      await del(id, store);
      delete tracks[id];
    }
    set({ tracks });
  },
  removeAll: async () => {
    await caches.delete(AUDIO_CACHE);
    await clear(store);
    set({ tracks: {} });
  },
}));

/**
 * Loads the main pages' data now (same keys as the pages), so they work offline even when they were
 * never opened online. The query client keeps them in IndexedDB.
 */
function keepPagesForOffline() {
  if (!navigator.onLine) return;
  const pages: [unknown[], () => Promise<unknown>][] = [
    [["playlists"], api.playlists],
    [["tracks", "liked", "custom"], () => api.tracks({ liked: true, sort: "custom" })],
    [["tracks", { search: "", sort: "recent" }], () => api.tracks({ search: "", sort: "recent" })],
    [["tracks", "recent"], () => api.tracks({ sort: "recent", limit: 30 })],
    [["albums"], api.albums],
    [["artists"], api.artists],
    [["stats"], api.stats],
  ];
  for (const [queryKey, queryFn] of pages) void queryClient.prefetchQuery({ queryKey, queryFn });
}

/** Space used and available for this site (estimate). */
export async function storageEstimate(): Promise<{ usage: number; quota: number } | null> {
  const e = await navigator.storage?.estimate?.();
  return e ? { usage: e.usage ?? 0, quota: e.quota ?? 0 } : null;
}
