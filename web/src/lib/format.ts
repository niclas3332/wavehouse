/** 3:07 or 1:02:03 */
export function duration(ms: number): string {
  const total = Math.max(0, Math.round(ms / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = String(total % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
}

/** Long durations for headers: "2 h 14 min" / "47 min". */
export function longDuration(ms: number): { h: number; m: number } {
  const min = Math.round(ms / 60000);
  return { h: Math.floor(min / 60), m: min % 60 };
}

export function bytes(n: number, locale: string): string {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toLocaleString(locale, { maximumFractionDigits: i >= 3 ? 1 : 0 })} ${units[i]}`;
}

export function dateTime(iso: string, locale: string): string {
  return new Date(iso).toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" });
}

const CODECS: Record<string, string> = { aac: "AAC", opus: "Opus", mp3: "MP3", flac: "FLAC", vorbis: "Vorbis", alac: "ALAC" };

/** Codec and bitrate of the source file, e.g. "Opus 160 kbit/s" ("" if unknown). */
export function quality(t: { sourceCodec: string | null; sourceKbps: number | null }): string {
  if (!t.sourceCodec) return "";
  const codec = CODECS[t.sourceCodec] ?? t.sourceCodec.toUpperCase();
  return t.sourceKbps ? `${codec} ${t.sourceKbps} kbit/s` : codec;
}

/** Tempo, e.g. "128 BPM" ("" if unknown). */
export function bpmText(t: { bpm: number | null }): string {
  return t.bpm ? `${Math.round(t.bpm)} BPM` : "";
}

/** Version as shown in the app: "1.0.0" → "v1.0.0", git describe "1.0.0-2-gabc1234" → "v1.0.0+2". */
export function formatVersion(version: string): string {
  const describe = /^(\d+\.\d+\.\d+)-(\d+)-g[0-9a-f]+$/.exec(version);
  if (describe) return `v${describe[1]}+${describe[2]}`;
  if (/^[0-9a-f]{40}$/.test(version)) return `Build ${version.slice(0, 7)}`;
  if (version === "dev") return "dev";
  return `v${version}`;
}
