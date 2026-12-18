import type { TFunction } from "i18next";
import { api, downloadUrl } from "../api/client";
import type { Track } from "../api/types";
import { errorText } from "../i18n";
import { toast, toastError } from "./toast";

/** Saves the audio file of the song ("Artist - Title.m4a"). */
export function downloadTrack(track: Track) {
  const a = document.createElement("a");
  a.href = downloadUrl(track.id);
  a.download = "";
  document.body.append(a);
  a.click();
  a.remove();
}

/** The full address of a share link. */
export const linkAddress = (url: string, path: string) => url || window.location.origin + path;

/**
 * Makes the share link of the song and hands it on: the share sheet on phones,
 * the clipboard elsewhere.
 */
export async function shareTrack(track: Track, t: TFunction) {
  const link = api.shareTrack(track.id).then((l) => linkAddress(l.url, l.path));
  const phone = window.matchMedia("(pointer: coarse)").matches && typeof navigator.share === "function";
  try {
    if (phone) {
      const url = await link;
      try {
        await navigator.share({ title: track.artist ? `${track.artist} – ${track.title}` : track.title, url });
        return;
      } catch (e) {
        if (e instanceof DOMException && e.name === "AbortError") return; // closed the sheet
      }
    }
    await copy(link);
    toast(t("share.copied"));
  } catch (e) {
    toastError(errorText(e));
  }
}

/**
 * Copies text that is still loading. Safari allows the clipboard only within
 * the click, so the pending text goes in as a ClipboardItem at once.
 */
export async function copy(text: Promise<string> | string) {
  const pending = Promise.resolve(text);
  if (typeof ClipboardItem !== "undefined" && navigator.clipboard?.write) {
    try {
      await navigator.clipboard.write([
        new ClipboardItem({ "text/plain": pending.then((s) => new Blob([s], { type: "text/plain" })) }),
      ]);
      return;
    } catch (e) {
      await pending; // a failed request is the real error
      if (!(e instanceof DOMException)) throw e;
    }
  }
  await navigator.clipboard.writeText(await pending);
}
