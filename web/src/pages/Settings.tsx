import { useMutation, useQueryClient } from "@tanstack/react-query";
import { LogOut } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api } from "../api/client";
import { CookiesForm } from "../components/CookiesForm";
import { PageTitle, Spinner } from "../components/ui";
import { errorText } from "../i18n";
import { useMe } from "../lib/session";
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
    navigator.serviceWorker?.controller?.postMessage({ type: "LOGOUT" });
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
