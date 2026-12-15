import { create } from "zustand";

/** Bottom tabs on phones and the address of each tab's root page. */
export const TAB_ROOTS = { home: "/", search: "/search", library: "/library", liked: "/liked" } as const;
export type TabKey = keyof typeof TAB_ROOTS;

const KEY = "wh-tabs";

interface TabsState {
  /** tab the shown page belongs to; null: a page from the side menu */
  current: TabKey | null;
  /** last address (path + query) per tab */
  urls: Partial<Record<TabKey, string>>;
  /** last scroll position of the content per tab */
  scrolls: Partial<Record<TabKey, number>>;
  /** a page was shown: a tab root makes its tab current, other pages belong to the current tab */
  visit: (pathname: string, search: string) => void;
  /** the next page comes from the side menu: it belongs to no tab */
  leave: () => void;
  /** a tap on a tab: the next page belongs to it */
  select: (tab: TabKey) => void;
  saveScroll: (y: number) => void;
  /** where a tap on the tab goes: the active tab to its root, another tab back to its last page */
  target: (tab: TabKey) => { url: string; scroll: number };
}

function rootTab(pathname: string): TabKey | null {
  for (const [k, root] of Object.entries(TAB_ROOTS)) if (pathname === root) return k as TabKey;
  return null;
}

type Stored = Pick<TabsState, "current" | "urls" | "scrolls">;

function load(): Stored {
  try {
    const v = JSON.parse(globalThis.sessionStorage?.getItem(KEY) ?? "null") as Stored | null;
    if (v) return { current: v.current ?? null, urls: v.urls ?? {}, scrolls: v.scrolls ?? {} };
  } catch {
    /* broken entry: start fresh */
  }
  return { current: null, urls: {}, scrolls: {} };
}

function store(s: Stored) {
  try {
    globalThis.sessionStorage?.setItem(KEY, JSON.stringify({ current: s.current, urls: s.urls, scrolls: s.scrolls }));
  } catch {
    /* storage full or blocked: memory only */
  }
}

export const useTabs = create<TabsState>((set, get) => ({
  ...load(),
  visit: (pathname, search) => {
    const current = rootTab(pathname) ?? get().current;
    if (!current) return set({ current: null });
    const urls = { ...get().urls, [current]: pathname + search };
    set({ current, urls });
    store(get());
  },
  leave: () => set({ current: null }),
  select: (tab) => set({ current: tab }),
  saveScroll: (y) => {
    const { current, scrolls } = get();
    if (!current || scrolls[current] === y) return;
    set({ scrolls: { ...scrolls, [current]: y } });
    store(get());
  },
  target: (tab) => {
    const { current, urls, scrolls } = get();
    if (tab === current) return { url: TAB_ROOTS[tab], scroll: 0 };
    return { url: urls[tab] ?? TAB_ROOTS[tab], scroll: scrolls[tab] ?? 0 };
  },
}));
