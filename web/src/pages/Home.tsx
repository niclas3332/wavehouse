import { useQuery } from "@tanstack/react-query";
import { Import, Upload } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api } from "../api/client";
import type { Playlist } from "../api/types";
import { TrackList } from "../components/TrackList";
import { Cover, Empty } from "../components/ui";
import { bytes, longDuration } from "../lib/format";
import { useUser } from "../lib/session";

export function Home() {
  const { t, i18n } = useTranslation();
  const user = useUser();
  const { data: stats } = useQuery({ queryKey: ["stats"], queryFn: api.stats });
  const { data: playlists } = useQuery({ queryKey: ["playlists"], queryFn: api.playlists });
  const { data: recent } = useQuery({ queryKey: ["tracks", "recent"], queryFn: () => api.tracks({ sort: "recent", limit: 30 }) });
  const len = longDuration(stats?.durationMs ?? 0);
  const hour = new Date().getHours();
  const greeting = hour < 5 ? "night" : hour < 12 ? "morning" : hour < 18 ? "day" : "evening";

  return (
    <div>
      <h1 className="text-3xl font-extrabold md:text-5xl">{t(`home.greeting.${greeting}`, { name: user?.username })}</h1>
      {stats && stats.tracks > 0 && (
        <p className="mt-2 text-sm text-muted">
          {t("home.stats", {
            count: stats.tracks,
            size: bytes(stats.sizeBytes, i18n.language),
            length: len.h > 0 ? t("time.hm", len) : t("time.m", len),
          })}
          {stats.pending > 0 && <> · {t("home.pending", { count: stats.pending })}</>}
          {stats.needsReview > 0 && (
            <>
              {" · "}
              <Link to="/downloads?tab=review" className="font-semibold text-accent hover:underline">
                {t("home.review", { count: stats.needsReview })}
              </Link>
            </>
          )}
        </p>
      )}

      {stats?.tracks === 0 && (playlists?.length ?? 0) === 0 && (
        <div className="mt-8">
          <Empty
            icon={<Import className="size-7" />}
            title={t("home.emptyTitle")}
            text={t("home.emptyText")}
            action={
              <div className="flex flex-wrap gap-2">
                <Link to="/import" className="btn btn-primary">
                  <Import className="size-4" /> {t("nav.import")}
                </Link>
                <Link to="/upload" className="btn btn-outline">
                  <Upload className="size-4" /> {t("nav.upload")}
                </Link>
              </div>
            }
          />
        </div>
      )}

      {!!playlists?.length && (
        <section className="mt-8">
          <div className="mb-3 flex items-baseline justify-between">
            <h2 className="text-xl font-bold">{t("nav.playlists")}</h2>
            <Link to="/library?tab=playlists" className="text-sm font-semibold text-muted hover:text-ink">
              {t("common.showAll")}
            </Link>
          </div>
          <div className="grid grid-cols-2 gap-x-4 gap-y-5 sm:grid-cols-3 lg:grid-cols-5">
            {playlists.slice(0, 10).map((p) => (
              <PlaylistTile key={p.id} p={p} />
            ))}
          </div>
        </section>
      )}

      {!!recent?.tracks.length && (
        <section className="mt-10">
          <h2 className="mb-2 text-xl font-bold">{t("home.recent")}</h2>
          <TrackList
            rows={recent.tracks.map((tr) => ({ key: tr.id, track: tr }))}
            context={{ label: t("home.recent"), href: "/library?tab=songs" }}
          />
        </section>
      )}
    </div>
  );
}

export function PlaylistTile({ p }: { p: Playlist }) {
  const { t } = useTranslation();
  const pending = p.itemCount - p.readyCount;
  return (
    <Link to={`/playlist/${p.id}`} className="group block min-w-0">
      <Cover
        trackId={p.coverTrackId}
        src={p.coverTrackId ? null : p.imageUrl}
        className="aspect-square w-full rounded-xl transition-transform group-hover:-translate-y-0.5"
      />
      <div className="mt-2 truncate font-semibold">{p.name}</div>
      <div className="truncate text-sm text-muted">
        {t(`source.${p.source}`)} · {t("track.count", { count: p.itemCount })}
        {pending > 0 && <span className="text-accent"> · {t("playlist.pendingShort", { count: pending })}</span>}
      </div>
    </Link>
  );
}
