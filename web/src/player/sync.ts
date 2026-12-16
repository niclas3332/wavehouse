import { createStore, get, set } from "idb-keyval";
import { useEffect } from "react";
import { create } from "zustand";
import { ApiError, api } from "../api/client";
import type { CastEvent, Device, PlayerEvent, PlayerPush, PlayerView, Track } from "../api/types";
import i18n, { errorText } from "../i18n";
import { toast, toastError } from "../lib/toast";
import { activeDevice, toggleSpeaker } from "./speakers";
import { currentTrack, usePlayer, type PlayerState } from "./store";

/*
 * One player per account, shared by all open apps (like Spotify Connect).
 * Every change (song, queue, play/pause, seek) goes to the server, which sends
 * it to all devices as a "player" event. Only the active device plays the
 * sound; the others show the same state and control it. A device can also play
 * independently: then it neither sends nor takes changes.
 * The browser keeps a copy in IndexedDB (instant start, offline).
 */

// ---------- this device ----------

/** Id of this app: per tab (a reload keeps it, another tab is another device). */
export const deviceId = (() => {
  let id = sessionStorage.getItem("wh-device");
  if (!id) {
    id = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join(""); // randomUUID exists only over HTTPS; this also works over plain HTTP (dev on the LAN)
    sessionStorage.setItem("wh-device", id);
  }
  return id;
})();

/** Browser and system of this device, for the device list. */
export const deviceInfo = (() => {
  const ua = navigator.userAgent;
  const os = /iPhone/.test(ua)
    ? "iPhone"
    : /iPad/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1)
      ? "iPad"
      : /Android/.test(ua)
        ? "Android"
        : /Windows/.test(ua)
          ? "Windows"
          : /CrOS/.test(ua)
            ? "ChromeOS"
            : /Mac OS X|Macintosh/.test(ua)
              ? "macOS"
              : /Linux/.test(ua)
                ? "Linux"
                : "";
  const standalone =
    window.matchMedia?.("(display-mode: standalone)").matches || (navigator as { standalone?: boolean }).standalone;
  const browser = standalone
    ? "App"
    : /Edg\//.test(ua)
      ? "Edge"
      : /Firefox\/|FxiOS/.test(ua)
        ? "Firefox"
        : /OPR\//.test(ua)
          ? "Opera"
          : /Chrome\/|CriOS/.test(ua)
            ? "Chrome"
            : /Safari\//.test(ua)
              ? "Safari"
              : "Browser";
  return { browser, os };
})();

interface ConnectState {
  /** plays independently: not listed, neither sends nor takes changes */
  solo: boolean;
  /** connected devices of the account (this one included) */
  devices: Device[];
  /** device that plays the sound ("" = none) */
  active: string;
  /** volume of the active device */
  volume: number;
}

export const useConnect = create<ConnectState>(() => ({
  solo: localStorage.getItem("wh-solo") === "1",
  devices: [],
  active: "",
  volume: 0.9,
}));

/** This device plays the sound. */
export const isOutput = (c: ConnectState) => c.solo || c.active === deviceId;

/** The other device that plays the sound (undefined: this one or none); several speakers show as one. */
export const remoteDevice = (c: ConnectState) =>
  !c.solo && c.active && c.active !== deviceId ? activeDevice(c.active, c.devices) : undefined;

/** Query of the event stream: lists this device (none while independent). */
export const deviceQuery = (solo: boolean) =>
  solo ? "" : new URLSearchParams({ device: deviceId, browser: deviceInfo.browser, os: deviceInfo.os }).toString();

// ---------- state ----------

const db = createStore("wavehouse-player", "state");
const MAX = 5000; // songs the server keeps

interface Local {
  queue: Track[];
  original: string[];
  index: number;
  positionMs: number;
  shuffle: boolean;
  repeat: "off" | "all" | "one";
  context: { label: string; href: string } | null;
  version: number; // server version this copy is based on
  dirty: boolean; // changed here, not yet on the server
}

