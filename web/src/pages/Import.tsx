import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import clsx from "clsx";
import { Check, ExternalLink, Heart, Link2, SquarePlay, Unplug } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useSearchParams } from "react-router";
import { api } from "../api/client";
import type { SourceAccount } from "../api/types";
import { LimitPicker } from "../components/LimitPicker";
import { Confirm, Cover, PageTitle, Spinner } from "../components/ui";
import { errorText } from "../i18n";
import { toast, toastError } from "../lib/toast";

export function ImportPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const { data } = useQuery({ queryKey: ["sources"], queryFn: api.sources });
  useEffect(() => {
    const s = params.get("spotify");
    if (!s) return;
    if (s === "connected") toast(t("import.spotifyConnected"));
    else toastError(t("import.spotifyFailed", { reason: s }));
    setParams({}, { replace: true });
  }, [params, setParams, t]);
  const account = (kind: string) => data?.accounts.find((a) => a.kind === kind);
  return (
    <div className="space-y-6">
      <PageTitle sub={t("import.sub")}>{t("nav.import")}</PageTitle>
      <YouTubeImport />
      <section className="panel">
                <SectionHead
                  title="YourSpotify-MCP"
                  text={t("import.yourspotify.text")}
                  link={{ href: "https://github.com/niclas3332/yourspotify-mcp", label: "github.com/niclas3332/yourspotify-mcp" }}
                />
        {account("yourspotify") ? <Connected account={account("yourspotify")!} /> : data && <ConnectYourSpotify />}
      </section>
      {data?.spotifyAvailable && (
        <section className="panel">
          <SectionHead title="Spotify" text={t("import.spotify.text")} />
          {account("spotify") ? (
            <Connected account={account("spotify")!} />
          ) : (
            <a href="/api/v1/sources/spotify/login" className="btn btn-primary">
              <Link2 className="size-4" /> {t("import.spotify.connect")}
            </a>
          )}
        </section>
      )}
    </div>
  );
}

function SectionHead({ title, text, link }: { title: string; text: string; link?: { href: string; label: string } }) {
  return (
    <div className="mb-4">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 className="text-xl font-bold">{title}</h2>
        {link && (
          <a
            href={link.href}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 text-sm text-muted hover:text-ink hover:underline"
          >
            {link.label} <ExternalLink className="size-3.5" />
          </a>
        )}
      </div>
      <p className="mt-1 max-w-prose text-sm text-muted">{text}</p>
    </div>
  );
}

function YouTubeImport() {
  const { t } = useTranslation();
  const nav = useNavigate();
  const qc = useQueryClient();
  const [url, setUrl] = useState("");
  const [limit, setLimit] = useState(0);
  const run = useMutation({
    mutationFn: () => api.importUrl(url.trim(), { limit }),
    onSuccess: (r) => {
      setUrl("");
      void qc.invalidateQueries({ queryKey: ["playlists"] });
      if (r.type === "playlist" && r.playlistId) {
        toast(t("import.youtube.playlistStarted"));
        nav(`/playlist/${r.playlistId}`);
      } else toast(t("import.youtube.videoStarted"));
    },
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <section className="panel">
      <div className="mb-4 flex items-center gap-2">
        <SquarePlay className="size-6 text-coral" />
        <h2 className="text-xl font-bold">YouTube & YouTube Music</h2>
      </div>
      <p className="-mt-2 mb-4 max-w-prose text-sm text-muted">{t("import.youtube.text")}</p>
      <form
        className="flex flex-col gap-2 sm:flex-row"
        onSubmit={(e) => {
          e.preventDefault();
          if (url.trim()) run.mutate();
        }}
      >
        <input
          className="field flex-1"
          type="url"
          inputMode="url"
          placeholder="https://music.youtube.com/playlist?list=…"
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          aria-label={t("import.youtube.url")}
        />
        <button className="btn btn-primary" disabled={!url.trim() || run.isPending}>
          {run.isPending && <Spinner />}
          {t("import.youtube.submit")}
        </button>
      </form>
      {/list=/i.test(url) && (
        <div className="mt-3">
          <LimitPicker id="yt-limit" value={limit} onChange={setLimit} />
        </div>
      )}
    </section>
  );
}

function ConnectYourSpotify() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [form, setForm] = useState({ baseUrl: "", apiKey: "" });
  const connect = useMutation({
    mutationFn: () => api.connectYourSpotify(form.baseUrl.trim(), form.apiKey.trim()),
    onSuccess: (r) => {
      toast(t("import.yourspotify.connected", { count: r.playlists }));
      void qc.invalidateQueries({ queryKey: ["sources"] });
    },
  });
  return (
    <form
      className="grid gap-3 sm:grid-cols-2"
      onSubmit={(e) => {
        e.preventDefault();
        connect.mutate();
      }}
    >
      <div>
        <label className="label" htmlFor="ys-url">
          {t("import.yourspotify.address")}
        </label>
        <input
          id="ys-url"
          className="field"
          type="url"
          placeholder="https://music.example.com"
          value={form.baseUrl}
          onChange={(e) => setForm({ ...form, baseUrl: e.target.value })}
        />
      </div>
      <div>
        <label className="label" htmlFor="ys-key">
          {t("import.yourspotify.apiKey")}
        </label>
        <input
          id="ys-key"
          className="field font-mono"
          autoComplete="off"
          placeholder="ysk_…"
          value={form.apiKey}
          onChange={(e) => setForm({ ...form, apiKey: e.target.value })}
        />
      </div>
      <p className="text-xs text-muted sm:col-span-2">{t("import.yourspotify.keyHint")}</p>
      {connect.isError && <p className="text-sm text-coral sm:col-span-2">{errorText(connect.error)}</p>}
      <div className="sm:col-span-2">
        <button className="btn btn-primary" disabled={!form.baseUrl || !form.apiKey || connect.isPending}>
          {connect.isPending && <Spinner />}
          {t("import.connect")}
        </button>
      </div>
    </form>
  );
}

