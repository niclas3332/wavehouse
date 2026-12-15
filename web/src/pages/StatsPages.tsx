import { useQuery } from "@tanstack/react-query";
import clsx from "clsx";
import { ChevronLeft, ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams, useSearchParams } from "react-router";
import { api } from "../api/client";
import type { StatsRange } from "../api/types";
import { Bars } from "../components/Bars";
import { Cover, Spinner, Tabs } from "../components/ui";
import { errorText } from "../i18n";
import { buckets } from "../lib/buckets";
import { usePlayer } from "../player/store";
import { NotFound } from "./NotFound";
import { HourBars, RANGES, Ranked, useListenTime } from "./Stats";

const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

/** A YYYY-MM-DD date as a local Date (null if it is no real date). */
function parseDate(s: string): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s);
  if (!m) return null;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  return iso(d) === s ? d : null;
}

/** Day cells: 5 steps of the accent color by listening time. */
const LEVELS = ["bg-accent/25", "bg-accent/40", "bg-accent/60", "bg-accent/80", "bg-accent text-night"];

/** Step 1–5 of a day: by its rank among all days with plays (fifths), so one
 * long day does not make all others look empty. */
function levelOf(sorted: number[], ms: number): number {
  let lo = 0; // first index with a value >= ms (equal days get the same step)
  let hi = sorted.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (sorted[mid] < ms) lo = mid + 1;
    else hi = mid;
  }
  return Math.min(5, Math.floor((lo / sorted.length) * 5) + 1);
}

/** Small link above a page title, back to where the page belongs. */
function Kicker({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="inline-flex cursor-pointer items-center gap-1 text-sm font-medium text-muted hover:text-ink">
      <ChevronLeft className="-ml-1 size-4" /> {children}
    </Link>
  );
}

/** Big numbers: listening time and plays. */
function Figures({ ms, plays }: { ms: number; plays: number }) {
  const { t, i18n } = useTranslation();
  const time = useListenTime();
  return (
    <div className="flex flex-wrap gap-x-14 gap-y-6">
      <div>
        <div className="font-display text-5xl font-extrabold tracking-[-0.03em] md:text-6xl">{time(ms)}</div>
        <div className="mt-1 text-sm text-muted">{t("stats.listened")}</div>
      </div>
      <div>
        <div className="font-display text-5xl font-extrabold tracking-[-0.03em] tabular-nums md:text-6xl">
          {plays.toLocaleString(i18n.language)}
        </div>
        <div className="mt-1 text-sm text-muted">{t("stats.playsLabel", { count: plays })}</div>
      </div>
    </div>
  );
}

/** Previous / next arrow; disabled at the end of the range. */
function Arrow({ dir, label, onClick, disabled }: { dir: "prev" | "next"; label: string; onClick: () => void; disabled?: boolean }) {
  return (
    <button className="icon-btn cursor-pointer" aria-label={label} title={label} disabled={disabled} onClick={onClick}>
      {dir === "prev" ? <ChevronLeft className="size-5" /> : <ChevronRight className="size-5" />}
    </button>
  );
}

