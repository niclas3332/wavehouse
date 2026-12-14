import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Play, Plus, RotateCw, Search as SearchIcon, SquarePlay } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { api } from "../api/client";
import type { MediaState, YTMusicAlbum, YTMusicSong } from "../api/types";
import { Cover, Empty, PageTitle, Spinner, Tabs } from "../components/ui";
import { errorText } from "../i18n";
import { duration } from "../lib/format";
import { toast, toastError } from "../lib/toast";
import { usePlayer } from "../player/store";

type Tab = "songs" | "albums";

const busy = (s?: MediaState) => s?.status === "pending" || s?.status === "matching" || s?.status === "downloading";

/** Search the YouTube Music catalog and add songs or albums. */
export function SearchPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const tab = (params.get("tab") as Tab) || "songs";
  const q = params.get("q") ?? "";
  const [term, setTerm] = useState(q.trim());
  // one request per pause in typing, not per key
  useEffect(() => {
    const id = setTimeout(() => setTerm(q.trim()), 350);
    return () => clearTimeout(id);
  }, [q]);
  const update = (k: string, v: string) => {
    const p = new URLSearchParams(params);
    if (v) p.set(k, v);
    else p.delete(k);
    setParams(p, { replace: true });
  };

  return (
    <div>
      <PageTitle sub={t("ytmusic.sub")}>{t("nav.ytmusic")}</PageTitle>
      <div className="relative mb-4">
        <SearchIcon className="pointer-events-none absolute top-1/2 left-3.5 size-5 -translate-y-1/2 text-faint" />
        <input
          type="search"
          className="field rounded-full py-2.5 pl-11 text-base"
          placeholder={t("ytmusic.placeholder")}
          value={q}
          onChange={(e) => update("q", e.target.value)}
          aria-label={t("ytmusic.placeholder")}
          autoFocus
        />
      </div>
      <div className="mb-5">
        <Tabs<Tab>
          value={tab}
          onChange={(v) => update("tab", v === "songs" ? "" : v)}
          items={[
            { value: "songs", label: t("ytmusic.songs") },
            { value: "albums", label: t("ytmusic.albums") },
          ]}
        />
      </div>
      {!term ? (
        <Empty icon={<SquarePlay className="size-7" />} title={t("ytmusic.startTitle")} text={t("ytmusic.startText")} />
      ) : tab === "songs" ? (
        <Songs term={term} />
      ) : (
        <Albums term={term} />
      )}
    </div>
  );
}

function Songs({ term }: { term: string }) {
  const { t } = useTranslation();
  const { data, isPending, error, refetch } = useQuery({
    queryKey: ["ytmusic", "songs", term],
    queryFn: () => api.ytmusicSongs(term),
    staleTime: 10 * 60_000,
    placeholderData: (prev) => prev,
  });
  const refs = data?.map((s) => `youtube:${s.videoId}`) ?? [];
  const { data: states } = useQuery({
    queryKey: ["mediaStates", refs],
    queryFn: () => api.mediaStates(refs),
    enabled: refs.length > 0,
  });
  if (isPending) return <Spinner className="text-accent" />;
  if (error) return <SearchError error={error} retry={() => void refetch()} />;
  if (!data.length) return <p className="text-sm text-muted">{t("ytmusic.noResults", { q: term })}</p>;
  return (
    <ul className="-mx-2">
      {data.map((s) => (
        <SongRow key={s.videoId} song={s} state={states?.[`youtube:${s.videoId}`]} />
      ))}
    </ul>
  );
}

