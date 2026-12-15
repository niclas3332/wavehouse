import { QueryClient } from "@tanstack/react-query";
import { createAsyncStoragePersister } from "@tanstack/query-async-storage-persister";
import { createStore, del, get, set } from "idb-keyval";
import { ApiError } from "../api/client";

/** How long data shown once stays available offline. Must stay below 24.8 days: gcTime runs in a
 * setTimeout, and larger values overflow and fire at once (the restored data was dropped at start). */
const KEEP = 14 * 24 * 3600 * 1000;

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // run even when the browser reports offline: a missing answer becomes an error
      // ("not available offline"); the default "online" pauses queries, so pages stayed on the spinner
      networkMode: "always",
      staleTime: 30_000,
      // keep data for the persister (it drops queries the client has already dropped)
      gcTime: KEEP,
      // no retries while offline: show the offline state at once
      retry: (n, err) => navigator.onLine && !(err instanceof ApiError && err.status >= 400 && err.status < 500) && n < 2,
      refetchOnWindowFocus: false,
    },
    mutations: { networkMode: "always" },
  },
});

const idb = createStore("wavehouse-cache", "queries");

/** Stores the data the app has shown in IndexedDB; the app shows it again at start, also offline. */
export const persister = createAsyncStoragePersister({
  storage: { getItem: (k: string) => get<string>(k, idb), setItem: (k: string, v: string) => set(k, v, idb), removeItem: (k: string) => del(k, idb) },
});

/** Library data only: no admin data, job lists or searches. */
const KEPT = new Set(["me", "playlists", "playlist", "tracks", "albums", "artists", "stats", "myStats", "lyrics"]);

export const persistOptions = {
  persister,
  maxAge: KEEP,
  // change when the shape of stored API data changes
  buster: "1",
  dehydrateOptions: {
    // no empty answers: a stored "not logged in" (me = null) would skip the check at the next start
    shouldDehydrateQuery: (q: { queryKey: readonly unknown[]; state: { status: string; data?: unknown } }) =>
      q.state.status === "success" && q.state.data != null && KEPT.has(String(q.queryKey[0])),
  },
};
