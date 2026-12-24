import { TopbarSlot, UnderlineTabs } from '../components/WorkbenchChrome';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import {
  Activity,
  ArrowUpRight,
  BarChart3,
  Bot,
  Layers,
  ShieldCheck,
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
  if (toolName.startsWith('repo_') || toolName.startsWith('code_') || toolName.startsWith('project_')) return 'code';
  if (toolName.startsWith('db_') || toolName.startsWith('redis_') || toolName === 'db') return 'databases';
  if (toolName.startsWith('search_') || toolName === 'search') return 'search';
  if (toolName.startsWith('ssh_') || toolName.startsWith('docker_') || toolName === 'ops') return 'servers';
  if (toolName.startsWith('env_')) return 'environments';
  if (toolName.startsWith('task_')) return 'tasks';
  return 'access';
}

function fmtTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return `${n}`;
}

function fmtRelativeTime(ts: string): string {
  const t = Date.parse(ts);
  if (Number.isNaN(t)) return ts.slice(11, 16);
  const diffSec = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (diffSec < 45) return '刚刚';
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

        {/* Top arc: Request (Agent -> Core -> Tool) */}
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

        {/* Bottom arc: Response (Tool -> Core -> Agent) */}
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
 * EvilCharts-inspired smooth spline area chart with subtle diagonal hatch texture,
 * luminous curve draw-in, and pointer-following floating telemetry pill.
 */
function SmoothTrendChart({ buckets, rangeKey }: { buckets: AnalyticsBucket[]; rangeKey: string }) {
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
  const h = 196;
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

  // Monotone-like smooth cubic bezier path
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
    <div className="flex-1 min-h-[180px] flex flex-col justify-between gap-2.5">
      <div className="relative flex-1 min-h-[144px]" onMouseLeave={() => setHoverIdx(null)}>
        {/* Pointer-following floating telemetry pill */}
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
              <span className="text-emerald-500">放行 {hovered.b.allow}</span>
              {hovered.b.deny > 0 && <span className="text-rose-400">拦截 {hovered.b.deny}</span>}
              {hovered.b.error > 0 && <span className="text-amber-500">异常 {hovered.b.error}</span>}
            </motion.div>
          )}
        </AnimatePresence>

        <svg
          viewBox={`0 0 ${w} ${h}`}
          preserveAspectRatio="none"
          className="w-full h-full overflow-hidden"
        >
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
            />
          ))}
        </svg>

        {/* Geometrically true circular markers unaffected by SVG aspect stretching */}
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

      {/* Clean X-Axis */}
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
  const [viewTab, setViewTab] = useState<'live' | 'analytics'>('live');
  const [data, setData] = useState<OverviewData | null>(null);
  const [liveLogs, setLiveLogs] = useState<AuditLog[]>([]);
  const { locale, tx } = useI18n();
  const [runtimeAgents, setRuntimeAgents] = useState<AgentRuntimeSummary[]>([]);
  const [exposure, setExposure] = useState<MCPExposureSummary | null>(null);
  const [environments, setEnvironments] = useState<ResolvedEnvironment[]>([]);

  const [range, setRange] = useState<'24h' | '7d' | '30d'>('24h');
  const [logFilter, setLogFilter] = useState<'all' | 'deny' | 'error'>('all');
  const [rankTab, setRankTab] = useState<'tools' | 'targets'>('tools');
  const [analyticsRes, setAnalyticsRes] = useState<AnalyticsResponse | null>(null);
  const [selectedAudit, setSelectedAudit] = useState<AuditLog | null>(null);
  const [copiedEndpoint, setCopiedEndpoint] = useState(false);

  const loadOverview = useCallback(async () => {
    const [ov, agents, exp, envs] = await Promise.all([
      api.overview(workspaceId).catch(() => null),
      api.agentRuntime(workspaceId).catch(() => []),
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
  }, [workspaceId]);

  const [freshLogIds, setFreshLogIds] = useState<Set<number>>(() => new Set());

  useEffect(() => {
    if (!workspaceId) return;
    let alive = true;
    loadOverview();

    const es = new EventSource('/api/events');
    es.addEventListener('audit', (e) => {
      try {
        const parsed = JSON.parse((e as MessageEvent).data);
        const rec = parsed.payload as AuditLog;
        if (!rec) return;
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
        api.agentRuntime(workspaceId).then((a) => alive && setRuntimeAgents(a)).catch(() => {});
      } catch {
        // ignore malformed SSE frame
      }
    });
    es.addEventListener('agent_connected', () => {
      api.agentRuntime(workspaceId).then((a) => alive && setRuntimeAgents(a)).catch(() => {});
    });

    return () => {
      alive = false;
      es.close();
    };
  }, [workspaceId, loadOverview]);

  useEffect(() => {
    if (!workspaceId) return;
    let alive = true;
    api
      .analytics(workspaceId, range)
      .then((res) => {
        if (alive) setAnalyticsRes(res);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [workspaceId, range, liveLogs.length]);

  const mcpEndpoint = `${window.location.origin}/mcp`;

  const copyEndpoint = async () => {
    try {
      await navigator.clipboard.writeText(mcpEndpoint);
      setCopiedEndpoint(true);
      toast('已复制 MCP 地址');
      setTimeout(() => setCopiedEndpoint(false), 1600);
    } catch {
      toast('复制失败', 'err');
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

  if (!data) {
    return (
      <div className="flex-1 min-h-0 flex flex-col gap-4">
        <SkeletonBlock className="h-[68px]" />
        <SkeletonBlock className="h-[108px]" />
        <div className="flex-1 grid grid-cols-1 xl:grid-cols-12 gap-4">
          <SkeletonBlock className="xl:col-span-7 h-full min-h-[380px]" />
          <SkeletonBlock className="xl:col-span-5 h-full min-h-[380px]" />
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

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-4 overflow-hidden">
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
        }
      />

      {viewTab === 'analytics' ? (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4 pb-4">
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-stretch">
            <GlassCard className="lg:col-span-7 p-5 flex flex-col justify-between gap-4">
              <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2">
                  <Activity className="w-4 h-4 text-[var(--accent-primary)]" />
                  <span className="text-[14.5px] font-semibold">调用趋势（{range}）</span>
                </div>
                <span className="text-[12px] font-mono-num text-[var(--text-muted)]">
                  共 {(ana?.total_calls ?? 0).toLocaleString()} 次 · 均值 {ana?.avg_latency_ms ?? 0}ms
                </span>
              </div>
              <StackedActivityChart buckets={ana?.buckets ?? []} height={164} />
              <div className="pt-2.5 border-t border-[var(--border-subtle)] flex items-center justify-between text-[12px] font-mono-num text-[var(--text-muted)]">
                <span>
                  放行 {ana?.allow_calls ?? 0} · 拦截 {ana?.deny_calls ?? 0} · 异常 {ana?.error_calls ?? 0}
                </span>
                <span>P95 {ana?.p95_latency_ms ?? 0}ms</span>
              </div>
            </GlassCard>

            <GlassCard className="lg:col-span-5 p-5 flex flex-col justify-between gap-4">
              <div className="space-y-3.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[14.5px] font-semibold">热点排行</span>
                  <SegmentedTabs
                    value={rankTab}
                    onChange={setRankTab}
                    items={[
                      { id: 'tools', label: '工具' },
                      { id: 'targets', label: '目标' },
                    ]}
                  />
                </div>
                {rankTab === 'tools' ? (
                  (ana?.top_tools ?? []).length === 0 ? (
                    <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">暂无数据</div>
                  ) : (
                    <div className="space-y-1.5">
                      {(ana?.top_tools ?? []).slice(0, 6).map((t) => {
                        const maxC = Math.max(1, ana?.top_tools?.[0]?.count ?? 1);
                        const pct = Math.max(8, Math.round((t.count / maxC) * 100));
                        return (
                          <button
                            key={t.tool_name}
                            type="button"
                            onClick={() => onNavigate(CATEGORY_TO_TAB[t.category] ?? 'access')}
                            className="w-full text-left px-2 py-1.5 -mx-2 rounded-lg hover:bg-[var(--bg-hover)] space-y-1 transition-colors cursor-pointer group"
                          >
                            <div className="flex items-center justify-between text-[12.5px] font-mono-num">
                              <span className={`font-code font-medium ${CATEGORY_TEXT[t.category] ?? ''}`}>
                                {t.tool_name}
                              </span>
                              <span className="text-[var(--text-muted)] group-hover:text-[var(--text-main)]">
                                {t.count} 次 · {t.avg_latency_ms}ms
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
                  <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">暂无数据</div>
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
                            <span className="text-[var(--text-muted)] shrink-0">{t.count} 次</span>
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
                      onClick={() => onNavigate('access')}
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
                  <span>工具载荷分布（{range}）</span>
                </div>
                <span className="text-[12px] font-mono-num text-[var(--text-muted)]">Token 占比</span>
              </div>
              <PayloadTreemap
                items={treemapItems}
                onSelect={(it) => onNavigate(CATEGORY_TO_TAB[it.category] ?? 'access')}
              />
            </GlassCard>
          )}

          <MCPAnalyticsView workspaceId={workspaceId} />
        </div>
      ) : (
        <div className="flex-1 min-h-0 flex flex-col gap-4 overflow-y-auto xl:overflow-hidden pr-0.5">
          {/* =================================================================
              LAYER 1: 7:5 Aligned Dual Header Deck (Pipeline + Gateway Status)
              ================================================================= */}
          <div className="shrink-0 grid grid-cols-1 xl:grid-cols-12 gap-4 items-stretch">
            {/* Left 7 cols: Elastic Optical Flow Pipeline (aligned with Trend card below) */}
            <div className="xl:col-span-7 relative telemetry-deck rounded-2xl border border-[var(--border-subtle)] shadow-[var(--card-shadow)] overflow-hidden flex items-center">
              <AmbientDeckOverlay />
              <div className="relative z-10 w-full px-4 py-3 flex items-center gap-1.5 min-w-0 flex-wrap sm:flex-nowrap">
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

                <div className="cyber-core-node inline-flex items-center gap-2 px-3 py-1.5 rounded-xl border border-[var(--accent-border)] bg-[var(--bg-surface-solid)] shrink-0">
                  <BrandMark size={18} />
                  <span className="text-[12.5px] font-semibold tracking-tight text-[var(--text-main)]">
                    Devgent Core
                  </span>
                </div>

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

            {/* Right 5 cols: Gateway Endpoint, Active Env & Exposure Strategy (aligned with Live Stream below) */}
            <div className="xl:col-span-5 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] px-4 py-2.5 flex items-center justify-between gap-3 min-w-0">
              <div className="min-w-0 space-y-0.5">
                <div className="flex items-center gap-1.5 min-w-0">
                  <button
                    type="button"
                    onClick={copyEndpoint}
                    title="复制 MCP 地址"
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
              LAYER 2: Unified 4-Column Hairline Telemetry Rail
              ================================================================= */}
          <div className="shrink-0 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 divide-y sm:divide-y-0 sm:divide-x divide-[var(--border-subtle)] overflow-hidden">
            <SpotlightSurface className="px-5 py-4 flex flex-col justify-between gap-2">
              <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                <span>{tx(`MCP 调用（${range}）`, `MCP Calls (${range})`)}</span>
                <span className="font-mono-num text-emerald-500 font-medium">
                  {tx('放行', 'Allow')} <AnimatedNumber value={allowRate} />%
                </span>
              </div>
              <div className="flex items-end justify-between gap-2">
                <div className="text-[28px] font-semibold font-mono-num tracking-[-0.03em] leading-none text-[var(--text-main)]">
                  <AnimatedNumber value={totalRangeCalls} />
                </div>
                <MicroSparkline buckets={ana?.buckets ?? []} stroke="var(--accent-primary)" id="calls" />
              </div>
              <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <span>
                  {tx('今日', 'Today')} <AnimatedNumber value={stats.total_today} />
                </span>
                <span>
                  {(ana?.error_calls ?? 0) > 0 ? (
                    <span className="text-amber-500">
                      {ana?.error_calls} {tx('异常', 'err')}
                    </span>
                  ) : (
                    tx('0 异常', '0 err')
                  )}
                </span>
              </div>
            </SpotlightSurface>

            <SpotlightSurface className="px-5 py-4 flex flex-col justify-between gap-2">
              <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                <span>{tx('上下文载荷', 'Context Payload')}</span>
                <span className="font-mono-num text-emerald-500 font-medium">
                  {savedPayloadTokens > 0
                    ? `${tx('已省', 'Saved')} ${fmtTokens(savedPayloadTokens)}`
                    : schemaSavePct > 0
                    ? `Schema -${schemaSavePct}%`
                    : `${((ana?.total_bytes ?? 0) / 1024).toFixed(1)} KB`}
                </span>
              </div>
              <div className="flex items-end justify-between gap-2">
                <div className="text-[28px] font-semibold font-mono-num tracking-[-0.03em] leading-none text-[var(--text-main)]">
                  <AnimatedNumber value={ana?.total_est_tokens ?? 0} format={fmtTokens} />
                  <span className="text-[13px] font-normal text-[var(--text-muted)] ml-1">tok</span>
                </div>
                <span className="px-1.5 py-0.5 rounded-md bg-emerald-500/10 border border-emerald-500/20 font-code text-[10.5px] text-emerald-500">
                  TOON · 304
                </span>
              </div>
              <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <span>Schema {exposure ? fmtTokens(exposure.est_schema_tokens) : '—'}</span>
                <button
                  type="button"
                  onClick={() => setViewTab('analytics')}
                  className="font-sans text-[var(--accent-primary)] hover:underline cursor-pointer"
                >
                  {tx('明细 →', 'Details →')}
                </button>
              </div>
            </SpotlightSurface>

            <SpotlightSurface className="px-5 py-4 flex flex-col justify-between gap-2">
              <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                <span>{tx('P95 延迟', 'P95 Latency')}</span>
                <span className="font-mono-num text-sky-400 font-medium">
                  {tx('缓存', 'Cache')} {totalCacheOps > 0 ? `${cacheHitRate}%` : '—'}
                </span>
              </div>
              <div className="flex items-end justify-between gap-2">
                <div className="text-[28px] font-semibold font-mono-num tracking-[-0.03em] leading-none text-[var(--text-main)]">
                  <AnimatedNumber value={ana?.p95_latency_ms ?? 0} />
                  <span className="text-[13px] font-normal text-[var(--text-muted)] ml-1">ms</span>
                </div>
                <div className="flex items-center gap-[3px] pb-1" title={`${tx('缓存命中率', 'Cache hit rate')} ${cacheHitRate}%`}>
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

            <SpotlightSurface className="px-5 py-4 flex flex-col justify-between gap-2">
              <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                <span>{tx('安全策略', 'Policy & Safety')}</span>
                <span
                  className={`font-mono-num font-medium ${
                    (ana?.deny_calls ?? 0) > 0 ? 'text-rose-400' : 'text-emerald-500'
                  }`}
                >
                  {(ana?.deny_calls ?? 0) > 0
                    ? `${ana?.deny_calls} ${tx('拦截', 'denied')}`
                    : tx('0 拦截', '0 denied')}
                </span>
              </div>
              <div className="flex items-end justify-between gap-2">
                <div className="text-[28px] font-semibold font-mono-num tracking-[-0.03em] leading-none text-[var(--text-main)]">
                  <AnimatedNumber value={ana?.masked_hits ?? 0} />
                  <span className="text-[13px] font-normal text-[var(--text-muted)] ml-1">{tx('脱敏', 'masked')}</span>
                </div>
                <ShieldCheck
                  className={`w-5 h-5 shrink-0 mb-0.5 ${
                    lockedEnvCount > 0 ? 'text-amber-500' : 'text-emerald-500/80'
                  }`}
                />
              </div>
              <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <span>
                  {tx('只读环境', 'RO Envs')} {lockedEnvCount}
                </span>
                <span>
                  {tx('令牌', 'Tokens')} {counts.active_tokens}
                </span>
              </div>
            </SpotlightSurface>
          </div>

          {/* =================================================================
              LAYER 3: Minimalist 2-Card Full-Height Split (Calm & Focused)
              ================================================================= */}
          <div className="flex-1 min-h-0 grid grid-cols-1 xl:grid-cols-12 gap-4 items-stretch">
            {/* LEFT CARD (7 cols): Smooth Trend + Compact Tools & Clients */}
            <div className="xl:col-span-7 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] flex flex-col overflow-hidden min-h-[380px]">
              <div className="px-5 py-3.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-3 shrink-0">
                <div className="flex items-center gap-2.5">
                  <Activity className="w-4 h-4 text-[var(--accent-primary)]" />
                  <span className="text-[14px] font-semibold text-[var(--text-main)]">{tx('调用趋势', 'Call Trend')}</span>
                  <span className="font-mono-num text-[12px] text-[var(--text-muted)]">
                    {tx('放行', 'Allow')} {ana?.allow_calls ?? 0} · {tx('拦截', 'Deny')} {ana?.deny_calls ?? 0} ·{' '}
                    {tx('异常', 'Err')} {ana?.error_calls ?? 0}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setViewTab('analytics')}
                  className="text-[12px] text-[var(--text-muted)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer"
                >
                  {tx('热力图 →', 'Heatmap →')}
                </button>
              </div>

              {/* Upper Smooth Spline Area Chart */}
              <div className="flex-1 min-h-0 px-5 pt-4 pb-3 flex flex-col">
                <SmoothTrendChart buckets={ana?.buckets ?? []} rangeKey={`${range}-${workspaceId}`} />
              </div>

              {/* Lower Hairline Split: Top Tools | Connected Clients */}
              <div className="shrink-0 border-t border-[var(--border-subtle)] bg-[var(--bg-subtle)]/25 px-5 py-4 grid grid-cols-1 md:grid-cols-12 gap-5">
                <div className="md:col-span-7 space-y-2.5">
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
                    <div className="text-[12px] text-[var(--text-muted)] py-3">{tx('暂无数据', 'No data yet')}</div>
                  ) : (
                    <div className="space-y-2.5">
                      {topTools.map((t) => {
                        const pct = Math.max(8, Math.round((t.count / maxToolCalls) * 100));
                        return (
                          <button
                            key={t.tool_name}
                            type="button"
                            onClick={() => onNavigate(CATEGORY_TO_TAB[t.category] ?? 'access')}
                            className="w-full text-left group space-y-1 cursor-pointer"
                          >
                            <div className="flex items-center justify-between text-[12px] font-mono-num">
                              <span className={`font-code font-medium ${CATEGORY_TEXT[t.category] ?? ''}`}>
                                {t.tool_name}
                              </span>
                              <span className="text-[var(--text-muted)] group-hover:text-[var(--text-main)]">
                                {t.count} 次 · {t.avg_latency_ms}ms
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

                <div className="md:col-span-5 md:border-l md:border-[var(--border-subtle)] md:pl-5 space-y-2.5">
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
                    <div className="text-[12px] text-[var(--text-muted)] py-3">{tx('暂无接入', 'No clients linked')}</div>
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

            {/* RIGHT CARD (5 cols): Full-Height Live Activity Stream */}
            <div className="xl:col-span-5 relative rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)] flex flex-col min-h-[380px] overflow-hidden">
              <div className="px-5 py-3.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 shrink-0">
                <div className="flex items-center gap-2">
                  <span className="relative flex h-2 w-2">
                    <span className="pulse-ring absolute inline-flex h-full w-full rounded-full bg-emerald-400" />
                    <span className="relative inline-flex rounded-full h-2 w-2 bg-emerald-500" />
                  </span>
                  <span className="text-[14px] font-semibold text-[var(--text-main)]">实时调用</span>
                </div>

                <div className="flex items-center gap-2.5">
                  <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-[11px]">
                    {([
                      { id: 'all', label: '全部' },
                      { id: 'deny', label: '拦截' },
                      { id: 'error', label: '异常' },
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
                    onClick={() => onNavigate('access:audit')}
                    className="text-[12px] text-[var(--text-muted)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer"
                  >
                    全部 →
                  </button>
                </div>
              </div>

              {filteredLogs.length === 0 ? (
                <div className="flex-1 flex flex-col items-center justify-center gap-2 py-10 text-center">
                  <span className="text-[12.5px] text-[var(--text-muted)]">暂无调用</span>
                  {logFilter === 'all' && (
                    <button
                      type="button"
                      onClick={() => onNavigate('access')}
                      className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                    >
                      去接入 →
                    </button>
                  )}
                </div>
              ) : (
                <div className="relative flex-1 min-h-0">
                  <div className="xl:absolute xl:inset-0 overflow-y-auto divide-y divide-[var(--border-subtle)]/75 max-h-[520px] xl:max-h-none pb-5">
                    <AnimatePresence initial={false}>
                      {filteredLogs.slice(0, 20).map((log) => {
                        const wire = extractWireBadge(log.privacy_summary);
                        const isFresh = freshLogIds.has(log.id);
                        return (
                          <motion.button
                            key={log.id}
                            layout="position"
                            type="button"
                            initial={{ opacity: 0, y: -10 }}
                            animate={{ opacity: 1, y: 0 }}
                            exit={{ opacity: 0, height: 0 }}
                            transition={{ duration: 0.22, ease: EASE_OUT_EXPO }}
                            onClick={() => setSelectedAudit(log)}
                            className={`w-full px-5 py-3 text-left hover:bg-[var(--bg-hover)]/75 transition-colors duration-300 cursor-pointer space-y-1 ${
                              isFresh ? 'bg-emerald-500/[0.07]' : ''
                            }`}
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
                                <span
                                  className={`px-1 py-0.2 rounded border font-code text-[9.5px] font-semibold shrink-0 ${wire.cls}`}
                                >
                                  {wire.label}
                                </span>
                              )}
                            </div>
                            <div className="flex items-center gap-2 shrink-0 font-mono-num text-[11.5px]">
                              {log.est_tokens ? (
                                <span className="text-[var(--text-muted)]">{fmtTokens(log.est_tokens)} tok</span>
                              ) : null}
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
                              {log.client_name && (
                                <span className="max-w-[96px] truncate opacity-80">{log.client_name}</span>
                              )}
                              <span>·</span>
                              <span>{fmtRelativeTime(log.ts)}</span>
                            </span>
                          </div>
                          </motion.button>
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

          {/* Audit Detail Drill-Down Drawer (Portal) */}
          <SlideDrawer
            open={Boolean(selectedAudit)}
            title={selectedAudit ? `调用详情 · ${selectedAudit.tool_name}` : '调用详情'}
            onClose={() => setSelectedAudit(null)}
            footer={
              selectedAudit && (
                <div className="flex items-center justify-between">
                  <button
                    type="button"
                    onClick={() => setSelectedAudit(null)}
                    className="px-4 py-2 rounded-xl text-[13.5px] text-[var(--text-muted)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
                  >
                    关闭
                  </button>
                  <PrimaryButton
                    onClick={() => {
                      const dest = toolToTab(selectedAudit.tool_name);
                      setSelectedAudit(null);
                      onNavigate(dest);
                    }}
                  >
                    前往模块 →
                  </PrimaryButton>
                </div>
              )
            }
          >
            {selectedAudit && (
              <div className="space-y-4 font-mono-num text-[13px]">
                <div className="grid grid-cols-3 gap-3">
                  <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
                    <div className="text-[11.5px] text-[var(--text-muted)]">状态</div>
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
                    <div className="text-[11.5px] text-[var(--text-muted)]">耗时</div>
                    <div className="mt-1 font-semibold text-sky-400">{selectedAudit.latency_ms} ms</div>
                  </div>
                  <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
                    <div className="text-[11.5px] text-[var(--text-muted)]">载荷</div>
                    <div className="mt-1 font-semibold text-indigo-400">
                      {fmtTokens(selectedAudit.est_tokens ?? 0)} tok
                    </div>
                  </div>
                </div>
                <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">客户端</span>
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
                    <span className="text-[var(--text-muted)]">时间</span>
                    <span>{selectedAudit.ts.replace('T', ' ').slice(0, 19)}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">工具</span>
                    <span className="font-code text-[var(--accent-cyan)]">{selectedAudit.tool_name}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">目标</span>
                    <span className="font-code truncate">{selectedAudit.target || '—'}</span>
                  </div>
                </div>
                {(selectedAudit.decision_steps?.length ?? 0) > 0 && (
                  <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
                    <div className="text-[11.5px] text-[var(--text-muted)]">策略校验</div>
                    {selectedAudit.decision_steps!.map((st, idx) => (
                      <div key={idx} className="text-[12.5px] leading-relaxed text-[var(--text-main)]">
                        {idx + 1}. {st}
                      </div>
                    ))}
                  </div>
                )}
                <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-1.5">
                  <div className="text-[11.5px] text-[var(--text-muted)]">摘要</div>
                  <div className="text-[var(--text-main)] break-all leading-relaxed">
                    {selectedAudit.privacy_summary || '—'}
                  </div>
                </div>
                {(selectedAudit.args_preview || selectedAudit.response_preview) && (
                  <>
                    <PayloadPreviewBlock title="入参" content={selectedAudit.args_preview} maxHeight="max-h-40" />
                    <PayloadPreviewBlock
                      title="返回"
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
