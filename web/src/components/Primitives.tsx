import React, { createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import * as TooltipPrimitive from '@radix-ui/react-tooltip';
import { Toaster, toast as sonnerToast } from 'sonner';
import { Check, ChevronDown, ChevronLeft, ChevronRight, RefreshCw, Search, Trash2, X } from 'lucide-react';
import { cn } from '../lib/utils';
import { AnimatedNumber, MorphCopyIcon } from './MotionCraft';

export const SPRING_SNAPPY = { type: 'spring' as const, stiffness: 520, damping: 38, mass: 0.72 };
export const SPRING_GENTLE = { type: 'spring' as const, stiffness: 360, damping: 34, mass: 0.9 };
export const EASE_OUT_EXPO: [number, number, number, number] = [0.16, 1, 0.3, 1];

export interface FloatingPos {
  left: number;
  width?: number;
  minWidth?: number;
  top?: number;
  bottom?: number;
  maxHeight: number;
  placement: 'top' | 'bottom';
}

export function useFloatingPosition(
  open: boolean,
  anchorRef: React.RefObject<HTMLElement | null>,
  opts: {
    align?: 'left' | 'right';
    matchWidth?: boolean;
    minWidth?: number;
    preferredMaxHeight?: number;
    gap?: number;
  } = {},
): FloatingPos | null {
  const { align = 'left', matchWidth = true, minWidth = 180, preferredMaxHeight = 280, gap = 6 } = opts;
  const [pos, setPos] = useState<FloatingPos | null>(null);

  const compute = useCallback(() => {
    const el = anchorRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const margin = 10;

    const spaceBelow = vh - rect.bottom - margin - gap;
    const spaceAbove = rect.top - margin - gap;
    const flipUp = spaceBelow < Math.min(preferredMaxHeight, 220) && spaceAbove > spaceBelow;
    const placement: 'top' | 'bottom' = flipUp ? 'top' : 'bottom';
    const availH = flipUp ? spaceAbove : spaceBelow;
    const maxHeight = Math.max(132, Math.min(preferredMaxHeight, Math.floor(availH)));

    const desiredW = matchWidth ? Math.max(rect.width, minWidth) : minWidth;
    const clampedW = Math.min(desiredW, vw - margin * 2);
    let left = align === 'right' ? rect.right - clampedW : rect.left;
    left = Math.max(margin, Math.min(left, vw - margin - clampedW));

    setPos({
      left,
      width: matchWidth ? clampedW : undefined,
      minWidth: matchWidth ? undefined : clampedW,
      top: flipUp ? undefined : rect.bottom + gap,
      bottom: flipUp ? vh - rect.top + gap : undefined,
      maxHeight,
      placement,
    });
  }, [anchorRef, align, matchWidth, minWidth, preferredMaxHeight, gap]);

  useLayoutEffect(() => {
    if (!open) {
      setPos(null);
      return;
    }
    compute();
    const onReflow = () => compute();
    window.addEventListener('resize', onReflow);
    window.addEventListener('scroll', onReflow, true);
    return () => {
      window.removeEventListener('resize', onReflow);
      window.removeEventListener('scroll', onReflow, true);
    };
  }, [open, compute]);

  return pos;
}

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
        'cta-primary inline-flex items-center justify-center gap-1.5 px-3.5 py-1.5 rounded-lg text-[13.5px] cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed',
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
        'inline-flex items-center justify-center gap-1.5 px-3 py-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-subtle)] text-[13.5px] font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] shadow-[0_1px_1px_rgba(0,0,0,0.03)] transition-colors cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed',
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
      type="button"
      whileTap={{ scale: 0.96 }}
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
          ? 'h-[30px] px-2.5 inline-flex items-center bg-rose-500/15 border border-rose-500/40 text-rose-500 text-[12px] font-mono-num'
          : `p-1.5 text-[var(--text-muted)] hover:text-rose-500 hover:bg-rose-500/10 ${className}`
      }`}
      title={armed ? '再次点击确认' : '删除'}
    >
      {armed ? label : iconOnly ? <Trash2 className="w-3.5 h-3.5" /> : label}
    </motion.button>
  );
}


// --- Asymmetric Hold-to-Confirm Button (Emil Kowalski GPU clip-path pattern) ---

export function HoldConfirmButton({
  onConfirm,
  label,
  holdLabel,
  holdMs = 1100,
  tone = 'amber',
  icon,
  title,
  disabled = false,
  className = '',
}: {
  onConfirm: () => void | Promise<void>;
  label: React.ReactNode;
  holdLabel?: React.ReactNode;
  holdMs?: number;
  tone?: 'amber' | 'rose';
  icon?: React.ReactNode;
  title?: string;
  disabled?: boolean;
  className?: string;
}) {
  const [holding, setHolding] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const confirmRef = useRef(onConfirm);
  confirmRef.current = onConfirm;

  const cancelHold = useCallback(() => {
    if (timerRef.current) {
      clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    setHolding(false);
  }, []);

  const startHold = useCallback(
    (e: React.SyntheticEvent) => {
      if (disabled) return;
      e.stopPropagation();
      cancelHold();
      setHolding(true);
      timerRef.current = setTimeout(() => {
        timerRef.current = null;
        setHolding(false);
        confirmRef.current();
      }, holdMs);
    },
    [disabled, holdMs, cancelHold],
  );

  useEffect(() => cancelHold, [cancelHold]);

  const toneCls =
    tone === 'rose'
      ? 'border-rose-500/30 bg-rose-500/10 text-rose-500 hover:border-rose-500/50'
      : 'border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] text-[var(--text-sub)] hover:border-amber-500/50 hover:text-amber-500';
  const fillBg =
    tone === 'rose' ? 'rgba(244, 63, 94, 0.26)' : 'rgba(245, 158, 11, 0.24)';

  return (
    <button
      type="button"
      disabled={disabled}
      title={title}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        startHold(e);
      }}
      onPointerUp={cancelHold}
      onPointerLeave={cancelHold}
      onPointerCancel={cancelHold}
      onKeyDown={(e) => {
        if ((e.key === 'Enter' || e.key === ' ') && !e.repeat) {
          e.preventDefault();
          startHold(e);
        }
      }}
      onKeyUp={cancelHold}
      onBlur={cancelHold}
      style={{ ['--hold-ms' as string]: `${holdMs}ms` }}
      className={cn(
        'hold-confirm-btn inline-flex items-center justify-center gap-1.5 h-[30px] px-2.5 rounded-lg border text-[12.5px] font-medium cursor-pointer shrink-0 disabled:opacity-45 disabled:cursor-not-allowed',
        toneCls,
        holding && 'is-holding',
        className,
      )}
    >
      <span className="hold-confirm-fill" style={{ background: fillBg }} />
      <span className="relative z-10 inline-flex items-center gap-1">
        {icon}
        <span>{holding && holdLabel ? holdLabel : label}</span>
      </span>
    </button>
  );
}

// --- Portal Viewport-Aware Spring AetherSelect Dropdown ---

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
  leadingIcon,
  footerAction,
  size = 'md',
  align = 'left',
  menuMinWidth,
  ariaLabel,
  className = '',
}: {
  value: string;
  options: SelectOption[];
  onChange: (val: string) => void;
  placeholder?: string;
  leadingDot?: boolean;
  leadingIcon?: React.ReactNode;
  footerAction?: { label: string; onClick: () => void };
  size?: 'sm' | 'md';
  align?: 'left' | 'right';
  menuMinWidth?: number;
  ariaLabel?: string;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [focusIdx, setFocusIdx] = useState(-1);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const selected = options.find((o) => o.value === value);
  const pos = useFloatingPosition(open, triggerRef, {
    align,
    matchWidth: !menuMinWidth,
    minWidth: menuMinWidth ?? (size === 'sm' ? 164 : 200),
    preferredMaxHeight: 280,
  });

  useEffect(() => {
    if (!open) return;
    setFocusIdx(options.findIndex((o) => o.value === value));
    const onOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        setOpen(false);
        triggerRef.current?.focus();
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setFocusIdx((i) => Math.min(options.length - 1, i + 1));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setFocusIdx((i) => Math.max(0, i - 1));
      } else if (e.key === 'Enter' && focusIdx >= 0 && options[focusIdx]) {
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

  const isSm = size === 'sm';

  return (
    <div className={cn('relative', isSm ? 'inline-block' : 'w-full', className)}>
      <motion.button
        ref={triggerRef}
        type="button"
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        whileTap={{ scale: 0.985 }}
        onClick={() => setOpen((o) => !o)}
        className={cn(
          'w-full border text-left flex items-center justify-between transition-[border-color,background-color,box-shadow] duration-150 cursor-pointer',
          isSm ? 'h-[30px] rounded-lg px-2.5 py-0 gap-2 text-[12.5px]' : 'h-[36px] rounded-[8px] px-3 py-0 gap-2 text-[13px]',
          open
            ? 'border-[var(--accent-primary)] ring-2 ring-[var(--accent-soft)] bg-[var(--bg-surface-solid)]'
            : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] shadow-[0_1px_1.5px_rgba(15,23,42,0.03)]',
        )}
      >
        <span className="flex items-center gap-2 min-w-0">
          {leadingIcon && <span className="shrink-0 flex items-center">{leadingIcon}</span>}
          {leadingDot && <span className="w-2 h-2 rounded-full bg-emerald-500 shrink-0" />}
          <span
            className={cn(
              'truncate',
              selected ? 'text-[var(--text-main)] font-normal' : 'text-[var(--text-muted)]',
            )}
          >
            {selected ? selected.label : placeholder}
          </span>
        </span>
        <span className="flex items-center gap-1.5 shrink-0">
          {selected?.badge && (
            <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-[var(--pill-bg)] text-[var(--text-sub)]">
              {selected.badge}
            </span>
          )}
          <ChevronDown
            className={cn(
              'text-[var(--text-muted)] transition-transform duration-200',
              isSm ? 'w-3.5 h-3.5' : 'w-4 h-4',
              open && 'rotate-180 text-[var(--text-main)]',
            )}
          />
        </span>
      </motion.button>

      {typeof document !== 'undefined' &&
        createPortal(
          <AnimatePresence>
            {open && pos && (
              <motion.div
                ref={menuRef}
                role="listbox"
                initial={{ opacity: 0, y: pos.placement === 'top' ? 6 : -6, scale: 0.98 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: pos.placement === 'top' ? 4 : -4, scale: 0.98 }}
                transition={{ duration: 0.15, ease: EASE_OUT_EXPO }}
                style={{
                  position: 'fixed',
                  left: pos.left,
                  width: pos.width,
                  minWidth: pos.minWidth,
                  top: pos.top,
                  bottom: pos.bottom,
                  maxHeight: pos.maxHeight,
                  transformOrigin: pos.placement === 'top' ? 'bottom center' : 'top center',
                  boxShadow: 'var(--popover-shadow)',
                }}
                className="z-[80] rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] p-1.5 overflow-y-auto"
              >
                {options.map((opt, idx) => {
                  const active = opt.value === value;
                  const focused = idx === focusIdx;
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      role="option"
                      aria-selected={active}
                      onMouseEnter={() => setFocusIdx(idx)}
                      onClick={() => {
                        onChange(opt.value);
                        setOpen(false);
                      }}
                      className={cn(
                        'w-full text-left px-2.5 py-1.5 rounded-lg flex items-center justify-between gap-2 transition-colors duration-100 cursor-pointer',
                        active || focused ? 'bg-[var(--bg-elevated)]/85 text-[var(--text-main)]' : 'text-[var(--text-sub)]',
                      )}
                    >
                      <div className="min-w-0">
                        <div className={cn('font-medium truncate flex items-center gap-2', isSm ? 'text-[13px]' : 'text-[13.5px]')}>
                          <span className="truncate">{opt.label}</span>
                          {opt.badge && (
                            <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)]">
                              {opt.badge}
                            </span>
                          )}
                        </div>
                        {opt.description && <div className="text-[11.5px] font-code text-[var(--text-muted)] truncate mt-0.5">{opt.description}</div>}
                      </div>
                      {active && <Check className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />}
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
                      className="w-full text-left px-2.5 py-1.5 rounded-lg text-[13px] font-medium text-[var(--accent-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                    >
                      {footerAction.label}
                    </button>
                  </div>
                )}
              </motion.div>
            )}
          </AnimatePresence>,
          document.body,
        )}
    </div>
  );
}

// --- Spring AetherSwitch ---

export function AetherSwitch({
  checked,
  onChange,
  size = 'md',
  disabled = false,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  size?: 'sm' | 'md';
  disabled?: boolean;
}) {
  const isSm = size === 'sm';
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => !disabled && onChange(!checked)}
      className={cn(
        'relative inline-flex shrink-0 items-center rounded-full p-0.5 border transition-colors duration-150',
        disabled ? 'opacity-50 cursor-not-allowed' : 'cursor-pointer',
        isSm ? 'h-5 w-9' : 'h-6 w-11',
        checked ? 'bg-[var(--accent-primary)] border-transparent justify-end' : 'bg-[var(--bg-elevated)] border-[var(--border-bright)] justify-start',
      )}
    >
      <motion.span
        layout
        whileTap={{ scale: 0.9 }}
        transition={SPRING_SNAPPY}
        className={cn('block rounded-full shadow-sm', isSm ? 'h-3.5 w-3.5' : 'h-4.5 w-4.5', checked ? 'bg-white' : 'bg-[var(--text-sub)]')}
      />
    </button>
  );
}

// --- GlassCard (with optional zero-rerender CSS cursor spotlight) ---

export function GlassCard({
  children,
  className = '',
  style,
  onClick,
  spotlight = false,
}: {
  children: React.ReactNode;
  className?: string;
  style?: React.CSSProperties;
  onClick?: () => void;
  spotlight?: boolean;
}) {
  const handleMouseMove = spotlight
    ? (e: React.MouseEvent<HTMLDivElement>) => {
        const rect = e.currentTarget.getBoundingClientRect();
        e.currentTarget.style.setProperty('--mx', `${e.clientX - rect.left}px`);
        e.currentTarget.style.setProperty('--my', `${e.clientY - rect.top}px`);
      }
    : undefined;

  return (
    <div
      onClick={onClick}
      onMouseMove={handleMouseMove}
      style={style}
      className={cn('glass-card rounded-2xl', spotlight && 'spotlight-card', className)}
    >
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
    <GlassCard spotlight className="p-5 flex items-center gap-5 hover:border-[var(--border-bright)] transition-colors">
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
          style={{ filter: `drop-shadow(0 0 5px color-mix(in srgb, ${color} 46%, transparent))` }}
        />
      </svg>
      <div className="min-w-0">
        <div className="text-[12.5px] text-[var(--text-muted)]">{label}</div>
        <div className="text-[26px] font-semibold font-mono-num leading-tight mt-0.5">
          <AnimatedNumber value={clamped} format={(n) => `${n.toFixed(1)}%`} />
        </div>
        <div className="text-[12.5px] font-mono-num text-[var(--text-sub)] truncate">{sub}</div>
      </div>
    </GlassCard>
  );
}

// --- EvilCharts-style Interactive Dual-Spline SparkAreaChart ---

export function SparkAreaChart({
  values,
  secondary,
  color = '#38bdf8',
  secondaryColor = '#a1a1aa',
  maxVal = 100,
  idSuffix = 'spark',
  primaryLabel = 'CPU',
  secondaryLabel = 'MEM',
}: {
  values: number[];
  secondary?: number[];
  color?: string;
  secondaryColor?: string;
  maxVal?: number;
  idSuffix?: string;
  primaryLabel?: string;
  secondaryLabel?: string;
}) {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  const pts = values.length > 1 ? values : [0, values[0] ?? 0];
  const secPts = secondary && secondary.length > 1 ? secondary : undefined;
  const peak = Math.max(maxVal, ...pts, ...(secPts ?? [0]), 1);
  const w = 720;
  const h = 132;

  const toCoords = (arr: number[]) =>
    arr.map((v, i) => ({
      x: (i / Math.max(arr.length - 1, 1)) * w,
      y: h - 10 - (Math.max(0, v) / peak) * (h - 24),
      v: Math.max(0, v),
    }));

  const toSmoothPath = (coords: { x: number; y: number }[]) => {
    if (coords.length === 0) return '';
    if (coords.length === 1) return `M ${coords[0].x.toFixed(1)} ${coords[0].y.toFixed(1)}`;
    let d = `M ${coords[0].x.toFixed(1)} ${coords[0].y.toFixed(1)}`;
    for (let i = 0; i < coords.length - 1; i++) {
      const p0 = coords[i];
      const p1 = coords[i + 1];
      const cx = (p0.x + p1.x) / 2;
      d += ` C ${cx.toFixed(1)} ${p0.y.toFixed(1)}, ${cx.toFixed(1)} ${p1.y.toFixed(1)}, ${p1.x.toFixed(1)} ${p1.y.toFixed(1)}`;
    }
    return d;
  };

  const mainCoords = toCoords(pts);
  const secCoords = secPts ? toCoords(secPts) : null;
  const mainLine = toSmoothPath(mainCoords);
  const areaPath = `${mainLine} L ${w} ${h} L 0 ${h} Z`;
  const secLine = secCoords ? toSmoothPath(secCoords) : '';
  const hoveredMain = hoverIdx !== null ? mainCoords[hoverIdx] : null;
  const hoveredSec = hoverIdx !== null && secCoords ? secCoords[Math.min(hoverIdx, secCoords.length - 1)] : null;
  const hoveredLeftPct = hoveredMain ? (hoveredMain.x / w) * 100 : 0;
  const alignTransform =
    hoveredLeftPct < 18 ? 'translateX(0%)' : hoveredLeftPct > 82 ? 'translateX(-100%)' : 'translateX(-50%)';

  return (
    <div className="relative w-full h-[132px]" onMouseLeave={() => setHoverIdx(null)}>
      <AnimatePresence>
        {hoveredMain && (
          <motion.div
            key="spark-tip"
            initial={{ opacity: 0, y: 3, scale: 0.96 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: 2, scale: 0.97 }}
            transition={{ duration: 0.13, ease: EASE_OUT_EXPO }}
            style={{
              left: `${Math.min(98, Math.max(2, hoveredLeftPct))}%`,
              transform: alignTransform,
            }}
            className="pointer-events-none absolute top-0 z-20 inline-flex items-center gap-2.5 px-2.5 py-1 rounded-lg border border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/95 backdrop-blur-md shadow-md font-mono-num text-[11px] whitespace-nowrap transition-[left] duration-100"
          >
            <span className="inline-flex items-center gap-1 font-medium" style={{ color }}>
              <span>●</span> {primaryLabel} {hoveredMain.v.toFixed(1)}%
            </span>
            {hoveredSec && (
              <span className="inline-flex items-center gap-1 font-medium" style={{ color: secondaryColor }}>
                <span>●</span> {secondaryLabel} {hoveredSec.v.toFixed(1)}%
              </span>
            )}
          </motion.div>
        )}
      </AnimatePresence>

      <svg viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" className="w-full h-full overflow-hidden">
        <defs>
          <linearGradient id={`grad-${idSuffix}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={color} stopOpacity="0.24" />
            <stop offset="100%" stopColor={color} stopOpacity="0" />
          </linearGradient>
          <pattern
            id={`hatch-${idSuffix}`}
            width="7"
            height="7"
            patternUnits="userSpaceOnUse"
            patternTransform="rotate(42)"
          >
            <line x1="0" y1="0" x2="0" y2="7" stroke={color} strokeWidth="1" strokeOpacity="0.14" />
          </pattern>
        </defs>
        <line x1="0" y1={h * 0.3} x2={w} y2={h * 0.3} stroke="var(--border-subtle)" strokeDasharray="4 4" vectorEffect="non-scaling-stroke" />
        <line x1="0" y1={h * 0.65} x2={w} y2={h * 0.65} stroke="var(--border-subtle)" strokeDasharray="4 4" vectorEffect="non-scaling-stroke" />
        {secLine && (
          <path
            d={secLine}
            fill="none"
            stroke={secondaryColor}
            strokeWidth="1.9"
            strokeLinecap="round"
            vectorEffect="non-scaling-stroke"
            style={{ filter: `drop-shadow(0 0 4px color-mix(in srgb, ${secondaryColor} 40%, transparent))` }}
          />
        )}
        <path d={areaPath} fill={`url(#grad-${idSuffix})`} />
        <path d={areaPath} fill={`url(#hatch-${idSuffix})`} />
        <path
          d={mainLine}
          fill="none"
          stroke={color}
          strokeWidth="2.1"
          strokeLinecap="round"
          vectorEffect="non-scaling-stroke"
          style={{ filter: `drop-shadow(0 0 5px color-mix(in srgb, ${color} 48%, transparent))` }}
        />
        {hoveredMain && (
          <line
            x1={hoveredMain.x}
            y1={8}
            x2={hoveredMain.x}
            y2={h - 6}
            stroke="var(--border-bright)"
            strokeWidth="1"
            strokeDasharray="2 3"
            vectorEffect="non-scaling-stroke"
          />
        )}
        {mainCoords.map((p, idx) => (
          <rect
            key={idx}
            x={p.x - w / Math.max(mainCoords.length * 2, 1)}
            y={0}
            width={w / Math.max(mainCoords.length, 1)}
            height={h}
            fill="transparent"
            className="cursor-pointer"
            onMouseEnter={() => setHoverIdx(idx)}
          />
        ))}
      </svg>

      {hoveredMain && (
        <span
          aria-hidden="true"
          style={{
            left: `${(hoveredMain.x / w) * 100}%`,
            top: `${(hoveredMain.y / h) * 100}%`,
            borderColor: color,
            boxShadow: `0 0 0 3px color-mix(in srgb, ${color} 24%, transparent)`,
          }}
          className="pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 w-2.5 h-2.5 rounded-full border-2 bg-[var(--bg-surface-solid)]"
        />
      )}
      {hoveredSec && (
        <span
          aria-hidden="true"
          style={{
            left: `${(hoveredSec.x / w) * 100}%`,
            top: `${(hoveredSec.y / h) * 100}%`,
            borderColor: secondaryColor,
          }}
          className="pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 w-2 h-2 rounded-full border-2 bg-[var(--bg-surface-solid)]"
        />
      )}
    </div>
  );
}

