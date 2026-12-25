import { TopbarSlot, UnderlineTabs } from '../components/WorkbenchChrome';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import {
  Activity,
  ArrowUpRight,
  BarChart3,
  Bot,
  Brain,
  ChevronDown,
  ChevronRight,
  Database,
  FolderGit2,
  Layers,
  ListChecks,
  Search as SearchIcon,
  Server as ServerIcon,
  ShieldCheck,
  Sliders,
  Zap,
} from 'lucide-react';
import {
  api,
  type AgentRuntimeSummary,
  type AnalyticsBucket,
  type AnalyticsResponse,
  type AuditLog,
  type MCPExposureSummary,
  type OverviewData,
  type ResolvedEnvironment,
} from '../lib/api';
import {
  EASE_OUT_EXPO,
  GlassCard,
  PayloadPreviewBlock,
  PayloadTreemap,
  PrimaryButton,
  SegmentedTabs,
  SkeletonBlock,
  SlideDrawer,
  StackedActivityChart,
  useToast,
} from '../components/Primitives';
import { BrandMark } from '../components/BrandMark';
import { AmbientDeckOverlay } from '../components/AmbientEffect';
import { MCPAnalyticsView } from '../components/MCPAnalyticsView';
import { AnimatedNumber, MorphCopyIcon, SlidingPill, SpotlightSurface } from '../components/MotionCraft';
import { useI18n } from '../lib/i18n';

const CATEGORY_COLOR: Record<string, string> = {
  code: 'bg-indigo-500',
  data: 'bg-sky-400',
  server: 'bg-emerald-500',
  env: 'bg-amber-500',
  other: 'bg-zinc-400',
};

const CATEGORY_TEXT: Record<string, string> = {
  code: 'text-indigo-400',
  data: 'text-sky-400',
  server: 'text-emerald-400',
  env: 'text-amber-400',
  other: 'text-[var(--text-sub)]',
};

const CATEGORY_TO_TAB: Record<string, string> = {
  code: 'code',
  data: 'databases',
  server: 'servers',
  env: 'environments',
  other: 'access',
};

const EXPOSURE_MODE_LABEL: Record<MCPExposureSummary['mode'], { zh: string; en: string }> = {
  compact: { zh: '领域聚合', en: 'Compact' },
  adaptive: { zh: '智能裁剪', en: 'Adaptive' },
  router: { zh: '极简路由', en: 'Router' },
  full: { zh: '全量直出', en: 'Full' },
};

function toolToTab(toolName: string): string {
  if (toolName.startsWith('repo_') || toolName.startsWith('code_') || toolName.startsWith('project_') || toolName === 'repo') {
    return 'code';
  }
  if (toolName.startsWith('db_') || toolName.startsWith('redis_') || toolName === 'db') return 'databases';
  if (toolName.startsWith('search_') || toolName === 'search') return 'search';
  if (toolName.startsWith('ssh_') || toolName.startsWith('docker_') || toolName === 'ops') return 'servers';
  if (toolName.startsWith('env_')) return 'environments';
  if (toolName.startsWith('task_') || toolName === 'task_hub') return 'tasks';
  if (toolName.startsWith('memory_') || toolName === 'memory') return 'memory';
  if (toolName.startsWith('ext_') || toolName.startsWith('upstream_')) return 'extensions';
  return 'access';
}

function fmtTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return `${n}`;
}

function fmtRelativeTime(ts: string, locale: 'zh' | 'en'): string {
  const t = Date.parse(ts);
  if (Number.isNaN(t)) return ts.slice(11, 16);
  const diffSec = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (diffSec < 45) return locale === 'zh' ? '刚刚' : 'now';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h`;
  return `${Math.floor(diffSec / 86400)}d`;
}

function extractWireBadge(summary?: string): { label: string; cls: string } | null {
  if (!summary) return null;
  const s = summary.toLowerCase();
  if (s.includes('unchanged')) {
    return { label: '304', cls: 'bg-indigo-500/12 text-indigo-400 border-indigo-500/25' };
  }
  if (s.includes('toon')) {
    return { label: 'TOON', cls: 'bg-emerald-500/12 text-emerald-500 border-emerald-500/25' };
  }
  if (s.includes('folded')) {
    return { label: 'FOLD', cls: 'bg-amber-500/12 text-amber-500 border-amber-500/25' };
  }
  return null;
}

interface ActivityGroup {
  key: string;
  items: AuditLog[];
  lead: AuditLog;
  totalTokens: number;
  totalSaved: number;
  avgLatencyMs: number;
}

/**
 * Folds consecutive allowed calls from the same client + tool within a 3-minute window
 * while keeping denied/error events ungrouped and immediately visible.
 */
function groupActivityLogs(logs: AuditLog[]): ActivityGroup[] {
  const groups: ActivityGroup[] = [];
  for (const log of logs) {
    const prev = groups[groups.length - 1];
    const canFold =
      prev &&
      log.status === 'allow' &&
      prev.lead.status === 'allow' &&
      (log.client_name || log.token_name) === (prev.lead.client_name || prev.lead.token_name) &&
      log.tool_name === prev.lead.tool_name &&
      Math.abs((Date.parse(prev.items[prev.items.length - 1].ts) || 0) - (Date.parse(log.ts) || 0)) <= 180_000;

    if (canFold) {
      prev.items.push(log);
      prev.totalTokens += log.est_tokens ?? 0;
      prev.totalSaved += log.saved_tokens ?? 0;
      const sumLat = prev.items.reduce((acc, it) => acc + it.latency_ms, 0);
      prev.avgLatencyMs = Math.round(sumLat / prev.items.length);
    } else {
      groups.push({
        key: `grp-${log.id}`,
        items: [log],
        lead: log,
        totalTokens: log.est_tokens ?? 0,
        totalSaved: log.saved_tokens ?? 0,
        avgLatencyMs: log.latency_ms,
      });
    }
  }
  return groups;
}

/**
 * Magic UI-inspired Bidirectional Dual-Arc AnimatedBeam (Request top arc + Response bottom arc).
 */
function OpticalBeam({
  color,
  delayed = false,
  id = 'beam',
}: {
  color: string;
  delayed?: boolean;
  id?: string;
}) {
  const fwdId = `magic-fwd-${id}`;
  const revId = `magic-rev-${id}`;
  const returnColor = 'var(--accent-primary)';
  return (
    <div className="hidden sm:flex flex-1 min-w-[40px] h-7 items-center px-1" aria-hidden="true">
      <svg className="w-full h-full overflow-visible" viewBox="0 0 180 28" preserveAspectRatio="none">
        <defs>
          <linearGradient id={fwdId} x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stopColor={color} stopOpacity="0" />
            <stop offset="55%" stopColor={color} stopOpacity="0.95" />
            <stop offset="100%" stopColor="var(--accent-cyan)" stopOpacity="1" />
          </linearGradient>
          <linearGradient id={revId} x1="100%" y1="0%" x2="0%" y2="0%">
            <stop offset="0%" stopColor="var(--accent-cyan)" stopOpacity="0" />
            <stop offset="55%" stopColor="var(--accent-cyan)" stopOpacity="0.85" />
            <stop offset="100%" stopColor={returnColor} stopOpacity="0.95" />
          </linearGradient>
        </defs>

        <path
          d="M2 12 Q 90 2, 178 12"
          fill="none"
          stroke="var(--border-bright)"
          strokeOpacity="0.55"
          strokeWidth="1.2"
          vectorEffect="non-scaling-stroke"
        />
        <path
          d="M2 12 Q 90 2, 178 12"
          fill="none"
          stroke={`url(#${fwdId})`}
          strokeWidth="2.1"
          strokeLinecap="round"
          vectorEffect="non-scaling-stroke"
          className={`magic-beam-fwd ${delayed ? 'magic-beam-delayed' : ''}`}
        />

        <path
          d="M2 16 Q 90 26, 178 16"
          fill="none"
          stroke="var(--border-bright)"
          strokeOpacity="0.55"
          strokeWidth="1.2"
          vectorEffect="non-scaling-stroke"
        />
        <path
          d="M2 16 Q 90 26, 178 16"
          fill="none"
          stroke={`url(#${revId})`}
          strokeWidth="1.8"
          strokeLinecap="round"
          vectorEffect="non-scaling-stroke"
          className={`magic-beam-rev ${delayed ? 'magic-beam-delayed' : ''}`}
        />
      </svg>
    </div>
  );
}

