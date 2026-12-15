import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleCheck, KeyRound, ShieldCheck, Trash2, TriangleAlert, UserPlus } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { api } from "../api/client";
import { SERVICES, type Settings, type User } from "../api/types";
import { CookiesForm } from "../components/CookiesForm";
import { Confirm, Dialog, PageTitle, Spinner, Tabs } from "../components/ui";
import { errorText } from "../i18n";
import { Bars } from "../components/Bars";
import { bytes, dateTime, longDuration, quality } from "../lib/format";
import { Ranked } from "./Stats";
import { useUser } from "../lib/session";
import { toast, toastError } from "../lib/toast";
import { LogsSection } from "./AdminLogs";
import { QueueTab } from "./AdminQueue";
import { Section } from "./Settings";

type AdminTab = "users" | "settings" | "queue" | "errors" | "stats";
const TABS: AdminTab[] = ["users", "settings", "queue", "errors", "stats"];

export function Admin() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const tab = (TABS as string[]).includes(params.get("tab") ?? "") ? (params.get("tab") as AdminTab) : "users";
  const { data: queue } = useQuery({ queryKey: ["adminJobs"], queryFn: api.adminJobs, refetchInterval: tab === "queue" ? false : 30_000 });
  const { data: logs } = useQuery({ queryKey: ["adminLogs"], queryFn: api.adminLogs, refetchInterval: tab === "errors" ? false : 60_000 });
  return (
    <div className="space-y-5">
      <PageTitle sub={t("admin.sub")}>{t("nav.admin")}</PageTitle>
      <Tabs<AdminTab>
        value={tab}
        onChange={(v) => setParams(v === "users" ? {} : { tab: v }, { replace: true })}
        items={TABS.map((v) => ({
          value: v,
          label: t(`admin.tabs.${v}`),
          count: v === "queue" ? queue?.jobs.length : v === "errors" ? logs?.filter((e) => e.level === "ERROR").length : undefined,
        }))}
      />
      {tab === "users" && <Users />}
      {tab === "settings" && (
        <>
          <MatchSettings />
          <Section title={t("cookies.globalTitle")} text={t("cookies.globalText")}>
            <CookiesForm scope="global" load={api.globalCookies} save={api.setGlobalCookies} remove={api.deleteGlobalCookies} />
          </Section>
          <YtDlp />
          <CastPairings />
        </>
      )}
      {tab === "queue" && <QueueTab />}
      {tab === "errors" && (
        <>
          <LogsSection />
          <DirectApis />
        </>
      )}
      {tab === "stats" && <ServerStatsSections />}
    </div>
  );
}

      /** Failures of the services' own web APIs (they can change any time). */
      function DirectApis() {
        const { t, i18n } = useTranslation();
        const { data } = useQuery({ queryKey: ["directFailures"], queryFn: api.directFailures, refetchInterval: 60_000 });
        return (
          <Section title={t("admin.direct.title")} text={t("admin.direct.text")}>
            {!data ? (
              <Spinner />
            ) : data.length === 0 ? (
              <p className="flex items-center gap-2 text-sm text-mint">
                <CircleCheck className="size-4" /> {t("admin.direct.none")}
              </p>
            ) : (
              <ul className="divide-y divide-line/50 rounded-xl bg-night">
                {data.map((f) => {
                  const ok = !!f.okAt;
                  return (
                    <li key={f.service + f.call} className="px-4 py-3">
                      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                        {ok ? <CircleCheck className="size-4 text-mint" /> : <TriangleAlert className="size-4 text-coral" />}
                        <span className="font-medium">
                          {t(`service.${f.service}`)} · {f.call}
                        </span>
                        <span className="text-xs text-muted">
                          {ok
                            ? t("admin.direct.works", { when: dateTime(f.okAt!, i18n.language) })
                            : f.fallback
                              ? t("admin.direct.fallback", { fallback: f.fallback })
                              : t("admin.direct.noFallback")}
                        </span>
                      </div>
                      <p className="mt-1 text-xs break-words text-muted">
                        {t("admin.direct.count", { count: f.count, when: dateTime(f.last, i18n.language) })}
                      </p>
                      <p className="mt-1 font-mono text-xs break-words text-faint">{f.error}</p>
                    </li>
                  );
                })}
              </ul>
            )}
          </Section>
        );
      }

