import { useQuery } from "@tanstack/react-query";
import { Heart } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { api } from "../api/client";
import { CollectionHeader } from "../components/CollectionHeader";
import { TrackList } from "../components/TrackList";
import { Empty, Spinner } from "../components/ui";

const SORTS = ["liked", "title", "artist", "album", "plays"];

export function Liked() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const sort = SORTS.includes(params.get("sort") ?? "") ? params.get("sort")! : "liked";
  const { data, isPending } = useQuery({ queryKey: ["tracks", "liked", sort], queryFn: () => api.tracks({ liked: true, sort }) });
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
      {tracks.length > 1 && (
        <div className="mb-4 flex justify-end">
          <select
            className="field w-auto cursor-pointer rounded-full py-1.5"
            value={sort}
            onChange={(e) => setParams(e.target.value === "liked" ? {} : { sort: e.target.value }, { replace: true })}
            aria-label={t("library.sort")}
          >
            {SORTS.map((s) => (
              <option key={s} value={s}>
                {t(`library.sortBy.${s}`)}
              </option>
            ))}
          </select>
        </div>
      )}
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