function MicroSparkline({
  buckets,
  stroke = 'var(--accent-primary)',
  id,
}: {
  buckets: AnalyticsBucket[];
  stroke?: string;
  id: string;
}) {
  const values = useMemo(() => {
    if (!buckets || buckets.length === 0) return [0, 0, 0, 0, 0, 0, 0, 0];
    return buckets.map((b) => b.total);
  }, [buckets]);

  const max = Math.max(...values, 1);
  const hasSignal = values.some((v) => v > 0);
  const w = 78;
  const h = 28;
  const padY = 4;

  const points = values.map((v, idx) => {
    const x = values.length === 1 ? w / 2 : (idx / (values.length - 1)) * w;
    const y = h - padY - (v / max) * (h - padY * 2);
    return { x, y, v };
  });

  const linePath = points
    .map((p, i) => (i === 0 ? `M ${p.x.toFixed(1)} ${p.y.toFixed(1)}` : `L ${p.x.toFixed(1)} ${p.y.toFixed(1)}`))
    .join(' ');
  const areaPath = `${linePath} L ${w} ${h} L 0 ${h} Z`;
  const lastActive = [...points].reverse().find((p) => p.v > 0) ?? points[points.length - 1];

  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="w-[78px] h-[28px] shrink-0 overflow-visible" aria-hidden="true">
      <defs>
        <linearGradient id={`spark-${id}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={stroke} stopOpacity={hasSignal ? 0.28 : 0.06} />
          <stop offset="100%" stopColor={stroke} stopOpacity="0" />
        </linearGradient>
      </defs>
      <line
        x1="0"
        y1={h - padY}
        x2={w}
        y2={h - padY}
        stroke="var(--border-subtle)"
        strokeWidth="1"
        strokeDasharray="2 2"
      />
      {hasSignal && (
        <>
          <path d={areaPath} fill={`url(#spark-${id})`} />
          <path d={linePath} fill="none" stroke={stroke} strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
          <circle cx={lastActive.x} cy={lastActive.y} r="2.4" fill={stroke} />
        </>
      )}
    </svg>
  );
}

/**
 * Smooth spline area chart with diagonal hatch texture, draw-in motion,
 * pointer-following telemetry pill, and click-to-drill-down callback.
 */
function SmoothTrendChart({
  buckets,
  rangeKey,
  onPointClick,
}: {
  buckets: AnalyticsBucket[];
  rangeKey: string;
  onPointClick?: () => void;
}) {
  const { tx } = useI18n();
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  const reduced = useReducedMotion();

  const safeBuckets = useMemo(() => {
    if (buckets && buckets.length > 0) return buckets;
    return Array.from({ length: 12 }, (_, i) => ({
      label: `${String(i * 2).padStart(2, '0')}:00`,
      allow: 0,
      deny: 0,
      error: 0,
      total: 0,
    }));
  }, [buckets]);

  const maxVal = Math.max(...safeBuckets.map((b) => b.total), 1);
  const hasAny = safeBuckets.some((b) => b.total > 0);
  const w = 640;
  const h = 186;
  const padL = 8;
  const padR = 8;
  const padT = 18;
  const padB = 10;
  const innerW = w - padL - padR;
  const innerH = h - padT - padB;

  const pts = safeBuckets.map((b, i) => {
    const x = safeBuckets.length === 1 ? padL + innerW / 2 : padL + (i / (safeBuckets.length - 1)) * innerW;
    const y = padT + innerH - (b.total / maxVal) * innerH;
    return { x, y, b };
  });

  const curvePath = useMemo(() => {
    if (pts.length === 0) return '';
    if (pts.length === 1) return `M ${pts[0].x} ${pts[0].y}`;
    let d = `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`;
    for (let i = 0; i < pts.length - 1; i++) {
      const p0 = pts[i];
      const p1 = pts[i + 1];
      const cx = (p0.x + p1.x) / 2;
      d += ` C ${cx.toFixed(1)} ${p0.y.toFixed(1)}, ${cx.toFixed(1)} ${p1.y.toFixed(1)}, ${p1.x.toFixed(1)} ${p1.y.toFixed(1)}`;
    }
    return d;
  }, [pts]);

  const areaPath =
    pts.length > 1
      ? `${curvePath} L ${pts[pts.length - 1].x.toFixed(1)} ${(padT + innerH).toFixed(1)} L ${pts[0].x.toFixed(1)} ${(padT + innerH).toFixed(1)} Z`
      : '';

  const hovered = hoverIdx !== null ? pts[hoverIdx] : null;
  const hoveredLeftPct = hovered ? (hovered.x / w) * 100 : 0;
  const tooltipAlign =
    hoveredLeftPct < 18 ? 'translateX(0%)' : hoveredLeftPct > 82 ? 'translateX(-100%)' : 'translateX(-50%)';
  const midIdx = Math.floor(safeBuckets.length / 2);

  return (
    <div className="flex-1 min-h-[152px] flex flex-col justify-between gap-2">
      <div className="relative flex-1 min-h-[124px]" onMouseLeave={() => setHoverIdx(null)}>
        <AnimatePresence>
          {hovered && (
            <motion.div
              key="trend-tooltip"
              initial={{ opacity: 0, y: 4, scale: 0.96 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 3, scale: 0.97 }}
              transition={{ duration: 0.14, ease: EASE_OUT_EXPO }}
              style={{
                left: `${Math.min(98, Math.max(2, hoveredLeftPct))}%`,
                transform: tooltipAlign,
              }}
              className="pointer-events-none absolute top-0 z-20 inline-flex items-center gap-2.5 px-2.5 py-1 rounded-lg border border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/95 backdrop-blur-md shadow-md font-mono-num text-[11.5px] whitespace-nowrap transition-[left] duration-150 ease-out"
            >
              <span className="text-[var(--text-main)] font-medium">{hovered.b.label}</span>
              <span className="text-emerald-500">
                {tx('放行', 'Allow')} {hovered.b.allow}
              </span>
              {hovered.b.deny > 0 && (
                <span className="text-rose-400">
                  {tx('拦截', 'Deny')} {hovered.b.deny}
                </span>
              )}
              {hovered.b.error > 0 && (
                <span className="text-amber-500">
                  {tx('异常', 'Err')} {hovered.b.error}
                </span>
              )}
            </motion.div>
          )}
        </AnimatePresence>

        <svg viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" className="w-full h-full overflow-hidden">
          <defs>
            <linearGradient id="overview-trend-area" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--accent-primary)" stopOpacity={hasAny ? 0.22 : 0.04} />
              <stop offset="72%" stopColor="var(--accent-primary)" stopOpacity={hasAny ? 0.05 : 0.01} />
              <stop offset="100%" stopColor="var(--accent-primary)" stopOpacity="0" />
            </linearGradient>
            <pattern
              id="overview-trend-hatch"
              width="7"
              height="7"
              patternUnits="userSpaceOnUse"
              patternTransform="rotate(42)"
            >
              <line
                x1="0"
                y1="0"
                x2="0"
                y2="7"
                stroke="var(--accent-primary)"
                strokeWidth="1"
                strokeOpacity={hasAny ? 0.14 : 0}
              />
            </pattern>
            <linearGradient id="overview-crosshair-grad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--accent-primary)" stopOpacity="0.15" />
              <stop offset="50%" stopColor="var(--accent-primary)" stopOpacity="0.65" />
              <stop offset="100%" stopColor="var(--accent-primary)" stopOpacity="0.1" />
            </linearGradient>
          </defs>

          {[0, 0.5, 1].map((ratio, idx) => {
            const y = padT + innerH * ratio;
            return (
              <line
                key={idx}
                x1={padL}
                y1={y}
                x2={w - padR}
                y2={y}
                stroke="var(--border-subtle)"
                strokeWidth="1"
                vectorEffect="non-scaling-stroke"
                strokeDasharray={ratio === 1 ? undefined : '3 4'}
              />
            );
          })}

          {areaPath && (
            <>
              <motion.path
                key={`area-${rangeKey}`}
                d={areaPath}
                fill="url(#overview-trend-area)"
                initial={reduced ? false : { opacity: 0 }}
                animate={{ opacity: 1 }}
                transition={{ duration: 0.45, ease: EASE_OUT_EXPO }}
              />
              {hasAny && (
                <motion.path
                  key={`hatch-${rangeKey}`}
                  d={areaPath}
                  fill="url(#overview-trend-hatch)"
                  initial={reduced ? false : { opacity: 0 }}
                  animate={{ opacity: 1 }}
                  transition={{ duration: 0.55, ease: EASE_OUT_EXPO }}
                />
              )}
            </>
          )}

          {curvePath && (
            <motion.path
              key={`curve-${rangeKey}`}
              d={curvePath}
              fill="none"
              stroke="var(--accent-primary)"
              strokeWidth={hasAny ? '2' : '1.2'}
              vectorEffect="non-scaling-stroke"
              strokeLinecap="round"
              className={hasAny ? 'trend-line-glow' : undefined}
              initial={reduced ? false : { pathLength: 0, opacity: 0.35 }}
              animate={{ pathLength: 1, opacity: hasAny ? 0.96 : 0.35 }}
              transition={{ duration: 0.62, ease: EASE_OUT_EXPO }}
            />
          )}

          {hovered && (
            <line
              x1={hovered.x}
              y1={padT}
              x2={hovered.x}
              y2={padT + innerH}
              stroke="url(#overview-crosshair-grad)"
              strokeWidth="1.25"
              vectorEffect="non-scaling-stroke"
            />
          )}

          {pts.map((p, idx) => (
            <rect
              key={idx}
              x={p.x - innerW / Math.max(pts.length * 2, 1)}
              y={0}
              width={innerW / Math.max(pts.length, 1)}
              height={h}
              fill="transparent"
              className="cursor-pointer"
              onMouseEnter={() => setHoverIdx(idx)}
              onClick={onPointClick}
            />
          ))}
        </svg>

        {pts.map((p, idx) => {
          const isHovered = hoverIdx === idx;
          if (!(p.b.total > 0 || isHovered)) return null;
          const dotColor =
            p.b.deny > 0 ? 'var(--accent-rose)' : p.b.error > 0 ? 'var(--accent-amber)' : 'var(--accent-primary)';
          const leftPct = (p.x / w) * 100;
          const topPct = (p.y / h) * 100;
          return (
            <span
              key={idx}
              aria-hidden="true"
              style={{
                left: `${leftPct}%`,
                top: `${topPct}%`,
                borderColor: dotColor,
                boxShadow: isHovered ? `0 0 0 4px color-mix(in srgb, ${dotColor} 22%, transparent)` : undefined,
              }}
              className={`pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 rounded-full border-2 bg-[var(--bg-surface-solid)] transition-transform ${
                isHovered ? 'w-2.5 h-2.5 z-10' : 'w-2 h-2'
              }`}
            />
          );
        })}
      </div>

      <div className="shrink-0 flex items-center justify-between text-[11px] font-mono-num text-[var(--text-muted)] px-1">
        <span>{safeBuckets[0]?.label}</span>
        <span>{safeBuckets[midIdx]?.label}</span>
        <span>{safeBuckets[safeBuckets.length - 1]?.label}</span>
      </div>
    </div>
  );
}

