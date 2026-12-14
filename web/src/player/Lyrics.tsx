import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import clsx from "clsx";
import { ArrowDown, ArrowUp, Pencil, RefreshCw } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import type { Lyrics } from "../api/types";
import { Spinner } from "../components/ui";
import { errorText } from "../i18n";
import { parseLRC } from "../lib/lrc";
import { useMe } from "../lib/session";
import { toast, toastError } from "../lib/toast";
import { usePlayer } from "./store";

/** Lyrics of a track; synced lyrics follow the song and seek on click.
 * inner: classes of the content inside the scroll area (width, padding), so
 * the scrollbar sits at the edge of the screen. */
export function LyricsView({ trackId, inner }: { trackId: string; inner: string }) {
  const { t } = useTranslation();
  const { data: me } = useMe();
  const [editing, setEditing] = useState(false);
  const { data, isPending, error } = useQuery({
    queryKey: ["lyrics", trackId],
    queryFn: () => api.lyrics(trackId),
  });
    if (isPending)
      return (
        <div className={inner}>
          <Spinner className="text-accent" />
        </div>
      );
    if (error) return <p className={clsx("text-sm text-coral", inner)}>{errorText(error)}</p>;
  const admin = !!me?.user.isAdmin;
    if (editing)
      return (
        <div className={clsx("h-full", inner)}>
          <LyricsEditor lyrics={data} onDone={() => setEditing(false)} />
        </div>
      );
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="min-h-0 flex-1">
        {data.source === "" ? (
                    <p className={clsx("flex items-center gap-3 text-muted", inner)}>
            <Spinner className="text-accent" /> {t("lyrics.searching")}
          </p>
        ) : data.instrumental ? (
                    <p className={clsx("text-2xl font-bold text-muted", inner)}>{t("lyrics.instrumental")}</p>
        ) : !data.body ? (
                    <p className={clsx("text-muted", inner)}>{t("lyrics.none")}</p>
        ) : data.synced ? (
                    <SyncedLines body={data.body} offsetMs={data.offsetMs} inner={inner} />
        ) : (
                    <div className="h-full overflow-y-auto pb-10 scroll-thin">
                      <p className={clsx("text-xl leading-relaxed font-bold whitespace-pre-line md:text-3xl xl:text-4xl", inner)}>{data.body}</p>
                    </div>
        )}
      </div>
            <div className={clsx("flex flex-wrap items-center gap-2 pt-3 text-xs text-faint", inner)}>
        {data.source && data.source !== "none" && <span>{t(`lyrics.source.${data.source}`)}</span>}
        {admin && <AdminActions trackId={trackId} onEdit={() => setEditing(true)} />}
      </div>
    </div>
  );
}

