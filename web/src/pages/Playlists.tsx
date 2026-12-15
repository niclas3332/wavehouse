import { useQuery } from "@tanstack/react-query";
import { Import, Plus } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api } from "../api/client";
import { useDialogs } from "../components/dialogs";
import { Empty, LoadError, PageTitle } from "../components/ui";
import { PlaylistTile } from "./Home";

export function Playlists() {
  const { t } = useTranslation();
  const { data, error } = useQuery({ queryKey: ["playlists"], queryFn: api.playlists });
  const dialogs = useDialogs((s) => s.set);
  return (
    <div>
      <div className="flex items-start justify-between gap-4">
        <PageTitle>{t("nav.playlists")}</PageTitle>
        <button className="btn btn-outline" onClick={() => dialogs({ newPlaylist: { tracks: [] } })}>
          <Plus className="size-4" /> {t("playlist.new")}
        </button>
      </div>
      {!data && error && (
        <div className="mb-6">
          <LoadError error={error} />
        </div>
      )}
      {data?.length === 0 && (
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
      )}
      <div className="grid grid-cols-2 gap-x-4 gap-y-5 sm:grid-cols-3 lg:grid-cols-5">
        <Link to="/liked" className="group block">
          <div className="flex aspect-square w-full items-end rounded-xl bg-linear-135 from-rose to-accent p-4 text-night transition-transform group-hover:-translate-y-0.5">
            <span className="font-display text-2xl leading-none font-extrabold">{t("nav.liked")}</span>
          </div>
          <div className="mt-2 truncate font-semibold">{t("nav.liked")}</div>
        </Link>
        {data?.map((p) => <PlaylistTile key={p.id} p={p} />)}
      </div>
    </div>
  );
}
