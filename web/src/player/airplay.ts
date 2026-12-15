import { create } from "zustand";
import { deviceId, isOutput, transferTo, useConnect } from "./sync";

/*
 * AirPlay of the <audio> element. Only Safari (macOS, iPhone, iPad) has it:
 * webkitShowPlaybackTargetPicker opens Apple's picker for speakers and Apple TVs.
 * Other browsers never report it available, so the AirPlay buttons stay hidden there.
 */

type AirPlayElement = HTMLAudioElement & {
  webkitShowPlaybackTargetPicker?: () => void;
  webkitCurrentPlaybackTargetIsWireless?: boolean;
};

/** available: an AirPlay device is in reach; active: the sound plays on one. */
export const useAirPlay = create<{ available: boolean; active: boolean }>(() => ({ available: false, active: false }));

let element: AirPlayElement | null = null;

/** Follows the AirPlay state of the audio element. Returns the cleanup. */
export function watchAirPlay(el: HTMLAudioElement): () => void {
  const a = el as AirPlayElement;
  if (typeof a.webkitShowPlaybackTargetPicker !== "function") return () => undefined;
  element = a;
  const onAvailability = (e: Event) =>
    useAirPlay.setState({ available: (e as Event & { availability?: string }).availability === "available" });
  const onWireless = () => useAirPlay.setState({ active: !!a.webkitCurrentPlaybackTargetIsWireless });
  a.addEventListener("webkitplaybacktargetavailabilitychanged", onAvailability);
  a.addEventListener("webkitcurrentplaybacktargetiswirelesschanged", onWireless);
  onWireless();
  return () => {
    a.removeEventListener("webkitplaybacktargetavailabilitychanged", onAvailability);
    a.removeEventListener("webkitcurrentplaybacktargetiswirelesschanged", onWireless);
    if (element === a) element = null;
  };
}

/**
 * Opens the AirPlay picker. Must run in a click. When the sound plays on
 * another device of the account, it moves to this one first: only this
 * device's audio element can go to AirPlay.
 */
export function showAirPlay() {
  if (!isOutput(useConnect.getState())) void transferTo(deviceId);
  element?.webkitShowPlaybackTargetPicker?.();
}
