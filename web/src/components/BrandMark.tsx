import { useId } from 'react';

export function BrandMark({ size = 34, className = '' }: { size?: number; className?: string }) {
  const uid = useId().replace(/:/g, '');
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 64 64"
      fill="none"
      className={`shrink-0 ${className}`}
      aria-label="Devgent Box"
    >
      <defs>
        <linearGradient id={`lh-bg-${uid}`} x1="6" y1="4" x2="58" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" style={{ stopColor: 'var(--brand-from)' }} />
          <stop offset="100%" style={{ stopColor: 'var(--brand-to)' }} />
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="15" fill={`url(#lh-bg-${uid})`} />
      <rect x="3" y="3" width="58" height="58" rx="14" stroke="#FFFFFF" strokeOpacity="0.14" strokeWidth="1.5" />
      <path
        d="M32 12L49.32 22V42L32 52L14.68 42V22L32 12Z"
        style={{ stroke: 'var(--brand-stroke)' }}
        strokeOpacity="0.86"
        strokeWidth="2.5"
        strokeLinejoin="round"
      />
      <path
        d="M32 12V25M49.32 42L38 35.5M14.68 42L26 35.5"
        style={{ stroke: 'var(--brand-stroke)' }}
        strokeOpacity="0.65"
        strokeWidth="2.3"
        strokeLinecap="round"
      />
      <circle cx="32" cy="32" r="6" style={{ fill: 'var(--brand-accent)' }} />
      <circle cx="32" cy="32" r="2.5" fill="#FFFFFF" />
      <circle cx="32" cy="12" r="2.3" style={{ fill: 'var(--brand-accent)' }} />
      <circle cx="49.32" cy="42" r="2.3" style={{ fill: 'var(--brand-accent)' }} />
      <circle cx="14.68" cy="42" r="2.3" style={{ fill: 'var(--brand-accent)' }} />
    </svg>
  );
}