// --- Portal Bidirectional Animated SlideDrawer (AnimatePresence) ---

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
  const titleId = useId();
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        closeRef.current();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open]);

  if (typeof document === 'undefined') return null;
  return createPortal(
    <AnimatePresence>
      {open && (
        <motion.div
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.16, ease: EASE_OUT_EXPO }}
          className="fixed inset-0 z-[60] bg-black/50 backdrop-blur-[3px] flex justify-end"
          onClick={(e) => {
            if (e.target === e.currentTarget) onClose();
          }}
        >
          <motion.div
            role="dialog"
            aria-modal="true"
            aria-labelledby={titleId}
            initial={{ x: '100%' }}
            animate={{ x: 0 }}
            exit={{ x: '100%' }}
            transition={{ duration: 0.24, ease: EASE_OUT_EXPO }}
            className="w-full max-w-lg h-full bg-[var(--bg-surface-solid)] border-l border-[var(--border-bright)] flex flex-col overflow-hidden"
            style={{ boxShadow: 'var(--popover-shadow)' }}
          >
            <div className="px-6 py-4 border-b border-[var(--border-subtle)] flex items-center justify-between gap-4 shrink-0">
              <h2 id={titleId} className="text-[16.5px] font-semibold tracking-tight truncate">{title}</h2>
              <motion.button
                type="button"
                whileTap={{ scale: 0.94 }}
                aria-label="关闭"
                onClick={onClose}
                className="w-8 h-8 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] hover:bg-[var(--bg-elevated)] flex items-center justify-center text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer shrink-0"
              >
                <X className="w-4 h-4" />
              </motion.button>
            </div>
            <div className="flex-1 min-h-0 overflow-y-auto px-6 py-5 space-y-4">{children}</div>
            {footer && (
              <div className="px-6 py-4 border-t border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 shrink-0">
                {footer}
              </div>
            )}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>,
    document.body,
  );
}

