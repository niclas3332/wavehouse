import clsx from "clsx";
import { CircleCheck, CircleArrowDown, Play, Shuffle } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import type { Track } from "../api/types";
import { longDuration } from "../lib/format";
import { useOffline } from "../lib/offline";
import { toast, toastError } from "../lib/toast";
import { usePlayer } from "../player/store";
import { Cover, Spinner } from "./ui";

interface Props {
  kind: string;
  title: string;
  cover: ReactNode;
  tracks: Track[];
  /** order for play and shuffle when the list is sorted or filtered (default: tracks) */
  playOrder?: Track[];
  context: { label: string; href: string };
  meta?: ReactNode;
  actions?: ReactNode;
}

/** Header of a playlist, album, artist or liked songs: big title, play, shuffle, offline. */
export function CollectionHeader({ kind, title, cover, tracks, playOrder, context, meta, actions }: Props) {
  const queue = playOrder ?? tracks;
  const { t } = useTranslation();
  const offline = useOffline();
  const ms = tracks.reduce((a, x) => a + x.durationMs, 0);
  const d = longDuration(ms);
  const savedCount = tracks.filter((x) => offline.tracks[x.id]).length;
  const allSaved = tracks.length > 0 && savedCount === tracks.length;
  const busy = tracks.some((x) => offline.busy[x.id]);
  const label = allSaved
    ? t("offline.savedAll")
    : busy || savedCount > 0
      ? t("offline.progress", { done: savedCount, total: tracks.length })
      : t("offline.saveAll");
  return (
    <header className="mb-6 flex flex-col gap-5 md:flex-row md:items-end md:gap-7">
      <div className="size-40 shrink-0 self-center overflow-hidden rounded-xl shadow-2xl shadow-black/40 md:size-52 md:self-auto">
        {cover}
      </div>
      <div className="min-w-0 flex-1">
        <div className="text-sm font-medium text-muted">{kind}</div>
        <h1
          className={clsx(
            "mt-1 font-extrabold leading-[0.95] tracking-[-0.03em] break-words",
            title.length > 28 ? "text-3xl md:text-5xl" : "text-4xl md:text-7xl",
          )}
        >
          {title}
        </h1>
        <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted">
          {meta}
          <span>{t("track.count", { count: tracks.length })}</span>
          {ms > 0 && <span>{d.h > 0 ? t("time.hm", d) : t("time.m", d)}</span>}
        </div>
        <div className="mt-5 flex flex-wrap items-center gap-2">
          <button
            // icons only: play and shuffle need no text
            className="flex size-12 cursor-pointer items-center justify-center rounded-full bg-accent text-night transition-transform hover:scale-105 disabled:cursor-default disabled:opacity-40"
            aria-label={t("player.play")}
            title={t("player.play")}
            disabled={queue.length === 0}
            onClick={() => {
              const p = usePlayer.getState();
              if (p.shuffle) p.toggleShuffle();
              p.play(queue, 0, context);
            }}
          >
            <Play className="ml-0.5 size-5 fill-current" />
          </button>
          <button
            className="icon-btn size-11"
            aria-label={t("player.shuffle")}
            title={t("player.shuffle")}
            disabled={queue.length === 0}
            onClick={() => {
              const p = usePlayer.getState();
              if (!p.shuffle) p.toggleShuffle();
              p.play(queue, Math.floor(Math.random() * queue.length), context);
            }}
          >
            <Shuffle className="size-6" />
          </button>
          <button
            // icon only; the state is in the label
            className={clsx("icon-btn size-11", allSaved && "text-mint hover:text-mint")}
            aria-label={label}
            title={label}
            disabled={tracks.length === 0 || busy}
            onClick={async () => {
              if (allSaved) {
                await offline.remove(tracks.map((x) => x.id));
                toast(t("offline.removed"));
                return;
              }
              let failed = 0;
              const n = await offline.save(tracks, () => failed++);
              if (failed) toastError(t("offline.someFailed", { count: failed }));
              else if (n) toast(t("offline.savedCount", { count: n }));
            }}
          >
            {busy ? <Spinner /> : allSaved ? <CircleCheck className="size-6" /> : <CircleArrowDown className="size-6" />}
          </button>
          {actions}
        </div>
      </div>
    </header>
  );
}

export function MosaicCover({ ids, src }: { ids: string[]; src?: string | null }) {
  if (ids.length >= 4) {
    return (
      <div className="grid size-full grid-cols-2">
        {ids.slice(0, 4).map((id) => (
          <Cover key={id} trackId={id} className="size-full" />
        ))}
      </div>
    );
  }
  return <Cover trackId={ids[0]} src={ids[0] ? null : src} className="size-full" />;
}
