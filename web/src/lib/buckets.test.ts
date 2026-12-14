import { describe, expect, it } from "vitest";
import { buckets } from "./buckets";

const today = new Date(2026, 11, 14); // Monday, 14 Dec 2026

describe("buckets", () => {
  it("has 28 days for 4 weeks, with the plays on their day", () => {
    const b = buckets([{ day: "2026-12-14", plays: 2, ms: 1000 }, { day: "2026-11-17", plays: 1, ms: 5 }], "4w", today);
    expect(b).toHaveLength(28);
    expect(b[0].key).toBe("2026-11-17");
    expect(b[0].ms).toBe(5);
    expect(b[27]).toMatchObject({ key: "2026-12-14", plays: 2, ms: 1000 });
  });
  it("sums weeks from Monday for 6 months", () => {
    const b = buckets([{ day: "2026-12-13", plays: 1, ms: 10 }, { day: "2026-12-07", plays: 1, ms: 20 }], "6m", today);
    expect(b.at(-1)!.key).toBe("2026-12-14");
    expect(b.at(-2)).toMatchObject({ key: "2026-12-07", ms: 30, plays: 2 });
  });
  it("sums months from the first play for all time", () => {
    const b = buckets([{ day: "2026-10-03", plays: 1, ms: 10 }, { day: "2026-12-01", plays: 3, ms: 30 }], "all", today);
    expect(b.map((x) => x.key)).toEqual(["2026-10-01", "2026-11-01", "2026-12-01"]);
    expect(b[1].ms).toBe(0);
    expect(b[2].plays).toBe(3);
  });
});
