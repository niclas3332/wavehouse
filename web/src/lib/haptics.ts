/*
 * Short vibration as feedback for actions. Android and other browsers with the
 * Vibration API vibrate; iPhone has none: from iOS 18 Safari gives a haptic
 * tick when a switch (<input type="checkbox" switch>) is toggled, also by a
 * click on its label. Must be called inside a user action (tap, release).
 */

const ios =
  /iPhone|iPad|iPod/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

/** strong: for actions that change a lot (next song, close by swipe). */
export function haptic(strong = false) {
  try {
    if (typeof navigator.vibrate === "function" && !ios) {
      navigator.vibrate(strong ? 18 : 8);
      return;
    }
    if (!ios) return;
    const label = document.createElement("label");
    label.ariaHidden = "true";
    label.style.display = "none";
    const input = document.createElement("input");
    input.type = "checkbox";
    input.setAttribute("switch", "");
    label.appendChild(input);
    document.head.appendChild(label);
    label.click();
    label.remove();
  } catch {
    /* no feedback */
  }
}
