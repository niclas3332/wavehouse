import { useQuery, useQueryClient } from "@tanstack/react-query";
import clsx from "clsx";
import { FileAudio, UploadCloud } from "lucide-react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import { PageTitle, StatusDot } from "../components/ui";
import { errorText } from "../i18n";
import { dateTime } from "../lib/format";
import { toast, toastError } from "../lib/toast";

const ACCEPT = ".mp3,.m4a,.aac,.flac,.wav,.ogg,.opus,.wma,.aiff,.aif,.alac,.webm,.mp4,audio/*";

export function UploadPage() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [over, setOver] = useState(false);
  const [progress, setProgress] = useState<number | null>(null);
  const { data } = useQuery({ queryKey: ["uploads"], queryFn: api.uploads });

  const send = async (files: File[]) => {
    if (files.length === 0 || progress !== null) return;
    setProgress(0);
    try {
      const res = await api.upload(files, setProgress);
      const failed = res.filter((r) => r.error);
      if (failed.length) toastError(failed.map((f) => `${f.file}: ${t(`errors.${f.error}`, { defaultValue: f.error })}`).join(" · "));
      if (res.length - failed.length > 0) toast(t("upload.started", { count: res.length - failed.length }));
      void qc.invalidateQueries({ queryKey: ["uploads"] });
    } catch (e) {
      toastError(errorText(e));
    } finally {
      setProgress(null);
      if (input.current) input.current.value = "";
    }
  };

  return (
    <div>
      <PageTitle sub={t("upload.sub")}>{t("nav.upload")}</PageTitle>
      <button
        type="button"
        onClick={() => input.current?.click()}
        onDragOver={(e) => {
          e.preventDefault();
          setOver(true);
        }}
        onDragLeave={() => setOver(false)}
        onDrop={(e) => {
          e.preventDefault();
          setOver(false);
          void send([...e.dataTransfer.files]);
        }}
        className={clsx(
          "flex w-full flex-col items-center justify-center gap-3 rounded-2xl border-2 border-dashed px-6 py-14 text-center transition-colors",
          over ? "border-accent bg-accent/5" : "border-line hover:border-muted",
        )}
      >
        <UploadCloud className={clsx("size-10", over ? "text-accent" : "text-muted")} strokeWidth={1.5} />
        <span className="text-lg font-semibold">{t("upload.drop")}</span>
        <span className="text-sm text-muted">{t("upload.formats")}</span>
        {progress !== null && (
          <span className="mt-2 h-1.5 w-64 overflow-hidden rounded-full bg-raised">
            <span className="block h-full bg-accent transition-[width]" style={{ width: `${Math.round(progress * 100)}%` }} />
          </span>
        )}
      </button>
      <input ref={input} type="file" multiple accept={ACCEPT} className="hidden" onChange={(e) => void send([...(e.target.files ?? [])])} />

      {!!data?.length && (
        <section className="mt-8">
          <h2 className="mb-2 text-xl font-bold">{t("upload.recent")}</h2>
          <ul className="space-y-1">
            {data.map((u) => (
              <li key={u.id} className="flex items-center gap-3 rounded-xl px-3 py-2 hover:bg-surface">
                <FileAudio className="size-5 shrink-0 text-muted" />
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium">{u.status === "done" ? `${u.title}${u.artist ? ` · ${u.artist}` : ""}` : u.fileName}</div>
                  {u.error ? (
                    <div className="truncate text-xs text-coral">{u.error}</div>
                  ) : (
                    <div className="truncate text-xs text-muted">{u.status === "done" ? u.fileName : t(`upload.status.${u.status}`)}</div>
                  )}
                </div>
                <span className="hidden text-xs text-muted sm:block">{dateTime(u.createdAt, i18n.language)}</span>
                <StatusDot status={u.status} />
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