let userId = "";
let started = false;
let applying = false; // store changes that come from the server, not from the user
let known = 0; // newest server version applied here
let knownQueue = 0;
let sentQueue = ""; // ids of the queue the server has
let offset = 0; // first queue entry sent to the server (very long queues are cut)
let dirty = false;
let pushTimer: ReturnType<typeof setTimeout> | undefined;
let pending = { queue: false, seek: false };
let pendingVolume: number | undefined;
let lastPosSent = 0;
let lastLocalSave = 0;
let pulling: Promise<void> | null = null;
// position of a player on another device goes on from here
let base = { pos: 0, at: 0, playing: false };
let ticker: ReturnType<typeof setInterval> | undefined;

const localKey = () => `player:${userId}:${useConnect.getState().solo ? "solo" : "shared"}`;
const queueKey = (q: Track[], o: Track[]) => q.map((t) => t.id).join(",") + "|" + o.map((t) => t.id).join(",");
const effectiveVolume = () => {
  const s = usePlayer.getState();
  return s.muted ? 0 : s.volume;
};

async function saveLocal() {
  const s = usePlayer.getState();
  if (!userId || s.queue.length === 0) return;
  lastLocalSave = s.position;
  const l: Local = {
    queue: s.queue,
    original: s.original.map((t) => t.id),
    index: s.index,
    positionMs: Math.round(s.position * 1000),
    shuffle: s.shuffle,
    repeat: s.repeat,
    context: s.context,
    version: known,
    dirty,
  };
  await set(localKey(), l, db).catch(() => undefined);
}

/** Sets the store without sending it back. */
function quietly(fn: () => void) {
  applying = true;
  try {
    fn();
  } finally {
    applying = false;
  }
}

function setBase(pos: number, playing: boolean) {
  base = { pos, at: performance.now(), playing };
  clearInterval(ticker);
  ticker = undefined;
  if (playing && !isOutput(useConnect.getState())) {
    // the sound plays elsewhere: move the position on here
    ticker = setInterval(() => {
      const s = usePlayer.getState();
      if (isOutput(useConnect.getState())) return setBase(s.position, s.playing);
      const pos = base.pos + (performance.now() - base.at) / 1000;
      usePlayer.setState({ position: s.duration ? Math.min(pos, s.duration) : pos });
    }, 500);
  }
}

// ---------- sending ----------

function schedulePush(p: { queue?: boolean; seek?: boolean }, wait = 120) {
  pending = { queue: pending.queue || !!p.queue, seek: pending.seek || !!p.seek };
  clearTimeout(pushTimer);
  pushTimer = setTimeout(() => void push(), wait);
}

let sending: Promise<void> | undefined;

/**
 * Sends the player; closing: the page goes away (keepalive, playing stops when
 * it played here). One push at a time: the next one carries the version the
 * last one got, else the server takes it as an old state and drops it.
 */
function push(closing = false, forceQueue = false): Promise<void> {
  clearTimeout(pushTimer);
  pushTimer = undefined;
  if (closing) return send(true, forceQueue); // the page goes away: no waiting
  const run = (sending ?? Promise.resolve()).then(() => send(false, forceQueue));
  sending = run;
  void run.finally(() => {
    if (sending === run) sending = undefined;
  });
  return run;
}

