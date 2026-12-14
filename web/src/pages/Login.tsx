import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import { Spinner } from "../components/ui";
import { errorText } from "../i18n";

export function Login() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const login = useMutation({
    mutationFn: () => api.login(username.trim(), password),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["me"] }),
  });
  return (
    <div className="grid min-h-dvh md:grid-cols-[1.1fr_1fr]">
      <section className="relative hidden flex-col justify-between overflow-hidden bg-surface p-12 md:flex">
        <div className="flex items-center gap-3">
          <img src="/icons/icon.svg" alt="" className="size-10" />
          <span className="font-display text-2xl font-extrabold">wavehouse</span>
        </div>
        <p className="max-w-md font-display text-5xl leading-[1.02] font-extrabold tracking-[-0.03em] lg:text-6xl">
          {t("login.claim")}
        </p>
        <Bars />
      </section>
      <section className="flex items-center justify-center p-6">
        <form
          className="w-full max-w-sm"
          onSubmit={(e) => {
            e.preventDefault();
            login.mutate();
          }}
        >
          <div className="mb-8 flex items-center gap-3 md:hidden">
            <img src="/icons/icon.svg" alt="" className="size-10" />
            <span className="font-display text-2xl font-extrabold">wavehouse</span>
          </div>
          <h1 className="text-3xl font-extrabold">{t("login.title")}</h1>
          <p className="mt-1 mb-6 text-sm text-muted">{t("login.hint")}</p>
          <label className="label" htmlFor="username">
            {t("login.username")}
          </label>
          <input
            id="username"
            className="field mb-4"
            autoComplete="username"
            autoCapitalize="none"
            autoFocus
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
          <label className="label" htmlFor="password">
            {t("login.password")}
          </label>
          <input
            id="password"
            type="password"
            className="field"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          {login.isError && (
            <p role="alert" className="mt-3 text-sm text-coral">
              {errorText(login.error)}
            </p>
          )}
          <button className="btn btn-primary mt-6 w-full py-2.5" disabled={!username || !password || login.isPending}>
            {login.isPending && <Spinner />}
            {t("login.submit")}
          </button>
        </form>
      </section>
    </div>
  );
}

/** Static level meter: a quiet picture of sound, no animation. */
function Bars() {
  const heights = [18, 34, 52, 40, 68, 90, 74, 56, 80, 62, 44, 70, 96, 78, 50, 36, 58, 42, 28, 20];
  return (
    <div aria-hidden className="flex h-28 items-end gap-2">
      {heights.map((h, i) => (
        <span key={i} className={i === 12 ? "w-3 rounded-full bg-accent" : "w-3 rounded-full bg-raised"} style={{ height: `${h}%` }} />
      ))}
    </div>
  );
}
