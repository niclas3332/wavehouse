import { describe, expect, it } from "vitest";
import { moveKeys, range } from "./order";

const k = ["a", "b", "c", "d", "e"];

describe("moveKeys", () => {
  it("moves one down", () => expect(moveKeys(k, new Set(["b"]), 4)).toEqual(["a", "c", "d", "b", "e"]));
  it("moves one up", () => expect(moveKeys(k, new Set(["d"]), 1)).toEqual(["a", "d", "b", "c", "e"]));
  it("moves to the end", () => expect(moveKeys(k, new Set(["a"]), 5)).toEqual(["b", "c", "d", "e", "a"]));
  it("keeps the order when dropped on itself", () => expect(moveKeys(k, new Set(["c"]), 3)).toEqual(k));
  it("moves a selection as one block in list order", () =>
    expect(moveKeys(k, new Set(["e", "b"]), 0)).toEqual(["b", "e", "a", "c", "d"]));
  it("drops a selection inside itself", () => expect(moveKeys(k, new Set(["b", "d"]), 3)).toEqual(["a", "c", "b", "d", "e"]));
});

describe("range", () => {
  it("works in both directions", () => {
    expect(range(k, 1, 3)).toEqual(["b", "c", "d"]);
    expect(range(k, 3, 1)).toEqual(["b", "c", "d"]);
  });
});