function Users() {
  const { t, i18n } = useTranslation();
  const me = useUser();
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ["users"], queryFn: api.users });
  const [create, setCreate] = useState(false);
  const [pw, setPw] = useState<User | null>(null);
  const [del, setDel] = useState<User | null>(null);
  const refresh = () => void qc.invalidateQueries({ queryKey: ["users"] });
  const toggleAdmin = useMutation({
    mutationFn: (u: User) => api.updateUser(u.id, { isAdmin: !u.isAdmin }),
    onSuccess: refresh,
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <Section title={t("admin.users")} text={t("admin.usersText")}>
      <ul className="mb-4 divide-y divide-line/50 rounded-xl bg-night">
        {data?.map((u) => (
          <li key={u.id} className="flex flex-wrap items-center gap-3 px-4 py-2.5">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2 font-medium">
                {u.username}
                {u.isAdmin && <ShieldCheck className="size-4 text-accent" aria-label={t("admin.isAdmin")} />}
              </div>
              <div className="text-xs text-muted">{t("admin.since", { when: dateTime(u.createdAt, i18n.language) })}</div>
            </div>
            <label className="flex items-center gap-2 text-sm text-muted">
              <input
                type="checkbox"
                className="size-4 accent-accent"
                checked={u.isAdmin}
                disabled={u.id === me?.id || toggleAdmin.isPending}
                onChange={() => toggleAdmin.mutate(u)}
              />
              {t("admin.isAdmin")}
            </label>
            <button className="icon-btn" aria-label={t("admin.setPassword")} onClick={() => setPw(u)}>
              <KeyRound className="size-4" />
            </button>
            <button className="icon-btn hover:text-coral" aria-label={t("admin.deleteUser")} disabled={u.id === me?.id} onClick={() => setDel(u)}>
              <Trash2 className="size-4" />
            </button>
          </li>
        ))}
      </ul>
      <button className="btn btn-primary" onClick={() => setCreate(true)}>
        <UserPlus className="size-4" /> {t("admin.newUser")}
      </button>
      <CreateUser open={create} onOpenChange={setCreate} onDone={refresh} />
      <SetPassword user={pw} onClose={() => setPw(null)} />
      <Confirm
        open={!!del}
        onOpenChange={(o) => !o && setDel(null)}
        title={t("admin.deleteUser")}
        text={t("admin.deleteUserText", { name: del?.username ?? "" })}
        confirm={t("admin.deleteUser")}
        onConfirm={() => api.deleteUser(del!.id).then(refresh, (e) => toastError(errorText(e)))}
      />
    </Section>
  );
}

