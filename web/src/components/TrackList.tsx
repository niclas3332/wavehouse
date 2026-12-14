import * as Menu from "@radix-ui/react-dropdown-menu";
import { useQueryClient } from "@tanstack/react-query";
import { useVirtualizer } from "@tanstack/react-virtual";
import clsx from "clsx";
import {
    CircleCheck,
    CircleArrowDown,
    Disc3,
    ExternalLink,
  Heart,
  ListEnd,
  ListPlus,
  ListStart,
  MoreHorizontal,
  Pencil,
  Trash2,
  UserRound,
  X,
} from "lucide-react";
import { createContext, useContext, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate } from "react-router";
import { api } from "../api/client";
import type { Track } from "../api/types";
import { errorText } from "../i18n";
import { duration, quality } from "../lib/format";
import { useOffline } from "../lib/offline";
import { useUser } from "../lib/session";
import { toast, toastError } from "../lib/toast";
import { currentTrack, usePlayer } from "../player/store";
import { originURL } from "./catalog";
import { useDialogs } from "./dialogs";
import { Cover } from "./ui";

/** The scrolling main area (for virtual lists). */
export const ScrollContext = createContext<HTMLElement | null>(null);

export interface Row {
  key: string;
  track: Track | null;
  /** shown instead of a track when the song is not downloaded yet */
  placeholder?: ReactNode;
}

interface Props {
  rows: Row[];
  /** play context, e.g. the playlist */
  context?: { label: string; href: string };
  showAlbum?: boolean;
  /** remove action for a row (manual playlists) */
  onRemove?: (index: number) => void;
}

const ROW = 56;

export function TrackList({ rows, context, showAlbum = true, onRemove }: Props) {
  const scrollEl = useContext(ScrollContext);
  const listRef = useRef<HTMLDivElement>(null);
  const [margin, setMargin] = useState(0);
  useLayoutEffect(() => {
    if (listRef.current && scrollEl) {
      const top = listRef.current.getBoundingClientRect().top - scrollEl.getBoundingClientRect().top + scrollEl.scrollTop;
      setMargin(top);
    }
  }, [scrollEl, rows.length]);
  const v = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollEl,
    estimateSize: () => ROW,
    overscan: 12,
    scrollMargin: margin,
  });
  const playable = rows.filter((r) => r.track).map((r) => r.track!);
  const current = usePlayer(currentTrack);
  const playing = usePlayer((s) => s.playing);

  const playRow = (i: number) => {
    const t = rows[i].track;
    if (!t) return;
    const s = usePlayer.getState();
    if (current?.id === t.id) {
      s.toggle();
      return;
    }
    s.play(playable, playable.indexOf(t), context ?? null);
  };

  return (
    <div ref={listRef} role="list" style={{ height: v.getTotalSize(), position: "relative" }}>
      {v.getVirtualItems().map((item) => {
        const row = rows[item.index];
        const t = row.track;
        const active = !!t && current?.id === t.id;
        return (
          <div
            key={row.key}
            role="listitem"
            className={clsx(
              "group absolute inset-x-0 flex items-center gap-3 rounded-lg px-2 md:px-3",
              active ? "bg-raised/70" : "hover:bg-surface",
            )}
            style={{ height: ROW, transform: `translateY(${item.start - margin}px)` }}
            onDoubleClick={() => playRow(item.index)}
          >
            <button
              className="relative size-10 shrink-0 overflow-hidden rounded-md"
              onClick={() => playRow(item.index)}
              disabled={!t}
              aria-label={t ? t.title : undefined}
            >
              <Cover trackId={t?.hasCover ? t.id : null} className="size-10" />
              {active && (
                <span className="absolute inset-0 flex items-end justify-center gap-[3px] bg-night/55 pb-2.5">
                  {[0, 1, 2].map((b) => (
                    <span
                      key={b}
                      className={clsx("w-[3px] rounded-full bg-accent", playing ? "animate-[eq_0.9s_ease-in-out_infinite]" : "h-1")}
                      style={{ animationDelay: `${b * 0.18}s`, height: playing ? undefined : 4 }}
                    />
                  ))}
                </span>
              )}
            </button>
            {t ? (
              <>
                                <div className="min-w-0 flex-1 cursor-pointer" onClick={() => playRow(item.index)}>
                                  <button className={clsx("block max-w-full truncate text-left text-[15px] font-medium", active && "text-accent")}>
                                    {t.title}
                                  </button>
                                  <span className="block truncate text-sm text-muted">
                                    {t.artist ? (
                                      <Link
                                        to={`/artist?name=${encodeURIComponent(t.artist)}`}
                                        className="hover:text-ink hover:underline"
                                        onClick={(e) => e.stopPropagation()}
                                      >
                                        {t.artist}
                                      </Link>
                                    ) : (
                                      "—"
                                    )}
                                  </span>
                                </div>
                {showAlbum && (
                  <span className="hidden w-1/4 truncate text-sm text-muted lg:block">
                    {t.album && (
                      <Link to={`/album?name=${encodeURIComponent(t.album)}&artist=${encodeURIComponent(t.artist)}`} className="hover:text-ink hover:underline">
                        {t.album}
                      </Link>
                    )}
                  </span>
                )}
                                <span className="hidden w-36 min-w-0 text-xs leading-5 text-muted xl:block">
                                  <span className="block truncate">{t.genre}</span>
                                  <span className="block truncate text-faint" title={t.sourceHz ? `${t.sourceHz / 1000} kHz` : undefined}>
                                    {quality(t)}
                                  </span>
                                </span>
                                <OfflineMark id={t.id} />
                                <LikeButton track={t} />
                <span className="w-11 text-right text-sm text-muted tabular-nums">{duration(t.durationMs)}</span>
                <TrackMenu track={t} onRemove={onRemove ? () => onRemove(item.index) : undefined} />
              </>
            ) : (
              <div className="flex min-w-0 flex-1 items-center gap-3">{row.placeholder}</div>
            )}
          </div>
        );
      })}
    </div>
  );
}