/** 12 month grids of one year; each day is colored by its listening time. */
export function StatsCalendarPage() {
  const { t, i18n } = useTranslation();
  const [params, setParams] = useSearchParams();
  const thisYear = new Date().getFullYear();
  const year = Number(params.get("year")) || thisYear;
  const { data, isPending, error } = useQuery({ queryKey: ["myStats", "calendar", year], queryFn: () => api.myCalendar(year) });
  const time = useListenTime();
  const go = (y: number) => setParams(y === thisYear ? {} : { year: String(y) }, { replace: true });
  const byDate = new Map((data?.days ?? []).map((d) => [d.date, d]));
  const sorted = (data?.days ?? []).map((d) => d.ms).sort((a, b) => a - b);
  const weekdays = Array.from({ length: 7 }, (_, i) => new Date(2024, 0, 1 + i).toLocaleDateString(i18n.language, { weekday: "narrow" }));
  return (
    <div>
      <Kicker to="/stats">{t("stats.title")}</Kicker>
      <h1 className="mt-1 mb-4 text-3xl font-extrabold md:text-4xl">{t("stats.calendar")}</h1>
      <div className="mb-8 flex items-center gap-2">
        <Arrow dir="prev" label={t("stats.previousYear")} disabled={year <= 2000} onClick={() => go(year - 1)} />
        <span className="min-w-14 text-center text-xl font-bold tabular-nums">{year}</span>
        <Arrow dir="next" label={t("stats.nextYear")} disabled={year >= thisYear} onClick={() => go(year + 1)} />
      </div>
      {isPending ? (
        <Spinner className="text-accent" />
      ) : error ? (
        <p className="text-sm text-coral">{errorText(error)}</p>
      ) : (
        <div className="grid grid-cols-1 gap-x-10 gap-y-8 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
          {Array.from({ length: 12 }, (_, m) => {
            const first = new Date(year, m, 1);
            const blanks = (first.getDay() + 6) % 7; // Monday first
            const count = new Date(year, m + 1, 0).getDate();
            return (
              <section key={m} className="max-w-80">
                <h2 className="mb-2 font-bold">{first.toLocaleDateString(i18n.language, { month: "long" })}</h2>
                <div className="grid grid-cols-7 gap-1 text-center text-[11px]">
                  {weekdays.map((w, i) => (
                    <span key={i} className="text-faint">
                      {w}
                    </span>
                  ))}
                  {Array.from({ length: blanks }, (_, i) => (
                    <span key={`b${i}`} />
                  ))}
                  {Array.from({ length: count }, (_, i) => {
                    const date = new Date(year, m, i + 1);
                    const day = byDate.get(iso(date));
                    const cell = "flex aspect-square items-center justify-center rounded-md tabular-nums";
                    if (!day) {
                      return (
                        <span key={i} className={clsx(cell, "bg-surface text-faint")}>
                          {i + 1}
                        </span>
                      );
                    }
                    const level = levelOf(sorted, day.ms);
                    const label = `${date.toLocaleDateString(i18n.language, { dateStyle: "medium" })}: ${time(day.ms)}`;
                    return (
                      <Link
                        key={i}
                        to={`/stats/day/${day.date}`}
                        title={label}
                        aria-label={label}
                        className={clsx(cell, LEVELS[level - 1], "cursor-pointer font-semibold transition-shadow hover:ring-2 hover:ring-ink/70")}
                      >
                        {i + 1}
                      </Link>
                    );
                  })}
                </div>
              </section>
            );
          })}
        </div>
      )}
    </div>
  );
}

/** All plays of one day in time order. */
export function StatsDayPage() {
  const { t, i18n } = useTranslation();
  const { date = "" } = useParams();
  const day = parseDate(date);
  const { data, isPending, error } = useQuery({
    queryKey: ["myStats", "day", date],
    queryFn: () => api.myDay(date),
    enabled: !!day,
  });
  const current = usePlayer((s) => s.queue[s.index]?.id);
  if (!day) return <NotFound />;
  const shift = (n: number) => iso(new Date(day.getFullYear(), day.getMonth(), day.getDate() + n));
  const isToday = date >= iso(new Date());
  const medium = day.toLocaleDateString(i18n.language, { dateStyle: "medium" });
  const tracks = data?.items.map((x) => x.track) ?? [];
  return (
    <div>
      <Kicker to={`/stats/calendar?year=${day.getFullYear()}`}>{t("stats.calendar")}</Kicker>
      <div className="mt-1 mb-8 flex items-center gap-1">
        <Link to={`/stats/day/${shift(-1)}`} className="icon-btn cursor-pointer" aria-label={t("stats.previousDay")} title={t("stats.previousDay")}>
          <ChevronLeft className="size-5" />
        </Link>
        <h1 className="min-w-0 text-2xl font-extrabold md:text-4xl">
          {day.toLocaleDateString(i18n.language, { weekday: "long", day: "numeric", month: "long", year: "numeric" })}
        </h1>
        {isToday ? (
          <span className="icon-btn opacity-40" aria-hidden>
            <ChevronRight className="size-5" />
          </span>
        ) : (
          <Link to={`/stats/day/${shift(1)}`} className="icon-btn cursor-pointer" aria-label={t("stats.nextDay")} title={t("stats.nextDay")}>
            <ChevronRight className="size-5" />
          </Link>
        )}
      </div>
      {isPending ? (
        <Spinner className="text-accent" />
      ) : error ? (
        <p className="text-sm text-coral">{errorText(error)}</p>
      ) : (
        <div className="space-y-12">
          <Figures ms={data.ms} plays={data.plays} />
          {data.items.length === 0 ? (
            <p className="text-sm text-muted">{t("stats.dayEmpty")}</p>
          ) : (
            <>
              <section>
                <h2 className="mb-4 text-xl font-bold">{t("stats.byHour")}</h2>
                <HourBars hours={data.hours} />
              </section>
              <section>
                <h2 className="mb-3 text-xl font-bold">{t("stats.dayList")}</h2>
                <ol className="space-y-0.5">
                  {data.items.map((x, i) => (
                    <li key={i} className="flex items-center gap-3 px-2 py-1.5">
                      <span className="min-w-12 shrink-0 text-sm whitespace-nowrap text-muted tabular-nums">
                        {new Date(x.startedAt).toLocaleTimeString(i18n.language, { hour: "2-digit", minute: "2-digit" })}
                      </span>
                      <button
                        className="group flex min-w-0 cursor-pointer items-center gap-3 text-left"
                        onClick={() =>
                          usePlayer.getState().play(tracks, i, { label: t("stats.dayContext", { date: medium }), href: `/stats/day/${date}` })
                        }
                      >
                        <Cover trackId={x.track.hasCover ? x.track.id : null} className="size-10 shrink-0 rounded" />
                        <span className="min-w-0">
                          <span className={clsx("block truncate font-medium group-hover:underline", current === x.track.id && "text-accent")}>
                            {x.track.title}
                          </span>
                          <span className="block truncate text-sm text-muted">{x.track.artist}</span>
                        </span>
                      </button>
                      {x.skipped && (
                        <span className="ml-auto shrink-0 rounded-full border border-line px-2 py-0.5 text-xs text-faint">{t("stats.skippedMark")}</span>
                      )}
                    </li>
                  ))}
                </ol>
              </section>
            </>
          )}
        </div>
      )}
    </div>
  );
}