async function send(closing: boolean, forceQueue: boolean): Promise<void> {
  const c = useConnect.getState();
  const s = usePlayer.getState();
  const t = currentTrack(s);
  if (c.solo || !t) return;
  const flags = pending;
  pending = { queue: false, seek: false };
  const key = queueKey(s.queue, s.original);
  let withQueue = forceQueue || (flags.queue && key !== sentQueue) || s.index - offset < 0 || s.index - offset >= MAX;
  if (withQueue) offset = s.queue.length > MAX ? Math.min(Math.max(0, s.index - 100), s.queue.length - MAX) : 0;
  const output = isOutput(c);
  const body: PlayerPush = {
    device: deviceId,
    trackId: t.id,
    index: s.index - offset,
    positionMs: Math.round(s.position * 1000),
    playing: s.playing && !(closing && output),
    shuffle: s.shuffle,
    repeat: s.repeat,
    context: s.context,
    seek: flags.seek,
    baseVersion: known,
  };
  if (output) body.volume = effectiveVolume();
  else if (pendingVolume !== undefined) body.volume = pendingVolume;
  pendingVolume = undefined;
  if (withQueue) {
    body.queue = s.queue.slice(offset, offset + MAX).map((x) => x.id);
    body.original = s.original.slice(0, MAX).map((x) => x.id);
    if (closing && JSON.stringify(body).length > 60_000) withQueue = false; // too big for keepalive: next start
  }
  lastPosSent = body.positionMs;
  try {
    const v = await api.savePlayer(body, closing && JSON.stringify(body).length < 60_000);
    if (withQueue) sentQueue = key;
    dirty = false;
    // another device changed the song meanwhile (the speaker moved on): the
    // server kept its song, take it
    if (v.version > known && (v.index !== body.index || v.trackId !== body.trackId)) void pull();
    else noteOwn(v);
  } catch (e) {
    if (e instanceof ApiError && e.status === 409 && !forceQueue) return send(closing, true); // the server has another queue
    dirty = true;
    void saveLocal();
  }
}

/** Answer to an own change: the server's version and the device that plays. */
function noteOwn(v: PlayerView) {
  if (v.version <= known) return;
  known = v.version;
  knownQueue = v.queueVersion;
  useConnect.setState({ active: v.activeDevice, volume: v.volume });
  const s = usePlayer.getState();
  setBase(s.position, s.playing);
}

// ---------- taking changes ----------

/**
 * Applies a state of the server. tracks: the queue (from GET); first: the
 * start of the app; seek: go to the position even when the sound plays here.
 */
function apply(
  v: PlayerView,
  { tracks, original, first = false, seek = false }: { tracks?: Track[]; original?: string[]; first?: boolean; seek?: boolean } = {},
) {
  const wasOutput = isOutput(useConnect.getState());
  const s = usePlayer.getState();
  const wasPlaying = s.playing;
  known = v.version;
  knownQueue = v.queueVersion;
  useConnect.setState({ active: v.activeDevice, volume: v.volume });
  const output = isOutput(useConnect.getState());
  const queue = tracks ?? s.queue;
  const t = queue[v.index];
  if (!t) return;
  const pos = v.positionMs / 1000;
  const songChanged = !!tracks ? s.queue[s.index]?.id !== t.id || s.index !== v.index : s.index !== v.index;
  // a reload of the device that played: it stays paused until play is pressed
  const playing = first && v.activeDevice === deviceId && v.playing ? false : v.playing;
  quietly(() => {
    const patch: Partial<PlayerState> = {
      index: v.index,
      playing,
      shuffle: v.shuffle,
      repeat: v.repeat,
      context: v.context,
    };
    if (tracks) {
      const byId = new Map(tracks.map((x) => [x.id, x]));
      patch.queue = tracks;
      patch.original = (original ?? []).map((id) => byId.get(id)).filter((x): x is Track => !!x);
    }
    if (songChanged) patch.duration = t.durationMs / 1000;
        const jump = !output || songChanged || first || !wasOutput || seek;
    if (jump) patch.position = pos;
    usePlayer.setState(patch);
    // the sound plays here and the file stays: jump in it
    if (output && wasOutput && !songChanged && jump && Math.abs(s.position - pos) > 0.5) usePlayer.getState().seek(pos);
    if (output && Math.abs(effectiveVolume() - v.volume) > 0.005 && !first) usePlayer.setState({ volume: v.volume, muted: false });
  });
  setBase(usePlayer.getState().position, playing);
  if (playing !== v.playing) schedulePush({});
  // paused from another device: tell them the exact place
  else if (output && wasPlaying && !playing) schedulePush({}, 300);
  void saveLocal();
}

