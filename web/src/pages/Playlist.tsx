import * as Menu from "@radix-ui/react-dropdown-menu";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDownUp, Check, Heart, MoreHorizontal, Pencil, RefreshCw, Search, Trash2, X } from "lucide-react";
import { useContext, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router";
import { api, ApiError } from "../api/client";
import type { PendingItem, PlaylistItem } from "../api/types";
import { CollectionHeader, MosaicCover } from "../components/CollectionHeader";
import { LimitPicker } from "../components/LimitPicker";
import { ScrollContext, TrackList, type Row } from "../components/TrackList";
import { Confirm, Dialog, LoadError, Spinner, StatusDot } from "../components/ui";
import { errorText } from "../i18n";
import { dateTime, duration } from "../lib/format";
import { haptic } from "../lib/haptics";
import { toast, toastError } from "../lib/toast";
import { NotFound } from "./NotFound";

type SortKey = "custom" | "source" | "title" | "artist" | "album" | "added" | "duration";
type Sort = { key: SortKey; desc: boolean };
const SORT_KEYS: SortKey[] = ["custom", "source", "title", "artist", "album", "added", "duration"];
const DEFAULT_SORT: Sort = { key: "custom", desc: false };

function readSort(storeKey: string): Sort {
  try {
    const v = JSON.parse(localStorage.getItem(storeKey) ?? "null") as Sort | null;
    return v && SORT_KEYS.includes(v.key) ? { key: v.key, desc: !!v.desc } : DEFAULT_SORT;
  } catch {
    return DEFAULT_SORT;
  }
}

/** Sort of a playlist, remembered per playlist in this browser. */
function useSort(id: string): [Sort, (s: Sort) => void] {
  const storeKey = `wh.playlistSort.${id}`;
  const [state, setState] = useState(() => ({ storeKey, sort: readSort(storeKey) }));
  // another playlist opened: read its sort
  const sort = state.storeKey === storeKey ? state.sort : readSort(storeKey);
  return [
    sort,
    (s) => {
      setState({ storeKey, sort: s });
      if (s.key === DEFAULT_SORT.key && s.desc === DEFAULT_SORT.desc) localStorage.removeItem(storeKey);
      else localStorage.setItem(storeKey, JSON.stringify(s));
    },
  ];
}

const fields = (it: PlaylistItem) => ({
  title: it.track?.title ?? it.pending?.title ?? "",
  artist: it.track?.artist ?? it.pending?.artist ?? "",
  album: it.track?.album ?? "",
  duration: it.track?.durationMs ?? it.pending?.durationMs ?? 0,
});

/** Rank in the own order: imported playlists keep it apart from the source
 * order (songs not placed yet come last, in source order). */
const customRank = (it: PlaylistItem) => it.customRank ?? Number.MAX_SAFE_INTEGER;

/** Applies search and sort to the playlist entries. "custom" is the own
 * order, "source" the order of the source (imported playlists). */
function view(items: PlaylistItem[], query: string, sort: Sort, lang: string, manual: boolean): PlaylistItem[] {
  const q = query.trim().toLocaleLowerCase(lang);
  let list = items;
  if (q) {
    list = list.filter((it) => {
      const f = fields(it);
      return `${f.title}\n${f.artist}\n${f.album}`.toLocaleLowerCase(lang).includes(q);
    });
  }
  const coll = new Intl.Collator(lang, { sensitivity: "base", numeric: true });
  const cmp = (a: PlaylistItem, b: PlaylistItem): number => {
    const fa = fields(a);
    const fb = fields(b);
    switch (sort.key) {
      case "title":
        return coll.compare(fa.title, fb.title);
      case "artist":
        return coll.compare(fa.artist, fb.artist) || coll.compare(fa.album, fb.album) || coll.compare(fa.title, fb.title);
      case "album":
        // songs without album at the end
        return (fa.album ? 0 : 1) - (fb.album ? 0 : 1) || coll.compare(fa.album, fb.album) || a.position - b.position;
      case "added":
        return a.addedAt.localeCompare(b.addedAt);
            case "duration":
              return fa.duration - fb.duration;
            case "custom":
              return manual ? 0 : customRank(a) - customRank(b);
            default:
              return 0;
    }
  };
  const sorted = [...list].sort((a, b) => cmp(a, b) || a.position - b.position);
  return sort.desc ? sorted.reverse() : sorted;
}

export function PlaylistPage() {
  const { id = "" } = useParams();
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const nav = useNavigate();
  const { data, isPending, error } = useQuery({ queryKey: ["playlist", id], queryFn: () => api.playlist(id) });
  const [editOpen, setEditOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [likesOpen, setLikesOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [sort, setSort] = useSort(id);
  // phones: search and sort are hidden until the page is pulled down at the top, like Spotify
  const [find, setFind] = useState(false);
  useEffect(() => {
    setQuery("");
    setFind(false);
  }, [id]);
  const scrollEl = useContext(ScrollContext);
  useEffect(() => {
    if (!scrollEl || find) return;
    let y0: number | null = null;
    const start = (e: TouchEvent) => {
      y0 = scrollEl.scrollTop <= 0 ? e.touches[0].clientY : null;
    };
    const move = (e: TouchEvent) => {
      if (y0 !== null && e.touches[0].clientY - y0 > 60) {
        y0 = null;
        haptic();
        setFind(true);
      }
    };
    scrollEl.addEventListener("touchstart", start, { passive: true });
    scrollEl.addEventListener("touchmove", move, { passive: true });
    return () => {
      scrollEl.removeEventListener("touchstart", start);
      scrollEl.removeEventListener("touchmove", move);
    };
  }, [scrollEl, find]);
    const manualList = data?.playlist.source === "manual";
    // a manual playlist has one order only
    const activeSort: Sort = manualList && sort.key === "source" ? DEFAULT_SORT : sort;
    const shown = useMemo(
      () => view(data?.items ?? [], query, activeSort, i18n.language, manualList),
      // eslint-disable-next-line react-hooks/exhaustive-deps -- activeSort is derived from sort
      [data, query, activeSort.key, activeSort.desc, i18n.language, manualList],
    );
  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ["playlist", id] });
    void qc.invalidateQueries({ queryKey: ["playlists"] });
  };
  const sync = useMutation({
    mutationFn: () => api.syncPlaylist(id, true),
    onSuccess: () => toast(t("playlist.syncStarted")),
    onError: (e) => toastError(errorText(e)),
  });
  const update = useMutation({
    mutationFn: (p: { name?: string; description?: string; syncEnabled?: boolean; itemLimit?: number; asLikes?: boolean }) =>
      api.updatePlaylist(id, p),
    onSuccess: invalidate,
    onError: (e) => toastError(errorText(e)),
  });
    const remove = useMutation({
      mutationFn: (position: number) => api.removeFromPlaylist(id, position),
      onSuccess: invalidate,
      onError: (e) => toastError(errorText(e)),
    });
    const removeMany = useMutation({
      mutationFn: (positions: number[]) => api.removeFromPlaylistMany(id, positions),
      onSuccess: invalidate,
      onError: (e) => toastError(errorText(e)),
    });
    /** New own order: keys are the positions of all entries in the new order.
     * Shown at once, then stored. */
    const reorder = (keys: string[]) => {
      const old = qc.getQueryData<{ playlist: unknown; items: PlaylistItem[] }>(["playlist", id]);
      if (!old) return;
      const positions = keys.map(Number);
      const byPos = new Map(old.items.map((it) => [it.position, it]));
      const isManual = data?.playlist.source === "manual";
      const items = positions.map((pos, i) => (isManual ? { ...byPos.get(pos)!, position: i } : { ...byPos.get(pos)!, customRank: i }));
      qc.setQueryData(["playlist", id], { ...old, items: isManual ? items : old.items.map((it) => items.find((x) => x.position === it.position)!) });
      api.reorderPlaylist(id, positions).then(invalidate, (e) => {
        toastError(errorText(e));
        invalidate();
      });
    };

  if (isPending) return <Spinner className="text-accent" />;
  // stored data stays visible when a refresh fails (offline)
  if (!data) return error instanceof ApiError && (error.status === 404 || error.status === 400) ? <NotFound /> : <LoadError error={error} />;
  const { playlist: p, items } = data;
  const manual = p.source === "manual";
  const tracks = items.filter((x) => x.track).map((x) => x.track!);
  const covers = [...new Set(tracks.filter((x) => x.hasCover).map((x) => x.id))];
  const context = { label: p.name, href: `/playlist/${p.id}` };
  const pendingCount = items.length - tracks.length;
  // play follows what is shown: sorted and filtered
  const shownTracks = shown.filter((x) => x.track).map((x) => x.track!);

  const rows: Row[] = shown.map((it) => ({
    key: String(it.position),
    track: it.track,
    placeholder: it.pending ? <PendingRow item={it.pending} /> : null,
  }));

  const item = "flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm outline-none data-highlighted:bg-raised";
  // phones: only the search field is hidden until the page is pulled down; the sort stays in its place
  const searchField = (
            <div className="relative flex-1 md:max-w-xs">
              <Search className="pointer-events-none absolute top-1/2 left-3.5 size-[18px] -translate-y-1/2 text-faint md:left-3 md:size-4" />
              <input
                type="text"
                role="searchbox"
                enterKeyHint="search"
                className="field rounded-full py-2.5 pr-9 pl-10 md:py-1.5 md:pr-8 md:pl-9"
                placeholder={t("playlist.searchIn")}
                aria-label={t("playlist.searchIn")}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => e.key === "Escape" && setQuery("")}
              />
              {query && (
                <button className="icon-btn absolute top-1/2 right-1 size-8 -translate-y-1/2 md:right-0.5 md:size-7" aria-label={t("common.clear")} onClick={() => setQuery("")}>
                  <X className="size-3.5" />
                </button>
              )}
            </div>
  );
  return (
    <div>
      {items.length > 0 && (find || query) && <div className="mb-3 flex md:hidden">{searchField}</div>}
      <CollectionHeader
        kind={manual ? t("playlist.kind") : t("playlist.kindImported", { source: t(`source.${p.source}`) })}
        title={p.name}
        cover={<MosaicCover ids={p.imageUrl && !manual ? [] : covers} src={p.imageUrl} />}
        tracks={tracks}
        playOrder={shownTracks}
        context={context}
        meta={
          <>
            {p.description && <span className="w-full text-ink/80">{p.description}</span>}
            {!manual && p.lastSyncedAt && <span>{t("playlist.lastSync", { when: dateTime(p.lastSyncedAt, i18n.language) })}</span>}
            {pendingCount > 0 && <span className="text-accent">{t("playlist.pending", { count: pendingCount })}</span>}
            {!manual && p.itemLimit && <span>{t("playlist.limit.active", { count: p.itemLimit })}</span>}
          </>
        }
        actions={
          <>
            <Menu.Root modal={false}>
              <Menu.Trigger className="icon-btn" aria-label={t("track.more")}>
                <MoreHorizontal className="size-5" />
              </Menu.Trigger>
              <Menu.Portal>
                <Menu.Content align="start" sideOffset={4} className="glass-strong z-50 min-w-56 rounded-xl p-1">
                  {!manual && (
                    <Menu.Item className={item} disabled={sync.isPending} onSelect={() => sync.mutate()}>
                      <RefreshCw className={sync.isPending ? "size-4 animate-spin text-muted" : "size-4 text-muted"} /> {t("playlist.syncNow")}
                    </Menu.Item>
                  )}
                  <Menu.Item className={item} onSelect={() => setEditOpen(true)}>
                    <Pencil className="size-4 text-muted" /> {t("playlist.edit")}
                  </Menu.Item>
                  {!manual && (
                    <Menu.CheckboxItem
                      className={item}
                      checked={p.syncEnabled}
                      onCheckedChange={(c) => update.mutate({ syncEnabled: c })}
                    >
                      <RefreshCw className="size-4 text-muted" />
                      <span className="flex-1">{t("playlist.autoSync")}</span>
                      <span className={p.syncEnabled ? "text-mint" : "text-faint"}>{p.syncEnabled ? t("common.on") : t("common.off")}</span>
                    </Menu.CheckboxItem>
                  )}
                  {!manual && !p.asLikes && (
                    <Menu.Item className={item} onSelect={() => setLikesOpen(true)}>
                      <Heart className="size-4 text-muted" /> {t("likes.useAsLiked")}
                    </Menu.Item>
                  )}
                  <Menu.Separator className="my-1 h-px bg-line" />
                  <Menu.Item className={`${item} text-coral`} onSelect={() => setDeleteOpen(true)}>
                    <Trash2 className="size-4" /> {t("playlist.delete")}
                  </Menu.Item>
                </Menu.Content>
              </Menu.Portal>
            </Menu.Root>
          </>
        }
      />
      {p.syncError && (
        <p role="alert" className="mb-4 rounded-xl bg-coral/10 px-4 py-3 text-sm text-coral">
          {t("playlist.syncError")}: {p.syncError}
        </p>
      )}
      {items.length === 0 ? (
        <p className="text-sm text-muted">{manual ? t("playlist.emptyManual") : t("playlist.emptyImported")}</p>
      ) : (
        <>
          <div className="mb-3 flex items-center gap-2">
            <div className="flex max-w-xs flex-1 max-md:hidden">{searchField}</div>
            <span className="flex-1" />
            <SortMenu sort={activeSort} onChange={setSort} imported={!manual} />
          </div>
          {shown.length === 0 ? (
            <p className="py-6 text-sm text-muted">{t("playlist.noMatch", { query: query.trim() })}</p>
          ) : (
                        <TrackList
                          rows={rows}
                          context={context}
                          onRemove={manual ? (i) => remove.mutate(shown[i].position) : undefined}
                          onRemoveMany={manual ? (idx) => removeMany.mutate(idx.map((i) => shown[i].position)) : undefined}
                          // the own order can be changed when it is shown unfiltered
                          onReorder={activeSort.key === "custom" && !activeSort.desc && !query.trim() ? reorder : undefined}
                        />
          )}
        </>
      )}
      <EditPlaylist
        open={editOpen}
        onOpenChange={setEditOpen}
        name={p.name}
        description={p.description}
        imported={!manual}
        itemLimit={p.itemLimit ?? 0}
        onSave={(v) =>
          update.mutate(v, {
            onSuccess: () => {
              setEditOpen(false);
              if (!manual && v.itemLimit !== (p.itemLimit ?? 0)) toast(t("playlist.syncStarted"));
            },
          })
        }
      />
      <Confirm
        open={likesOpen}
        onOpenChange={setLikesOpen}
        title={t("likes.useTitle")}
        text={t("likes.useText", { name: p.name })}
        confirm={t("likes.useAsLiked")}
        danger={false}
        onConfirm={() =>
          update.mutate(
            { asLikes: true },
            {
              onSuccess: () => {
                void qc.invalidateQueries({ queryKey: ["tracks"] });
                void qc.invalidateQueries({ queryKey: ["likeSources"] });
                toast(t("likes.useDone"));
                nav("/liked");
              },
            },
          )
        }
      />
      <Confirm
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={t("playlist.deleteTitle")}
        text={t(manual ? "playlist.deleteText" : "playlist.deleteTextImported", { name: p.name })}
        confirm={t("playlist.delete")}
        onConfirm={() =>
          api.deletePlaylist(p.id).then(
            () => {
              void qc.invalidateQueries({ queryKey: ["playlists"] });
              nav("/library?tab=playlists");
            },
            (e) => toastError(errorText(e)),
          )
        }
      />
    </div>
  );
}