function Connected({ account }: { account: SourceAccount }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [confirm, setConfirm] = useState(false);
  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-xl bg-night px-4 py-3">
        <span className="flex items-center gap-2 text-sm">
          <Check className="size-4 text-mint" />
          {t("import.connectedAs", { label: account.label || account.baseUrl })}
        </span>
        <button className="btn btn-ghost py-1 text-muted" onClick={() => setConfirm(true)}>
          <Unplug className="size-4" /> {t("import.disconnect")}
        </button>
      </div>
      <SourcePicker kind={account.kind} />
      <Confirm
        open={confirm}
        onOpenChange={setConfirm}
        title={t("import.disconnectTitle")}
        text={t("import.disconnectText")}
        confirm={t("import.disconnect")}
        onConfirm={() =>
          api.disconnectSource(account.kind).then(
            () => void qc.invalidateQueries({ queryKey: ["sources"] }),
            (e) => toastError(errorText(e)),
          )
        }
      />
    </div>
  );
}

function SourcePicker({ kind }: { kind: string }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const { data, isPending, error, refetch, isFetching } = useQuery({
    queryKey: ["sourcePlaylists", kind],
    queryFn: () => api.sourcePlaylists(kind),
  });
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [limit, setLimit] = useState(0);
  const [asLikes, setAsLikes] = useState(true);
  const likedPicked = (data ?? []).some((p) => p.isLiked && picked.has(p.id));
  const run = useMutation({
    mutationFn: () =>
      api.importSourcePlaylists(
        kind,
        (data ?? []).filter((p) => picked.has(p.id)).map((p) => ({ id: p.id, name: p.name, image: p.image })),
        limit,
        asLikes,
      ),
    onSuccess: (r) => {
      toast(t("import.started", { count: r.playlistIds.length }));
      setPicked(new Set());
      void qc.invalidateQueries({ queryKey: ["sourcePlaylists", kind] });
      void qc.invalidateQueries({ queryKey: ["playlists"] });
      void qc.invalidateQueries({ queryKey: ["likeSources"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  if (isPending) return <Spinner className="text-accent" />;
  if (error)
    return (
      <p className="text-sm text-coral">
        {errorText(error)}{" "}
        <button className="underline" onClick={() => void refetch()}>
          {t("common.retry")}
        </button>
      </p>
    );
  const toggle = (id: string) => {
    const s = new Set(picked);
    if (s.has(id)) s.delete(id);
    else s.add(id);
    setPicked(s);
  };
  return (
    <div>
      <div className="mb-2 flex items-center justify-between gap-2">
        <h3 className="font-semibold">{t("import.choose")}</h3>
        <button className="btn btn-ghost py-1 text-sm text-muted" onClick={() => void refetch()} disabled={isFetching}>
          {t("common.refresh")}
        </button>
      </div>
      <ul className="max-h-[28rem] divide-y divide-line/50 overflow-y-auto rounded-xl bg-night scroll-thin">
        {data?.map((p) => {
          const imported = !!p.importedId;
          const disabled = !p.readable || imported;
          return (
            <li key={p.id}>
              <label
                className={clsx(
                  "flex items-center gap-3 px-3 py-2",
                  disabled ? "cursor-default" : "cursor-pointer hover:bg-surface",
                  !p.readable && "opacity-50",
                )}
              >
                <input
                  type="checkbox"
                  className="size-4 accent-accent"
                  disabled={disabled}
                  checked={picked.has(p.id) || imported}
                  onChange={() => toggle(p.id)}
                />
                {p.isLiked ? (
                  <span className="flex size-10 items-center justify-center rounded bg-linear-135 from-rose to-accent text-night">
                    <Heart className="size-5 fill-current" />
                  </span>
                ) : (
                  <Cover src={p.image || null} className="size-10 rounded" />
                )}
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium">{p.isLiked ? t("import.likedSongs") : p.name}</span>
                  <span className="block truncate text-xs text-muted">
                    {!p.readable
                      ? t("import.notReadable")
                      : [p.owner, t("track.count", { count: p.trackCount })].filter(Boolean).join(" · ")}
                  </span>
                </span>
                {imported && (
                  <Link to={`/playlist/${p.importedId}`} className="text-xs font-semibold text-mint hover:underline">
                    {t("import.imported")}
                  </Link>
                )}
              </label>
            </li>
          );
        })}
      </ul>
      {picked.size > 0 && (
        <div className="mt-3">
          <LimitPicker id={`${kind}-limit`} value={limit} onChange={setLimit} />
        </div>
      )}
      {likedPicked && (
        <div className="mt-3">
          <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
            <input type="checkbox" className="size-4 accent-accent" checked={asLikes} onChange={(e) => setAsLikes(e.target.checked)} />
            {t("likes.useAsLiked")}
          </label>
          <p className="mt-1 text-xs text-muted">{t("likes.importHint")}</p>
        </div>
      )}
      <div className="mt-3 flex items-center gap-3">
        <button className="btn btn-primary" disabled={picked.size === 0 || run.isPending} onClick={() => run.mutate()}>
          {run.isPending && <Spinner />}
          {t("import.importSelected", { count: picked.size })}
        </button>
        <span className="text-xs text-muted">{t("import.autoSyncHint")}</span>
      </div>
    </div>
  );
}
