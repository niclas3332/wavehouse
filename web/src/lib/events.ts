import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { CastEvent, Device, Downloads, PlayerEvent, SpeakerVolumes } from "../api/types";
import { deviceQuery, onCastEvent, onDevicesEvent, onPlayerEvent, onStreamOpen, useConnect } from "../player/sync";

const topics: Record<string, string[][]> = {
  library: [["tracks"], ["artists"], ["albums"], ["stats"], ["playlist"], ["home"], ["mediaStates"]],
    downloads: [["downloads"], ["stats"], ["playlist"], ["playlists"], ["mediaStates"], ["adminJobs"]],
    jobs: [["adminJobs"]],
  review: [["review"], ["stats"]],
  playlists: [["playlists"], ["playlist"], ["likeSources"]],
  uploads: [["uploads"]],
    pauses: [["pauses"]],
    lyrics: [["lyrics"]],
};

/** Live updates from the server (Server-Sent Events). */
export function useServerEvents(enabled: boolean) {
  const qc = useQueryClient();
  // an independent device is not listed as a device of the shared player
  const solo = useConnect((c) => c.solo);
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
    const query = deviceQuery(solo);
    let es: EventSource;
        let retry: ReturnType<typeof setTimeout> | undefined;
        let lastSign = Date.now();
        const connect = () => {
          lastSign = Date.now();
          es = new EventSource("/api/v1/events" + (query ? "?" + query : ""));
          es.onopen = () => {
            lastSign = Date.now();
            onStreamOpen();
          };
          es.addEventListener("ping", () => (lastSign = Date.now()));
      // an error answer (server restarts behind a proxy) ends the stream for good: connect again
      es.onerror = () => {
        if (es.readyState === EventSource.CLOSED) retry = setTimeout(connect, 5000);
      };
            es.onmessage = (msg) => {
              lastSign = Date.now();
              const e = JSON.parse(msg.data) as { topic: string; data?: { ref: string; percent: number } };
        if (e.topic === "player") return onPlayerEvent(e.data as unknown as PlayerEvent);
        if (e.topic === "devices") return onDevicesEvent(e.data as unknown as Device[]);
        if (e.topic === "cast") return onCastEvent(e.data as unknown as CastEvent);
        if (e.topic === "volumes") return void qc.setQueryData(["speakerVolumes"], e.data as unknown as SpeakerVolumes);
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
    };
        connect();
        // the server pings every 25 s: a stream without a sign for 60 s is dead (proxy, mobile network)
        const watchdog = setInterval(() => {
          if (es.readyState === EventSource.OPEN && Date.now() - lastSign > 60_000) {
            es.close();
            clearTimeout(retry);
            connect();
          }
        }, 10_000);
        return () => {
          es.close();
          clearInterval(watchdog);
          clearTimeout(retry);
      if (timer) clearTimeout(timer);
    };
  }, [enabled, qc, solo]);
}
