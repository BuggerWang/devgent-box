import React, { useCallback, useEffect, useRef } from 'react';
import { AnimatePresence, motion, useMotionValue, useReducedMotion, useSpring } from 'motion/react';
import { Check, Copy } from 'lucide-react';
import { cn } from '../lib/utils';

const SPRING_CRAFT = { type: 'spring' as const, stiffness: 520, damping: 38, mass: 0.72 };

/**
 * Spring-interpolated numeric counter (Motion Primitives / NumberFlow craft).
 * Updates DOM textContent directly via ref so 60fps transitions cause zero React re-renders.
 */
export function AnimatedNumber({
  value,
  format = (n) => Math.round(n).toLocaleString(),
  className,
}: {
  value: number;
  format?: (n: number) => string;
  className?: string;
}) {
  const reduced = useReducedMotion();
  const safeVal = Number.isFinite(value) ? value : 0;
  const mv = useMotionValue(safeVal);
  const spring = useSpring(mv, { stiffness: 175, damping: 28, mass: 0.65 });
  const spanRef = useRef<HTMLSpanElement | null>(null);
  const formatRef = useRef(format);
  formatRef.current = format;

  useEffect(() => {
    if (reduced) {
      mv.jump(safeVal);
      if (spanRef.current) spanRef.current.textContent = formatRef.current(safeVal);
      return;
    }
    mv.set(safeVal);
  }, [safeVal, reduced, mv]);

  useEffect(() => {
    const unsub = spring.on('change', (latest) => {
      if (spanRef.current) {
        spanRef.current.textContent = formatRef.current(latest);
      }
    });
    return unsub;
  }, [spring]);

  return (
    <span ref={spanRef} className={cn('tabular-nums', className)}>
      {format(safeVal)}
    </span>
  );
}

/**
 * Morphing Copy <-> Check icon (Animate UI / Transitions.dev micro-craft).
 * Uses scale + micro-blur popLayout transition for crisp tactile confirmation.
 */
export function MorphCopyIcon({
  copied,
  className = 'w-3.5 h-3.5',
  checkClassName = 'text-emerald-500',
}: {
  copied: boolean;
  className?: string;
  checkClassName?: string;
}) {
  const reduced = useReducedMotion();

  if (reduced) {
    return copied ? (
      <Check className={cn(className, checkClassName, 'shrink-0')} />
    ) : (
      <Copy className={cn(className, 'shrink-0')} />
    );
  }

  return (
    <span className="relative inline-flex items-center justify-center shrink-0">
      <AnimatePresence mode="popLayout" initial={false}>
        {copied ? (
          <motion.span
            key="copied"
            initial={{ opacity: 0, scale: 0.6, filter: 'blur(2px)' }}
            animate={{ opacity: 1, scale: 1, filter: 'blur(0px)' }}
            exit={{ opacity: 0, scale: 0.6, filter: 'blur(2px)' }}
            transition={{ duration: 0.15, ease: [0.22, 1, 0.36, 1] }}
            className="inline-flex items-center justify-center"
          >
            <Check className={cn(className, checkClassName)} />
          </motion.span>
        ) : (
          <motion.span
            key="copy"
            initial={{ opacity: 0, scale: 0.72, filter: 'blur(1.5px)' }}
            animate={{ opacity: 1, scale: 1, filter: 'blur(0px)' }}
            exit={{ opacity: 0, scale: 0.72, filter: 'blur(1.5px)' }}
            transition={{ duration: 0.14, ease: [0.22, 1, 0.36, 1] }}
            className="inline-flex items-center justify-center"
          >
            <Copy className={className} />
          </motion.span>
        )}
      </AnimatePresence>
    </span>
  );
}

/**
 * Zero-rerender pointer-tracking handler for `.spotlight-card` surfaces.
 */
export function usePointerSpotlight() {
  return useCallback((e: React.MouseEvent<HTMLElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    e.currentTarget.style.setProperty('--mx', `${e.clientX - rect.left}px`);
    e.currentTarget.style.setProperty('--my', `${e.clientY - rect.top}px`);
  }, []);
}

/**
 * Lightweight container applying the subtle Aceternity/Magic UI cursor spotlight
 * over existing design tokens (works cleanly in both light and dark modes).
 */
export function SpotlightSurface({
  children,
  className = '',
  style,
  onMouseMove: userMouseMove,
  ...rest
}: React.HTMLAttributes<HTMLDivElement> & {
  children: React.ReactNode;
}) {
  const trackSpotlight = usePointerSpotlight();
  const handleMouseMove = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      trackSpotlight(e);
      userMouseMove?.(e);
    },
    [trackSpotlight, userMouseMove]
  );
  return (
    <div
      {...rest}
      onMouseMove={handleMouseMove}
      style={style}
      className={cn('relative overflow-hidden spotlight-card', className)}
    >
      {children}
    </div>
  );
}

/**
 * Shared-element spring highlight pill for compact segmented filter controls
 * (Motion Primitives AnimatedBackground pattern).
 */
export function SlidingPill({
  layoutId,
  className = '',
}: {
  layoutId: string;
  className?: string;
}) {
  return (
    <motion.span
      layoutId={layoutId}
      transition={SPRING_CRAFT}
      className={cn('pointer-events-none absolute inset-0 rounded-md', className)}
    />
  );
}
