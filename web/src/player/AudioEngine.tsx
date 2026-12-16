import { useEffect, useRef } from "react";
import { coverUrl, streamUrl } from "../api/client";
import { useOffline } from "../lib/offline";
import { flushPlays, PlaySession } from "../lib/plays";
import { watchAirPlay } from "./airplay";
import { playingFromAudio } from "./audioState";
import { attachLevels } from "./levels";
import { currentTrack, usePlayer } from "./store";
import { isOutput, useConnect } from "./sync";

/**
 * The one <audio> element of the app. Mounted once in the layout. It plays
 * only while this device plays the sound of the shared player (sync.ts);
 * otherwise this device only controls another one.
 */
export function AudioEngine() {
  const ref = useRef<HTMLAudioElement>(null);
  const output = useConnect(isOutput);
  const outputRef = useRef(output);
  outputRef.current = output;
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

    // AirPlay (Safari only): available devices and whether the sound plays on one
    useEffect(() => (ref.current ? watchAirPlay(ref.current) : undefined), []);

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
    if (!output) {
      // the sound plays on another device: stop loading here
      if (a.getAttribute("src")) {
        a.pause();
        a.removeAttribute("src");
        a.load();
      }
      return;
    }
    const src = streamUrl(track.id);
    if (!a.src.endsWith(src)) {
      switching.current = true;
      a.src = src;
      a.load();
    }
    if (usePlayer.getState().playing) a.play().catch(() => undefined);
  }, [track, output]);

  useEffect(() => {
    const a = ref.current;
    if (!a || !track || !output) return;
    if (playing && a.paused) a.play().catch(() => usePlayer.getState().setPlaying(false));
    if (!playing && !a.paused) a.pause();
  }, [playing, track, output]);

  useEffect(() => {
    if (ref.current) ref.current.volume = volume * volume; // perceived loudness
  }, [volume]);
  useEffect(() => {
    if (ref.current) ref.current.muted = muted;
  }, [muted]);
  useEffect(() => {
    if (ref.current && seekTo && outputRef.current) ref.current.currentTime = seekTo.at;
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
    const handlers: [MediaSessionAction, MediaSessionActionHandler | null][] = [
      ["play", () => p().setPlaying(true)],
      ["pause", () => p().setPlaying(false)],
      ["previoustrack", () => p().prev()],
      ["nexttrack", () => p().next()],
      ["seekto", (d) => d.seekTime !== undefined && p().seek(d.seekTime)],
      // no seekbackward/seekforward: with them iOS shows ±10 s buttons instead of previous/next song
      ["seekbackward", null],
      ["seekforward", null],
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
      x-webkit-airplay="allow"
      onTimeUpdate={(e) => {
                const a = e.currentTarget;
                // still the previous song (the new one is not loaded yet)
                if (!a.src.endsWith(streamUrl(currentTrack(usePlayer.getState())?.id ?? ""))) return;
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
        // the song goes on where it was (other device, reload)
        const a = e.currentTarget;
        const s = usePlayer.getState();
        if (s.position > 0.5 && Math.abs(a.currentTime - s.position) > 0.5 && s.position < a.duration - 1) a.currentTime = s.position;
      }}
      onPlay={(e) => {
        if (!outputRef.current) return;
        void attachLevels(e.currentTarget); // equalizer bars
        errors.current = 0;
        switching.current = false;
        if (playingFromAudio("play", e.currentTarget.paused, usePlayer.getState().playing)) usePlayer.getState().setPlaying(true);
      }}
      onPause={(e) => {
        if (
          outputRef.current &&
          !switching.current &&
          !e.currentTarget.ended &&
          playingFromAudio("pause", e.currentTarget.paused, usePlayer.getState().playing) === false
        )
          usePlayer.getState().setPlaying(false);
      }}
            onEnded={(e) => {
              session.current?.finish(true);
              session.current = null; // repeat one: the next round is a new play
              usePlayer.getState().next(true);
              // start the next song within this event, not a moment later in the effect: an
              // iPhone app in the background may be put to sleep in between and then waits
              // until it is opened again
              const s = usePlayer.getState();
              const t = currentTrack(s);
              const a = e.currentTarget;
              if (!outputRef.current || !s.playing || !t) return;
              const src = streamUrl(t.id);
              if (!a.src.endsWith(src)) {
                switching.current = true;
                a.src = src;
                a.load();
              }
              a.play().catch(() => undefined);
            }}
      onError={() => {
        if (!outputRef.current || !ref.current?.getAttribute("src")) return;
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
