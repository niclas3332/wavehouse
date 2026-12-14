import { useQuery } from "@tanstack/react-query";
import { Heart } from "lucide-react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import { CollectionHeader } from "../components/CollectionHeader";
import { TrackList } from "../components/TrackList";
import { Empty, Spinner } from "../components/ui";

export function Liked() {
  const { t } = useTranslation();
  const { data, isPending } = useQuery({ queryKey: ["tracks", "liked"], queryFn: () => api.tracks({ liked: true, sort: "liked" }) });
  const tracks = data?.tracks ?? [];
  const context = { label: t("nav.liked"), href: "/liked" };
  return (
    <div>
      <CollectionHeader
        kind={t("playlist.kind")}
        title={t("nav.liked")}
        cover={
          <div className="flex size-full items-center justify-center bg-linear-135 from-rose to-accent text-night">
            <Heart className="size-16 fill-current" />
          </div>
        }
        tracks={tracks}
        context={context}
      />
      {isPending ? (
        <Spinner className="text-accent" />
      ) : tracks.length === 0 ? (
        <Empty icon={<Heart className="size-7" />} title={t("liked.emptyTitle")} text={t("liked.emptyText")} />
      ) : (
        <TrackList rows={tracks.map((tr) => ({ key: tr.id, track: tr }))} context={context} />
      )}
    </div>
  );
}