/** Takes the server's state (start, connection back, queue changed elsewhere). */
function pull(): Promise<void> {
  pulling ??= (async () => {
    try {
      const snap = await api.player();
      if (useConnect.getState().solo) return;
      const s = usePlayer.getState();
      if (!snap) {
        if (s.queue.length) await push(false, true); // first time: this device's queue
        return;
      }
            if (dirty && known === snap.version && s.queue.length) {
        // changed here while offline and nobody changed it meanwhile: keep it
        await push(false, true);
        return;
      }
      if (snap.version === known && started) return;
            offset = 0;
            apply(snap, { tracks: snap.queue, original: snap.original, first: !started });
      sentQueue = queueKey(usePlayer.getState().queue, usePlayer.getState().original);
    } catch {
      /* offline: keep the local state */
    } finally {
      started = true;
      pulling = null;
    }
  })();
  return pulling;
}

/** A "player" event of the server. */
export function onPlayerEvent(e: PlayerEvent) {
  if (useConnect.getState().solo || e.version <= known) return;
  if (e.by === deviceId) {
    noteOwn(e);
    return;
  }
  const s = usePlayer.getState();
    if (e.queueVersion !== knownQueue || s.queue[e.index]?.id !== e.trackId) {
      void pull(); // the queue changed: fetch its tracks
    return;
  }
    apply(e, { seek: e.seek });
  }

/** A "devices" event: the list of connected devices changed. */
export function onDevicesEvent(list: Device[]) {
  useConnect.setState({ devices: list });
}

/** The event stream (re)connected: events may have been missed. */
export function onStreamOpen() {
  const c = useConnect.getState();
  if (c.solo || !userId) return;
  // the sound plays here: the server (maybe restarted) learns it first
  if (started && isOutput(c) && usePlayer.getState().playing) void push().then(() => pull());
  else void pull();
}

// ---------- actions of the device menu ----------

/** Moves the sound to a device. */
export async function transferTo(target: string) {
  const c = useConnect.getState();
  if (c.solo || target === c.active) return;
  // the sound plays here, or a change waits: the server gets it first (a
  // speaker takes the queue and the place from the server)
  if (isOutput(c) || pushTimer) await push();
  useConnect.setState({ active: target });
  try {
        apply(await api.transferPlayer(target), { seek: true });
  } catch (e) {
    if (target.startsWith("cast-")) toastError(errorText(e));
    void pull();
  }
}

/** Ticks or unticks a speaker: the ticked speakers play together. */
export function toggleSpeakerTo(id: string) {
  const c = useConnect.getState();
  return transferTo(toggleSpeaker(c.active, c.devices, id, deviceId));
}

/** A speaker that asks for the code it shows (Apple TV); null: none. */
export const useCastPin = create<{ speaker: string | null }>(() => ({ speaker: null }));

/** A "cast" event: a speaker failed, was taken by another app or asks for its code. */
export function onCastEvent(e: CastEvent) {
  if (e.code === "CAST_PIN") return useCastPin.setState({ speaker: e.speaker });
  if (useCastPin.getState().speaker === e.speaker) useCastPin.setState({ speaker: null });
  if (e.code === "CAST_TAKEOVER") return toast(i18n.t("devices.takenOver"));
  toastError(i18n.t(`errors.${e.code}`, { defaultValue: i18n.t("errors.UNKNOWN"), name: e.name }));
}

/** Volume of the device that plays elsewhere. */
export function setRemoteVolume(v: number) {
  useConnect.setState({ volume: v });
  pendingVolume = v;
  schedulePush({}, 250);
}

/** Plays independently (on) or joins the shared player again (off). */
export async function setSolo(on: boolean) {
  const c = useConnect.getState();
  if (c.solo === on) return;
  const s = usePlayer.getState();
  if (on) {
    // the shared player stops when it played here; this device goes on alone
    if (isOutput(c) && s.playing) await push(true);
    else if (!isOutput(c)) quietly(() => usePlayer.setState({ playing: false }));
    localStorage.setItem("wh-solo", "1");
    useConnect.setState({ solo: true });
    setBase(s.position, false);
    void saveLocal();
    return;
  }
  localStorage.removeItem("wh-solo");
  useConnect.setState({ solo: false });
  known = 0;
  if (s.playing && s.queue.length) {
    // it plays here: the others take this player
    useConnect.setState({ active: deviceId });
    await push(false, true);
  } else {
    started = true;
    await pull();
  }
}

