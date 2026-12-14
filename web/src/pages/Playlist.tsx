import * as Menu from "@radix-ui/react-dropdown-menu";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { MoreHorizontal, Pencil, RefreshCw, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router";
import { api } from "../api/client";
import type { PendingItem } from "../api/types";
import { CollectionHeader, MosaicCover } from "../components/CollectionHeader";
import { TrackList, type Row } from "../components/TrackList";
import { Confirm, Dialog, Spinner, StatusDot } from "../components/ui";
import { errorText } from "../i18n";
import { dateTime, duration } from "../lib/format";
import { toast, toastError } from "../lib/toast";
import { NotFound } from "./NotFound";

export function PlaylistPage() {
  const { id = "" } = useParams();
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const nav = useNavigate();
  const { data, isPending, error } = useQuery({ queryKey: ["playlist", id], queryFn: () => api.playlist(id) });
  const [editOpen, setEditOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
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
    mutationFn: (p: { name?: string; description?: string; syncEnabled?: boolean }) => api.updatePlaylist(id, p),
    onSuccess: invalidate,
    onError: (e) => toastError(errorText(e)),
  });
  const remove = useMutation({
    mutationFn: (position: number) => api.removeFromPlaylist(id, position),
    onSuccess: invalidate,
    onError: (e) => toastError(errorText(e)),
  });

  if (isPending) return <Spinner className="text-amber" />;
  if (error || !data) return <NotFound />;
  const { playlist: p, items } = data;
  const manual = p.source === "manual";
  const tracks = items.filter((x) => x.track).map((x) => x.track!);
  const covers = [...new Set(tracks.filter((x) => x.hasCover).map((x) => x.id))];
  const context = { label: p.name, href: `/playlist/${p.id}` };
  const pendingCount = items.length - tracks.length;

  const rows: Row[] = items.map((it) => ({
    key: String(it.position),
    track: it.track,
    placeholder: it.pending ? <PendingRow item={it.pending} /> : null,
  }));

  const item = "flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm outline-none data-highlighted:bg-raised";
  return (
    <div>
      <CollectionHeader
        kind={manual ? t("playlist.kind") : t("playlist.kindImported", { source: t(`source.${p.source}`) })}
        title={p.name}
        cover={<MosaicCover ids={p.imageUrl && !manual ? [] : covers} src={p.imageUrl} />}
        tracks={tracks}
        context={context}
        meta={
          <>
            {p.description && <span className="w-full text-ink/80">{p.description}</span>}
            {!manual && p.lastSyncedAt && <span>{t("playlist.lastSync", { when: dateTime(p.lastSyncedAt, i18n.language) })}</span>}
            {pendingCount > 0 && <span className="text-amber">{t("playlist.pending", { count: pendingCount })}</span>}
          </>
        }
        actions={
          <>
            {!manual && (
              <button className="btn btn-ghost" disabled={sync.isPending} onClick={() => sync.mutate()}>
                <RefreshCw className={sync.isPending ? "size-4 animate-spin" : "size-4"} /> {t("playlist.syncNow")}
              </button>
            )}
            <Menu.Root modal={false}>
              <Menu.Trigger className="icon-btn" aria-label={t("track.more")}>
                <MoreHorizontal className="size-5" />
              </Menu.Trigger>
              <Menu.Portal>
                <Menu.Content align="start" sideOffset={4} className="z-50 min-w-56 rounded-xl border border-line bg-surface p-1 shadow-2xl shadow-black/40">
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
        <TrackList rows={rows} context={context} onRemove={manual ? (i) => remove.mutate(items[i].position) : undefined} />
      )}
      <EditPlaylist
        open={editOpen}
        onOpenChange={setEditOpen}
        name={p.name}
        description={p.description}
        onSave={(v) => update.mutate(v, { onSuccess: () => setEditOpen(false) })}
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
              nav("/playlists");
            },
            (e) => toastError(errorText(e)),
          )
        }
      />
    </div>
  );
}

function PendingRow({ item }: { item: PendingItem }) {
  const { t } = useTranslation();
  return (
    <>
      <span className="min-w-0 flex-1 opacity-60">
        <span className="block truncate text-[15px] font-medium">{item.title}</span>
        <span className="block truncate text-sm text-muted">{item.artist}</span>
      </span>
      <span className="flex shrink-0 items-center gap-2 text-xs text-muted">
        <StatusDot status={item.status} />
        {item.status === "needs_review" ? (
          <Link to="/downloads?tab=review" className="font-semibold text-amber hover:underline">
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
      <span className="w-11 text-right text-sm text-faint tabular-nums">{item.durationMs ? duration(item.durationMs) : ""}</span>
      <span className="w-9" />
    </>
  );
}

function EditPlaylist({
  open,
  onOpenChange,
  name,
  description,
  onSave,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  name: string;
  description: string;
  onSave: (v: { name: string; description: string }) => void;
}) {
  const { t } = useTranslation();
  const [form, setForm] = useState({ name, description });
  useEffect(() => {
    if (open) setForm({ name, description });
  }, [open, name, description]);
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t("playlist.edit")}>
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (form.name.trim()) onSave({ name: form.name.trim(), description: form.description.trim() });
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
