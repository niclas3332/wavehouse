import { useQuery } from "@tanstack/react-query";
import { Music2, Pause, Play } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useParams } from "react-router";
import { ApiError, api, sharedAudioUrl, sharedCoverUrl } from "../api/client";
import { Spinner } from "../components/ui";
import { duration } from "../lib/format";

/** Public page of a share link: plays one song without a login. */
export function SharePage() {
  const { t } = useTranslation();
  const { token = "" } = useParams();
  const song = useQuery({ queryKey: ["share", token], queryFn: () => api.sharedSong(token), retry: false });
  const audio = useRef<HTMLAudioElement>(null);
  const [playing, setPlaying] = useState(false);
  const [position, setPosition] = useState(0);
  const [length, setLength] = useState(0);
  const [drag, setDrag] = useState<number | null>(null);

  const data = song.data;
  useEffect(() => {
    if (data) document.title = data.artist ? `${data.artist} – ${data.title}` : data.title;
  }, [data]);

  if (song.isPending) {
    return (
      <div className="flex h-dvh items-center justify-center text-accent">
        <Spinner className="size-6" />
      </div>
    );
  }
  if (!data) {
    const gone = song.error instanceof ApiError && song.error.status === 404;
    return (
      <div className="flex h-dvh flex-col items-center justify-center gap-2 px-6 text-center">
        <Music2 className="size-10 text-faint" strokeWidth={1.5} />
        <h1 className="text-lg font-bold">{gone ? t("share.gone") : t("errors.INTERNAL")}</h1>
        {gone && <p className="max-w-sm text-sm text-muted">{t("share.goneText")}</p>}
      </div>
    );
  }

  const total = length || data.durationMs / 1000;
  const value = drag ?? position;
  const toggle = () => {
    const a = audio.current;
    if (!a) return;
    if (a.paused) void a.play().catch(() => setPlaying(false));
    else a.pause();
  };
  const seekTo = (v: number) => {
    if (audio.current) audio.current.currentTime = v;
    setPosition(v);
    setDrag(null);
  };

  return (
    <main className="relative flex min-h-dvh flex-col items-center justify-center overflow-hidden bg-night px-6 py-10">
      {data.hasCover && (
        <img
          src={sharedCoverUrl(token)}
          alt=""
          aria-hidden
          className="pointer-events-none absolute inset-0 size-full scale-125 object-cover opacity-25 blur-3xl"
        />
      )}
      <div className="relative flex w-full max-w-sm flex-col gap-6">
        <div className="aspect-square w-full overflow-hidden rounded-2xl bg-raised shadow-2xl shadow-black/50">
          {data.hasCover ? (
            <img src={sharedCoverUrl(token)} alt="" className="size-full object-cover" />
          ) : (
            <div className="flex size-full items-center justify-center text-faint">
              <Music2 className="size-[40%]" strokeWidth={1.5} />
            </div>
          )}
        </div>
        <div className="min-w-0">
          <h1 className="truncate text-2xl font-bold">{data.title}</h1>
          {data.artist && <p className="truncate text-muted">{data.artist}</p>}
          {data.album && <p className="truncate text-sm text-faint">{data.album}</p>}
        </div>
        <div>
          <input
            type="range"
            aria-label={t("player.seek")}
            min={0}
            max={total || 1}
            step={0.5}
            value={value}
            className="seek w-full"
            style={{ ["--p" as string]: `${total ? (value / total) * 100 : 0}%` }}
            onChange={(e) => setDrag(Number(e.target.value))}
            onPointerUp={() => drag !== null && seekTo(drag)}
            onKeyUp={() => drag !== null && seekTo(drag)}
          />
          <div className="-mt-0.5 flex justify-between text-xs text-muted tabular-nums">
            <span>{duration(value * 1000)}</span>
            <span>{duration(total * 1000)}</span>
          </div>
        </div>
        <div className="flex justify-center">
          <button
            className="flex size-16 items-center justify-center rounded-full bg-accent text-night transition-transform hover:scale-105 active:scale-95"
            aria-label={playing ? t("player.pause") : t("player.play")}
            onClick={toggle}
          >
            {playing ? <Pause className="size-7 fill-current" /> : <Play className="size-7 translate-x-0.5 fill-current" />}
          </button>
        </div>
        <p className="text-center text-xs text-faint">{t("share.via")}</p>
      </div>
      <audio
        ref={audio}
        src={sharedAudioUrl(token)}
        preload="metadata"
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onEnded={() => setPlaying(false)}
        onTimeUpdate={(e) => setPosition(e.currentTarget.currentTime)}
        onLoadedMetadata={(e) => Number.isFinite(e.currentTarget.duration) && setLength(e.currentTarget.duration)}
      />
    </main>
  );
}
