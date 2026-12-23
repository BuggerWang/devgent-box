import React, { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { motion, useIsPresent } from 'motion/react';
import { Check, ChevronDown, Plus, Search, Star, X } from 'lucide-react';
import { SPRING_SNAPPY } from './Primitives';
import type { AssetSwitcherItem, AssetSwitcherTag } from './AssetSwitcherBar';

const TAG_TONE_CLASS: Record<NonNullable<AssetSwitcherTag['tone']>, string> = {
  indigo: 'bg-indigo-500/15 text-indigo-400',
  amber: 'bg-amber-500/15 text-amber-400',
  emerald: 'bg-emerald-500/12 text-emerald-400',
  rose: 'bg-rose-500/12 text-rose-400',
  sky: 'bg-sky-500/12 text-sky-400',
  neutral: 'bg-[var(--bg-elevated)] text-[var(--text-muted)]',
};

/**
 * Portals page-specific navigation & contextual controls directly into App.tsx's 46px L0 header.
 * Automatically unmounts at t=0ms when AnimatePresence begins exiting the page.
 */
export function TopbarSlot({
  context,
  actions,
  hideDefaultCrumb = false,
}: {
  context?: React.ReactNode;
  actions?: React.ReactNode;
  hideDefaultCrumb?: boolean;
}) {
  const isPresent = useIsPresent();
  const [targets, setTargets] = useState<{ ctx: HTMLElement | null; act: HTMLElement | null }>({
    ctx: null,
    act: null,
  });

  useLayoutEffect(() => {
    if (typeof document === 'undefined') return;
    setTargets({
      ctx: document.getElementById('app-topbar-context'),
      act: document.getElementById('app-topbar-actions'),
    });
  }, []);

  useLayoutEffect(() => {
    if (typeof document === 'undefined') return;
    const root = document.getElementById('app-topbar-root');
    if (!root) return;
    if (isPresent && hideDefaultCrumb) {
      root.dataset.hideCrumb = 'true';
      return () => {
        delete root.dataset.hideCrumb;
      };
    }
  }, [isPresent, hideDefaultCrumb]);

  if (!isPresent) return null;

  return (
    <>
      {context && targets.ctx ? createPortal(context, targets.ctx) : null}
      {actions && targets.act ? createPortal(actions, targets.act) : null}
    </>
  );
}

export interface UnderlineTabItem<T extends string> {
  id: T;
  label: string;
  badge?: number | string;
  icon?: React.ReactNode;
}

/**
 * L0 Topbar primary sub-view navigation (Linear v2 trackless 28px floating keycap pills + micro-icons).
 * Uses the recessed --bg-header frame as its natural plane — zero outer box, tactile active keycap.
 */
export function UnderlineTabs<T extends string>({
  items,
  value,
  onChange,
  withDivider = true,
}: {
  items: UnderlineTabItem<T>[];
  value: T;
  onChange: (id: T) => void;
  withDivider?: boolean;
}) {
  const uid = useId();
  return (
    <div className="flex items-center h-[48px] min-w-0 overflow-x-auto no-scrollbar">
      {withDivider && <span className="h-3.5 w-[1px] bg-[var(--border-subtle)] mx-1.5 shrink-0" />}
      <nav className="inline-flex items-center gap-1" role="tablist">
        {items.map((it) => {
          const active = it.id === value;
          const showBadge = it.badge !== undefined && it.badge !== '' && it.badge !== 0;
          return (
            <button
              key={it.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => onChange(it.id)}
              className={`group/tab relative h-[30px] px-3 rounded-lg inline-flex items-center gap-1.5 text-[13.5px] whitespace-nowrap transition-colors cursor-pointer select-none ${
                active
                  ? 'font-semibold text-[var(--text-main)]'
                  : 'font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]/80'
              }`}
            >
              {active && (
                <motion.span
                  layoutId={`topbar-keycap-${uid}`}
                  transition={SPRING_SNAPPY}
                  className="absolute inset-0 rounded-lg bg-[var(--bg-surface-solid)] border border-[var(--border-bright)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]"
                />
              )}
              {it.icon && (
                <span
                  className={`relative z-10 flex items-center shrink-0 transition-colors ${
                    active
                      ? 'text-[var(--accent-primary)]'
                      : 'text-[var(--text-muted)] group-hover/tab:text-[var(--text-sub)]'
                  }`}
                >
                  {it.icon}
                </span>
              )}
              <span className="relative z-10">{it.label}</span>
              {showBadge && (
                <span
                  className={`relative z-10 px-1.5 py-0.2 rounded-[5px] text-[11px] font-mono-num leading-tight transition-colors ${
                    active
                      ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)] font-semibold'
                      : 'bg-[var(--bg-hover)] text-[var(--text-muted)]'
                  }`}
                >
                  {it.badge}
                </span>
              )}
            </button>
          );
        })}
      </nav>
    </div>
  );
}

/**
 * Compact L0 searchable context/asset selector replacing full-width AssetSwitcherBar cards.
 */
export function ContextPickerPill({
  items,
  activeId,
  onSelect,
  onAdd,
  addLabel = '新增',
  searchPlaceholder = '搜索名称、地址或备注...',
  emptyLabel = '选择实例',
  leadingIcon,
  slashPrefix = true,
  widthClass = 'w-[184px]',
  pinnedIds,
  onTogglePin,
  filterOptions,
  getItemFilterGroup,
  customTrigger,
  popoverWidth = 420,
}: {
  items: AssetSwitcherItem[];
  activeId: string;
  onSelect: (id: string) => void;
  onAdd?: () => void;
  addLabel?: string;
  searchPlaceholder?: string;
  emptyLabel?: string;
  leadingIcon?: React.ReactNode;
  slashPrefix?: boolean;
  widthClass?: string;
  pinnedIds?: string[];
  onTogglePin?: (id: string) => void;
  filterOptions?: { id: string; label: string }[];
  getItemFilterGroup?: (item: AssetSwitcherItem) => string;
  customTrigger?: (opts: {
    open: boolean;
    toggle: () => void;
    triggerRef: React.RefObject<HTMLButtonElement | null>;
  }) => React.ReactNode;
  popoverWidth?: number;
}) {
  const triggerRef = useRef<HTMLButtonElement>(null);
  const popoverRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [filterGroup, setFilterGroup] = useState('all');
  const [highlightIdx, setHighlightIdx] = useState(0);
  const [pos, setPos] = useState<{ top: number; left: number; width: number }>({ top: 0, left: 0, width: popoverWidth });

  const activeItem = useMemo(() => items.find((i) => i.id === activeId) ?? items[0] ?? null, [items, activeId]);
  const pinnedSet = useMemo(() => new Set(pinnedIds ?? []), [pinnedIds]);

  const { ordered, pinnedCount } = useMemo(() => {
    const q = query.trim().toLowerCase();
    const matched = items.filter((it) => {
      if (filterGroup !== 'all' && getItemFilterGroup && getItemFilterGroup(it) !== filterGroup) {
        return false;
      }
      if (!q) return true;
      return (
        it.label.toLowerCase().includes(q) ||
        (it.subtitle && it.subtitle.toLowerCase().includes(q)) ||
        (it.badge && it.badge.toLowerCase().includes(q)) ||
        (it.note && it.note.toLowerCase().includes(q)) ||
        (it.tags && it.tags.some((t) => t.label.toLowerCase().includes(q)))
      );
    });
    if (!pinnedIds || pinnedIds.length === 0) {
      return { ordered: matched, pinnedCount: 0 };
    }
    const pinned: AssetSwitcherItem[] = [];
    const rest: AssetSwitcherItem[] = [];
    for (const it of matched) {
      if (pinnedSet.has(it.id)) pinned.push(it);
      else rest.push(it);
    }
    return { ordered: [...pinned, ...rest], pinnedCount: pinned.length };
  }, [items, query, filterGroup, getItemFilterGroup, pinnedIds, pinnedSet]);

  useEffect(() => {
    setHighlightIdx(0);
  }, [query, filterGroup, open]);

  useEffect(() => {
    if (!open) {
      setFilterGroup('all');
      return;
    }
    const updatePos = () => {
      const el = triggerRef.current;
      if (!el) return;
      const rect = el.getBoundingClientRect();
      const width = Math.min(popoverWidth, window.innerWidth - 24);
      const maxLeft = Math.max(12, window.innerWidth - width - 12);
      setPos({
        top: rect.bottom + 6,
        left: Math.min(Math.max(12, rect.left), maxLeft),
        width,
      });
    };
    updatePos();
    const t = window.setTimeout(() => inputRef.current?.focus(), 15);
    const onOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      if (popoverRef.current?.contains(target) || triggerRef.current?.contains(target)) return;
      setOpen(false);
    };
    window.addEventListener('resize', updatePos);
    window.addEventListener('scroll', updatePos, true);
    document.addEventListener('mousedown', onOutside);
    return () => {
      window.clearTimeout(t);
      window.removeEventListener('resize', updatePos);
      window.removeEventListener('scroll', updatePos, true);
      document.removeEventListener('mousedown', onOutside);
    };
  }, [open, popoverWidth]);

  const commitSelect = (id: string) => {
    onSelect(id);
    setOpen(false);
    setQuery('');
  };

  const renderRow = (it: AssetSwitcherItem, idx: number) => {
    const isAct = it.id === activeItem?.id;
    const isHi = idx === highlightIdx;
    const isPinned = pinnedSet.has(it.id);
    return (
      <div
        key={it.id}
        role="option"
        aria-selected={isAct}
        onMouseEnter={() => setHighlightIdx(idx)}
        onClick={() => commitSelect(it.id)}
        title={it.subtitle ? `${it.label} · ${it.subtitle}` : it.label}
        className={`group w-full h-[34px] px-2.5 rounded-lg text-left flex items-center justify-between gap-2 transition-colors cursor-pointer select-none ${
          isAct
            ? 'bg-[var(--accent-soft)]/75 text-[var(--text-main)]'
            : isHi
              ? 'bg-[var(--bg-hover)] text-[var(--text-main)]'
              : 'text-[var(--text-sub)] hover:bg-[var(--bg-hover)]'
        }`}
      >
        <div className="flex items-center gap-2 min-w-0 flex-1">
          <span className={`w-2 h-2 rounded-full shrink-0 ${it.dotClass}`} />
          <span className="text-[13px] font-medium text-[var(--text-main)] truncate max-w-[140px] shrink-0">
            {it.label}
          </span>
          {it.badge && (
            <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[10px] font-code text-[var(--text-muted)] shrink-0">
              {it.badge}
            </span>
          )}
          {it.subtitle && (
            <span className="text-[11.5px] font-mono-num text-[var(--text-muted)] truncate flex-1 min-w-0">
              {it.subtitle}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          {it.tags?.slice(0, 2).map((t, ti) => (
            <span
              key={ti}
              className={`px-1.5 py-0.2 rounded text-[10.5px] font-medium ${TAG_TONE_CLASS[t.tone ?? 'neutral']}`}
            >
              {t.label}
            </span>
          ))}
          {onTogglePin && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onTogglePin(it.id);
              }}
              title={isPinned ? '取消置顶' : '置顶常用'}
              className={`p-1 rounded hover:bg-[var(--bg-elevated)] transition cursor-pointer ${
                isPinned
                  ? 'text-amber-400 opacity-100'
                  : 'text-[var(--text-muted)] opacity-0 group-hover:opacity-75 hover:!opacity-100'
              }`}
            >
              <Star className={`w-3.5 h-3.5 ${isPinned ? 'fill-amber-400' : ''}`} />
            </button>
          )}
          {isAct && <Check className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />}
        </div>
      </div>
    );
  };

  return (
    <div className="inline-flex items-center gap-1.5 shrink-0">
      {customTrigger ? (
        customTrigger({ open, toggle: () => setOpen((v) => !v), triggerRef })
      ) : (
        <>
          {slashPrefix && <span className="text-[var(--text-muted)]/50 text-[13px] select-none">/</span>}
          <button
            ref={triggerRef}
            type="button"
            onClick={() => setOpen((v) => !v)}
            title={activeItem?.subtitle ? `${activeItem.label} · ${activeItem.subtitle}` : activeItem?.label}
            className={`h-[30px] ${widthClass} px-2.5 rounded-lg border transition-colors inline-flex items-center justify-between gap-1.5 text-[13px] font-medium cursor-pointer ${
              open
                ? 'border-[var(--accent-primary)]/50 bg-[var(--bg-surface-solid)] text-[var(--text-main)]'
                : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/80 hover:bg-[var(--bg-surface-solid)] text-[var(--text-main)]'
            }`}
          >
            <span className="flex items-center gap-1.5 min-w-0 flex-1">
              {leadingIcon ? (
                <span className="shrink-0 flex items-center">{leadingIcon}</span>
              ) : activeItem ? (
                <span className={`w-2 h-2 rounded-full shrink-0 ${activeItem.dotClass}`} />
              ) : null}
              <span className="truncate">{activeItem ? activeItem.label : emptyLabel}</span>
            </span>
            <span className="flex items-center gap-1 shrink-0">
              {activeItem?.badge && (
                <span className="px-1 py-0.2 rounded bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-[10px] font-code text-[var(--text-muted)] shrink-0">
                  {activeItem.badge}
                </span>
              )}
              <ChevronDown className={`w-3.5 h-3.5 text-[var(--text-muted)] shrink-0 transition-transform ${open ? 'rotate-180' : ''}`} />
            </span>
          </button>
        </>
      )}

      {open &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            ref={popoverRef}
            style={{ top: pos.top, left: pos.left, width: pos.width }}
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                e.preventDefault();
                setOpen(false);
              } else if (e.key === 'ArrowDown') {
                e.preventDefault();
                setHighlightIdx((i) => (ordered.length ? (i + 1) % ordered.length : 0));
              } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                setHighlightIdx((i) => (ordered.length ? (i - 1 + ordered.length) % ordered.length : 0));
              } else if (e.key === 'Enter' && ordered[highlightIdx]) {
                e.preventDefault();
                commitSelect(ordered[highlightIdx].id);
              }
            }}
            className="fixed z-[130] rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] shadow-[0_16px_42px_rgba(0,0,0,0.22)] overflow-hidden flex flex-col"
          >
            {/* Search & Optional Type Filter Chips */}
            <div className="px-2.5 py-2 border-b border-[var(--border-subtle)] flex items-center gap-2">
              <Search className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
              <input
                ref={inputRef}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={searchPlaceholder}
                className="flex-1 min-w-0 bg-transparent text-[13px] text-[var(--text-main)] placeholder:text-[var(--text-muted)] outline-none"
              />
              {query && (
                <button
                  type="button"
                  onClick={() => setQuery('')}
                  className="text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer shrink-0"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
              {filterOptions && filterOptions.length > 0 && (
                <div className="flex items-center gap-0.5 p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] shrink-0">
                  {filterOptions.map((opt) => (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => setFilterGroup(opt.id)}
                      className={`px-1.5 py-0.5 rounded-md text-[11px] font-medium transition cursor-pointer ${
                        filterGroup === opt.id
                          ? 'bg-[var(--bg-surface-solid)] text-[var(--text-main)] shadow-[0_1px_1px_rgba(0,0,0,0.06)]'
                          : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                      }`}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              )}
            </div>

            {/* Compact Single-Line High-Density List (shows ~10 items without scrolling) */}
            <div className="max-h-[344px] overflow-y-auto p-1.5 space-y-0.5">
              {ordered.length === 0 ? (
                <div className="py-7 text-center text-[12px] text-[var(--text-muted)]">无匹配项</div>
              ) : pinnedCount > 0 ? (
                <>
                  <div className="px-2.5 pt-1 pb-0.5 text-[10.5px] font-medium text-[var(--text-muted)] flex items-center gap-1">
                    <Star className="w-2.5 h-2.5 text-amber-400 fill-amber-400" />
                    置顶
                  </div>
                  {ordered.slice(0, pinnedCount).map((it, idx) => renderRow(it, idx))}
                  {ordered.length > pinnedCount && (
                    <>
                      <div className="px-2.5 pt-2 pb-0.5 text-[10.5px] font-medium text-[var(--text-muted)]">
                        全部 ({ordered.length - pinnedCount})
                      </div>
                      {ordered.slice(pinnedCount).map((it, idx) => renderRow(it, idx + pinnedCount))}
                    </>
                  )}
                </>
              ) : (
                ordered.map((it, idx) => renderRow(it, idx))
              )}
            </div>

            {/* Footer with Add Action + Keyboard Hint */}
            <div className="px-2.5 py-1.5 border-t border-[var(--border-subtle)] bg-[var(--bg-subtle)]/45 flex items-center justify-between gap-2">
              {onAdd ? (
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false);
                    onAdd();
                  }}
                  className="px-2 py-1 rounded-lg text-[12.5px] font-medium text-[var(--accent-primary)] hover:bg-[var(--accent-soft)] flex items-center gap-1.5 transition-colors cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>{addLabel}</span>
                </button>
              ) : (
                <span />
              )}
              <span className="text-[11px] font-mono-num text-[var(--text-muted)] select-none">
                ↑↓ 切换 · ↵ 打开
              </span>
            </div>
          </div>,
          document.body
        )}
    </div>
  );
}

