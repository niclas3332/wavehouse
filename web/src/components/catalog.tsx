import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import clsx from "clsx";
import { Check, ExternalLink, EyeOff, Lock, Pause, Play, Plus, RotateCw, UserRound, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api } from "../api/client";
import type { CatalogAlbum, CatalogArtist, CatalogSong, MediaState, Service, Track } from "../api/types";
import { errorText } from "../i18n";
import { duration } from "../lib/format";
import { usePreview } from "../lib/preview";
import { useMe } from "../lib/session";
import { toast, toastError } from "../lib/toast";
import { usePlayer } from "../player/store";
import { Cover, Spinner } from "./ui";

const DOT: Record<Service, string> = {
  youtube: "bg-[#ff5a52]",
  soundcloud: "bg-[#ff8a3d]",
  bandcamp: "bg-[#5fb6c8]",
};

/** Color dot of a service. */
export function ServiceDot({ service }: { service: Service }) {
  return <span className={clsx("size-1.5 shrink-0 rounded-full", DOT[service])} />;
}

/** Name of a service with its color dot. */
export function ServiceBadge({ service, className }: { service: Service; className?: string }) {
  const { t } = useTranslation();
  return (
    <span className={clsx("inline-flex items-center gap-1.5 text-xs text-muted", className)}>
      <span className={clsx("size-1.5 rounded-full", DOT[service])} />
      {t(`service.${service}`)}
    </span>
  );
}

/** Where a library song came from, linked to its page at the service
 * (opens in a new tab). Uploads have no page. */
export function Origin({ track, className }: { track: Track; className?: string }) {
  const { t } = useTranslation();
  if (track.source === "upload" || !track.mediaRef)
    return <span className={clsx("text-xs text-muted", className)}>{t("track.uploaded")}</span>;
  return (
    <a
      href={originURL(track.id)}
      target="_blank"
      rel="noopener noreferrer"
      className={clsx("inline-flex items-center gap-1 hover:text-ink hover:underline", className)}
      title={t("track.openAt", { service: t(`service.${track.source}`) })}
    >
      <ServiceBadge service={track.source} className="hover:text-ink" />
      <ExternalLink className="size-3 text-faint" />
    </a>
  );
}

export const originURL = (id: string) => `/api/v1/tracks/${encodeURIComponent(id)}/origin`;

export const artistHref = (service: Service, id: string) => `/catalog/artist/${service}/${encodeURIComponent(id)}`;
export const albumHref = (service: Service, id: string) => `/catalog/album/${service}/${encodeURIComponent(id)}`;
export const playlistHref = (service: Service, id: string) => `/catalog/playlist/${service}/${encodeURIComponent(id)}`;

/** The songs and albums to show (without those that cannot be added, when
 * the user hides them) and how many are hidden. */
export function useVisible(songs: CatalogSong[] = [], albums: CatalogAlbum[] = []) {
  const { data: me } = useMe();
  if (!me?.user.hideUnavailable) return { songs, albums, hiddenSongs: 0, hiddenAlbums: 0 };
  const s = songs.filter((x) => !x.unavailable);
  const a = albums.filter((x) => !x.locked);
  return { songs: s, albums: a, hiddenSongs: songs.length - s.length, hiddenAlbums: albums.length - a.length };
}

/** Small note on how many songs and albums are hidden, with a link to the setting. */
export function HiddenNote({ songs, albums }: { songs: number; albums: number }) {
  const { t } = useTranslation();
  if (!songs && !albums) return null;
  const what = [songs && t("catalog.hidden.songs", { count: songs }), albums && t("catalog.hidden.albums", { count: albums })]
    .filter(Boolean)
    .join(t("catalog.hidden.and"));
  return (
    <p className="mb-4 flex w-fit max-w-full items-start gap-2 rounded-lg bg-surface px-3 py-1.5 text-xs text-muted">
      <EyeOff className="mt-px size-3.5 shrink-0 text-faint" />
      <span>
        {t("catalog.hidden.text", { what })}{" "}
        <Link to="/settings" className="underline hover:text-ink">
          {t("catalog.hidden.change")}
        </Link>
      </span>
    </p>
  );
}

const busy = (s?: MediaState) => s?.status === "pending" || s?.status === "matching" || s?.status === "downloading";

/** States (in library, downloading) of the songs shown. */
export function useMediaStates(songs: CatalogSong[] | undefined) {
  const refs = songs?.map((s) => s.ref) ?? [];
  return useQuery({
    queryKey: ["mediaStates", refs],
    queryFn: () => api.mediaStates(refs.slice(0, 100)),
    enabled: refs.length > 0,
  }).data;
}

