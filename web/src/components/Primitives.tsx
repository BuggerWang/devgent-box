import React, { createContext, useCallback, useContext, useEffect, useId, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import * as TooltipPrimitive from '@radix-ui/react-tooltip';
import { Toaster, toast as sonnerToast } from 'sonner';
import { Check, ChevronDown, ChevronLeft, ChevronRight, Copy, RefreshCw, Search, Trash2, X } from 'lucide-react';
import { cn } from '../lib/utils';

export const SPRING_SNAPPY = { type: 'spring' as const, stiffness: 480, damping: 36, mass: 0.78 };
export const SPRING_GENTLE = { type: 'spring' as const, stiffness: 340, damping: 32 };

// --- Accessible Radix Tooltip (shadcn/ui standard) ---

export function AppTooltip({
  content,
  children,
  side = 'top',
  disabled = false,
}: {
  content?: string;
  children: React.ReactNode;
  side?: 'top' | 'right' | 'bottom' | 'left';
  disabled?: boolean;
}) {
  if (!content || disabled) return <>{children}</>;
  return (
    <TooltipPrimitive.Root delayDuration={180}>
      <TooltipPrimitive.Trigger asChild>{children}</TooltipPrimitive.Trigger>
      <TooltipPrimitive.Portal>
        <TooltipPrimitive.Content
          side={side}
          sideOffset={8}
          className="aether-tooltip z-[90] px-2.5 py-1.5 rounded-lg text-[12px] font-medium leading-none select-none pointer-events-none"
        >
          {content}
        </TooltipPrimitive.Content>
      </TooltipPrimitive.Portal>
    </TooltipPrimitive.Root>
  );
}

// --- Sonner Toast Provider + Radix TooltipProvider ---

const ToastCtx = createContext<(msg: string, tone?: 'ok' | 'err' | 'info') => void>(() => {});

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const push = useCallback((message: string, tone: 'ok' | 'err' | 'info' = 'ok') => {
    if (tone === 'err') {
      sonnerToast.error(message);
    } else if (tone === 'info') {
      sonnerToast.info(message);
    } else {
      sonnerToast.success(message);
    }
  }, []);

  return (
    <TooltipPrimitive.Provider delayDuration={180} skipDelayDuration={80}>
      <ToastCtx.Provider value={push}>
        {children}
        <Toaster
          position="bottom-right"
          closeButton
          toastOptions={{
            duration: 2800,
            style: {
              background: 'var(--bg-surface-solid)',
              color: 'var(--text-main)',
              border: '1px solid var(--border-bright)',
              boxShadow: 'var(--popover-shadow)',
              borderRadius: '12px',
              fontSize: '13.5px',
              fontWeight: 500,
            },
          }}
        />
      </ToastCtx.Provider>
    </TooltipPrimitive.Provider>
  );
}

export function useToast() {
  return useContext(ToastCtx);
}

// --- Tactile Buttons ---

export function PrimaryButton({
  children,
  onClick,
  type = 'button',
  className = '',
  disabled = false,
}: {
  children: React.ReactNode;
  onClick?: (e: React.MouseEvent) => void;
  type?: 'button' | 'submit';
  className?: string;
  disabled?: boolean;
}) {
  return (
    <motion.button
      type={type}
      disabled={disabled}
      whileTap={{ scale: 0.98 }}
      onClick={onClick}
      className={cn(
        'cta-primary inline-flex items-center justify-center gap-2 px-4 py-2 rounded-xl text-[14.5px] cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed',
        className
      )}
    >
      {children}
    </motion.button>
  );
}

export function SecondaryButton({
  children,
  onClick,
  className = '',
  disabled = false,
}: {
  children: React.ReactNode;
  onClick?: (e: React.MouseEvent) => void;
  className?: string;
  disabled?: boolean;
}) {
  return (
    <motion.button
      type="button"
      disabled={disabled}
      whileTap={{ scale: 0.98 }}
      onClick={onClick}
      className={cn(
        'inline-flex items-center justify-center gap-1.5 px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] text-[14.5px] font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] shadow-[0_1px_1px_rgba(0,0,0,0.04)] transition-colors cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed',
        className
      )}
    >
      {children}
    </motion.button>
  );
}

// --- Inline Two-Step Confirm Button ---

export function ConfirmAction({
  onConfirm,
  label = '确认?',
  iconOnly = true,
  className = '',
}: {
  onConfirm: () => void | Promise<void>;
  label?: string;
  iconOnly?: boolean;
  className?: string;
}) {
  const [armed, setArmed] = useState(false);

  useEffect(() => {
    if (!armed) return;
    const t = setTimeout(() => setArmed(false), 3000);
    return () => clearTimeout(t);
  }, [armed]);

  return (
    <motion.button
      layout
      type="button"
      whileTap={{ scale: 0.95 }}
      onClick={(e) => {
        e.stopPropagation();
        if (!armed) {
          setArmed(true);
          return;
        }
        setArmed(false);
        onConfirm();
      }}
      className={`cursor-pointer transition rounded-lg ${
        armed
          ? 'px-2 py-0.5 bg-rose-500/15 border border-rose-500/40 text-rose-500 text-[12px] font-mono-num'
          : `p-1.5 text-[var(--text-muted)] hover:text-rose-500 hover:bg-rose-500/10 ${className}`
      }`}
      title={armed ? '再次点击确认' : '删除'}
    >
      {armed ? label : iconOnly ? <Trash2 className="w-3.5 h-3.5" /> : label}
    </motion.button>
  );
}

// --- Spring AetherSelect Dropdown ---

export interface SelectOption {
  value: string;
  label: string;
  badge?: string;
  description?: string;
}