// --- Portal Centered Modal Dialog ---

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
  const dialogRef = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useEffect(() => {
    if (!open) return;
    const opener = document.activeElement as HTMLElement | null;
    const focusable = () => Array.from(dialogRef.current?.querySelectorAll<HTMLElement>(
      'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
    ) ?? []);
    const frame = requestAnimationFrame(() => focusable()[0]?.focus());
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        closeRef.current();
        return;
      }
      if (e.key !== 'Tab') return;
      const items = focusable();
      if (items.length === 0) return;
      const first = items[0];
      const last = items[items.length - 1];
      if (e.shiftKey && document.activeElement === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
      cancelAnimationFrame(frame);
      opener?.focus();
    };
  }, [open]);

  const widthClass =
    size === 'sm' ? 'max-w-md' : size === 'lg' ? 'max-w-2xl' : size === 'xl' ? 'max-w-3xl' : 'max-w-lg';

  if (typeof document === 'undefined') return null;
  return createPortal(
    <AnimatePresence>
      {open && (
        <motion.div
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.16, ease: EASE_OUT_EXPO }}
          className="fixed inset-0 z-[60] bg-black/52 backdrop-blur-[3px] flex items-center justify-center p-4 sm:p-6"
          onClick={(e) => {
            if (e.target === e.currentTarget) onClose();
          }}
        >
          <motion.div
            ref={dialogRef}
            role="dialog"
            aria-modal="true"
            aria-labelledby={titleId}
            initial={{ opacity: 0, scale: 0.965, y: 8 }}
            animate={{ opacity: 1, scale: 1, y: 0 }}
            exit={{ opacity: 0, scale: 0.97, y: 6 }}
            transition={{ duration: 0.2, ease: EASE_OUT_EXPO }}
            className={`w-full ${widthClass} max-h-[86vh] rounded-2xl bg-[var(--bg-surface-solid)] border border-[var(--border-bright)] flex flex-col overflow-hidden`}
            style={{ boxShadow: 'var(--popover-shadow)' }}
          >
            <div className="px-6 py-4 border-b border-[var(--border-subtle)] flex items-center justify-between gap-4 shrink-0">
              <div className="min-w-0">
                <h2 id={titleId} className="text-[17px] font-semibold tracking-tight truncate">{title}</h2>
                {subtitle && <div className="text-[13px] text-[var(--text-muted)] mt-0.5 truncate">{subtitle}</div>}
              </div>
              <motion.button
                type="button"
                whileTap={{ scale: 0.94 }}
                aria-label="关闭"
                onClick={onClose}
                className="w-8 h-8 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] hover:bg-[var(--bg-elevated)] flex items-center justify-center text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer shrink-0"
              >
                <X className="w-4 h-4" />
              </motion.button>
            </div>
            <div className="px-6 py-5 overflow-y-auto space-y-4">{children}</div>
            {footer && (
              <div className="px-6 py-4 border-t border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 shrink-0">
                {footer}
              </div>
            )}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>,
    document.body,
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
  const labelsSig = items.map((i) => i.label).join('|');
  return (
    <div className="inline-flex items-center gap-0.5 p-0.5 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-tree)]">
      {items.map((it) => {
        const active = value === it.id;
        return (
          <button
            key={it.id}
            type="button"
            onClick={() => onChange(it.id)}
            className={`relative px-3 py-1 rounded-md text-[13px] font-medium whitespace-nowrap transition-colors cursor-pointer ${
              active ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-sub)]'
            }`}
          >
            {active && (
              <motion.span
                layout
                layoutId={`seg-pill-${groupId}`}
                layoutDependency={`${value}:${labelsSig}`}
                transition={SPRING_SNAPPY}
                className="absolute inset-0 rounded-md bg-[var(--bg-surface-solid)] border border-[var(--pill-active-border)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]"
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
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const pos = useFloatingPosition(open, triggerRef, {
    align: 'left',
    matchWidth: true,
    minWidth: 240,
    preferredMaxHeight: 330,
  });

  useEffect(() => {
    if (!open) return;
    setTimeout(() => inputRef.current?.focus(), 20);
    const onOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
      setOpen(false);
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
    <div className={`relative ${className}`}>
      <div className="flex items-center gap-2">
        <motion.button
          ref={triggerRef}
          type="button"
          whileTap={{ scale: 0.99 }}
          onClick={() => setOpen((o) => !o)}
          className={`flex-1 min-w-0 px-3 py-2 rounded-xl border text-left flex items-center justify-between gap-2 transition-[border-color,background-color,box-shadow] duration-150 cursor-pointer ${
            open
              ? 'border-[var(--accent-primary)] ring-2 ring-[var(--accent-soft)] bg-[var(--bg-surface-solid)]'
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
              <span className="text-[11.5px] font-mono-num px-1.5 py-0.5 rounded bg-sky-500/12 text-[var(--accent-cyan)]">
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
            title="强制刷新缓存"
            className="h-[38px] px-3 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--accent-cyan)] flex items-center gap-1.5 text-[12.5px] font-mono-num cursor-pointer transition-colors"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            刷新
          </motion.button>
        )}
      </div>

      {typeof document !== 'undefined' &&
        createPortal(
          <AnimatePresence>
            {open && pos && (
              <motion.div
                ref={menuRef}
                initial={{ opacity: 0, y: pos.placement === 'top' ? 6 : -6, scale: 0.98 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: pos.placement === 'top' ? 4 : -4, scale: 0.98 }}
                transition={{ duration: 0.15, ease: EASE_OUT_EXPO }}
                style={{
                  position: 'fixed',
                  left: pos.left,
                  width: pos.width,
                  top: pos.top,
                  bottom: pos.bottom,
                  transformOrigin: pos.placement === 'top' ? 'bottom center' : 'top center',
                  boxShadow: 'var(--popover-shadow)',
                }}
                className="z-[80] rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden flex flex-col"
              >
                <div className="p-2 border-b border-[var(--border-subtle)] flex items-center gap-2 shrink-0">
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

                <div className="overflow-y-auto p-1.5" style={{ maxHeight: Math.max(120, pos.maxHeight - 82) }}>
                  {options.length === 0 ? (
                    <div className="py-6 text-center text-[13px] text-[var(--text-muted)]">
                      {loading ? '加载中...' : '未匹配到条目'}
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
                          className={`w-full text-left px-3 py-2 rounded-lg flex items-center justify-between gap-2 font-mono-num text-[13.5px] transition-colors cursor-pointer ${
                            isAct || isFocused ? 'bg-[var(--pill-bg)] text-[var(--text-main)]' : 'text-[var(--text-sub)]'
                          }`}
                        >
                          <span className="truncate">{s}</span>
                          {isAct && <Check className="w-4 h-4 text-[var(--accent-primary)] shrink-0" />}
                        </button>
                      );
                    })
                  )}
                </div>

                <div className="px-3 py-1.5 border-t border-[var(--border-subtle)] bg-[var(--bg-elevated)]/60 flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)] shrink-0">
                  <span>
                    {options.length} / {matchedCount.toLocaleString()}（共 {totalCount.toLocaleString()}）
                  </span>
                  <span>↑↓ · ↵</span>
                </div>
              </motion.div>
            )}
          </AnimatePresence>,
          document.body,
        )}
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
  const reduced = useReducedMotion();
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
        className="relative w-full flex items-end gap-[4px] pt-3 pb-0.5"
        style={{ height }}
        onMouseLeave={() => setHoverIdx(null)}
      >
        {/* Subtle horizontal calibration rules */}
        <div className="pointer-events-none absolute inset-x-0 top-3 bottom-1 flex flex-col justify-between">
          <div className="border-t border-dashed border-[var(--border-subtle)]/70" />
          <div className="border-t border-dashed border-[var(--border-subtle)]/55" />
          <div className="border-t border-[var(--border-subtle)]/80" />
        </div>

        {buckets.map((b, i) => {
          const totalPct = b.total > 0 ? Math.max(8, (b.total / maxVal) * 100) : 0;
          const allowH = b.total > 0 ? (b.allow / b.total) * totalPct : 0;
          const denyH = b.total > 0 ? (b.deny / b.total) * totalPct : 0;
          const errH = b.total > 0 ? (b.error / b.total) * totalPct : 0;
          const isHover = hoverIdx === i;

          return (
            <div
              key={`${b.label}-${i}`}
              onMouseEnter={() => setHoverIdx(i)}
              className="relative z-10 flex-1 h-full flex flex-col justify-end items-center group cursor-pointer"
            >
              <motion.div
                initial={reduced || b.total === 0 ? false : { scaleY: 0, opacity: 0.45 }}
                animate={{ scaleY: isHover && b.total > 0 ? 1.03 : 1, opacity: hoverIdx !== null && !isHover ? 0.4 : 1 }}
                transition={{
                  scaleY: { duration: 0.42, delay: Math.min(i * 0.014, 0.26), ease: EASE_OUT_EXPO },
                  opacity: { duration: 0.16 },
                }}
                style={{ transformOrigin: 'bottom' }}
                className="w-full max-w-[20px] h-full flex flex-col justify-end rounded-t-md overflow-hidden"
              >
                {b.total === 0 ? (
                  <div className="w-full h-[3px] rounded-full bg-[var(--border-subtle)]/80" />
                ) : (
                  <>
                    {errH > 0 && (
                      <div
                        style={{ height: `${errH}%` }}
                        className="w-full bg-gradient-to-b from-amber-400 to-amber-500/85"
                      />
                    )}
                    {denyH > 0 && (
                      <div
                        style={{ height: `${denyH}%` }}
                        className="w-full bg-gradient-to-b from-rose-400 to-rose-500/85"
                      />
                    )}
                    {allowH > 0 && (
                      <div
                        style={{ height: `${allowH}%` }}
                        className="w-full bg-gradient-to-b from-emerald-400 to-emerald-600/80 shadow-[inset_0_1px_0_rgba(255,255,255,0.28)]"
                      />
                    )}
                  </>
                )}
              </motion.div>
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
        暂无样本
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
          <span className="text-[11.5px] text-amber-400">（安全窗口上限 {maxWindow.toLocaleString()} 条）</span>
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
    <div className={cn('space-y-3.5', className)}>
      {(title || action) && (
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2 min-w-0">
            {title && <span className="text-[12px] font-medium text-[var(--text-muted)] tracking-wide">{title}</span>}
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
  hint?: React.ReactNode;
  required?: boolean;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <div className={cn('min-w-0', className)}>
      <div className="flex items-center justify-between gap-2 mb-1.5">
        <label className="text-[12.5px] font-medium text-[var(--text-sub)] truncate">
          {label}
          {required && <span className="text-rose-400 ml-0.5">*</span>}
        </label>
        {hint && <span className="text-[11px] text-[var(--text-muted)] shrink-0">{hint}</span>}
      </div>
      {children}
    </div>
  );
}

/**
 * Clean numeric text input (ports, timeouts, etc.) without browser spinner arrows
 * or jumping to 0 when cleared. Allows free backspace/paste and optional blur fallback.
 */
export function NumericInput({
  value,
  onChange,
  fallback,
  max,
  maxLength = 6,
  placeholder,
  className = 'field-input font-mono-num',
}: {
  value: number | undefined;
  onChange: (val: number) => void;
  fallback?: number;
  max?: number;
  maxLength?: number;
  placeholder?: string;
  className?: string;
}) {
  const formatVal = (v: number | undefined) => (v && v > 0 ? String(v) : '');
  const [draft, setDraft] = useState(() => formatVal(value));
  const lastEmittedRef = useRef<number | undefined>(value);

  useEffect(() => {
    if (value !== lastEmittedRef.current) {
      lastEmittedRef.current = value;
      setDraft(formatVal(value));
    }
  }, [value]);

  return (
    <input
      type="text"
      inputMode="numeric"
      autoComplete="off"
      value={draft}
      placeholder={placeholder}
      onChange={(e) => {
        const digits = e.target.value.replace(/\D/g, '').slice(0, maxLength);
        if (digits === '') {
          setDraft('');
          lastEmittedRef.current = 0;
          onChange(0);
          return;
        }
        const rawNum = Number(digits);
        const clamped = max !== undefined ? Math.min(rawNum, max) : rawNum;
        setDraft(String(clamped));
        lastEmittedRef.current = clamped;
        onChange(clamped);
      }}
      onBlur={() => {
        if (draft === '' && fallback !== undefined) {
          setDraft(String(fallback));
          lastEmittedRef.current = fallback;
          onChange(fallback);
        }
      }}
      className={className}
    />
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
    <div className="border-t border-[var(--border-subtle)]/80 pt-3">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="w-full py-1 flex items-center justify-between gap-3 text-left text-[var(--text-sub)] hover:text-[var(--text-main)] transition cursor-pointer"
      >
        <div className="flex items-center gap-1.5 min-w-0">
          <ChevronRight className={cn('w-3.5 h-3.5 text-[var(--text-muted)] transition-transform duration-150 shrink-0', open && 'rotate-90 text-[var(--text-main)]')} />
          <span className="text-[12.5px] font-medium">{title}</span>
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
            transition={{ duration: 0.16, ease: EASE_OUT_EXPO }}
            className="overflow-hidden"
          >
            <div className="pt-3.5 space-y-3.5">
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
  cols,
  className = '',
}: {
  value: T;
  onChange: (val: T) => void;
  options: { value: T; label: string; badge?: string }[];
  cols?: number;
  className?: string;
}) {
  const autoMultiRow = !cols && options.length > 4;
  return (
    <div
      className={cn(
        'p-0.5 rounded-[9px] bg-[var(--bg-subtle)] border border-[var(--border-subtle)] grid gap-0.5',
        autoMultiRow && 'grid-cols-2 sm:grid-cols-4',
        className,
      )}
      style={autoMultiRow ? undefined : { gridTemplateColumns: `repeat(${cols ?? options.length}, minmax(0, 1fr))` }}
    >
      {options.map((opt) => {
        const active = opt.value === value;
        return (
          <button
            key={opt.value}
            type="button"
            onClick={() => onChange(opt.value)}
            className={cn(
              'h-[30px] px-2.5 rounded-[7px] text-[12.5px] flex items-center justify-center gap-1.5 transition cursor-pointer',
              active
                ? 'bg-[var(--bg-surface-solid)] text-[var(--text-main)] font-medium border border-[var(--border-subtle)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]'
                : 'border border-transparent text-[var(--text-sub)] hover:text-[var(--text-main)]',
            )}
          >
            <span className="truncate">{opt.label}</span>
            {opt.badge && (
              <span className="text-[10px] font-mono-num uppercase text-[var(--text-muted)] shrink-0">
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
          <MorphCopyIcon copied={copied} className="w-3 h-3" checkClassName="text-emerald-400" />
          {copied ? '已复制' : '复制'}
        </button>
      </div>
      <pre className={cn('p-3 text-[11.5px] font-code text-[var(--text-main)] overflow-auto whitespace-pre-wrap break-all leading-relaxed', maxHeight)}>
        {formatted}
      </pre>
    </div>
  );
}
