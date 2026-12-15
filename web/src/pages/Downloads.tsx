import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import clsx from "clsx";
import { ArrowLeftRight, CircleCheck, ExternalLink, RotateCcw, Search, SkipForward } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { api } from "../api/client";
import { SERVICES, type Candidate, type ExternalItem, type Service } from "../api/types";
import { ServiceBadge } from "../components/catalog";
import { PauseBanner } from "../components/PauseBanner";
import { Cover, Empty, PageTitle, Spinner, StatusDot, Tabs } from "../components/ui";
import { errorText } from "../i18n";
import { dateTime, duration } from "../lib/format";
import { toastError } from "../lib/toast";

type Tab = "active" | "review" | "failed" | "done";

export function Downloads() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const { data } = useQuery({ queryKey: ["downloads"], queryFn: api.downloads, refetchInterval: 30_000 });
  const { data: review } = useQuery({ queryKey: ["review"], queryFn: api.review });
  const tab = (params.get("tab") as Tab) || (review?.length ? "review" : "active");
  return (
    <div>
      <PageTitle sub={t("downloads.sub")}>{t("nav.downloads")}</PageTitle>
      <PauseBanner />
      <div className="mb-5">
        <Tabs<Tab>
          value={tab}
          onChange={(v) => setParams({ tab: v }, { replace: true })}
          items={[
            { value: "active", label: t("downloads.active"), count: data?.active.length },
            { value: "review", label: t("downloads.review"), count: review?.length },
            { value: "failed", label: t("downloads.failed"), count: data?.failed.length },
            { value: "done", label: t("downloads.done") },
          ]}
        />
      </div>
      {tab === "active" && <ActiveList items={data?.active} progress={data?.progress ?? {}} />}
      {tab === "review" && <ReviewList items={review} />}
      {tab === "failed" && <FailedList items={data?.failed} />}
      {tab === "done" && <DoneList items={data?.done} />}
    </div>
  );
}

function ItemHead({ it }: { it: ExternalItem }) {
  const { t } = useTranslation();
  return (
    <div className="flex min-w-0 flex-1 items-center gap-3">
      <Cover src={it.coverUrl || null} trackId={it.trackId || null} className="size-11 rounded-md" />
      <div className="min-w-0">
        <div className="truncate font-medium">{it.title}</div>
        <div className="truncate text-sm text-muted">
          {[it.artist, it.durationMs ? duration(it.durationMs) : ""].filter(Boolean).join(" · ")}
          {it.playlists && it.playlists.length > 0 && (
            <>
              {" · "}
              {it.playlists.slice(0, 2).map((p, i) => (
                <span key={p.id}>
                  {i > 0 && ", "}
                  <Link to={`/playlist/${p.id}`} className="hover:text-ink hover:underline">
                    {p.name}
                  </Link>
                </span>
              ))}
              {it.playlists.length > 2 && ` ${t("downloads.more", { count: it.playlists.length - 2 })}`}
            </>
          )}
        </div>
      </div>
    </div>
  );
}

function ActiveList({ items, progress }: { items?: ExternalItem[]; progress: Record<string, number> }) {
  const { t } = useTranslation();
  if (!items) return <Spinner className="text-accent" />;
  if (items.length === 0)
    return <Empty icon={<CircleCheck className="size-7" />} title={t("downloads.idleTitle")} text={t("downloads.idleText")} />;
  return (
    <ul className="space-y-1">
      {items.map((it) => {
        const p = it.mediaRef ? progress[it.mediaRef] : undefined;
        return (
          <li key={it.id} className="relative overflow-hidden rounded-xl bg-surface px-3 py-2">
            <div className="flex items-center gap-3">
              <ItemHead it={it} />
              <span className="flex shrink-0 items-center gap-2 text-sm text-muted" title={t(`status.${it.status}`)}>
                <StatusDot status={it.status} />
                {p !== undefined ? `${Math.round(p)} %` : <span className="max-md:hidden">{t(`status.${it.status}`)}</span>}
              </span>
            </div>
            {p !== undefined && (
              <div className="absolute inset-x-0 bottom-0 h-0.5 bg-line">
                <div className="h-full bg-accent transition-[width]" style={{ width: `${p}%` }} />
              </div>
            )}
            {it.error && <p className="mt-1 truncate text-xs text-coral">{t("downloads.retrying")}: {it.error}</p>}
          </li>
        );
      })}
    </ul>
  );
}

function useItemActions() {
  const qc = useQueryClient();
  const done = () => {
    void qc.invalidateQueries({ queryKey: ["review"] });
    void qc.invalidateQueries({ queryKey: ["downloads"] });
    void qc.invalidateQueries({ queryKey: ["stats"] });
  };
  const onError = (e: unknown) => toastError(errorText(e));
  return {
    choose: useMutation({ mutationFn: (v: { id: number; ref: string }) => api.itemChoose(v.id, v.ref), onSuccess: done, onError }),
        retry: useMutation({ mutationFn: (id: number) => api.itemRetry(id), onSuccess: done, onError }),
        retryAll: useMutation({ mutationFn: api.itemsRetryAll, onSuccess: done, onError }),
    skip: useMutation({ mutationFn: (id: number) => api.itemSkip(id), onSuccess: done, onError }),
  };
}

