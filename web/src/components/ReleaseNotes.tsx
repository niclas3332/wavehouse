// Version link and the release notes dialog (src/changelog/CHANGELOG*.md,
// bundled into the app). The version comes from /me.
import { useState } from "react";
import Markdown, { type Components } from "react-markdown";
import { useTranslation } from "react-i18next";
import changelogDe from "../changelog/CHANGELOG.de.md?raw";
import changelogEn from "../changelog/CHANGELOG.md?raw";
import { formatVersion } from "../lib/format";
import { useMe } from "../lib/session";
import { Dialog } from "./ui";

const components: Components = {
  // the dialog title replaces the "# Release notes" heading of the file
  h1: () => null,
  h2: ({ node: _node, ...props }) => (
    <h2 className="border-t border-line pt-5 font-display text-lg font-bold first:border-t-0 first:pt-0" {...props} />
  ),
  h3: ({ node: _node, ...props }) => <h3 className="mt-1 text-sm font-semibold" {...props} />,
  p: ({ node: _node, ...props }) => <p className="text-sm text-muted" {...props} />,
  ul: ({ node: _node, ...props }) => <ul className="grid list-disc gap-1 pl-5 text-sm text-muted" {...props} />,
  strong: ({ node: _node, ...props }) => <strong className="font-semibold text-ink" {...props} />,
  a: ({ node: _node, ...props }) => (
    <a className="text-ink underline underline-offset-2 hover:text-accent" target="_blank" rel="noreferrer" {...props} />
  ),
  code: ({ node: _node, ...props }) => <code className="rounded bg-surface px-1 py-0.5 text-[0.85em] break-words" {...props} />,
  hr: () => null,
};

/** Small version link; opens the release notes. */
export function VersionLink({ className }: { className?: string }) {
  const { t, i18n } = useTranslation();
  const version = useMe().data?.version;
  const [open, setOpen] = useState(false);
  if (!version) return null;
  const changelog = i18n.resolvedLanguage === "de" ? changelogDe : changelogEn;
  return (
    <>
      <button
        type="button"
        className={className ?? "w-fit cursor-pointer px-3 text-xs text-faint tabular-nums hover:text-ink"}
        onClick={() => setOpen(true)}
        title={t("releaseNotes.open")}
        aria-haspopup="dialog"
      >
        {formatVersion(version)}
      </button>
      <Dialog
        open={open}
        onOpenChange={setOpen}
        title={t("releaseNotes.title")}
        description={t("releaseNotes.installed", { version: formatVersion(version) })}
        wide
      >
        <div className="grid gap-3">
          <Markdown components={components}>{changelog}</Markdown>
        </div>
      </Dialog>
    </>
  );
}