function OfflineMark({ id }: { id: string }) {
  const saved = useOffline((s) => !!s.tracks[id]);
  const { t } = useTranslation();
  if (!saved) return null;
  return <CircleCheck className="size-4 shrink-0 text-mint" aria-label={t("offline.saved")} />;
}

export function LikeButton({ track, big }: { track: Track; big?: boolean }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [liked, setLiked] = useState(track.liked);
  useLayoutEffect(() => {
    setLiked(track.liked);
  }, [track.liked]);
  return (
    <button
      className={clsx("icon-btn", big ? "size-10" : "hidden sm:inline-flex", liked && "text-rose hover:text-rose")}
      aria-pressed={liked}
      aria-label={liked ? t("track.unlike") : t("track.like")}
      onClick={() => {
        const next = !liked;
        setLiked(next);
        usePlayer.getState().updateTrack({ id: track.id, liked: next });
        api.like(track.id, next).then(
          () => void qc.invalidateQueries({ queryKey: ["tracks"] }),
          (e) => {
            setLiked(!next);
            toastError(errorText(e));
          },
        );
      }}
    >
      <Heart className={clsx(big ? "size-5" : "size-4", liked && "fill-current")} />
    </button>
  );
}

export function TrackMenu({ track, onRemove }: { track: Track; onRemove?: () => void }) {
  const { t } = useTranslation();
  const user = useUser();
  const nav = useNavigate();
  const dialogs = useDialogs((s) => s.set);
  const offline = useOffline();
  const saved = !!offline.tracks[track.id];
  const item = "flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm outline-none data-highlighted:bg-raised";
  return (
    <Menu.Root modal={false}>
      <Menu.Trigger className="icon-btn" aria-label={t("track.more")}>
        <MoreHorizontal className="size-5" />
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Content
          align="end"
          sideOffset={4}
          className="glass-strong z-50 min-w-56 rounded-xl p-1"
        >
          <Menu.Item className={item} onSelect={() => { usePlayer.getState().playNext([track]); toast(t("queue.addedNext")); }}>
            <ListStart className="size-4 text-muted" /> {t("queue.playNext")}
          </Menu.Item>
          <Menu.Item className={item} onSelect={() => { usePlayer.getState().enqueue([track]); toast(t("queue.added")); }}>
            <ListEnd className="size-4 text-muted" /> {t("queue.add")}
          </Menu.Item>
          <Menu.Item className={item} onSelect={() => dialogs({ addTo: [track] })}>
            <ListPlus className="size-4 text-muted" /> {t("playlist.addTo")}
          </Menu.Item>
          {onRemove && (
            <Menu.Item className={item} onSelect={onRemove}>
              <X className="size-4 text-muted" /> {t("playlist.removeFrom")}
            </Menu.Item>
          )}
          <Menu.Separator className="my-1 h-px bg-line" />
          {track.artist && (
            <Menu.Item className={item} onSelect={() => nav(`/artist?name=${encodeURIComponent(track.artist)}`)}>
              <UserRound className="size-4 text-muted" /> {t("track.goArtist")}
            </Menu.Item>
          )}
          {track.album && (
            <Menu.Item
              className={item}
              onSelect={() => nav(`/album?name=${encodeURIComponent(track.album)}&artist=${encodeURIComponent(track.artist)}`)}
            >
              <Disc3 className="size-4 text-muted" /> {t("track.goAlbum")}
            </Menu.Item>
          )}
                    {track.mediaRef && track.source !== "upload" && (
                      <Menu.Item className={item} onSelect={() => window.open(originURL(track.id), "_blank", "noopener,noreferrer")}>
                        <ExternalLink className="size-4 text-muted" /> {t("track.openAt", { service: t(`service.${track.source}`) })}
                      </Menu.Item>
                    )}
                    <Menu.Item
                      className={item}
                      onSelect={() =>
                        saved
                ? void offline.remove([track.id])
                : void offline.save([track], () => toastError(t("offline.failed", { title: track.title })))
            }
          >
            <CircleArrowDown className="size-4 text-muted" /> {saved ? t("offline.remove") : t("offline.save")}
          </Menu.Item>
          {user?.isAdmin && (
            <>
              <Menu.Separator className="my-1 h-px bg-line" />
              <Menu.Item className={item} onSelect={() => dialogs({ edit: track })}>
                <Pencil className="size-4 text-muted" /> {t("track.edit")}
              </Menu.Item>
              <Menu.Item className={clsx(item, "text-coral")} onSelect={() => dialogs({ remove: track })}>
                <Trash2 className="size-4" /> {t("track.delete")}
              </Menu.Item>
            </>
          )}
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  );
}
