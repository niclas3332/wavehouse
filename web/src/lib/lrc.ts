export interface Line {
  ms: number;
  text: string;
}

const tagRe = /\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]/g;

/** Parses LRC: "[mm:ss.xx] text", several time tags per line allowed. */
export function parseLRC(body: string): Line[] {
  const out: Line[] = [];
  for (const raw of body.split("\n")) {
    const times: number[] = [];
    let m: RegExpExecArray | null;
    tagRe.lastIndex = 0;
    let end = 0;
    while ((m = tagRe.exec(raw)) && m.index === end) {
      const frac = m[3] ? Number(m[3].padEnd(3, "0")) : 0;
      times.push((Number(m[1]) * 60 + Number(m[2])) * 1000 + frac);
      end = tagRe.lastIndex;
    }
    if (times.length === 0) continue;
    const text = raw.slice(end).trim();
    for (const ms of times) out.push({ ms, text });
  }
  return out.sort((a, b) => a.ms - b.ms);
}
