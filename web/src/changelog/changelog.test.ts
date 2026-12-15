import { describe, expect, it } from "vitest";
import changelogDe from "./CHANGELOG.de.md?raw";
import changelogEn from "./CHANGELOG.md?raw";

/** "## v1.0.0 · …" headings, in file order. */
function versions(md: string): string[] {
  return [...md.matchAll(/^## (v\d+\.\d+\.\d+)\b/gm)].map((m) => m[1] ?? "");
}

describe("changelog", () => {
  it("lists the same versions in English and German, newest first", () => {
    const en = versions(changelogEn);
    expect(en.length).toBeGreaterThan(0);
    expect(versions(changelogDe)).toEqual(en);
    const sorted = [...en].sort((a, b) => b.localeCompare(a, undefined, { numeric: true }));
    expect(en).toEqual(sorted);
  });
});
