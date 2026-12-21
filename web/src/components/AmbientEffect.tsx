import { useEffect, useState } from 'react';

export type AmbientFXMode = 'tech' | 'snow' | 'off';

const STORAGE_KEY = 'devgent-ambient-fx';
const EVENT_NAME = 'devgent:ambient-fx';

export function getAmbientFXMode(): AmbientFXMode {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw === 'tech' || raw === 'snow' || raw === 'off') return raw;
  } catch {
    // ignore storage errors
  }
  return 'tech';
}

export function setAmbientFXMode(mode: AmbientFXMode) {
  try {
    localStorage.setItem(STORAGE_KEY, mode);
  } catch {
    // ignore storage errors
  }
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent(EVENT_NAME, { detail: mode }));
  }
}

export function useAmbientFXMode(): [AmbientFXMode, (mode: AmbientFXMode) => void] {
  const [mode, setMode] = useState<AmbientFXMode>(() => getAmbientFXMode());
  useEffect(() => {
    const onChange = (e: Event) => {
      const detail = (e as CustomEvent<AmbientFXMode>).detail;
      if (detail === 'tech' || detail === 'snow' || detail === 'off') {
        setMode(detail);
      } else {
        setMode(getAmbientFXMode());
      }
    };
    window.addEventListener(EVENT_NAME, onChange);
    return () => window.removeEventListener(EVENT_NAME, onChange);
  }, []);
  return [mode, setAmbientFXMode];
}

// Deterministic particle seeds to avoid hydration/render jitter
const TECH_MOTES = [
  { left: '6%', top: '72%', size: 2, dur: 9.5, delay: 0.2, op: 0.48 },
  { left: '15%', top: '82%', size: 1.5, dur: 11.2, delay: 2.1, op: 0.36 },
  { left: '24%', top: '65%', size: 2.2, dur: 8.8, delay: 4.0, op: 0.52 },
  { left: '34%', top: '86%', size: 1.8, dur: 12.6, delay: 1.3, op: 0.38 },
  { left: '43%', top: '76%', size: 2.4, dur: 9.8, delay: 3.4, op: 0.55 },
  { left: '52%', top: '88%', size: 1.6, dur: 10.4, delay: 0.8, op: 0.42 },
  { left: '61%', top: '70%', size: 2, dur: 11.8, delay: 5.1, op: 0.46 },
  { left: '70%', top: '84%', size: 1.7, dur: 9.2, delay: 2.7, op: 0.4 },
  { left: '79%', top: '74%', size: 2.3, dur: 12.1, delay: 1.9, op: 0.5 },
  { left: '87%', top: '80%', size: 1.6, dur: 10.6, delay: 4.5, op: 0.36 },
  { left: '94%', top: '68%', size: 2, dur: 9.0, delay: 3.0, op: 0.44 },
];

const SNOW_FLAKES = [
  { left: '4%', size: 2.2, dur: 7.4, delay: 0.1, op: 0.65 },
  { left: '10%', size: 1.6, dur: 9.6, delay: 2.3, op: 0.45 },
  { left: '17%', size: 2.6, dur: 6.8, delay: 4.1, op: 0.72 },
  { left: '23%', size: 1.8, dur: 8.9, delay: 1.4, op: 0.52 },
  { left: '30%', size: 2.4, dur: 7.9, delay: 3.2, op: 0.62 },
  { left: '37%', size: 1.5, dur: 10.2, delay: 0.7, op: 0.42 },
  { left: '44%', size: 2.5, dur: 7.1, delay: 5.0, op: 0.68 },
  { left: '51%', size: 1.9, dur: 8.5, delay: 2.8, op: 0.5 },
  { left: '58%', size: 2.2, dur: 7.6, delay: 1.1, op: 0.64 },
  { left: '64%', size: 1.6, dur: 9.4, delay: 4.4, op: 0.46 },
  { left: '71%', size: 2.7, dur: 6.9, delay: 2.0, op: 0.74 },
  { left: '78%', size: 1.8, dur: 8.8, delay: 3.7, op: 0.52 },
  { left: '84%', size: 2.3, dur: 7.5, delay: 0.5, op: 0.64 },
  { left: '90%', size: 1.7, dur: 9.8, delay: 4.8, op: 0.48 },
  { left: '96%', size: 2.1, dur: 8.1, delay: 1.8, op: 0.6 },
];

/**
 * Localized, pointer-transparent micro-delight overlay for the Overview Hero Deck.
 * Supports "tech" (subtle ascending cyber-emerald data dust), "snow" (winter snowfall + sculpted snow cap), or "off".
 */
export function AmbientDeckOverlay() {
  const [mode] = useAmbientFXMode();
  if (mode === 'off') return null;

  if (mode === 'snow') {
    return (
      <div aria-hidden="true" className="pointer-events-none select-none absolute inset-0 overflow-hidden z-0">
        {/* Delicate organic snowdrift resting along the top edge */}
        <svg
          viewBox="0 0 1200 18"
          preserveAspectRatio="none"
          className="absolute inset-x-0 top-0 w-full h-[11px] ambient-snow-cap"
        >
          <path
            d="M0,0 L1200,0 L1200,5 C1140,12 1085,3 1020,8 C955,13 890,4 820,9 C750,14 685,4 615,8 C545,13 480,3 415,9 C350,14 285,4 220,8 C155,12 95,3 42,8 C18,10 8,7 0,5 Z"
            fill="currentColor"
          />
        </svg>

        {SNOW_FLAKES.map((f, idx) => (
          <span
            key={idx}
            className="ambient-snowflake absolute -top-2 rounded-full"
            style={{
              left: f.left,
              width: `${f.size}px`,
              height: `${f.size}px`,
              opacity: f.op,
              animationDuration: `${f.dur}s`,
              animationDelay: `${f.delay}s`,
            }}
          />
        ))}
      </div>
    );
  }

  return (
    <div aria-hidden="true" className="pointer-events-none select-none absolute inset-0 overflow-hidden z-0">
      {TECH_MOTES.map((m, idx) => (
        <span
          key={idx}
          className="ambient-tech-mote absolute rounded-full"
          style={{
            left: m.left,
            top: m.top,
            width: `${m.size}px`,
            height: `${m.size}px`,
            opacity: m.op,
            animationDuration: `${m.dur}s`,
            animationDelay: `${m.delay}s`,
          }}
        />
      ))}
    </div>
  );
}
