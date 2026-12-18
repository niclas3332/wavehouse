import * as Menu from "@radix-ui/react-dropdown-menu";
import { useQueryClient } from "@tanstack/react-query";
import { defaultRangeExtractor, useVirtualizer, type Range } from "@tanstack/react-virtual";
import clsx from "clsx";
import {
  ArrowDownToLine,
  ArrowUpToLine,
  Check,
  CircleArrowDown,
  Disc3,
  Download,
  ExternalLink,
  GripVertical,
  Heart,
  ListChecks,
  ListEnd,
  ListMinus,
  ListPlus,
  ListStart,
  MoreHorizontal,
  Pencil,
  Share2,
  Trash2,
  UserRound,
  X,
} from "lucide-react";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate } from "react-router";
import { api } from "../api/client";
import { downloadTrack, shareTrack } from "../lib/share";
import type { Track } from "../api/types";
import { errorText } from "../i18n";
import { duration, quality, bpmText } from "../lib/format";
import { useOffline } from "../lib/offline";
import { moveKeys, range } from "../lib/order";
import { useUser } from "../lib/session";
import { toast, toastError } from "../lib/toast";
import { currentTrack, usePlayer } from "../player/store";
import { originURL } from "./catalog";
import { useDialogs } from "./dialogs";
import { Cover } from "./ui";
import { Equalizer } from "../player/Equalizer";
import { haptic } from "../lib/haptics";

