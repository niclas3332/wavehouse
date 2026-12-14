import { useTranslation } from "react-i18next";
import { Link } from "react-router";

export function NotFound() {
  const { t } = useTranslation();
  return (
    <div className="py-16">
      <h1 className="text-4xl font-extrabold">{t("notFound.title")}</h1>
      <p className="mt-2 text-muted">{t("notFound.text")}</p>
      <Link to="/" className="btn btn-primary mt-6">
        {t("nav.home")}
      </Link>
    </div>
  );
}
