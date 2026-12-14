import { useState } from "react";
import { useTranslation } from "react-i18next";

const PRESETS = [0, 50, 100, 250, 500];

/** Chooses how many of the newest songs of an imported playlist are kept (0: all). */
export function LimitPicker({ id, value, onChange }: { id: string; value: number; onChange: (v: number) => void }) {
  const { t } = useTranslation();
  const [custom, setCustom] = useState(!PRESETS.includes(value));
  return (
    <div>
      <label className="label" htmlFor={id}>
        {t("playlist.limit.label")}
      </label>
      <div className="flex flex-wrap gap-2">
        <select
          id={id}
          className="field w-auto"
          value={custom ? "custom" : String(value)}
          onChange={(e) => {
            if (e.target.value === "custom") {
              setCustom(true);
              if (PRESETS.includes(value)) onChange(value || 100);
              return;
            }
            setCustom(false);
            onChange(Number(e.target.value));
          }}
        >
          {PRESETS.map((n) => (
            <option key={n} value={n}>
              {n === 0 ? t("playlist.limit.all") : t("playlist.limit.newest", { count: n })}
            </option>
          ))}
          <option value="custom">{t("playlist.limit.custom")}</option>
        </select>
        {custom && (
          <input
            type="number"
            className="field w-28"
            min={1}
            max={100000}
            value={value || ""}
            aria-label={t("playlist.limit.customLabel")}
            onChange={(e) => onChange(Math.max(0, Math.min(100000, Math.floor(Number(e.target.value) || 0))))}
          />
        )}
      </div>
      <p className="mt-1 text-xs text-muted">{t("playlist.limit.hint")}</p>
    </div>
  );
}