function CreateUser({ open, onOpenChange, onDone }: { open: boolean; onOpenChange: (o: boolean) => void; onDone: () => void }) {
  const { t } = useTranslation();
  const [form, setForm] = useState({ username: "", password: "", isAdmin: false });
  useEffect(() => {
    if (open) setForm({ username: "", password: "", isAdmin: false });
  }, [open]);
  const run = useMutation({
    mutationFn: () => api.createUser(form.username.trim(), form.password, form.isAdmin),
    onSuccess: (u) => {
      toast(t("admin.userCreated", { name: u.username }));
      onDone();
      onOpenChange(false);
    },
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t("admin.newUser")}>
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          run.mutate();
        }}
      >
        <div>
          <label className="label" htmlFor="nu-name">
            {t("login.username")}
          </label>
          <input
            id="nu-name"
            className="field"
            autoComplete="off"
            value={form.username}
            onChange={(e) => setForm({ ...form, username: e.target.value })}
          />
        </div>
        <div>
          <label className="label" htmlFor="nu-pw">
            {t("login.password")}
          </label>
          <input
            id="nu-pw"
            type="password"
            className="field"
            autoComplete="new-password"
            minLength={8}
            value={form.password}
            onChange={(e) => setForm({ ...form, password: e.target.value })}
          />
          <p className="mt-1 text-xs text-muted">{t("admin.passwordRule")}</p>
        </div>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" className="size-4 accent-accent" checked={form.isAdmin} onChange={(e) => setForm({ ...form, isAdmin: e.target.checked })} />
          {t("admin.isAdmin")}
        </label>
        {run.isError && <p className="text-sm text-coral">{errorText(run.error)}</p>}
        <div className="flex justify-end gap-2 pt-2">
          <button type="button" className="btn btn-ghost" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </button>
          <button className="btn btn-primary" disabled={!form.username.trim() || form.password.length < 8 || run.isPending}>
            {t("admin.create")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

function SetPassword({ user, onClose }: { user: User | null; onClose: () => void }) {
  const { t } = useTranslation();
  const [pw, setPw] = useState("");
  useEffect(() => {
    setPw("");
  }, [user]);
  const run = useMutation({
    mutationFn: () => api.updateUser(user!.id, { password: pw }),
    onSuccess: () => {
      toast(t("admin.passwordSet", { name: user!.username }));
      onClose();
    },
  });
  return (
    <Dialog open={!!user} onOpenChange={(o) => !o && onClose()} title={t("admin.setPassword")} description={user?.username}>
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          run.mutate();
        }}
      >
        <input
          type="password"
          className="field"
          autoComplete="new-password"
          minLength={8}
          value={pw}
          onChange={(e) => setPw(e.target.value)}
          aria-label={t("settings.newPassword")}
          placeholder={t("settings.newPassword")}
        />
        <p className="text-xs text-muted">{t("admin.setPasswordHint")}</p>
        {run.isError && <p className="text-sm text-coral">{errorText(run.error)}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className="btn btn-ghost" onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button className="btn btn-primary" disabled={pw.length < 8 || run.isPending}>
            {t("common.save")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

function MatchSettings() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ["settings"], queryFn: api.settings });
  const [form, setForm] = useState<Settings | null>(null);
  useEffect(() => {
    if (data) setForm(data);
  }, [data]);
  const save = useMutation({
    mutationFn: (s: Settings) => api.saveSettings(s),
    onSuccess: (s) => {
      qc.setQueryData(["settings"], s);
      toast(t("common.saved"));
    },
    onError: (e) => toastError(errorText(e)),
  });
  if (!form) return null;
  const field = (key: keyof Settings, step: number, min: number, max: number) => (
    <div>
      <label className="label" htmlFor={`st-${key}`}>
        {t(`admin.settings.${key}`)}
      </label>
      <input
        id={`st-${key}`}
        type="number"
        className="field"
        step={step}
        min={min}
        max={max}
        value={form[key]}
        onChange={(e) => setForm({ ...form, [key]: Number(e.target.value) })}
      />
      <p className="mt-1 text-xs text-muted">{t(`admin.settings.${key}Hint`)}</p>
    </div>
  );
  return (
    <Section title={t("admin.matching")} text={t("admin.matchingText")}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate(form);
        }}
      >
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {field("tolerancePercent", 0.5, 0, 50)}
          {field("toleranceMinSeconds", 0.5, 0, 60)}
          {field("minMatchScore", 1, 0, 100)}
          {field("silenceThresholdDb", 1, -90, -20)}
          {field("silenceMinSeconds", 0.1, 0.1, 10)}
                    {field("syncIntervalHours", 1, 1, 168)}
                  </div>
                  <fieldset className="mt-5">
                    <legend className="label">{t("admin.settings.matchServices")}</legend>
                    <div className="flex flex-wrap gap-x-5 gap-y-2">
                      {SERVICES.map((s) => {
                        const on = form.matchServices.includes(s);
                        return (
                          <label key={s} className="flex items-center gap-2 text-sm">
                            <input
                              type="checkbox"
                              className="size-4 accent-accent"
                              checked={on}
                              disabled={on && form.matchServices.length === 1}
                              onChange={() =>
                                setForm({ ...form, matchServices: on ? form.matchServices.filter((x) => x !== s) : SERVICES.filter((x) => x === s || form.matchServices.includes(x)) })
                              }
                            />
                            {t(`service.${s}`)}
                          </label>
                        );
                      })}
                    </div>
                    <p className="mt-1 max-w-prose text-xs text-muted">{t("admin.settings.matchServicesHint")}</p>
                  </fieldset>
        <h3 className="mt-6 font-semibold">{t("admin.downloads")}</h3>
        <p className="mt-1 mb-4 max-w-prose text-sm text-muted">{t("admin.downloadsText")}</p>
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {field("parallelDownloads", 1, 1, 10)}
          {field("downloadWaitMinSeconds", 1, 0, 600)}
          {field("downloadWaitMaxSeconds", 1, 0, 600)}
          {field("rateLimitPauseMinutes", 5, 1, 1440)}
        </div>
        <button className="btn btn-primary mt-5" disabled={save.isPending}>
          {t("common.save")}
        </button>
      </form>
    </Section>
  );
}

