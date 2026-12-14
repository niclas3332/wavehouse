import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { Downloads } from "../api/types";

const topics: Record<string, string[][]> = {
  library: [["tracks"], ["artists"], ["albums"], ["stats"], ["playlist"], ["home"], ["mediaStates"]],
    downloads: [["downloads"], ["stats"], ["playlist"], ["playlists"], ["mediaStates"], ["adminJobs"]],
    jobs: [["adminJobs"]],
  review: [["review"], ["stats"]],
  playlists: [["playlists"], ["playlist"]],
  uploads: [["uploads"]],
    pauses: [["pauses"]],
    lyrics: [["lyrics"]],
};

/** Live updates from the server (Server-Sent Events). */
export function useServerEvents(enabled: boolean) {
  const qc = useQueryClient();
  useEffect(() => {
    if (!enabled) return;
    const pending = new Set<string>();
    let timer: ReturnType<typeof setTimeout> | undefined;
    // many events arrive in bursts (a playlist sync): reload at most every 700 ms
    const flush = () => {
      timer = undefined;
      for (const key of pending) void qc.invalidateQueries({ queryKey: [key] });
      pending.clear();
    };
    const es = new EventSource("/api/v1/events");
    es.onmessage = (msg) => {
      const e = JSON.parse(msg.data) as { topic: string; data?: { ref: string; percent: number } };
      if (e.topic === "progress" && e.data) {
        const { ref, percent } = e.data;
        qc.setQueryData<Downloads>(["downloads"], (d) => {
          if (!d) return d;
          const progress = { ...d.progress };
          if (percent < 0) delete progress[ref];
          else progress[ref] = percent;
          return { ...d, progress };
        });
        return;
      }
      for (const k of topics[e.topic] ?? []) pending.add(k[0]);
      timer ??= setTimeout(flush, 700);
    };
    return () => {
      es.close();
      if (timer) clearTimeout(timer);
    };
  }, [enabled, qc]);
}
