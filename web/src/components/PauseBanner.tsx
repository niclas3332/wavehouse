import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CirclePause } from "lucide-react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import { errorText } from "../i18n";
import { useUser } from "../lib/session";
import { toastError } from "../lib/toast";
import { Spinner } from "./ui";

/** Shows services that wait after a rate limit; admins can end the pause. */
export function PauseBanner() {
  const { t, i18n } = useTranslation();
  const user = useUser();
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ["pauses"], queryFn: api.pauses, refetchInterval: 60_000 });
  const resume = useMutation({
    mutationFn: api.resumeService,
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["pauses"] }),
    onError: (e) => toastError(errorText(e)),
  });
  const active = (data ?? []).filter((p) => new Date(p.until).getTime() > Date.now());
  if (active.length === 0) return null;
  return (
    <div className="mb-5 space-y-2">
      {active.map((p) => (
        <div key={p.service} className="flex flex-wrap items-center gap-3 rounded-xl border border-accent/40 bg-accent/10 px-4 py-3">
          <CirclePause className="size-5 shrink-0 text-accent" />
                    <div className="min-w-0 flex-1 text-sm">
                      <p>
                        {t("pause.text", {
                          service: t(`service.${p.service}`, { defaultValue: p.service }),
                          time: new Date(p.until).toLocaleTimeString(i18n.language, { hour: "2-digit", minute: "2-digit" }),
                        })}
                      </p>
                      {p.reason && (
                        <p className="mt-0.5 truncate font-mono text-xs text-muted" title={p.reason}>
                          {p.reason}
                        </p>
                      )}
                    </div>
          {user?.isAdmin && (
            <button className="btn btn-outline py-1 text-sm" disabled={resume.isPending} onClick={() => resume.mutate(p.service)}>
              {resume.isPending && <Spinner />}
              {t("pause.resume")}
            </button>
          )}
        </div>
      ))}
    </div>
  );
}