function ReviewList({ items }: { items?: ExternalItem[] }) {
  const { t } = useTranslation();
  if (!items) return <Spinner className="text-accent" />;
  if (items.length === 0)
    return <Empty icon={<CircleCheck className="size-7" />} title={t("downloads.reviewEmptyTitle")} text={t("downloads.reviewEmptyText")} />;
  return (
    <div className="space-y-4">
      <p className="max-w-prose text-sm text-muted">{t("downloads.reviewHint")}</p>
      {items.map((it) => (
        <ReviewCard key={it.id} it={it} />
      ))}
    </div>
  );
}

function ReviewCard({ it }: { it: ExternalItem }) {
  const { t } = useTranslation();
  const a = useItemActions();
  // the song at Spotify, to compare it with the candidates by ear
  const spotify = it.source === "spotify" && /^[A-Za-z0-9]{22}$/.test(it.externalId) ? `https://open.spotify.com/track/${it.externalId}` : "";
  const spotifyLabel = t("catalog.openAt", { service: t("source.spotify") });
  return (
    <article className="panel max-md:p-3">
      <div className="flex items-center gap-3">
        <ItemHead it={it} />
        {spotify && (
          <a href={spotify} target="_blank" rel="noreferrer" className="btn btn-ghost text-muted max-md:px-2" aria-label={spotifyLabel}>
            <ExternalLink className="size-4" /> <span className="max-md:hidden">{spotifyLabel}</span>
          </a>
        )}
        <button
          className="btn btn-ghost text-muted max-md:px-2"
          onClick={() => a.skip.mutate(it.id)}
          disabled={a.skip.isPending}
          aria-label={t("downloads.skip")}
        >
          <SkipForward className="size-4" /> <span className="max-md:hidden">{t("downloads.skip")}</span>
        </button>
      </div>
      <SourcePicker it={it} />
    </article>
  );
}

/** Candidates, a new search and a pasted URL: picks the song to download for an item. */
function SourcePicker({ it }: { it: ExternalItem }) {
  const { t } = useTranslation();
  const a = useItemActions();
  const [q, setQ] = useState("");
  const [manual, setManual] = useState("");
  const search = useMutation({ mutationFn: () => api.itemSearch(it.id, q.trim()), onError: (e) => toastError(errorText(e)) });
  const candidates = search.data ?? it.candidates;
  return (
    <>
      <ul className="mt-4 space-y-1 max-md:mt-3">
        {candidates.length === 0 && <li className="text-sm text-muted">{t("downloads.noCandidates")}</li>}
        {candidates.map((c) => (
          <CandidateRow key={c.ref} c={c} onChoose={() => a.choose.mutate({ id: it.id, ref: c.ref })} busy={a.choose.isPending} />
        ))}
      </ul>
      <div className="mt-4 grid gap-2 md:grid-cols-2">
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            search.mutate();
          }}
        >
          <input
            className="field"
            placeholder={`${it.artist} ${it.title}`}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            aria-label={t("downloads.searchAgain")}
          />
          <button className="btn btn-outline shrink-0" disabled={search.isPending}>
            {search.isPending ? <Spinner /> : <Search className="size-4" />}
            {t("downloads.search")}
          </button>
        </form>
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (manual.trim()) a.choose.mutate({ id: it.id, ref: manual.trim() });
          }}
        >
          <input
            className="field"
            placeholder={t("downloads.pasteUrl")}
            value={manual}
            onChange={(e) => setManual(e.target.value)}
            aria-label={t("downloads.pasteUrl")}
          />
          <button className="btn btn-outline shrink-0" disabled={!manual.trim() || a.choose.isPending}>
            {t("downloads.use")}
          </button>
        </form>
      </div>
    </>
  );
}

/** The service of a media ref (youtube:…, soundcloud:…, bandcamp:…). */
function service(ref: string): Service | null {
  const s = ref.split(":")[0];
  return (SERVICES as string[]).includes(s) ? (s as Service) : null;
}

