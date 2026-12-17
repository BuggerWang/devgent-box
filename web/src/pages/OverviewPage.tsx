import { useEffect, useState } from 'react';
import { motion } from 'motion/react';
import {
  Activity,
  ArrowUpRight,
  Bot,
  Database,
  KeyRound,
  Layers,
  Server,
  ShieldCheck,
} from 'lucide-react';
import {
  api,
  type AgentRuntimeSummary,
  type AnalyticsResponse,
  type AuditLog,
  type OverviewData,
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
} from '../components/Primitives';
import { BrandMark } from '../components/BrandMark';
import { MCPAnalyticsView } from '../components/MCPAnalyticsView';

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
  env: 'env',
  other: 'access',
};

function toolToTab(toolName: string): string {
  if (toolName.startsWith('repo_') || toolName.startsWith('code_') || toolName.startsWith('project_')) return 'code';
  if (toolName.startsWith('db_') || toolName.startsWith('redis_') || toolName === 'db') return 'databases';
  if (toolName.startsWith('search_') || toolName === 'search') return 'search';
  if (toolName.startsWith('ssh_') || toolName.startsWith('docker_') || toolName === 'ops') return 'servers';
  if (toolName.startsWith('env_')) return 'env';
  return 'access';
}

function fmtTokens(n: number): string {
  if (n >= 1000000) return `${(n / 1000000).toFixed(2)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}K`;
  return `${n}`;
}

