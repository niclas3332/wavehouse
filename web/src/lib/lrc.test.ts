import { describe, expect, it } from "vitest";
import { parseLRC } from "./lrc";

describe("parseLRC", () => {
  it("reads times, several tags per line, and skips other lines", () => {
    const lines = parseLRC("[ar: Someone]\n[00:12.34] First\n[01:05.5][00:20.00]Chorus\n[02:00]\nplain text");
    expect(lines).toEqual([
      { ms: 12340, text: "First" },
      { ms: 20000, text: "Chorus" },
      { ms: 65500, text: "Chorus" },
      { ms: 120000, text: "" },
    ]);
  });
});
