import { useQuery } from "@tanstack/react-query";
import { Import, Plus } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api } from "../api/client";
import { useDialogs } from "../components/dialogs";
import { Empty, LoadError } from "../components/ui";
import { PlaylistTile } from "./Home";

/** The playlists tab of the library; search filters by name. */
export function PlaylistsTab({ search }: { search: string }) {
  const { t } = useTranslation();
  const { data, error } = useQuery({ queryKey: ["playlists"], queryFn: api.playlists });
  // the liked songs are a playlist too: no "no playlists" note when there are some
  const { data: liked } = useQuery({ queryKey: ["tracks", "liked", "count"], queryFn: () => api.tracks({ liked: true, limit: 1 }) });
  const dialogs = useDialogs((s) => s.set);
  const q = search.toLowerCase();
  const list = (data ?? []).filter((p) => !q || p.name.toLowerCase().includes(q));
  return (
    <div>
      {!data && error && (
        <div className="mb-6">
          <LoadError error={error} />
        </div>
      )}
      {data?.length === 0 && liked?.total === 0 && (
        <div className="mb-6">
          <Empty
            icon={<Import className="size-7" />}
            title={t("playlist.emptyTitle")}
            text={t("playlist.emptyText")}
            action={
              <Link to="/import" className="btn btn-primary">
                {t("nav.import")}
              </Link>
            }
          />
        </div>
      )}
      {data && data.length > 0 && q && list.length === 0 && (
        <p className="mb-4 text-sm text-muted">{t("library.noResults", { q: search })}</p>
      )}
      <div className="grid grid-cols-2 gap-x-4 gap-y-5 sm:grid-cols-3 lg:grid-cols-5">
        {!q && (
          <Link to="/liked" className="group block">
            <div className="flex aspect-square w-full items-end rounded-xl bg-linear-135 from-rose to-accent p-4 text-night transition-transform group-hover:-translate-y-0.5">
              <span className="font-display text-2xl leading-none font-extrabold">{t("nav.liked")}</span>
            </div>
            <div className="mt-2 truncate font-semibold">{t("nav.liked")}</div>
          </Link>
        )}
        {list.map((p) => (
          <PlaylistTile key={p.id} p={p} />
        ))}
        {!q && (
          <button
            className="group block cursor-pointer text-left"
            onClick={() => dialogs({ newPlaylist: { tracks: [] } })}
          >
            <span className="flex aspect-square w-full items-center justify-center rounded-xl border border-dashed border-line text-muted transition-colors group-hover:text-ink">
              <Plus className="size-8" />
            </span>
            <span className="mt-2 block truncate font-semibold">{t("playlist.new")}</span>
          </button>
        )}
      </div>
    </div>
  );
}
