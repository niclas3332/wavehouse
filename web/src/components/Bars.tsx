/** A bar per period; the height shows the value. Plain HTML, no chart library. */
export function Bars({ items, label }: { items: { key: string; label: string; value: number; title: string }[]; label: string }) {
  const max = Math.max(1, ...items.map((i) => i.value));
  const every = Math.ceil(items.length / 7); // at most ~7 axis labels
  return (
    <figure aria-label={label}>
      <div className="flex h-36 items-end gap-[3px]">
        {items.map((i) => (
          <div key={i.key} className="group relative flex h-full max-w-10 min-w-0 flex-1 items-end" title={i.title}>
            <div
              className="w-full rounded-t-sm bg-accent/80 transition-colors group-hover:bg-accent"
              style={{ height: i.value > 0 ? `max(3px, ${(i.value / max) * 100}%)` : "1px", opacity: i.value > 0 ? 1 : 0.25 }}
            />
          </div>
        ))}
      </div>
      <div className="mt-1.5 flex gap-[3px] text-[11px] text-faint">
        {items.map((i, n) => (
          <span key={i.key} className="max-w-10 min-w-0 flex-1 overflow-visible whitespace-nowrap">
            {n % every === 0 ? i.label : ""}
          </span>
        ))}
      </div>
    </figure>
  );
}
