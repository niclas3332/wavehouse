import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { api, ApiError } from "../api/client";
import i18n from "../i18n";

/** The logged-in user (null = not logged in, undefined = loading). */
export function useMe() {
  const q = useQuery({
    queryKey: ["me"],
    queryFn: async () => {
      try {
        return await api.me();
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) return null;
        throw e;
      }
    },
    staleTime: 5 * 60_000,
    // failed (offline): the offline page mounts more users of this query; loading again on mount set it
    // back to "pending" (spinner), which unmounted the page again: an endless request loop.
    // It loads again when the connection is back.
    retryOnMount: false,
  });
  const qc = useQueryClient();
  useEffect(() => {
    const out = () => qc.setQueryData(["me"], null);
    window.addEventListener("wh:logged-out", out);
    return () => window.removeEventListener("wh:logged-out", out);
  }, [qc]);
  // stored language of the user wins over the browser language
  const locale = q.data?.user.locale;
  useEffect(() => {
    if (locale && i18n.resolvedLanguage !== locale) void i18n.changeLanguage(locale);
  }, [locale]);
  return q;
}

export function useUser() {
  return useMe().data?.user;
}