function SortMenu({ sort, onChange, imported }: { sort: Sort; onChange: (s: Sort) => void; imported: boolean }) {
  const { t } = useTranslation();
  const item = "flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm outline-none data-highlighted:bg-raised";
  const changed = sort.key !== DEFAULT_SORT.key || sort.desc !== DEFAULT_SORT.desc;
  return (
    <Menu.Root modal={false}>
      <Menu.Trigger className={`btn btn-ghost py-1.5 text-sm ${changed ? "text-ink" : "text-muted"}`}>
        {t(`playlist.sort.${sort.key}`)}
        <ArrowDownUp className="size-4" />
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Content align="end" sideOffset={4} className="glass-strong z-50 min-w-52 rounded-xl p-1">
          <Menu.Label className="px-3 pt-2 pb-1 text-xs font-semibold text-faint">{t("playlist.sort.label")}</Menu.Label>
          <Menu.RadioGroup
            value={sort.key}
            // a new key starts with the direction people expect: newest and longest first
            onValueChange={(k) => onChange({ key: k as SortKey, desc: k === "added" || k === "duration" })}
          >
                        {SORT_KEYS.filter((k) => imported || k !== "source").map((k) => (
              <Menu.RadioItem key={k} value={k} className={item}>
                <span className="flex-1">{t(`playlist.sort.${k}`)}</span>
                <Menu.ItemIndicator>
                  <Check className="size-4 text-accent" />
                </Menu.ItemIndicator>
              </Menu.RadioItem>
            ))}
          </Menu.RadioGroup>
          <Menu.Separator className="my-1 h-px bg-line" />
          <Menu.RadioGroup value={sort.desc ? "desc" : "asc"} onValueChange={(d) => onChange({ ...sort, desc: d === "desc" })}>
            {(["asc", "desc"] as const).map((d) => (
              <Menu.RadioItem key={d} value={d} className={item}>
                <span className="flex-1">{t(`playlist.sort.${d}`)}</span>
                <Menu.ItemIndicator>
                  <Check className="size-4 text-accent" />
                </Menu.ItemIndicator>
              </Menu.RadioItem>
            ))}
          </Menu.RadioGroup>
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  );
}