/** The listening of one artist. */
export function StatsArtistPage() {
  const { t, i18n } = useTranslation();
  const [params, setParams] = useSearchParams();
  const name = params.get("name") ?? "";
  const range = (RANGES as string[]).includes(params.get("range") ?? "") ? (params.get("range") as StatsRange) : "4w";
  const { data, isPending, error } = useQuery({
    queryKey: ["myStats", "artist", name, range],
    queryFn: () => api.myArtist(name, range),
    enabled: name.trim() !== "",
  });
  const time = useListenTime();
  if (name.trim() === "") return <NotFound />;
  const date = (s: string) => new Date(s).toLocaleDateString(i18n.language, { dateStyle: "medium" });
  return (
    <div>
      <Kicker to="/stats">{t("stats.title")}</Kicker>
      <h1 className="mt-1 text-4xl leading-[0.95] font-extrabold tracking-[-0.03em] break-words md:text-6xl">{name}</h1>
      <Link to={`/artist?name=${encodeURIComponent(name)}`} className="mt-3 inline-block cursor-pointer text-sm font-semibold text-muted hover:text-ink hover:underline">
        {t("stats.artistPage")}
      </Link>
      <div className="mt-6 mb-8">
        <Tabs<StatsRange>
          value={range}
          onChange={(v) => setParams(v === "4w" ? { name } : { name, range: v }, { replace: true })}
          items={RANGES.map((r) => ({ value: r, label: t(`stats.range.${r}`) }))}
        />
      </div>
      {isPending ? (
        <Spinner className="text-accent" />
      ) : error ? (
        <p className="text-sm text-coral">{errorText(error)}</p>
      ) : (
        <div className="space-y-12">
          <section>
            <Figures ms={data.ms} plays={data.plays} />
            {data.firstAt && data.lastAt && (
              <p className="mt-4 flex flex-wrap gap-x-6 gap-y-1 text-sm text-muted">
                <span>{t("stats.firstAt", { date: date(data.firstAt) })}</span>
                <span>{t("stats.lastAt", { date: date(data.lastAt) })}</span>
              </p>
            )}
          </section>
          {data.ms === 0 && data.plays === 0 ? (
            <p className="text-sm text-muted">{t("stats.artistEmpty")}</p>
          ) : (
            <>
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
              {data.topTracks.length > 0 && (
                <section>
                  <h2 className="mb-3 text-xl font-bold">{t("stats.topSongs")}</h2>
                  <Ranked items={data.topTracks} unit={(n) => t("stats.plays", { count: n })} />
                </section>
              )}
            </>
          )}
        </div>
      )}
    </div>
  );
}