/** The scrolling main area (for virtual lists). */
export const ScrollContext = createContext<HTMLElement | null>(null);
/** Height of the player and navigation that lie over the bottom of the main area. */
export const DockContext = createContext(0);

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
    /** remove action for several rows (manual playlists) */
    onRemoveMany?: (indices: number[]) => void;
    /** set when the shown order can be changed: gets all row keys in the new order */
    onReorder?: (keys: string[]) => void;
  }

  /** Phones get taller rows with a bigger cover. */
  const phoneQuery = typeof window !== "undefined" ? window.matchMedia("(max-width: 767px)") : null;
  const subscribePhone = (cb: () => void) => {
    phoneQuery?.addEventListener("change", cb);
    return () => phoneQuery?.removeEventListener("change", cb);
  };
  const usePhone = () => useSyncExternalStore(subscribePhone, () => !!phoneQuery?.matches);

  interface Drag {
    moving: Set<string>;
    from: number;
    /** gap before this row index where the rows land */
    insert: number;
    y: number;
    label: string;
  }

  export function TrackList({ rows, context, showAlbum = true, onRemove, onRemoveMany, onReorder }: Props) {
    const { t: tr } = useTranslation();
    const qc = useQueryClient();
    const dock = useContext(DockContext);
    const dialogs = useDialogs((s) => s.set);
    const scrollEl = useContext(ScrollContext);
    const ROW = usePhone() ? 64 : 56;
  const listRef = useRef<HTMLDivElement>(null);
  const [margin, setMargin] = useState(0);
  useLayoutEffect(() => {
    if (listRef.current && scrollEl) {
      const top = listRef.current.getBoundingClientRect().top - scrollEl.getBoundingClientRect().top + scrollEl.scrollTop;
      setMargin(top);
    }
  }, [scrollEl, rows.length]);
    const keys = useMemo(() => rows.map((r) => r.key), [rows]);
    const rowsRef = useRef(rows);
    rowsRef.current = rows;

    // selection (several songs) and dragging
    const [selecting, setSelecting] = useState(false);
    const [selected, setSelected] = useState<Set<string>>(() => new Set());
    const anchor = useRef<number | null>(null);
    const [drag, setDrag] = useState<Drag | null>(null);
    const dragRef = useRef<Drag | null>(null);
    /** after a move: indices of the moved rows in the new order, to select them again */
    const reselect = useRef<number[] | null>(null);
    const refocus = useRef<number | null>(null);
    const press = useRef<{ timer: number; x: number; y: number } | null>(null);
    const suppressClick = useRef(false);
    const touch = useRef(false);

    useEffect(() => {
      if (reselect.current) {
        const idx = reselect.current;
        reselect.current = null;
        setSelected(new Set(idx.map((i) => keys[i]).filter((k) => k !== undefined)));
      } else {
        // rows that are gone (list changed) leave the selection
        const all = new Set(keys);
        setSelected((s) => ([...s].every((k) => all.has(k)) ? s : new Set([...s].filter((k) => all.has(k)))));
      }
      if (refocus.current !== null) {
        const i = refocus.current;
        refocus.current = null;
        requestAnimationFrame(() => listRef.current?.querySelector<HTMLElement>(`[data-handle="${i}"]`)?.focus());
      }
    }, [keys]);

    const exitSelection = useCallback(() => {
      setSelecting(false);
      setSelected(new Set());
      anchor.current = null;
    }, []);
    useEffect(() => {
      if (!selecting) return;
      const onKey = (e: KeyboardEvent) => e.key === "Escape" && !dragRef.current && exitSelection();
      window.addEventListener("keydown", onKey);
      return () => window.removeEventListener("keydown", onKey);
    }, [selecting, exitSelection]);

    // keep the row being dragged rendered, else the browser loses the pointer
    const rangeExtractor = useCallback((r: Range) => {
      const list = defaultRangeExtractor(r);
      const from = dragRef.current?.from;
      if (from !== undefined && from < r.count && !list.includes(from)) {
        list.push(from);
        list.sort((a, b) => a - b);
      }
      return list;
    }, []);
    const v = useVirtualizer({
      count: rows.length,
      getScrollElement: () => scrollEl,
      estimateSize: () => ROW,
      overscan: 12,
      scrollMargin: margin,
      rangeExtractor,
    });
    useEffect(() => v.measure(), [ROW, v]);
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

    const toggle = (i: number, shift: boolean) => {
      const key = rows[i].key;
      setSelecting(true);
      setSelected((prev) => {
        const n = new Set(prev);
        if (shift && anchor.current !== null) for (const k of range(keys, anchor.current, i)) n.add(k);
        else if (n.has(key)) n.delete(key);
        else n.add(key);
        return n;
      });
      if (!shift || anchor.current === null) anchor.current = i;
    };

    const onRowClick = (e: React.MouseEvent, i: number) => {
      if (suppressClick.current) {
        suppressClick.current = false;
        return;
      }
      if (selecting || e.metaKey || e.ctrlKey || e.shiftKey) {
        e.preventDefault();
        toggle(i, e.shiftKey);
        return;
      }
      playRow(i);
    };

    // long press on touch screens starts the selection
    const onPressStart = (e: React.PointerEvent, i: number) => {
      touch.current = e.pointerType === "touch";
      if (!touch.current) return;
      const timer = window.setTimeout(() => {
        press.current = null;
        suppressClick.current = true;
        navigator.vibrate?.(10);
        if (!(selecting && selected.has(rows[i].key))) toggle(i, false);
      }, 500);
      press.current = { timer, x: e.clientX, y: e.clientY };
    };
    const onPressMove = (e: React.PointerEvent) => {
      const p = press.current;
      if (p && Math.hypot(e.clientX - p.x, e.clientY - p.y) > 10) {
        clearTimeout(p.timer);
        press.current = null;
      }
    };
    const onPressEnd = () => {
      if (press.current) clearTimeout(press.current.timer);
      press.current = null;
    };

    /** Moves rows to a gap and reports the new order. */
    const move = (moving: Set<string>, insert: number, focusHandle = false) => {
      const old = rowsRef.current.map((r) => r.key);
      const next = moveKeys(old, moving, insert);
      if (next.every((k, i) => k === old[i])) return;
      const idx = next.flatMap((k, i) => (moving.has(k) ? [i] : []));
      if (selecting) reselect.current = idx;
      if (focusHandle) refocus.current = idx[0];
      onReorder!(next);
    };
    const movingFor = (i: number) => (selecting && selected.has(rows[i].key) ? new Set(selected) : new Set([rows[i].key]));

    const startDrag = (e: React.PointerEvent, i: number) => {
      if (e.pointerType === "mouse" && e.button !== 0) return;
      e.preventDefault();
      e.stopPropagation();
      onPressEnd();
      const moving = movingFor(i);
      const label = moving.size > 1 ? tr("track.count", { count: moving.size }) : (rows[i].track?.title ?? "");
      const d = { moving, from: i, insert: i, y: e.clientY, label };
      dragRef.current = d;
      setDrag(d);
    };
    const dragging = drag !== null;
    useEffect(() => {
      if (!dragging) return;
      let raf = 0;
      const update = () => {
        const d = dragRef.current;
        if (!d || !listRef.current) return;
        const top = listRef.current.getBoundingClientRect().top;
        const insert = Math.max(0, Math.min(rowsRef.current.length, Math.round((d.y - top) / ROW)));
        dragRef.current = { ...d, insert };
        setDrag(dragRef.current);
      };
      const onMove = (e: PointerEvent) => {
        if (!dragRef.current) return;
        dragRef.current = { ...dragRef.current, y: e.clientY };
        update();
      };
      // scroll when the pointer is near the top or bottom edge
      const tick = () => {
        const d = dragRef.current;
        if (d && scrollEl) {
          const r = scrollEl.getBoundingClientRect();
          const top = r.top + 72;
          const bottom = r.bottom - dock - 72;
          const dy = d.y < top ? -Math.ceil((top - d.y) / 5) : d.y > bottom ? Math.ceil((d.y - bottom) / 5) : 0;
          if (dy) {
            scrollEl.scrollTop += dy;
            update();
          }
        }
        raf = requestAnimationFrame(tick);
      };
      raf = requestAnimationFrame(tick);
      const end = (drop: boolean) => {
        const d = dragRef.current;
        dragRef.current = null;
        setDrag(null);
        if (drop && d) move(d.moving, d.insert);
      };
      const onUp = () => end(true);
      const onCancel = () => end(false);
      const onKey = (e: KeyboardEvent) => e.key === "Escape" && end(false);
      window.addEventListener("pointermove", onMove);
      window.addEventListener("pointerup", onUp);
      window.addEventListener("pointercancel", onCancel);
      window.addEventListener("keydown", onKey);
      return () => {
        cancelAnimationFrame(raf);
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerup", onUp);
        window.removeEventListener("pointercancel", onCancel);
        window.removeEventListener("keydown", onKey);
      };
      // eslint-disable-next-line react-hooks/exhaustive-deps -- runs once per drag; reads the latest rows from refs
    }, [dragging]);

    /** Arrow keys on the grip move the row (or the selection) by one. */
    const onHandleKey = (e: React.KeyboardEvent, i: number) => {
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      e.preventDefault();
      const moving = movingFor(i);
      const idx = keys.flatMap((k, n) => (moving.has(k) ? [n] : []));
      const insert = e.key === "ArrowUp" ? Math.max(0, idx[0] - 1) : Math.min(keys.length, idx[idx.length - 1] + 2);
      move(moving, insert, true);
    };

    const selTracks = rows.filter((r) => selected.has(r.key) && r.track).map((r) => r.track!);
    const selIndices = rows.flatMap((r, i) => (selected.has(r.key) ? [i] : []));
    const allLiked = selTracks.length > 0 && selTracks.every((x) => x.liked);
    const likeSelected = async () => {
      const liked = !allLiked;
      try {
        for (const x of selTracks) {
          if (x.liked === liked) continue;
          await api.like(x.id, liked);
          usePlayer.getState().updateTrack({ id: x.id, liked });
        }
      } catch (e) {
        toastError(errorText(e));
      }
      void qc.invalidateQueries({ queryKey: ["tracks"] });
      void qc.invalidateQueries({ queryKey: ["playlist"] });
    };
    const offline = useOffline();
    const listTop = drag ? (listRef.current?.getBoundingClientRect().top ?? 0) : 0;

  return (
        <>
        {/* phones: the rows reach into the page margin, so their content lines up with the page and the margin is not doubled */}
        <div ref={listRef} role="list" className="max-md:-mx-2" style={{ height: v.getTotalSize(), position: "relative" }}>
          {v.getVirtualItems().map((item) => {
            const row = rows[item.index];
            const t = row.track;
            const active = !!t && current?.id === t.id;
            const isSelected = selecting && selected.has(row.key);
            return (
              <div
                key={row.key}
                role="listitem"
                aria-selected={selecting ? isSelected : undefined}
                className={clsx(
                  "group absolute inset-x-0 flex items-center gap-3 rounded-lg px-2 select-none [-webkit-touch-callout:none] md:px-3",
                  isSelected ? "bg-accent/15" : active ? "bg-raised/70" : "hover:bg-surface",
                  selecting && "cursor-pointer",
                  drag?.moving.has(row.key) && "opacity-40",
                )}
                style={{ height: ROW, transform: `translateY(${item.start - margin}px)` }}
                onClick={(e) => {
                  // taps in the song menu reach the row too (it opens in a portal): they are not taps on the row
                  if (!e.currentTarget.contains(e.target as Node)) return;
                  if (selecting) onRowClick(e, item.index);
                  // touch: a tap anywhere on the row plays the song
                  else if (touch.current && t && !(e.target as HTMLElement).closest("button, a, [data-play]")) onRowClick(e, item.index);
                }}
                onDoubleClick={(e) => !selecting && e.currentTarget.contains(e.target as Node) && playRow(item.index)}
                onPointerDown={(e) => e.currentTarget.contains(e.target as Node) && onPressStart(e, item.index)}
                onPointerMove={onPressMove}
                onPointerUp={onPressEnd}
                onPointerCancel={onPressEnd}
                onPointerLeave={onPressEnd}
                onContextMenu={(e) => touch.current && e.preventDefault()}
              >
                {onReorder && (
                  <button
                    data-handle={item.index}
                    className={clsx(
                      "-mr-1.5 -ml-1 flex h-10 w-6 shrink-0 cursor-grab touch-none items-center justify-center rounded text-faint hover:text-ink focus-visible:text-ink active:cursor-grabbing md:opacity-60 md:group-hover:opacity-100",
                      !selecting && "max-md:hidden",
                    )}
                    aria-label={tr("order.drag", { title: t ? t.title : "" })}
                    title={tr("order.dragHint")}
                    onPointerDown={(e) => startDrag(e, item.index)}
                    onClick={(e) => e.stopPropagation()}
                    onKeyDown={(e) => onHandleKey(e, item.index)}
                  >
                    <GripVertical className="size-4" />
                  </button>
                )}
                <button
                  className="relative size-12 shrink-0 overflow-hidden rounded-md md:size-10"
                  onClick={selecting ? undefined : (e) => onRowClick(e, item.index)}
                  disabled={!t && !selecting}
                  aria-label={t ? t.title : undefined}
                >
                  <Cover trackId={t?.hasCover ? t.id : null} className="size-12 md:size-10" />
                  {selecting && (
                    <span className={clsx("absolute inset-0 flex items-center justify-center", isSelected ? "bg-accent/70" : "bg-night/45")}>
                      <span
                        className={clsx(
                          "flex size-5 items-center justify-center rounded-full border-2",
                          isSelected ? "border-ink bg-ink text-accent" : "border-ink/80",
                        )}
                      >
                        {isSelected && <Check className="size-3.5" strokeWidth={3} />}
                      </span>
                    </span>
                  )}
                  {active && !selecting && (
                <Equalizer playing={playing} />
              )}
            </button>
            {t ? (
              <>
                                <div data-play className="min-w-0 flex-1 cursor-pointer" onClick={selecting ? undefined : (e) => onRowClick(e, item.index)}>
                                  <button className={clsx("block max-w-full truncate text-left text-[15px] font-medium", active && "text-accent")}>
                                    {t.title}
                                  </button>
                                  <span className="flex min-w-0 items-center gap-1.5 text-sm text-muted">
                                    <OfflineMark id={t.id} />
                                    <span className="truncate">
                                    {t.artist ? (
                                      <Link
                                        to={`/artist?name=${encodeURIComponent(t.artist)}`}
                                        // phones: the row is small, a tap on the artist plays the song
                                        className={clsx("hover:text-ink hover:underline max-md:pointer-events-none", selecting && "pointer-events-none")}
                                                                                onClick={(e) => e.stopPropagation()}
                                      >
                                        {t.artist}
                                      </Link>
                                    ) : (
                                      "—"
                                    )}
                                    </span>
                                  </span>
                                </div>
                {showAlbum && (
                  <span className="hidden w-1/4 truncate text-sm text-muted lg:block">
                    {t.album && (
                      <Link
                                              to={`/album?name=${encodeURIComponent(t.album)}&artist=${encodeURIComponent(t.artist)}`}
                                              className={clsx("hover:text-ink hover:underline", selecting && "pointer-events-none")}
                                            >
                        {t.album}
                      </Link>
                    )}
                  </span>
                )}
                                <span className="hidden w-36 min-w-0 text-xs leading-5 text-muted xl:block">
                                  <span className="block truncate">{t.genre}</span>
                                                                    <span className="block truncate text-faint" title={t.sourceHz ? `${t.sourceHz / 1000} kHz` : undefined}>
                                                                      {[quality(t), bpmText(t)].filter(Boolean).join(" · ")}
                                                                    </span>
                                </span>
                                                {!selecting && <LikeButton track={t} />}
                                                <span className="w-11 text-right text-sm text-muted tabular-nums max-md:hidden">{duration(t.durationMs)}</span>
                                                {selecting ? (
                                                  <span className="w-9 shrink-0" />
                                                ) : (
                                                  <TrackMenu
                                                    track={t}
                                                    onRemove={onRemove ? () => onRemove(item.index) : undefined}
                                                    onSelectMode={() => toggle(item.index, false)}
                                                  />
                                                )}
                                              </>
                                            ) : (
                                              <div
                className="flex min-w-0 flex-1 items-center gap-3"
                onClick={selecting ? undefined : (e) => (e.metaKey || e.ctrlKey || e.shiftKey) && onRowClick(e, item.index)}
              >
                {row.placeholder}
              </div>
                                            )}
                                          </div>
                                        );
                                      })}
                                      {drag && (
                                        <>
                                          <div
                                            className="pointer-events-none absolute inset-x-1 z-10 h-0.5 rounded-full bg-accent"
                                            style={{ transform: `translateY(${drag.insert * ROW - 1}px)` }}
                                          >
                                            <span className="absolute -top-[3px] -left-1 size-2 rounded-full bg-accent" />
                                          </div>
                                          <div
                                            className="glass-strong pointer-events-none absolute left-12 z-20 max-w-[70%] truncate rounded-full px-3 py-1.5 text-sm font-semibold shadow-xl shadow-black/40"
                                            style={{ transform: `translateY(${drag.y - listTop - 18}px)` }}
                                          >
                                            {drag.label}
                                          </div>
                                        </>
                                      )}
                                    </div>
                                    {selecting && (
                                      <div className="pointer-events-none sticky z-20 mt-4 flex justify-center" style={{ bottom: dock + 12 }}>
                                        <div
                                          role="toolbar"
                                          aria-label={tr("select.count", { count: selected.size })}
                                          className="glass-strong pointer-events-auto flex max-w-full flex-wrap items-center justify-center gap-0.5 rounded-2xl p-1.5 shadow-xl shadow-black/40 sm:flex-nowrap sm:rounded-full"
                                        >
                                          <button className="icon-btn shrink-0" aria-label={tr("select.done")} title={tr("select.done")} onClick={exitSelection}>
                                            <X className="size-5" />
                                          </button>
                                          <span className="shrink-0 px-1.5 text-sm font-semibold whitespace-nowrap tabular-nums">
                                            {tr("select.count", { count: selected.size })}
                                          </span>
                                          <button
                                            className="shrink-0 cursor-pointer rounded-full px-2.5 py-1.5 text-sm whitespace-nowrap text-muted hover:bg-surface hover:text-ink"
                                            onClick={() => setSelected(selected.size === rows.length ? new Set() : new Set(keys))}
                                          >
                                            {selected.size === rows.length ? tr("select.none") : tr("select.all")}
                                          </button>
                                          <span className="mx-1 hidden h-5 w-px shrink-0 bg-line sm:block" />
                                          <BarButton
                                            icon={ListStart}
                                            label={tr("queue.playNext")}
                                            disabled={!selTracks.length}
                                            onClick={() => {
                                              usePlayer.getState().playNext(selTracks);
                                              toast(tr("queue.addedNext"));
                                              exitSelection();
                                            }}
                                          />
                                          <BarButton
                                            icon={ListEnd}
                                            label={tr("queue.add")}
                                            disabled={!selTracks.length}
                                            onClick={() => {
                                              usePlayer.getState().enqueue(selTracks);
                                              toast(tr("queue.added"));
                                              exitSelection();
                                            }}
                                          />
                                          <BarButton
                                            icon={ListPlus}
                                            label={tr("playlist.addTo")}
                                            disabled={!selTracks.length}
                                            onClick={() => {
                                              dialogs({ addTo: selTracks });
                                              exitSelection();
                                            }}
                                          />
                                          <BarButton
                                            icon={Heart}
                                            label={allLiked ? tr("track.unlike") : tr("track.like")}
                                            disabled={!selTracks.length}
                                            active={allLiked}
                                            onClick={() => void likeSelected()}
                                          />
                                          <BarButton
                                            icon={CircleArrowDown}
                                            label={tr("offline.save")}
                                            disabled={!selTracks.length}
                                            onClick={() => {
                                              void offline.save(selTracks, (x) => toastError(tr("offline.failed", { title: x.title })));
                                              exitSelection();
                                            }}
                                          />
                                          {onReorder && (
                                            <>
                                              <span className="mx-1 hidden h-5 w-px shrink-0 bg-line sm:block" />
                                              <BarButton icon={ArrowUpToLine} label={tr("select.moveTop")} disabled={!selected.size} onClick={() => move(new Set(selected), 0)} />
                                              <BarButton
                                                icon={ArrowDownToLine}
                                                label={tr("select.moveBottom")}
                                                disabled={!selected.size}
                                                onClick={() => move(new Set(selected), rows.length)}
                                              />
                                            </>
                                          )}
                                          {onRemoveMany && (
                                            <BarButton
                                              icon={ListMinus}
                                              label={tr("playlist.removeFrom")}
                                              disabled={!selected.size}
                                              onClick={() => {
                                                onRemoveMany(selIndices);
                                                exitSelection();
                                              }}
                                            />
                                          )}
                                        </div>
                                      </div>
                                    )}
                                    </>
                                  );
                                }

                                function BarButton({
                                  icon: Icon,
                                  label,
                                  onClick,
                                  disabled,
                                  active,
                                }: {
                                  icon: typeof X;
                                  label: string;
                                  onClick: () => void;
                                  disabled?: boolean;
                                  active?: boolean;
                                }) {
                                  return (
                                    <button
                                      className={clsx("icon-btn shrink-0 disabled:cursor-default disabled:opacity-40", active && "text-rose hover:text-rose")}
                                      aria-label={label}
                                      title={label}
                                      disabled={disabled}
                                      onClick={onClick}
                                    >
                                      <Icon className={clsx("size-5", active && "fill-current")} />
                                    </button>
                                  );
                                }

