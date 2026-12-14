import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import clsx from "clsx";
import { CircleCheck, X } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import type { JobInfo } from "../api/types";
import { ServiceBadge } from "../components/catalog";
import { PauseBanner } from "../components/PauseBanner";
import { Confirm, Spinner, Tabs } from "../components/ui";
import { errorText } from "../i18n";
import { toast, toastError } from "../lib/toast";
import { Section } from "./Settings";

/** Kinds in the order shown; others follow. */
const KINDS = ["download", "match", "sync_playlist", "upload", "lyrics", "sync_all", "lyrics_backfill", "genre_backfill", "bpm_backfill"];
const WAITING = ["available", "pending"];

/** Waiting and running background jobs; the admin can cancel them. */
export function QueueTab() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const { data, error } = useQuery({ queryKey: ["adminJobs"], queryFn: api.adminJobs, refetchInterval: 5000 });
  const [kind, setKind] = useState("all");
  const [confirmKind, setConfirmKind] = useState<string | null>(null);
  const cancel = useMutation({
    mutationFn: api.cancelJobs,
    onSuccess: (r) => {
      toast(t("admin.queue.cancelled", { count: r.cancelled }));
      void qc.invalidateQueries({ queryKey: ["adminJobs"] });
      void qc.invalidateQueries({ queryKey: ["downloads"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  if (error) return <p className="text-sm text-coral">{errorText(error)}</p>;
  if (!data) return <Spinner className="text-accent" />;
  const count = (k: string, states: string[]) =>
    data.counts.filter((c) => c.kind === k && states.includes(c.state)).reduce((n, c) => n + c.count, 0);
  const kinds = [...new Set([...KINDS.filter((k) => k === "download" || k === "match" || data.counts.some((c) => c.kind === k)), ...data.counts.map((c) => c.kind)])];
  const kindLabel = (k: string) => t(`admin.queue.kind.${k}`, { defaultValue: k });
  const total = (k: string) => data.counts.filter((c) => c.kind === k).reduce((n, c) => n + c.count, 0);
  const shown = kind === "all" ? data.jobs : data.jobs.filter((j) => j.kind === kind);
  const cell = "px-2 py-2 text-right tabular-nums";
  return (
    <>
      <PauseBanner />
      <Section title={t("admin.queue.title")} text={t("admin.queue.text")}>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[36rem] text-sm">
            <thead className="text-xs text-muted">
              <tr>
                <th className="py-1 text-left font-medium">{t("admin.queue.job")}</th>
                <th className={clsx(cell, "font-medium")}>{t("admin.queue.state.running")}</th>
                <th className={clsx(cell, "font-medium")}>{t("admin.queue.state.available")}</th>
                <th className={clsx(cell, "font-medium")}>{t("admin.queue.state.retryable")}</th>
                <th className={clsx(cell, "font-medium")}>{t("admin.queue.state.scheduled")}</th>
                <th className="w-32" />
              </tr>
            </thead>
            <tbody className="divide-y divide-line/50">
              {kinds.map((k) => (
                <tr key={k}>
                  <td className="py-2">{kindLabel(k)}</td>
                  <td className={clsx(cell, count(k, ["running"]) > 0 && "text-accent")}>{count(k, ["running"])}</td>
                  <td className={cell}>{count(k, WAITING)}</td>
                  <td className={clsx(cell, count(k, ["retryable"]) > 0 && "text-coral")}>{count(k, ["retryable"])}</td>
                  <td className={cell}>{count(k, ["scheduled"])}</td>
                  <td className="py-2 text-right">
                    {total(k) > 0 && (
                      <button className="btn btn-ghost py-1 text-sm text-coral" onClick={() => setConfirmKind(k)}>
                        {t("admin.queue.cancelAll")}
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="mt-3 max-w-prose text-xs text-muted">
          {t("admin.queue.workers", { perService: data.downloadsPerService, parallel: data.parallelDownloads, match: data.workers.match ?? 0 })}
        </p>
      </Section>
      <Section title={t("admin.queue.jobs")} text={t("admin.queue.jobsText")}>
        <div className="mb-4">
          <Tabs
            value={kind}
            onChange={setKind}
            items={[
              { value: "all", label: t("admin.queue.all"), count: data.jobs.length },
              ...kinds.filter((k) => total(k) > 0).map((k) => ({ value: k, label: kindLabel(k), count: total(k) })),
            ]}
          />
        </div>
        {shown.length === 0 ? (
          <p className="flex items-center gap-2 text-sm text-mint">
            <CircleCheck className="size-4" /> {t("admin.queue.empty")}
          </p>
        ) : (
          <ul className="space-y-1">
            {shown.map((j) => (
              <JobRow key={j.id} j={j} label={kindLabel(j.kind)} lang={i18n.language} onCancel={() => cancel.mutate({ ids: [j.id] })} />
            ))}
          </ul>
        )}
        {data.jobs.length >= 500 && <p className="mt-2 text-xs text-muted">{t("admin.queue.limited")}</p>}
      </Section>
      <Confirm
        open={confirmKind !== null}
        onOpenChange={(o) => !o && setConfirmKind(null)}
        title={t("admin.queue.cancelAllTitle", { kind: confirmKind ? kindLabel(confirmKind) : "" })}
        text={t("admin.queue.cancelAllText", { count: confirmKind ? total(confirmKind) : 0 })}
        confirm={t("admin.queue.cancelAll")}
        onConfirm={() => confirmKind && cancel.mutate({ kind: confirmKind })}
      />
    </>
  );
}

function JobRow({ j, label, lang, onCancel }: { j: JobInfo; label: string; lang: string; onCancel: () => void }) {
  const { t } = useTranslation();
  const when = new Date(j.scheduledAt);
  const sameDay = when.toDateString() === new Date().toDateString();
  const time = sameDay
    ? when.toLocaleTimeString(lang, { hour: "2-digit", minute: "2-digit" })
    : when.toLocaleString(lang, { dateStyle: "short", timeStyle: "short" });
  return (
    <li className="flex items-center gap-3 rounded-xl bg-night px-3 py-2">
      <span
        className={clsx(
          "w-20 shrink-0 rounded-full py-0.5 text-center text-xs font-semibold",
          j.state === "running" ? "bg-accent/20 text-accent" : j.state === "retryable" ? "bg-coral/15 text-coral" : "bg-surface text-muted",
        )}
      >
        {t(`admin.queue.state.${j.state}`)}
      </span>
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">
          {j.title || `#${j.id}`}
          {j.artist && <span className="font-normal text-muted"> · {j.artist}</span>}
        </div>
        <div className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted">
          <span>{label}</span>
          {j.service && <ServiceBadge service={j.service} />}
          {j.attempt > 0 && <span className="tabular-nums">{t("admin.queue.attempt", { n: j.attempt, max: j.maxAttempts })}</span>}
          {j.state === "scheduled" || j.state === "retryable" ? <span>{t("admin.queue.at", { time })}</span> : null}
        </div>
        {j.error && (
          <p className="mt-0.5 truncate text-xs text-coral" title={j.error}>
            {j.error}
          </p>
        )}
      </div>
      <button className="icon-btn shrink-0 hover:text-coral" aria-label={t("admin.queue.cancel")} title={t("admin.queue.cancel")} onClick={onCancel}>
        <X className="size-4" />
      </button>
    </li>
  );
}
