import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import clsx from "clsx";
import { CircleCheck, Search, Trash2 } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import { Spinner, Tabs } from "../components/ui";
import { errorText } from "../i18n";
import { toastError } from "../lib/toast";
import { Section } from "./Settings";

/** The last warnings and errors of the server (kept in memory). */
export function LogsSection() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const { data, error } = useQuery({ queryKey: ["adminLogs"], queryFn: api.adminLogs, refetchInterval: 15_000 });
  const [level, setLevel] = useState<"all" | "ERROR">("all");
  const [q, setQ] = useState("");
  const clear = useMutation({
    mutationFn: api.clearLogs,
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["adminLogs"] }),
    onError: (e) => toastError(errorText(e)),
  });
  const needle = q.trim().toLocaleLowerCase(i18n.language);
  const shown = (data ?? []).filter(
    (e) =>
      (level === "all" || e.level === level) &&
      (!needle || `${e.msg} ${Object.entries(e.attrs).flat().join(" ")}`.toLocaleLowerCase(i18n.language).includes(needle)),
  );
  return (
    <Section title={t("admin.logs.title")} text={t("admin.logs.text")}>
      <div className="mb-4 flex flex-wrap items-center gap-2">
        <Tabs<"all" | "ERROR">
          value={level}
          onChange={setLevel}
          items={[
            { value: "all", label: t("admin.logs.all") },
            { value: "ERROR", label: t("admin.logs.errors"), count: data?.filter((e) => e.level === "ERROR").length },
          ]}
        />
        <div className="relative max-w-xs flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-faint" />
          <input
            type="text"
            role="searchbox"
            className="field rounded-full py-1.5 pl-9"
            placeholder={t("admin.logs.search")}
            aria-label={t("admin.logs.search")}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
        </div>
        <span className="flex-1" />
        <button className="btn btn-ghost py-1.5 text-sm" disabled={!data?.length || clear.isPending} onClick={() => clear.mutate()}>
          <Trash2 className="size-4" /> {t("admin.logs.clear")}
        </button>
      </div>
      {error ? (
        <p className="text-sm text-coral">{errorText(error)}</p>
      ) : !data ? (
        <Spinner />
      ) : shown.length === 0 ? (
        <p className="flex items-center gap-2 text-sm text-mint">
          <CircleCheck className="size-4" /> {data.length === 0 ? t("admin.logs.none") : t("admin.logs.noMatch")}
        </p>
      ) : (
        <ul className="divide-y divide-line/50 rounded-xl bg-night">
          {shown.map((e, i) => (
            <li key={`${e.time}-${i}`} className="px-4 py-2.5">
              <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <span
                  className={clsx(
                    "rounded px-1.5 text-[11px] font-bold",
                    e.level === "ERROR" ? "bg-coral/20 text-coral" : "bg-accent/15 text-accent",
                  )}
                >
                  {e.level}
                </span>
                <span className="text-xs text-muted tabular-nums">
                  {new Date(e.time).toLocaleString(i18n.language, { dateStyle: "short", timeStyle: "medium" })}
                </span>
                <span className="text-sm font-medium">{e.msg}</span>
              </div>
              {Object.keys(e.attrs).length > 0 && (
                <dl className="mt-1 grid grid-cols-[auto_1fr] gap-x-3 font-mono text-xs">
                  {Object.entries(e.attrs).map(([k, v]) => (
                    <div key={k} className="contents">
                      <dt className="text-faint">{k}</dt>
                      <dd className="break-words text-muted">{v}</dd>
                    </div>
                  ))}
                </dl>
              )}
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}
