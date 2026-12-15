import { createStore, get, set } from "idb-keyval";
import { useEffect } from "react";
import { ApiError, api } from "../api/client";
import type { PlayerSnapshot, SavedPlayer, Track } from "../api/types";
import { currentTrack, usePlayer } from "./store";

/*
 * Keeps the player (queue, song, position) across reloads and devices.
 * The browser keeps a copy in IndexedDB (instant restore, offline); the server
 * keeps the newest state of the user. On start, and when the app comes to the
 * front while paused, the newer state wins.
 */

const db = createStore("wavehouse-player", "state");
const MAX = 5000; // songs the server keeps

interface Local {
  snapshot: Omit<PlayerSnapshot, "updatedAt">;
  syncedAt: string | null; // server time of the last state this device sent or took over
  dirty: boolean; // changed here, not yet on the server
}

let userKey = "";
let local: Local | null = null;
let applying = false; // a restore runs: its store changes are not our own changes
let offset = 0; // first queue entry sent to the server (very long queues are cut)
let fullTimer: ReturnType<typeof setTimeout> | undefined;
let fullPending = false; // queue changes wait to be sent
let lastPosSent = 0;
let lastPosSaved = 0;

function snapshotOf(): Local["snapshot"] {
  const s = usePlayer.getState();
  return {
    queue: s.queue,
    original: s.original.map((t) => t.id),
    index: s.index,
    positionMs: Math.round(s.position * 1000),
    shuffle: s.shuffle,
    repeat: s.repeat,
    context: s.context,
  };
}

async function saveLocal(dirty?: boolean) {
  if (!userKey || usePlayer.getState().queue.length === 0) return;
  local = { snapshot: snapshotOf(), syncedAt: local?.syncedAt ?? null, dirty: dirty ?? local?.dirty ?? false };
  await set(userKey, local, db).catch(() => undefined);
}

function apply(p: Local["snapshot"]) {
  if (p.queue.length === 0) return;
  const byId = new Map<string, Track>(p.queue.map((t) => [t.id, t]));
  applying = true;
  usePlayer.getState().restore({
    queue: p.queue,
    original: p.original.map((id) => byId.get(id)).filter((t): t is Track => !!t),
    index: Math.min(p.index, p.queue.length - 1),
    shuffle: p.shuffle,
    repeat: p.repeat,
    context: p.context,
    position: p.positionMs / 1000,
  });
  applying = false;
  lastPosSent = p.positionMs;
}

async function pushFull(closing = false) {
  clearTimeout(fullTimer);
  fullPending = false;
  const s = usePlayer.getState();
  if (s.queue.length === 0) return;
  offset = s.queue.length > MAX ? Math.min(Math.max(0, s.index - 100), s.queue.length - MAX) : 0;
  const body: SavedPlayer = {
    queue: s.queue.slice(offset, offset + MAX).map((t) => t.id),
    original: s.original.slice(0, MAX).map((t) => t.id),
    index: s.index - offset,
    positionMs: Math.round(s.position * 1000),
    shuffle: s.shuffle,
    repeat: s.repeat,
    context: s.context,
  };
    try {
      // while the page closes only small requests get through (keepalive: max. 64 KB)
      const r = await api.savePlayer(body, closing && JSON.stringify(body).length < 60_000);
    if (local) local.syncedAt = r.updatedAt;
    lastPosSent = body.positionMs;
    await saveLocal(false);
  } catch {
    await saveLocal(true); // offline: sent on the next change or start
  }
}

async function pushPosition(keepalive = false) {
  const s = usePlayer.getState();
  const t = currentTrack(s);
  if (!t) return;
  const index = s.index - offset;
  if (index < 0 || index >= MAX) return pushFull();
  const positionMs = Math.round(s.position * 1000);
  lastPosSent = positionMs;
  try {
    const r = await api.savePlayerPosition({ trackId: t.id, index, positionMs }, keepalive);
    if (local) local.syncedAt = r.updatedAt;
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) await pushFull(); // the server has another queue
    else if (local) local.dirty = true;
  }
}

/** Takes over the server's state when it is newer than this device's. */
async function pull() {
  if (usePlayer.getState().playing) return;
  let server: PlayerSnapshot | null;
  try {
    server = await api.player();
  } catch {
    return; // offline: keep the local state
  }
  if (usePlayer.getState().playing) return; // started meanwhile
  const known = local?.syncedAt ? Date.parse(local.syncedAt) : 0;
  if (server && Date.parse(server.updatedAt) > known) {
    apply(server);
    local = { snapshot: server, syncedAt: server.updatedAt, dirty: false };
    await set(userKey, local, db).catch(() => undefined);
  } else if (local?.dirty) {
    await pushFull();
  }
}

async function start(userId: string) {
  userKey = "player:" + userId;
  local = (await get<Local>(userKey, db).catch(() => undefined)) ?? null;
  if (local && usePlayer.getState().queue.length === 0) apply(local.snapshot);
  await pull();
}

/** Restores and keeps the player of the logged-in user. */
export function usePlayerSync(userId: string | undefined) {
  useEffect(() => {
    if (!userId) return;
    void start(userId);
    const unsub = usePlayer.subscribe((s, prev) => {
      if (applying || s.queue.length === 0) return;
      const changed =
        s.queue !== prev.queue ||
        s.original !== prev.original ||
        s.index !== prev.index ||
        s.shuffle !== prev.shuffle ||
        s.repeat !== prev.repeat ||
        s.context !== prev.context;
      if (changed) {
        // queue or song changed: send it shortly (several changes at once go together)
                void saveLocal(true);
                clearTimeout(fullTimer);
                fullPending = true;
                fullTimer = setTimeout(() => void pushFull(), 800);
        return;
      }
      const ms = s.position * 1000;
      if (s.playing !== prev.playing && !s.playing) {
        void saveLocal();
        void pushPosition(); // paused: keep the exact place
      } else if (s.seekTo !== prev.seekTo || (s.playing && Math.abs(ms - lastPosSent) >= 10_000)) {
        void pushPosition();
      }
      if (Math.abs(ms - lastPosSaved) >= 5_000) {
        lastPosSaved = ms;
        void saveLocal();
      }
    });
        // page closes, reloads or goes to the background: keep the exact place
        const flush = () => {
          if (usePlayer.getState().queue.length === 0) return;
          void saveLocal();
          if (fullPending) void pushFull(true);
          else void pushPosition(true);
        };
        const onHide = () => document.visibilityState === "hidden" && flush();
        const onShow = () => document.visibilityState === "visible" && void pull();
        window.addEventListener("pagehide", flush);
        document.addEventListener("visibilitychange", onHide);
    document.addEventListener("visibilitychange", onShow);
    window.addEventListener("focus", onShow);
    return () => {
      unsub();
            window.removeEventListener("pagehide", flush);
      document.removeEventListener("visibilitychange", onHide);
      document.removeEventListener("visibilitychange", onShow);
      window.removeEventListener("focus", onShow);
      userKey = "";
      local = null;
    };
  }, [userId]);
}
