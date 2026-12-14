import type { DayTotal, StatsRange } from "../api/types";

export interface Bucket {
  key: string;
  start: Date;
  ms: number;
  plays: number;
}

const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
const parse = (day: string) => {
  const [y, m, d] = day.split("-").map(Number);
  return new Date(y, m - 1, d);
};

/** Groups day totals: days for 4 weeks, weeks (from Monday) for 6 months,
 * months for all time. Periods without plays are filled with 0. */
export function buckets(days: DayTotal[], range: StatsRange, today = new Date()): Bucket[] {
  const end = new Date(today.getFullYear(), today.getMonth(), today.getDate());
  const startOf = (d: Date): Date => {
    if (range === "4w") return d;
    if (range === "6m") {
      const s = new Date(d);
      s.setDate(s.getDate() - ((s.getDay() + 6) % 7));
      return s;
    }
    return new Date(d.getFullYear(), d.getMonth(), 1);
  };
  const step = (d: Date): Date => {
    const n = new Date(d);
    if (range === "4w") n.setDate(n.getDate() + 1);
    else if (range === "6m") n.setDate(n.getDate() + 7);
    else n.setMonth(n.getMonth() + 1);
    return n;
  };
  let first: Date;
  if (range === "4w") first = new Date(end.getFullYear(), end.getMonth(), end.getDate() - 27);
  else if (range === "6m") first = startOf(new Date(end.getFullYear(), end.getMonth() - 6, end.getDate()));
  else first = startOf(days.length ? parse(days[0].day) : end);
  const out: Bucket[] = [];
  const index = new Map<string, Bucket>();
  for (let d = startOf(first); d <= end; d = step(d)) {
    const b = { key: iso(d), start: d, ms: 0, plays: 0 };
    out.push(b);
    index.set(b.key, b);
  }
  for (const day of days) {
    const b = index.get(iso(startOf(parse(day.day))));
    if (b) {
      b.ms += day.ms;
      b.plays += day.plays;
    }
  }
  return out;
}