export function AetherSelect({
  value,
  options,
  onChange,
  placeholder = '请选择',
  leadingDot,
  footerAction,
  className = '',
}: {
  value: string;
  options: SelectOption[];
  onChange: (val: string) => void;
  placeholder?: string;
  leadingDot?: boolean;
  footerAction?: { label: string; onClick: () => void };
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [focusIdx, setFocusIdx] = useState(-1);
  const rootRef = useRef<HTMLDivElement>(null);
  const selected = options.find((o) => o.value === value);

  useEffect(() => {
    if (!open) return;
    setFocusIdx(options.findIndex((o) => o.value === value));
    const onOutside = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setFocusIdx((i) => Math.min(options.length - 1, i + 1));
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        setFocusIdx((i) => Math.max(0, i - 1));
      }
      if (e.key === 'Enter' && focusIdx >= 0 && options[focusIdx]) {
        e.preventDefault();
        onChange(options[focusIdx].value);
        setOpen(false);
      }
    };
    window.addEventListener('mousedown', onOutside);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onOutside);
      window.removeEventListener('keydown', onKey);
    };
  }, [open, focusIdx, options, value, onChange]);

  return (
    <div ref={rootRef} className={`relative ${className}`}>
      <motion.button
        type="button"
        whileTap={{ scale: 0.99 }}
        onClick={() => setOpen((o) => !o)}
        className={`w-full px-3.5 py-2.5 rounded-xl border text-left flex items-center justify-between gap-2.5 transition cursor-pointer ${
          open
            ? 'border-[var(--accent-cyan)] ring-2 ring-sky-500/15 bg-[var(--bg-surface-solid)]'
            : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--input-bg)]'
        }`}
      >
        <span className="flex items-center gap-2 min-w-0">
          {leadingDot && <span className="w-2 h-2 rounded-full bg-emerald-500 shrink-0" />}
          <span className={`truncate text-[14px] ${selected ? 'text-[var(--text-main)] font-medium' : 'text-[var(--text-muted)]'}`}>
            {selected ? selected.label : placeholder}
          </span>
        </span>
        <span className="flex items-center gap-2 shrink-0">
          {selected?.badge && (
            <span className="text-[11px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-[var(--pill-bg)] text-[var(--text-sub)]">
              {selected.badge}
            </span>
          )}
          <ChevronDown className={`w-4 h-4 text-[var(--text-muted)] transition-transform duration-200 ${open ? 'rotate-180 text-[var(--text-main)]' : ''}`} />
        </span>
      </motion.button>

      <AnimatePresence>
        {open && (
          <motion.div
            initial={{ opacity: 0, y: -6, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -4, scale: 0.98 }}
            transition={{ duration: 0.16, ease: [0.22, 1, 0.36, 1] }}
            className="absolute left-0 right-0 mt-2 z-50 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] p-1.5 max-h-64 overflow-y-auto"
            style={{ boxShadow: 'var(--popover-shadow)' }}
          >
            {options.map((opt, idx) => {
              const active = opt.value === value;
              const focused = idx === focusIdx;
              return (
                <button
                  key={opt.value}
                  type="button"
                  onMouseEnter={() => setFocusIdx(idx)}
                  onClick={() => {
                    onChange(opt.value);
                    setOpen(false);
                  }}
                  className={`w-full text-left px-3 py-2 rounded-lg flex items-center justify-between gap-2 transition cursor-pointer ${
                    active || focused ? 'bg-[var(--pill-bg)] text-[var(--text-main)]' : 'text-[var(--text-sub)]'
                  }`}
                >
                  <div className="min-w-0">
                    <div className="text-[14px] font-medium truncate flex items-center gap-2">
                      <span className="truncate">{opt.label}</span>
                      {opt.badge && (
                        <span className="text-[11px] font-mono-num uppercase px-1.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)]">
                          {opt.badge}
                        </span>
                      )}
                    </div>
                    {opt.description && <div className="text-[12px] text-[var(--text-muted)] truncate mt-0.5">{opt.description}</div>}
                  </div>
                  {active && <Check className="w-4 h-4 text-[var(--accent-cyan)] shrink-0" />}
                </button>
              );
            })}
            {footerAction && (
              <div className="mt-1 pt-1 border-t border-[var(--border-subtle)]">
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false);
                    footerAction.onClick();
                  }}
                  className="w-full text-left px-3 py-2 rounded-lg text-[13.5px] font-medium text-[var(--accent-cyan)] hover:bg-[var(--bg-hover)] transition cursor-pointer"
                >
                  {footerAction.label}
                </button>
              </div>
            )}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

// --- Spring AetherSwitch ---

export function AetherSwitch({
  checked,
  onChange,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      onClick={() => onChange(!checked)}
      className={`relative inline-flex h-6 w-11 shrink-0 items-center rounded-full p-0.5 border transition-colors cursor-pointer ${
        checked ? 'bg-[var(--accent-primary)] border-transparent justify-end' : 'bg-[var(--bg-elevated)] border-[var(--border-bright)] justify-start'
      }`}
    >
      <motion.span
        layout
        transition={SPRING_SNAPPY}
        className={`block h-4.5 w-4.5 rounded-full shadow-sm ${checked ? 'bg-white' : 'bg-[var(--text-sub)]'}`}
      />
    </button>
  );
}

// --- GlassCard ---

export function GlassCard({
  children,
  className = '',
  style,
  onClick,
}: {
  children: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
  onClick?: () => void;
}) {
  return (
    <div onClick={onClick} style={style} className={`glass-card rounded-2xl ${className}`}>
      {children}
    </div>
  );
}

// --- Skeleton Loader ---

export function SkeletonBlock({ className = 'h-24 w-full' }: { className?: string }) {
  return <div className={`shimmer-skeleton rounded-2xl ${className}`} />;
}