/** A list of service songs with preview and add. */
export function CatalogSongList({ songs, showService, showAlbum = true }: { songs: CatalogSong[]; showService?: boolean; showAlbum?: boolean }) {
  const states = useMediaStates(songs);
  return (
    <ul className="-mx-2">
      {songs.map((s) => (
        <CatalogSongRow key={s.ref} song={s} state={states?.[s.ref]} showService={showService} showAlbum={showAlbum} />
      ))}
    </ul>
  );
}

function CatalogSongRow({
  song,
  state,
  showService,
  showAlbum,
}: {
  song: CatalogSong;
  state?: MediaState;
  showService?: boolean;
  showAlbum?: boolean;
}) {
  const { t } = useTranslation();
  const previewing = usePreview((s) => s.song?.ref === song.ref);
  const openPreview = usePreview((s) => s.open);
  return (
    <li className={clsx("group flex items-center gap-3 rounded-xl px-2 py-1.5", previewing ? "bg-raised" : "hover:bg-surface")}>
      <button
        className="relative size-12 shrink-0 overflow-hidden rounded-md disabled:cursor-not-allowed"
        disabled={song.unavailable === "blocked"}
        aria-label={previewing ? t("catalog.stopPreview") : t("catalog.preview", { title: song.title })}
        aria-pressed={previewing}
        title={previewing ? t("catalog.stopPreview") : t("catalog.previewHint")}
        onClick={() => openPreview(song)}
      >
        <Cover src={song.cover || null} className="size-12" />
        <span
          className={clsx(
            "absolute inset-0 flex items-center justify-center bg-night/55 text-ink transition-opacity",
            previewing ? "opacity-100" : "opacity-0 group-hover:opacity-100 focus-visible:opacity-100 pointer-coarse:opacity-70",
          )}
        >
          {previewing ? <Pause className="size-5 fill-current" /> : <Play className="size-5 translate-x-px fill-current" />}
        </span>
      </button>
      <div className="min-w-0 flex-1">
        <div className={clsx("truncate font-medium", previewing && "text-accent", song.unavailable && !previewing && "text-muted")}>
          {song.title}
        </div>
        <div className="flex min-w-0 items-center gap-2 text-sm text-muted">
          {song.artistId ? (
            <Link to={artistHref(song.service, song.artistId)} className="truncate hover:text-ink hover:underline">
              {song.artist}
            </Link>
          ) : (
            <span className="truncate">{song.artist}</span>
          )}
          {showService && <ServiceBadge service={song.service} className="shrink-0" />}
        </div>
      </div>
            {showAlbum && (
              <span className="hidden w-1/4 truncate text-sm text-muted lg:block">
                {song.albumId ? (
                  <Link to={albumHref(song.service, song.albumId)} className="hover:text-ink hover:underline">
                    {song.album}
                  </Link>
                ) : (
                  song.album
                )}
              </span>
            )}
      <span className="hidden w-11 text-right text-sm text-faint tabular-nums sm:block">{song.durationMs ? duration(song.durationMs) : ""}</span>
      <AddSong song={song} state={state} />
    </li>
  );
}

/** Why a song cannot be added (DRM, preview only, blocked), in place of the add button. */
export function Unavailable({ reason, compact }: { reason: NonNullable<CatalogSong["unavailable"]>; compact?: boolean }) {
  const { t } = useTranslation();
  return (
    <span
      className="flex h-9 shrink-0 items-center gap-1.5 rounded-full px-2.5 text-xs font-semibold text-faint"
      title={t(`catalog.unavailable.${reason}Text`)}
      aria-label={t(`catalog.unavailable.${reason}Text`)}
    >
      <Lock className="size-3.5" />
      {!compact && <span>{t(`catalog.unavailable.${reason}`)}</span>}
    </span>
  );
}

