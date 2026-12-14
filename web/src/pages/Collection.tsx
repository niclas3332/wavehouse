import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { api } from "../api/client";
import { CollectionHeader, MosaicCover } from "../components/CollectionHeader";
import { TrackList } from "../components/TrackList";
import { Spinner } from "../components/ui";

/** All songs of an album or an artist. */
export function Collection({ kind }: { kind: "album" | "artist" }) {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const name = params.get("name") ?? "";
  const artist = params.get("artist") ?? "";
  const { data, isPending } = useQuery({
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
          ) : undefined
        }
      />
      {isPending ? (
        <Spinner className="text-accent" />
      ) : (
        <TrackList rows={tracks.map((tr) => ({ key: tr.id, track: tr }))} context={{ label: name, href }} showAlbum={kind === "artist"} />
      )}
    </div>
  );
}
