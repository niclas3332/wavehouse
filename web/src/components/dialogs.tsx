import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Heart, ListPlus, Plus } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { create } from "zustand";
import { api } from "../api/client";
import type { Track } from "../api/types";
import { errorText } from "../i18n";
import { toast, toastError } from "../lib/toast";
import { CastPinDialog } from "../player/Devices";
import { usePlayer } from "../player/store";
import { Confirm, Cover, Dialog } from "./ui";

interface DialogState {
  addTo: Track[] | null;
  edit: Track | null;
  remove: Track | null;
  newPlaylist: { tracks: Track[] } | null;
  set: (s: Partial<Omit<DialogState, "set">>) => void;
}

/** Dialogs opened from track menus anywhere in the app; rendered once in the layout. */
export const useDialogs = create<DialogState>((set) => ({
  addTo: null,
  edit: null,
  remove: null,
  newPlaylist: null,
  set: (s) => set(s),
}));

export function GlobalDialogs() {
  return (
    <>
      <AddToPlaylistDialog />
      <NewPlaylistDialog />
      <EditTrackDialog />
      <DeleteTrackDialog />
      <CastPinDialog />
    </>
  );
}

function AddToPlaylistDialog() {
  const { t } = useTranslation();
  const tracks = useDialogs((s) => s.addTo);
  const set = useDialogs((s) => s.set);
  const qc = useQueryClient();
  const { data: playlists } = useQuery({ queryKey: ["playlists"], queryFn: api.playlists, enabled: !!tracks });
  const add = useMutation({
    mutationFn: ({ id }: { id: string; name: string }) => api.addToPlaylist(id, tracks!.map((x) => x.id)),
    onSuccess: (_d, v) => {
      toast(t("playlist.added", { count: tracks!.length, name: v.name }));
      void qc.invalidateQueries({ queryKey: ["playlists"] });
      void qc.invalidateQueries({ queryKey: ["playlist", v.id] });
      set({ addTo: null });
    },
    onError: (e) => toastError(errorText(e)),
  });
  const manual = (playlists ?? []).filter((p) => p.source === "manual");
  // liked songs are a playlist too: all songs liked already means the entry removes them
  const allLiked = !!tracks?.length && tracks.every((x) => x.liked);
  const like = useMutation({
    mutationFn: async () => {
      for (const x of tracks!) {
        if (x.liked === !allLiked) continue;
        await api.like(x.id, !allLiked);
        usePlayer.getState().updateTrack({ id: x.id, liked: !allLiked });
      }
    },
    onSuccess: () => {
      toast(allLiked ? t("liked.removed") : t("playlist.added", { count: tracks!.length, name: t("nav.liked") }));
      set({ addTo: null });
    },
    onError: (e) => toastError(errorText(e)),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["tracks"] });
      void qc.invalidateQueries({ queryKey: ["playlist"] });
    },
  });
  return (
    <Dialog
      open={!!tracks}
      onOpenChange={(o) => !o && set({ addTo: null })}
      title={t("playlist.addTo")}
      description={tracks?.length === 1 ? `${tracks[0].title} · ${tracks[0].artist}` : t("track.count", { count: tracks?.length ?? 0 })}
    >
      <ul className="-mx-2 max-h-80 overflow-y-auto scroll-thin">
        <li>
          <button
            className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left hover:bg-raised"
            onClick={() => set({ addTo: null, newPlaylist: { tracks: tracks ?? [] } })}
          >
            <span className="flex size-10 items-center justify-center rounded-md bg-accent text-night">
              <Plus className="size-5" />
            </span>
            <span className="font-semibold">{t("playlist.new")}</span>
          </button>
        </li>
        <li>
          <button
            disabled={like.isPending}
            aria-pressed={allLiked}
            className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left hover:bg-raised"
            onClick={() => like.mutate()}
          >
            <span className="flex size-10 items-center justify-center rounded-md bg-linear-135 from-rose to-accent text-night">
              <Heart className="size-5 fill-current" />
            </span>
            <span className="min-w-0 flex-1 font-medium">{t("nav.liked")}</span>
            {allLiked && <Check className="size-5 text-accent" />}
          </button>
        </li>
        {manual.map((p) => (
          <li key={p.id}>
            <button
              disabled={add.isPending}
              className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left hover:bg-raised"
              onClick={() => add.mutate({ id: p.id, name: p.name })}
            >
              <Cover trackId={p.coverTrackId} src={p.imageUrl} className="size-10 rounded-md" />
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{p.name}</span>
                <span className="block text-xs text-muted">{t("track.count", { count: p.itemCount })}</span>
              </span>
            </button>
          </li>
        ))}
      </ul>
      {manual.length === 0 && <p className="mt-2 text-sm text-muted">{t("playlist.onlyManualHint")}</p>}
    </Dialog>
  );
}