/**
 * Clean shelf-docked hairline tabs for split panes & right inspectors (sits on tinted shelf border-b).
 */
export function InspectorMicroTabs<T extends string>({
  items,
  value,
  onChange,
}: {
  items: { id: T; label: string; badge?: number | string; icon?: React.ReactNode }[];
  value: T;
  onChange: (id: T) => void;
}) {
  const uid = useId();
  return (
    <div className="flex items-center gap-3.5 h-full shrink-0" role="tablist">
      {items.map((it) => {
        const active = it.id === value;
        const showBadge = it.badge !== undefined && it.badge !== '' && it.badge !== 0;
        return (
          <button
            key={it.id}
            type="button"
            role="tab"
            aria-selected={active}
            onClick={() => onChange(it.id)}
            className={`relative h-full py-1.5 text-[13px] inline-flex items-center gap-1.5 whitespace-nowrap transition-colors cursor-pointer select-none ${
              active
                ? 'font-semibold text-[var(--text-main)]'
                : 'font-medium text-[var(--text-muted)] hover:text-[var(--text-main)]'
            }`}
          >
            {it.icon && (
              <span className={active ? 'text-[var(--accent-primary)]' : 'text-[var(--text-muted)]'}>{it.icon}</span>
            )}
            <span>{it.label}</span>
            {showBadge && (
              <span
                className={`px-1.5 py-0.2 rounded text-[11px] font-mono-num leading-tight ${
                  active
                    ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)] font-semibold'
                    : 'bg-[var(--bg-hover)] text-[var(--text-muted)]'
                }`}
              >
                {it.badge}
              </span>
            )}
            {active && (
              <motion.span
                layoutId={`micro-tab-${uid}`}
                transition={SPRING_SNAPPY}
                className="absolute left-0 right-0 -bottom-[1px] h-[2px] rounded-full bg-[var(--accent-primary)]"
              />
            )}
          </button>
        );
      })}
    </div>
  );
}