// --- RingGauge ---

export function RingGauge({
  label,
  value,
  sub,
  color,
}: {
  label: string;
  value: number;
  sub: string;
  color: string;
}) {
  const clamped = Math.max(0, Math.min(100, value));
  const circumference = 2 * Math.PI * 32;
  const offset = circumference * (1 - clamped / 100);

  return (
    <GlassCard className="p-5 flex items-center gap-5">
      <svg className="w-[76px] h-[76px] -rotate-90 shrink-0" viewBox="0 0 80 80">
        <circle cx="40" cy="40" r="32" fill="none" stroke="var(--ring-track)" strokeWidth="6.5" />
        <motion.circle
          cx="40"
          cy="40"
          r="32"
          fill="none"
          stroke={color}
          strokeWidth="6.5"
          strokeLinecap="round"
          strokeDasharray={circumference}
          animate={{ strokeDashoffset: offset }}
          transition={SPRING_GENTLE}
        />
      </svg>
      <div className="min-w-0">
        <div className="text-[12.5px] text-[var(--text-muted)]">{label}</div>
        <div className="text-[26px] font-semibold font-mono-num leading-tight mt-0.5">{clamped.toFixed(1)}%</div>
        <div className="text-[12.5px] font-mono-num text-[var(--text-sub)] truncate">{sub}</div>
      </div>
    </GlassCard>
  );
}

// --- SparkAreaChart ---

export function SparkAreaChart({
  values,
  secondary,
  color = '#38bdf8',
  secondaryColor = '#a1a1aa',
  maxVal = 100,
  idSuffix = 'spark',
}: {
  values: number[];
  secondary?: number[];
  color?: string;
  secondaryColor?: string;
  maxVal?: number;
  idSuffix?: string;
}) {
  const pts = values.length > 1 ? values : [0, values[0] ?? 0];
  const peak = Math.max(maxVal, ...pts, ...(secondary ?? [0]), 1);
  const w = 720;
  const h = 132;
  const toPath = (arr: number[]) =>
    arr
      .map((v, i) => {
        const x = (i / Math.max(arr.length - 1, 1)) * w;
        const y = h - 10 - (Math.max(0, v) / peak) * (h - 24);
        return `${i === 0 ? 'M' : 'L'} ${x.toFixed(1)} ${y.toFixed(1)}`;
      })
      .join(' ');

  const mainLine = toPath(pts);
  const areaPath = `${mainLine} L ${w} ${h} L 0 ${h} Z`;
  const secLine = secondary && secondary.length > 1 ? toPath(secondary) : '';

  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="w-full h-[132px]">
      <defs>
        <linearGradient id={`grad-${idSuffix}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.22" />
          <stop offset="100%" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      <line x1="0" y1={h * 0.3} x2={w} y2={h * 0.3} stroke="var(--border-subtle)" strokeDasharray="4 4" />
      <line x1="0" y1={h * 0.65} x2={w} y2={h * 0.65} stroke="var(--border-subtle)" strokeDasharray="4 4" />
      {secLine && <path d={secLine} fill="none" stroke={secondaryColor} strokeWidth="2" />}
      <path d={areaPath} fill={`url(#grad-${idSuffix})`} />
      <path d={mainLine} fill="none" stroke={color} strokeWidth="2.2" />
    </svg>
  );
}

// --- Bidirectional Animated SlideDrawer (AnimatePresence) ---

export function SlideDrawer({
  open,
  title,
  onClose,
  children,
  footer,
}: {
  open: boolean;
  title: string;
  onClose: () => void;
  children: React.ReactNode;
  footer?: React.ReactNode;
}) {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.2 }}
          className="fixed inset-0 z-50 bg-black/50 backdrop-blur-sm flex justify-end"
          onClick={(e) => {
            if (e.target === e.currentTarget) onClose();
          }}
        >
          <motion.div
            initial={{ x: '100%' }}
            animate={{ x: 0 }}
            exit={{ x: '100%' }}
            transition={SPRING_GENTLE}
            className="w-full max-w-lg h-full bg-[var(--bg-surface-solid)] border-l border-[var(--border-subtle)] p-7 flex flex-col justify-between overflow-y-auto shadow-2xl"
          >
            <div className="space-y-5">
              <div className="flex items-center justify-between gap-4 pb-4 border-b border-[var(--border-subtle)]">
                <h2 className="text-[17px] font-semibold tracking-tight">{title}</h2>
                <motion.button
                  whileTap={{ scale: 0.94 }}
                  onClick={onClose}
                  className="w-8 h-8 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] flex items-center justify-center text-[var(--text-sub)] cursor-pointer"
                >
                  <X className="w-4 h-4" />
                </motion.button>
              </div>
              {children}
            </div>
            {footer && <div className="pt-5 mt-6 border-t border-[var(--border-subtle)]">{footer}</div>}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}

// --- Centered Modal Dialog (For lightweight forms & focused dialogs without wasted drawer height) ---

