import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import clsx from "clsx";
import { Search as SearchIcon, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { api } from "../api/client";
import { SERVICES, type CatalogAlbum, type CatalogArtist, type CatalogKind, type CatalogSong, type Service } from "../api/types";
import { AlbumCard, ArtistCard, CatalogSongList, HiddenNote, ServiceDot, SlowHint, useVisible } from "../components/catalog";
import { TrackList } from "../components/TrackList";
import { Empty, PageTitle, Spinner, Tabs } from "../components/ui";
import { errorText } from "../i18n";

type Scope = "all" | Service;

/** What a service offers in the search. */
const OFFERS: Record<Service, CatalogKind[]> = {
  youtube: ["songs", "albums", "artists", "playlists"],
  soundcloud: ["songs", "albums", "artists", "playlists"],
  bandcamp: ["songs", "albums", "artists"],
};

/** Search the library and the music services; preview and add songs. */
export function SearchPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const scope = (SERVICES as string[]).includes(params.get("in") ?? "") ? (params.get("in") as Service) : "all";
  let kind = (params.get("type") as CatalogKind) || "songs";
  if (scope !== "all" && !OFFERS[scope].includes(kind)) kind = "songs";
  const [term, setTerm] = useState(q.trim());
  // one request per pause in typing, not per key
  useEffect(() => {
    const id = setTimeout(() => setTerm(q.trim()), 400);
    return () => clearTimeout(id);
  }, [q]);
  const input = useRef<HTMLInputElement>(null);
  const update = (values: Record<string, string>) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(values)) {
      if (v) p.set(k, v);
      else p.delete(k);
    }
    setParams(p, { replace: true });
  };
  const kinds: CatalogKind[] = scope === "all" ? ["songs", "albums", "artists", "playlists"] : OFFERS[scope];

  return (
    <div>
      <PageTitle sub={t("catalog.sub")}>{t("nav.search")}</PageTitle>
      <div className="relative mb-4">
        <SearchIcon className="pointer-events-none absolute top-1/2 left-4 size-5 -translate-y-1/2 text-faint" />
        <input
          ref={input}
          type="text"
          role="searchbox"
          enterKeyHint="search"
          className="field rounded-full py-3 pr-12 pl-12 text-base"
          placeholder={t("catalog.placeholder")}
          value={q}
          onChange={(e) => update({ q: e.target.value })}
          onKeyDown={(e) => e.key === "Enter" && setTerm(q.trim())}
          aria-label={t("catalog.placeholder")}
          autoFocus
        />
        {q && (
          <button
            className="icon-btn absolute top-1/2 right-1.5 -translate-y-1/2"
            aria-label={t("common.clear")}
            onClick={() => {
              update({ q: "" });
              input.current?.focus();
            }}
          >
            <X className="size-4" />
          </button>
        )}
      </div>
      <div className="mb-3 flex flex-wrap gap-2" role="radiogroup" aria-label={t("catalog.where")}>
        {(["all", ...SERVICES] as Scope[]).map((s) => (
          <button
            key={s}
            role="radio"
            aria-checked={scope === s}
            className={clsx(
              "inline-flex items-center gap-2 rounded-full border px-3.5 py-1.5 text-sm font-medium transition-colors",
              scope === s ? "border-accent/60 bg-accent/15 text-ink" : "border-line text-muted hover:text-ink",
            )}
            onClick={() => update({ in: s === "all" ? "" : s })}
          >
            {s !== "all" && <ServiceDot service={s} />}
            {s === "all" ? t("catalog.everywhere") : t(`service.${s}`)}
          </button>
        ))}
      </div>
      <div className="mb-6">
        <Tabs<CatalogKind>
          value={kind}
          onChange={(v) => update({ type: v === "songs" ? "" : v })}
          items={kinds.map((k) => ({ value: k, label: t(`catalog.${k}`) }))}
        />
      </div>
      {!term ? (
        <Empty icon={<SearchIcon className="size-7" />} title={t("catalog.startTitle")} text={t("catalog.startText")} />
      ) : scope === "all" ? (
        <div className="space-y-10">
          {kind === "songs" && <LibraryHits term={term} />}
          {SERVICES.filter((s) => OFFERS[s].includes(kind)).map((s) => (
            <section key={s}>
              <div className="mb-3 flex items-center justify-between gap-3">
                <h2 className="text-xl font-bold">{t(`service.${s}`)}</h2>
                <button className="btn btn-ghost py-1 text-sm text-muted" onClick={() => update({ in: s })}>
                  {t("common.showAll")}
                </button>
              </div>
              <Results service={s} kind={kind} term={term} max={kind === "songs" ? 5 : 6} />
            </section>
          ))}
        </div>
      ) : (
        <Results service={scope} kind={kind} term={term} endless />
      )}
    </div>
  );
}