function OfflineMark({ id }: { id: string }) {
  const saved = useOffline((s) => !!s.tracks[id]);
  const { t } = useTranslation();
  if (!saved) return null;
  // small mark in the artist line, like Spotify
  return (
    <span
      role="img"
      aria-label={t("offline.saved")}
      title={t("offline.saved")}
      className="flex size-3 shrink-0 items-center justify-center rounded-full bg-mint text-night"
    >
      <Check className="size-2.5" strokeWidth={3.5} />
    </span>
  );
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
      className={clsx("icon-btn", big && "size-10", liked && "text-rose hover:text-rose")}
      aria-pressed={liked}
      aria-label={liked ? t("track.unlike") : t("track.like")}
      onClick={() => {
        const next = !liked;
        haptic();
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

export function TrackMenu({ track, onRemove, onSelectMode }: { track: Track; onRemove?: () => void; onSelectMode?: () => void }) {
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
          <Menu.Item className={item} onSelect={() => { haptic(); usePlayer.getState().playNext([track]); toast(t("queue.addedNext")); }}>
            <ListStart className="size-4 text-muted" /> {t("queue.playNext")}
          </Menu.Item>
          <Menu.Item className={item} onSelect={() => { haptic(); usePlayer.getState().enqueue([track]); toast(t("queue.added")); }}>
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
                    {onSelectMode && (
                      <Menu.Item className={item} onSelect={onSelectMode}>
                        <ListChecks className="size-4 text-muted" /> {t("select.start")}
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
          <Menu.Item className={item} onSelect={() => downloadTrack(track)}>
            <Download className="size-4 text-muted" /> {t("track.download")}
          </Menu.Item>
          <Menu.Item className={item} onSelect={() => void shareTrack(track, t)}>
            <Share2 className="size-4 text-muted" /> {t("track.share")}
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