export function OverviewPage({
  workspaceId,
  onNavigate,
}: {
  workspaceId: string;
  onNavigate: (tab: string) => void;
}) {
  const [viewTab, setViewTab] = useState<'live' | 'analytics'>('live');
  const [data, setData] = useState<OverviewData | null>(null);
  const [liveLogs, setLiveLogs] = useState<AuditLog[]>([]);
  const [runtimeAgents, setRuntimeAgents] = useState<AgentRuntimeSummary[]>([]);
  const [range, setRange] = useState<'24h' | '7d' | '30d'>('24h');
  const [rankTab, setRankTab] = useState<'tools' | 'targets'>('tools');
  const [analyticsRes, setAnalyticsRes] = useState<AnalyticsResponse | null>(null);
  const [selectedAudit, setSelectedAudit] = useState<AuditLog | null>(null);

  useEffect(() => {
    if (!workspaceId) return;
    let alive = true;
    Promise.all([api.overview(workspaceId), api.agentRuntime(workspaceId)]).then(([res, agents]) => {
      if (!alive) return;
      setData(res);
      setLiveLogs(res.recent_logs ?? []);
      setRuntimeAgents(agents ?? []);
    });

    const es = new EventSource('/api/events');
    es.addEventListener('audit', (e) => {
      try {
        const parsed = JSON.parse((e as MessageEvent).data);
        const rec = parsed.payload as AuditLog;
        if (!rec) return;
        setLiveLogs((prev) => [rec, ...prev].slice(0, 20));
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
  }, [workspaceId]);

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

  if (!data) {
    return (
      <div className="space-y-4">
        <SkeletonBlock className="h-16" />
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3.5">
          <SkeletonBlock className="h-24" />
          <SkeletonBlock className="h-24" />
          <SkeletonBlock className="h-24" />
          <SkeletonBlock className="h-24" />
        </div>
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          <SkeletonBlock className="lg:col-span-7 h-80" />
          <SkeletonBlock className="lg:col-span-5 h-80" />
        </div>
      </div>
    );
  }

  const { counts, audit_stats: stats } = data;
  const ana = analyticsRes?.analytics;
  const cacheStats = analyticsRes?.cache_stats;
  const totalCacheOps = (cacheStats?.hits ?? 0) + (cacheStats?.misses ?? 0);
  const cacheHitRate = totalCacheOps > 0 ? Math.round(((cacheStats?.hits ?? 0) / totalCacheOps) * 100) : 0;
  const allowRate = ana && ana.total_calls > 0 ? Math.round((ana.allow_calls / ana.total_calls) * 100) : 100;

  const latest = liveLogs[0] ?? null;
  const onlineAgents = runtimeAgents.filter((a) => a.online);
  const activeAgentLabel =
    latest?.client_name ||
    onlineAgents[0]?.client_name ||
    runtimeAgents[0]?.client_name ||
    '未接入 Agent';

  const decisionIsDeny = latest?.status === 'deny';
  const decisionIsErr = latest?.status === 'error';

  const treemapItems = (ana?.tool_footprint ?? []).map((f) => ({
    id: f.tool_name,
    label: f.tool_name,
    category: f.category,
    calls: f.calls,
    tokens: f.est_tokens,
    bytes: f.bytes,
    avgLatencyMs: f.avg_latency_ms,
  }));

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden">
      {/* Top Bar: View Switch + Single Unified Range Switcher */}
      <div className="shrink-0 flex items-center justify-between gap-3 flex-wrap">
        <SegmentedTabs
          value={viewTab}
          onChange={setViewTab}
          items={[
            { id: 'live', label: '实时概览' },
            { id: 'analytics', label: '热力图与用量' },
          ]}
        />
        {viewTab === 'live' && (
          <div className="flex items-center gap-2.5 flex-wrap">
            <SegmentedTabs
              value={range}
              onChange={setRange}
              items={[
                { id: '24h', label: '24h' },
                { id: '7d', label: '7 天' },
                { id: '30d', label: '30 天' },
              ]}
            />
          </div>
        )}
      </div>

      {viewTab === 'analytics' ? (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1">
          <MCPAnalyticsView workspaceId={workspaceId} />
        </div>
      ) : (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
          {/* Tier 1: Bespoke Live Optical Signal-Bus Control Deck */}
          <GlassCard spotlight className="telemetry-deck px-4 py-3.5 overflow-hidden">
            <div className="relative flex flex-col xl:flex-row xl:items-center justify-between gap-3.5">
              {/* Left-to-Center Optical Signal Bus: Agent ──▶ Devgent Core ──▶ Live Call */}
              <div className="flex items-center gap-2 min-w-0 flex-wrap sm:flex-nowrap">
                <button
                  type="button"
                  onClick={() => onNavigate('access')}
                  className="inline-flex items-center gap-2.5 px-3 py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/85 text-[13px] font-medium transition-colors cursor-pointer shrink-0"
                >
                  <span className="w-6 h-6 rounded-lg bg-sky-500/12 border border-sky-500/25 flex items-center justify-center text-sky-400 shrink-0">
                    <Bot className="w-3.5 h-3.5" />
                  </span>
                  <span className="max-w-[136px] truncate">{activeAgentLabel}</span>
                  <span className="relative flex h-2 w-2 shrink-0">
                    {(onlineAgents.length > 0 || latest) && (
                      <span className="pulse-ring absolute inline-flex h-full w-full rounded-full bg-emerald-400" />
                    )}
                    <span className={`relative inline-flex rounded-full h-2 w-2 ${onlineAgents.length > 0 || latest ? 'bg-emerald-500' : 'bg-zinc-500'}`} />
                  </span>
                </button>

                {/* Optical Trace 1 */}
                <svg viewBox="0 0 44 16" className="hidden sm:block w-11 h-4 shrink-0" aria-hidden="true">
                  <path d="M0 8 L44 8" fill="none" stroke="var(--border-bright)" strokeWidth="1" opacity="0.55" />
                  <path
                    d="M0 8 L44 8"
                    fill="none"
                    stroke={decisionIsDeny ? 'var(--accent-rose)' : 'var(--accent-primary)'}
                    strokeWidth="2"
                    strokeLinecap="round"
                    className="beam-flow"
                  />
                  <circle cx="4" cy="8" r="2" fill={decisionIsDeny ? 'var(--accent-rose)' : 'var(--accent-primary)'} opacity="0.7" />
                  <circle cx="40" cy="8" r="2" fill={decisionIsDeny ? 'var(--accent-rose)' : 'var(--accent-primary)'} opacity="0.7" />
                </svg>

                {/* Encrypted MCP Core Node */}
                <div className="inline-flex items-center gap-2.5 px-3 py-1.5 rounded-xl border border-[var(--accent-border)] bg-[var(--bg-surface-solid)]/95 shadow-[0_0_24px_-10px_var(--accent-primary)] shrink-0">
                  <div className="relative flex items-center justify-center">
                    <BrandMark size={22} />
                  </div>
                  <div className="leading-tight">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[12.5px] font-semibold tracking-tight text-[var(--text-main)]">Devgent Core</span>
                      <span className="text-[10px] font-code px-1.5 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent-primary)]">
                        AES-256
                      </span>
                    </div>
                    <div className="text-[11px] font-code text-[var(--text-muted)]">{window.location.host}</div>
                  </div>
                </div>

                {/* Optical Trace 2 */}
                <svg viewBox="0 0 44 16" className="hidden sm:block w-11 h-4 shrink-0" aria-hidden="true">
                  <path d="M0 8 L44 8" fill="none" stroke="var(--border-bright)" strokeWidth="1" opacity="0.55" />
                  <path
                    d="M0 8 L44 8"
                    fill="none"
                    stroke={decisionIsDeny ? 'var(--accent-rose)' : decisionIsErr ? 'var(--accent-amber)' : 'var(--accent-emerald)'}
                    strokeWidth="2"
                    strokeLinecap="round"
                    className="beam-flow"
                  />
                  <circle cx="4" cy="8" r="2" fill={decisionIsDeny ? 'var(--accent-rose)' : decisionIsErr ? 'var(--accent-amber)' : 'var(--accent-emerald)'} opacity="0.7" />
                  <circle cx="40" cy="8" r="2" fill={decisionIsDeny ? 'var(--accent-rose)' : decisionIsErr ? 'var(--accent-amber)' : 'var(--accent-emerald)'} opacity="0.7" />
                </svg>

                {latest ? (
                  <motion.button
                    key={latest.id}
                    type="button"
                    initial={{ opacity: 0.65, x: -5 }}
                    animate={{ opacity: 1, x: 0 }}
                    transition={{ duration: 0.22, ease: EASE_OUT_EXPO }}
                    onClick={() => setSelectedAudit(latest)}
                    className={`min-w-0 inline-flex items-center gap-2 px-3 py-2 rounded-xl border text-left transition-colors cursor-pointer ${
                      decisionIsDeny
                        ? 'border-rose-500/45 bg-rose-500/[0.07] hover:border-rose-400/75'
                        : decisionIsErr
                        ? 'border-amber-500/45 bg-amber-500/[0.07] hover:border-amber-400/75'
                        : 'border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]/85 hover:border-[var(--border-bright)]'
                    }`}
                  >
                    <span
                      className={`w-2 h-2 rounded-full shrink-0 ${
                        decisionIsDeny ? 'bg-rose-500' : decisionIsErr ? 'bg-amber-400' : 'bg-emerald-500'
                      }`}
                    />
                    <span className={`font-code text-[12.5px] font-medium shrink-0 ${decisionIsDeny ? 'text-rose-400' : 'text-[var(--accent-cyan)]'}`}>
                      {latest.tool_name}
                    </span>
                    {latest.target && (
                      <span className="font-code text-[12px] text-[var(--text-main)] truncate max-w-[160px]">{latest.target}</span>
                    )}
                    <span className="text-[12px] font-mono-num text-[var(--text-muted)] shrink-0">{latest.latency_ms}ms</span>
                    <ArrowUpRight className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                  </motion.button>
                ) : (
                  <button
                    type="button"
                    onClick={() => onNavigate('access')}
                    className="inline-flex items-center gap-2 px-3 py-2 rounded-xl border border-dashed border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/60 text-[12.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] hover:border-[var(--accent-primary)] transition-colors cursor-pointer"
                  >
                    <span>待命 · 接入编程助手</span>
                    <ArrowUpRight className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
                  </button>
                )}
              </div>

              {/* Compact Asset Telemetry Strip */}
              <div className="flex items-center gap-1 flex-wrap shrink-0 xl:border-l xl:border-[var(--border-subtle)] xl:pl-3">
                {[
                  { label: '数据库', count: counts.sql + counts.redis, icon: Database, tone: 'text-sky-400', tab: 'databases' },
                  { label: '服务器', count: counts.ssh, icon: Server, tone: 'text-emerald-400', tab: 'servers' },
                  { label: '密钥', count: counts.env_vars, icon: KeyRound, tone: 'text-amber-400', tab: 'env' },
                  { label: 'Token', count: counts.active_tokens, icon: ShieldCheck, tone: 'text-indigo-400', tab: 'access' },
                ].map((asset) => {
                  const Icon = asset.icon;
                  return (
                    <button
                      key={asset.label}
                      type="button"
                      onClick={() => onNavigate(asset.tab)}
                      className="px-2.5 py-1.5 rounded-xl hover:bg-[var(--bg-hover)] text-[12.5px] flex items-center gap-1.5 text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
                    >
                      <Icon className={`w-3.5 h-3.5 ${asset.tone}`} />
                      <span>{asset.label}</span>
                      <span className="font-mono-num font-semibold text-[var(--text-main)]">{asset.count}</span>
                    </button>
                  );
                })}
              </div>
            </div>
          </GlassCard>

          {/* Tier 2: 4 Illuminated Single-Source KPI Tiles */}
          <div className="grid grid-cols-2 lg:grid-cols-4 gap-3.5">
            <GlassCard spotlight className="p-4 space-y-1.5">
              <div className="flex items-center justify-between text-[12.5px] text-[var(--text-muted)]">
                <span>今日调用</span>
                <span className="font-mono-num text-emerald-400">放行 {allowRate}%</span>
              </div>
              <div className="text-[26px] font-semibold font-mono-num tracking-tight leading-none">
                {stats.total_today.toLocaleString()}
              </div>
              <div className="text-[12px] font-mono-num text-[var(--text-muted)]">
                {stats.denied > 0 ? (
                  <span className="text-rose-400">{stats.denied} 次策略拦截</span>
                ) : (
                  '0 次拦截'
                )}
              </div>
            </GlassCard>

            <GlassCard spotlight className="p-4 space-y-1.5">
              <div className="flex items-center justify-between text-[12.5px] text-[var(--text-muted)]">
                <span>上下文载荷</span>
                <span className="font-mono-num text-[var(--text-muted)]">{range}</span>
              </div>
              <div className="text-[26px] font-semibold font-mono-num tracking-tight leading-none">
                {fmtTokens(ana?.total_est_tokens ?? 0)}
                <span className="text-[13px] font-normal text-[var(--text-muted)] ml-1">tok</span>
              </div>
              <div className="text-[12px] font-mono-num text-[var(--text-muted)]">
                {(ana?.total_saved_tokens ?? 0) > 0 ? (
                  <span className="text-emerald-400">折叠已省 {fmtTokens(ana!.total_saved_tokens!)} tok</span>
                ) : (
                  `${((ana?.total_bytes ?? 0) / 1024).toFixed(1)} KB`
                )}
              </div>
            </GlassCard>

            <GlassCard spotlight className="p-4 space-y-1.5">
              <div className="flex items-center justify-between text-[12.5px] text-[var(--text-muted)]">
                <span>P95 响应</span>
                <span className="font-mono-num text-emerald-400">
                  缓存 {totalCacheOps > 0 ? `${cacheHitRate}%` : '—'}
                </span>
              </div>
              <div className="text-[26px] font-semibold font-mono-num tracking-tight leading-none text-sky-400">
                {ana?.p95_latency_ms ?? 0}
                <span className="text-[13px] font-normal text-[var(--text-muted)] ml-1">ms</span>
              </div>
              <div className="h-1.5 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden mt-1">
                <div
                  className="h-full rounded-full bg-gradient-to-r from-emerald-500 to-teal-400 transition-[width] duration-300 ease-out"
                  style={{ width: `${totalCacheOps > 0 ? cacheHitRate : 0}%` }}
                />
              </div>
            </GlassCard>

            <GlassCard spotlight className="p-4 space-y-1.5">
              <div className="flex items-center justify-between text-[12.5px] text-[var(--text-muted)]">
                <span>隐私脱敏</span>
                <span className="font-mono-num text-indigo-400">
                  {onlineAgents.length > 0 ? `${onlineAgents.length} 在线` : `${runtimeAgents.length} 活跃`}
                </span>
              </div>
              <div className="text-[26px] font-semibold font-mono-num tracking-tight leading-none text-amber-400">
                {(ana?.masked_hits ?? 0).toLocaleString()}
                <span className="text-[13px] font-normal text-[var(--text-muted)] ml-1">次</span>
              </div>
              <div className="text-[12px] font-mono-num text-[var(--text-muted)]">
                命中缓存 {(cacheStats?.hits ?? 0).toLocaleString()} 次
              </div>
            </GlassCard>
          </div>

          {/* Tier 3: Primary Above-the-Fold Split (Left 7: Trend | Right 5: Live Activity Feed) */}
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-stretch">
            <GlassCard className="lg:col-span-7 p-5 flex flex-col justify-between gap-4">
              <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2">
                  <Activity className="w-4 h-4 text-[var(--accent-primary)]" />
                  <span className="text-[15px] font-semibold">调用趋势</span>
                </div>
                <span className="text-[12px] font-mono-num text-[var(--text-muted)]">
                  共 {(ana?.total_calls ?? 0).toLocaleString()} 次 · 平均 {ana?.avg_latency_ms ?? 0}ms
                </span>
              </div>

              <StackedActivityChart buckets={ana?.buckets ?? []} height={172} />

              <div className="pt-3 border-t border-[var(--border-subtle)] flex items-center justify-between gap-3 flex-wrap text-[12px] font-mono-num text-[var(--text-muted)]">
                <span>
                  放行 {ana?.allow_calls ?? 0} · 拦截 {ana?.deny_calls ?? 0} · 异常 {ana?.error_calls ?? 0}
                </span>
                <button
                  type="button"
                  onClick={() => setViewTab('analytics')}
                  className="font-sans text-[var(--accent-primary)] hover:underline font-medium cursor-pointer"
                >
                  查看 12 周热力图 →
                </button>
              </div>
            </GlassCard>

            {/* Live Audit Feed Elevated Above the Fold */}
            <GlassCard className="lg:col-span-5 p-5 flex flex-col min-h-[280px]">
              <div className="flex items-center justify-between pb-3 border-b border-[var(--border-subtle)] shrink-0">
                <div className="flex items-center gap-2">
                  <span className="w-2 h-2 rounded-full bg-emerald-500" />
                  <span className="text-[15px] font-semibold">实时活动</span>
                </div>
                <button
                  type="button"
                  onClick={() => onNavigate('access:audit')}
                  className="text-[12.5px] text-[var(--text-muted)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
                >
                  全部审计 →
                </button>
              </div>

              {liveLogs.length === 0 ? (
                <div className="flex-1 flex flex-col items-center justify-center gap-2 py-10 text-center">
                  <div className="text-[13.5px] text-[var(--text-muted)]">暂无调用记录</div>
                  <button
                    type="button"
                    onClick={() => onNavigate('access')}
                    className="text-[12.5px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                  >
                    接入编程助手 →
                  </button>
                </div>
              ) : (
                <div className="divide-y divide-[var(--border-subtle)]/80 overflow-y-auto max-h-[260px] pr-0.5 mt-1">
                  {liveLogs.slice(0, 10).map((log) => (
                    <button
                      key={log.id}
                      type="button"
                      onClick={() => setSelectedAudit(log)}
                      className="w-full py-2.5 px-2 -mx-0 rounded-lg flex items-center justify-between gap-2.5 text-left hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                    >
                      <div className="flex items-center gap-2 min-w-0">
                        <span
                          className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                            log.status === 'allow' ? 'bg-emerald-500' : log.status === 'deny' ? 'bg-rose-500' : 'bg-amber-500'
                          }`}
                        />
                        <span
                          className={`font-code text-[12.5px] font-medium shrink-0 ${
                            log.status === 'deny' ? 'text-rose-400' : 'text-[var(--text-main)]'
                          }`}
                        >
                          {log.tool_name}
                        </span>
                        <span className="text-[12px] text-[var(--text-muted)] truncate">
                          {log.target || log.privacy_summary}
                        </span>
                      </div>
                      <div className="flex items-center gap-2 shrink-0 font-mono-num text-[11.5px] text-[var(--text-muted)]">
                        {log.est_tokens ? <span>{fmtTokens(log.est_tokens)}</span> : null}
                        <span className={log.status === 'deny' ? 'text-rose-400' : 'text-[var(--text-sub)]'}>
                          {log.latency_ms}ms
                        </span>
                      </div>
                    </button>
                  ))}
                </div>
              )}
            </GlassCard>
          </div>

          {/* Tier 4: Deep Footprint & Hot Rankings */}
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
            <GlassCard className="lg:col-span-7 p-5 space-y-4">
              <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-2 text-[15px] font-semibold">
                  <Layers className="w-4 h-4 text-sky-400" />
                  <span>工具载荷分布</span>
                </div>
                <span className="text-[12px] font-mono-num text-[var(--text-muted)]">
                  按估算 Token 面积占比
                </span>
              </div>

              <PayloadTreemap
                items={treemapItems}
                onSelect={(it) => onNavigate(CATEGORY_TO_TAB[it.category] ?? 'access')}
              />
            </GlassCard>

            <GlassCard className="lg:col-span-5 p-5 flex flex-col justify-between gap-4">
              <div className="space-y-4">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[15px] font-semibold">热点排行</span>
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
                    <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">暂无统计样本</div>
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
                            className="w-full text-left p-2 -mx-2 rounded-xl hover:bg-[var(--bg-hover)] space-y-1.5 transition-colors cursor-pointer group"
                          >
                            <div className="flex items-center justify-between text-[12.5px] font-mono-num">
                              <span className={`font-code font-medium ${CATEGORY_TEXT[t.category] ?? ''}`}>{t.tool_name}</span>
                              <span className="text-[var(--text-muted)] group-hover:text-[var(--text-main)] transition-colors">
                                {t.count} 次 · {t.avg_latency_ms}ms
                              </span>
                            </div>
                            <div className="h-1.5 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                              <div
                                className={`h-full rounded-full transition-[width] duration-300 ease-out ${CATEGORY_COLOR[t.category] ?? 'bg-sky-400'}`}
                                style={{ width: `${pct}%` }}
                              />
                            </div>
                          </button>
                        );
                      })}
                    </div>
                  )
                ) : (ana?.top_targets ?? []).length === 0 ? (
                  <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">暂无目标统计</div>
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
                          className="w-full text-left p-2 -mx-2 rounded-xl hover:bg-[var(--bg-hover)] space-y-1.5 transition-colors cursor-pointer group"
                        >
                          <div className="flex items-center justify-between text-[12.5px] font-mono-num gap-2">
                            <span className={`truncate font-code font-medium ${CATEGORY_TEXT[t.category] ?? ''}`}>{t.target}</span>
                            <span className="text-[var(--text-muted)] group-hover:text-[var(--text-main)] shrink-0 transition-colors">
                              {t.count} 次
                            </span>
                          </div>
                          <div className="h-1.5 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                            <div
                              className={`h-full rounded-full transition-[width] duration-300 ease-out ${CATEGORY_COLOR[t.category] ?? 'bg-sky-400'}`}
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
                <div className="pt-3 border-t border-[var(--border-subtle)] flex flex-wrap gap-1.5 text-[12px] font-mono-num">
                  {(ana?.by_token ?? []).slice(0, 4).map((tk) => (
                    <button
                      key={tk.token_name}
                      type="button"
                      onClick={() => onNavigate('access')}
                      className="px-2.5 py-1 rounded-lg bg-[var(--bg-elevated)] border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer transition-colors"
                    >
                      {tk.token_name} <span className="text-[var(--text-main)] ml-1">{tk.count}</span>
                    </button>
                  ))}
                </div>
              )}
            </GlassCard>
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
                    前往对应模块 →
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
                    <div className="text-[11.5px] text-[var(--text-muted)]">估算载荷</div>
                    <div className="mt-1 font-semibold text-indigo-400">{fmtTokens(selectedAudit.est_tokens ?? 0)} tok</div>
                  </div>
                </div>
                <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--text-muted)]">发起 Agent</span>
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
                    <div className="text-[11.5px] text-[var(--text-muted)]">决策轨迹</div>
                    {selectedAudit.decision_steps!.map((st, idx) => (
                      <div key={idx} className="text-[12.5px] leading-relaxed text-[var(--text-main)]">
                        {idx + 1}. {st}
                      </div>
                    ))}
                  </div>
                )}
                <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-1.5">
                  <div className="text-[11.5px] text-[var(--text-muted)]">结果摘要</div>
                  <div className="text-[var(--text-main)] break-all leading-relaxed">{selectedAudit.privacy_summary || '—'}</div>
                </div>
                {(selectedAudit.args_preview || selectedAudit.response_preview) && (
                  <>
                    <PayloadPreviewBlock title="入参预览" content={selectedAudit.args_preview} maxHeight="max-h-40" />
                    <PayloadPreviewBlock title="返回结果预览" content={selectedAudit.response_preview} maxHeight="max-h-60" />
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