function PendingRow({ item }: { item: PendingItem }) {
  const { t } = useTranslation();
  return (
    <>
      <span className="min-w-0 flex-1 opacity-60">
        {/* phones: the status dot sits in the title line */}
        <span className="flex items-center gap-2">
          <span className="truncate text-[15px] font-medium">{item.title}</span>
          <span className="flex md:hidden">
            <StatusDot status={item.status} />
          </span>
        </span>
        <span className="block truncate text-sm text-muted">{item.artist}</span>
      </span>
      <span className="flex shrink-0 items-center gap-2 text-xs text-muted max-md:hidden">
        <StatusDot status={item.status} />
        {item.status === "needs_review" ? (
          <Link to="/downloads?tab=review" className="font-semibold text-accent hover:underline">
            {t("status.needs_review")}
          </Link>
        ) : item.status === "failed" ? (
          <Link to="/downloads?tab=failed" className="text-coral hover:underline" title={item.error}>
            {t("status.failed")}
          </Link>
        ) : (
          <span className="hidden sm:inline">{t(`status.${item.status}`)}</span>
        )}
      </span>
      <span className="w-11 text-right text-sm text-faint tabular-nums max-md:hidden">{item.durationMs ? duration(item.durationMs) : ""}</span>
      <span className="w-9 max-md:hidden" />
    </>
  );
}