function CandidateRow({ c, onChoose, busy }: { c: Candidate; onChoose: () => void; busy: boolean }) {
  const { t } = useTranslation();
  const diff = Math.round(c.diffMs / 1000);
  const svc = service(c.ref);
  const diffText = diff === 0 ? "±0 s" : `${diff > 0 ? "+" : ""}${diff} s`;
  const meta = (
    <>
      {svc && <ServiceBadge service={svc} className="whitespace-nowrap" />}
      {!!c.bitrate && (
        <span className="whitespace-nowrap" title={t("downloads.quality")}>
          {`${(c.codec ?? "").toUpperCase()} ${c.bitrate} kbit/s`.trim()}
        </span>
      )}
    </>
  );
  const actions = (
    <>
      <a
        href={c.url}
        target="_blank"
        rel="noreferrer"
        className="icon-btn"
        aria-label={svc ? t("catalog.openAt", { service: t(`service.${svc}`) }) : t("downloads.openYoutube")}
      >
        <ExternalLink className="size-4" />
      </a>
      <button className="btn btn-primary py-1" onClick={onChoose} disabled={busy}>
        {t("downloads.choose")}
      </button>
    </>
  );
  return (
    <li className="rounded-lg bg-night px-3 py-2">
      <div className="flex items-center gap-3">
        <Cover src={c.thumbnail || null} className="size-10 shrink-0 rounded" />
        <div className="min-w-0 flex-1">
          <div className="text-sm font-medium max-md:line-clamp-2 md:truncate">{c.title}</div>
          <div className="truncate text-xs text-muted">{[c.artist, c.album].filter(Boolean).join(" · ")}</div>
          <div className="mt-0.5 flex items-center gap-2 text-xs text-faint max-md:hidden">{meta}</div>
        </div>
        <div className="shrink-0 text-right text-xs max-md:hidden">
          <div className="tabular-nums">{duration(c.durationMs)}</div>
          <div className={clsx("tabular-nums", c.withinTolerance ? "text-mint" : "text-coral")}>{diffText}</div>
        </div>
        <span
          className={clsx(
            "w-10 shrink-0 self-start rounded-full py-0.5 text-center text-xs font-bold tabular-nums md:self-center",
            c.score >= 75 ? "bg-mint/20 text-mint" : c.score >= 50 ? "bg-accent/20 text-accent" : "bg-coral/20 text-coral",
          )}
          title={t("downloads.score")}
        >
          {c.score}
        </span>
        <div className="flex shrink-0 items-center gap-1 max-md:hidden">{actions}</div>
      </div>
      {/* phones: service, quality and length in a second line, next to the buttons */}
      <div className="mt-2 flex items-center gap-2 md:hidden">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-faint">
          {meta}
          <span className="whitespace-nowrap tabular-nums">
            {duration(c.durationMs)} <span className={c.withinTolerance ? "text-mint" : "text-coral"}>{diffText}</span>
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-1">{actions}</div>
      </div>
    </li>
  );
}

function FailedList({ items }: { items?: ExternalItem[] }) {
  const { t } = useTranslation();
  const a = useItemActions();
  if (!items) return <Spinner className="text-accent" />;
  if (items.length === 0) return <Empty icon={<CircleCheck className="size-7" />} title={t("downloads.failedEmptyTitle")} />;
  return (
    <>
      <div className="mb-3 flex justify-end">
        <button className="btn btn-outline py-1.5 text-sm" disabled={a.retryAll.isPending} onClick={() => a.retryAll.mutate()}>
          {a.retryAll.isPending ? <Spinner /> : <RotateCcw className="size-4" />} {t("downloads.retryAll", { count: items.length })}
        </button>
      </div>
      <ul className="space-y-1">
        {items.map((it) => (
          <FailedRow key={it.id} it={it} />
        ))}
      </ul>
    </>
  );
}

function FailedRow({ it }: { it: ExternalItem }) {
  const { t } = useTranslation();
  const a = useItemActions();
  const [open, setOpen] = useState(false);
  return (
    <li className="rounded-xl bg-surface px-3 py-2">
      <div className="flex items-center gap-3 md:flex-wrap">
        <ItemHead it={it} />
        <button
          className={clsx("btn py-1 max-md:px-2.5", open ? "btn-primary" : "btn-outline")}
          onClick={() => setOpen(!open)}
          aria-expanded={open}
          aria-label={t("downloads.changeSource")}
        >
          <ArrowLeftRight className="size-4" /> <span className="max-md:hidden">{t("downloads.changeSource")}</span>
        </button>
        <button
          className="btn btn-outline py-1 max-md:px-2.5"
          onClick={() => a.retry.mutate(it.id)}
          disabled={a.retry.isPending}
          aria-label={t("common.retry")}
        >
          <RotateCcw className="size-4" /> <span className="max-md:hidden">{t("common.retry")}</span>
        </button>
        <button className="icon-btn" aria-label={t("downloads.skip")} onClick={() => a.skip.mutate(it.id)}>
          <SkipForward className="size-4" />
        </button>
      </div>
      {it.status === "cancelled" ? (
        <p className="mt-1 text-xs text-muted">{t("downloads.cancelled")}</p>
      ) : (
        <p className="mt-1 text-xs break-words text-coral">{it.error}</p>
      )}
      {/403|Sign in|bot/i.test(it.error) && <p className="mt-1 text-xs text-muted">{t("downloads.cookiesHint")}</p>}
      {open && (
        <div className="mb-1">
          <SourcePicker it={it} />
        </div>
      )}
    </li>
  );
}

function DoneList({ items }: { items?: ExternalItem[] }) {
  const { t, i18n } = useTranslation();
  if (!items) return <Spinner className="text-accent" />;
  if (items.length === 0) return <p className="text-sm text-muted">{t("downloads.doneEmpty")}</p>;
  return (
    <ul className="space-y-1">
      {items.map((it) => (
        <li key={it.id} className="flex items-center gap-3 rounded-xl px-3 py-2 hover:bg-surface">
          <ItemHead it={it} />
          <span className="hidden text-xs text-muted sm:block">{dateTime(it.updatedAt, i18n.language)}</span>
        </li>
      ))}
    </ul>
  );
}
