import * as Menu from "@radix-ui/react-dropdown-menu";
import clsx from "clsx";
import { Airplay, Check, Laptop, MonitorSpeaker, Smartphone, Tablet, Volume2, X } from "lucide-react";
import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";
import type { Device } from "../api/types";
import { showAirPlay, useAirPlay } from "./airplay";
import { deviceId, remoteDevice, setSolo, transferTo, useConnect } from "./sync";

/** Name of a device as the user reads it, e.g. "Chrome on macOS". */
export function deviceName(d: Pick<Device, "browser" | "os">, t: TFunction) {
  const browser = d.browser === "App" ? t("devices.app") : d.browser;
  return d.os ? t("devices.name", { browser, os: d.os }) : browser;
}

function DeviceIcon({ os, className }: { os: string; className?: string }) {
  const Icon = os === "iPhone" || os === "Android" ? Smartphone : os === "iPad" ? Tablet : Laptop;
  return <Icon className={className} />;
}

/** Button with the devices of the account: picks where the sound plays. */
export function DeviceMenu({ big }: { big?: boolean }) {
  const { t } = useTranslation();
  const solo = useConnect((c) => c.solo);
  const devices = useConnect((c) => c.devices);
  const active = useConnect((c) => c.active);
  const remote = useConnect(remoteDevice);
  const airplay = useAirPlay();
  const item = "flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm outline-none data-highlighted:bg-raised";
    // this device first
    const list = [...devices.filter((d) => d.id === deviceId), ...devices.filter((d) => d.id !== deviceId)];
    // several tabs of the same browser: numbered in the order they connected
    const names = new Map<string, string>();
    const seen = new Map<string, number>();
    for (const d of devices) {
      const n = deviceName(d, t);
      const k = (seen.get(n) ?? 0) + 1;
      seen.set(n, k);
      names.set(d.id, k > 1 ? `${n} (${k})` : n);
    }
  return (
    <Menu.Root modal={false}>
      <Menu.Trigger
        className={clsx("icon-btn relative", remote && "text-accent hover:text-accent")}
        aria-label={solo ? `${t("devices.open")}: ${t("devices.solo")}` : t("devices.open")}
        title={solo ? `${t("devices.open")}: ${t("devices.solo")}` : t("devices.open")}
      >
        <MonitorSpeaker className={big ? "size-5" : "size-4"} />
        {/* independent: a small x on the icon, visible without opening the menu */}
        {solo && (
          <span
            className={clsx(
              "absolute flex items-center justify-center rounded-full bg-rose text-night ring-2 ring-night",
              big ? "right-1 bottom-1 size-3.5" : "right-1.5 bottom-1.5 size-3",
            )}
          >
            <X className={big ? "size-2.5" : "size-2"} strokeWidth={4} />
          </span>
        )}
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Content side="top" align="end" sideOffset={8} collisionPadding={8} className="glass-strong z-[60] w-80 rounded-xl p-1">
          {!solo && (
            <>
              <Menu.Label className="px-3 pt-2 pb-1 text-sm font-semibold">{t("devices.title")}</Menu.Label>
              {list.map((d) => {
                const on = d.id === active;
                return (
                  <Menu.Item key={d.id} className={clsx(item, on && "text-accent")} onSelect={() => void transferTo(d.id)}>
                    <DeviceIcon os={d.os} className={clsx("size-5 shrink-0", on ? "text-accent" : "text-muted")} />
                    <span className="min-w-0 flex-1">
                                            <span className="block truncate font-medium">{d.id === deviceId ? t("devices.thisDevice") : names.get(d.id)}</span>
                                            {d.id === deviceId && <span className="block truncate text-xs text-muted">{names.get(d.id)}</span>}
                    </span>
                    {on && <Volume2 className="size-4 shrink-0" />}
                  </Menu.Item>
                );
              })}
              {list.length < 2 && <p className="px-3 pb-2 text-xs text-muted">{t("devices.none")}</p>}
              <Menu.Separator className="my-1 h-px bg-line" />
            </>
          )}
          {airplay.available && (
            <>
              <Menu.Item className={clsx(item, airplay.active && "text-accent")} onSelect={showAirPlay}>
                <Airplay className={clsx("size-5 shrink-0", airplay.active ? "text-accent" : "text-muted")} />
                <span className="min-w-0 flex-1">
                  <span className="block font-medium">{t("devices.airplay")}</span>
                  <span className="block text-xs text-muted">{t(airplay.active ? "devices.airplayOn" : "devices.airplayHint")}</span>
                </span>
              </Menu.Item>
              <Menu.Separator className="my-1 h-px bg-line" />
            </>
          )}
          <Menu.CheckboxItem className={clsx(item, "items-start")} checked={solo} onCheckedChange={(v) => void setSolo(v)}>
            <span className="mt-0.5 flex size-4 shrink-0 items-center justify-center rounded border border-line">
              <Menu.ItemIndicator>
                <Check className="size-3.5 text-accent" strokeWidth={3} />
              </Menu.ItemIndicator>
            </span>
            <span className="min-w-0">
              <span className="block font-medium">{t("devices.solo")}</span>
              <span className="block text-xs text-muted">{t("devices.soloHint")}</span>
            </span>
          </Menu.CheckboxItem>
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  );
}

/** AirPlay button next to the devices (desktop); hidden without AirPlay devices. */
export function AirPlayButton() {
  const { t } = useTranslation();
  const airplay = useAirPlay();
  if (!airplay.available) return null;
  return (
    <button
      className={clsx("icon-btn", airplay.active && "text-accent hover:text-accent")}
      aria-label={t("devices.airplay")}
      title={t(airplay.active ? "devices.airplayOn" : "devices.airplayHint")}
      onClick={showAirPlay}
    >
      <Airplay className="size-4" />
    </button>
  );
}

/** "Playing on …" while the sound plays on another device. */
export function RemoteLine({ className }: { className?: string }) {
  const { t } = useTranslation();
  const remote = useConnect(remoteDevice);
  if (!remote) return null;
  return (
    <span className={clsx("flex min-w-0 items-center gap-1.5 text-xs font-medium text-accent", className)}>
      <Volume2 className="size-3.5 shrink-0" />
      <span className="truncate">{t("devices.playingOn", { name: deviceName(remote, t) })}</span>
    </span>
  );
}
