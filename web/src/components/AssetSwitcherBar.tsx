import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, ChevronDown, ChevronLeft, ChevronRight, Plus, Search, X } from 'lucide-react';

export interface AssetSwitcherTag {
  label: string;
  tone?: 'indigo' | 'amber' | 'emerald' | 'rose' | 'sky' | 'neutral';
}

export interface AssetSwitcherItem {
  id: string;
  label: string;
  /** Shown in dropdown & pill hover tooltip (e.g. root@192.168.1.10 / 10.0.0.1:5432) */
  subtitle?: string;
  /** Short compact badge on pill & dropdown (e.g. PG / MYSQL / REDIS / ES / SOLR) */
  badge?: string;
  /** Dot color class (e.g. bg-emerald-400, bg-sky-400, bg-rose-400, bg-violet-400) */
  dotClass: string;
  /** Active pill border/bg classes */
  activeClass: string;
  /** Extra metadata tags displayed inside the dropdown list */
  tags?: AssetSwitcherTag[];
  /** Optional note searchable in the dropdown */
  note?: string;
}

const TAG_TONE_CLASS: Record<NonNullable<AssetSwitcherTag['tone']>, string> = {
  indigo: 'bg-indigo-500/15 text-indigo-400',
  amber: 'bg-amber-500/15 text-amber-400',
  emerald: 'bg-emerald-500/12 text-emerald-400',
  rose: 'bg-rose-500/12 text-rose-400',
  sky: 'bg-sky-500/12 text-sky-400',
  neutral: 'bg-[var(--bg-elevated)] text-[var(--text-muted)]',
};

interface AssetSwitcherBarProps {
  items: AssetSwitcherItem[];
  activeId: string;
  onSelect: (id: string) => void;
  onAdd?: () => void;
  addLabel?: string;
  searchPlaceholder?: string;
  /** Optional extra controls rendered on the far right */
  rightExtra?: React.ReactNode;
}

