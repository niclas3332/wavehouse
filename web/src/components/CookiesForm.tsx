import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { FileUp, Trash2 } from "lucide-react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import type { CookieStatus } from "../api/types";
import { errorText } from "../i18n";
import { dateTime } from "../lib/format";
import { toast, toastError } from "../lib/toast";
import { Spinner } from "./ui";

/** Upload or replace a cookies.txt (own or global). */
export function CookiesForm({
  scope,
  load,
  save,
  remove,
}: {
  scope: "me" | "global";
  load: () => Promise<CookieStatus>;
  save: (content: string) => Promise<CookieStatus>;
  remove: () => Promise<void>;
}) {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const key = ["cookies", scope];
  const { data } = useQuery({ queryKey: key, queryFn: load });
  const [text, setText] = useState("");
  const file = useRef<HTMLInputElement>(null);
  const store = useMutation({
    mutationFn: (content: string) => save(content),
    onSuccess: (s) => {
      qc.setQueryData(key, s);
      setText("");
      toast(t("cookies.saved"));
    },
    onError: (e) => toastError(errorText(e)),
  });
  const del = useMutation({
    mutationFn: remove,
    onSuccess: () => qc.setQueryData(key, { stored: false, updatedAt: null }),
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <div>
      <p className="mb-3 text-sm">
        {data?.stored ? (
          <span className="text-mint">{t("cookies.stored", { when: data.updatedAt ? dateTime(data.updatedAt, i18n.language) : "" })}</span>
        ) : (
          <span className="text-muted">{t("cookies.none")}</span>
        )}
      </p>
      <textarea
        className="field min-h-28 font-mono text-xs"
        placeholder="# Netscape HTTP Cookie File"
        value={text}
        spellCheck={false}
        onChange={(e) => setText(e.target.value)}
        aria-label="cookies.txt"
      />
      <div className="mt-2 flex flex-wrap gap-2">
        <button className="btn btn-primary" disabled={!text.trim() || store.isPending} onClick={() => store.mutate(text)}>
          {store.isPending && <Spinner />}
          {t("common.save")}
        </button>
        <button className="btn btn-outline" onClick={() => file.current?.click()}>
          <FileUp className="size-4" /> {t("cookies.chooseFile")}
        </button>
        {data?.stored && (
          <button className="btn btn-ghost text-coral" onClick={() => del.mutate()}>
            <Trash2 className="size-4" /> {t("cookies.delete")}
          </button>
        )}
        <input
          ref={file}
          type="file"
          accept=".txt,text/plain"
          className="hidden"
          onChange={async (e) => {
            const f = e.target.files?.[0];
            if (f) store.mutate(await f.text());
            e.target.value = "";
          }}
        />
      </div>
    </div>
  );
}