/** Speakers that were paired with a code (Apple TV): forgetting one asks for the code again. */
function CastPairings() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ["castPairings"], queryFn: api.castPairings });
  const forget = useMutation({
    mutationFn: api.deleteCastPairing,
    onSuccess: () => {
      toast(t("admin.cast.forgotten"));
      void qc.invalidateQueries({ queryKey: ["castPairings"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <Section title={t("admin.cast.title")} text={t("admin.cast.text")}>
      {!data ? (
        <Spinner />
      ) : data.length === 0 ? (
        <p className="text-sm text-muted">{t("admin.cast.none")}</p>
      ) : (
        <ul className="divide-y divide-line/50 rounded-xl bg-night">
          {data.map((p) => (
            <li key={p.speakerId} className="flex items-center gap-3 px-4 py-3">
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{p.name || p.speakerId}</span>
                <span className="block text-xs text-muted">{t("admin.cast.since", { when: dateTime(p.createdAt, i18n.language) })}</span>
              </span>
              <button className="btn btn-ghost" disabled={forget.isPending} onClick={() => forget.mutate(p.speakerId)}>
                <Trash2 className="size-4" />
                {t("admin.cast.forget")}
              </button>
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

function YtDlp() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const { data, error } = useQuery({ queryKey: ["ytdlp"], queryFn: api.ytdlpVersion });
  const update = useMutation({
    mutationFn: api.ytdlpUpdate,
    onSuccess: (r) => {
      qc.setQueryData(["ytdlp"], { version: r.version });
      toast(t("admin.ytdlpUpdated", { version: r.version }));
    },
    onError: (e) => toastError(errorText(e)),
  });
  return (
    <Section title="yt-dlp" text={t("admin.ytdlpText")}>
      <div className="flex flex-wrap items-center gap-3">
        <span className="text-sm">
          {t("admin.ytdlpVersion")}: <strong className="tabular-nums">{data?.version ?? (error ? errorText(error) : "…")}</strong>
        </span>
        <button className="btn btn-outline" disabled={update.isPending} onClick={() => update.mutate()}>
          {update.isPending && <Spinner />}
          {t("admin.ytdlpUpdate")}
        </button>
      </div>
    </Section>
  );
}

/** Disk use and the listening of all users (totals only, no user history). */
function ServerStatsSections() {
  const { t, i18n } = useTranslation();
  const { data } = useQuery({ queryKey: ["serverStats"], queryFn: api.serverStats });
  if (!data) return <Spinner />;
  const { storage: st, plays } = data;
  const size = (n: number) => bytes(n, i18n.language);
  const time = (ms: number) => {
    const d = longDuration(ms);
    return d.h > 0 ? t("time.hm", d) : t("time.m", d);
  };
  const other = Math.max(0, st.diskBytes - st.freeBytes - st.mediaBytes);
  const pct = (n: number) => `${st.diskBytes ? (n / st.diskBytes) * 100 : 0}%`;
  const month = new Date();
  month.setDate(month.getDate() - 29);
  const days = Array.from({ length: 30 }, (_, i) => {
    const d = new Date(month.getFullYear(), month.getMonth(), month.getDate() + i);
    const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
    const v = plays.days.find((x) => x.day === key);
    const label = d.toLocaleDateString(i18n.language, { day: "numeric", month: "short" });
    return { key, label, value: v?.plays ?? 0, title: `${label}: ${t("stats.plays", { count: v?.plays ?? 0 })}` };
  });
  return (
    <>
      <Section title={t("admin.storage.title")} text={t("admin.storage.text")}>
        {st.diskBytes > 0 && (
          <div className="mb-6">
            <div className="flex h-3 overflow-hidden rounded-full bg-night" role="img" aria-label={t("admin.storage.disk", { free: size(st.freeBytes), total: size(st.diskBytes) })}>
              <div className="bg-accent" style={{ width: pct(st.mediaBytes) }} />
              <div className="bg-line" style={{ width: pct(other) }} />
            </div>
            <div className="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-xs text-muted">
              <span className="flex items-center gap-1.5">
                <span className="size-2 rounded-full bg-accent" /> {t("admin.storage.songs")} {size(st.mediaBytes)}
              </span>
              <span className="flex items-center gap-1.5">
                <span className="size-2 rounded-full bg-line" /> {t("admin.storage.other")} {size(other)}
              </span>
              <span>{t("admin.storage.disk", { free: size(st.freeBytes), total: size(st.diskBytes) })}</span>
            </div>
          </div>
        )}
        <div className="grid gap-8 md:grid-cols-2">
          <div>
            <h3 className="mb-2 text-sm font-semibold">{t("admin.storage.bySource")}</h3>
            <table className="w-full text-sm">
              <tbody className="divide-y divide-line/50">
                {st.sources.map((x) => (
                  <tr key={x.source}>
                    <td className="py-1.5">{t(`admin.storage.source.${x.source}`, { defaultValue: x.source })}</td>
                    <td className="py-1.5 text-right text-muted tabular-nums">{t("track.count", { count: x.count })}</td>
                    <td className="py-1.5 text-right tabular-nums">{size(x.bytes)}</td>
                  </tr>
                ))}
                <tr>
                  <td className="py-1.5" title={t("admin.storage.unusedText")}>
                    {t("admin.storage.unused")}
                  </td>
                  <td className="py-1.5 text-right text-muted tabular-nums">{t("track.count", { count: st.unused.count })}</td>
                  <td className="py-1.5 text-right tabular-nums">{size(st.unused.bytes)}</td>
                </tr>
              </tbody>
            </table>
            <p className="mt-1 text-xs text-faint">{t("admin.storage.unusedText")}</p>
            <h3 className="mt-6 mb-2 text-sm font-semibold">{t("admin.storage.folders")}</h3>
            <table className="w-full text-sm">
              <tbody className="divide-y divide-line/50">
                {st.dirs.map((d) => (
                  <tr key={d.name}>
                    <td className="py-1.5">{t(`admin.storage.dir.${d.name}`)}</td>
                    <td className="py-1.5 text-right tabular-nums">{size(d.bytes)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div>
            <h3 className="mb-2 text-sm font-semibold">{t("admin.storage.largest")}</h3>
            <ol className="space-y-1 text-sm">
              {st.largest.map((tr) => (
                <li key={tr.id} className="flex gap-3">
                  <span className="min-w-0 flex-1 truncate">
                    {tr.title} <span className="text-muted">· {tr.artist}</span>
                  </span>
                                    <span className="hidden shrink-0 text-xs text-faint sm:inline">{quality(tr)}</span>
                                    <span className="shrink-0 tabular-nums">{size(tr.sizeBytes)}</span>
                </li>
              ))}
            </ol>
          </div>
        </div>
        {st.growth.length > 0 && (
          <div className="mt-8">
            <h3 className="mb-3 text-sm font-semibold">{t("admin.storage.growth")}</h3>
            <Bars
              label={t("admin.storage.growth")}
              items={[...st.growth].reverse().map((g) => {
                const [y, m] = g.month.split("-").map(Number);
                const label = new Date(y, m - 1, 1).toLocaleDateString(i18n.language, { month: "short", year: "2-digit" });
                return { key: g.month, label, value: g.bytes, title: `${label}: ${t("track.count", { count: g.count })}, ${size(g.bytes)}` };
              })}
            />
          </div>
        )}
      </Section>
      <Section title={t("admin.listening.title")} text={t("admin.listening.text")}>
        <dl className="mb-8 flex flex-wrap gap-x-12 gap-y-4">
          {[
            [t("admin.listening.plays"), plays.plays.toLocaleString(i18n.language)],
            [t("admin.listening.time"), time(plays.ms)],
            [t("admin.listening.activeWeek"), plays.activeWeek],
            [t("admin.listening.activeMonth"), plays.activeMonth],
          ].map(([k, v]) => (
            <div key={String(k)}>
              <dt className="text-xs text-muted">{k}</dt>
              <dd className="font-display text-3xl font-extrabold tabular-nums">{v}</dd>
            </div>
          ))}
        </dl>
        <h3 className="mb-3 text-sm font-semibold">{t("admin.listening.perDay")}</h3>
        <Bars label={t("admin.listening.perDay")} items={days} />
        {plays.topTracks.length > 0 && (
          <>
            <h3 className="mt-8 mb-2 text-sm font-semibold">{t("admin.listening.top")}</h3>
            <Ranked items={plays.topTracks} unit={(n) => t("stats.plays", { count: n })} />
          </>
        )}
      </Section>
    </>
  );
}
