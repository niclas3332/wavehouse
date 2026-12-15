import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { api } from "../api/client";
import { SERVICES } from "../api/types";
import { ServiceDot } from "../components/catalog";
import { CollectionHeader, MosaicCover } from "../components/CollectionHeader";
import { TrackList } from "../components/TrackList";
import { LoadError, Spinner } from "../components/ui";

/** All songs of an album or an artist. */
export function Collection({ kind }: { kind: "album" | "artist" }) {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const name = params.get("name") ?? "";
  const artist = params.get("artist") ?? "";
  const { data, isPending, error } = useQuery({
    queryKey: ["tracks", kind, name, artist],
    queryFn: () =>
      kind === "album" ? api.tracks({ album: name, artist: artist || undefined, sort: "title" }) : api.tracks({ artist: name, sort: "album" }),
  });
  const tracks = data?.tracks ?? [];
  const href = kind === "album" ? `/album?${params.toString()}` : `/artist?name=${encodeURIComponent(name)}`;
  const covers = [...new Set(tracks.filter((x) => x.hasCover).map((x) => x.id))];
  return (
    <div>
      <CollectionHeader
        kind={t(`library.${kind}`)}
        title={name || "—"}
        cover={<MosaicCover ids={kind === "album" ? covers.slice(0, 1) : covers} />}
        tracks={tracks}
        context={{ label: name, href }}
        meta={
          kind === "album" && artist ? (
            <Link to={`/artist?name=${encodeURIComponent(artist)}`} className="font-semibold text-ink hover:underline">
              {artist}
            </Link>
          ) : kind === "artist" && name ? (
            <Link to={`/stats/artist?name=${encodeURIComponent(name)}`} className="cursor-pointer font-semibold text-ink hover:underline">
              {t("stats.yourStats")}
            </Link>
          ) : undefined
        }
            />
            {kind === "artist" && name && <SearchServices name={name} />}
            {isPending ? (
        <Spinner className="text-accent" />
      ) : !data ? (
        <LoadError error={error} />
      ) : (
        <TrackList rows={tracks.map((tr) => ({ key: tr.id, track: tr }))} context={{ label: name, href }} showAlbum={kind === "artist"} />
      )}
    </div>
  );
}

/** Links to the artist search at each music service. */
function SearchServices({ name }: { name: string }) {
  const { t } = useTranslation();
  return (
    <nav className="mb-6 flex flex-wrap items-center gap-2 text-sm" aria-label={t("library.findAt")}>
      <span className="mr-1 text-muted">{t("library.findAt")}</span>
      {SERVICES.map((s) => (
        <Link
          key={s}
          to={`/search?q=${encodeURIComponent(name)}&in=${s}&type=artists`}
          className="inline-flex items-center gap-2 rounded-full border border-line px-3 py-1 text-muted transition-colors hover:border-accent/60 hover:text-ink"
        >
          <ServiceDot service={s} />
          {t(`service.${s}`)}
        </Link>
      ))}
    </nav>
  );
}
