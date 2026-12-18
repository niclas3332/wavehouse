export interface User {
  id: string;
  username: string;
  isAdmin: boolean;
    locale: "" | "en" | "de";
    createdAt: string;
    /** hide songs at the services that cannot be downloaded, and albums without other songs */
    hideUnavailable: boolean;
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
  source: "youtube" | "soundcloud" | "bandcamp" | "upload";
  /** youtube:…, soundcloud:…, bandcamp:… (null for uploads) */
  mediaRef: string | null;
  hasCover: boolean;
  sizeBytes: number;
    createdAt: string;
    liked: boolean;
    /** quality of the downloaded or uploaded file before it was encoded to AAC
     * 256 kbit/s (null: not known, songs added before it was recorded) */
    sourceCodec: string | null;
    sourceKbps: number | null;
    sourceHz: number | null;
    /** genre named by the service or the uploaded file ("" if none) */
        genre: string;
        /** tempo found in the audio file or set by hand (null if unknown) */
        bpm: number | null;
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
  /** feeds the liked songs and is not listed as a playlist */
  asLikes: boolean;
}

export type ItemStatus = "pending" | "matching" | "downloading" | "done" | "needs_review" | "failed" | "skipped" | "cancelled";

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
  /** own order of an imported playlist (null: not placed yet, e.g. new songs) */
  customRank: number | null;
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
    /** estimated kbit/s of the download (0: unknown) */
    bitrate?: number;
    /** aac, mp3, opus */
    codec?: string;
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
    /** services the matcher searches */
    matchServices: Service[];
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

/** A music service wavehouse can search and download from. */
export type Service = "youtube" | "soundcloud" | "bandcamp";
export const SERVICES: Service[] = ["youtube", "soundcloud", "bandcamp"];

/** A song at a service. */
export interface CatalogSong {
  /** media ref, e.g. soundcloud:123 */
  ref: string;
  service: Service;
  title: string;
  artist: string;
  artistId?: string;
  album?: string;
  durationMs: number;
  cover: string;
  /** page at the service */
  url: string;
    /** embedded player of the service (preview without download) */
    preview: string;
      /** direct audio for the own preview player (Bandcamp) */
      stream?: string;
        /** album page at the service */
        albumId?: string;
        /** why it cannot be added: protected by DRM, 30 s preview only, blocked in this country */
      unavailable?: "drm" | "preview" | "blocked";
    }

  /** A failure of a service's own web API (yt-dlp may be used instead). */
  export interface DirectFailure {
    service: Service;
    call: string;
    error: string;
    count: number;
    first: string;
    last: string;
    /** what was used instead: "yt-dlp" or "" (nothing) */
    fallback: string;
    /** newest success after the failure */
    okAt: string | null;
  }

export interface CatalogAlbum {
  service: Service;
  id: string;
  title: string;
  artist: string;
  artistId?: string;
  kind: string;
  year: string;
  cover: string;
  url: string;
    /** YouTube: playlist with the songs (imported as a synced playlist) */
    playlistId?: string;
    /** no song of the album can be added (empty, DRM, preview only, blocked); SoundCloud only */
    locked?: boolean;
    /** number of songs, when the service tells it */
    trackCount?: number;
  }

export interface CatalogArtist {
  service: Service;
  id: string;
  name: string;
  cover: string;
  url: string;
  detail?: string;
}

export type CatalogKind = "songs" | "albums" | "artists" | "playlists" | "videos";

export interface CatalogResults {
  songs?: CatalogSong[];
  albums?: CatalogAlbum[];
  artists?: CatalogArtist[];
  /** playlists in the album format: kind "Playlist", the author as artist */
  playlists?: CatalogAlbum[];
  /** YouTube channels of people, below the artists (first page only) */
  channels?: CatalogArtist[];
  /** page to ask for to get more results (missing: no more) */
  next?: string;
}

export interface CatalogArtistPage {
  artist: CatalogArtist;
  songs: CatalogSong[];
  albums: CatalogAlbum[];
  /** a YouTube channel: songs are its videos */
  channel?: boolean;
  playlists?: CatalogAlbum[];
  /** page of catalogChannelVideos with more videos (missing: no more) */
  next?: string;
}

export interface CatalogAlbumPage {
  album: CatalogAlbum;
  songs: CatalogSong[];
}

/** State of a song (media ref) in this library (missing: unknown). */
export interface MediaState {
  trackId?: string;
  status?: ItemStatus;
}

/** Lyrics of a track. source "" = not searched yet (the search runs). */
export interface Lyrics {
  trackId: string;
  synced: boolean;
  instrumental: boolean;
  /** LRC when synced, plain text otherwise */
  body: string;
  source: "" | "lrclib" | "youtube" | "manual" | "none";
  fetchedAt: string;
  /** added to the LRC times (silence cut from the start of the file) */
  offsetMs: number;
}

export type StatsRange = "4w" | "6m" | "all";

export interface TrackCount {
  track: Track;
  /** plays (or skips) */
  count: number;
  ms: number;
}

export interface DayTotal {
  /** YYYY-MM-DD */
  day: string;
  plays: number;
  ms: number;
}