export function OverviewPage({
  workspaceId,
  onNavigate,
}: {
  workspaceId: string;
  onNavigate: (tab: string) => void;
}) {
  const toast = useToast();
  const { locale, tx } = useI18n();
  const [viewTab, setViewTab] = useState<'live' | 'analytics'>('live');
  const [scope, setScope] = useState<'global' | 'workspace'>('global');
  const [data, setData] = useState<OverviewData | null>(null);
  const [liveLogs, setLiveLogs] = useState<AuditLog[]>([]);
  const [runtimeAgents, setRuntimeAgents] = useState<AgentRuntimeSummary[]>([]);
  const [exposure, setExposure] = useState<MCPExposureSummary | null>(null);
  const [environments, setEnvironments] = useState<ResolvedEnvironment[]>([]);

  const [range, setRange] = useState<'24h' | '7d' | '30d'>('24h');
  const [logFilter, setLogFilter] = useState<'all' | 'deny' | 'error'>('all');
  const [streamMode, setStreamMode] = useState<'grouped' | 'raw'>('grouped');
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({});
  const [rankTab, setRankTab] = useState<'tools' | 'targets'>('tools');
  const [analyticsRes, setAnalyticsRes] = useState<AnalyticsResponse | null>(null);
  const [selectedAudit, setSelectedAudit] = useState<AuditLog | null>(null);
  const [copiedEndpoint, setCopiedEndpoint] = useState(false);

  // Effective workspace scope: empty string means gateway-wide aggregation (works seamlessly with 0 workspaces)
  const effectiveWsId = scope === 'workspace' && workspaceId ? workspaceId : '';

  const loadOverview = useCallback(async () => {
    const [ov, agents, exp, envs] = await Promise.all([
      api.overview(effectiveWsId).catch(() => null),
      api.agentRuntime(effectiveWsId).catch(() => []),
      api.getMCPExposure().catch(() => null),
      api.listGlobalEnvironments().catch(() => []),
    ]);
    if (ov) {
      setData(ov);
      setLiveLogs(ov.recent_logs ?? []);
    }
    setRuntimeAgents(agents ?? []);
    setExposure(exp);
    setEnvironments(envs ?? []);
  }, [effectiveWsId]);

  const [freshLogIds, setFreshLogIds] = useState<Set<number>>(() => new Set());

  useEffect(() => {
    let alive = true;
    loadOverview();

    const es = new EventSource('/api/events');
    es.addEventListener('audit', (e) => {
      try {
        const parsed = JSON.parse((e as MessageEvent).data);
        const rec = parsed.payload as AuditLog;
        if (!rec) return;
        // Respect workspace scope when filtering live SSE events
        if (effectiveWsId && rec.workspace_id && rec.workspace_id !== 'global' && rec.workspace_id !== effectiveWsId) {
          return;
        }
        setLiveLogs((prev) => [rec, ...prev].slice(0, 30));
        setFreshLogIds((prev) => {
          const next = new Set(prev);
          next.add(rec.id);
          return next;
        });
        setTimeout(() => {
          if (!alive) return;
          setFreshLogIds((prev) => {
            if (!prev.has(rec.id)) return prev;
            const next = new Set(prev);
            next.delete(rec.id);
            return next;
          });
        }, 1200);
        setData((prev) =>
          prev
            ? {
                ...prev,
                audit_stats: {
                  ...prev.audit_stats,
                  total_today: prev.audit_stats.total_today + 1,
                  denied: prev.audit_stats.denied + (rec.status === 'deny' ? 1 : 0),
                },
              }
            : prev
        );
        api.agentRuntime(effectiveWsId).then((a) => alive && setRuntimeAgents(a)).catch(() => {});
      } catch {
        // ignore malformed SSE frame
      }
    });
    es.addEventListener('agent_connected', () => {
      api.agentRuntime(effectiveWsId).then((a) => alive && setRuntimeAgents(a)).catch(() => {});
    });

    return () => {
      alive = false;
      es.close();
    };
  }, [effectiveWsId, loadOverview]);

  useEffect(() => {
    let alive = true;
    api
      .analytics(effectiveWsId, range)
      .then((res) => {
        if (alive) setAnalyticsRes(res);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [effectiveWsId, range, liveLogs.length]);

  const mcpEndpoint = `${window.location.origin}/mcp`;

  const copyEndpoint = async () => {
    try {
      await navigator.clipboard.writeText(mcpEndpoint);
      setCopiedEndpoint(true);
      toast(tx('已复制 MCP 地址', 'MCP endpoint copied'));
      setTimeout(() => setCopiedEndpoint(false), 1600);
    } catch {
      toast(tx('复制失败', 'Copy failed'), 'err');
    }
  };

  const lockedEnvCount = useMemo(() => environments.filter((e) => e.read_only_locked).length, [environments]);
  const activeEnv = useMemo(
    () => environments.find((e) => e.is_active) || environments[0] || null,
    [environments]
  );

  const filteredLogs = useMemo(() => {
    if (logFilter === 'all') return liveLogs;
    return liveLogs.filter((l) => l.status === logFilter);
  }, [liveLogs, logFilter]);

  const groupedLogs = useMemo(() => groupActivityLogs(filteredLogs.slice(0, 28)), [filteredLogs]);

  if (!data) {
    return (
      <div className="flex-1 min-h-0 flex flex-col gap-3.5">
        <SkeletonBlock className="h-[64px]" />
        <SkeletonBlock className="h-[108px]" />
        <SkeletonBlock className="h-[42px]" />
        <div className="flex-1 grid grid-cols-1 xl:grid-cols-12 gap-4">
          <SkeletonBlock className="xl:col-span-7 h-full min-h-[340px]" />
          <SkeletonBlock className="xl:col-span-5 h-full min-h-[340px]" />
        </div>
      </div>
    );
  }

  const { counts, audit_stats: stats } = data;
  const ana = analyticsRes?.analytics;
  const cacheStats = analyticsRes?.cache_stats;
  const totalCacheOps = (cacheStats?.hits ?? 0) + (cacheStats?.misses ?? 0);
  const cacheHitRate = totalCacheOps > 0 ? Math.round(((cacheStats?.hits ?? 0) / totalCacheOps) * 100) : 0;
  const totalRangeCalls = ana?.total_calls ?? stats.total_today;
  const allowRate = ana && ana.total_calls > 0 ? Math.round((ana.allow_calls / ana.total_calls) * 100) : 100;
  const schemaSavePct =
    exposure && exposure.full_schema_tokens > 0
      ? Math.round((exposure.saved_schema_tokens / exposure.full_schema_tokens) * 100)
      : 0;
  const savedPayloadTokens = ana?.total_saved_tokens ?? 0;

  const latest = liveLogs[0] ?? null;
  const latestWire = extractWireBadge(latest?.privacy_summary);
  const onlineAgents = runtimeAgents.filter((a) => a.online);
  const activeAgentLabel =
    latest?.client_name || onlineAgents[0]?.client_name || runtimeAgents[0]?.client_name || tx('未接入', 'Idle');
  const decisionIsDeny = latest?.status === 'deny';
  const decisionIsErr = latest?.status === 'error';

  const beam1Color = decisionIsDeny ? 'var(--accent-rose)' : 'var(--accent-primary)';
  const beam2Color = decisionIsDeny
    ? 'var(--accent-rose)'
    : decisionIsErr
    ? 'var(--accent-amber)'
    : 'var(--accent-emerald)';

  const treemapItems = (ana?.tool_footprint ?? []).map((f) => ({
    id: f.tool_name,
    label: f.tool_name,
    category: f.category,
    calls: f.calls,
    tokens: f.est_tokens,
    bytes: f.bytes,
    avgLatencyMs: f.avg_latency_ms,
  }));

  const topTools = (ana?.top_tools ?? []).slice(0, 4);
  const maxToolCalls = Math.max(1, topTools[0]?.count ?? 1);

  const quickNavPills = [
    {
      id: 'databases',
      label: tx('数据库', 'Databases'),
      count: counts.sql + counts.redis,
      icon: Database,
      tone: 'text-sky-400',
      target: 'databases',
    },
    {
      id: 'search',
      label: tx('检索集群', 'Search'),
      count: counts.search ?? 0,
      icon: SearchIcon,
      tone: 'text-cyan-400',
      target: 'search',
    },
    {
      id: 'servers',
      label: tx('服务器', 'Servers'),
      count: counts.ssh,
      icon: ServerIcon,
      tone: 'text-emerald-400',
      target: 'servers',
    },
    {
      id: 'environments',
      label: tx('环境', 'Envs'),
      count: environments.length,
      icon: Sliders,
      tone: 'text-amber-400',
      target: 'environments',
    },
    {
      id: 'projects',
      label: tx('代码库', 'Repos'),
      count: counts.workspaces ?? 0,
      icon: FolderGit2,
      tone: 'text-indigo-400',
      target: 'projects',
    },
    {
      id: 'memory',
      label: tx('记忆会话', 'Memory'),
      count: null as number | null,
      icon: Brain,
      tone: 'text-teal-400',
      target: 'memory',
    },
    {
      id: 'tasks',
      label: tx('任务交接', 'Tasks'),
      count: null as number | null,
      icon: ListChecks,
      tone: 'text-violet-400',
      target: 'tasks',
    },
  ];

  const renderSingleLogRow = (log: AuditLog, nested = false) => {
    const wire = extractWireBadge(log.privacy_summary);
    const isFresh = freshLogIds.has(log.id);
    return (
      <motion.button
        key={log.id}
        layout="position"
        type="button"
        initial={{ opacity: 0, y: -8 }}
        animate={{ opacity: 1, y: 0 }}
        exit={{ opacity: 0, height: 0 }}
        transition={{ duration: 0.2, ease: EASE_OUT_EXPO }}
        onClick={() => setSelectedAudit(log)}
        className={`w-full text-left hover:bg-[var(--bg-hover)]/75 transition-colors duration-200 cursor-pointer space-y-1 ${
          nested ? 'pl-9 pr-5 py-2 bg-[var(--bg-subtle)]/35' : 'px-5 py-2.5'
        } ${isFresh ? 'bg-emerald-500/[0.07]' : ''}`}
      >
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 min-w-0">
            <span
              className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                log.status === 'allow'
                  ? 'bg-emerald-500'
                  : log.status === 'deny'
                  ? 'bg-rose-500'
                  : 'bg-amber-500'
              }`}
            />
            <span
              className={`font-code text-[12.5px] font-medium truncate ${
                log.status === 'deny' ? 'text-rose-400' : 'text-[var(--text-main)]'
              }`}
            >
              {log.tool_name}
            </span>
            {wire && (
              <span className={`px-1 py-0.2 rounded border font-code text-[9.5px] font-semibold shrink-0 ${wire.cls}`}>
                {wire.label}
              </span>
            )}
          </div>
          <div className="flex items-center gap-2 shrink-0 font-mono-num text-[11.5px]">
            {log.est_tokens ? <span className="text-[var(--text-muted)]">{fmtTokens(log.est_tokens)} tok</span> : null}
            {(log.saved_tokens ?? 0) > 0 ? (
              <span className="text-emerald-500">-{fmtTokens(log.saved_tokens!)}</span>
            ) : null}
            <span
              className={
                log.status === 'deny'
                  ? 'text-rose-400'
                  : log.latency_ms > 800
                  ? 'text-amber-500'
                  : 'text-[var(--text-sub)]'
              }
            >
              {log.latency_ms}ms
            </span>
          </div>
        </div>

        <div className="flex items-center justify-between gap-2 pl-3.5 text-[11.5px] text-[var(--text-muted)]">
          <span className="font-code truncate">{log.target || log.privacy_summary || '—'}</span>
          <span className="shrink-0 font-mono-num flex items-center gap-1.5">
            {log.client_name && <span className="max-w-[96px] truncate opacity-80">{log.client_name}</span>}
            <span>·</span>
            <span>{fmtRelativeTime(log.ts, locale)}</span>
          </span>
        </div>
      </motion.button>
    );
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden">
      <TopbarSlot
        context={
          <UnderlineTabs
            value={viewTab}
            onChange={setViewTab}
            items={[
              { id: 'live', label: tx('概览', 'Overview'), icon: <Activity className="w-3.5 h-3.5" /> },
              { id: 'analytics', label: tx('热力图与用量', 'Analytics'), icon: <BarChart3 className="w-3.5 h-3.5" /> },
            ]}
          />
        }
        actions={
          <div className="flex items-center gap-2">
            {workspaceId && (
              <div className="inline-flex items-center h-[30px] p-0.5 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]/80 text-[12px]">
                {([
                  { id: 'global', label: tx('全局', 'All') },
                  { id: 'workspace', label: tx('当前项目', 'Repo') },
                ] as const).map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    onClick={() => setScope(s.id)}
                    className={`relative px-2 py-0.5 rounded-md transition-colors cursor-pointer ${
                      scope === s.id
                        ? 'text-[var(--accent-primary)] font-semibold'
                        : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                    }`}
                  >
                    {scope === s.id && <SlidingPill layoutId="overview-scope-pill" className="bg-[var(--accent-soft)]" />}
                    <span className="relative z-10">{s.label}</span>
                  </button>
                ))}
              </div>
            )}

            <div className="inline-flex items-center h-[30px] p-0.5 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]/80 text-[12px] font-mono-num">
              {([
                { id: '24h', label: '24h' },
                { id: '7d', label: '7d' },
                { id: '30d', label: '30d' },
              ] as const).map((r) => (
                <button
                  key={r.id}
                  type="button"
                  onClick={() => setRange(r.id)}
                  className={`relative px-2 py-0.5 rounded-md transition-colors cursor-pointer ${
                    range === r.id
                      ? 'text-[var(--accent-primary)] font-semibold'
                      : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                  }`}
                >
                  {range === r.id && <SlidingPill layoutId="overview-range-pill" className="bg-[var(--accent-soft)]" />}
                  <span className="relative z-10">{r.label}</span>
                </button>
              ))}
            </div>
          </div>
        }
      />

      {viewTab === 'analytics' ? (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4 pb-4">
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-stretch">
            <GlassCard className="lg:col-span-7 p-5 flex flex-col justify-between gap-4">
              <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2">
                  <Activity className="w-4 h-4 text-[var(--accent-primary)]" />
                  <span className="text-[14.5px] font-semibold">
                    {tx(`调用趋势（${range}）`, `Call Trend (${range})`)}
                  </span>
                </div>
                <span className="text-[12px] font-mono-num text-[var(--text-muted)]">
                  {tx('共', 'Total')} {(ana?.total_calls ?? 0).toLocaleString()} · {tx('均值', 'Avg')}{' '}
                  {ana?.avg_latency_ms ?? 0}ms
                </span>
              </div>
              <StackedActivityChart buckets={ana?.buckets ?? []} height={164} />
              <div className="pt-2.5 border-t border-[var(--border-subtle)] flex items-center justify-between text-[12px] font-mono-num text-[var(--text-muted)]">
                <span>
                  {tx('放行', 'Allow')} {ana?.allow_calls ?? 0} · {tx('拦截', 'Deny')} {ana?.deny_calls ?? 0} ·{' '}
                  {tx('异常', 'Err')} {ana?.error_calls ?? 0}
                </span>
                <span>P95 {ana?.p95_latency_ms ?? 0}ms</span>
              </div>
            </GlassCard>

            <GlassCard className="lg:col-span-5 p-5 flex flex-col justify-between gap-4">
              <div className="space-y-3.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[14.5px] font-semibold">{tx('热点排行', 'Hotspots')}</span>
                  <SegmentedTabs
                    value={rankTab}
                    onChange={setRankTab}
                    items={[
                      { id: 'tools', label: tx('工具', 'Tools') },
                      { id: 'targets', label: tx('目标', 'Targets') },
                    ]}
                  />
                </div>
                {rankTab === 'tools' ? (
                  (ana?.top_tools ?? []).length === 0 ? (
                    <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">
                      {tx('暂无数据', 'No data yet')}
                    </div>
                  ) : (
                    <div className="space-y-1.5">
                      {(ana?.top_tools ?? []).slice(0, 6).map((t) => {
                        const maxC = Math.max(1, ana?.top_tools?.[0]?.count ?? 1);
                        const pct = Math.max(8, Math.round((t.count / maxC) * 100));
                        return (
                          <button
                            key={t.tool_name}
                            type="button"
                            onClick={() => onNavigate(toolToTab(t.tool_name))}
                            className="w-full text-left px-2 py-1.5 -mx-2 rounded-lg hover:bg-[var(--bg-hover)] space-y-1 transition-colors cursor-pointer group"
                          >
                            <div className="flex items-center justify-between text-[12.5px] font-mono-num">
                              <span className={`font-code font-medium ${CATEGORY_TEXT[t.category] ?? ''}`}>
                                {t.tool_name}
                              </span>
                              <span className="text-[var(--text-muted)] group-hover:text-[var(--text-main)]">
                                {t.count} · {t.avg_latency_ms}ms
                              </span>
                            </div>
                            <div className="h-1 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                              <motion.div
                                key={`${range}-${t.tool_name}`}
                                initial={{ scaleX: 0 }}
                                animate={{ scaleX: 1 }}
                                transition={{ duration: 0.45, ease: EASE_OUT_EXPO }}
                                className={`h-full rounded-full origin-left ${CATEGORY_COLOR[t.category] ?? 'bg-sky-400'}`}
                                style={{ width: `${pct}%` }}
                              />
                            </div>
                          </button>
                        );
                      })}
                    </div>
                  )
                ) : (ana?.top_targets ?? []).length === 0 ? (
                  <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">
                    {tx('暂无数据', 'No data yet')}
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    {(ana?.top_targets ?? []).slice(0, 6).map((t) => {
                      const maxC = Math.max(1, ana?.top_targets?.[0]?.count ?? 1);
                      const pct = Math.max(8, Math.round((t.count / maxC) * 100));
                      return (
                        <button
                          key={t.target}
                          type="button"
                          onClick={() => onNavigate(CATEGORY_TO_TAB[t.category] ?? 'access')}
                          className="w-full text-left px-2 py-1.5 -mx-2 rounded-lg hover:bg-[var(--bg-hover)] space-y-1 transition-colors cursor-pointer group"
                        >
                          <div className="flex items-center justify-between text-[12.5px] font-mono-num gap-2">
                            <span className={`truncate font-code font-medium ${CATEGORY_TEXT[t.category] ?? ''}`}>
                              {t.target}
                            </span>
                            <span className="text-[var(--text-muted)] shrink-0">{t.count}</span>
                          </div>
                          <div className="h-1 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                            <div
                              className={`h-full rounded-full ${CATEGORY_COLOR[t.category] ?? 'bg-sky-400'}`}
                              style={{ width: `${pct}%` }}
                            />
                          </div>
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
              {(ana?.by_token ?? []).length > 0 && (
                <div className="pt-2.5 border-t border-[var(--border-subtle)] flex flex-wrap gap-1.5 text-[11.5px] font-mono-num">
                  {(ana?.by_token ?? []).slice(0, 4).map((tk) => (
                    <button
                      key={tk.token_name}
                      type="button"
                      onClick={() => onNavigate('access:tokens')}
                      className="px-2 py-0.5 rounded-md bg-[var(--bg-subtle)] border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer transition-colors"
                    >
                      {tk.token_name} <span className="text-[var(--text-main)] ml-1">{tk.count}</span>
                    </button>
                  ))}
                </div>
              )}
            </GlassCard>
          </div>

          {treemapItems.length > 0 && (
            <GlassCard className="p-5 space-y-3.5">
              <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2 text-[14.5px] font-semibold">
                  <Layers className="w-4 h-4 text-sky-400" />
                  <span>{tx(`工具载荷分布（${range}）`, `Payload Footprint (${range})`)}</span>
                </div>
                <span className="text-[12px] font-mono-num text-[var(--text-muted)]">
                  {tx('Token 占比', 'Token share')}
                </span>
              </div>
              <PayloadTreemap items={treemapItems} onSelect={(it) => onNavigate(toolToTab(it.id))} />
            </GlassCard>
          )}

          <MCPAnalyticsView workspaceId={effectiveWsId} />
        </div>
      ) : (
        <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-y-auto xl:overflow-hidden pr-0.5">
          {/* =================================================================
              LAYER 1: 7:5 Aligned Dual Header Deck (Pipeline + Gateway Status)
              ================================================================= */}
          <div className="shrink-0 grid grid-cols-1 xl:grid-cols-12 gap-3.5 items-stretch">
            <div className="xl:col-span-7 relative telemetry-deck rounded-2xl border border-[var(--border-subtle)] shadow-[var(--card-shadow)] overflow-hidden flex items-center">
              <AmbientDeckOverlay />
              <div className="relative z-10 w-full px-4 py-2.5 flex items-center gap-1.5 min-w-0 flex-wrap sm:flex-nowrap">
                <button
                  type="button"
                  onClick={() => onNavigate('access')}
                  className="inline-flex items-center gap-2 px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-subtle)]/80 text-[12.5px] font-medium transition-colors cursor-pointer shrink-0"
                >
                  <span className="relative flex h-2 w-2 shrink-0">
                    {(onlineAgents.length > 0 || latest) && (
                      <span className="pulse-ring absolute inline-flex h-full w-full rounded-full bg-emerald-400" />
                    )}
                    <span
                      className={`relative inline-flex rounded-full h-2 w-2 ${
                        onlineAgents.length > 0 || latest ? 'bg-emerald-500' : 'bg-zinc-500'
                      }`}
                    />
                  </span>
                  <Bot className="w-3.5 h-3.5 text-[var(--text-sub)] shrink-0" />
                  <span className="max-w-[138px] truncate text-[var(--text-main)]">{activeAgentLabel}</span>
                </button>

                <OpticalBeam color={beam1Color} id="in" />

                <button
                  type="button"
                  onClick={() => onNavigate('extensions')}
                  title={tx('查看扩展工具池与外部 MCP', 'Open Extensions & Upstream MCP Pool')}
                  className="cyber-core-node inline-flex items-center gap-2 px-3 py-1.5 rounded-xl border border-[var(--accent-border)] hover:border-[var(--accent-primary)] bg-[var(--bg-surface-solid)] transition-colors cursor-pointer shrink-0"
                >
                  <BrandMark size={18} />
                  <span className="text-[12.5px] font-semibold tracking-tight text-[var(--text-main)]">
                    Devgent Core
                  </span>
                </button>

                <OpticalBeam color={beam2Color} delayed id="out" />

                {latest ? (
                  <motion.button
                    key={latest.id}
                    type="button"
                    initial={{ opacity: 0.65, x: -4 }}
                    animate={{ opacity: 1, x: 0 }}
                    transition={{ duration: 0.2, ease: EASE_OUT_EXPO }}
                    onClick={() => setSelectedAudit(latest)}
                    className={`min-w-0 inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border text-left transition-colors cursor-pointer ${
                      decisionIsDeny
                        ? 'border-rose-500/35 bg-rose-500/[0.06] hover:border-rose-400/60'
                        : 'border-[var(--border-subtle)] bg-[var(--bg-subtle)]/80 hover:border-[var(--border-bright)]'
                    }`}
                  >
                    <span
                      className={`w-2 h-2 rounded-full shrink-0 ${
                        decisionIsDeny ? 'bg-rose-500' : decisionIsErr ? 'bg-amber-400' : 'bg-emerald-500'
                      }`}
                    />
                    <span
                      className={`font-code text-[12.5px] font-medium shrink-0 ${
                        decisionIsDeny
                          ? 'text-rose-500'
                          : decisionIsErr
                          ? 'text-amber-500'
                          : 'text-[var(--text-main)]'
                      }`}
                    >
                      {latest.tool_name}
                    </span>
                    {latestWire && (
                      <span
                        className={`px-1 py-0.2 rounded border font-code text-[9.5px] font-semibold shrink-0 ${latestWire.cls}`}
                      >
                        {latestWire.label}
                      </span>
                    )}
                    <span className="text-[11.5px] font-mono-num text-[var(--text-muted)] shrink-0">
                      {latest.latency_ms}ms
                    </span>
                    <ArrowUpRight className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                  </motion.button>
                ) : (
                  <button
                    type="button"
                    onClick={() => onNavigate('access')}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-dashed border-[var(--border-bright)] bg-[var(--bg-subtle)]/65 text-[12.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] hover:border-[var(--accent-primary)] transition-colors cursor-pointer shrink-0"
                  >
                    <span>{tx('待命 · 接入客户端', 'Ready · Link Client')}</span>
                    <ArrowUpRight className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
                  </button>
                )}
              </div>
            </div>

            <div className="xl:col-span-5 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] px-4 py-2.5 flex items-center justify-between gap-3 min-w-0">
              <div className="min-w-0 space-y-0.5">
                <div className="flex items-center gap-1.5 min-w-0">
                  <button
                    type="button"
                    onClick={copyEndpoint}
                    title={tx('复制 MCP 地址', 'Copy MCP endpoint')}
                    className="inline-flex items-center gap-1.5 font-code text-[12.5px] font-medium text-[var(--text-main)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer truncate"
                  >
                    <span className="truncate">{window.location.host}/mcp</span>
                    <MorphCopyIcon
                      copied={copiedEndpoint}
                      className="w-3 h-3 text-[var(--text-muted)]"
                      checkClassName="text-emerald-500"
                    />
                  </button>
                  <span className="px-1.5 py-0.2 rounded bg-[var(--accent-soft)] font-code text-[10px] font-medium text-[var(--accent-primary)] shrink-0">
                    AES-256
                  </span>
                </div>
                <div className="flex items-center gap-1.5 text-[11.5px] text-[var(--text-muted)] truncate">
                  {activeEnv && (
                    <>
                      <button
                        type="button"
                        onClick={() => onNavigate('environments')}
                        className="inline-flex items-center gap-1 hover:text-[var(--text-main)] transition-colors cursor-pointer truncate"
                      >
                        <span
                          className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                            activeEnv.read_only_locked ? 'bg-amber-400' : 'bg-emerald-500'
                          }`}
                        />
                        <span className="truncate">{activeEnv.name}</span>
                      </button>
                      <span>·</span>
                    </>
                  )}
                  <button
                    type="button"
                    onClick={() => onNavigate('access')}
                    className="hover:text-[var(--text-main)] transition-colors cursor-pointer shrink-0 font-mono-num"
                  >
                    {onlineAgents.length > 0
                      ? tx(`${onlineAgents.length} 客户端在线`, `${onlineAgents.length} online`)
                      : tx(`${runtimeAgents.length} 已接入客户端`, `${runtimeAgents.length} linked`)}
                  </button>
                </div>
              </div>

              {exposure && (
                <button
                  type="button"
                  onClick={() => onNavigate('access')}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-subtle)]/80 text-[12px] transition-colors cursor-pointer shrink-0"
                >
                  <Zap className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />
                  <span className="font-medium text-[var(--text-main)]">{EXPOSURE_MODE_LABEL[exposure.mode][locale]}</span>
                  <span className="font-mono-num text-[var(--text-muted)]">
                    {exposure.exposed_count}/{exposure.total_available}
                  </span>
                  {schemaSavePct > 0 && (
                    <span className="px-1.5 py-0.2 rounded bg-emerald-500/12 text-emerald-500 font-mono-num text-[11px] font-semibold">
                      -{schemaSavePct}%
                    </span>
                  )}
                </button>
              )}
            </div>
          </div>

          {/* =================================================================
              LAYER 2: Unified 4-Column Interactive Telemetry Rail (All Clickable)
              ================================================================= */}
          <div className="shrink-0 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 divide-y sm:divide-y-0 sm:divide-x divide-[var(--border-subtle)] overflow-hidden">
            {/* KPI 1: Calls -> Audit Log */}
            <SpotlightSurface
              role="button"
              tabIndex={0}
              onClick={() => onNavigate('access:audit')}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  onNavigate('access:audit');
                }
              }}
              className="group px-5 py-3.5 flex flex-col justify-between gap-2 text-left cursor-pointer hover:bg-[var(--bg-hover)]/45 transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent-primary)]/40"
            >
              <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                <span className="inline-flex items-center gap-1 group-hover:text-[var(--text-main)] transition-colors">
                  <span>{tx(`MCP 调用（${range}）`, `MCP Calls (${range})`)}</span>
                  <ArrowUpRight className="w-3 h-3 opacity-0 -translate-y-0.5 group-hover:opacity-80 group-hover:translate-y-0 transition-all text-[var(--accent-primary)]" />
                </span>
                <span className="font-mono-num text-emerald-500 font-medium">
                  {tx('放行', 'Allow')} <AnimatedNumber value={allowRate} />%
                </span>
              </div>
              <div className="flex items-end justify-between gap-2">
                <div className="text-[26px] font-semibold font-mono-num tracking-[-0.03em] leading-none text-[var(--text-main)]">
                  <AnimatedNumber value={totalRangeCalls} />
                </div>
                <MicroSparkline buckets={ana?.buckets ?? []} stroke="var(--accent-primary)" id="calls" />
              </div>
              <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <span>
                  {tx('今日', 'Today')} <AnimatedNumber value={stats.total_today} />
                </span>
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    if ((ana?.error_calls ?? 0) > 0) {
                      setLogFilter('error');
                    } else {
                      onNavigate('access:audit');
                    }
                  }}
                  className="hover:underline cursor-pointer"
                >
                  {(ana?.error_calls ?? 0) > 0 ? (
                    <span className="text-amber-500 font-medium">
                      {ana?.error_calls} {tx('异常', 'err')}
                    </span>
                  ) : (
                    tx('0 异常', '0 err')
                  )}
                </button>
              </div>
            </SpotlightSurface>

            {/* KPI 2: Payload & Token Savings -> Analytics */}
            <SpotlightSurface
              role="button"
              tabIndex={0}
              onClick={() => setViewTab('analytics')}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  setViewTab('analytics');
                }
              }}
              className="group px-5 py-3.5 flex flex-col justify-between gap-2 text-left cursor-pointer hover:bg-[var(--bg-hover)]/45 transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent-primary)]/40"
            >
              <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                <span className="inline-flex items-center gap-1 group-hover:text-[var(--text-main)] transition-colors">
                  <span>{tx('上下文载荷', 'Context Payload')}</span>
                  <ArrowUpRight className="w-3 h-3 opacity-0 -translate-y-0.5 group-hover:opacity-80 group-hover:translate-y-0 transition-all text-[var(--accent-primary)]" />
                </span>
                <span className="font-mono-num text-emerald-500 font-medium">
                  {savedPayloadTokens > 0
                    ? `${tx('已省', 'Saved')} ${fmtTokens(savedPayloadTokens)}`
                    : schemaSavePct > 0
                    ? `Schema -${schemaSavePct}%`
                    : `${((ana?.total_bytes ?? 0) / 1024).toFixed(1)} KB`}
                </span>
              </div>
              <div className="flex items-end justify-between gap-2">
                <div className="text-[26px] font-semibold font-mono-num tracking-[-0.03em] leading-none text-[var(--text-main)]">
                  <AnimatedNumber value={ana?.total_est_tokens ?? 0} format={fmtTokens} />
                  <span className="text-[12.5px] font-normal text-[var(--text-muted)] ml-1">tok</span>
                </div>
                <span className="px-1.5 py-0.5 rounded-md bg-emerald-500/10 border border-emerald-500/20 font-code text-[10px] text-emerald-500">
                  TOON · 304
                </span>
              </div>
              <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    onNavigate('access');
                  }}
                  className="hover:text-[var(--text-main)] transition-colors cursor-pointer"
                >
                  Schema {exposure ? fmtTokens(exposure.est_schema_tokens) : '—'}
                </button>
                <span className="font-sans text-[var(--accent-primary)] group-hover:underline">
                  {tx('明细 →', 'Details →')}
                </span>
              </div>
            </SpotlightSurface>

            {/* KPI 3: Latency & Cache -> Analytics */}
            <SpotlightSurface
              role="button"
              tabIndex={0}
              onClick={() => setViewTab('analytics')}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  setViewTab('analytics');
                }
              }}
              className="group px-5 py-3.5 flex flex-col justify-between gap-2 text-left cursor-pointer hover:bg-[var(--bg-hover)]/45 transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent-primary)]/40"
            >
              <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                <span className="inline-flex items-center gap-1 group-hover:text-[var(--text-main)] transition-colors">
                  <span>{tx('P95 延迟', 'P95 Latency')}</span>
                  <ArrowUpRight className="w-3 h-3 opacity-0 -translate-y-0.5 group-hover:opacity-80 group-hover:translate-y-0 transition-all text-[var(--accent-primary)]" />
                </span>
                <span className="font-mono-num text-sky-400 font-medium">
                  {tx('缓存', 'Cache')} {totalCacheOps > 0 ? `${cacheHitRate}%` : '—'}
                </span>
              </div>
              <div className="flex items-end justify-between gap-2">
                <div className="text-[26px] font-semibold font-mono-num tracking-[-0.03em] leading-none text-[var(--text-main)]">
                  <AnimatedNumber value={ana?.p95_latency_ms ?? 0} />
                  <span className="text-[12.5px] font-normal text-[var(--text-muted)] ml-1">ms</span>
                </div>
                <div
                  className="flex items-center gap-[3px] pb-1"
                  title={`${tx('缓存命中率', 'Cache hit rate')} ${cacheHitRate}%`}
                >
                  {Array.from({ length: 8 }).map((_, idx) => {
                    const filled = totalCacheOps > 0 && idx < Math.round((cacheHitRate / 100) * 8);
                    return (
                      <span
                        key={idx}
                        className={`w-[5px] h-3.5 rounded-[2px] transition-colors ${
                          filled ? 'bg-emerald-500/85' : 'bg-[var(--border-subtle)]'
                        }`}
                      />
                    );
                  })}
                </div>
              </div>
              <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <span>
                  {tx('均值', 'Avg')} <AnimatedNumber value={ana?.avg_latency_ms ?? 0} /> ms
                </span>
                <span>
                  {tx('命中', 'Hits')} <AnimatedNumber value={cacheStats?.hits ?? 0} />
                </span>
              </div>
            </SpotlightSurface>

            {/* KPI 4: Policy & Safety -> Audit / Envs / Tokens */}
            <SpotlightSurface
              role="button"
              tabIndex={0}
              onClick={() => onNavigate('access:audit')}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  onNavigate('access:audit');
                }
              }}
              className="group px-5 py-3.5 flex flex-col justify-between gap-2 text-left cursor-pointer hover:bg-[var(--bg-hover)]/45 transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent-primary)]/40"
            >
              <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                <span className="inline-flex items-center gap-1 group-hover:text-[var(--text-main)] transition-colors">
                  <span>{tx('安全策略', 'Policy & Safety')}</span>
                  <ArrowUpRight className="w-3 h-3 opacity-0 -translate-y-0.5 group-hover:opacity-80 group-hover:translate-y-0 transition-all text-[var(--accent-primary)]" />
                </span>
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    if ((ana?.deny_calls ?? 0) > 0) setLogFilter('deny');
                    else onNavigate('access:audit');
                  }}
                  className={`font-mono-num font-medium hover:underline cursor-pointer ${
                    (ana?.deny_calls ?? 0) > 0 ? 'text-rose-400' : 'text-emerald-500'
                  }`}
                >
                  {(ana?.deny_calls ?? 0) > 0
                    ? `${ana?.deny_calls} ${tx('拦截', 'denied')}`
                    : tx('0 拦截', '0 denied')}
                </button>
              </div>
              <div className="flex items-end justify-between gap-2">
                <div className="text-[26px] font-semibold font-mono-num tracking-[-0.03em] leading-none text-[var(--text-main)]">
                  <AnimatedNumber value={ana?.masked_hits ?? 0} />
                  <span className="text-[12.5px] font-normal text-[var(--text-muted)] ml-1">{tx('脱敏', 'masked')}</span>
                </div>
                <ShieldCheck
                  className={`w-5 h-5 shrink-0 mb-0.5 ${
                    lockedEnvCount > 0 ? 'text-amber-500' : 'text-emerald-500/80'
                  }`}
                />
              </div>
              <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    onNavigate('environments');
                  }}
                  className="hover:text-[var(--text-main)] transition-colors cursor-pointer"
                >
                  {tx('只读环境', 'RO Envs')} {lockedEnvCount}
                </button>
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    onNavigate('access:tokens');
                  }}
                  className="hover:text-[var(--text-main)] transition-colors cursor-pointer"
                >
                  {tx('令牌', 'Tokens')} {counts.active_tokens}
                </button>
              </div>
            </SpotlightSurface>
          </div>

          {/* =================================================================
              LAYER 2.5: Compact Resource & Module Quick-Jump Dock
              ================================================================= */}
          <div className="shrink-0 flex items-center gap-2 overflow-x-auto no-scrollbar py-0.5">
            {quickNavPills.map((item) => {
              const Icon = item.icon;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => onNavigate(item.target)}
                  className="group shrink-0 flex-1 min-w-[116px] h-[38px] px-3 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-hover)]/55 shadow-[var(--card-shadow)] flex items-center justify-between gap-2 transition-all cursor-pointer"
                >
                  <span className="inline-flex items-center gap-2 min-w-0">
                    <Icon className={`w-3.5 h-3.5 shrink-0 ${item.tone}`} />
                    <span className="text-[12.5px] font-medium text-[var(--text-sub)] group-hover:text-[var(--text-main)] truncate transition-colors">
                      {item.label}
                    </span>
                  </span>
                  <span className="inline-flex items-center gap-1 shrink-0">
                    {item.count !== null && (
                      <span className="font-mono-num text-[12px] font-semibold text-[var(--text-main)]">
                        {item.count}
                      </span>
                    )}
                    <ArrowUpRight className="w-3 h-3 text-[var(--text-muted)] group-hover:text-[var(--accent-primary)] transition-colors" />
                  </span>
                </button>
              );
            })}
          </div>

          {/* =================================================================
              LAYER 3: Balanced 7:5 Full-Height Operational Split
              ================================================================= */}
          <div className="flex-1 min-h-0 grid grid-cols-1 xl:grid-cols-12 gap-3.5 items-stretch">
            {/* LEFT CARD (7 cols): Smooth Trend + Compact Tools & Clients */}
            <div className="xl:col-span-7 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] flex flex-col overflow-hidden min-h-[340px]">
              <div className="px-5 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-3 shrink-0">
                <div className="flex items-center gap-2.5 min-w-0">
                  <Activity className="w-4 h-4 text-[var(--accent-primary)] shrink-0" />
                  <span className="text-[14px] font-semibold text-[var(--text-main)] shrink-0">
                    {tx('调用趋势', 'Call Trend')}
                  </span>
                  <span className="font-mono-num text-[12px] text-[var(--text-muted)] truncate">
                    {tx('放行', 'Allow')} {ana?.allow_calls ?? 0} · {tx('拦截', 'Deny')} {ana?.deny_calls ?? 0} ·{' '}
                    {tx('异常', 'Err')} {ana?.error_calls ?? 0}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setViewTab('analytics')}
                  className="text-[12px] text-[var(--text-muted)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer shrink-0"
                >
                  {tx('热力图 →', 'Heatmap →')}
                </button>
              </div>

              <div className="flex-1 min-h-0 px-5 pt-3.5 pb-2.5 flex flex-col">
                <SmoothTrendChart
                  buckets={ana?.buckets ?? []}
                  rangeKey={`${range}-${effectiveWsId || 'global'}`}
                  onPointClick={() => setViewTab('analytics')}
                />
              </div>

              <div className="shrink-0 border-t border-[var(--border-subtle)] bg-[var(--bg-subtle)]/25 px-5 py-3.5 grid grid-cols-1 md:grid-cols-12 gap-5">
                <div className="md:col-span-7 space-y-2">
                  <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                    <span className="font-medium text-[var(--text-sub)]">{tx('高频工具', 'Top Tools')}</span>
                    <button
                      type="button"
                      onClick={() => setViewTab('analytics')}
                      className="hover:text-[var(--accent-primary)] transition-colors cursor-pointer"
                    >
                      {tx('排行 →', 'Rank →')}
                    </button>
                  </div>

                  {topTools.length === 0 ? (
                    <div className="text-[12px] text-[var(--text-muted)] py-2.5">{tx('暂无数据', 'No data yet')}</div>
                  ) : (
                    <div className="space-y-2">
                      {topTools.map((t) => {
                        const pct = Math.max(8, Math.round((t.count / maxToolCalls) * 100));
                        return (
                          <button
                            key={t.tool_name}
                            type="button"
                            onClick={() => onNavigate(toolToTab(t.tool_name))}
                            className="w-full text-left group space-y-1 cursor-pointer"
                          >
                            <div className="flex items-center justify-between text-[12px] font-mono-num">
                              <span className={`font-code font-medium group-hover:underline ${CATEGORY_TEXT[t.category] ?? ''}`}>
                                {t.tool_name}
                              </span>
                              <span className="text-[var(--text-muted)] group-hover:text-[var(--text-main)]">
                                {t.count} · {t.avg_latency_ms}ms
                              </span>
                            </div>
                            <div className="h-1 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                              <motion.div
                                key={`${range}-${t.tool_name}`}
                                initial={{ scaleX: 0 }}
                                animate={{ scaleX: 1 }}
                                transition={{ duration: 0.45, ease: EASE_OUT_EXPO }}
                                className={`h-full rounded-full origin-left ${CATEGORY_COLOR[t.category] ?? 'bg-sky-400'}`}
                                style={{ width: `${pct}%` }}
                              />
                            </div>
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>

                <div className="md:col-span-5 md:border-l md:border-[var(--border-subtle)] md:pl-5 space-y-2">
                  <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                    <span className="font-medium text-[var(--text-sub)]">{tx('客户端', 'Clients')}</span>
                    <button
                      type="button"
                      onClick={() => onNavigate('access')}
                      className="hover:text-[var(--accent-primary)] transition-colors cursor-pointer"
                    >
                      {tx('接入 →', 'Link →')}
                    </button>
                  </div>

                  {runtimeAgents.length === 0 ? (
                    <button
                      type="button"
                      onClick={() => onNavigate('access')}
                      className="w-full text-left text-[12px] text-[var(--text-muted)] hover:text-[var(--accent-primary)] py-2.5 transition-colors cursor-pointer"
                    >
                      {tx('暂无接入 · 去连接客户端 →', 'No clients · Link one →')}
                    </button>
                  ) : (
                    <div className="space-y-1">
                      {runtimeAgents.slice(0, 4).map((ag) => (
                        <button
                          key={`${ag.client_name}-${ag.token_name}`}
                          type="button"
                          onClick={() => onNavigate('access')}
                          className="w-full px-2 py-1.5 -mx-2 rounded-lg hover:bg-[var(--bg-hover)] flex items-center justify-between gap-2 text-[12px] transition-colors cursor-pointer"
                        >
                          <span className="min-w-0 flex items-center gap-2">
                            <span
                              className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                                ag.online ? 'bg-emerald-500' : 'bg-[var(--text-muted)]/45'
                              }`}
                            />
                            <span className="font-code text-[var(--text-main)] truncate">{ag.client_name}</span>
                          </span>
                          <span className="font-mono-num text-[11px] text-[var(--text-muted)] shrink-0">
                            {ag.calls} · {fmtTokens(ag.est_tokens)}
                          </span>
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              </div>
            </div>

            {/* RIGHT CARD (5 cols): Full-Height Live Activity Stream with Session Burst Grouping */}
            <div className="xl:col-span-5 relative rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] flex flex-col min-h-[340px] overflow-hidden">
              <div className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 shrink-0">
                <div className="flex items-center gap-2 min-w-0">
                  <span className="relative flex h-2 w-2 shrink-0">
                    <span className="pulse-ring absolute inline-flex h-full w-full rounded-full bg-emerald-400" />
                    <span className="relative inline-flex rounded-full h-2 w-2 bg-emerald-500" />
                  </span>
                  <span className="text-[14px] font-semibold text-[var(--text-main)] truncate">
                    {tx('实时调用', 'Live Activity')}
                  </span>
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-[11px]">
                    {([
                      { id: 'all', label: tx('全部', 'All') },
                      { id: 'deny', label: tx('拦截', 'Deny') },
                      { id: 'error', label: tx('异常', 'Err') },
                    ] as const).map((f) => (
                      <button
                        key={f.id}
                        type="button"
                        onClick={() => setLogFilter(f.id)}
                        className={`relative px-1.5 py-0.5 rounded-md transition-colors cursor-pointer ${
                          logFilter === f.id
                            ? 'text-[var(--text-main)] font-medium'
                            : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                        }`}
                      >
                        {logFilter === f.id && (
                          <SlidingPill layoutId="overview-logfilter-pill" className="bg-[var(--bg-surface-solid)] shadow-xs" />
                        )}
                        <span className="relative z-10">{f.label}</span>
                      </button>
                    ))}
                  </div>

                  <button
                    type="button"
                    onClick={() => setStreamMode((m) => (m === 'grouped' ? 'raw' : 'grouped'))}
                    title={tx('切换聚合/明细视图', 'Toggle grouped or raw stream')}
                    className="px-1.5 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-subtle)] text-[11px] text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
                  >
                    {streamMode === 'grouped' ? tx('聚合', 'Grouped') : tx('明细', 'Raw')}
                  </button>

                  <button
                    type="button"
                    onClick={() => onNavigate('access:audit')}
                    className="text-[12px] text-[var(--text-muted)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer"
                  >
                    {tx('全部 →', 'All →')}
                  </button>
                </div>
              </div>

              {filteredLogs.length === 0 ? (
                <div className="flex-1 flex flex-col items-center justify-center gap-2 py-10 text-center">
                  <span className="text-[12.5px] text-[var(--text-muted)]">
                    {tx('暂无调用记录', 'No activity yet')}
                  </span>
                  {logFilter === 'all' ? (
                    <button
                      type="button"
                      onClick={() => onNavigate('access')}
                      className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                    >
                      {tx('前往接入客户端 →', 'Link an Agent client →')}
                    </button>
                  ) : (
                    <button
                      type="button"
                      onClick={() => setLogFilter('all')}
                      className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                    >
                      {tx('查看全部记录', 'Show all logs')}
                    </button>
                  )}
                </div>
              ) : (
                <div className="relative flex-1 min-h-0">
                  <div className="xl:absolute xl:inset-0 overflow-y-auto divide-y divide-[var(--border-subtle)]/75 max-h-[520px] xl:max-h-none pb-5">
                    <AnimatePresence initial={false}>
                      {streamMode === 'raw'
                        ? filteredLogs.slice(0, 24).map((log) => renderSingleLogRow(log))
                        : groupedLogs.map((grp) => {
                            if (grp.items.length === 1) {
                              return renderSingleLogRow(grp.lead);
                            }
                            const open = Boolean(expandedGroups[grp.key]);
                            return (
                              <div key={grp.key} className="divide-y divide-[var(--border-subtle)]/50">
                                <button
                                  type="button"
                                  onClick={() =>
                                    setExpandedGroups((prev) => ({ ...prev, [grp.key]: !prev[grp.key] }))
                                  }
                                  className="w-full px-5 py-2.5 text-left hover:bg-[var(--bg-hover)]/75 transition-colors cursor-pointer space-y-1"
                                >
                                  <div className="flex items-center justify-between gap-2">
                                    <div className="flex items-center gap-2 min-w-0">
                                      {open ? (
                                        <ChevronDown className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                                      ) : (
                                        <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                                      )}
                                      <span className="font-code text-[12.5px] font-medium text-[var(--text-main)] truncate">
                                        {grp.lead.tool_name}
                                      </span>
                                      <span className="px-1.5 py-0.2 rounded-md bg-[var(--accent-soft)] text-[var(--accent-primary)] font-mono-num text-[10.5px] font-semibold shrink-0">
                                        ×{grp.items.length}
                                      </span>
                                    </div>
                                    <div className="flex items-center gap-2 shrink-0 font-mono-num text-[11.5px]">
                                      {grp.totalTokens > 0 && (
                                        <span className="text-[var(--text-muted)]">{fmtTokens(grp.totalTokens)} tok</span>
                                      )}
                                      {grp.totalSaved > 0 && (
                                        <span className="text-emerald-500">-{fmtTokens(grp.totalSaved)}</span>
                                      )}
                                      <span className="text-[var(--text-sub)]">{grp.avgLatencyMs}ms</span>
                                    </div>
                                  </div>
                                  <div className="flex items-center justify-between gap-2 pl-5.5 text-[11.5px] text-[var(--text-muted)]">
                                    <span className="font-code truncate">
                                      {grp.lead.target || grp.lead.privacy_summary || tx('连续放行', 'All allowed')}
                                    </span>
                                    <span className="shrink-0 font-mono-num flex items-center gap-1.5">
                                      {grp.lead.client_name && (
                                        <span className="max-w-[96px] truncate opacity-80">{grp.lead.client_name}</span>
                                      )}
                                      <span>·</span>
                                      <span>{fmtRelativeTime(grp.lead.ts, locale)}</span>
                                    </span>
                                  </div>
                                </button>
                                {open && grp.items.map((child) => renderSingleLogRow(child, true))}
                              </div>
                            );
                          })}
                    </AnimatePresence>
                  </div>
                  <div
                    aria-hidden="true"
                    className="pointer-events-none absolute inset-x-0 bottom-0 h-6 bg-gradient-to-t from-[var(--bg-surface-solid)] to-transparent"
                  />
                </div>
              )}
            </div>
          </div>

          {/* Audit Detail Drill-Down Drawer */}
          <SlideDrawer
            open={Boolean(selectedAudit)}
            title={
              selectedAudit
                ? `${tx('调用详情', 'Call Detail')} · ${selectedAudit.tool_name}`
                : tx('调用详情', 'Call Detail')
            }
            onClose={() => setSelectedAudit(null)}
            footer={
              selectedAudit && (
                <div className="flex items-center justify-between">
                  <button
                    type="button"
                    onClick={() => setSelectedAudit(null)}
                    className="px-4 py-2 rounded-xl text-[13.5px] text-[var(--text-muted)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
                  >
                    {tx('关闭', 'Close')}
                  </button>
                  <PrimaryButton
                    onClick={() => {
                      const dest = toolToTab(selectedAudit.tool_name);
                      setSelectedAudit(null);
                      onNavigate(dest);
                    }}
                  >
                    {tx('前往对应模块 →', 'Open Module →')}
                  </PrimaryButton>
                </div>
              )
            }
          >
            {selectedAudit && (
              <div className="space-y-4 font-mono-num text-[13px]">
                <div className="grid grid-cols-3 gap-3">
                  <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
                    <div className="text-[11.5px] text-[var(--text-muted)]">{tx('状态', 'Status')}</div>
                    <div
                      className={`mt-1 font-semibold uppercase ${
                        selectedAudit.status === 'allow'
                          ? 'text-emerald-400'
                          : selectedAudit.status === 'deny'
                          ? 'text-rose-400'
                          : 'text-amber-400'
                      }`}
                    >
                      {selectedAudit.status}
                    </div>
                  </div>
                  <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
                    <div className="text-[11.5px] text-[var(--text-muted)]">{tx('耗时', 'Latency')}</div>
                    <div className="mt-1 font-semibold text-sky-400">{selectedAudit.latency_ms} ms</div>
                  </div>
                  <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
                    <div className="text-[11.5px] text-[var(--text-muted)]">{tx('载荷', 'Payload')}</div>
                    <div className="mt-1 font-semibold text-indigo-400">
                      {fmtTokens(selectedAudit.est_tokens ?? 0)} tok
                    </div>
                  </div>
                </div>
                <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">{tx('客户端', 'Client')}</span>
                    <span className="text-sky-400">
                      {selectedAudit.client_name || '—'}
                      {selectedAudit.client_version ? ` v${selectedAudit.client_version}` : ''}
                    </span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">Token</span>
                    <span>{selectedAudit.token_name}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">{tx('时间', 'Time')}</span>
                    <span>{selectedAudit.ts.replace('T', ' ').slice(0, 19)}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">{tx('工具', 'Tool')}</span>
                    <span className="font-code text-[var(--accent-cyan)]">{selectedAudit.tool_name}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">{tx('目标', 'Target')}</span>
                    <span className="font-code truncate">{selectedAudit.target || '—'}</span>
                  </div>
                </div>
                {(selectedAudit.decision_steps?.length ?? 0) > 0 && (
                  <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
                    <div className="text-[11.5px] text-[var(--text-muted)]">{tx('策略校验', 'Policy Trace')}</div>
                    {selectedAudit.decision_steps!.map((st, idx) => (
                      <div key={idx} className="text-[12.5px] leading-relaxed text-[var(--text-main)]">
                        {idx + 1}. {st}
                      </div>
                    ))}
                  </div>
                )}
                <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-1.5">
                  <div className="text-[11.5px] text-[var(--text-muted)]">{tx('摘要', 'Summary')}</div>
                  <div className="text-[var(--text-main)] break-all leading-relaxed">
                    {selectedAudit.privacy_summary || '—'}
                  </div>
                </div>
                {(selectedAudit.args_preview || selectedAudit.response_preview) && (
                  <>
                    <PayloadPreviewBlock title={tx('入参', 'Arguments')} content={selectedAudit.args_preview} maxHeight="max-h-40" />
                    <PayloadPreviewBlock
                      title={tx('返回', 'Response')}
                      content={selectedAudit.response_preview}
                      maxHeight="max-h-60"
                    />
                  </>
                )}
              </div>
            )}
          </SlideDrawer>
        </div>
      )}
    </div>
  );
}
