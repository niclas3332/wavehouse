import { describe, expect, it } from "vitest";
import { playingFromAudio } from "./audioState";

// The browser sends "play" and "pause" a moment after play() and pause(). A
// fast double click pauses before the "play" event arrives: that late event
// must not start the player again (it made play and pause flip endlessly).
describe("playingFromAudio", () => {
  it("takes a play event while the element plays", () => {
    expect(playingFromAudio("play", false, false)).toBe(true);
  });
  it("ignores a late play event after the element was paused", () => {
    expect(playingFromAudio("play", true, false)).toBeUndefined();
  });
  it("takes a pause event while the element is paused", () => {
    expect(playingFromAudio("pause", true, true)).toBe(false);
  });
  it("ignores a late pause event after the element plays again", () => {
    expect(playingFromAudio("pause", false, true)).toBeUndefined();
  });
  it("changes nothing when the player already agrees", () => {
    expect(playingFromAudio("play", false, true)).toBeUndefined();
    expect(playingFromAudio("pause", true, false)).toBeUndefined();
  });
});
