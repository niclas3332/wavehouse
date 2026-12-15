import * as RDialog from "@radix-ui/react-dialog";
import { useQuery } from "@tanstack/react-query";
import clsx from "clsx";
import {
  ChartNoAxesColumn,
  CloudDownload,
  Heart,
  Home,
  Import,
  Library,
  ListPlus,
  Menu,
  Plus,
  Search,
  Settings,
  ShieldCheck,
  Upload,
  WifiOff,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, NavLink, Outlet, useLocation, useNavigate } from "react-router";
import { api } from "../api/client";
import { useServerEvents } from "../lib/events";
import { haptic } from "../lib/haptics";
import { useOffline } from "../lib/offline";
import { useUser } from "../lib/session";
import { useTabs, type TabKey } from "../lib/tabs";
import { AudioEngine } from "../player/AudioEngine";
import { usePlayerSync } from "../player/sync";
import { NowPlaying, PlayerBar } from "../player/Player";
import { PreviewDock } from "./catalog";
import { VersionLink } from "./ReleaseNotes";
import { GlobalDialogs, useDialogs } from "./dialogs";
import { Toaster, UpdatePrompt, useOnline } from "./Toaster";
import { DockContext, ScrollContext } from "./TrackList";
import { Cover } from "./ui";

function Brand() {
  return (
    <NavLink to="/" className="flex items-center gap-2.5 px-3 py-1">
      <img src="/icons/icon.svg" alt="" className="size-8" />
      <span className="font-display text-xl font-extrabold tracking-tight">wavehouse</span>
    </NavLink>
  );
}