/** Songs of the own library that match (only in "everywhere"). */
function LibraryHits({ term }: { term: string }) {
  const { t } = useTranslation();
  const { data } = useQuery({
    queryKey: ["tracks", "search-hits", term],
    queryFn: () => api.tracks({ search: term, limit: 5 }),
    placeholderData: (prev) => prev,
  });
  if (!data?.tracks.length) return null;
  return (
    <section>
      <h2 className="mb-3 text-xl font-bold">{t("catalog.inYourLibrary")}</h2>
      <TrackList
        rows={data.tracks.map((tr) => ({ key: tr.id, track: tr }))}
        context={{ label: t("nav.library"), href: `/library?tab=songs&q=${encodeURIComponent(term)}` }}
      />
    </section>
  );
}

/** Entries of all pages, without repeats (a service may send one again on a later page). */
function uniq<T>(list: T[], key: (x: T) => string): T[] {
  const seen = new Set<string>();
  return list.filter((x) => !seen.has(key(x)) && !!seen.add(key(x)));
}

/** Results of one service; endless: the next page loads when the end of the list comes into view. */
function Results({ service, kind, term, max, endless }: { service: Service; kind: CatalogKind; term: string; max?: number; endless?: boolean }) {
  const { t } = useTranslation();
  const { data: paged, isPending, isFetching, error, refetch, hasNextPage, fetchNextPage, isFetchingNextPage, isFetchNextPageError } =
    useInfiniteQuery({
      queryKey: ["catalog", service, kind, term],
      queryFn: ({ pageParam }) => api.catalogSearch(service, kind, term, pageParam),
      initialPageParam: "",
      getNextPageParam: (last) => last.next || undefined,
      staleTime: 10 * 60_000,
      retry: 1,
    });
  const pages = paged?.pages ?? [];
  const data = paged && {
    songs: uniq(pages.flatMap((p) => p.songs ?? []), (x: CatalogSong) => x.ref),
    albums: uniq(pages.flatMap((p) => p.albums ?? []), (x: CatalogAlbum) => x.id),
    artists: uniq(pages.flatMap((p) => p.artists ?? []), (x: CatalogArtist) => x.id),
    playlists: uniq(pages.flatMap((p) => p.playlists ?? []), (x: CatalogAlbum) => x.id),
  };
  const visible = useVisible(data?.songs, data?.albums);
  if (isPending)
    return (
      <div className="flex items-center gap-3 py-4 text-sm text-muted">
        <Spinner className="text-accent" />
        <SlowHint />
      </div>
    );
  if (!data)
    return (
      <p className="text-sm text-coral">
        {errorText(error)}{" "}
        <button className="underline" onClick={() => void refetch()} disabled={isFetching}>
          {t("common.retry")}
        </button>
      </p>
    );
    const songs = visible.songs.slice(0, max);
    const albums = visible.albums.slice(0, max);
    const artists = data.artists.slice(0, max);
    const playlists = data.playlists.slice(0, max);
    const note = <HiddenNote songs={visible.hiddenSongs} albums={visible.hiddenAlbums} />;
    const empty = !songs.length && !albums.length && !artists.length && !playlists.length;
    if (empty)
      return (
        <>
          {note}
          <p className="text-sm text-muted">{t("catalog.noResults", { q: term })}</p>
        </>
      );
    return (
      <>
        {note}
            {songs.length > 0 && <CatalogSongList songs={songs} />}
            {albums.length > 0 && (
        <div className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-3 lg:grid-cols-6">
          {albums.map((a) => (
            <AlbumCard key={a.id} album={a} />
          ))}
        </div>
      )}
      {artists.length > 0 && (
        <div className="grid grid-cols-3 gap-x-4 gap-y-6 sm:grid-cols-4 lg:grid-cols-6">
          {artists.map((a) => (
            <ArtistCard key={a.id} artist={a} />
          ))}
        </div>
      )}
      {playlists.length > 0 && (
        <div className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-3 lg:grid-cols-6">
          {playlists.map((a) => (
            <AlbumCard key={a.id} album={a} />
          ))}
        </div>
      )}
      {endless &&
        (isFetchNextPageError ? (
          <p className="py-6 text-sm text-coral">
            {t("catalog.moreFailed")}{" "}
            <button className="cursor-pointer underline" onClick={() => void fetchNextPage()}>
              {t("common.retry")}
            </button>
          </p>
        ) : (
          hasNextPage && <LoadMore loading={isFetchingNextPage} onMore={() => !isFetchingNextPage && void fetchNextPage()} />
        ))}
    </>
  );
}

/** Marks the end of a list; when it comes near the visible area, onMore loads the next page. */
function LoadMore({ loading, onMore }: { loading: boolean; onMore: () => void }) {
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
