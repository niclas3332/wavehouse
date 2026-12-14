import { useQuery } from "@tanstack/react-query";
import clsx from "clsx";
import { ChartNoAxesColumn } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { api } from "../api/client";
import type { StatsRange, TrackCount } from "../api/types";
import { Bars } from "../components/Bars";
import { Cover, Empty, PageTitle, Spinner, Tabs } from "../components/ui";
import { errorText } from "../i18n";
import { buckets } from "../lib/buckets";
import { longDuration } from "../lib/format";
import { usePlayer } from "../player/store";

const RANGES: StatsRange[] = ["4w", "6m", "all"];

/** The listening of the signed-in user. */
export function StatsPage() {
  const { t, i18n } = useTranslation();
  const [params, setParams] = useSearchParams();
  const range = (RANGES as string[]).includes(params.get("range") ?? "") ? (params.get("range") as StatsRange) : "4w";
  const { data, isPending, error } = useQuery({ queryKey: ["myStats", range], queryFn: () => api.myStats(range) });
  const time = (ms: number) => {
    const d = longDuration(ms);
    return d.h > 0 ? t("time.hm", d) : t("time.m", d);
  };
  return (
    <div>
      <PageTitle sub={t("stats.sub")}>{t("stats.title")}</PageTitle>
      <div className="mb-8">
        <Tabs<StatsRange>
          value={range}
          onChange={(v) => setParams(v === "4w" ? {} : { range: v }, { replace: true })}
          items={RANGES.map((r) => ({ value: r, label: t(`stats.range.${r}`) }))}
        />
      </div>
      {isPending ? (
        <Spinner className="text-accent" />
      ) : error ? (
        <p className="text-sm text-coral">{errorText(error)}</p>
      ) : data.plays === 0 && data.skipped.length === 0 ? (
        <Empty icon={<ChartNoAxesColumn className="size-7" />} title={t("stats.emptyTitle")} text={t("stats.emptyText")} />
      ) : (
        <div className="space-y-12">
          <section className="flex flex-wrap gap-x-14 gap-y-6">
            <div>
              <div className="font-display text-5xl font-extrabold tracking-[-0.03em] md:text-6xl">{time(data.ms)}</div>
              <div className="mt-1 text-sm text-muted">{t("stats.listened")}</div>
            </div>
            <div>
              <div className="font-display text-5xl font-extrabold tracking-[-0.03em] tabular-nums md:text-6xl">
                {data.plays.toLocaleString(i18n.language)}
              </div>
              <div className="mt-1 text-sm text-muted">{t("stats.playsLabel", { count: data.plays })}</div>
            </div>
          </section>
          <section>
            <h2 className="mb-4 text-xl font-bold">{t(`stats.per.${range}`)}</h2>
            <Bars
              label={t(`stats.per.${range}`)}
              items={buckets(data.days, range).map((b) => {
                const label =
                  range === "all"
                    ? b.start.toLocaleDateString(i18n.language, { month: "short", year: "2-digit" })
                    : b.start.toLocaleDateString(i18n.language, { day: "numeric", month: "short" });
                return { key: b.key, label, value: b.ms, title: `${label}: ${time(b.ms)}` };
              })}
            />
          </section>
          <div className="grid gap-12 lg:grid-cols-[3fr_2fr]">
            <section>
              <h2 className="mb-3 text-xl font-bold">{t("stats.topSongs")}</h2>
              <Ranked items={data.topTracks} unit={(n) => t("stats.plays", { count: n })} />
            </section>
            <section>
              <h2 className="mb-3 text-xl font-bold">{t("stats.topArtists")}</h2>
              <ol className="space-y-1">
                {data.topArtists.map((a, i) => (
                  <li key={a.artist} className="flex items-baseline gap-3 rounded-lg px-2 py-1.5 hover:bg-surface">
                    <span className="w-6 text-right text-sm text-faint tabular-nums">{i + 1}</span>
                    <Link to={`/artist?name=${encodeURIComponent(a.artist)}`} className="min-w-0 flex-1 truncate font-medium hover:underline">
                      {a.artist}
                    </Link>
                    <span className="shrink-0 text-sm text-muted tabular-nums">{t("stats.plays", { count: a.count })}</span>
                  </li>
                ))}
              </ol>
            </section>
          </div>
          {data.skipped.length > 0 && (
            <section>
              <h2 className="mb-1 text-xl font-bold">{t("stats.skipped")}</h2>
              <p className="mb-3 text-sm text-muted">{t("stats.skippedText")}</p>
              <Ranked items={data.skipped} unit={(n) => t("stats.skips", { count: n })} />
            </section>
          )}
        </div>
      )}
    </div>
  );
}

/** Songs in order of their count; a click plays the list from there. */
export function Ranked({ items, unit }: { items: TrackCount[]; unit: (n: number) => string }) {
  const { t } = useTranslation();
  const current = usePlayer((s) => s.queue[s.index]?.id);
  const tracks = items.map((x) => x.track);
  return (
    <ol className="space-y-0.5">
      {items.map((x, i) => (
        <li key={x.track.id} className="flex items-center gap-3 rounded-lg px-2 py-1.5 hover:bg-surface">
          <span className="w-6 text-right text-sm text-faint tabular-nums">{i + 1}</span>
          <button
            className="flex min-w-0 flex-1 items-center gap-3 text-left"
            onClick={() => usePlayer.getState().play(tracks, i, { label: t("stats.title"), href: "/stats" })}
          >
            <Cover trackId={x.track.hasCover ? x.track.id : null} className="size-10 shrink-0 rounded" />
            <span className="min-w-0">
              <span className={clsx("block truncate font-medium", current === x.track.id && "text-accent")}>{x.track.title}</span>
              <span className="block truncate text-sm text-muted">{x.track.artist}</span>
            </span>
          </button>
          <span className="shrink-0 text-sm text-muted tabular-nums">{unit(x.count)}</span>
        </li>
      ))}
    </ol>
  );
}
