import { useQuery } from "@tanstack/react-query";
import { Globe, Library as LibraryIcon, Search } from "lucide-react";
import { useDeferredValue } from "react";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { api } from "../api/client";
import { TrackList } from "../components/TrackList";
import { Cover, Empty, LoadError, Spinner, Tabs } from "../components/ui";
import { PlaylistsTab } from "./Playlists";

type Tab = "playlists" | "songs" | "albums" | "artists";
const TABS: Tab[] = ["playlists", "songs", "albums", "artists"];

export function LibraryPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const tab = TABS.includes(params.get("tab") as Tab) ? (params.get("tab") as Tab) : "playlists";
  const q = params.get("q") ?? "";
  const sort = params.get("sort") ?? "recent";
  const search = useDeferredValue(q.trim());
  const update = (k: string, v: string) => {
    const p = new URLSearchParams(params);
    if (v) p.set(k, v);
    else p.delete(k);
    setParams(p, { replace: true });
  };

  return (
    <div>
      <h1 className="mb-5 text-3xl font-extrabold md:text-4xl">{t("nav.library")}</h1>
      <div className="relative mb-4">
        <Search className="pointer-events-none absolute top-1/2 left-3.5 size-5 -translate-y-1/2 text-faint" />
        <input
          type="search"
          className="field rounded-full py-2.5 pl-11 text-base"
          placeholder={t("library.searchPlaceholder")}
          value={q}
          onChange={(e) => update("q", e.target.value)}
          aria-label={t("library.searchPlaceholder")}
        />
      </div>
      {search && (
        <Link
          to={`/search?q=${encodeURIComponent(search)}`}
          className="mb-4 -mt-1 inline-flex items-center gap-2 text-sm text-muted hover:text-ink"
        >
          <Globe className="size-4 text-accent" /> {t("catalog.searchThere", { q: search })}
        </Link>
      )}
      <div className="mb-5 flex flex-wrap items-center justify-between gap-3">
        <Tabs<Tab>
          value={tab}
          onChange={(v) => update("tab", v === "playlists" ? "" : v)}
          items={[
            { value: "playlists", label: t("nav.playlists") },
            { value: "songs", label: t("library.songs") },
            { value: "albums", label: t("library.albums") },
            { value: "artists", label: t("library.artists") },
          ]}
        />
        {tab === "songs" && (
          <select
            className="field w-auto rounded-full py-1.5"
            value={sort}
            onChange={(e) => update("sort", e.target.value === "recent" ? "" : e.target.value)}
            aria-label={t("library.sort")}
          >
                        {["recent", "title", "artist", "album", "plays"].map((s) => (
              <option key={s} value={s}>
                {t(`library.sortBy.${s}`)}
              </option>
            ))}
          </select>
        )}
      </div>
      {tab === "playlists" && <PlaylistsTab search={search} />}
      {tab === "songs" && <Songs search={search} sort={sort} />}
      {tab === "albums" && <Albums search={search} />}
      {tab === "artists" && <Artists search={search} />}
    </div>
  );
}

function Songs({ search, sort }: { search: string; sort: string }) {
  const { t } = useTranslation();
  const { data, isPending, error } = useQuery({
    queryKey: ["tracks", { search, sort }],
    queryFn: () => api.tracks({ search, sort }),
    placeholderData: (prev) => prev,
  });
  if (isPending) return <Spinner className="text-accent" />;
  if (!data) return <LoadError error={error} />;
  if (!data.tracks.length) {
    return (
      <Empty
        icon={<LibraryIcon className="size-7" />}
        title={search ? t("library.noResults", { q: search }) : t("library.emptyTitle")}
        text={search ? undefined : t("library.emptyText")}
        action={!search && <Link to="/import" className="btn btn-primary">{t("nav.import")}</Link>}
      />
    );
  }
  return (
    <>
      <p className="mb-2 text-sm text-muted">{t("track.count", { count: data.total })}</p>
      <TrackList rows={data.tracks.map((tr) => ({ key: tr.id, track: tr }))} context={{ label: t("nav.library"), href: "/library?tab=songs" }} />
    </>
  );
}

const match = (s: string, q: string) => s.toLowerCase().includes(q.toLowerCase());

function Albums({ search }: { search: string }) {
  const { t } = useTranslation();
  const { data, error } = useQuery({ queryKey: ["albums"], queryFn: api.albums });
  if (!data && error) return <LoadError error={error} />;
  const list = (data ?? []).filter((a) => !search || match(a.name, search) || match(a.artist ?? "", search));
  if (data && list.length === 0) return <p className="text-sm text-muted">{t("library.noResults", { q: search })}</p>;
  return (
    <div className="grid grid-cols-2 gap-x-4 gap-y-5 sm:grid-cols-3 lg:grid-cols-5">
      {list.map((a) => (
        <Link
          key={`${a.name}\n${a.artist}`}
          to={`/album?name=${encodeURIComponent(a.name)}&artist=${encodeURIComponent(a.artist ?? "")}`}
          className="group block min-w-0"
        >
          <Cover trackId={a.coverTrack || null} className="aspect-square w-full rounded-xl transition-transform group-hover:-translate-y-0.5" />
          <div className="mt-2 truncate font-semibold">{a.name}</div>
          <div className="truncate text-sm text-muted">{a.artist}</div>
        </Link>
      ))}
    </div>
  );
}

function Artists({ search }: { search: string }) {
  const { t } = useTranslation();
  const { data, error } = useQuery({ queryKey: ["artists"], queryFn: api.artists });
  if (!data && error) return <LoadError error={error} />;
  const list = (data ?? []).filter((a) => !search || match(a.name, search));
  if (data && list.length === 0) return <p className="text-sm text-muted">{t("library.noResults", { q: search })}</p>;
  return (
    <ul className="grid gap-1 sm:grid-cols-2 lg:grid-cols-3">
      {list.map((a) => (
        <li key={a.name}>
          <Link to={`/artist?name=${encodeURIComponent(a.name)}`} className="flex items-center gap-3 rounded-xl p-2 hover:bg-surface">
            <Cover trackId={a.coverTrack || null} className="size-14 rounded-full" />
            <span className="min-w-0">
              <span className="block truncate font-semibold">{a.name}</span>
              <span className="block text-sm text-muted">{t("track.count", { count: a.tracks })}</span>
            </span>
          </Link>
        </li>
      ))}
    </ul>
  );
}
