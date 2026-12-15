import clsx from "clsx";
import { X } from "lucide-react";
import { useSyncExternalStore } from "react";
import { useTranslation } from "react-i18next";
import { useRegisterSW } from "virtual:pwa-register/react";
import { useToasts } from "../lib/toast";

export function Toaster() {
  const { toasts, dismiss } = useToasts();
  const { t } = useTranslation();
  return (
    <div
      aria-live="polite"
      className="pointer-events-none fixed inset-x-0 bottom-[calc(9rem+env(safe-area-inset-bottom))] z-[60] flex flex-col items-center gap-2 px-4 md:bottom-28"
    >
      {toasts.map((x) => (
        <div
          key={x.id}
          className={clsx(
            "pointer-events-auto flex max-w-md items-center gap-3 rounded-xl px-4 py-2.5 text-sm font-medium shadow-xl shadow-black/30",
            x.tone === "error" ? "bg-coral text-night" : "bg-ink text-night",
          )}
        >
          <span>{x.text}</span>
          <button onClick={() => dismiss(x.id)} aria-label={t("common.close")} className="opacity-60 hover:opacity-100">
            <X className="size-4" />
          </button>
        </div>
      ))}
    </div>
  );
}

const subscribe = (cb: () => void) => {
  window.addEventListener("online", cb);
  window.addEventListener("offline", cb);
  return () => {
    window.removeEventListener("online", cb);
    window.removeEventListener("offline", cb);
  };
};

/** Whether the browser has a network connection. */
export function useOnline() {
  return useSyncExternalStore(subscribe, () => navigator.onLine);
}

/** Asks to reload when a new version of the app is installed. */
export function UpdatePrompt() {
  const { t } = useTranslation();
  const {
    needRefresh: [needRefresh, setNeedRefresh],
    updateServiceWorker,
  } = useRegisterSW({
    onRegisteredSW(_url, reg) {
      if (reg) setInterval(() => void reg.update(), 60 * 60 * 1000);
    },
  });
  const online = useOnline();
  return (
    <>
      {!online && (
        <div className="bg-accent px-4 py-1 text-center max-md:hidden text-xs font-semibold text-night">{t("offline.banner")}</div>
      )}
      {needRefresh && (
        <div className="glass flex items-center justify-center gap-3 rounded-none border-x-0 border-t-0 px-4 py-2 text-sm">
          <span>{t("app.updateReady")}</span>
          <button className="btn btn-primary py-1" onClick={() => void updateServiceWorker(true)}>
            {t("app.reload")}
          </button>
          <button className="btn btn-ghost py-1" onClick={() => setNeedRefresh(false)}>
            {t("common.later")}
          </button>
        </div>
      )}
    </>
  );
}
