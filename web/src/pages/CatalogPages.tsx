import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChartNoAxesColumn, Check, ExternalLink, ListPlus, Lock, Plus } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router";
import { api } from "../api/client";
import { SERVICES, type CatalogSong, type Service } from "../api/types";
import {
  AlbumCard,
  ArtistAvatar,
  CatalogSongList,
  HiddenNote,
  LoadMore,
  ServiceBadge,
  SlowHint,
  artistHref,
  useMediaStates,
  useVisible,
} from "../components/catalog";
import { LimitPicker } from "../components/LimitPicker";
import { Cover, Spinner } from "../components/ui";
import { errorText } from "../i18n";
import { imgSrc } from "../lib/img";
import { toast, toastError } from "../lib/toast";
import { NotFound } from "./NotFound";

function useServiceParams(): { service: Service; id: string } | null {
  const { service = "", id = "" } = useParams();
  return (SERVICES as string[]).includes(service) && id ? { service: service as Service, id } : null;
}

function LoadError({ error, retry }: { error: unknown; retry: () => void }) {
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

function OpenAt({ service, url }: { service: Service; url: string }) {
  const { t } = useTranslation();
  if (!url) return null;
  return (
    <a className="btn btn-ghost" href={url} target="_blank" rel="noreferrer">
      <ExternalLink className="size-4" /> {t("catalog.openAt", { service: t(`service.${service}`) })}
    </a>
  );
}

/** Adds every song of a list that is not in the library yet (and can be added). */
function AddAll({ songs }: { songs: CatalogSong[] }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const states = useMediaStates(songs);
  const missing = songs.filter((s) => !states?.[s.ref] && !s.unavailable);
  const run = useMutation({
    mutationFn: () =>
      api.importSongs(missing.map((s) => ({ ref: s.ref, title: s.title, artist: s.artist, durationMs: s.durationMs, cover: s.cover }))),
    onSuccess: (r) => {
      toast(t("catalog.addedMany", { count: r.added }));
      void qc.invalidateQueries({ queryKey: ["mediaStates"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  if (songs.length === 0 || songs.every((s) => s.unavailable)) return null;
  if (states && missing.length === 0)
    return (
      <span className="btn text-mint">
        <Check className="size-4" /> {t("catalog.allAdded")}
      </span>
    );
  return (
    <button className="btn btn-primary" disabled={!states || run.isPending} onClick={() => run.mutate()}>
      {run.isPending ? <Spinner /> : <Plus className="size-4" />}
      {t("catalog.addAll", { count: missing.length })}
    </button>
  );
}

export function CatalogArtistPage() {
  const { t } = useTranslation();
  const p = useServiceParams();
  const [all, setAll] = useState(false);
  const [bannerFailed, setBannerFailed] = useState(false);
  const { data, isPending, error, refetch } = useQuery({
    queryKey: ["catalogArtist", p?.service, p?.id],
        queryFn: () => api.catalogArtist(p!.service, p!.id),
        enabled: !!p,
        staleTime: 10 * 60_000,
      });
  // a channel's further videos, loaded once the end of the list comes into view
  const [more, setMore] = useState(false);
  const extra = useInfiniteQuery({
    queryKey: ["catalogChannelVideos", p?.service, p?.id, data?.next],
    queryFn: ({ pageParam }) => api.catalogChannelVideos(p!.service, p!.id, pageParam),
    initialPageParam: data?.next ?? "",
    getNextPageParam: (last) => last.next || undefined,
    enabled: more && !!data?.next,
    staleTime: 10 * 60_000,
    retry: 1,
  });
  const allSongs = useMemo(() => {
    if (!data) return undefined;
    const seen = new Set<string>();
    return [...data.songs, ...(extra.data?.pages.flatMap((pg) => pg.songs ?? []) ?? [])].filter((s) => !seen.has(s.ref) && !!seen.add(s.ref));
  }, [data, extra.data]);
      const visible = useVisible(allSongs, data?.albums);
      if (!p) return <NotFound />;
  if (isPending)
    return (
      <div className="flex items-center gap-3 text-sm text-muted">
        <Spinner className="text-accent" /> <SlowHint />
      </div>
    );
  if (error) return <LoadError error={error} retry={() => void refetch()} />;
    const { artist } = data;
    const { songs, albums, hiddenSongs, hiddenAlbums } = visible;
  const wide = artist.service === "youtube" && !!artist.cover && !bannerFailed; // YouTube gives a banner
  // a channel shows all loaded videos; an artist the first 10 songs until "show all"
  const shown = all || data.channel ? songs : songs.slice(0, 10);
  const hasMore = more ? extra.isPending || extra.hasNextPage : !!data.next;
  return (
    <div>
      <header className="relative mb-8 overflow-hidden rounded-3xl">
        {wide && (
          <>
            <img src={imgSrc(artist.cover) ?? undefined} alt="" onError={() => setBannerFailed(true)} className="absolute inset-0 size-full object-cover opacity-60" />
            <div className="absolute inset-0 bg-linear-to-t from-night via-night/60 to-transparent" />
          </>
        )}
        <div className={wide ? "relative flex min-h-64 flex-col justify-end p-6 md:min-h-80 md:p-8" : "flex flex-col items-start gap-5 md:flex-row md:items-end"}>
          {!wide && <ArtistAvatar artist={bannerFailed ? { ...artist, cover: "" } : artist} className="size-40 shrink-0 md:size-52" />}
          <div className="min-w-0">
            <ServiceBadge service={artist.service} />
            <h1 className="mt-1 text-4xl leading-[0.95] font-extrabold tracking-[-0.03em] break-words md:text-7xl">{artist.name}</h1>
            {artist.detail && <p className="mt-2 text-sm text-muted">{artist.detail}</p>}
            <div className="mt-5 flex flex-wrap gap-2">
              <AddAll songs={shown} />
              <OpenAt service={artist.service} url={artist.url} />
              <Link to={`/stats/artist?name=${encodeURIComponent(artist.name)}`} className="btn btn-ghost cursor-pointer">
                <ChartNoAxesColumn className="size-4" /> {t("stats.yourStats")}
              </Link>
            </div>
          </div>
        </div>
            </header>
            <HiddenNote songs={hiddenSongs} albums={hiddenAlbums} />
            {songs.length > 0 && (
        <section className="mb-10">
          <h2 className="mb-3 text-2xl font-bold">{data.channel ? t("catalog.videos") : t("catalog.songs")}</h2>
          <Protected songs={songs} />
          <CatalogSongList songs={shown} />
          {data.channel &&
            (extra.isError && !extra.isFetching ? (
              <p className="py-6 text-sm text-coral">
                {t("catalog.moreFailed")}{" "}
                <button
                  className="cursor-pointer underline"
                  onClick={() => void (extra.isFetchNextPageError ? extra.fetchNextPage() : extra.refetch())}
                >
                  {t("common.retry")}
                </button>
              </p>
            ) : (
              hasMore && (
                <LoadMore
                  loading={extra.isFetching}
                  onMore={() => {
                    if (!more) setMore(true);
                    else if (extra.hasNextPage && !extra.isFetchingNextPage) void extra.fetchNextPage();
                  }}
                />
              )
            ))}
          {!data.channel && songs.length > 10 && (
            <button className="btn btn-ghost mt-2 text-sm text-muted" onClick={() => setAll(!all)}>
              {all ? t("catalog.showLess") : t("catalog.showAllSongs", { count: songs.length })}
            </button>
          )}
        </section>
      )}
      {albums.length > 0 && (
        <section>
          <h2 className="mb-3 text-2xl font-bold">{t("catalog.releases")}</h2>
          <div className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-3 lg:grid-cols-5">
            {albums.map((a) => (
              <AlbumCard key={a.id} album={a} />
            ))}
          </div>
        </section>
      )}
      {!!data.playlists?.length && (
        <section className="mt-10">
          <h2 className="mb-3 text-2xl font-bold">{t("catalog.playlists")}</h2>
          <div className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-3 lg:grid-cols-5">
            {data.playlists.map((a) => (
              <AlbumCard key={a.id} album={a} />
            ))}
          </div>
        </section>
      )}
            {songs.length === 0 && albums.length === 0 && !data.playlists?.length && !hiddenSongs && !hiddenAlbums && (
              <p className="text-sm text-muted">{t("catalog.artistEmpty")}</p>
            )}
    </div>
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

export function CatalogAlbumPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const p = useServiceParams();
  const { data, isPending, error, refetch } = useQuery({
    queryKey: ["catalogAlbum", p?.service, p?.id],
        queryFn: () => api.catalogAlbum(p!.service, p!.id),
        enabled: !!p,
        staleTime: 10 * 60_000,
      });
      const visible = useVisible(data?.songs);
  const { data: playlists } = useQuery({ queryKey: ["playlists"], queryFn: api.playlists });
  const importPlaylist = useMutation({
    mutationFn: () =>
      api.importUrl(`https://music.youtube.com/playlist?list=${data!.album.playlistId}`, { name: data!.album.title, image: data!.album.cover }),
    onSuccess: () => {
      toast(t("catalog.albumStarted", { title: data!.album.title }));
      void qc.invalidateQueries({ queryKey: ["playlists"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  if (!p) return <NotFound />;
  if (isPending) return <Spinner className="text-accent" />;
  if (error) return <LoadError error={error} retry={() => void refetch()} />;
    const { album } = data;
    const { songs, hiddenSongs } = visible;
  const imported = album.playlistId
    ? playlists?.find((pl) => pl.source === "youtube" && listId(pl.sourceRef) === album.playlistId)
    : undefined;
  return (
    <div>
      <header className="mb-8 flex flex-col gap-5 md:flex-row md:items-end md:gap-7">
        <Cover src={album.cover || null} className="size-40 shrink-0 self-center rounded-xl shadow-2xl shadow-black/40 md:size-52 md:self-auto" />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-3 text-sm text-muted">
            <span>{t(`catalog.kind.${album.kind}`, { defaultValue: album.kind })}</span>
            <ServiceBadge service={album.service} />
          </div>
          <h1 className="mt-1 text-3xl leading-[0.95] font-extrabold tracking-[-0.03em] break-words md:text-6xl">{album.title}</h1>
          <div className="mt-3 flex flex-wrap items-center gap-x-3 text-sm text-muted">
            {album.artistId ? (
              <Link to={artistHref(album.service, album.artistId)} className="font-semibold text-ink hover:underline">
                {album.artist}
              </Link>
            ) : (
              <span className="font-semibold text-ink">{album.artist}</span>
            )}
            {album.year && <span>{album.year}</span>}
            <span>{t("track.count", { count: songs.length })}</span>
          </div>
          <div className="mt-5 flex flex-wrap gap-2">
            {album.playlistId &&
              (imported ? (
                <Link to={`/playlist/${imported.id}`} className="btn btn-ghost text-mint">
                  <Check className="size-4" /> {t("catalog.openPlaylist")}
                </Link>
              ) : (
                <button className="btn btn-primary" disabled={importPlaylist.isPending} onClick={() => importPlaylist.mutate()}>
                  {importPlaylist.isPending ? <Spinner /> : <ListPlus className="size-4" />}
                  {t("catalog.importAlbum")}
                </button>
              ))}
            {!album.playlistId && <AddAll songs={songs} />}
            <OpenAt service={album.service} url={album.url} />
          </div>
        </div>
            </header>
            <HiddenNote songs={hiddenSongs} albums={0} />
            <Protected songs={songs} />
            <CatalogSongList songs={songs} showAlbum={false} />
    </div>
  );
}

/** A playlist of YouTube Music or SoundCloud. YouTube playlists are imported
 * and stay synced; SoundCloud playlists are copied once into an own playlist. */
export function CatalogPlaylistPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const nav = useNavigate();
  const p = useServiceParams();
  const [limit, setLimit] = useState(0);
  const { data, isPending, error, refetch } = useQuery({
    queryKey: ["catalogPlaylist", p?.service, p?.id],
    queryFn: () => api.catalogPlaylist(p!.service, p!.id),
    enabled: !!p && p.service !== "bandcamp",
    staleTime: 10 * 60_000,
  });
  const visible = useVisible(data?.songs);
  const { data: playlists } = useQuery({ queryKey: ["playlists"], queryFn: api.playlists });
  const done = (id?: string) => {
    toast(t("catalog.playlistImported", { title: data!.album.title }));
    void qc.invalidateQueries({ queryKey: ["playlists"] });
    void qc.invalidateQueries({ queryKey: ["mediaStates"] });
    if (id) nav(`/playlist/${id}`);
  };
  const youtube = useMutation({
    mutationFn: () =>
      api.importUrl(`https://music.youtube.com/playlist?list=${encodeURIComponent(data!.album.id)}`, {
        name: data!.album.title,
        image: data!.album.cover,
        limit,
      }),
    onSuccess: (r) => done(r.playlistId),
    onError: (e) => toastError(errorText(e)),
  });
  const soundcloud = useMutation({
    mutationFn: () =>
      api.importSongs(
        data!.songs
          .filter((s) => !s.unavailable)
          .map((s) => ({ ref: s.ref, title: s.title, artist: s.artist, durationMs: s.durationMs, cover: s.cover })),
        { name: data!.album.title, image: data!.album.cover },
      ),
    onSuccess: (r) => done(r.playlistId),
    onError: (e) => toastError(errorText(e)),
  });
  if (!p || p.service === "bandcamp") return <NotFound />;
  if (isPending)
    return (
      <div className="flex items-center gap-3 text-sm text-muted">
        <Spinner className="text-accent" /> <SlowHint />
      </div>
    );
  if (error) return <LoadError error={error} retry={() => void refetch()} />;
  const { album } = data;
  const { songs, hiddenSongs } = visible;
  const total = Math.max(album.trackCount ?? 0, data.songs.length);
  const imported =
    album.service === "youtube" ? playlists?.find((pl) => pl.source === "youtube" && listId(pl.sourceRef) === album.id) : undefined;
  const addable = data.songs.some((s) => !s.unavailable);
  const busy = youtube.isPending || soundcloud.isPending;
  return (
    <div>
      <header className="mb-8 flex flex-col gap-5 md:flex-row md:items-end md:gap-7">
        <Cover src={album.cover || null} className="size-40 shrink-0 self-center rounded-xl shadow-2xl shadow-black/40 md:size-52 md:self-auto" />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-3 text-sm text-muted">
            <span>{t("catalog.kind.Playlist")}</span>
            <ServiceBadge service={album.service} />
          </div>
          <h1 className="mt-1 text-3xl leading-[0.95] font-extrabold tracking-[-0.03em] break-words md:text-6xl">{album.title}</h1>
          <div className="mt-3 flex flex-wrap items-center gap-x-3 text-sm text-muted">
            {album.artist && <span className="font-semibold text-ink">{album.artist}</span>}
            <span>{t("track.count", { count: total })}</span>
          </div>
          <div className="mt-5 flex flex-wrap gap-2">
            {imported ? (
              <Link to={`/playlist/${imported.id}`} className="btn btn-ghost text-mint">
                <Check className="size-4" /> {t("catalog.openPlaylist")}
              </Link>
            ) : (
              addable && (
                <button
                  className="btn btn-primary"
                  disabled={busy}
                  onClick={() => (album.service === "youtube" ? youtube.mutate() : soundcloud.mutate())}
                >
                  {busy ? <Spinner /> : <ListPlus className="size-4" />}
                  {t("catalog.importAlbum")}
                </button>
              )
            )}
            <OpenAt service={album.service} url={album.url} />
          </div>
          {!imported && addable && album.service === "youtube" && (
            <div className="mt-4 max-w-sm">
              <LimitPicker id="catalog-pl-limit" value={limit} onChange={setLimit} />
            </div>
          )}
          {!imported && addable && album.service === "soundcloud" && (
            <p className="mt-3 max-w-prose text-xs text-muted">{t("catalog.copyOnce")}</p>
          )}
        </div>
      </header>
      <HiddenNote songs={hiddenSongs} albums={0} />
      <Protected songs={data.songs} />
      <CatalogSongList songs={songs} />
      {total > data.songs.length && (
        <p className="mt-4 text-sm text-muted">{t("catalog.firstSongs", { count: data.songs.length, total })}</p>
      )}
    </div>
  );
}

/** Explains songs that can be heard but not added (DRM, preview, blocked). */
function Protected({ songs }: { songs: CatalogSong[] }) {
  const { t } = useTranslation();
  const locked = songs.filter((s) => s.unavailable);
  if (locked.length === 0) return null;
  const all = locked.length === songs.length;
  const drm = locked.some((s) => s.unavailable === "drm");
  return (
    <p className="mb-5 flex max-w-prose items-start gap-2.5 rounded-xl border border-line bg-surface px-4 py-3 text-sm text-muted">
      <Lock className="mt-0.5 size-4 shrink-0 text-faint" />
      <span>
        {all ? t("catalog.protected.all") : t("catalog.protected.some", { count: locked.length, total: songs.length })}{" "}
        {drm ? t("catalog.protected.drm") : t("catalog.protected.other")}
      </span>
    </p>
  );
}