export function Layout() {
  const { t } = useTranslation();
  const user = useUser();
  const [scrollEl, setScrollEl] = useState<HTMLElement | null>(null);
  const loc = useLocation();
    useServerEvents(!!user);
    usePlayerSync(user?.id);
  const loadOffline = useOffline((s) => s.load);
  useEffect(() => {
    void loadOffline();
  }, [loadOffline]);
  // phone tabs remember their last page and scroll position (lib/tabs)
  useEffect(() => {
    useTabs.getState().visit(loc.pathname, loc.search);
  }, [loc.pathname, loc.search]);
  useEffect(() => {
    if (!scrollEl) return;
    const y = restoreScroll;
    restoreScroll = null;
    scrollEl.scrollTo({ top: 0 });
    if (!y) return;
    // the page may still be loading its content: wait until it is long enough, at most 1.5 s
    const until = performance.now() + 1500;
    let frame = 0;
    const tick = () => {
      if (scrollEl.scrollHeight - scrollEl.clientHeight >= y || performance.now() > until) {
        scrollEl.scrollTo({ top: y });
        return;
      }
      frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [loc.pathname, scrollEl]);
  useEffect(() => {
    if (!scrollEl) return;
    let frame = 0;
    const onScroll = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => useTabs.getState().saveScroll(Math.round(scrollEl.scrollTop)));
    };
    scrollEl.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      scrollEl.removeEventListener("scroll", onScroll);
      cancelAnimationFrame(frame);
    };
  }, [scrollEl]);
  // the player dock floats above the content: content and sidebar keep its height free
  const [dock, setDock] = useState<HTMLElement | null>(null);
  const [dockHeight, setDockHeight] = useState(0);
  useEffect(() => {
    if (!dock) return;
    const ro = new ResizeObserver(() => setDockHeight(dock.offsetHeight));
    ro.observe(dock);
    return () => ro.disconnect();
  }, [dock]);
  // phone: the floating icons at the top stay above the scroll area; the content starts below them
  const [header, setHeader] = useState<HTMLElement | null>(null);
  const [headerHeight, setHeaderHeight] = useState(0);
  useEffect(() => {
    if (!header) return;
    const ro = new ResizeObserver(() => setHeaderHeight(header.offsetHeight));
    ro.observe(header);
    return () => ro.disconnect();
  }, [header]);
  const { data: stats } = useQuery({ queryKey: ["stats"], queryFn: api.stats, enabled: !!user });
  const attention = (stats?.needsReview ?? 0) + (stats?.failed ?? 0);

  const nav = [
    { to: "/", label: t("nav.home"), icon: Home, end: true },
    { to: "/search", label: t("nav.search"), icon: Search },
    { to: "/library", label: t("nav.library"), icon: Library },
        { to: "/liked", label: t("nav.liked"), icon: Heart },
        { to: "/stats", label: t("nav.stats"), icon: ChartNoAxesColumn },
    { to: "/import", label: t("nav.import"), icon: Import },
    { to: "/downloads", label: t("nav.downloads"), icon: CloudDownload, badge: attention },
    { to: "/upload", label: t("nav.upload"), icon: Upload },
    { to: "/offline", label: t("nav.offline"), icon: WifiOff },
  ];

  return (
    <div className="relative flex h-dvh flex-col">
      <div className="ambient" aria-hidden />
      <UpdatePrompt />
      <div className="flex min-h-0 flex-1">
        <aside
          className="glass m-2 mr-0 hidden w-64 shrink-0 flex-col gap-4 rounded-2xl py-4 md:flex lg:w-72"
          style={{ marginBottom: dockHeight + 8 }}
        >
          <Brand />
          <nav className="flex flex-col gap-0.5 px-2">
            {nav.map((n) => (
              <NavLink
                key={n.to}
                to={n.to}
                end={n.end}
                className={({ isActive }) =>
                  clsx(
                    "flex items-center gap-3 rounded-lg px-3 py-2 text-[15px] font-medium transition-colors",
                    isActive ? "bg-surface text-ink" : "text-muted hover:text-ink",
                  )
                }
              >
                {({ isActive }) => (
                  <>
                    <n.icon className={clsx("size-5", isActive && "text-accent")} />
                    <span className="flex-1">{n.label}</span>
                    {!!n.badge && (
                      <span className="rounded-full bg-accent px-1.5 text-xs font-bold text-night tabular-nums">{n.badge}</span>
                    )}
                  </>
                )}
              </NavLink>
            ))}
          </nav>
          <SidebarPlaylists />
          <div className="flex flex-col gap-0.5 px-2">
            {user?.isAdmin && (
              <NavLink
                to="/admin"
                className={({ isActive }) =>
                  clsx("flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium", isActive ? "bg-surface" : "text-muted hover:text-ink")
                }
              >
                <ShieldCheck className="size-4" /> {t("nav.admin")}
              </NavLink>
            )}
            <NavLink
              to="/settings"
              className={({ isActive }) =>
                clsx("flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium", isActive ? "bg-surface" : "text-muted hover:text-ink")
              }
            >
              <Settings className="size-4" /> {t("nav.settings")}
            </NavLink>
            <VersionLink />
          </div>
        </aside>

        <main ref={setScrollEl} className="min-w-0 flex-1 overflow-y-auto scroll-thin">
                    <ScrollContext.Provider value={scrollEl}>
                      <DockContext.Provider value={dockHeight}>
                        <div
                          className="mx-auto max-w-6xl px-3 pt-4 md:px-8 md:pt-8"
                          style={{
                            paddingBottom: dockHeight + 40,
                            paddingTop: headerHeight ? headerHeight + 16 : undefined,
                            // always 1 px to scroll: a short page also takes the swipe, so the page itself never moves
                            minHeight: "calc(100% + 1px)",
                          }}
                        >
                          <Outlet />
                        </div>
                      </DockContext.Provider>
                    </ScrollContext.Provider>
        </main>
      </div>
      <MobileHeader onElement={setHeader} badge={attention} admin={!!user?.isAdmin} />
      <div ref={setDock} className="pointer-events-none absolute inset-x-0 bottom-0 z-30 *:pointer-events-auto md:pb-[env(safe-area-inset-bottom)]">
        <PreviewDock />
        <PlayerBar />
        <MobileNav />
      </div>
      <AudioEngine />
      <NowPlaying />
      <GlobalDialogs />
      <Toaster />
    </div>
  );
}

/** Scroll position to restore after the next page change (a tap on a phone tab). */
let restoreScroll: number | null = null;

