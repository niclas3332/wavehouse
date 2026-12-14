import { CircleArrowDown, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { CollectionHeader } from "../components/CollectionHeader";
import { TrackList } from "../components/TrackList";
import { Confirm, Empty } from "../components/ui";
import { bytes } from "../lib/format";
import { storageEstimate, useOffline } from "../lib/offline";

export function OfflinePage({ standalone }: { standalone?: boolean }) {
  const { t, i18n } = useTranslation();
  const { tracks, loaded, removeAll } = useOffline();
  const list = Object.values(tracks).sort((a, b) => a.artist.localeCompare(b.artist) || a.title.localeCompare(b.title));
  const [usage, setUsage] = useState<{ usage: number; quota: number } | null>(null);
  const [confirm, setConfirm] = useState(false);
  useEffect(() => {
    void storageEstimate().then(setUsage);
  }, [list.length]);
  const context = { label: t("nav.offline"), href: "/offline" };
  const ios = /iPad|iPhone|iPod/.test(navigator.userAgent);
  return (
    <div>
      {standalone && <p className="mb-6 rounded-xl bg-accent/10 px-4 py-3 text-sm text-accent">{t("offline.standalone")}</p>}
      <CollectionHeader
        kind={t("offline.kind")}
        title={t("nav.offline")}
        cover={
          <div className="flex size-full items-center justify-center bg-raised text-mint">
            <CircleArrowDown className="size-16" strokeWidth={1.5} />
          </div>
        }
        tracks={list}
        context={context}
        meta={usage && <span>{t("offline.usage", { used: bytes(usage.usage, i18n.language), free: bytes(Math.max(0, usage.quota - usage.usage), i18n.language) })}</span>}
        actions={
          list.length > 0 && (
            <button className="btn btn-ghost text-coral" onClick={() => setConfirm(true)}>
              <Trash2 className="size-4" /> {t("offline.removeAll")}
            </button>
          )
        }
      />
      {ios && <p className="mb-4 max-w-prose text-xs text-muted">{t("offline.iosHint")}</p>}
      {loaded && list.length === 0 ? (
        <Empty icon={<CircleArrowDown className="size-7" />} title={t("offline.emptyTitle")} text={t("offline.emptyText")} />
      ) : (
        <TrackList rows={list.map((tr) => ({ key: tr.id, track: tr }))} context={context} />
      )}
      <Confirm
        open={confirm}
        onOpenChange={setConfirm}
        title={t("offline.removeAllTitle")}
        text={t("offline.removeAllText")}
        confirm={t("offline.removeAll")}
        onConfirm={() => void removeAll()}
      />
    </div>
  );
}