export function AssetSwitcherBar({
  items,
  activeId,
  onSelect,
  onAdd,
  addLabel = '添加',
  searchPlaceholder = '搜索名称、地址或备注...',
  rightExtra,
}: AssetSwitcherBarProps) {
  const stripRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const popoverRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  const [canScrollLeft, setCanScrollLeft] = useState(false);
  const [canScrollRight, setCanScrollRight] = useState(false);
  const [hasOverflow, setHasOverflow] = useState(false);

  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [highlightIdx, setHighlightIdx] = useState(0);
  const [pos, setPos] = useState<{ top: number; left: number; width: number }>({ top: 0, left: 0, width: 340 });

  const updateScrollState = () => {
    const el = stripRef.current;
    if (!el) return;
    const overflow = el.scrollWidth > el.clientWidth + 2;
    setHasOverflow(overflow);
    setCanScrollLeft(el.scrollLeft > 4);
    setCanScrollRight(el.scrollLeft + el.clientWidth < el.scrollWidth - 4);
  };

  useEffect(() => {
    updateScrollState();
    const el = stripRef.current;
    if (!el) return;
    const ro = new ResizeObserver(updateScrollState);
    ro.observe(el);
    return () => ro.disconnect();
  }, [items]);

  // Smoothly keep the active pill inside the visible scroll viewport
  useEffect(() => {
    const el = stripRef.current;
    if (!el || !activeId) return;
    const btn = el.querySelector<HTMLElement>(`[data-asset-id="${CSS.escape(activeId)}"]`);
    if (btn) {
      btn.scrollIntoView({ behavior: 'smooth', inline: 'nearest', block: 'nearest' });
    }
    const t = window.setTimeout(updateScrollState, 180);
    return () => window.clearTimeout(t);
  }, [activeId, items.length]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (it) =>
        it.label.toLowerCase().includes(q) ||
        (it.subtitle || '').toLowerCase().includes(q) ||
        (it.badge || '').toLowerCase().includes(q) ||
        (it.note || '').toLowerCase().includes(q)
    );
  }, [items, query]);

  useEffect(() => {
    setHighlightIdx(0);
  }, [query, open]);

  // Position & dismiss popover cleanly via portal
  useEffect(() => {
    if (!open) return;
    const place = () => {
      const btn = triggerRef.current;
      if (!btn) return;
      const rect = btn.getBoundingClientRect();
      const width = Math.min(360, window.innerWidth - 24);
      const left = Math.max(12, Math.min(rect.right - width, window.innerWidth - width - 12));
      const top = rect.bottom + 6;
      setPos({ top, left, width });
    };
    place();
    window.setTimeout(() => inputRef.current?.focus(), 0);

    const onMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || popoverRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onResize = () => place();
    document.addEventListener('mousedown', onMouseDown);
    window.addEventListener('resize', onResize);
    window.addEventListener('scroll', onResize, true);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      window.removeEventListener('resize', onResize);
      window.removeEventListener('scroll', onResize, true);
    };
  }, [open]);

  const handleWheel = (e: React.WheelEvent<HTMLDivElement>) => {
    const el = stripRef.current;
    if (!el || el.scrollWidth <= el.clientWidth) return;
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
      e.preventDefault();
      el.scrollLeft += e.deltaY;
      updateScrollState();
    }
  };

  const scrollByStep = (dir: -1 | 1) => {
    const el = stripRef.current;
    if (!el) return;
    el.scrollBy({ left: dir * Math.max(220, el.clientWidth * 0.6), behavior: 'smooth' });
  };

  const showAllTrigger = items.length > 4 || hasOverflow;

  return (
    <div className="flex items-center gap-2 min-w-0">
      {/* Left scroll chevron (only when scrolled right) */}
      {canScrollLeft && (
        <button
          type="button"
          onClick={() => scrollByStep(-1)}
          aria-label="向左滚动"
          className="shrink-0 p-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/80 hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer transition"
        >
          <ChevronLeft className="w-3.5 h-3.5" />
        </button>
      )}

      {/* Single-row non-wrapping horizontal pill strip */}
      <div
        ref={stripRef}
        onScroll={updateScrollState}
        onWheel={handleWheel}
        className="flex items-center gap-1.5 flex-nowrap overflow-x-auto no-scrollbar flex-1 min-w-0 py-0.5"
      >
        {items.map((it) => {
          const selected = it.id === activeId;
          const tip = [it.label, it.subtitle, it.note].filter(Boolean).join(' · ');
          return (
            <button
              key={it.id}
              data-asset-id={it.id}
              type="button"
              title={tip}
              onClick={() => onSelect(it.id)}
              className={`shrink-0 px-3 py-1.5 rounded-xl border text-left flex items-center gap-2 transition cursor-pointer ${
                selected
                  ? `${it.activeClass} text-[var(--text-main)] font-semibold shadow-xs`
                  : 'border-[var(--border-subtle)] bg-[var(--bg-elevated)]/45 text-[var(--text-sub)] hover:border-[var(--border-bright)] hover:text-[var(--text-main)]'
              }`}
            >
              <span className={`w-2 h-2 rounded-full shrink-0 ${it.dotClass}`} />
              <span className="text-[13px] font-mono-num truncate max-w-[160px]">{it.label}</span>
              {it.badge && (
                <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.2 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)] shrink-0">
                  {it.badge}
                </span>
              )}
            </button>
          );
        })}
      </div>

      {/* Right scroll chevron (only when more items exist to the right) */}
      {canScrollRight && (
        <button
          type="button"
          onClick={() => scrollByStep(1)}
          aria-label="向右滚动"
          className="shrink-0 p-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/80 hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer transition"
        >
          <ChevronRight className="w-3.5 h-3.5" />
        </button>
      )}

      {/* Right action cluster: All/Search popover trigger + Add button + optional extra */}
      <div className="flex items-center gap-1.5 shrink-0">
        {showAllTrigger && (
          <button
            ref={triggerRef}
            type="button"
            onClick={() => {
              setQuery('');
              setOpen((v) => !v);
            }}
            className={`btn-press px-2.5 py-1.5 rounded-xl border text-[12.5px] font-mono-num flex items-center gap-1.5 cursor-pointer transition ${
              open
                ? 'border-[var(--accent-primary)]/50 bg-[var(--accent-primary)]/10 text-[var(--accent-primary)]'
                : 'border-[var(--border-subtle)] bg-[var(--bg-elevated)]/60 text-[var(--text-sub)] hover:border-[var(--border-bright)] hover:text-[var(--text-main)]'
            }`}
          >
            <Search className="w-3.5 h-3.5" />
            <span>全部 ({items.length})</span>
            <ChevronDown className={`w-3.5 h-3.5 transition-transform ${open ? 'rotate-180' : ''}`} />
          </button>
        )}

        {onAdd && (
          <button
            type="button"
            onClick={onAdd}
            className="btn-press px-3 py-1.5 rounded-xl border border-dashed border-[var(--border-bright)] text-[13px] font-medium text-[var(--accent-cyan)] hover:bg-sky-500/8 flex items-center gap-1.5 cursor-pointer"
          >
            <Plus className="w-3.5 h-3.5" /> {addLabel}
          </button>
        )}

        {rightExtra}
      </div>

      {/* Portal Searchable Asset Popover */}
      {open &&
        createPortal(
          <div
            ref={popoverRef}
            style={{ top: pos.top, left: pos.left, width: pos.width }}
            className="fixed z-[90] rounded-2xl border border-[var(--border-bright)] bg-[var(--bg-surface)] shadow-2xl overflow-hidden backdrop-blur-xl"
          >
            <div className="p-2.5 border-b border-[var(--border-subtle)] flex items-center gap-2">
              <Search className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0 ml-1" />
              <input
                ref={inputRef}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') {
                    setOpen(false);
                  } else if (e.key === 'ArrowDown') {
                    e.preventDefault();
                    setHighlightIdx((i) => (filtered.length === 0 ? 0 : (i + 1) % filtered.length));
                  } else if (e.key === 'ArrowUp') {
                    e.preventDefault();
                    setHighlightIdx((i) => (filtered.length === 0 ? 0 : (i - 1 + filtered.length) % filtered.length));
                  } else if (e.key === 'Enter' && filtered[highlightIdx]) {
                    e.preventDefault();
                    onSelect(filtered[highlightIdx].id);
                    setOpen(false);
                  }
                }}
                placeholder={searchPlaceholder}
                className="flex-1 bg-transparent outline-none text-[13px] text-[var(--text-main)] placeholder:text-[var(--text-muted)] font-mono-num"
              />
              {query && (
                <button
                  type="button"
                  onClick={() => setQuery('')}
                  className="p-0.5 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] cursor-pointer"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>

            <div className="max-h-[340px] overflow-y-auto p-1.5 space-y-0.5">
              {filtered.length === 0 ? (
                <div className="py-6 text-center text-[12.5px] text-[var(--text-muted)]">无匹配结果</div>
              ) : (
                filtered.map((it, idx) => {
                  const isActive = it.id === activeId;
                  const isHighlighted = idx === highlightIdx;
                  return (
                    <button
                      key={it.id}
                      type="button"
                      onMouseEnter={() => setHighlightIdx(idx)}
                      onClick={() => {
                        onSelect(it.id);
                        setOpen(false);
                      }}
                      className={`w-full px-3 py-2 rounded-xl text-left flex items-center justify-between gap-2.5 transition cursor-pointer ${
                        isActive
                          ? 'bg-[var(--accent-primary)]/12 text-[var(--text-main)]'
                          : isHighlighted
                          ? 'bg-[var(--bg-hover)] text-[var(--text-main)]'
                          : 'text-[var(--text-sub)]'
                      }`}
                    >
                      <div className="min-w-0 flex-1 space-y-0.5">
                        <div className="flex items-center gap-1.5 flex-wrap">
                          <span className={`w-2 h-2 rounded-full shrink-0 ${it.dotClass}`} />
                          <span className="text-[13px] font-semibold font-mono-num truncate">{it.label}</span>
                          {it.badge && (
                            <span className="text-[10.5px] font-mono-num uppercase px-1.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)]">
                              {it.badge}
                            </span>
                          )}
                          {it.tags?.map((tg) => (
                            <span
                              key={tg.label}
                              className={`text-[10.5px] font-mono-num px-1.5 rounded ${
                                TAG_TONE_CLASS[tg.tone ?? 'neutral']
                              }`}
                            >
                              {tg.label}
                            </span>
                          ))}
                        </div>
                        {(it.subtitle || it.note) && (
                          <div className="text-[11.5px] font-mono-num text-[var(--text-muted)] truncate pl-3.5">
                            {[it.subtitle, it.note].filter(Boolean).join(' · ')}
                          </div>
                        )}
                      </div>
                      {isActive && <Check className="w-4 h-4 text-[var(--accent-primary)] shrink-0" />}
                    </button>
                  );
                })
              )}
            </div>
          </div>,
          document.body
        )}
    </div>
  );
}