function EditPlaylist({
  open,
  onOpenChange,
  name,
  description,
  imported,
  itemLimit,
  onSave,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  name: string;
  description: string;
  imported: boolean;
  itemLimit: number;
  onSave: (v: { name: string; description: string; itemLimit?: number }) => void;
}) {
  const { t } = useTranslation();
  const [form, setForm] = useState({ name, description, itemLimit });
  useEffect(() => {
    if (open) setForm({ name, description, itemLimit });
  }, [open, name, description, itemLimit]);
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t("playlist.edit")}>
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (form.name.trim())
            onSave({
              name: form.name.trim(),
              description: form.description.trim(),
              ...(imported ? { itemLimit: form.itemLimit } : {}),
            });
        }}
      >
        <div>
          <label className="label" htmlFor="pl-name">
            {t("playlist.name")}
          </label>
          <input id="pl-name" className="field" value={form.name} maxLength={200} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        </div>
        <div>
          <label className="label" htmlFor="pl-desc">
            {t("playlist.description")}
          </label>
          <textarea
            id="pl-desc"
            className="field min-h-24"
            value={form.description}
            maxLength={2000}
            onChange={(e) => setForm({ ...form, description: e.target.value })}
          />
        </div>
        {imported && open && <LimitPicker id="pl-limit" value={form.itemLimit} onChange={(v) => setForm({ ...form, itemLimit: v })} />}
        <div className="flex justify-end gap-2 pt-2">
          <button type="button" className="btn btn-ghost" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </button>
          <button className="btn btn-primary" disabled={!form.name.trim()}>
            {t("common.save")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
