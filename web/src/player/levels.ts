import { create } from "zustand";
import { useAirPlay } from "./airplay";

/*
 * Levels of the sound for the equalizer bars: lows, mids and highs of the
 * <audio> element, measured with the Web Audio API.
 * Not on iPhone/iPad: there audio that runs through Web Audio stops when the
 * screen locks; the bars then keep their plain animation.
 * Not while AirPlay devices are in reach (Safari on macOS): audio that runs
 * through Web Audio would stay on this device instead of going to AirPlay.
 */

const ios =
  /iPhone|iPad|iPod/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

/** ready: levels can be read (the analyser is connected). */
export const useLevels = create<{ ready: boolean }>(() => ({ ready: false }));

let ctx: AudioContext | null = null;
let analyser: AnalyserNode | null = null;
let data: Uint8Array<ArrayBuffer> | null = null;
let attached: HTMLAudioElement | null = null;
const BANDS: [number, number][] = [
  [20, 250], // lows
  [250, 4000], // mids
  [4000, 16000], // highs
];

/**
 * Connects the analyser to the audio element. Called when playback starts
 * (after a click): an AudioContext that does not run would mute the element,
 * so it is only connected once the context runs.
 */
export async function attachLevels(el: HTMLAudioElement) {
  const airplay = useAirPlay.getState();
  if (ios || airplay.available || airplay.active || attached === el || typeof AudioContext === "undefined") return;
  try {
    ctx ??= new AudioContext();
    if (ctx.state !== "running") await ctx.resume();
    if (ctx.state !== "running" || attached === el) return;
    const source = ctx.createMediaElementSource(el);
    analyser = ctx.createAnalyser();
    analyser.fftSize = 2048;
    analyser.smoothingTimeConstant = 0.7;
    source.connect(analyser);
    analyser.connect(ctx.destination);
    data = new Uint8Array(analyser.frequencyBinCount);
    attached = el;
    useLevels.setState({ ready: true });
  } catch {
    /* not supported: the bars keep their plain animation */
  }
}

// recent quietest and loudest level of each band: highs are much quieter
// than lows, so each bar is measured against its own range
const low = [1, 1, 1];
const high = [0, 0, 0];

/** Lows, mids and highs from 0 to 1 (null: no analyser). Call once per frame. */
export function levels(): [number, number, number] | null {
  if (!analyser || !data || !ctx) return null;
  analyser.getByteFrequencyData(data);
  const hz = ctx.sampleRate / analyser.fftSize;
  return BANDS.map(([from, to], k) => {
    const a = Math.max(1, Math.round(from / hz));
    const b = Math.min(data!.length - 1, Math.round(to / hz));
    let sum = 0;
    for (let i = a; i <= b; i++) sum += data![i];
    const avg = sum / (b - a + 1) / 255;
    low[k] = Math.min(low[k] + 0.0004, avg); // rises slowly
    high[k] = Math.max(high[k] - 0.0008, avg); // falls slowly
    return Math.min(1, Math.max(0, (avg - low[k]) / Math.max(0.05, high[k] - low[k])));
  }) as [number, number, number];
}
