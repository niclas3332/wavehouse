import type { Device } from "../api/types";

/** Id of several speakers played together: their ids, sorted, joined by commas (as on the server). */
export function groupId(ids: string[]): string {
  return [...new Set(ids)].sort().join(",");
}

/** The speakers in the active device: one, several (a group) or none (a tab plays). */
export function speakerIds(active: string): string[] {
  return active.startsWith("cast-") ? active.split(",") : [];
}

/**
 * The device the sound goes to when the speaker id is ticked or unticked in
 * the menu. Speakers that play only alone replace the others and have no
 * tick; unticking the last speaker gives the sound to this tab. Speakers that
 * are no longer listed are left out.
 */
export function toggleSpeaker(active: string, devices: Device[], id: string, thisDevice: string): string {
  const alone = (x: string) => devices.find((d) => d.id === x)?.alone;
  const current = speakerIds(active);
  if (alone(id)) return id; // as before: picking it again keeps it
  // a ticked speaker that left the list cannot play any more
  const together = current.filter((x) => devices.some((d) => d.id === x) && !alone(x));
  const next = together.includes(id) ? together.filter((x) => x !== id) : [...together, id];
  return next.length ? groupId(next) : thisDevice;
}

let cache: { active: string; devices: Device[]; device: Device | undefined } | null = null;

/**
 * The device that plays the sound; a group shows as one device named after
 * its speakers. Undefined when one of them is not listed. The same object
 * comes back while active and list stay the same, so store selectors may use it.
 */
export function activeDevice(active: string, devices: Device[]): Device | undefined {
  if (!active.includes(",")) return devices.find((d) => d.id === active);
  if (cache && cache.active === active && cache.devices === devices) return cache.device;
  const parts = active.split(",").map((id) => devices.find((d) => d.id === id));
  const device: Device | undefined = parts.every(Boolean)
    ? { id: active, browser: "", os: "", kind: "airplay", name: parts.map((d) => d!.name).join(", ") }
    : undefined;
  cache = { active, devices, device };
  return device;
}
