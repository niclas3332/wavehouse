import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Heart } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { api } from "../api/client";
import { CollectionHeader } from "../components/CollectionHeader";
import { TrackList } from "../components/TrackList";
import { Empty, LoadError, Spinner } from "../components/ui";
import { errorText } from "../i18n";
import { toastError } from "../lib/toast";
import type { Track } from "../api/types";

const SORTS = ["custom", "liked", "title", "artist", "album", "plays"];

export function Liked() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
    const qc = useQueryClient();
    const sort = SORTS.includes(params.get("sort") ?? "") ? params.get("sort")! : "custom";
    const key = ["tracks", "liked", sort];
    const { data, isPending, error } = useQuery({ queryKey: key, queryFn: () => api.tracks({ liked: true, sort }) });
    /** New own order (keys are track ids): shown at once, then stored. */
    const reorder = (ids: string[]) => {
      const old = qc.getQueryData<{ tracks: Track[]; total: number }>(key);
      if (!old) return;
      const byId = new Map(old.tracks.map((x) => [x.id, x]));
      qc.setQueryData(key, { ...old, tracks: ids.map((x) => byId.get(x)!) });
      const done = () => void qc.invalidateQueries({ queryKey: ["tracks", "liked"] });
      api.reorderLikes(ids).then(done, (e) => {
        toastError(errorText(e));
        done();
      });
    };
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
            onChange={(e) => setParams(e.target.value === "custom" ? {} : { sort: e.target.value }, { replace: true })}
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
      ) : !data ? (
        <LoadError error={error} />
      ) : tracks.length === 0 ? (
        <Empty icon={<Heart className="size-7" />} title={t("liked.emptyTitle")} text={t("liked.emptyText")} />
      ) : (
                <TrackList
                  rows={tracks.map((tr) => ({ key: tr.id, track: tr }))}
                  context={context}
                  onReorder={sort === "custom" && tracks.length === data?.total ? reorder : undefined}
                />
      )}
    </div>
  );
}
