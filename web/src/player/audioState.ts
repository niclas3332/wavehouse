/**
 * The player's playing state after a "play" or "pause" event of the <audio>
 * element; undefined: no change. The browser sends these events a moment after
 * play() and pause(), so an event counts only while the element is still in
 * that state (paused: the element's paused flag at the time of the event).
 */
export function playingFromAudio(event: "play" | "pause", paused: boolean, playing: boolean): boolean | undefined {
  if (event === "play") return !paused && !playing ? true : undefined;
  return paused && playing ? false : undefined;
}
