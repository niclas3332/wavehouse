import clsx from "clsx";
import {
  ChevronDown,
  ChevronUp,
  Download,
    ListMusic,
    MicVocal,
    Pause,
  Play,
  Repeat,
  Repeat1,
  Share2,
  Shuffle,
  SkipBack,
  SkipForward,
  Volume1,
  Volume2,
  VolumeX,
  X,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { Origin } from "../components/catalog";
import { LikeButton } from "../components/TrackList";
import { Cover } from "../components/ui";
import { duration, quality, bpmText } from "../lib/format";
import { LyricsView } from "./Lyrics";
import type { Track } from "../api/types";
import { haptic } from "../lib/haptics";
import { downloadTrack, shareTrack } from "../lib/share";
import { AirPlayButton, DeviceMenu, RemoteLine } from "./Devices";
import { SwipeCover } from "./SwipeCover";
import { currentTrack, usePlayer } from "./store";
import { remoteDevice, setRemoteVolume, useConnect } from "./sync";

function Seek({ quiet, className }: { quiet?: boolean; className?: string }) {
  const { t } = useTranslation();
  const position = usePlayer((s) => s.position);
  const dur = usePlayer((s) => s.duration);
  const [drag, setDrag] = useState<number | null>(null);
  const value = drag ?? position;
  const pct = dur > 0 ? (value / dur) * 100 : 0;
  return (
    <input
      type="range"
      aria-label={t("player.seek")}
      min={0}
      max={dur || 1}
      step={0.5}
      value={value}
      className={clsx("seek", quiet && "quiet", className)}
      style={{ ["--p" as string]: `${pct}%` }}
      onChange={(e) => setDrag(Number(e.target.value))}
      onPointerUp={() => {
        if (drag !== null) usePlayer.getState().seek(drag);
        setDrag(null);
      }}
      onKeyUp={() => {
        if (drag !== null) usePlayer.getState().seek(drag);
        setDrag(null);
      }}
    />
  );
}

function Times({ className }: { className?: string }) {
  const position = usePlayer((s) => s.position);
  const dur = usePlayer((s) => s.duration);
  return (
    <div className={clsx("flex justify-between text-xs text-muted tabular-nums", className)}>
      <span>{duration(position * 1000)}</span>
      <span>{duration(dur * 1000)}</span>
    </div>
  );
}

function SeekRow() {
  const position = usePlayer((s) => s.position);
  const dur = usePlayer((s) => s.duration);
  return (
    <div className="flex w-full max-w-xl items-center gap-3 text-xs text-muted tabular-nums">
      <span className="w-10 text-right">{duration(position * 1000)}</span>
      <Seek />
      <span className="w-10">{duration(dur * 1000)}</span>
    </div>
  );
}

function Controls({ big }: { big?: boolean }) {
  const { t } = useTranslation();
  const playing = usePlayer((s) => s.playing);
  const shuffle = usePlayer((s) => s.shuffle);
  const repeat = usePlayer((s) => s.repeat);
  const p = usePlayer.getState;
  const RepeatIcon = repeat === "one" ? Repeat1 : Repeat;
  return (
    <div className={clsx("flex items-center", big ? "justify-between" : "gap-2")}>
      <button
        className={clsx("icon-btn", shuffle && "text-accent hover:text-accent")}
        aria-pressed={shuffle}
        aria-label={t("player.shuffle")}
        onClick={() => {
          haptic();
          p().toggleShuffle();
        }}
      >
        <Shuffle className="size-4" />
      </button>
      <button className="icon-btn text-ink" aria-label={t("player.previous")} onClick={() => {
          haptic();
          p().prev();
        }}>
        <SkipBack className={clsx(big ? "size-7" : "size-5", "fill-current")} />
      </button>
      <button
        className={clsx(
          "flex items-center justify-center rounded-full bg-accent text-night transition-transform hover:scale-105 active:scale-95",
          big ? "size-16" : "size-10",
        )}
        aria-label={playing ? t("player.pause") : t("player.play")}
        onClick={() => {
          haptic();
          p().toggle();
        }}
      >
        {playing ? (
          <Pause className={clsx(big ? "size-7" : "size-5", "fill-current")} />
        ) : (
          <Play className={clsx(big ? "size-7" : "size-5", "translate-x-px fill-current")} />
        )}
      </button>
      <button className="icon-btn text-ink" aria-label={t("player.next")} onClick={() => {
          haptic();
          p().next();
        }}>
        <SkipForward className={clsx(big ? "size-7" : "size-5", "fill-current")} />
      </button>
      <button
        className={clsx("icon-btn", repeat !== "off" && "text-accent hover:text-accent")}
        aria-label={t(`player.repeat.${repeat}`)}
        onClick={() => {
          haptic();
          p().cycleRepeat();
        }}
      >
        <RepeatIcon className="size-4" />
      </button>
    </div>
  );
}

/** Volume of the device that plays the sound (this one or another). */
function Volume() {
  const { t } = useTranslation();
  const localVolume = usePlayer((s) => s.volume);
  const localMuted = usePlayer((s) => s.muted);
  const remote = useConnect((c) => !!remoteDevice(c));
  const remoteVolume = useConnect((c) => c.volume);
  const lastRemote = useRef(0.7); // the other device's volume before muting it
  const volume = remote ? remoteVolume : localVolume;
  const muted = remote ? false : localMuted;
  const Icon = muted || volume === 0 ? VolumeX : volume < 0.5 ? Volume1 : Volume2;
  const v = muted ? 0 : volume;
  const setVolume = (x: number) => (remote ? setRemoteVolume(x) : usePlayer.getState().setVolume(x));
  const toggleMute = () => {
    if (!remote) return usePlayer.getState().toggleMute();
    if (remoteVolume > 0) lastRemote.current = remoteVolume;
    setRemoteVolume(remoteVolume > 0 ? 0 : lastRemote.current);
  };
  return (
    <div className="flex items-center gap-1">
      <button className="icon-btn" aria-label={muted || v === 0 ? t("player.unmute") : t("player.mute")} onClick={toggleMute}>
        <Icon className="size-4" />
      </button>
      <input
        type="range"
        aria-label={t("player.volume")}
        min={0}
        max={1}
        step={0.01}
        value={v}
        className="seek quiet w-24"
        style={{ ["--p" as string]: `${v * 100}%` }}
                onChange={(e) => setVolume(Number(e.target.value))}
      />
    </div>
  );
}

/** Bottom bar: full on desktop, mini player on mobile. */
export function PlayerBar() {
  const { t } = useTranslation();
  const track = usePlayer(currentTrack);
  const playing = usePlayer((s) => s.playing);
    const open = usePlayer((s) => s.setNowPlaying);
    const remote = useConnect((c) => !!remoteDevice(c));
    const [queueOpen, setQueueOpen] = useState(false);
  if (!track) return null;
  return (
    <>
      {/* desktop */}
      <div className="glass mx-2 mb-2 hidden h-22 shrink-0 items-center gap-4 rounded-2xl px-4 md:flex">
        <div className="flex w-[30%] min-w-0 items-center gap-3">
          <button onClick={() => open(true)} aria-label={t("player.open")} className="shrink-0">
            <Cover trackId={track.hasCover ? track.id : null} className="size-14 rounded-md" />
          </button>
          <div className="min-w-0">
            <div className="truncate font-semibold">{track.title}</div>
            <div className="truncate text-sm text-muted">
                            {track.artist ? (
                              <Link to={`/artist?name=${encodeURIComponent(track.artist)}`} className="hover:text-ink hover:underline">
                                {track.artist}
                              </Link>
                            ) : (
                              "—"
                            )}
                          </div>
                          <RemoteLine className="mt-0.5" />
                        </div>
          <LikeButton track={track} big />
        </div>
        <div className="flex flex-1 flex-col items-center">
          <Controls />
          <SeekRow />
        </div>
                                <div className="flex w-[30%] items-center justify-end gap-1">
                                  <AirPlayButton />
                                  <DeviceMenu />
                                  <button
                    className="icon-btn"
                    aria-label={t("lyrics.title")}
                    title={t("lyrics.title")}
                    onClick={() => {
                      usePlayer.getState().setLyrics(true);
                      open(true);
                    }}
                  >
                    <MicVocal className="size-4" />
                  </button>
                  <button
            className={clsx("icon-btn", queueOpen && "text-accent hover:text-accent")}
            aria-label={t("queue.title")}
            aria-pressed={queueOpen}
            onClick={() => setQueueOpen(!queueOpen)}
          >
            <ListMusic className="size-4" />
          </button>
          <Volume />
        </div>
      </div>
      {queueOpen && <QueuePanel onClose={() => setQueueOpen(false)} />}

      {/* mobile mini player */}
      <div className="glass relative mx-2 mb-0.5 overflow-hidden rounded-2xl md:hidden">
        <div className="flex items-center gap-3 p-2">
          <button className="flex min-w-0 flex-1 items-center gap-3 text-left" onClick={() => open(true)}>
            <Cover trackId={track.hasCover ? track.id : null} className="size-10 rounded-md" />
            <span className="min-w-0">
              <span className="block truncate text-sm font-semibold">{track.title}</span>
                            {remote ? <RemoteLine /> : <span className="block truncate text-xs text-muted">{track.artist}</span>}
                          </span>
                        </button>
                        <DeviceMenu />
                        <button
                          className="icon-btn text-ink"
            aria-label={playing ? t("player.pause") : t("player.play")}
            onClick={() => {
              haptic();
              usePlayer.getState().toggle();
            }}
          >
            {playing ? <Pause className="size-6 fill-current" /> : <Play className="size-6 fill-current" />}
          </button>
        </div>
        <MiniProgress />
      </div>
    </>
  );
}

function MiniProgress() {
  const position = usePlayer((s) => s.position);
  const dur = usePlayer((s) => s.duration);
  return (
    <div className="absolute inset-x-2 bottom-0 h-0.5 rounded bg-line">
      <div className="h-full rounded bg-accent" style={{ width: `${dur ? (position / dur) * 100 : 0}%` }} />
    </div>
  );
}

function QueueList({ onPick }: { onPick?: () => void }) {
  const { t } = useTranslation();
  const queue = usePlayer((s) => s.queue);
  const index = usePlayer((s) => s.index);
  const upcoming = queue.slice(index + 1, index + 101);
  return (
    <ol className="space-y-0.5">
      {upcoming.length === 0 && <li className="px-2 py-4 text-sm text-muted">{t("queue.empty")}</li>}
      {upcoming.map((tr, i) => (
        <li key={`${tr.id}-${i}`} className="group flex items-center gap-3 rounded-lg px-2 py-1.5 hover:bg-raised">
          <button
            className="flex min-w-0 flex-1 items-center gap-3 text-left"
            onClick={() => {
              usePlayer.getState().jump(index + 1 + i);
              onPick?.();
            }}
          >
            <Cover trackId={tr.hasCover ? tr.id : null} className="size-9 rounded" />
            <span className="min-w-0">
              <span className="block truncate text-sm font-medium">{tr.title}</span>
              <span className="block truncate text-xs text-muted">{tr.artist}</span>
            </span>
          </button>
          <button
            className="icon-btn size-7 opacity-0 group-hover:opacity-100 focus:opacity-100"
            aria-label={t("queue.remove")}
            onClick={() => usePlayer.getState().removeAt(index + 1 + i)}
          >
            <X className="size-4" />
          </button>
        </li>
      ))}
    </ol>
  );
}

function QueuePanel({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  return (
    <aside className="glass-strong fixed right-3 bottom-28 z-40 hidden max-h-[70dvh] w-96 flex-col rounded-2xl md:flex">
      <div className="flex items-center justify-between px-4 pt-4 pb-2">
        <h2 className="text-lg font-bold">{t("queue.upNext")}</h2>
        <button className="icon-btn" aria-label={t("common.close")} onClick={onClose}>
          <X className="size-4" />
        </button>
      </div>
      <div className="overflow-y-auto px-2 pb-3 scroll-thin">
        <QueueList />
      </div>
    </aside>
  );
}

function PlayButton() {
  const { t } = useTranslation();
  const playing = usePlayer((s) => s.playing);
  return (
    <button
      className="flex size-12 shrink-0 items-center justify-center rounded-full bg-accent text-night"
      aria-label={playing ? t("player.pause") : t("player.play")}
      onClick={() => {
        haptic();
        usePlayer.getState().toggle();
      }}
    >
      {playing ? <Pause className="size-5 fill-current" /> : <Play className="size-5 translate-x-px fill-current" />}
    </button>
  );
}

/** Title, linked artist and album, source and quality; compact: for the desktop bar. */
function TrackInfo({ track, onNavigate, compact }: { track: Track; onNavigate: () => void; compact?: boolean }) {
  return (
    <div className={clsx("flex min-w-0 flex-1 items-start gap-3", !compact && "justify-between")}>
      <div className="min-w-0">
        <h2
          className={clsx(
            "font-display font-extrabold [overflow-wrap:anywhere]",
            compact
              ? "truncate text-2xl leading-tight tracking-[-0.02em]"
              : "line-clamp-2 text-[clamp(1.75rem,7vw,2.5rem)] leading-[1.05] tracking-[-0.03em]",
          )}
          title={track.title}
        >
          {track.title}
        </h2>
        {track.artist && (
          <Link
            to={`/artist?name=${encodeURIComponent(track.artist)}`}
            onClick={onNavigate}
            className={clsx("block truncate text-muted hover:text-ink hover:underline", compact ? "text-base" : "mt-1 text-lg")}
          >
            {track.artist}
          </Link>
        )}
        {track.album && (
          <Link
            to={`/album?name=${encodeURIComponent(track.album)}&artist=${encodeURIComponent(track.artist)}`}
            onClick={onNavigate}
            className="block truncate text-sm text-faint hover:text-ink hover:underline"
          >
            {track.album}
          </Link>
        )}
        <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-faint">
          <Origin track={track} />
          {quality(track) && <span>{quality(track)}</span>}
          {track.genre && <span>{track.genre}</span>}
          {bpmText(track) && <span>{bpmText(track)}</span>}
        </div>
      </div>
      <LikeButton track={track} big />
    </div>
  );
}

/** Full-screen player: the one loud moment of the app. */
export function NowPlaying() {
  const { t } = useTranslation();
  const track = usePlayer(currentTrack);
  const open = usePlayer((s) => s.nowPlayingOpen);
  const setOpen = usePlayer((s) => s.setNowPlaying);
  const context = usePlayer((s) => s.context);
    const [showQueue, setShowQueue] = useState(false);
    const showLyrics = usePlayer((s) => s.lyricsOpen);
    const setLyrics = usePlayer((s) => s.setLyrics);
  const [controlsOpen, setControlsOpen] = useState(false);
  const dialogRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
      if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, setOpen]);
  if (!open || !track) return null;
    // the scroll areas span the full width (scrollbar at the screen edge); inner sets the content width
    const panelFor = (inner: string) =>
      showQueue ? (
        <div className="h-full overflow-y-auto scroll-thin">
          <div className={inner}>
            <h2 className="mb-2 text-lg font-bold">{t("queue.upNext")}</h2>
            <QueueList onPick={() => setShowQueue(false)} />
          </div>
        </div>
      ) : showLyrics ? (
        <LyricsView key={track.id} trackId={track.id} inner={inner} />
      ) : null;
    const panel = showQueue || showLyrics;
  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t("player.nowPlaying")}
      ref={dialogRef}
      className="fixed inset-0 z-50 flex flex-col overflow-hidden bg-night"
    >
      {/* blurred cover as light, not as decoration */}
      {track.hasCover && (
        <img
          src={`/api/v1/tracks/${track.id}/cover`}
          alt=""
          aria-hidden
          className="pointer-events-none absolute inset-0 size-full scale-125 object-cover opacity-25 blur-3xl"
        />
      )}
      <div className="relative flex items-center justify-between px-4 pt-[calc(env(safe-area-inset-top)+1rem)]">
        <button className="icon-btn text-ink" aria-label={t("common.close")} onClick={() => setOpen(false)}>
          <ChevronDown className="size-6" />
        </button>
        <div className="min-w-0 text-center text-xs text-muted">
          {context ? (
            <Link to={context.href} onClick={() => setOpen(false)} className="font-semibold text-ink hover:underline">
              {context.label}
            </Link>
          ) : (
            t("player.nowPlaying")
          )}
        </div>
                <div className="flex gap-1">
                  <button className="icon-btn" aria-label={t("track.share")} title={t("track.share")} onClick={() => void shareTrack(track, t)}>
                    <Share2 className="size-5" />
                  </button>
                  <button className="icon-btn" aria-label={t("track.download")} title={t("track.download")} onClick={() => downloadTrack(track)}>
                    <Download className="size-5" />
                  </button>
                  <button
                    className={clsx("icon-btn", showLyrics && !showQueue && "text-accent")}
                    aria-label={t("lyrics.title")}
                    aria-pressed={showLyrics && !showQueue}
                    onClick={() => {
                      setLyrics(!showLyrics || showQueue);
                      setShowQueue(false);
                    }}
                  >
                    <MicVocal className="size-5" />
                  </button>
                  <button
                    className={clsx("icon-btn", showQueue && "text-accent")}
                    aria-label={t("queue.title")}
                    aria-pressed={showQueue}
                    onClick={() => setShowQueue(!showQueue)}
                  >
                    <ListMusic className="size-5" />
                  </button>
                </div>
              </div>

      {/* phone: one column; with lyrics or queue the controls fold into one line */}
      <div className="relative flex min-h-0 flex-1 flex-col justify-center gap-6 px-6 pt-4 pb-[max(1.5rem,env(safe-area-inset-bottom))] md:hidden">
        {panel ? (
                    <div className="-mx-6 min-h-0 flex-1">{panelFor("px-6")}</div>
        ) : (
          <SwipeCover
            track={track}
            dialog={dialogRef}
            onClose={() => setOpen(false)}
            className="mx-auto aspect-square w-full max-w-[46dvh] rounded-2xl shadow-2xl shadow-black/50"
          />
        )}
        {panel && !controlsOpen ? (
          <div className="shrink-0">
            <div className="flex items-center gap-3">
              <div className="min-w-0 flex-1">
                <div className="truncate font-semibold">{track.title}</div>
                <div className="truncate text-sm text-muted">{track.artist}</div>
              </div>
              <PlayButton />
              <button className="icon-btn" aria-label={t("player.showControls")} onClick={() => setControlsOpen(true)}>
                <ChevronUp className="size-5" />
              </button>
            </div>
            <Seek quiet className="mt-2" />
          </div>
        ) : (
          <div className="shrink-0">
            {panel && (
              <div className="-mt-2 mb-1 flex justify-center">
                <button className="icon-btn" aria-label={t("player.hideControls")} onClick={() => setControlsOpen(false)}>
                  <ChevronDown className="size-5" />
                </button>
              </div>
            )}
            <TrackInfo track={track} onNavigate={() => setOpen(false)} />
            <div className="mt-5">
              <Seek />
              <Times className="-mt-0.5" />
            </div>
                        <div className="mt-3">
                          <Controls big />
                        </div>
                        <div className="mt-2 flex items-center justify-between gap-3">
                          <RemoteLine className="text-sm" />
                          <span className="ml-auto">
                            <DeviceMenu big />
                          </span>
                        </div>
          </div>
        )}
      </div>

      {/* desktop: the cover as large as the height allows; lyrics or queue take its place over the full width */}
            <div className="relative hidden min-h-0 flex-1 pt-4 pb-3 md:flex">
              {panel ? (
                <div className="min-h-0 w-full">{panelFor("mx-auto w-full max-w-5xl px-10")}</div>
              ) : (
                <div className="flex min-h-0 flex-1 items-center justify-center px-10">
            <Cover
              trackId={track.hasCover ? track.id : null}
              className="aspect-square max-h-full w-full max-w-[min(100%,calc(100dvh-12rem))] rounded-2xl shadow-2xl shadow-black/50"
            />
          </div>
        )}
      </div>
      <div className="relative hidden grid-cols-[minmax(0,1.3fr)_minmax(0,2fr)_minmax(0,1fr)] items-center gap-6 px-10 pb-4 md:grid xl:grid-cols-[minmax(0,1fr)_minmax(0,40rem)_minmax(0,1fr)] xl:gap-8">
        <div className="flex min-w-0 items-center gap-3">
          <TrackInfo track={track} onNavigate={() => setOpen(false)} compact />
        </div>
        <div className="flex flex-col items-center gap-1">
          <Controls />
          <SeekRow />
        </div>
                <div className="flex flex-col items-end gap-1">
                  <div className="flex items-center gap-1">
                    <AirPlayButton />
                    <DeviceMenu />
                    <Volume />
                  </div>
                  <RemoteLine />
                </div>
      </div>
    </div>
  );
}