function SidebarPlaylists() {
  const { t } = useTranslation();
  const { data } = useQuery({ queryKey: ["playlists"], queryFn: api.playlists });
  const dialogs = useDialogs((s) => s.set);
  return (
    <div className="flex min-h-0 flex-1 flex-col border-t border-line pt-3">
      <div className="flex items-center justify-between px-5 pb-1">
        <h2 className="text-sm font-semibold text-muted">{t("nav.playlists")}</h2>
        <button className="icon-btn size-7" aria-label={t("playlist.new")} onClick={() => dialogs({ newPlaylist: { tracks: [] } })}>
          <Plus className="size-4" />
        </button>
      </div>
      <ul className="min-h-0 flex-1 overflow-y-auto px-2 scroll-thin">
        {data?.length === 0 && (
          <li className="px-3 py-2 text-sm text-faint">
            <button className="flex items-center gap-2 hover:text-ink" onClick={() => dialogs({ newPlaylist: { tracks: [] } })}>
              <ListPlus className="size-4" /> {t("playlist.createFirst")}
            </button>
          </li>
        )}
        {data?.map((p) => (
          <li key={p.id}>
            <NavLink
              to={`/playlist/${p.id}`}
              className={({ isActive }) =>
                clsx("flex items-center gap-3 rounded-lg px-3 py-1.5", isActive ? "bg-surface" : "hover:bg-surface/60")
              }
            >
              <Cover trackId={p.coverTrackId} src={p.coverTrackId ? null : p.imageUrl} className="size-9 rounded" />
              <span className="min-w-0">
                <span className="block truncate text-sm font-medium">{p.name}</span>
                <span className="block truncate text-xs text-faint">{t(`source.${p.source}`)}</span>
              </span>
            </NavLink>
          </li>
        ))}
      </ul>
    </div>
  );
}

function MobileHeader({ onElement, badge, admin }: { onElement: (el: HTMLElement | null) => void; badge: number; admin: boolean }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  // swipe left closes the side menu; it follows the finger and springs back when the swipe is too short
  const drag = useRef<{ x: number; y: number; t: number; id: number; axis: "x" | "y" | null } | null>(null);
  const panel = useRef<HTMLDivElement>(null);
  const slide = (x: number, ms = 0) => {
    const el = panel.current;
    if (!el) return;
    el.style.transition = ms ? `transform ${ms}ms ease-out` : "none";
    el.style.transform = x ? `translateX(${x}px)` : "";
  };
  const swipe = {
    onPointerDown: (e: React.PointerEvent) => {
      if (e.pointerType === "mouse") return;
      drag.current = { x: e.clientX, y: e.clientY, t: performance.now(), id: e.pointerId, axis: null };
    },
    onPointerMove: (e: React.PointerEvent) => {
      const d = drag.current;
      if (!d || d.id !== e.pointerId) return;
      const dx = e.clientX - d.x;
      const dy = e.clientY - d.y;
      if (!d.axis) {
        if (Math.hypot(dx, dy) < 8) return;
        d.axis = Math.abs(dx) > Math.abs(dy) ? "x" : "y";
        if (d.axis === "x") {
          try {
            panel.current?.setPointerCapture(e.pointerId);
          } catch {
            /* pointer already gone */
          }
        }
      }
      if (d.axis === "x") slide(Math.min(0, dx));
    },
    onPointerUp: (e: React.PointerEvent) => {
      const d = drag.current;
      drag.current = null;
      if (!d || d.id !== e.pointerId || d.axis !== "x") return;
      const dx = e.clientX - d.x;
      const fast = dx < -30 && -dx / Math.max(1, performance.now() - d.t) > 0.5;
      if (dx < -80 || fast) {
        haptic();
        setOpen(false); // the closing animation starts from where the finger left it
      } else slide(0, 200);
    },
    onPointerCancel: () => {
      drag.current = null;
      slide(0, 200);
    },
  };
  // no bar: only the menu button floats above the content, each on its own small glass; touches between them go to the page
  const links = [
    { to: "/stats", label: t("nav.stats"), icon: ChartNoAxesColumn },
    { to: "/import", label: t("nav.import"), icon: Import },
    { to: "/upload", label: t("nav.upload"), icon: Upload },
    { to: "/offline", label: t("nav.offline"), icon: WifiOff },
    { to: "/downloads", label: t("nav.downloads"), icon: CloudDownload, badge },
  ];
  const bottom = [
    ...(admin ? [{ to: "/admin", label: t("nav.admin"), icon: ShieldCheck }] : []),
    { to: "/settings", label: t("nav.settings"), icon: Settings },
  ];
  const item = ({ isActive }: { isActive: boolean }) =>
    clsx("flex w-fit items-center gap-4 rounded-lg px-3 py-2.5 text-[17px] font-medium", isActive ? "text-ink" : "text-muted hover:text-ink");
  const entry = (n: { to: string; label: string; icon: typeof Home; badge?: number }) => (
    <NavLink
      key={n.to}
      to={n.to}
      className={item}
      onClick={() => {
        useTabs.getState().leave(); // pages of the side menu belong to no tab
        setOpen(false);
      }}
    >
      {({ isActive }) => (
        <>
          <n.icon className={clsx("size-5", isActive && "text-accent")} />
          {n.label}
          {!!n.badge && <span className="rounded-full bg-accent px-1.5 text-xs font-bold text-night tabular-nums">{n.badge}</span>}
        </>
      )}
    </NavLink>
  );
  return (
    <>
      {/* only behind the iPhone status bar, so the clock stays readable over the content */}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-x-0 top-0 z-30 h-[env(safe-area-inset-top)] bg-gradient-to-b from-night/90 to-night/0 md:hidden"
      />
      <div
        ref={onElement}
        className="pointer-events-none absolute inset-x-0 top-0 z-30 flex items-center gap-2 px-3 pt-[calc(env(safe-area-inset-top)+0.5rem)] pb-1 md:hidden"
      >
        <RDialog.Root open={open} onOpenChange={setOpen}>
          <RDialog.Trigger
            className="glass pointer-events-auto relative flex size-11 cursor-pointer items-center justify-center rounded-full text-ink"
            aria-label={t("nav.menu")}
          >
            <Menu className="size-6" />
            {!!badge && <span className="absolute top-1 right-1 size-2.5 rounded-full bg-accent" />}
          </RDialog.Trigger>
          <RDialog.Portal>
            <RDialog.Overlay className="drawer-overlay fixed inset-0 z-50 bg-night/60 md:hidden" />
            <RDialog.Content
              ref={panel}
              {...swipe}
              aria-describedby={undefined}
              className="drawer glass-strong touch-pan-y fixed inset-y-0 left-0 z-50 flex w-[min(20rem,85vw)] flex-col rounded-none rounded-r-2xl border-y-0 border-l-0 px-3 pt-[calc(env(safe-area-inset-top)+1rem)] pb-[calc(env(safe-area-inset-bottom)+1rem)] md:hidden"
            >
              <RDialog.Title className="flex items-center gap-2.5 px-3 pb-4">
                <img src="/icons/icon.svg" alt="" className="size-8" />
                <span className="font-display text-xl font-extrabold tracking-tight">wavehouse</span>
              </RDialog.Title>
              <nav className="flex flex-col">{links.map(entry)}</nav>
              <span className="flex-1" />
              <nav className="flex flex-col border-t border-line pt-2">{bottom.map(entry)}</nav>
              <VersionLink />
            </RDialog.Content>
          </RDialog.Portal>
        </RDialog.Root>
      </div>
    </>
  );
}