function NewPlaylistDialog() {
  const { t } = useTranslation();
  const state = useDialogs((s) => s.newPlaylist);
  const set = useDialogs((s) => s.set);
  const [name, setName] = useState("");
  const qc = useQueryClient();
  useEffect(() => {
    if (state) setName("");
  }, [state]);
  const create = useMutation({
    mutationFn: async () => {
      const p = await api.createPlaylist(name.trim());
      if (state?.tracks.length) await api.addToPlaylist(p.id, state.tracks.map((x) => x.id));
      return p;
    },
    onSuccess: (p) => {
      toast(t("playlist.created", { name: p.name }));
      void qc.invalidateQueries({ queryKey: ["playlists"] });
      set({ newPlaylist: null });
    },
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <Dialog open={!!state} onOpenChange={(o) => !o && set({ newPlaylist: null })} title={t("playlist.new")}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) create.mutate();
        }}
      >
        <label className="label" htmlFor="np-name">
          {t("playlist.name")}
        </label>
        <input id="np-name" className="field" autoFocus value={name} maxLength={200} onChange={(e) => setName(e.target.value)} />
        <div className="mt-5 flex justify-end gap-2">
          <button type="button" className="btn btn-ghost" onClick={() => set({ newPlaylist: null })}>
            {t("common.cancel")}
          </button>
          <button className="btn btn-primary" disabled={!name.trim() || create.isPending}>
            <ListPlus className="size-4" />
            {t("playlist.create")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

function EditTrackDialog() {
  const { t } = useTranslation();
  const track = useDialogs((s) => s.edit);
  const set = useDialogs((s) => s.set);
  const qc = useQueryClient();
        const [form, setForm] = useState({ title: "", artist: "", album: "", genre: "" });
        const [bpm, setBpm] = useState("");
        useEffect(() => {
          if (track) setForm({ title: track.title, artist: track.artist, album: track.album, genre: track.genre ?? "" });
          if (track) setBpm(track.bpm ? String(Math.round(track.bpm * 10) / 10) : "");
        }, [track]);
      const bpmValue = bpm.trim() === "" ? null : Number(bpm.replace(",", "."));
      const bpmValid = bpmValue === null || (Number.isFinite(bpmValue) && bpmValue >= 20 && bpmValue <= 400);
      const scaleBpm = (f: number) => bpmValue && setBpm(String(Math.round(bpmValue * f * 10) / 10));
      const save = useMutation({
        mutationFn: () => api.updateTrack(track!.id, { ...form, bpm: bpmValue }),
        onSuccess: () => {
          usePlayer.getState().updateTrack({ id: track!.id, ...form, bpm: bpmValue });
      void qc.invalidateQueries({ queryKey: ["tracks"] });
      void qc.invalidateQueries({ queryKey: ["playlist"] });
      set({ edit: null });
    },
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <Dialog open={!!track} onOpenChange={(o) => !o && set({ edit: null })} title={t("track.edit")}>
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
                {(["title", "artist", "album", "genre"] as const).map((k) => (
          <div key={k}>
            <label className="label" htmlFor={`et-${k}`}>
              {t(`track.${k}`)}
            </label>
            <input
              id={`et-${k}`}
              className="field"
              value={form[k]}
              required={k === "title"}
                            maxLength={k === "genre" ? 100 : 300}
                            onChange={(e) => setForm({ ...form, [k]: e.target.value })}
                          />
                        </div>
                      ))}
                      <div>
                        <label className="label" htmlFor="et-bpm">
                          {t("track.bpm")}
                        </label>
                        <div className="flex gap-2">
                          <input
                            id="et-bpm"
                            className="field w-32"
                            inputMode="decimal"
                            value={bpm}
                            aria-invalid={!bpmValid}
                            onChange={(e) => setBpm(e.target.value)}
                          />
                          <button type="button" className="btn btn-ghost px-3" disabled={!bpmValue || !bpmValid} title={t("track.bpmHalf")} aria-label={t("track.bpmHalf")} onClick={() => scaleBpm(0.5)}>
                            ½
                          </button>
                          <button type="button" className="btn btn-ghost px-3" disabled={!bpmValue || !bpmValid} title={t("track.bpmDouble")} aria-label={t("track.bpmDouble")} onClick={() => scaleBpm(2)}>
                            ×2
                          </button>
                        </div>
                        <p className={bpmValid ? "mt-1 text-xs text-muted" : "mt-1 text-xs text-coral"}>{t("track.bpmHint")}</p>
                      </div>
        <div className="flex justify-end gap-2 pt-2">
          <button type="button" className="btn btn-ghost" onClick={() => set({ edit: null })}>
            {t("common.cancel")}
          </button>
                    <button className="btn btn-primary" disabled={save.isPending || !bpmValid}>
            {t("common.save")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

function DeleteTrackDialog() {
  const { t } = useTranslation();
  const track = useDialogs((s) => s.remove);
  const set = useDialogs((s) => s.set);
  const qc = useQueryClient();
  return (
    <Confirm
      open={!!track}
      onOpenChange={(o) => !o && set({ remove: null })}
      title={t("track.deleteTitle")}
      text={t("track.deleteText", { title: track?.title ?? "" })}
      confirm={t("track.delete")}
      onConfirm={() =>
        api.deleteTrack(track!.id).then(
          () => {
            void qc.invalidateQueries();
            toast(t("track.deleted"));
          },
          (e) => toastError(errorText(e)),
        )
      }
    />
  );
}