/**
 * Radio-indicator option strip for persistent strategy/mode settings (visually distinct from navigation tabs).
 */
export function RadioStrategyStrip<T extends string>({
  items,
  value,
  onChange,
}: {
  items: { id: T; label: string; hint?: string }[];
  value: T;
  onChange: (id: T) => void;
}) {
  const uid = useId();
  return (
    <div className="inline-flex items-center gap-1.5 flex-wrap" role="radiogroup">
      {items.map((it) => {
        const active = it.id === value;
        return (
          <button
            key={it.id}
            type="button"
            role="radio"
            aria-checked={active}
            onClick={() => onChange(it.id)}
            className={`relative h-8 px-3 rounded-lg border text-[13px] inline-flex items-center gap-2 transition-colors cursor-pointer ${
              active
                ? 'border-[var(--accent-primary)]/55 text-[var(--text-main)] font-medium'
                : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
            }`}
          >
            {active && (
              <motion.span
                layoutId={`radio-strategy-${uid}`}
                transition={SPRING_SNAPPY}
                className="pointer-events-none absolute inset-0 rounded-[7px] bg-[var(--accent-soft)]"
              />
            )}
            <span
              className={`relative z-10 w-3.5 h-3.5 rounded-full border flex items-center justify-center shrink-0 transition-colors ${
                active ? 'border-[var(--accent-primary)]' : 'border-[var(--text-muted)]/60'
              }`}
            >
              {active && (
                <motion.span
                  layoutId={`radio-dot-${uid}`}
                  transition={SPRING_SNAPPY}
                  className="w-1.5 h-1.5 rounded-full bg-[var(--accent-primary)]"
                />
              )}
            </span>
            <span className="relative z-10">{it.label}</span>
          </button>
        );
      })}
    </div>
  );
}

/**
 * Compact 28px button proportioned for L0 topbar right-side actions.
 */
export function TopbarButton({
  children,
  onClick,
  primary = false,
  disabled = false,
  title,
  className = '',
}: {
  children: React.ReactNode;
  onClick?: () => void;
  primary?: boolean;
  disabled?: boolean;
  title?: string;
  className?: string;
}) {
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={onClick}
      title={title}
      className={`btn-press h-[30px] px-2.5 rounded-lg text-[13px] font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer shrink-0 disabled:opacity-50 ${
        primary
          ? 'bg-[var(--cta-bg)] text-[var(--cta-fg)] hover:bg-[var(--cta-hover)] shadow-[var(--cta-shadow)]'
          : 'border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/85 hover:bg-[var(--bg-surface-solid)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
      } ${className}`}
    >
      {children}
    </button>
  );
}
