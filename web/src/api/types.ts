export interface User {
  id: string;
  username: string;
  isAdmin: boolean;
  locale: "" | "en" | "de";
  createdAt: string;
}

export interface Me {
  user: User;
  version: string;
  features: { spotify: boolean };
}

export interface Track {
  id: string;
  title: string;
  artist: string;
  album: string;
  durationMs: number;
  source: "youtube" | "upload";
  /** youtube:…, soundcloud:…, bandcamp:… (null for uploads) */
  mediaRef: string | null;
  hasCover: boolean;
  sizeBytes: number;
  createdAt: string;
  liked: boolean;
}

export interface Group {
  name: string;
  artist?: string;
  tracks: number;
  coverTrack: string;
}

export interface Stats {
  tracks: number;
  sizeBytes: number;
  durationMs: number;
  pending: number;
  needsReview: number;
  failed: number;
}

export type PlaylistSource = "manual" | "youtube" | "yourspotify" | "spotify";

export interface Playlist {
  id: string;
  name: string;
  description: string;
  imageUrl: string | null;
  source: PlaylistSource;
  sourceRef: string;
  syncEnabled: boolean;
  lastSyncedAt: string | null;
  syncError: string;
  createdAt: string;
  itemCount: number;
  readyCount: number;
  durationMs: number;
  coverTrackId: string | null;
  /** imported playlists: only the newest N songs (null: all) */
  itemLimit: number | null;
}

export type ItemStatus = "pending" | "matching" | "downloading" | "done" | "needs_review" | "failed" | "skipped";

export interface PendingItem {
  itemId: number;
  title: string;
  artist: string;
  durationMs: number;
  status: ItemStatus;
  error: string;
}

export interface PlaylistItem {
  position: number;
  addedAt: string;
  track: Track | null;
  pending: PendingItem | null;
}

export interface Candidate {
  /** media ref, e.g. youtube:dQw4w9WgXcQ */
  ref: string;
  /** page for a browser */
  url: string;
  title: string;
  artist: string;
  album: string;
  durationMs: number;
  thumbnail: string;
  score: number;
  diffMs: number;
  withinTolerance: boolean;
}

export interface ExternalItem {
  id: number;
  source: "spotify" | "youtube";
  externalId: string;
  title: string;
  artist: string;
  album: string;
  durationMs: number;
  isrc: string;
  coverUrl: string;
  status: ItemStatus;
  mediaRef: string;
  trackId: string;
  candidates: Candidate[];
  error: string;
  updatedAt: string;
  playlists?: { id: string; name: string }[];
}

export interface Downloads {
  active: ExternalItem[];
  failed: ExternalItem[];
  done: ExternalItem[];
  progress: Record<string, number>;
}

export interface Settings {
  tolerancePercent: number;
  toleranceMinSeconds: number;
  minMatchScore: number;
  silenceThresholdDb: number;
  silenceMinSeconds: number;
  syncIntervalHours: number;
  parallelDownloads: number;
  downloadWaitMinSeconds: number;
  downloadWaitMaxSeconds: number;
  rateLimitPauseMinutes: number;
}

/** A service that waits after a rate limit. */
export interface Pause {
  service: string;
  until: string;
  reason: string;
}

export interface CookieStatus {
  stored: boolean;
  updatedAt: string | null;
}

export interface SourceAccount {
  kind: "yourspotify" | "spotify";
  baseUrl: string;
  label: string;
  createdAt: string;
}

export interface SourcePlaylist {
  id: string;
  name: string;
  image: string;
  owner: string;
  trackCount: number;
  isLiked: boolean;
  readable: boolean;
  version: string;
  importedId: string | null;
}

export interface Upload {
  id: number;
  fileName: string;
  status: "pending" | "done" | "failed";
  error: string;
  trackId: string;
  createdAt: string;
  title: string;
  artist: string;
}

export interface UploadResult {
  file: string;
  id?: number;
  error?: string;
}

export interface YTMusicSong {
  videoId: string;
  title: string;
  artists: string[];
  album: string;
  durationMs: number;
  thumbnail: string;
}

export interface YTMusicAlbum {
  browseId: string;
  playlistId: string;
  title: string;
  kind: string;
  artist: string;
  year: string;
  thumbnail: string;
}

/** State of a song (media ref) in this library (missing: unknown). */
export interface MediaState {
  trackId?: string;
  status?: ItemStatus;
}