// ---------- hook ----------

async function start(id: string) {
  userId = id;
  started = false;
  known = 0;
  const local = await get<Local>(localKey(), db).catch(() => undefined);
  if (local && usePlayer.getState().queue.length === 0 && local.queue.length) {
    const byId = new Map(local.queue.map((t) => [t.id, t]));
    const index = Math.min(local.index, local.queue.length - 1);
    known = local.version;
    dirty = local.dirty;
    quietly(() =>
      usePlayer.setState({
        queue: local.queue,
        original: local.original.map((x) => byId.get(x)).filter((x): x is Track => !!x),
        index,
        shuffle: local.shuffle,
        repeat: local.repeat,
        context: local.context,
        playing: false,
        position: local.positionMs / 1000,
        duration: local.queue[index].durationMs / 1000,
      }),
    );
    sentQueue = local.dirty ? "" : queueKey(usePlayer.getState().queue, usePlayer.getState().original);
  }
    if (useConnect.getState().solo) {
      started = true;
      return;
    }
    // which devices are there (the event stream sends changes)
    api.devices().then((devices) => useConnect.setState({ devices }), () => undefined);
    await pull();
}

/** Keeps the player of the logged-in user in step with the other devices. */
export function usePlayerSync(user: string | undefined) {
  useEffect(() => {
    if (!user) return;
    void start(user);
    const unsub = usePlayer.subscribe((s, prev) => {
      if (applying || s.queue.length === 0) return;
      const c = useConnect.getState();
      const output = isOutput(c);
      const queueChanged = s.queue !== prev.queue || s.original !== prev.original;
      // the same song at another place of the queue (shuffle, a song added) is no jump
      const songChanged = s.queue[s.index]?.id !== prev.queue[prev.index]?.id;
      const changed =
        queueChanged ||
        s.index !== prev.index ||
        s.playing !== prev.playing ||
        s.shuffle !== prev.shuffle ||
        s.repeat !== prev.repeat ||
        s.context !== prev.context;
      const seeked = s.seekTo !== prev.seekTo;
      if (changed || seeked) void saveLocal();
      else if (Math.abs(s.position - lastLocalSave) >= 5) void saveLocal();
      if (c.solo) return;
      // play pressed while no device plays the sound: this one takes it
      if (s.playing && !prev.playing && !output && !activeDevice(c.active, c.devices)) {
        useConnect.setState({ active: deviceId });
      }
      if (changed || seeked) {
        if (!isOutput(useConnect.getState())) setBase(s.position, s.playing);
        schedulePush({ queue: queueChanged, seek: seeked || songChanged });
      } else if (output && (s.volume !== prev.volume || s.muted !== prev.muted)) {
        schedulePush({}, 300);
      } else if (output && s.playing && Math.abs(s.position * 1000 - lastPosSent) >= 10_000) {
        schedulePush({}, 0); // the others see where it is
      }
    });
    // page closes or reloads: keep the exact place; the sound stops when it played here
    const onPageHide = () => {
      void saveLocal();
            const c = useConnect.getState();
            if (!c.solo && (pushTimer || isOutput(c)) && usePlayer.getState().queue.length) void push(true);
    };
    const onHide = () => {
      if (document.visibilityState !== "hidden") return;
      void saveLocal();
      const c = useConnect.getState();
      if (!c.solo && (pushTimer || isOutput(c)) && usePlayer.getState().queue.length) void push();
    };
    const onShow = () => {
      if (document.visibilityState === "visible" && !useConnect.getState().solo) void pull();
    };
    window.addEventListener("pagehide", onPageHide);
    document.addEventListener("visibilitychange", onHide);
    document.addEventListener("visibilitychange", onShow);
    return () => {
      unsub();
      window.removeEventListener("pagehide", onPageHide);
      document.removeEventListener("visibilitychange", onHide);
      document.removeEventListener("visibilitychange", onShow);
      clearInterval(ticker);
      clearTimeout(pushTimer);
      userId = "";
    };
  }, [user]);
}