/** Listening of the signed-in user. */
export interface UserStats {
  plays: number;
  ms: number;
  days: DayTotal[];
  topTracks: TrackCount[];
  topArtists: { artist: string; count: number; ms: number }[];
  skipped: TrackCount[];
  /** ms per hour of day 0–23 */
  hours: number[];
  /** ms per weekday, Monday first */
  weekdays: number[];
}

/** Days of one year with plays. */
export interface StatsCalendar {
  year: number;
  days: { date: string; ms: number; plays: number }[];
}

/** All plays of one day. */
export interface StatsDay {
  date: string;
  ms: number;
  plays: number;
  /** ms per hour of day 0–23 */
  hours: number[];
  items: { track: Track; startedAt: string; msPlayed: number; skipped: boolean }[];
}

/** Listening of one artist. */
export interface ArtistStats {
  artist: string;
  ms: number;
  plays: number;
  /** first and last play over all time */
  firstAt: string | null;
  lastAt: string | null;
  days: DayTotal[];
  topTracks: TrackCount[];
}

export interface SourceSize {
  source: string;
  count: number;
  bytes: number;
}

/** Listening of all users and the disk use (admin). */
export interface ServerStats {
  plays: {
    plays: number;
    ms: number;
    activeWeek: number;
    activeMonth: number;
    days: DayTotal[];
    topTracks: TrackCount[];
  };
  storage: {
    diskBytes: number;
    freeBytes: number;
    mediaBytes: number;
    sources: SourceSize[];
    dirs: { name: string; bytes: number }[];
    largest: Track[];
    unused: SourceSize;
    growth: { month: string; count: number; bytes: number }[];
  };
}

/** A waiting or running background job (admin queue view). */
export interface JobInfo {
  id: number;
  kind: string;
  queue: string;
  state: "running" | "available" | "retryable" | "scheduled" | "pending";
  attempt: number;
  maxAttempts: number;
  scheduledAt: string;
  attemptedAt: string | null;
  error: string;
  itemId?: number;
  ref?: string;
  service?: Service;
  title: string;
  artist: string;
}

export interface QueueOverview {
  counts: { kind: string; state: string; count: number }[];
  jobs: JobInfo[];
  workers: Record<string, number>;
  downloadsPerService: number;
  parallelDownloads: number;
}

/** A warning or error of the server log. */
export interface LogEntry {
  time: string;
  level: "WARN" | "ERROR";
  msg: string;
  attrs: Record<string, string>;
}

/** The shared player of all devices, as the server sends it (position of now). */
export interface PlayerView {
  index: number;
  trackId: string;
  positionMs: number;
  playing: boolean;
  shuffle: boolean;
  repeat: "off" | "all" | "one";
  context: { label: string; href: string } | null;
  /** device that plays the sound ("" = none) */
  activeDevice: string;
  volume: number;
  version: number;
  queueVersion: number;
}

/** The player with the tracks of the queue. */
export interface PlayerSnapshot extends PlayerView {
  queue: Track[];
  original: string[];
}

/** A change of the player, sent to all devices. */
export interface PlayerEvent extends PlayerView {
  /** device that made the change ("" = the server) */
  by: string;
  /** devices go to the position (seek, other song, other device) */
  seek: boolean;
}

/** A change a device sends; without queue only song, position and settings change. */
export interface PlayerPush {
  device: string;
  queue?: string[];
  original?: string[];
  trackId: string;
  index: number;
  positionMs: number;
  playing: boolean;
  shuffle: boolean;
  repeat: "off" | "all" | "one";
  context: { label: string; href: string } | null;
  volume?: number;
  seek: boolean;
  /** player version this device knew: an older one keeps the server's song */
  baseVersion: number;
}

/** An open app that can play the sound. */
export interface Device {
  id: string;
  browser: string;
  os: string;
  /** speakers only: AirPlay or Chromecast, shown name, the device's own name, another user playing on it */
  kind?: "airplay" | "chromecast";
  name?: string;
  detail?: string;
  busy?: string;
  /** speakers only: plays only on its own, not together with other speakers */
  alone?: boolean;
}

/** Volume of each speaker of the group that plays (0…1 by speaker id); device "" when no group plays. */
export interface SpeakerVolumes {
  device: string;
  volumes: Record<string, number>;
}

/** A "cast" event: something happened on a speaker (code: errors.<code> or a state). */
export interface CastEvent {
  speaker: string;
  code: string;
  /** CAST_DROPPED: the speaker that left the group */
  name?: string;
}

/** A stored pairing with a speaker that asked for a code. */
export interface CastPairing {
  speakerId: string;
  name: string;
  createdAt: string;
}

/** A link that plays a song without a login (/s/<token>). */
/** API key of an app like Home Assistant (the token is shown only once). */
export interface ApiKey {
  id: string;
  name: string;
  createdAt: string;
  lastUsedAt: string | null;
}

export interface NewApiKey extends ApiKey {
  token: string;
}

export interface Share {
  token: string;
  track: Track;
  createdAt: string;
  path: string;
  /** public address from BASE_URL; empty: use the address of the app */
  url: string;
}

export interface ShareLink {
  token: string;
  path: string;
  /** public address from BASE_URL; empty: use the address of the app */
  url: string;
}

/** What a share link shows of its song. */
export interface SharedSong {
  title: string;
  artist: string;
  album: string;
  durationMs: number;
  hasCover: boolean;
}
