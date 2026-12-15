import { useEffect, useRef } from "react";
import { coverUrl, streamUrl } from "../api/client";
import { useOffline } from "../lib/offline";
import { flushPlays, PlaySession } from "../lib/plays";
import { currentTrack, usePlayer } from "./store";

/** The one <audio> element of the app. Mounted once in the layout. */
export function AudioEngine() {
  const ref = useRef<HTMLAudioElement>(null);
  const track = usePlayer(currentTrack);
  const playing = usePlayer((s) => s.playing);
  const volume = usePlayer((s) => s.volume);
  const muted = usePlayer((s) => s.muted);
  const seekTo = usePlayer((s) => s.seekTo);
    const errors = useRef(0);
    const switching = useRef(false);
    const session = useRef<PlaySession | null>(null);

    // plays kept while offline: send them now and when the connection returns
    useEffect(() => {
      void flushPlays();
      const save = () => session.current?.save();
      const onHide = () => document.visibilityState === "hidden" && save();
      const onOnline = () => void flushPlays();
      window.addEventListener("online", onOnline);
      window.addEventListener("pagehide", save);
      document.addEventListener("visibilitychange", onHide);
      return () => {
        window.removeEventListener("online", onOnline);
        window.removeEventListener("pagehide", save);
        document.removeEventListener("visibilitychange", onHide);
      };
    }, []);

    // another song: the listening of the previous one ends
    useEffect(() => {
      if (session.current && session.current.trackId !== track?.id) {
        session.current.finish(false);
        session.current = null;
      }
    }, [track]);

  // new track
  useEffect(() => {
    const a = ref.current;
    if (!a || !track) return;
    const src = streamUrl(track.id);
    if (!a.src.endsWith(src)) {
      switching.current = true;
      a.src = src;
      a.load();
    }
    if (usePlayer.getState().playing) a.play().catch(() => undefined);
  }, [track]);

  useEffect(() => {
    const a = ref.current;
    if (!a || !track) return;
    if (playing && a.paused) a.play().catch(() => usePlayer.getState().setPlaying(false));
    if (!playing && !a.paused) a.pause();
  }, [playing, track]);

  useEffect(() => {
    if (ref.current) ref.current.volume = volume * volume; // perceived loudness
  }, [volume]);
  useEffect(() => {
    if (ref.current) ref.current.muted = muted;
  }, [muted]);
  useEffect(() => {
    if (ref.current && seekTo) ref.current.currentTime = seekTo.at;
  }, [seekTo]);

  // Media Session: lock screen, headphones, hardware keys
  useEffect(() => {
    const ms = navigator.mediaSession;
    if (!ms || !track) return;
    ms.metadata = new MediaMetadata({
      title: track.title,
      artist: track.artist,
      album: track.album,
      artwork: track.hasCover ? [{ src: coverUrl(track.id), sizes: "600x600", type: "image/jpeg" }] : [],
    });
    const p = usePlayer.getState;
    const handlers: [MediaSessionAction, MediaSessionActionHandler][] = [
      ["play", () => p().setPlaying(true)],
      ["pause", () => p().setPlaying(false)],
      ["previoustrack", () => p().prev()],
      ["nexttrack", () => p().next()],
      ["seekto", (d) => d.seekTime !== undefined && p().seek(d.seekTime)],
      ["seekbackward", (d) => p().seek(Math.max(0, p().position - (d.seekOffset ?? 10)))],
      ["seekforward", (d) => p().seek(p().position + (d.seekOffset ?? 10))],
    ];
    for (const [action, h] of handlers) {
      try {
        ms.setActionHandler(action, h);
      } catch {
        /* not supported */
      }
    }
  }, [track]);

  useEffect(() => {
    if (navigator.mediaSession) navigator.mediaSession.playbackState = playing ? "playing" : "paused";
  }, [playing]);

  return (
    <audio
      ref={ref}
      preload="auto"
      onTimeUpdate={(e) => {
                const a = e.currentTarget;
                usePlayer.getState().setTime(a.currentTime, Number.isFinite(a.duration) ? a.duration : 0);
                const t = currentTrack(usePlayer.getState());
                if (t && !session.current) session.current = new PlaySession(t.id, usePlayer.getState().context?.href ?? "");
                session.current?.tick(a.currentTime, !a.paused);
        if (navigator.mediaSession?.setPositionState && Number.isFinite(a.duration) && a.duration > 0) {
          try {
            navigator.mediaSession.setPositionState({
              duration: a.duration,
              position: Math.min(a.currentTime, a.duration),
              playbackRate: a.playbackRate,
            });
          } catch {
            /* ignore */
          }
        }
      }}
            onLoadedMetadata={(e) => {
              // a restored player: go on where it was
                      const s = usePlayer.getState();
                      if (s.restoreAt && s.restoreAt.trackId === currentTrack(s)?.id) e.currentTarget.currentTime = s.restoreAt.at;
                      if (s.restoreAt) usePlayer.setState({ restoreAt: null });
            }}
            onPlay={() => {
        errors.current = 0;
        switching.current = false;
        if (!usePlayer.getState().playing) usePlayer.getState().setPlaying(true);
      }}
      onPause={(e) => {
        if (!switching.current && !e.currentTarget.ended && usePlayer.getState().playing) usePlayer.getState().setPlaying(false);
      }}
            onEnded={() => {
              session.current?.finish(true);
              session.current = null; // repeat one: the next round is a new play
              usePlayer.getState().next(true);
            }}
      onError={() => {
        // offline and not downloaded, or file missing: try the next song (max. 5 times in a row)
        const s = usePlayer.getState();
        const t = currentTrack(s);
        if (!t || errors.current >= 5) {
          s.setPlaying(false);
          return;
        }
        errors.current++;
        if (!navigator.onLine && !useOffline.getState().tracks[t.id]) s.next();
        else if (s.queue.length > 1) s.next();
        else s.setPlaying(false);
      }}
    />
  );
}