export function CenterModal({
  open,
  title,
  subtitle,
  size = 'md',
  onClose,
  children,
  footer,
}: {
  open: boolean;
  title: string;
  subtitle?: string;
  size?: 'sm' | 'md' | 'lg' | 'xl';
  onClose: () => void;
  children: React.ReactNode;
  footer?: React.ReactNode;
}) {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  const widthClass =
    size === 'sm' ? 'max-w-md' : size === 'lg' ? 'max-w-2xl' : size === 'xl' ? 'max-w-3xl' : 'max-w-lg';

  return (
    <AnimatePresence>
      {open && (
        <motion.div
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.18 }}
          className="fixed inset-0 z-50 bg-black/55 backdrop-blur-sm flex items-center justify-center p-4 sm:p-6"
          onClick={(e) => {
            if (e.target === e.currentTarget) onClose();
          }}
        >
          <motion.div
            initial={{ opacity: 0, scale: 0.96, y: 10 }}
            animate={{ opacity: 1, scale: 1, y: 0 }}
            exit={{ opacity: 0, scale: 0.96, y: 8 }}
            transition={SPRING_SNAPPY}
            className={`w-full ${widthClass} max-h-[86vh] rounded-2xl bg-[var(--bg-surface-solid)] border border-[var(--border-bright)] shadow-2xl flex flex-col overflow-hidden`}
          >
            <div className="px-6 py-4 border-b border-[var(--border-subtle)] flex items-center justify-between gap-4 shrink-0">
              <div className="min-w-0">
                <h2 className="text-[18px] font-semibold tracking-tight truncate">{title}</h2>
                {subtitle && <div className="text-[13.5px] text-[var(--text-muted)] mt-0.5 truncate">{subtitle}</div>}
              </div>
              <motion.button
                type="button"
                whileTap={{ scale: 0.94 }}
                onClick={onClose}
                className="w-8 h-8 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] flex items-center justify-center text-[var(--text-sub)] cursor-pointer shrink-0"
              >
                <X className="w-4 h-4" />
              </motion.button>
            </div>
            <div className="px-6 py-5 overflow-y-auto space-y-4">{children}</div>
            {footer && (
              <div className="px-6 py-4 border-t border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40 shrink-0">
                {footer}
              </div>
            )}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  );
}

// --- Shared-Layout Spring SegmentedTabs (beUI signature interaction!) ---

export function SegmentedTabs<T extends string>({
  items,
  value,
  onChange,
}: {
  items: { id: T; label: string }[];
  value: T;
  onChange: (v: T) => void;
  tone?: 'cyan' | 'rose';
}) {
  const groupId = useId();
  return (
    <div className="inline-flex items-center gap-1 p-1 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]">
      {items.map((it) => {
        const active = value === it.id;
        return (
          <button
            key={it.id}
            type="button"
            onClick={() => onChange(it.id)}
            className={`relative px-4 py-1.5 rounded-lg text-[14px] font-medium transition-colors cursor-pointer ${
              active ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-sub)]'
            }`}
          >
            {active && (
              <motion.span
                layoutId={`seg-pill-${groupId}`}
                transition={SPRING_SNAPPY}
                className="absolute inset-0 rounded-lg bg-[var(--bg-surface-solid)] border border-[var(--pill-active-border)] shadow-[0_1px_2px_rgba(0,0,0,0.08)]"
              />
            )}
            <span className="relative z-10">{it.label}</span>
          </button>
        );
      })}
    </div>
  );
}

// --- Searchable Combobox (Designed for 2,000+ Multi-Tenant Schemas without DOM Lag) ---

