import * as Menu from "@radix-ui/react-dropdown-menu";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Heart, HeartOff, ListFilter, MoreHorizontal, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { api } from "../api/client";
import { CollectionHeader } from "../components/CollectionHeader";
import { LimitPicker } from "../components/LimitPicker";
import { TrackList } from "../components/TrackList";
import { Confirm, Dialog, Empty, LoadError, Spinner } from "../components/ui";
import { errorText } from "../i18n";
import { dateTime } from "../lib/format";
import { toast, toastError } from "../lib/toast";
import type { Playlist, Track } from "../api/types";

const SORTS = ["custom", "liked", "title", "artist", "album", "plays"];

export function Liked() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
    const qc = useQueryClient();
    const sort = SORTS.includes(params.get("sort") ?? "") ? params.get("sort")! : "custom";
    const key = ["tracks", "liked", sort];
    const { data, isPending, error } = useQuery({ queryKey: key, queryFn: () => api.tracks({ liked: true, sort }) });
    /** New own order (keys are track ids): shown at once, then stored. */
    const reorder = (ids: string[]) => {
      const old = qc.getQueryData<{ tracks: Track[]; total: number }>(key);
      if (!old) return;
      const byId = new Map(old.tracks.map((x) => [x.id, x]));
      qc.setQueryData(key, { ...old, tracks: ids.map((x) => byId.get(x)!) });
      const done = () => void qc.invalidateQueries({ queryKey: ["tracks", "liked"] });
      api.reorderLikes(ids).then(done, (e) => {
        toastError(errorText(e));
        done();
      });
    };
  const tracks = data?.tracks ?? [];
  const context = { label: t("nav.liked"), href: "/liked" };
  return (
    <div>
      <CollectionHeader
        kind={t("playlist.kind")}
        title={t("nav.liked")}
        cover={
          <div className="flex size-full items-center justify-center bg-linear-135 from-rose to-accent text-night">
            <Heart className="size-16 fill-current" />
          </div>
        }
        tracks={tracks}
        context={context}
      />
      <LikeSources />
      {tracks.length > 1 && (
        <div className="mb-4 flex justify-end">
          <select
            className="field w-auto cursor-pointer rounded-full py-1.5"
            value={sort}
            onChange={(e) => setParams(e.target.value === "custom" ? {} : { sort: e.target.value }, { replace: true })}
            aria-label={t("library.sort")}
          >
            {SORTS.map((s) => (
              <option key={s} value={s}>
                {t(`library.sortBy.${s}`)}
              </option>
            ))}
          </select>
        </div>
      )}
      {isPending ? (
        <Spinner className="text-accent" />
      ) : !data ? (
        <LoadError error={error} />
      ) : tracks.length === 0 ? (
        <Empty icon={<Heart className="size-7" />} title={t("liked.emptyTitle")} text={t("liked.emptyText")} />
      ) : (
                <TrackList
                  rows={tracks.map((tr) => ({ key: tr.id, track: tr }))}
                  context={context}
                  onReorder={sort === "custom" && tracks.length === data?.total ? reorder : undefined}
                />
      )}
    </div>
  );
}

/** Imported playlists that feed the liked songs: sync state and settings. */
function LikeSources() {
  const { data } = useQuery({ queryKey: ["likeSources"], queryFn: api.likeSources });
  if (!data?.length) return null;
  return (
    <ul className="mb-4 space-y-2">
      {data.map((p) => (
        <LikeSource key={p.id} p={p} />
      ))}
    </ul>
  );
}

