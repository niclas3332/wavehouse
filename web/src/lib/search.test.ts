import { describe, expect, it } from "vitest";
import { matchesQuery } from "./search";

describe("matchesQuery", () => {
  const song = ["Телефон - Future Fire Remix", "Artik & Asti", "Album"];

  it("finds a word in title, artist or album, without case", () => {
    expect(matchesQuery(song, "future", "de")).toBe(true);
    expect(matchesQuery(song, "ASTI", "de")).toBe(true);
    expect(matchesQuery(song, "album", "de")).toBe(true);
    expect(matchesQuery(song, "телефон", "de")).toBe(true);
  });

  it("keeps every song for an empty query", () => {
    expect(matchesQuery(song, "  ", "de")).toBe(true);
  });

  it("drops a song without the text", () => {
    expect(matchesQuery(song, "minesweeper", "de")).toBe(false);
  });

  it("does not match across two fields", () => {
    expect(matchesQuery(["ab", "cd"], "bc", "de")).toBe(false);
  });
});