function MobileNav() {
  const { t } = useTranslation();
  const online = useOnline();
  const nav = useNavigate();
  const loc = useLocation();
  const { current, target } = useTabs();
  useTabs((s) => s.urls); // the links follow the remembered pages
  const items: { tab: TabKey; label: string; icon: typeof Home }[] = [
    { tab: "home", label: t("nav.home"), icon: Home },
    { tab: "search", label: t("nav.search"), icon: Search },
    { tab: "library", label: t("nav.library"), icon: Library },
    { tab: "liked", label: t("nav.liked"), icon: Heart },
  ];
  return (
    // full width, flush with the bottom edge, no border; frosted, so the content shows through only a little
    <nav className="grid grid-cols-4 bg-night/65 pb-[max(0.25rem,env(safe-area-inset-bottom))] backdrop-blur-xl md:hidden">
      {items.map((n) => {
        const active = current === n.tab;
        const to = target(n.tab);
        return (
          <Link
            key={n.tab}
            to={to.url}
            aria-current={active ? "page" : undefined}
            onClick={(e) => {
              e.preventDefault();
              useTabs.getState().select(n.tab);
              // tapping the active tab at its root again: only back to the top
              if (to.url === loc.pathname + loc.search) {
                document.querySelector("main")?.scrollTo({ top: to.scroll, behavior: "smooth" });
                return;
              }
              restoreScroll = to.scroll;
              nav(to.url);
            }}
            className={clsx(
              "relative flex flex-col items-center gap-0.5 pt-2 pb-1.5 text-[11px] font-medium",
              active ? "text-ink" : "text-faint",
            )}
          >
            <n.icon className={clsx("size-[22px]", active && "text-accent", active && n.tab === "liked" && "fill-current")} />
            {n.label}
          </Link>
        );
      })}
      {/* like Spotify: the offline notice sits below the tabs, the top edge is under the status bar */}
      {!online && <p className="col-span-4 pb-1 text-center text-[11px] font-semibold text-accent">{t("offline.banner")}</p>}
    </nav>
  );
}