/** Add button of a service song; shows the state once it is in the library. */
export function AddSong({ song, state, compact }: { song: CatalogSong; state?: MediaState; compact?: boolean }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const play = usePlayer((s) => s.play);
  const add = useMutation({
    mutationFn: () => api.importUrl(song.ref, { title: song.title, artist: song.artist, durationMs: song.durationMs, cover: song.cover }),
    onSuccess: () => {
      toast(t("catalog.added", { title: song.title }));
      void qc.invalidateQueries({ queryKey: ["mediaStates"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  const playTrack = useMutation({
    mutationFn: () => api.track(state!.trackId!),
    onSuccess: (track) => {
      usePreview.getState().close();
      play([track], 0, null);
    },
    onError: (e) => toastError(errorText(e)),
  });
  if (state?.trackId) {
    return (
      <span className="flex items-center gap-1">
        {!compact && (
          <span className="hidden items-center gap-1 text-xs font-semibold text-mint sm:flex">
            <Check className="size-3.5" /> {t("catalog.inLibrary")}
          </span>
        )}
        <button className="icon-btn" aria-label={t("catalog.playLibrary")} title={t("catalog.playLibrary")} onClick={() => playTrack.mutate()}>
          {playTrack.isPending ? <Spinner /> : <Play className="size-5 fill-current text-mint" />}
        </button>
      </span>
    );
  }
  if (song.unavailable) return <Unavailable reason={song.unavailable} compact={compact} />;
  if (busy(state) || add.isPending) {
    return (
      <span className="flex size-9 items-center justify-center text-accent" title={t(`status.${state?.status ?? "downloading"}`)}>
        <Spinner />
      </span>
    );
  }
  const failed = state?.status === "failed";
  const label = failed ? t("catalog.retry") : t("catalog.add");
  return (
    <button className="icon-btn" aria-label={label} title={label} onClick={() => add.mutate()}>
      {failed ? <RotateCw className="size-5 text-coral" /> : <Plus className="size-5" />}
    </button>
  );
}

export function AlbumCard({ album, showService }: { album: CatalogAlbum; showService?: boolean }) {
  const { t } = useTranslation();
  const playlist = album.kind === "Playlist";
  return (
    <Link
      to={playlist ? playlistHref(album.service, album.id) : albumHref(album.service, album.id)}
      className="group flex min-w-0 flex-col"
    >
      <Cover src={album.cover || null} className="aspect-square w-full rounded-xl transition-transform group-hover:-translate-y-0.5" />
      <div className="mt-2 truncate font-semibold">{album.title}</div>
      <div className="truncate text-sm text-muted">
        {(playlist
          ? [album.artist, album.trackCount ? t("track.count", { count: album.trackCount }) : t("catalog.kind.Playlist")]
          : [album.artist, album.kind && t(`catalog.kind.${album.kind}`, { defaultValue: album.kind }), album.year]
        )
          .filter(Boolean)
          .join(" · ")}
      </div>
      {showService && <ServiceBadge service={album.service} className="mt-1" />}
    </Link>
  );
}

export function ArtistCard({ artist, showService }: { artist: CatalogArtist; showService?: boolean }) {
  return (
    <Link to={artistHref(artist.service, artist.id)} className="group flex min-w-0 flex-col items-center text-center">
      <ArtistAvatar artist={artist} className="aspect-square w-full transition-transform group-hover:-translate-y-0.5" />
      <div className="mt-2 w-full truncate font-semibold">{artist.name}</div>
      {artist.detail && <div className="w-full truncate text-xs text-muted">{artist.detail}</div>}
      {showService && <ServiceBadge service={artist.service} className="mt-1" />}
    </Link>
  );
}

export function ArtistAvatar({ artist, className }: { artist: Pick<CatalogArtist, "name" | "cover">; className?: string }) {
  if (artist.cover) return <Cover src={artist.cover} className={clsx("rounded-full", className)} />;
  // SoundCloud search gives no picture: the initial instead
  return (
    <div className={clsx("flex items-center justify-center rounded-full bg-linear-135 from-accent/40 to-rose/30", className)}>
      {artist.name.trim() ? (
        <span className="font-display text-4xl font-extrabold text-ink/80">{artist.name.trim()[0].toUpperCase()}</span>
      ) : (
        <UserRound className="size-1/3 text-ink/70" />
      )}
    </div>
  );
}

const PLAYER_HEIGHT: Record<Service, string> = {
  youtube: "aspect-video",
  soundcloud: "h-[120px]",
  bandcamp: "h-[120px]",
};

/** The service's own player for the previewed song, floating above the player bar. */
export function PreviewDock() {
  const { t } = useTranslation();
  const song = usePreview((s) => s.song);
  const close = usePreview((s) => s.close);
  const playing = usePlayer((s) => s.playing);
  const states = useMediaStates(song ? [song] : undefined);
  // the library player starts: the preview ends
  useEffect(() => {
    if (playing && usePreview.getState().song) close();
  }, [playing, close]);
  useEffect(() => {
    if (!song) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && close();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [song, close]);
  if (!song) return null;
  return (
    <section
      aria-label={t("catalog.previewOf", { title: song.title })}
      className="glass-strong absolute right-2 bottom-full left-2 mb-1.5 overflow-hidden rounded-2xl md:left-auto md:w-[26rem]"
    >
      <div className="flex items-center gap-3 p-2 pr-1">
        <Cover src={song.cover || null} className="size-10 rounded-md" />
        <div className="min-w-0 flex-1">
          <div className="truncate text-sm font-semibold">{song.title}</div>
          <div className="flex min-w-0 items-center gap-2 text-xs text-muted">
            <span className="truncate">{song.artist}</span>
            <ServiceBadge service={song.service} className="shrink-0" />
          </div>
        </div>
        <AddSong song={song} state={states?.[song.ref]} compact />
        <a className="icon-btn" href={song.url} target="_blank" rel="noreferrer" aria-label={t("catalog.openAt", { service: t(`service.${song.service}`) })}>
          <ExternalLink className="size-4" />
        </a>
        <button className="icon-btn" aria-label={t("catalog.stopPreview")} onClick={close}>
          <X className="size-4" />
        </button>
      </div>
      <PreviewPlayer key={song.ref} song={song} />
    </section>
  );
}

/** Own player for a direct stream (Bandcamp); the service's embedded player
 * when there is none or the stream fails. */
function PreviewPlayer({ song }: { song: CatalogSong }) {
  const { t } = useTranslation();
  const [embed, setEmbed] = useState(!song.stream);
  if (embed || !song.stream) {
    return (
      <iframe
        title={t("catalog.previewOf", { title: song.title })}
        src={song.preview}
        className={clsx("block w-full border-0 bg-night", PLAYER_HEIGHT[song.service])}
        allow="autoplay; encrypted-media; picture-in-picture"
        referrerPolicy="strict-origin-when-cross-origin"
        loading="eager"
      />
    );
  }
  return <StreamPlayer src={song.stream} title={song.title} onFail={() => setEmbed(true)} />;
}

function StreamPlayer({ src, title, onFail }: { src: string; title: string; onFail: () => void }) {
  const { t } = useTranslation();
  const audio = useRef<HTMLAudioElement>(null);
  const [playing, setPlaying] = useState(false);
  const [loading, setLoading] = useState(true);
  const [pos, setPos] = useState(0);
  const [len, setLen] = useState(0);
  const toggle = () => {
    const a = audio.current;
    if (!a) return;
    if (a.paused) void a.play().catch(() => setPlaying(false));
    else a.pause();
  };
  return (
    <div className="flex items-center gap-3 px-3 pt-1 pb-3">
      <audio
        ref={audio}
        src={src}
        autoPlay
        preload="auto"
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onEnded={() => setPlaying(false)}
        onCanPlay={() => setLoading(false)}
        onWaiting={() => setLoading(true)}
        onPlaying={() => setLoading(false)}
        onTimeUpdate={(e) => setPos(e.currentTarget.currentTime)}
        onDurationChange={(e) => setLen(Number.isFinite(e.currentTarget.duration) ? e.currentTarget.duration : 0)}
        onError={onFail}
      />
      <button
        className="flex size-10 shrink-0 items-center justify-center rounded-full bg-ink text-night transition-transform hover:scale-105"
        aria-label={playing ? t("player.pause") : t("player.play")}
        onClick={toggle}
      >
        {loading && playing ? <Spinner /> : playing ? <Pause className="size-4 fill-current" /> : <Play className="size-4 translate-x-px fill-current" />}
      </button>
      <span className="w-9 text-right text-xs text-muted tabular-nums">{duration(pos * 1000)}</span>
      <input
        type="range"
        className="seek min-w-0 flex-1"
        min={0}
        max={len || 1}
        step={0.1}
        value={pos}
        aria-label={t("catalog.previewPosition", { title })}
        onChange={(e) => {
          const a = audio.current;
          if (a) a.currentTime = Number(e.target.value);
          setPos(Number(e.target.value));
        }}
                style={{ ["--p" as string]: `${len ? (pos / len) * 100 : 0}%` }}
      />
      <span className="w-9 text-xs text-muted tabular-nums">{len ? duration(len * 1000) : ""}</span>
    </div>
  );
}

/** Shows its text only when loading takes longer than usual. */
export function SlowHint() {
  const { t } = useTranslation();
  const [show, setShow] = useState(false);
  useEffect(() => {
    const id = setTimeout(() => setShow(true), 2500);
    return () => clearTimeout(id);
  }, []);
  return show ? <span>{t("catalog.slowService")}</span> : null;
}

/** Marks the end of a list; when it comes near the visible area, onMore loads the next page. */
export function LoadMore({ loading, onMore }: { loading: boolean; onMore: () => void }) {
  const el = useRef<HTMLDivElement>(null);
  const more = useRef(onMore);
  more.current = onMore;
  useEffect(() => {
    const node = el.current;
    if (!node) return;
    const io = new IntersectionObserver((e) => e[0]?.isIntersecting && more.current(), {
      root: node.closest("main"),
      rootMargin: "0px 0px 600px 0px",
    });
    io.observe(node);
    return () => io.disconnect();
  }, [loading]); // observe again after each page: the marker may still be in view
  return (
    <div ref={el} className="flex justify-center py-6 text-accent">
      {loading && <Spinner />}
    </div>
  );
}
