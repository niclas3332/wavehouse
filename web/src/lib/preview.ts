import { create } from "zustand";
import type { CatalogSong } from "../api/types";
import { usePlayer } from "../player/store";

interface PreviewState {
  /** the song played in the service's embedded player */
  song: CatalogSong | null;
  open: (song: CatalogSong) => void;
  close: () => void;
}

/** Preview of a song at its service (embedded player, no download). */
export const usePreview = create<PreviewState>((set, get) => ({
  song: null,
  open: (song) => {
    if (get().song?.ref === song.ref) {
      set({ song: null });
      return;
    }
    // one sound at a time: the library player pauses
    if (usePlayer.getState().playing) usePlayer.setState({ playing: false });
    set({ song });
  },
  close: () => set({ song: null }),
}));
