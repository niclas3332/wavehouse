/**
 * Address of a picture: pictures of the music services go through the
 * server's picture cache (stored there once, no request from the browser to
 * the service); own addresses stay as they are.
 */
export function imgSrc(u: string | null | undefined): string | null {
  if (!u) return null;
  if (/^https:\/\//i.test(u)) return `/api/v1/img?u=${encodeURIComponent(u)}`;
  return u;
}
