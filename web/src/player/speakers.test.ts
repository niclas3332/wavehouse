import { describe, expect, it } from "vitest";
import type { Device } from "../api/types";
import { activeDevice, groupId, speakerIds, toggleSpeaker } from "./speakers";

const tab: Device = { id: "tab1", browser: "Chrome", os: "macOS" };
const kitchen: Device = { id: "cast-ap-bbb", browser: "", os: "", kind: "airplay", name: "Küche" };
const pair: Device = { id: "cast-ap-aaa", browser: "", os: "", kind: "airplay", name: "Gay + Hetero" };
const tv: Device = { id: "cast-ap-ccc", browser: "", os: "", kind: "airplay", name: "Heimkino", alone: true };
const devices = [tab, kitchen, pair, tv];

describe("speaker groups", () => {
  it("names a group by its speakers, sorted and without repeats", () => {
    expect(groupId(["cast-ap-bbb", "cast-ap-aaa", "cast-ap-bbb"])).toBe("cast-ap-aaa,cast-ap-bbb");
  });

  it("reads the speakers of the active device", () => {
    expect(speakerIds("cast-ap-aaa,cast-ap-bbb")).toEqual(["cast-ap-aaa", "cast-ap-bbb"]);
    expect(speakerIds("cast-ap-aaa")).toEqual(["cast-ap-aaa"]);
    expect(speakerIds("tab1")).toEqual([]);
    expect(speakerIds("")).toEqual([]);
  });

  it("adds a speaker to the ones playing", () => {
    expect(toggleSpeaker("cast-ap-bbb", devices, "cast-ap-aaa", "tab1")).toBe("cast-ap-aaa,cast-ap-bbb");
  });

  it("starts with one speaker when a tab plays", () => {
    expect(toggleSpeaker("tab1", devices, "cast-ap-bbb", "tab1")).toBe("cast-ap-bbb");
  });

  it("removes a speaker; the last one gives the sound to this tab", () => {
    expect(toggleSpeaker("cast-ap-aaa,cast-ap-bbb", devices, "cast-ap-aaa", "tab1")).toBe("cast-ap-bbb");
    expect(toggleSpeaker("cast-ap-bbb", devices, "cast-ap-bbb", "tab1")).toBe("tab1");
  });

  it("leaves out a ticked speaker that is no longer in the list", () => {
    expect(toggleSpeaker("cast-ap-aaa,cast-ap-zzz", devices, "cast-ap-bbb", "tab1")).toBe("cast-ap-aaa,cast-ap-bbb");
    expect(toggleSpeaker("cast-ap-aaa,cast-ap-zzz", devices, "cast-ap-aaa", "tab1")).toBe("tab1");
  });

  it("plays a speaker that plays only alone on its own", () => {
    expect(toggleSpeaker("cast-ap-aaa,cast-ap-bbb", devices, "cast-ap-ccc", "tab1")).toBe("cast-ap-ccc");
    expect(toggleSpeaker("cast-ap-ccc", devices, "cast-ap-bbb", "tab1")).toBe("cast-ap-bbb");
    expect(toggleSpeaker("cast-ap-ccc", devices, "cast-ap-ccc", "tab1")).toBe("cast-ap-ccc");
  });

  it("shows a group as one device named after its speakers", () => {
    const d = activeDevice("cast-ap-aaa,cast-ap-bbb", devices);
    expect(d?.id).toBe("cast-ap-aaa,cast-ap-bbb");
    expect(d?.name).toBe("Gay + Hetero, Küche");
    expect(activeDevice("cast-ap-aaa,cast-ap-bbb", devices)).toBe(d); // same object: selectors stay stable
    expect(activeDevice("cast-ap-aaa,cast-ap-zzz", devices)).toBeUndefined();
    expect(activeDevice("tab1", devices)).toBe(tab);
  });
});
