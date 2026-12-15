import * as Menu from "@radix-ui/react-dropdown-menu";
import clsx from "clsx";
import { Airplay, Cast, Check, Laptop, MonitorSpeaker, Smartphone, Speaker, Tablet, Volume2, X } from "lucide-react";
import type { TFunction } from "i18next";
import { useQuery } from "@tanstack/react-query";
import { Fragment, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import type { Device } from "../api/types";
import { Dialog, Spinner } from "../components/ui";
import { errorText } from "../i18n";
import { toastError } from "../lib/toast";
import { showAirPlay, useAirPlay } from "./airplay";
import { speakerIds } from "./speakers";
import { deviceId, remoteDevice, setSolo, toggleSpeakerTo, transferTo, useCastPin, useConnect } from "./sync";

/** Name of a device as the user reads it, e.g. "Chrome on macOS", or the name of a speaker. */
export function deviceName(d: Pick<Device, "browser" | "os" | "name">, t: TFunction) {
  if (d.name) return d.name;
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
    // this device first; speakers in their own group
    const tabs = devices.filter((d) => !d.kind);
    const speakers = devices.filter((d) => d.kind);
    const playing = speakerIds(active);
    const list = [...tabs.filter((d) => d.id === deviceId), ...tabs.filter((d) => d.id !== deviceId)];
    // several tabs of the same browser: numbered in the order they connected
    const names = new Map<string, string>();
    const seen = new Map<string, number>();
    for (const d of tabs) {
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
              {speakers.length > 0 && (
                <>
                  <Menu.Separator className="my-1 h-px bg-line" />
                  <Menu.Label className="px-3 pt-2 pb-1 text-sm font-semibold">{t("devices.speakers")}</Menu.Label>
                  {speakers.map((d) => {
                    const on = playing.includes(d.id);
                    const Icon = d.kind === "chromecast" ? Cast : Speaker;
                    const text = (
                      <span className="min-w-0 flex-1">
                        <span className="block truncate font-medium">{d.name}</span>
                        {(d.busy || d.detail) && (
                          <span className="block truncate text-xs text-muted">{d.busy ? t("devices.busy", { name: d.busy }) : d.detail}</span>
                        )}
                      </span>
                    );
                    const className = clsx(item, on && "text-accent", d.busy && "cursor-default opacity-50");
                    // speakers that play together get a check box; the menu stays open to tick several
                    if (!d.alone)
                      return (
                        <Fragment key={d.id}>
                        <Menu.CheckboxItem
                          disabled={!!d.busy}
                          checked={on}
                          className={className}
                          onSelect={(e) => e.preventDefault()}
                          onCheckedChange={() => void toggleSpeakerTo(d.id)}
                        >
                          <Icon className={clsx("size-5 shrink-0", on ? "text-accent" : "text-muted")} />
                          {text}
                          <span className="flex size-4 shrink-0 items-center justify-center rounded border border-line">
                            <Menu.ItemIndicator>
                              <Check className="size-3.5 text-accent" strokeWidth={3} />
                            </Menu.ItemIndicator>
                          </span>
                        </Menu.CheckboxItem>
                        {on && playing.length > 1 && <SpeakerVolume id={d.id} name={d.name ?? ""} />}
                        </Fragment>
                      );
                    return (
                      <Menu.Item key={d.id} disabled={!!d.busy} className={className} onSelect={() => void toggleSpeakerTo(d.id)}>
                        <Icon className={clsx("size-5 shrink-0", on ? "text-accent" : "text-muted")} />
                        {text}
                        {on && <Volume2 className="size-4 shrink-0" />}
                      </Menu.Item>
                    );
                  })}
                </>
              )}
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

/** Volume of one speaker while several play together; the player's volume moves all of them. */
function SpeakerVolume({ id, name }: { id: string; name: string }) {
  const { t } = useTranslation();
  const { data } = useQuery({ queryKey: ["speakerVolumes"], queryFn: api.speakerVolumes });
  const [dragging, setDragging] = useState<number | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const v = dragging ?? data?.volumes[id] ?? 0;
  const change = (x: number) => {
    setDragging(x);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => {
      api
        .setSpeakerVolume(id, x)
        .catch((e) => toastError(errorText(e)))
        .finally(() => setDragging(null));
    }, 150);
  };
  return (
    <div className="flex items-center gap-3 py-1 pr-3 pl-11">
      <Volume2 className="size-3.5 shrink-0 text-muted" />
      <input
        type="range"
        aria-label={t("devices.speakerVolume", { name })}
        min={0}
        max={1}
        step={0.01}
        value={v}
        className="seek quiet w-full"
        style={{ ["--p" as string]: `${v * 100}%` }}
        // the arrow keys move the slider, not the menu focus
        onKeyDown={(e) => e.stopPropagation()}
        onChange={(e) => change(Number(e.target.value))}
      />
    </div>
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

/** Asks for the code a speaker shows (Apple TV pairs once with it). */
export function CastPinDialog() {
  const { t } = useTranslation();
  const speaker = useCastPin((s) => s.speaker);
  const devices = useConnect((c) => c.devices);
  const [pin, setPin] = useState("");
  const [sending, setSending] = useState(false);
  const d = devices.find((x) => x.id === speaker);
  const close = () => {
    useCastPin.setState({ speaker: null });
    setPin("");
  };
  const submit = async () => {
    if (!speaker || pin.length !== 4) return;
    setSending(true);
    try {
      await api.castPin(speaker, pin);
      close();
    } catch (e) {
      toastError(errorText(e));
    } finally {
      setSending(false);
    }
  };
  return (
    <Dialog
      open={!!speaker}
      onOpenChange={(o) => !o && close()}
      title={t("devices.pinTitle")}
      description={t("devices.pinText", { name: d?.detail || d?.name || "" })}
    >
      <form
        className="flex items-center gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <input
          autoFocus
          inputMode="numeric"
          autoComplete="one-time-code"
          maxLength={4}
          value={pin}
          onChange={(e) => setPin(e.target.value.replace(/\D/g, "").slice(0, 4))}
          aria-label={t("devices.pinTitle")}
          className="field w-32 text-center text-2xl tracking-[0.5em] tabular-nums"
        />
        <button type="submit" className="btn btn-primary" disabled={pin.length !== 4 || sending}>
          {sending && <Spinner />}
          {t("devices.pinSend")}
        </button>
      </form>
    </Dialog>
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