export function SearchableCombobox({
  value,
  options,
  totalCount,
  matchedCount,
  fromCache,
  loading,
  placeholder = '选择 Schema',
  searchPlaceholder = '输入租户 Schema 关键词过滤...',
  onSelect,
  onSearch,
  onRefresh,
  className = '',
}: {
  value: string;
  options: string[];
  totalCount: number;
  matchedCount: number;
  fromCache?: boolean;
  loading?: boolean;
  placeholder?: string;
  searchPlaceholder?: string;
  onSelect: (val: string) => void;
  onSearch: (q: string) => void;
  onRefresh?: () => void;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [focusIdx, setFocusIdx] = useState(0);
  const rootRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setTimeout(() => inputRef.current?.focus(), 20);
    const onOutside = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false);
    };
    window.addEventListener('mousedown', onOutside);
    return () => window.removeEventListener('mousedown', onOutside);
  }, [open]);

  useEffect(() => {
    setFocusIdx(0);
    const t = setTimeout(() => {
      onSearch(query);
    }, 120);
    return () => clearTimeout(t);
  }, [query]);

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      setOpen(false);
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      setFocusIdx((i) => Math.min(options.length - 1, i + 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setFocusIdx((i) => Math.max(0, i - 1));
    } else if (e.key === 'Enter' && options[focusIdx]) {
      e.preventDefault();
      onSelect(options[focusIdx]);
      setOpen(false);
    }
  };

  return (
    <div ref={rootRef} className={`relative ${className}`}>
      <div className="flex items-center gap-2">
        <motion.button
          type="button"
          whileTap={{ scale: 0.99 }}
          onClick={() => setOpen((o) => !o)}
          className={`flex-1 min-w-[220px] px-3.5 py-2 rounded-xl border text-left flex items-center justify-between gap-2.5 transition cursor-pointer ${
            open
              ? 'border-[var(--accent-cyan)] ring-2 ring-sky-500/15 bg-[var(--bg-surface-solid)]'
              : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--input-bg)]'
          }`}
        >
          <span className="flex items-center gap-2 min-w-0">
            <span className="w-2 h-2 rounded-full bg-sky-400 shrink-0" />
            <span className="truncate text-[13.5px] font-mono-num font-medium text-[var(--text-main)]">
              {value || placeholder}
            </span>
          </span>
          <span className="flex items-center gap-2 shrink-0">
            {totalCount > 0 && (
              <span className="text-[11px] font-mono-num px-1.5 py-0.5 rounded bg-sky-500/12 text-[var(--accent-cyan)]">
                {totalCount.toLocaleString()} {fromCache ? '缓存' : '实时'}
              </span>
            )}
            <ChevronDown className={`w-4 h-4 text-[var(--text-muted)] transition-transform duration-200 ${open ? 'rotate-180' : ''}`} />
          </span>
        </motion.button>
        {onRefresh && (
          <motion.button
            type="button"
            whileTap={{ scale: 0.94 }}
            onClick={onRefresh}
            title="从数据库强制刷新 Schema 缓存"
            className="h-[38px] px-3 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--accent-cyan)] flex items-center gap-1.5 text-[12.5px] font-mono-num cursor-pointer transition"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            刷新
          </motion.button>
        )}
      </div>

      <AnimatePresence>
        {open && (
          <motion.div
            initial={{ opacity: 0, y: -6, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -4, scale: 0.98 }}
            transition={{ duration: 0.16, ease: [0.22, 1, 0.36, 1] }}
            className="absolute left-0 right-0 mt-2 z-50 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden"
            style={{ boxShadow: 'var(--popover-shadow)' }}
          >
            <div className="p-2 border-b border-[var(--border-subtle)] flex items-center gap-2">
              <Search className="w-4 h-4 text-[var(--text-muted)] shrink-0 ml-1" />
              <input
                ref={inputRef}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={handleKeyDown}
                placeholder={searchPlaceholder}
                className="w-full bg-transparent text-[13.5px] font-mono-num text-[var(--text-main)] outline-none placeholder:text-[var(--text-muted)]"
              />
              {query && (
                <button
                  type="button"
                  onClick={() => setQuery('')}
                  className="text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer p-0.5"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>

            <div className="max-h-64 overflow-y-auto p-1.5">
              {options.length === 0 ? (
                <div className="py-6 text-center text-[13px] text-[var(--text-muted)]">
                  {loading ? '加载中...' : '未匹配到 Schema'}
                </div>
              ) : (
                options.map((s, idx) => {
                  const isAct = s === value;
                  const isFocused = idx === focusIdx;
                  return (
                    <button
                      key={s}
                      type="button"
                      onMouseEnter={() => setFocusIdx(idx)}
                      onClick={() => {
                        onSelect(s);
                        setOpen(false);
                      }}
                      className={`w-full text-left px-3 py-2 rounded-lg flex items-center justify-between gap-2 font-mono-num text-[13.5px] transition cursor-pointer ${
                        isAct || isFocused ? 'bg-[var(--pill-bg)] text-[var(--text-main)]' : 'text-[var(--text-sub)]'
                      }`}
                    >
                      <span className="truncate">{s}</span>
                      {isAct && <Check className="w-4 h-4 text-[var(--accent-cyan)] shrink-0" />}
                    </button>
                  );
                })
              )}
            </div>

            <div className="px-3 py-1.5 border-t border-[var(--border-subtle)] bg-[var(--bg-elevated)]/60 flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
              <span>
                显示 {options.length} / 匹配 {matchedCount.toLocaleString()}（共 {totalCount.toLocaleString()}）
              </span>
              <span>↑↓ 选择 · ↵ 确认</span>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

// --- Semantic Stacked Bar Chart for Gateway Analytics (Allow / Deny / Error) ---

export function StackedActivityChart({
  buckets,
  height = 148,
}: {
  buckets: { label: string; allow: number; deny: number; error: number; total: number }[];
  height?: number;
}) {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  const maxVal = Math.max(1, ...buckets.map((b) => b.total));
  const hovered = hoverIdx !== null ? buckets[hoverIdx] : null;

  return (
    <div className="space-y-2">
      <div className="h-5 flex items-center justify-between text-[12px] font-mono-num">
        <div className="flex items-center gap-3 text-[var(--text-muted)]">
          <span className="inline-flex items-center gap-1.5">
            <span className="w-2 h-2 rounded-sm bg-emerald-500" /> 放行
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="w-2 h-2 rounded-sm bg-rose-500" /> 拦截
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="w-2 h-2 rounded-sm bg-amber-500" /> 异常
          </span>
        </div>
        {hovered ? (
          <div className="flex items-center gap-2.5 text-[var(--text-main)]">
            <span className="text-[var(--text-muted)]">{hovered.label}</span>
            <span className="text-emerald-400">{hovered.allow} allow</span>
            {hovered.deny > 0 && <span className="text-rose-400">{hovered.deny} deny</span>}
            {hovered.error > 0 && <span className="text-amber-400">{hovered.error} err</span>}
          </div>
        ) : (
          <span className="text-[var(--text-muted)]">峰值 {maxVal} 次</span>
        )}
      </div>

      <div
        className="w-full flex items-end gap-[3px] pt-2"
        style={{ height }}
        onMouseLeave={() => setHoverIdx(null)}
      >
        {buckets.map((b, i) => {
          const totalPct = b.total > 0 ? Math.max(6, (b.total / maxVal) * 100) : 0;
          const allowH = b.total > 0 ? (b.allow / b.total) * totalPct : 0;
          const denyH = b.total > 0 ? (b.deny / b.total) * totalPct : 0;
          const errH = b.total > 0 ? (b.error / b.total) * totalPct : 0;
          const isHover = hoverIdx === i;

          return (
            <div
              key={`${b.label}-${i}`}
              onMouseEnter={() => setHoverIdx(i)}
              className="flex-1 h-full flex flex-col justify-end items-center group cursor-pointer"
            >
              <div
                className={`w-full max-w-[18px] h-full flex flex-col justify-end rounded-t-md overflow-hidden transition-opacity ${
                  hoverIdx !== null && !isHover ? 'opacity-45' : 'opacity-100'
                }`}
              >
                {b.total === 0 ? (
                  <div className="w-full h-[3px] rounded-full bg-[var(--border-subtle)]" />
                ) : (
                  <>
                    {errH > 0 && <div style={{ height: `${errH}%` }} className="w-full bg-amber-500/90" />}
                    {denyH > 0 && <div style={{ height: `${denyH}%` }} className="w-full bg-rose-500/90" />}
                    {allowH > 0 && <div style={{ height: `${allowH}%` }} className="w-full bg-emerald-500/85" />}
                  </>
                )}
              </div>
            </div>
          );
        })}
      </div>

      {buckets.length > 0 && (
        <div className="flex items-center justify-between text-[11px] font-mono-num text-[var(--text-muted)] pt-0.5">
          <span>{buckets[0]?.label}</span>
          <span>{buckets[Math.floor(buckets.length / 2)]?.label}</span>
          <span>{buckets[buckets.length - 1]?.label}</span>
        </div>
      )}
    </div>
  );
}

// --- Magpie-Inspired Interactive Tool Context Footprint Treemap ---

export interface TreemapItem {
  id: string;
  label: string;
  category: 'code' | 'data' | 'server' | 'env' | 'other';
  calls: number;
  tokens: number;
  bytes: number;
  avgLatencyMs: number;
}

const TREEMAP_STYLES: Record<string, { border: string; bg: string; accent: string }> = {
  code: { border: 'border-indigo-500/35 hover:border-indigo-400/70', bg: 'bg-indigo-500/12', accent: 'text-indigo-400' },
  data: { border: 'border-sky-500/35 hover:border-sky-400/70', bg: 'bg-sky-500/12', accent: 'text-sky-400' },
  server: { border: 'border-emerald-500/35 hover:border-emerald-400/70', bg: 'bg-emerald-500/12', accent: 'text-emerald-400' },
  env: { border: 'border-amber-500/35 hover:border-amber-400/70', bg: 'bg-amber-500/12', accent: 'text-amber-400' },
  other: { border: 'border-[var(--border-subtle)] hover:border-[var(--border-bright)]', bg: 'bg-[var(--bg-elevated)]/70', accent: 'text-[var(--text-sub)]' },
};

function fmtTokShort(n: number): string {
  if (n >= 1000000) return `${(n / 1000000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}K`;
  return `${n}`;
}

export function PayloadTreemap({
  items,
  onSelect,
}: {
  items: TreemapItem[];
  onSelect?: (item: TreemapItem) => void;
}) {
  const [hovered, setHovered] = useState<TreemapItem | null>(null);
  const totalWeight = items.reduce((acc, it) => acc + Math.max(1, it.tokens || it.calls * 50), 0);

  if (items.length === 0) {
    return (
      <div
        className="h-[156px] rounded-xl border border-dashed border-[var(--border-subtle)] flex items-center justify-center text-[13px] font-mono-num text-[var(--text-muted)]"
        style={{
          backgroundImage: 'repeating-linear-gradient(-45deg, transparent, transparent 10px, rgba(148,163,184,0.05) 10px, rgba(148,163,184,0.05) 20px)',
        }}
      >
        尚无工具响应载荷样本 · Agent 发起调用后自动绘制上下文分布
      </div>
    );
  }

  const primary = items[0];
  const rest = items.slice(1, 9);
  const primaryWeight = Math.max(1, primary.tokens || primary.calls * 50);
  const primaryFlex = Math.min(58, Math.max(28, Math.round((primaryWeight / totalWeight) * 100)));
  const pStyle = TREEMAP_STYLES[primary.category] ?? TREEMAP_STYLES.other;

  return (
    <div className="space-y-2">
      <div className="flex flex-col md:flex-row gap-2 min-h-[168px]">
        {/* Dominant Largest Tool Block */}
        <button
          type="button"
          onMouseEnter={() => setHovered(primary)}
          onMouseLeave={() => setHovered(null)}
          onClick={() => onSelect?.(primary)}
          style={{ flex: `0 0 ${primaryFlex}%` }}
          className={`p-3.5 rounded-xl border text-left flex flex-col justify-between transition cursor-pointer ${pStyle.border} ${pStyle.bg}`}
        >
          <div>
            <div className="flex items-center justify-between gap-2 font-mono-num">
              <span className={`text-[13.5px] font-semibold truncate ${pStyle.accent}`}>{primary.label}</span>
              <span className="text-[11.5px] text-[var(--text-muted)]">×{primary.calls}</span>
            </div>
            <div className="mt-1 text-[20px] font-semibold font-mono-num text-[var(--text-main)]">
              {fmtTokShort(primary.tokens)} <span className="text-[12px] font-normal text-[var(--text-muted)]">tokens</span>
            </div>
          </div>
          <div className="text-[11.5px] font-mono-num text-[var(--text-muted)] flex items-center justify-between">
            <span>均值 {primary.avgLatencyMs}ms</span>
            <span>{Math.round((primaryWeight / totalWeight) * 100)}%</span>
          </div>
        </button>

        {/* Secondary Proportional Grid + Hatched Headroom Tile */}
        <div className="flex-1 grid grid-cols-2 sm:grid-cols-3 gap-2">
          {rest.map((it) => {
            const st = TREEMAP_STYLES[it.category] ?? TREEMAP_STYLES.other;
            const w = Math.max(1, it.tokens || it.calls * 50);
            const pct = Math.max(1, Math.round((w / totalWeight) * 100));
            return (
              <button
                key={it.id}
                type="button"
                onMouseEnter={() => setHovered(it)}
                onMouseLeave={() => setHovered(null)}
                onClick={() => onSelect?.(it)}
                className={`p-3 rounded-xl border text-left flex flex-col justify-between transition cursor-pointer min-h-[78px] ${st.border} ${st.bg}`}
              >
                <div className="flex items-center justify-between gap-1 font-mono-num">
                  <span className={`text-[12.5px] font-semibold truncate ${st.accent}`}>{it.label}</span>
                  <span className="text-[11px] text-[var(--text-muted)] shrink-0">×{it.calls}</span>
                </div>
                <div className="flex items-baseline justify-between gap-1 font-mono-num mt-2">
                  <span className="text-[13.5px] font-semibold text-[var(--text-main)]">{fmtTokShort(it.tokens)}</span>
                  <span className="text-[11px] text-[var(--text-muted)]">{pct}%</span>
                </div>
              </button>
            );
          })}
          {rest.length < 3 && (
            <div
              className="p-3 rounded-xl border border-[var(--border-subtle)] flex flex-col justify-between min-h-[78px]"
              style={{
                backgroundImage:
                  'repeating-linear-gradient(-45deg, transparent, transparent 8px, rgba(148,163,184,0.06) 8px, rgba(148,163,184,0.06) 16px)',
              }}
            >
              <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">剩余上下文余裕</span>
              <span className="text-[11.5px] font-mono-num text-emerald-400">低负载健康</span>
            </div>
          )}
        </div>
      </div>

      {/* Hover Status Footer */}
      <div className="h-5 flex items-center justify-between text-[12px] font-mono-num text-[var(--text-muted)]">
        <div className="flex items-center gap-3.5 flex-wrap">
          <span className="inline-flex items-center gap-1.5"><span className="w-2 h-2 rounded-full bg-indigo-400" /> 代码</span>
          <span className="inline-flex items-center gap-1.5"><span className="w-2 h-2 rounded-full bg-sky-400" /> 数据</span>
          <span className="inline-flex items-center gap-1.5"><span className="w-2 h-2 rounded-full bg-emerald-400" /> 服务器</span>
          <span className="inline-flex items-center gap-1.5"><span className="w-2 h-2 rounded-full bg-amber-400" /> 密钥</span>
        </div>
        {hovered && (
          <span className="text-[var(--text-main)]">
            {hovered.label} · {hovered.calls} 次 · ≈{fmtTokShort(hovered.tokens)} tokens · {(hovered.bytes / 1024).toFixed(1)} KB
          </span>
        )}
      </div>
    </div>
  );
}

// --- Unified Compact Pagination Bar (Works for both Server-Side and Client-Side Tables) ---

export function PaginationBar({
  page,
  pageSize,
  total,
  maxWindow,
  pageSizeOptions = [20, 50, 100],
  loading = false,
  onPageChange,
  onPageSizeChange,
}: {
  page: number; // 1-based
  pageSize: number;
  total: number;
  maxWindow?: number; // e.g. 10000 for Elasticsearch deep-pagination cap
  pageSizeOptions?: number[];
  loading?: boolean;
  onPageChange: (nextPage: number) => void;
  onPageSizeChange?: (nextSize: number) => void;
}) {
  const effectiveTotal = maxWindow ? Math.min(total, maxWindow) : total;
  const totalPages = Math.max(1, Math.ceil(effectiveTotal / Math.max(1, pageSize)));
  const current = Math.max(1, Math.min(page, totalPages));
  const startItem = total === 0 ? 0 : (current - 1) * pageSize + 1;
  const endItem = Math.min(total, current * pageSize);

  return (
    <div className="px-3 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/55 flex items-center justify-between gap-3 flex-wrap text-[12px] font-mono-num shrink-0">
      <div className="flex items-center gap-2.5 text-[var(--text-muted)]">
        <span>
          显示 <strong className="text-[var(--text-main)]">{startItem}–{endItem}</strong> / 共 <strong className="text-[var(--text-main)]">{total.toLocaleString()}</strong> 条
        </span>
        {maxWindow && total > maxWindow && (
          <span className="text-[11px] text-amber-400">（安全窗口上限 {maxWindow.toLocaleString()} 条）</span>
        )}
      </div>

      <div className="flex items-center gap-2.5 flex-wrap">
        {onPageSizeChange && (
          <div className="flex items-center gap-1">
            <span className="text-[var(--text-muted)] mr-0.5">每页</span>
            {pageSizeOptions.map((sz) => (
              <button
                key={sz}
                type="button"
                disabled={loading}
                onClick={() => onPageSizeChange(sz)}
                className={`px-2 py-0.5 rounded-lg border transition cursor-pointer disabled:opacity-50 ${
                  pageSize === sz
                    ? 'border-[var(--accent-cyan)] bg-sky-500/12 text-[var(--accent-cyan)] font-semibold'
                    : 'border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-main)]'
                }`}
              >
                {sz}
              </button>
            ))}
          </div>
        )}

        <div className="flex items-center gap-1">
          <button
            type="button"
            disabled={loading || current <= 1}
            onClick={() => onPageChange(1)}
            className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] disabled:opacity-35 cursor-pointer"
            title="首页"
          >
            首页
          </button>
          <button
            type="button"
            disabled={loading || current <= 1}
            onClick={() => onPageChange(current - 1)}
            className="p-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] disabled:opacity-35 cursor-pointer"
            title="上一页"
          >
            <ChevronLeft className="w-3.5 h-3.5" />
          </button>
          <span className="px-2 text-[var(--text-main)]">
            {current} / {totalPages}
          </span>
          <button
            type="button"
            disabled={loading || current >= totalPages}
            onClick={() => onPageChange(current + 1)}
            className="p-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] disabled:opacity-35 cursor-pointer"
            title="下一页"
          >
            <ChevronRight className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            disabled={loading || current >= totalPages}
            onClick={() => onPageChange(totalPages)}
            className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] disabled:opacity-35 cursor-pointer"
            title="末页"
          >
            末页
          </button>
        </div>
      </div>
    </div>
  );
}

// --- Clean Modal Form Primitives (Progressive Disclosure & Generous Whitespace) ---

export function FormSection({
  title,
  hint,
  action,
  children,
  className = '',
}: {
  title?: string;
  hint?: string;
  action?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <div className={cn('rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40 p-4 space-y-3.5', className)}>
      {(title || action) && (
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2 min-w-0">
            {title && <span className="text-[12.5px] font-semibold text-[var(--text-main)] tracking-tight">{title}</span>}
            {hint && <span className="text-[11.5px] text-[var(--text-muted)] truncate">{hint}</span>}
          </div>
          {action && <div className="shrink-0">{action}</div>}
        </div>
      )}
      {children}
    </div>
  );
}

export function FormField({
  label,
  hint,
  required,
  children,
  className = '',
}: {
  label: string;
  hint?: string;
  required?: boolean;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <div className={cn('min-w-0', className)}>
      <div className="flex items-baseline justify-between gap-2 mb-1.5">
        <label className="text-[12.5px] font-medium text-[var(--text-sub)] truncate">
          {label}
          {required && <span className="text-rose-400 ml-0.5">*</span>}
        </label>
        {hint && <span className="text-[11px] text-[var(--text-muted)] truncate shrink-0">{hint}</span>}
      </div>
      {children}
    </div>
  );
}

export function CollapsibleSection({
  title,
  summary,
  hasValue,
  defaultOpen = false,
  children,
}: {
  title: string;
  summary?: string;
  hasValue?: boolean;
  defaultOpen?: boolean;
  children: React.ReactNode;
}) {
  const [open, setOpen] = useState(defaultOpen);
  return (
    <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/30 overflow-hidden">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="w-full px-4 py-3 flex items-center justify-between gap-3 text-left hover:bg-[var(--bg-elevated)]/55 transition cursor-pointer"
      >
        <div className="flex items-center gap-2 min-w-0">
          <ChevronRight className={cn('w-3.5 h-3.5 text-[var(--text-muted)] transition-transform duration-150 shrink-0', open && 'rotate-90 text-[var(--text-main)]')} />
          <span className="text-[12.5px] font-semibold text-[var(--text-sub)]">{title}</span>
          {hasValue && <span className="w-1.5 h-1.5 rounded-full bg-emerald-500 shrink-0" />}
        </div>
        {summary && (
          <span className="text-[11.5px] text-[var(--text-muted)] truncate max-w-[260px] font-mono-num">
            {summary}
          </span>
        )}
      </button>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.16 }}
            className="overflow-hidden"
          >
            <div className="px-4 pb-4 pt-1 border-t border-[var(--border-subtle)]/70 space-y-3.5">
              {children}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

export function ChoicePills<T extends string>({
  value,
  onChange,
  options,
  className = '',
}: {
  value: T;
  onChange: (val: T) => void;
  options: { value: T; label: string; badge?: string }[];
  className?: string;
}) {
  return (
    <div className={cn('grid gap-2', className)} style={{ gridTemplateColumns: `repeat(${options.length}, minmax(0, 1fr))` }}>
      {options.map((opt) => {
        const active = opt.value === value;
        return (
          <button
            key={opt.value}
            type="button"
            onClick={() => onChange(opt.value)}
            className={cn(
              'px-3 py-2 rounded-xl border text-[13px] font-medium flex items-center justify-center gap-1.5 transition cursor-pointer',
              active
                ? 'border-[var(--accent-cyan)] bg-sky-500/12 text-[var(--text-main)] shadow-[0_0_0_1px_rgba(14,165,233,0.18)]'
                : 'border-[var(--border-subtle)] bg-[var(--input-bg)] text-[var(--text-sub)] hover:border-[var(--border-bright)] hover:text-[var(--text-main)]',
            )}
          >
            <span className="truncate">{opt.label}</span>
            {opt.badge && (
              <span className={cn(
                'text-[10px] font-mono-num uppercase px-1.5 py-0.5 rounded',
                active ? 'bg-sky-500/20 text-[var(--accent-cyan)]' : 'bg-[var(--pill-bg)] text-[var(--text-muted)]',
              )}>
                {opt.badge}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}

export function PayloadPreviewBlock({
  title,
  content,
  maxHeight = 'max-h-52',
}: {
  title: string;
  content?: string;
  maxHeight?: string;
}) {
  const [copied, setCopied] = useState(false);
  if (!content) return null;

  let formatted = content;
  try {
    const trimmed = content.trim();
    if ((trimmed.startsWith('{') && trimmed.endsWith('}')) || (trimmed.startsWith('[') && trimmed.endsWith(']'))) {
      formatted = JSON.stringify(JSON.parse(trimmed), null, 2);
    }
  } catch {
    // keep raw truncated preview as-is
  }

  return (
    <div className="rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] overflow-hidden">
      <div className="px-3.5 py-2 border-b border-[var(--border-subtle)]/70 flex items-center justify-between gap-2">
        <span className="text-[11.5px] font-medium text-[var(--text-muted)]">{title}</span>
        <button
          type="button"
          onClick={() => {
            navigator.clipboard?.writeText(formatted);
            setCopied(true);
            setTimeout(() => setCopied(false), 1400);
          }}
          className="inline-flex items-center gap-1 text-[11px] text-[var(--text-muted)] hover:text-[var(--text-main)] transition cursor-pointer"
        >
          {copied ? <Check className="w-3 h-3 text-emerald-400" /> : <Copy className="w-3 h-3" />}
          {copied ? '已复制' : '复制'}
        </button>
      </div>
      <pre className={cn('p-3 text-[11.5px] font-code text-[var(--text-main)] overflow-auto whitespace-pre-wrap break-all leading-relaxed', maxHeight)}>
        {formatted}
      </pre>
    </div>
  );
}
