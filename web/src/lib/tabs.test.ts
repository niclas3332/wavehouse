import { beforeEach, describe, expect, it } from "vitest";
import { useTabs } from "./tabs";

const s = () => useTabs.getState();

describe("tab memory", () => {
  beforeEach(() => {
    useTabs.setState({ current: null, urls: {}, scrolls: {} });
  });

  it("a page opened from a tab belongs to that tab", () => {
    s().visit("/library", "?tab=playlists");
    s().visit("/playlist/p1", "");
    expect(s().current).toBe("library");
    expect(s().target("search")).toEqual({ url: "/search", scroll: 0 });
    s().visit("/search", "?q=phonk");
    s().saveScroll(420);
    s().visit("/catalog/playlist/youtube/x", "");
    expect(s().current).toBe("search");
    expect(s().target("library")).toEqual({ url: "/playlist/p1", scroll: 0 });
  });

  it("another tab comes back with its page and scroll position", () => {
    s().visit("/search", "?q=phonk");
    s().saveScroll(420);
    s().visit("/liked", "");
    expect(s().target("search")).toEqual({ url: "/search?q=phonk", scroll: 420 });
  });

  it("tapping the active tab goes to its root at the top", () => {
    s().visit("/library", "");
    s().visit("/playlist/p1", "");
    s().saveScroll(300);
    expect(s().target("library")).toEqual({ url: "/library", scroll: 0 });
  });

  it("pages from the side menu belong to no tab and change no memory", () => {
    s().visit("/library", "");
    s().visit("/playlist/p1", "");
    s().leave();
    s().visit("/stats", "");
    expect(s().current).toBeNull();
    expect(s().target("library")).toEqual({ url: "/playlist/p1", scroll: 0 });
  });

  it("switching to a tab whose last page is not its root keeps both memories", () => {
    s().visit("/library", "");
    s().visit("/playlist/p1", "");
    s().visit("/search", "?q=phonk");
    const to = s().target("library");
    s().select("library");
    s().visit("/playlist/p1", "");
    expect(to.url).toBe("/playlist/p1");
    expect(s().current).toBe("library");
    expect(s().target("search")).toEqual({ url: "/search?q=phonk", scroll: 0 });
  });
});