function SyncedLines({ body, offsetMs, inner }: { body: string; offsetMs: number; inner: string }) {
  const { t } = useTranslation();
  const lines = useMemo(() => parseLRC(body), [body]);
  const position = usePlayer((s) => s.position);
  const box = useRef<HTMLDivElement>(null);
  // the lyrics follow the song until the user scrolls; the button brings them back
  const [follow, setFollow] = useState(true);
    const [away, setAway] = useState<"up" | "down" | null>(null); // where the current line is when out of view
  const now = position * 1000 - offsetMs; // time in the original recording
  let current = -1;
  for (let i = 0; i < lines.length && lines[i].ms <= now; i++) current = i;
  const lineEl = (i: number) => box.current?.querySelector<HTMLElement>(`[data-line="${i}"]`);
    const measure = () => {
      const el = lineEl(current);
      const b = box.current;
      if (!el || !b) return setAway(null);
      const r = el.getBoundingClientRect();
      const v = b.getBoundingClientRect();
      // the outer 15 % fade out: count them as out of view
      setAway(r.bottom < v.top + v.height * 0.15 ? "up" : r.top > v.bottom - v.height * 0.15 ? "down" : null);
    };
    useEffect(() => {
      if (follow && current >= 0) lineEl(current)?.scrollIntoView({ block: "center", behavior: "smooth" });
      else measure();
    }, [current, follow]);
    const stop = () => setFollow(false);
    const onScroll = () => !follow && measure();
  const Arrow = away === "up" ? ArrowUp : ArrowDown;
  return (
    <div className="relative h-full">
      <div
        ref={box}
        className="h-full overflow-y-auto py-[20dvh] scroll-thin [mask-image:linear-gradient(transparent,black_15%,black_85%,transparent)]"
        onWheel={stop}
        onTouchMove={stop}
        onKeyDown={(e) => ["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "].includes(e.key) && stop()}
        onScroll={onScroll}
      >
        <div className={inner}>
          {lines.map((l, i) => (
            // the line is a block, but only the text is the button: no click or hover beside it
            <div key={i} data-line={i} className="py-1.5">
              <button
                className={clsx(
                  "text-left text-2xl leading-tight font-extrabold tracking-[-0.02em] decoration-2 underline-offset-[0.15em] transition-colors hover:underline md:text-4xl xl:text-5xl",
                  i === current ? "text-ink" : i < current ? "text-muted hover:text-ink" : "text-faint hover:text-ink",
                )}
                onClick={() => {
                  setFollow(true);
                  usePlayer.getState().seek(Math.max(0, (l.ms + offsetMs) / 1000));
                }}
              >
                {l.text || "♪"}
              </button>
            </div>
          ))}
        </div>
      </div>
            {!follow && away && (
              <button
                className="glass-strong absolute bottom-3 left-1/2 flex -translate-x-1/2 items-center gap-2 rounded-full px-4 py-2.5 text-sm font-semibold whitespace-nowrap text-ink shadow-lg shadow-black/40 hover:bg-raised"
          onClick={() => setFollow(true)}
        >
          <Arrow className="size-4" /> {t("lyrics.jumpToCurrent")}
        </button>
      )}
    </div>
  );
}

function AdminActions({ trackId, onEdit }: { trackId: string; onEdit: () => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const reload = useMutation({
    mutationFn: () => api.reloadLyrics(trackId),
    onSuccess: () => {
      toast(t("lyrics.reloading"));
      qc.setQueryData<Lyrics>(["lyrics", trackId], (l) => (l ? { ...l, source: "" } : l));
    },
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <span className="ml-auto flex gap-1">
      <button className="btn btn-ghost px-2 py-1 text-xs" onClick={onEdit}>
        <Pencil className="size-3.5" /> {t("lyrics.edit")}
      </button>
      <button className="btn btn-ghost px-2 py-1 text-xs" disabled={reload.isPending} onClick={() => reload.mutate()}>
        <RefreshCw className="size-3.5" /> {t("lyrics.reload")}
      </button>
    </span>
  );
}

function LyricsEditor({ lyrics, onDone }: { lyrics: Lyrics; onDone: () => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [text, setText] = useState(lyrics.body);
  const save = useMutation({
    mutationFn: () => api.saveLyrics(lyrics.trackId, text),
    onSuccess: (l) => {
      qc.setQueryData(["lyrics", lyrics.trackId], l);
      toast(t("lyrics.saved"));
      onDone();
    },
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      <textarea
        className="field min-h-0 flex-1 resize-none font-mono text-sm"
        value={text}
        onChange={(e) => setText(e.target.value)}
        aria-label={t("lyrics.edit")}
        spellCheck={false}
      />
      <p className="text-xs text-muted">{t("lyrics.editHint")}</p>
      <div className="flex gap-2">
        <button className="btn btn-primary" disabled={save.isPending} onClick={() => save.mutate()}>
          {save.isPending && <Spinner />} {t("common.save")}
        </button>
        <button className="btn btn-ghost" onClick={onDone}>
          {t("common.cancel")}
        </button>
      </div>
    </div>
  );
}
