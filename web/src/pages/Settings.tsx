import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, LogOut, Trash2 } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api } from "../api/client";
import type { NewApiKey, Share } from "../api/types";
import { CookiesForm } from "../components/CookiesForm";
import { Cover, PageTitle, Spinner } from "../components/ui";
import { errorText } from "../i18n";
import { useMe } from "../lib/session";
import { copy, linkAddress } from "../lib/share";
import { toast, toastError } from "../lib/toast";
import { usePlayer } from "../player/store";

export function Section({ title, text, children }: { title: string; text?: string; children: ReactNode }) {
  return (
    <section className="panel">
      <h2 className="text-lg font-bold">{title}</h2>
      {text && <p className="mt-1 mb-4 max-w-prose text-sm text-muted">{text}</p>}
      {!text && <div className="mb-4" />}
      {children}
    </section>
  );
}

export function SettingsPage() {
  const { t, i18n } = useTranslation();
  const { data: me } = useMe();
  const qc = useQueryClient();
  const lang = useMutation({
    mutationFn: (l: string) => api.setLocale(l),
    onSuccess: (_d, l) => {
      void i18n.changeLanguage(l || navigator.language);
      void qc.invalidateQueries({ queryKey: ["me"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
    const hide = useMutation({
      mutationFn: (v: boolean) => api.setHideUnavailable(v),
      onMutate: (v) => {
        if (me) qc.setQueryData(["me"], { ...me, user: { ...me.user, hideUnavailable: v } });
      },
      onSettled: () => void qc.invalidateQueries({ queryKey: ["me"] }),
      onError: (e) => toastError(errorText(e)),
    });
    const logout = async () => {
    await api.logout().catch(() => undefined);
    usePlayer.getState().setPlaying(false);
    qc.clear();
    qc.setQueryData(["me"], null);
  };
  return (
    <div className="space-y-5">
      <PageTitle sub={me ? t("settings.signedInAs", { name: me.user.username }) : undefined}>{t("nav.settings")}</PageTitle>

      <Section title={t("settings.language")}>
        <select
          className="field w-auto"
          value={me?.user.locale ?? ""}
          onChange={(e) => lang.mutate(e.target.value)}
          aria-label={t("settings.language")}
        >
          <option value="">{t("settings.languageAuto")}</option>
          <option value="en">English</option>
          <option value="de">Deutsch</option>
        </select>
      </Section>

            <Section title={t("settings.catalog")}>
              <label className="flex max-w-prose cursor-pointer items-start gap-3">
                <input
                  type="checkbox"
                  className="mt-0.5 size-4 shrink-0 cursor-pointer accent-accent"
                  checked={!!me?.user.hideUnavailable}
                  onChange={(e) => hide.mutate(e.target.checked)}
                />
                <span>
                  <span className="block text-sm font-medium">{t("settings.hideUnavailable")}</span>
                  <span className="mt-0.5 block text-sm text-muted">{t("settings.hideUnavailableText")}</span>
                </span>
              </label>
            </Section>

            <Section title={t("settings.sources")} text={t("settings.sourcesText")}>
        <Link to="/import" className="btn btn-outline">
          {t("settings.manageSources")}
        </Link>
      </Section>

      <Section title={t("cookies.ownTitle")} text={t("cookies.ownText")}>
        <CookiesForm scope="me" load={api.myCookies} save={api.setMyCookies} remove={api.deleteMyCookies} />
      </Section>

      <SharesSection />
      <KeysSection />

      <PasswordSection onChanged={logout} />

      <section className="flex flex-wrap items-center justify-between gap-3 px-1">
        <span className="text-xs text-faint">wavehouse {me?.version}</span>
        <button className="btn btn-outline" onClick={() => void logout()}>
          <LogOut className="size-4" /> {t("settings.logout")}
        </button>
      </section>
    </div>
  );
}

function PasswordSection({ onChanged }: { onChanged: () => void }) {
  const { t } = useTranslation();
  const [form, setForm] = useState({ current: "", next: "", repeat: "" });
  const change = useMutation({
    mutationFn: () => api.changePassword(form.current, form.next),
    onSuccess: () => {
      toast(t("settings.passwordChanged"));
      onChanged();
    },
  });
  const mismatch = form.repeat !== "" && form.next !== form.repeat;
  return (
    <Section title={t("settings.password")} text={t("settings.passwordText")}>
      <form
        className="grid max-w-md gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (!mismatch) change.mutate();
        }}
      >
        <input
          type="password"
          className="field"
          autoComplete="current-password"
          placeholder={t("settings.currentPassword")}
          aria-label={t("settings.currentPassword")}
          value={form.current}
          onChange={(e) => setForm({ ...form, current: e.target.value })}
        />
        <input
          type="password"
          className="field"
          autoComplete="new-password"
          minLength={8}
          placeholder={t("settings.newPassword")}
          aria-label={t("settings.newPassword")}
          value={form.next}
          onChange={(e) => setForm({ ...form, next: e.target.value })}
        />
        <input
          type="password"
          className="field"
          autoComplete="new-password"
          placeholder={t("settings.repeatPassword")}
          aria-label={t("settings.repeatPassword")}
          value={form.repeat}
          onChange={(e) => setForm({ ...form, repeat: e.target.value })}
        />
        {mismatch && <p className="text-sm text-coral">{t("settings.passwordMismatch")}</p>}
        {change.isError && <p className="text-sm text-coral">{errorText(change.error)}</p>}
        <div>
          <button className="btn btn-primary" disabled={!form.current || form.next.length < 8 || mismatch || change.isPending}>
            {change.isPending && <Spinner />}
            {t("settings.changePassword")}
          </button>
        </div>
      </form>
    </Section>
  );
}

function KeysSection() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const keys = useQuery({ queryKey: ["apiKeys"], queryFn: api.keys });
  const [name, setName] = useState("");
  const [created, setCreated] = useState<NewApiKey | null>(null);
  const create = useMutation({
    mutationFn: () => api.createKey(name.trim()),
    onSuccess: (k) => {
      setCreated(k);
      setName("");
      void qc.invalidateQueries({ queryKey: ["apiKeys"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  const remove = useMutation({
    mutationFn: (id: string) => api.deleteKey(id),
    onSuccess: (_, id) => {
      toast(t("keys.deleted"));
      if (created?.id === id) setCreated(null);
      void qc.invalidateQueries({ queryKey: ["apiKeys"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  const date = (iso: string) =>
    new Date(iso).toLocaleDateString(i18n.language, { dateStyle: "medium" });
  const copyKey = (token: string) =>
    void copy(token)
      .then(() => toast(t("keys.copied")))
      .catch((e) => toastError(errorText(e)));
  return (
    <Section title={t("keys.title")} text={t("keys.text")}>
      <form
        className="flex max-w-md gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) create.mutate();
        }}
      >
        <input
          className="field min-w-0 flex-1"
          maxLength={60}
          placeholder={t("keys.name")}
          aria-label={t("keys.name")}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <button
          className="btn btn-primary"
          disabled={!name.trim() || create.isPending}
        >
          {create.isPending && <Spinner />}
          {t("keys.create")}
        </button>
      </form>
      {created && (
        <div className="mt-3 grid max-w-xl gap-2">
          <p className="text-sm">{t("keys.once")}</p>
          <div className="flex items-center gap-2">
            <input
              className="field min-w-0 flex-1 font-mono text-xs"
              readOnly
              value={created.token}
              aria-label={created.name}
              onFocus={(e) => e.target.select()}
            />
            <button
              className="icon-btn"
              aria-label={t("keys.copy")}
              title={t("keys.copy")}
              onClick={() => copyKey(created.token)}
            >
              <Copy className="size-4" />
            </button>
          </div>
        </div>
      )}
      {keys.isPending ? (
        <Spinner />
      ) : !keys.data?.length ? (
        <p className="mt-3 text-sm text-muted">{t("keys.none")}</p>
      ) : (
        <ul className="mt-3 grid gap-2">
          {keys.data.map((k) => (
            <li key={k.id} className="flex items-center gap-3">
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{k.name}</div>
                <div className="truncate text-xs text-muted">
                  {t("keys.createdAt", { date: date(k.createdAt) })} ·{" "}
                  {k.lastUsedAt
                    ? t("keys.usedAt", { date: date(k.lastUsedAt) })
                    : t("keys.neverUsed")}
                </div>
              </div>
              <button
                className="icon-btn hover:text-coral"
                aria-label={t("keys.delete")}
                title={t("keys.delete")}
                disabled={remove.isPending}
                onClick={() => remove.mutate(k.id)}
              >
                <Trash2 className="size-4" />
              </button>
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

function SharesSection() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const shares = useQuery({ queryKey: ["shares"], queryFn: api.shares });
  const remove = useMutation({
    mutationFn: (token: string) => api.unshare(token),
    onSuccess: () => {
      toast(t("share.deleted"));
      void qc.invalidateQueries({ queryKey: ["shares"] });
    },
    onError: (e) => toastError(errorText(e)),
  });
  const copyLink = (s: Share) =>
    void copy(linkAddress(s.url, s.path))
      .then(() => toast(t("share.copied")))
      .catch((e) => toastError(errorText(e)));
  return (
    <Section title={t("share.title")} text={t("share.text")}>
      {shares.isPending ? (
        <Spinner />
      ) : !shares.data?.length ? (
        <p className="text-sm text-muted">{t("share.none")}</p>
      ) : (
        <ul className="grid gap-2">
          {shares.data.map((s) => (
            <li key={s.token} className="flex items-center gap-3">
              <Cover trackId={s.track.hasCover ? s.track.id : null} className="size-10 rounded-md" />
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{s.track.title}</div>
                <div className="truncate text-xs text-muted">{s.track.artist}</div>
              </div>
              <button className="icon-btn" aria-label={t("share.copy")} title={t("share.copy")} onClick={() => copyLink(s)}>
                <Copy className="size-4" />
              </button>
              <button
                className="icon-btn hover:text-coral"
                aria-label={t("share.delete")}
                title={t("share.delete")}
                disabled={remove.isPending}
                onClick={() => remove.mutate(s.token)}
              >
                <Trash2 className="size-4" />
              </button>
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}
