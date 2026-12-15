import * as RDialog from "@radix-ui/react-dialog";
import clsx from "clsx";
import { Music2, TriangleAlert, WifiOff, X } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { ApiError, coverUrl } from "../api/client";
import { errorText } from "../i18n";
import { imgSrc } from "../lib/img";

/** Square cover of a track (or a fallback). */
export function Cover({
  trackId,
  src,
  className,
  alt = "",
}: {
  trackId?: string | null;
  src?: string | null;
  className?: string;
  alt?: string;
}) {
  const [failed, setFailed] = useState(false);
    const url = imgSrc(src) || (trackId ? coverUrl(trackId) : null);
  return (
    <div className={clsx("relative shrink-0 overflow-hidden bg-raised", className)}>
      {url && !failed ? (
        <img
          src={url}
          alt={alt}
          loading="lazy"
          decoding="async"
          onError={() => setFailed(true)}
          className="size-full object-cover"
        />
      ) : (
        <div className="flex size-full items-center justify-center text-faint">
          <Music2 className="size-[40%]" strokeWidth={1.5} />
        </div>
      )}
    </div>
  );
}

export function Dialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  wide,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  title: string;
  description?: string;
  children: ReactNode;
  wide?: boolean;
}) {
  const { t } = useTranslation();
  return (
    <RDialog.Root open={open} onOpenChange={onOpenChange}>
      <RDialog.Portal>
        <RDialog.Overlay className="fixed inset-0 z-50 bg-night/70 backdrop-blur-sm" />
        <RDialog.Content
          className={clsx(
            "glass-strong fixed top-1/2 left-1/2 z-50 max-h-[85dvh] w-[calc(100vw-2rem)] -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-2xl p-6 scroll-thin",
            wide ? "max-w-2xl" : "max-w-md",
          )}
          {...(description ? {} : { "aria-describedby": undefined })}
        >
          <div className="mb-4 flex items-start justify-between gap-4">
            <div>
              <RDialog.Title className="font-display text-xl font-bold">{title}</RDialog.Title>
              {description && (
                <RDialog.Description className="mt-1 text-sm text-muted">{description}</RDialog.Description>
              )}
            </div>
            <RDialog.Close className="icon-btn -mt-1 -mr-2" aria-label={t("common.close")}>
              <X className="size-5" />
            </RDialog.Close>
          </div>
          {children}
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}

export function Confirm({
  open,
  onOpenChange,
  title,
  text,
  confirm,
  onConfirm,
  danger = true,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  title: string;
  text: string;
  confirm: string;
  onConfirm: () => void;
  danger?: boolean;
}) {
  const { t } = useTranslation();
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={title} description={text}>
      <div className="flex justify-end gap-2">
        <button className="btn btn-ghost" onClick={() => onOpenChange(false)}>
          {t("common.cancel")}
        </button>
        <button
          className={clsx("btn", danger ? "btn-danger" : "btn-primary")}
          onClick={() => {
            onConfirm();
            onOpenChange(false);
          }}
        >
          {confirm}
        </button>
      </div>
    </Dialog>
  );
}

export function Tabs<T extends string>({
  value,
  onChange,
  items,
}: {
  value: T;
  onChange: (v: T) => void;
  items: { value: T; label: string; count?: number }[];
}) {
  return (
    <div role="tablist" className="flex gap-1 overflow-x-auto scroll-thin">
      {items.map((it) => (
        <button
          key={it.value}
          role="tab"
          aria-selected={value === it.value}
          onClick={() => onChange(it.value)}
          className={clsx(
            "flex shrink-0 items-center gap-2 rounded-full px-4 py-1.5 text-sm font-semibold transition-colors",
            value === it.value ? "bg-ink text-night" : "bg-surface text-muted hover:text-ink",
          )}
        >
          {it.label}
          {it.count !== undefined && it.count > 0 && (
            <span
              className={clsx(
                "rounded-full px-1.5 text-xs tabular-nums",
                value === it.value ? "bg-night/15" : "bg-accent text-night",
              )}
            >
              {it.count}
            </span>
          )}
        </button>
      ))}
    </div>
  );
}

export function Empty({ icon, title, text, action }: { icon: ReactNode; title: string; text?: string; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-start gap-3 rounded-2xl border border-dashed border-line px-6 py-10">
      <div className="text-accent">{icon}</div>
      <h3 className="text-lg font-bold">{title}</h3>
      {text && <p className="max-w-prose text-sm text-muted">{text}</p>}
      {action}
    </div>
  );
}

/** A page whose data could not be loaded: offline without a stored copy, or a server error. */
export function LoadError({ error }: { error: unknown }) {
  const { t } = useTranslation();
  if (error instanceof ApiError && error.status === 0) {
    return <Empty icon={<WifiOff className="size-7" />} title={t("offline.missingTitle")} text={t("offline.missingText")} />;
  }
  return <Empty icon={<TriangleAlert className="size-7" />} title={errorText(error)} />;
}

export function Spinner({ className }: { className?: string }) {
  return (
    <span
      className={clsx("inline-block size-4 animate-spin rounded-full border-2 border-current border-r-transparent", className)}
      role="status"
    />
  );
}

export function PageTitle({ children, sub }: { children: ReactNode; sub?: ReactNode }) {
  return (
    <header className="mb-6">
      <h1 className="text-3xl font-extrabold md:text-4xl">{children}</h1>
      {sub && <p className="mt-1 text-sm text-muted">{sub}</p>}
    </header>
  );
}

export function StatusDot({ status }: { status: string }) {
  const color =
    status === "done"
      ? "bg-mint"
      : status === "failed"
        ? "bg-coral"
        : status === "needs_review"
          ? "bg-accent"
                    : status === "skipped" || status === "cancelled"
            ? "bg-faint"
            : "bg-muted animate-pulse";
  return <span className={clsx("inline-block size-2 shrink-0 rounded-full", color)} />;
}