function LikeSource({ p }: { p: Playlist }) {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const [limitOpen, setLimitOpen] = useState(false);
  const [stopOpen, setStopOpen] = useState(false);
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ["likeSources"] });
    void qc.invalidateQueries({ queryKey: ["playlists"] });
    void qc.invalidateQueries({ queryKey: ["tracks"] });
  };
  const sync = useMutation({
    mutationFn: () => api.syncPlaylist(p.id, true),
    onSuccess: () => toast(t("playlist.syncStarted")),
    onError: (e) => toastError(errorText(e)),
  });
  const update = useMutation({
    mutationFn: (v: { itemLimit?: number; asLikes?: boolean }) => api.updatePlaylist(p.id, v),
    onSuccess: refresh,
    onError: (e) => toastError(errorText(e)),
  });
  const missing = p.itemCount - p.readyCount;
  const item = "flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm outline-none data-highlighted:bg-raised";
  return (
    <li className="flex items-center gap-3 rounded-xl bg-surface px-3 py-2.5">
      <RefreshCw className={sync.isPending ? "size-4 shrink-0 animate-spin text-muted" : "size-4 shrink-0 text-muted"} />
      <div className="min-w-0 flex-1 text-sm">
        <p className="truncate">
          {t("likes.fedBy")}{" "}
          <Link to={`/playlist/${p.id}`} className="font-semibold hover:underline">
            {p.name}
          </Link>
        </p>
        <p className="text-xs text-muted">
          {[
            p.lastSyncedAt ? t("playlist.lastSync", { when: dateTime(p.lastSyncedAt, i18n.language) }) : t("likes.notSynced"),
            p.itemLimit ? t("playlist.limit.active", { count: p.itemLimit }) : null,
            missing > 0 ? t("playlist.pendingShort", { count: missing }) : null,
          ]
            .filter(Boolean)
            .join(" · ")}
        </p>
        {p.syncError && (
          <p role="alert" className="mt-0.5 truncate text-xs text-coral" title={p.syncError}>
            {t("playlist.syncError")}: {p.syncError}
          </p>
        )}
      </div>
      <Menu.Root modal={false}>
        <Menu.Trigger className="icon-btn" aria-label={t("track.more")}>
          <MoreHorizontal className="size-5" />
        </Menu.Trigger>
        <Menu.Portal>
          <Menu.Content align="end" sideOffset={4} className="glass-strong z-50 min-w-56 rounded-xl p-1">
            <Menu.Item className={item} disabled={sync.isPending} onSelect={() => sync.mutate()}>
              <RefreshCw className="size-4 text-muted" /> {t("playlist.syncNow")}
            </Menu.Item>
            <Menu.Item className={item} onSelect={() => setLimitOpen(true)}>
              <ListFilter className="size-4 text-muted" /> {t("playlist.limit.label")}
            </Menu.Item>
            <Menu.Separator className="my-1 h-px bg-line" />
            <Menu.Item className={`${item} text-coral`} onSelect={() => setStopOpen(true)}>
              <HeartOff className="size-4" /> {t("likes.stop")}
            </Menu.Item>
          </Menu.Content>
        </Menu.Portal>
      </Menu.Root>
      <LimitDialog
        open={limitOpen}
        onOpenChange={setLimitOpen}
        value={p.itemLimit ?? 0}
        onSave={(v) =>
          update.mutate(
            { itemLimit: v },
            {
              onSuccess: () => {
                setLimitOpen(false);
                if (v !== (p.itemLimit ?? 0)) toast(t("playlist.syncStarted"));
              },
            },
          )
        }
      />
      <Confirm
        open={stopOpen}
        onOpenChange={setStopOpen}
        title={t("likes.stopTitle")}
        text={t("likes.stopText", { name: p.name })}
        confirm={t("likes.stop")}
        onConfirm={() => update.mutate({ asLikes: false })}
      />
    </li>
  );
}

function LimitDialog({
  open,
  onOpenChange,
  value,
  onSave,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  value: number;
  onSave: (v: number) => void;
}) {
  const { t } = useTranslation();
  const [limit, setLimit] = useState(value);
  useEffect(() => {
    if (open) setLimit(value);
  }, [open, value]);
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t("playlist.limit.label")}>
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          onSave(limit);
        }}
      >
        {open && <LimitPicker id="likes-limit" value={limit} onChange={setLimit} />}
        <p className="text-xs text-muted">{t("likes.limitHint")}</p>
        <div className="flex justify-end gap-2 pt-2">
          <button type="button" className="btn btn-ghost" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </button>
          <button className="btn btn-primary">{t("common.save")}</button>
        </div>
      </form>
    </Dialog>
  );
}
