/// <reference lib="webworker" />
import { clientsClaim } from "workbox-core";
import { cleanupOutdatedCaches, createHandlerBoundToURL, precacheAndRoute } from "workbox-precaching";
import { NavigationRoute, registerRoute } from "workbox-routing";
import { StaleWhileRevalidate } from "workbox-strategies";
import { ExpirationPlugin } from "workbox-expiration";
import { createPartialResponse } from "workbox-range-requests";

declare const self: ServiceWorkerGlobalScope;

const AUDIO_CACHE = "wh-audio"; // filled by the page (offline downloads)

precacheAndRoute(self.__WB_MANIFEST);
cleanupOutdatedCaches();
// control open pages as soon as this worker is active: otherwise the first session after install
// bypasses the worker and nothing lands in the offline cache
clientsClaim();

// app shell for all page routes
registerRoute(new NavigationRoute(createHandlerBoundToURL("index.html"), { denylist: [/^\/api\//, /^\/metrics/] }));

// audio: offline copy first (with range support for seeking), else network
registerRoute(
  ({ url, request }) => request.method === "GET" && /^\/api\/v1\/tracks\/[^/]+\/stream$/.test(url.pathname),
  async ({ request }) => {
    const cache = await caches.open(AUDIO_CACHE);
    const cached = await cache.match(request.url);
    if (cached) {
      return request.headers.has("range") ? createPartialResponse(request, cached) : cached;
    }
    return fetch(request);
  },
);

// covers: offline copy, then a small cache
const coverCache = new StaleWhileRevalidate({
  cacheName: "wh-covers",
  plugins: [new ExpirationPlugin({ maxEntries: 800, maxAgeSeconds: 30 * 24 * 3600 })],
});
registerRoute(
  ({ url, request }) => request.method === "GET" && /^\/api\/v1\/tracks\/[^/]+\/cover$/.test(url.pathname),
  async (opts) => {
    const cached = await (await caches.open(AUDIO_CACHE)).match(opts.request.url);
    return cached ?? coverCache.handle(opts);
  },
);

// library data is kept by the page (TanStack Query in IndexedDB); remove the old API cache
self.addEventListener("activate", (event) => event.waitUntil(caches.delete("wh-api")));

self.addEventListener("message", (event) => {
  if (event.data?.type === "SKIP_WAITING") void self.skipWaiting();
});
