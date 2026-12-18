import type { Candidate, CookieStatus, Downloads, ExternalItem, Group, Me, Pause, Playlist, PlaylistItem, Settings, SourceAccount, SourcePlaylist, Stats, Track, Upload, UploadResult, User, MediaState, CatalogAlbumPage, CatalogArtistPage, CatalogKind, CatalogResults, DirectFailure, Lyrics, Service, ServerStats, StatsRange, UserStats, StatsCalendar, StatsDay, ArtistStats, QueueOverview, LogEntry, CastPairing, Device, PlayerPush, PlayerSnapshot, PlayerView, SpeakerVolumes, Share, ShareLink, SharedSong, ApiKey, NewApiKey } from "./types";

/** Error of the API: code is translated in the UI (errors.<code>). */
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown, keepalive = false): Promise<T> {
  let res: Response;
  try {
    res = await fetch("/api/v1" + path, {
      method,
      keepalive, // also sent while the page closes (max. 64 KB)
      credentials: "same-origin",
      headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(0, "OFFLINE", "network error");
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  const data = text ? JSON.parse(text) : undefined;
  if (!res.ok) {
    if (res.status === 401 && data?.code === "NOT_LOGGED_IN") window.dispatchEvent(new Event("wh:logged-out"));
    throw new ApiError(res.status, data?.code ?? "HTTP_" + res.status, data?.message ?? res.statusText);
  }
  return data as T;
}

const get = <T>(p: string) => request<T>("GET", p);
const post = <T>(p: string, b: unknown = {}) => request<T>("POST", p, b);
const put = <T>(p: string, b: unknown = {}) => request<T>("PUT", p, b);
const patch = <T>(p: string, b: unknown) => request<T>("PATCH", p, b);
const del = <T>(p: string) => request<T>("DELETE", p);

const enc = encodeURIComponent;

export const streamUrl = (id: string) => `/api/v1/tracks/${id}/stream`;
export const coverUrl = (id: string) => `/api/v1/tracks/${id}/cover`;
export const downloadUrl = (id: string) => `/api/v1/tracks/${id}/download`;
export const sharedAudioUrl = (token: string) => `/api/v1/share/${encodeURIComponent(token)}/audio`;
export const sharedCoverUrl = (token: string) => `/api/v1/share/${encodeURIComponent(token)}/cover`;

export interface TrackQuery {
  search?: string;
  artist?: string;
  album?: string;
  liked?: boolean;
  sort?: string;
  limit?: number;
}

export const api = {
  login: (username: string, password: string) => post<User>("/auth/login", { username, password }),
  logout: () => post<void>("/auth/logout"),
  me: () => get<Me>("/me"),
  shareTrack: (id: string) => post<ShareLink>(`/tracks/${enc(id)}/share`),
  shares: () => get<Share[]>("/me/shares"),
  unshare: (token: string) => del<void>(`/me/shares/${enc(token)}`),
  keys: () => get<ApiKey[]>("/me/keys"),
  createKey: (name: string) => post<NewApiKey>("/me/keys", { name }),
  deleteKey: (id: string) => del<void>(`/me/keys/${enc(id)}`),
  sharedSong: (token: string) => get<SharedSong>(`/share/${enc(token)}`),
    setLocale: (locale: string) => put<void>("/me/locale", { locale }),
    setHideUnavailable: (hide: boolean) => put<void>("/me/hide-unavailable", { hide }),
  changePassword: (current: string, next: string) => put<void>("/me/password", { current, new: next }),
  myCookies: () => get<CookieStatus>("/me/cookies"),
  setMyCookies: (content: string) => put<CookieStatus>("/me/cookies", { content }),
  deleteMyCookies: () => del<void>("/me/cookies"),

  stats: () => get<Stats>("/stats"),
  tracks: (q: TrackQuery = {}) => {
    const p = new URLSearchParams();
    if (q.search) p.set("search", q.search);
    if (q.artist) p.set("artist", q.artist);
    if (q.album) p.set("album", q.album);
    if (q.liked) p.set("liked", "true");
    if (q.sort) p.set("sort", q.sort);
    if (q.limit) p.set("limit", String(q.limit));
    return get<{ tracks: Track[]; total: number }>("/tracks?" + p.toString());
  },
    track: (id: string) => get<Track>(`/tracks/${enc(id)}`),
      lyrics: (id: string) => get<Lyrics>(`/tracks/${enc(id)}/lyrics`),
            recordPlays: (plays: unknown[]) => post<void>("/plays", { plays }),
          player: () => get<PlayerSnapshot | null>("/me/player"),
          savePlayer: (p: PlayerPush, keepalive = false) => request<PlayerView>("PUT", "/me/player", p, keepalive),
          transferPlayer: (device: string) => post<PlayerView>("/me/player/transfer", { device }),
          castPin: (speaker: string, pin: string) => post<void>("/me/player/pin", { speaker, pin }),
          speakerVolumes: () => get<SpeakerVolumes>("/me/player/volumes"),
          setSpeakerVolume: (speaker: string, volume: number) => put<void>("/me/player/volumes", { speaker, volume }),
          castPairings: () => get<CastPairing[]>("/admin/cast/pairings"),
          deleteCastPairing: (id: string) => request<void>("DELETE", `/admin/cast/pairings/${encodeURIComponent(id)}`),
          devices: () => get<Device[]>("/me/devices"),
      myStats: (range: StatsRange) => get<UserStats>(`/me/stats?range=${range}&tz=${enc(Intl.DateTimeFormat().resolvedOptions().timeZone)}`),
      myCalendar: (year: number) => get<StatsCalendar>(`/me/stats/calendar?year=${year}&tz=${enc(Intl.DateTimeFormat().resolvedOptions().timeZone)}`),
      myDay: (date: string) => get<StatsDay>(`/me/stats/day?date=${enc(date)}&tz=${enc(Intl.DateTimeFormat().resolvedOptions().timeZone)}`),
      myArtist: (name: string, range: StatsRange) =>
        get<ArtistStats>(`/me/stats/artist?name=${enc(name)}&range=${range}&tz=${enc(Intl.DateTimeFormat().resolvedOptions().timeZone)}`),
      serverStats: () => get<ServerStats>(`/admin/stats?tz=${enc(Intl.DateTimeFormat().resolvedOptions().timeZone)}`),
    saveLyrics: (id: string, body: string) => put<Lyrics>(`/tracks/${enc(id)}/lyrics`, { body }),
    reloadLyrics: (id: string) => post<void>(`/tracks/${enc(id)}/lyrics/reload`),
        updateTrack: (id: string, t: { title: string; artist: string; album: string; genre: string; bpm: number | null }) =>
          patch<void>(`/tracks/${id}`, t),
    reorderLikes: (trackIds: string[]) => put<void>("/me/likes/order", { trackIds }),
  /** imported playlists that feed the liked songs */
  likeSources: () => get<Playlist[]>("/me/likes/sources"),
  deleteTrack: (id: string) => del<void>(`/tracks/${id}`),
  like: (id: string, liked: boolean) => (liked ? put<void>(`/tracks/${id}/like`) : del<void>(`/tracks/${id}/like`)),
  artists: () => get<Group[]>("/artists"),
  albums: () => get<Group[]>("/albums"),

  playlists: () => get<Playlist[]>("/playlists"),
  playlist: (id: string) => get<{ playlist: Playlist; items: PlaylistItem[] }>(`/playlists/${enc(id)}`),
  createPlaylist: (name: string, description = "") => post<Playlist>("/playlists", { name, description }),
  updatePlaylist: (
    id: string,
    p: { name?: string; description?: string; syncEnabled?: boolean; itemLimit?: number; asLikes?: boolean },
  ) =>
    patch<void>(`/playlists/${id}`, p),
  deletePlaylist: (id: string) => del<void>(`/playlists/${id}`),
  addToPlaylist: (id: string, trackIds: string[]) => post<void>(`/playlists/${id}/tracks`, { trackIds }),
  removeFromPlaylist: (id: string, position: number) => del<void>(`/playlists/${id}/items/${position}`),
    movePlaylistItem: (id: string, from: number, to: number) => post<void>(`/playlists/${id}/move`, { from, to }),
    /** positions of all entries in the new order */
    reorderPlaylist: (id: string, positions: number[]) => put<void>(`/playlists/${id}/order`, { positions }),
    removeFromPlaylistMany: (id: string, positions: number[]) => post<void>(`/playlists/${id}/items/remove`, { positions }),
  syncPlaylist: (id: string, refresh = false) => post<void>(`/playlists/${id}/sync`, { refresh }),

  sources: () => get<{ accounts: SourceAccount[]; spotifyAvailable: boolean }>("/sources"),
  connectYourSpotify: (baseUrl: string, apiKey: string) =>
    put<{ playlists: number }>("/sources/yourspotify", { baseUrl, apiKey }),
  disconnectSource: (kind: string) => del<void>(`/sources/${kind}`),
  sourcePlaylists: (kind: string) => get<SourcePlaylist[]>(`/sources/${kind}/playlists`),
  importSourcePlaylists: (kind: string, playlists: { id: string; name: string; image: string }[], limit = 0, asLikes = true) =>
    post<{ playlistIds: string[] }>(`/sources/${kind}/import`, { playlists, limit, asLikes }),
  /** A YouTube playlist link (synced), or a song: link or media ref. */
  importUrl: (
    url: string,
    meta: { title?: string; artist?: string; durationMs?: number; cover?: string; name?: string; image?: string; limit?: number } = {},
  ) => post<{ type: "playlist" | "song"; playlistId?: string; ref?: string }>("/import/url", { url, ...meta }),
  catalogSearch: (service: Service, type: CatalogKind, q: string, page = "") =>
    get<CatalogResults>(`/catalog/search?service=${service}&type=${type}&q=${enc(q)}${page ? `&page=${enc(page)}` : ""}`),
  catalogPlaylist: (service: Service, id: string) => get<CatalogAlbumPage>(`/catalog/playlist?service=${service}&id=${enc(id)}`),
  catalogArtist: (service: Service, id: string) => get<CatalogArtistPage>(`/catalog/artist?service=${service}&id=${enc(id)}`),
  /** further videos of a YouTube channel; page: the next of the artist page or of the page before */
  catalogChannelVideos: (service: Service, id: string, page: string) =>
    get<CatalogResults>(`/catalog/channel/videos?service=${service}&id=${enc(id)}&page=${enc(page)}`),
  catalogAlbum: (service: Service, id: string) => get<CatalogAlbumPage>(`/catalog/album?service=${service}&id=${enc(id)}`),
    directFailures: () => get<DirectFailure[]>("/admin/direct-apis"),
    /** Adds songs of a service (e.g. a whole album). */
  importSongs: (
    songs: { ref: string; title: string; artist: string; durationMs: number; cover: string }[],
    /** also create a playlist with these songs (a SoundCloud playlist, imported once) */
    playlist?: { name: string; image: string },
  ) => post<{ added: number; playlistId?: string }>("/import/songs", { songs, playlist }),
  mediaStates: (refs: string[]) => get<Record<string, MediaState>>(`/media/state?refs=${enc(refs.join(","))}`),

  downloads: () => get<Downloads>("/downloads"),
  pauses: () => get<Pause[]>("/pauses"),
  resumeService: (service: string) => del<void>(`/admin/pauses/${enc(service)}`),
  review: () => get<ExternalItem[]>("/review"),
  itemSearch: (id: number, q = "") => get<Candidate[]>(`/items/${id}/search?q=${enc(q)}`),
  itemChoose: (id: number, ref: string) => post<void>(`/items/${id}/choose`, { ref }),
  itemRetry: (id: number) => post<void>(`/items/${id}/retry`),
    itemSkip: (id: number) => post<void>(`/items/${id}/skip`),
    itemsRetryAll: () => post<{ started: number }>("/items/retry-all"),
    adminJobs: () => get<QueueOverview>("/admin/jobs"),
    /** ids, or all of a kind; neither: all downloads and searches */
    cancelJobs: (v: { ids?: number[]; kind?: string }) => post<{ cancelled: number }>("/admin/jobs/cancel", v),
    adminLogs: () => get<LogEntry[]>("/admin/logs"),
    clearLogs: () => del<void>("/admin/logs"),

  uploads: () => get<Upload[]>("/uploads"),
  upload: async (files: File[], onProgress?: (fraction: number) => void) => {
    const form = new FormData();
    for (const f of files) form.append("files", f, f.name);
    return new Promise<UploadResult[]>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open("POST", "/api/v1/uploads");
      xhr.upload.onprogress = (e) => e.lengthComputable && onProgress?.(e.loaded / e.total);
      xhr.onload = () => {
        let data: { code?: string; message?: string } | UploadResult[] = [];
        try {
          data = JSON.parse(xhr.responseText);
        } catch {
          /* empty */
        }
        if (xhr.status >= 200 && xhr.status < 300) resolve(data as UploadResult[]);
        else {
          const d = data as { code?: string; message?: string };
          reject(new ApiError(xhr.status, d.code ?? "HTTP_" + xhr.status, d.message ?? ""));
        }
      };
      xhr.onerror = () => reject(new ApiError(0, "OFFLINE", "network error"));
      xhr.send(form);
    });
  },

  users: () => get<User[]>("/admin/users"),
  createUser: (username: string, password: string, isAdmin: boolean) =>
    post<User>("/admin/users", { username, password, isAdmin }),
  updateUser: (id: string, u: { isAdmin?: boolean; password?: string }) => patch<void>(`/admin/users/${id}`, u),
  deleteUser: (id: string) => del<void>(`/admin/users/${id}`),
  settings: () => get<Settings>("/admin/settings"),
  saveSettings: (s: Settings) => put<Settings>("/admin/settings", s),
  globalCookies: () => get<CookieStatus>("/admin/cookies"),
  setGlobalCookies: (content: string) => put<CookieStatus>("/admin/cookies", { content }),
  deleteGlobalCookies: () => del<void>("/admin/cookies"),
  ytdlpVersion: () => get<{ version: string }>("/admin/ytdlp"),
  ytdlpUpdate: () => post<{ output: string; version: string }>("/admin/ytdlp/update"),
};
