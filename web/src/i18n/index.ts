import i18n from "i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import { initReactI18next } from "react-i18next";
import en from "./en.json";
import de from "./de.json";
import { ApiError } from "../api/client";

export const languages = ["en", "de"] as const;

void i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources: { en: { translation: en }, de: { translation: de } },
    fallbackLng: "en",
    supportedLngs: languages,
    nonExplicitSupportedLngs: true,
    interpolation: { escapeValue: false },
    detection: { order: ["localStorage", "navigator"], lookupLocalStorage: "wh-lang", caches: ["localStorage"] },
  });

i18n.on("languageChanged", (lng) => {
  document.documentElement.lang = lng;
});
document.documentElement.lang = i18n.resolvedLanguage ?? "en";

/** Text for an error of the API (errors.<CODE>), else its message. */
export function errorText(err: unknown): string {
  if (err instanceof ApiError) {
        return i18n.t(`errors.${err.code}`, { defaultValue: err.message || i18n.t("errors.UNKNOWN"), detail: err.message });
  }
  return i18n.t("errors.UNKNOWN");
}

export default i18n;