function SongRow({ song, state }: { song: YTMusicSong; state?: MediaState }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const play = usePlayer((s) => s.play);
  const artist = song.artists.join(", ");
  const add = useMutation({
    mutationFn: () =>
      api.importUrl(`youtube:${song.videoId}`, { title: song.title, artist, durationMs: song.durationMs, cover: song.thumbnail }),
    onSuccess: () => {
      toast(t("ytmusic.added", { title: song.title }));
      void qc.invalidateQueries({ queryKey: ["mediaStates"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  const playTrack = useMutation({
    mutationFn: () => api.track(state!.trackId!),
    onSuccess: (track) => play([track], 0, { label: t("nav.ytmusic"), href: "/search" }),
    onError: (e) => toastError(errorText(e)),
  });

  let action;
  if (state?.trackId) {
    action = (
      <>
        <span className="hidden items-center gap-1 text-xs font-semibold text-mint sm:flex">
          <Check className="size-3.5" /> {t("ytmusic.inLibrary")}
        </span>
        <button className="icon-btn" aria-label={t("player.play")} onClick={() => playTrack.mutate()}>
          {playTrack.isPending ? <Spinner /> : <Play className="size-5 fill-current" />}
        </button>
      </>
    );
  } else if (busy(state) || add.isPending) {
    action = (
      <span className="flex size-10 items-center justify-center text-accent" title={t(`status.${state?.status ?? "downloading"}`)}>
        <Spinner />
      </span>
    );
  } else {
    const failed = state?.status === "failed";
    const label = failed ? t("ytmusic.retry") : t("ytmusic.add");
    action = (
      <button className="icon-btn" aria-label={label} title={label} onClick={() => add.mutate()}>
        {failed ? <RotateCw className="size-5 text-coral" /> : <Plus className="size-5" />}
      </button>
    );
  }

  return (
    <li className="flex items-center gap-3 rounded-xl px-2 py-1.5 hover:bg-surface">
      <Cover src={song.thumbnail} className="size-12 rounded-md" />
      <div className="min-w-0 flex-1">
        <div className="truncate font-medium">{song.title}</div>
        <div className="truncate text-sm text-muted">{[artist, song.album].filter(Boolean).join(" · ")}</div>
      </div>
      <span className="hidden text-sm text-faint tabular-nums sm:block">{duration(song.durationMs)}</span>
      <div className="flex items-center gap-2">{action}</div>
    </li>
  );
}

/** The list= id of a playlist URL. */
function listId(ref: string): string | null {
  try {
    return new URL(ref).searchParams.get("list");
  } catch {
    return null;
  }
}

function Albums({ term }: { term: string }) {
  const { t } = useTranslation();
  const { data, isPending, error, refetch } = useQuery({
    queryKey: ["ytmusic", "albums", term],
    queryFn: () => api.ytmusicAlbums(term),
    staleTime: 10 * 60_000,
    placeholderData: (prev) => prev,
  });
  const { data: playlists } = useQuery({ queryKey: ["playlists"], queryFn: api.playlists });
  const imported = new Map<string, string>();
  for (const p of playlists ?? []) {
    const id = p.source === "youtube" ? listId(p.sourceRef) : null;
    if (id) imported.set(id, p.id);
  }
  if (isPending) return <Spinner className="text-accent" />;
  if (error) return <SearchError error={error} retry={() => void refetch()} />;
  if (!data.length) return <p className="text-sm text-muted">{t("ytmusic.noResults", { q: term })}</p>;
  return (
    <div className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-3 lg:grid-cols-5">
      {data.map((a) => (
        <AlbumCard key={a.playlistId} album={a} playlistId={imported.get(a.playlistId)} />
      ))}
    </div>
  );
}

function AlbumCard({ album, playlistId }: { album: YTMusicAlbum; playlistId?: string }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const run = useMutation({
    mutationFn: () =>
      api.importUrl(`https://music.youtube.com/playlist?list=${album.playlistId}`, {
        name: album.title,
        image: album.thumbnail,
      }),
    onSuccess: () => {
      toast(t("ytmusic.albumStarted", { title: album.title }));
      void qc.invalidateQueries({ queryKey: ["playlists"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <div className="flex min-w-0 flex-col">
      <Cover src={album.thumbnail} className="aspect-square w-full rounded-xl" />
      <div className="mt-2 truncate font-semibold">{album.title}</div>
      <div className="truncate text-sm text-muted">{[album.artist, album.kind, album.year].filter(Boolean).join(" · ")}</div>
      {playlistId ? (
        <Link to={`/playlist/${playlistId}`} className="btn btn-ghost mt-2 self-start py-1 text-sm text-mint">
          <Check className="size-4" /> {t("ytmusic.openPlaylist")}
        </Link>
      ) : (
        <button
          className="btn btn-primary mt-2 self-start py-1 text-sm"
          aria-label={t("ytmusic.importAlbumLabel", { title: album.title })}
          disabled={run.isPending}
          onClick={() => run.mutate()}
        >
          {run.isPending ? <Spinner /> : <Plus className="size-4" />}
          {t("ytmusic.importAlbum")}
        </button>
      )}
    </div>
  );
}

function SearchError({ error, retry }: { error: unknown; retry: () => void }) {
  const { t } = useTranslation();
  return (
    <p className="text-sm text-coral">
      {errorText(error)}{" "}
      <button className="underline" onClick={retry}>
        {t("common.retry")}
      </button>
    </p>
  );
}
