import { useEffect, useState } from 'react';
import {
  Activity,
  ArrowUpRight,
  Bot,
  Database,
  KeyRound,
  Layers,
  Server,
  ShieldAlert,
} from 'lucide-react';
import {
  api,
  type AgentRuntimeSummary,
  type AnalyticsResponse,
  type AuditLog,
  type OverviewData,
} from '../lib/api';
import {
  GlassCard,
  PayloadTreemap,
  PayloadPreviewBlock,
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
  if (toolName.startsWith('repo_')) return 'code';
  if (toolName.startsWith('db_') || toolName.startsWith('redis_')) return 'databases';
  if (toolName.startsWith('ssh_') || toolName.startsWith('docker_')) return 'servers';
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
        // ignore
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
      <div className="space-y-5">
        <SkeletonBlock className="h-56" />
        <SkeletonBlock className="h-56" />
        <SkeletonBlock className="h-44" />
      </div>
    );
  }

  const { counts, audit_stats: stats } = data;
  const ana = analyticsRes?.analytics;
  const cacheStats = analyticsRes?.cache_stats;
  const totalCacheOps = (cacheStats?.hits ?? 0) + (cacheStats?.misses ?? 0);
  const cacheHitRate = totalCacheOps > 0 ? Math.round(((cacheStats?.hits ?? 0) / totalCacheOps) * 100) : 100;
  const allowRate = ana && ana.total_calls > 0 ? Math.round((ana.allow_calls / ana.total_calls) * 100) : 100;

  const latest = liveLogs[0] ?? null;
  const onlineAgents = runtimeAgents.filter((a) => a.online);
  const activeAgentLabel =
    latest?.client_name ||
    onlineAgents[0]?.client_name ||
    runtimeAgents[0]?.client_name ||
    '暂无活跃 Agent';
  const activeAgentSub = latest
    ? `${latest.token_name}${latest.client_version ? ` · v${latest.client_version.replace(/^v/i, '')}` : ''}`
    : onlineAgents[0]
    ? `${onlineAgents[0].token_name} · 在线`
    : '前往接入';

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
    <div className="flex-1 min-h-0 flex flex-col gap-4 overflow-hidden">
      <div className="shrink-0 flex items-center justify-between gap-3 flex-wrap">
        <SegmentedTabs
          value={viewTab}
          onChange={setViewTab}
          items={[
            { id: 'live', label: '实时概览' },
            { id: 'analytics', label: '工具统计与热力图' },
          ]}
        />
      </div>

      {viewTab === 'analytics' ? (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1">
          <MCPAnalyticsView workspaceId={workspaceId} />
        </div>
      ) : (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-5">
      {/* HERO: Live Gateway Routing */}
      <GlassCard className="p-6 space-y-5">
        <div className="flex items-center justify-between flex-wrap gap-3">
          <div className="flex items-center gap-2.5">
            <Activity className="w-4 h-4 text-emerald-400" />
            <span className="text-[15px] font-semibold">实时路由</span>
            <span className="text-[11px] font-mono-num px-2 py-0.5 rounded bg-emerald-500/12 text-emerald-400">LIVE</span>
          </div>
          <div className="flex items-center gap-2 text-[12px] font-mono-num">
            <button
              type="button"
              onClick={() => onNavigate('access')}
              className="px-2.5 py-1 rounded-lg bg-[var(--bg-elevated)] border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1.5 cursor-pointer transition"
            >
              <span className={`w-2 h-2 rounded-full ${onlineAgents.length > 0 ? 'bg-emerald-400' : 'bg-zinc-400'}`} />
              {onlineAgents.length > 0
                ? `${onlineAgents.length} 个 Agent 在线`
                : runtimeAgents.length > 0
                ? `${runtimeAgents.length} 个近期活跃`
                : '接入 Agent →'}
            </button>
            <span className="px-2.5 py-1 rounded-lg bg-[var(--bg-elevated)] border border-[var(--border-subtle)] text-[var(--text-muted)]">
              {counts.active_tokens} Tokens
            </span>
          </div>
        </div>

        {/* 3-Node Dynamic Routing Flow (Left: Real Agent | Center: Devgent Box | Right: Live Decision Capsule) */}
        <div className="flex flex-col lg:flex-row items-stretch lg:items-center gap-3">
          {/* Left Node: Active Agent */}
          <button
            type="button"
            onClick={() => onNavigate('access')}
            className="lg:w-[228px] shrink-0 p-4 rounded-2xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)]/55 flex flex-col items-center justify-center gap-1.5 text-center transition cursor-pointer group"
          >
            <div className="w-9 h-9 rounded-xl bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] flex items-center justify-center text-[var(--text-main)]">
              <Bot className="w-4.5 h-4.5 text-sky-400" />
            </div>
            <div className="flex items-center gap-1.5 text-[14px] font-semibold font-mono-num">
              <span className={`w-2 h-2 rounded-full ${latest || onlineAgents.length > 0 ? 'bg-emerald-400' : 'bg-zinc-500'}`} />
              <span className="truncate max-w-[170px]">{activeAgentLabel}</span>
            </div>
            <div className="text-[11.5px] font-mono-num text-[var(--text-muted)] truncate max-w-[190px]">{activeAgentSub}</div>
          </button>

          {/* Animated Flow Connector 1 */}
          <div className="hidden lg:flex items-center w-10 shrink-0">
            <svg viewBox="0 0 40 12" className="w-full h-3">
              <path
                d="M0 6 L40 6"
                fill="none"
                stroke={decisionIsDeny ? 'var(--accent-rose)' : 'var(--accent-cyan)'}
                strokeWidth="1.8"
                className="beam-flow"
              />
            </svg>
          </div>

          {/* Center Node: Devgent Box Gateway */}
          <div className="lg:w-[196px] shrink-0 p-4 rounded-2xl border border-[var(--border-bright)] bg-[var(--bg-elevated)]/80 flex flex-col items-center justify-center gap-1.5 text-center shadow-xs">
            <BrandMark size={32} />
            <div className="text-[14.5px] font-semibold">Devgent Box</div>
            <div className="text-[12.5px] font-code text-[var(--text-muted)]">{window.location.host}</div>
          </div>

          {/* Animated Flow Connector 2 */}
          <div className="hidden lg:flex items-center w-10 shrink-0">
            <svg viewBox="0 0 40 12" className="w-full h-3">
              <path
                d="M0 6 L40 6"
                fill="none"
                stroke={decisionIsDeny ? 'var(--accent-rose)' : decisionIsErr ? 'var(--accent-amber)' : 'var(--accent-emerald)'}
                strokeWidth="1.8"
                className="beam-flow"
              />
            </svg>
          </div>

          {/* Right Node: Live Decision Capsule */}
          <div
            onClick={() => latest && onNavigate(toolToTab(latest.tool_name))}
            className={`flex-1 min-w-0 px-5 py-4 rounded-2xl border flex items-center justify-between gap-4 transition ${
              latest ? 'cursor-pointer' : ''
            } ${
              decisionIsDeny
                ? 'border-rose-500/45 bg-rose-500/[0.06] hover:border-rose-400/70'
                : decisionIsErr
                ? 'border-amber-500/45 bg-amber-500/[0.06] hover:border-amber-400/70'
                : 'border-[var(--border-bright)]/70 bg-[var(--bg-elevated)]/45 hover:border-sky-400/60'
            }`}
          >
            {latest ? (
              <div className="flex items-center gap-3 min-w-0">
                <span
                  className={`w-2.5 h-2.5 rounded-full shrink-0 ${
                    decisionIsDeny ? 'bg-rose-500' : decisionIsErr ? 'bg-amber-400' : 'bg-emerald-400'
                  }`}
                />
                <div className="min-w-0">
                  <div className="flex items-center gap-2 flex-wrap font-mono-num text-[13.5px]">
                    <span className={`font-semibold ${decisionIsDeny ? 'text-rose-400' : 'text-[var(--accent-cyan)]'}`}>
                      {latest.tool_name}
                    </span>
                    {latest.target && <span className="text-[var(--text-main)] font-medium truncate">{latest.target}</span>}
                    <span className="text-[var(--text-muted)] text-[12px]">
                      {decisionIsDeny ? '已被护栏拦截' : decisionIsErr ? '执行返回错误' : '响应了这个请求'}
                    </span>
                  </div>
                  <div className="mt-1 text-[12.5px] font-mono-num text-[var(--text-sub)] truncate">
                    {latest.privacy_summary}
                    {latest.est_tokens ? ` · ≈${fmtTokens(latest.est_tokens)} tokens` : ''}
                  </div>
                </div>
              </div>
            ) : (
              <div className="flex items-center gap-3 text-[13.5px] font-mono-num text-[var(--text-muted)]">
                <span className="w-2.5 h-2.5 rounded-full bg-zinc-500/60" />
                <span>等待调用...</span>
              </div>
            )}
            {latest && <ArrowUpRight className="w-4 h-4 text-[var(--text-muted)] shrink-0" />}
          </div>
        </div>

        {/* 3 Minimal Counters + Human-Readable 3-Step Decision Trace */}
        <div className="pt-4 border-t border-[var(--border-subtle)] grid grid-cols-1 lg:grid-cols-12 gap-5 items-start">
          <div className="lg:col-span-8 space-y-2">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[13px] font-semibold text-[var(--text-sub)]">最近一次调用</span>
              {latest && (
                <div className="flex items-center gap-3 text-[12.5px] text-[var(--text-muted)]">
                  <button onClick={() => setSelectedAudit(latest)} className="hover:text-[var(--text-main)] cursor-pointer transition">
                    查看明细
                  </button>
                  <button
                    onClick={() => onNavigate(toolToTab(latest.tool_name))}
                    className="hover:text-[var(--accent-cyan)] cursor-pointer transition"
                  >
                    前往目标模块 →
                  </button>
                </div>
              )}
            </div>

            {latest ? (
              <ul className="space-y-1.5 text-[13px] font-mono-num text-[var(--text-sub)]">
                {(latest.decision_steps && latest.decision_steps.length > 0
                  ? latest.decision_steps
                  : [
                      `${latest.client_name || latest.token_name} 发起 ${latest.tool_name} → ${latest.target || 'workspace'}`,
                      latest.status === 'deny' ? `策略拦截：${latest.privacy_summary}` : 'Scope 与只读安全护栏校验通过',
                      `耗时 ${latest.latency_ms}ms · ${latest.privacy_summary}`,
                    ]
                ).map((step, idx) => (
                  <li key={idx} className="flex items-start gap-2.5 leading-relaxed">
                    <span
                      className={`mt-2 w-1.5 h-1.5 rounded-full shrink-0 ${
                        idx === 1 && decisionIsDeny ? 'bg-rose-500' : idx === 0 ? 'bg-sky-400' : 'bg-emerald-400'
                      }`}
                    />
                    <span className={idx === 1 && decisionIsDeny ? 'text-rose-400' : ''}>{step}</span>
                  </li>
                ))}
              </ul>
            ) : (
              <div className="text-[13px] text-[var(--text-muted)] flex items-center gap-3">
                <span>暂无调用记录</span>
                <button onClick={() => onNavigate('access')} className="text-[var(--accent-cyan)] hover:underline shrink-0 cursor-pointer">
                  去接入 →
                </button>
              </div>
            )}
          </div>

          <div className="lg:col-span-4 flex items-center lg:justify-end gap-6 pt-1">
            <div className="text-right">
              <div className="text-[24px] font-semibold font-mono-num leading-none">{stats.total_today}</div>
              <div className="mt-1 text-[12px] text-[var(--text-muted)]">今日请求</div>
            </div>
            <div className="text-right">
              <div className={`text-[24px] font-semibold font-mono-num leading-none ${stats.denied > 0 ? 'text-rose-400' : ''}`}>
                {stats.denied}
              </div>
              <div className="mt-1 text-[12px] text-[var(--text-muted)]">策略拦截</div>
            </div>
            <div className="text-right">
              <div className="text-[24px] font-semibold font-mono-num leading-none text-emerald-400">
                {(ana?.masked_hits ?? 0) + (cacheStats?.hits ?? 0)}
              </div>
              <div className="mt-1 text-[12px] text-[var(--text-muted)]">脱敏 / 缓存</div>
            </div>
          </div>
        </div>
      </GlassCard>

      {/* SECTION 2: Magpie-Inspired Tool Context Footprint Treemap + 4 Quick Asset Tiles */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-5">
        <GlassCard className="xl:col-span-8 p-6 space-y-4">
          <div className="flex items-start justify-between flex-wrap gap-4">
            <div>
              <div className="flex items-center gap-2 text-[14px] font-semibold">
                <Layers className="w-4 h-4 text-sky-400" />
                <span>载荷分布</span>
                <span className="text-[11.5px] font-mono-num px-2 py-0.5 rounded bg-emerald-500/12 text-emerald-400">
                  {range}
                </span>
                <button
                  type="button"
                  onClick={() => setViewTab('analytics')}
                  className="text-[12px] font-medium text-[var(--accent-primary)] hover:underline cursor-pointer ml-1"
                >
                  热力图与账单 →
                </button>
              </div>
              <div className="mt-2 flex items-baseline gap-2.5 flex-wrap font-mono-num">
                <span className="text-[30px] font-semibold tracking-tight leading-none">
                  {fmtTokens(ana?.total_est_tokens ?? 0)}
                </span>
                <span className="text-[13px] text-[var(--text-muted)]">
                  tokens · {((ana?.total_bytes ?? 0) / 1024).toFixed(1)} KB
                </span>
                {(ana?.total_saved_tokens ?? 0) > 0 && (
                  <span className="text-[12px] px-2 py-0.5 rounded-md bg-emerald-500/12 text-emerald-500 font-medium">
                    折叠已省 {fmtTokens(ana!.total_saved_tokens!)} tok
                  </span>
                )}
              </div>
            </div>

            <div className="min-w-[220px] space-y-1.5">
              <div className="flex items-center justify-between text-[12px] font-mono-num">
                <span className="text-[var(--text-muted)]">缓存命中</span>
                <span className="text-emerald-400 font-semibold">
                  {totalCacheOps > 0 ? `${cacheHitRate}%` : '—'}
                </span>
              </div>
              <div className="h-2 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                <div className="h-full rounded-full bg-emerald-500 transition-all duration-300" style={{ width: `${cacheHitRate}%` }} />
              </div>
              <div className="text-[11.5px] font-mono-num text-[var(--text-muted)] flex justify-between">
                <span>缓存 {cacheStats?.hits ?? 0}</span>
                <span>脱敏 {ana?.masked_hits ?? 0}</span>
              </div>
            </div>
          </div>

          <PayloadTreemap
            items={treemapItems}
            onSelect={(it) => onNavigate(CATEGORY_TO_TAB[it.category] ?? 'access')}
          />
        </GlassCard>

        {/* Right 2x2 Quick Asset Bento Tiles */}
        <div className="xl:col-span-4 grid grid-cols-2 gap-4">
          <GlassCard onClick={() => onNavigate('databases')} className="p-5 flex flex-col justify-between cursor-pointer group">
            <div className="flex items-center justify-between">
              <span className="w-8 h-8 rounded-lg bg-sky-500/12 border border-sky-500/20 flex items-center justify-center text-sky-400">
                <Database className="w-4 h-4" />
              </span>
              <ArrowUpRight className="w-4 h-4 text-[var(--text-muted)] opacity-0 group-hover:opacity-100 transition" />
            </div>
            <div className="mt-4">
              <div className="text-[26px] font-semibold font-mono-num leading-none">{counts.sql + counts.redis}</div>
              <div className="mt-1.5 text-[13px] text-[var(--text-muted)]">数据库</div>
            </div>
          </GlassCard>

          <GlassCard onClick={() => onNavigate('servers')} className="p-5 flex flex-col justify-between cursor-pointer group">
            <div className="flex items-center justify-between">
              <span className="w-8 h-8 rounded-lg bg-emerald-500/12 border border-emerald-500/20 flex items-center justify-center text-emerald-400">
                <Server className="w-4 h-4" />
              </span>
              <ArrowUpRight className="w-4 h-4 text-[var(--text-muted)] opacity-0 group-hover:opacity-100 transition" />
            </div>
            <div className="mt-4">
              <div className="text-[26px] font-semibold font-mono-num leading-none">{counts.ssh}</div>
              <div className="mt-1.5 text-[13px] text-[var(--text-muted)]">服务器</div>
            </div>
          </GlassCard>

          <GlassCard onClick={() => onNavigate('env')} className="p-5 flex flex-col justify-between cursor-pointer group">
            <div className="flex items-center justify-between">
              <span className="w-8 h-8 rounded-lg bg-amber-500/12 border border-amber-500/20 flex items-center justify-center text-amber-400">
                <KeyRound className="w-4 h-4" />
              </span>
              <ArrowUpRight className="w-4 h-4 text-[var(--text-muted)] opacity-0 group-hover:opacity-100 transition" />
            </div>
            <div className="mt-4">
              <div className="text-[26px] font-semibold font-mono-num leading-none">{counts.env_vars}</div>
              <div className="mt-1.5 text-[13px] text-[var(--text-muted)]">环境密钥</div>
            </div>
          </GlassCard>

          <GlassCard onClick={() => onNavigate('access')} className="p-5 flex flex-col justify-between cursor-pointer group">
            <div className="flex items-center justify-between">
              <span className="w-8 h-8 rounded-lg bg-rose-500/12 border border-rose-500/20 flex items-center justify-center text-rose-400">
                <ShieldAlert className="w-4 h-4" />
              </span>
              <ArrowUpRight className="w-4 h-4 text-[var(--text-muted)] opacity-0 group-hover:opacity-100 transition" />
            </div>
            <div className="mt-4">
              <div className="text-[26px] font-semibold font-mono-num leading-none text-rose-400">{stats.denied}</div>
              <div className="mt-1.5 text-[13px] text-[var(--text-muted)]">拦截</div>
            </div>
          </GlassCard>
        </div>
      </div>

      {/* SECTION 3: Calling Trend Chart & Hot Tools/Targets Ranking */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
        <GlassCard className="lg:col-span-7 p-6 space-y-5">
          <div className="flex items-center justify-between gap-3 flex-wrap">
            <div className="flex items-center gap-2.5">
              <Activity className="w-4 h-4 text-[var(--accent-primary)]" />
              <span className="text-[16px] font-semibold">调用趋势</span>
            </div>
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

          <StackedActivityChart buckets={ana?.buckets ?? []} height={140} />

          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 pt-1">
            <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
              <div className="text-[11.5px] text-[var(--text-muted)]">放行率</div>
              <div className="mt-1 text-[18px] font-semibold font-mono-num text-emerald-400">{allowRate}%</div>
            </div>
            <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
              <div className="text-[11.5px] text-[var(--text-muted)]">P95 延迟</div>
              <div className="mt-1 text-[18px] font-semibold font-mono-num text-sky-400">{ana?.p95_latency_ms ?? 0}ms</div>
            </div>
            <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
              <div className="text-[11.5px] text-[var(--text-muted)]">脱敏保护</div>
              <div className="mt-1 text-[18px] font-semibold font-mono-num text-amber-400">{ana?.masked_hits ?? 0} 次</div>
            </div>
            <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
              <div className="text-[11.5px] text-[var(--text-muted)]">活跃 Agent</div>
              <div className="mt-1 text-[18px] font-semibold font-mono-num text-indigo-400">{runtimeAgents.length}</div>
            </div>
          </div>
        </GlassCard>

        <GlassCard className="lg:col-span-5 p-6 flex flex-col justify-between gap-4">
          <div className="space-y-4">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[15px] font-semibold">热点分布</span>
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
                <div className="space-y-2">
                  {(ana?.top_tools ?? []).slice(0, 6).map((t) => {
                    const maxC = Math.max(1, ana?.top_tools?.[0]?.count ?? 1);
                    const pct = Math.max(8, Math.round((t.count / maxC) * 100));
                    return (
                      <button
                        key={t.tool_name}
                        type="button"
                        onClick={() => onNavigate(CATEGORY_TO_TAB[t.category] ?? 'access')}
                        className="w-full text-left p-2 -mx-2 rounded-xl hover:bg-[var(--bg-hover)] space-y-1 transition cursor-pointer group"
                      >
                        <div className="flex items-center justify-between text-[12.5px] font-mono-num">
                          <span className={`font-medium ${CATEGORY_TEXT[t.category] ?? ''}`}>{t.tool_name}</span>
                          <span className="text-[var(--text-muted)] group-hover:text-[var(--text-main)] transition">
                            {t.count} 次 · {t.avg_latency_ms}ms →
                          </span>
                        </div>
                        <div className="h-1.5 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                          <div className={`h-full rounded-full ${CATEGORY_COLOR[t.category] ?? 'bg-sky-400'}`} style={{ width: `${pct}%` }} />
                        </div>
                      </button>
                    );
                  })}
                </div>
              )
            ) : (ana?.top_targets ?? []).length === 0 ? (
              <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">暂无目标统计</div>
            ) : (
              <div className="space-y-2">
                {(ana?.top_targets ?? []).slice(0, 6).map((t) => {
                  const maxC = Math.max(1, ana?.top_targets?.[0]?.count ?? 1);
                  const pct = Math.max(8, Math.round((t.count / maxC) * 100));
                  return (
                    <button
                      key={t.target}
                      type="button"
                      onClick={() => onNavigate(CATEGORY_TO_TAB[t.category] ?? 'access')}
                      className="w-full text-left p-2 -mx-2 rounded-xl hover:bg-[var(--bg-hover)] space-y-1 transition cursor-pointer group"
                    >
                      <div className="flex items-center justify-between text-[12.5px] font-mono-num gap-2">
                        <span className={`truncate font-medium ${CATEGORY_TEXT[t.category] ?? ''}`}>{t.target}</span>
                        <span className="text-[var(--text-muted)] group-hover:text-[var(--text-main)] shrink-0 transition">{t.count} 次 →</span>
                      </div>
                      <div className="h-1.5 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                        <div className={`h-full rounded-full ${CATEGORY_COLOR[t.category] ?? 'bg-sky-400'}`} style={{ width: `${pct}%` }} />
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
                  className="px-2.5 py-1 rounded-lg bg-[var(--bg-elevated)] border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer transition"
                >
                  {tk.token_name} <span className="text-[var(--text-main)] ml-1">{tk.count}</span>
                </button>
              ))}
            </div>
          )}
        </GlassCard>
      </div>

      {/* SECTION 4: Live Audit Feed */}
      <GlassCard className="p-6">
        <div className="flex items-center justify-between mb-4">
          <div className="flex items-center gap-2.5">
            <span className="w-2 h-2 rounded-full bg-emerald-500" />
            <span className="text-[15px] font-semibold">实时活动</span>
          </div>
          <button onClick={() => onNavigate('access')} className="text-[13px] text-[var(--text-muted)] hover:text-[var(--text-main)] transition cursor-pointer">
            全部审计 →
          </button>
        </div>

        {liveLogs.length === 0 ? (
          <div className="py-10 text-center text-[13.5px] text-[var(--text-muted)]">暂无调用记录</div>
        ) : (
          <div className="divide-y divide-[var(--border-subtle)]">
            {liveLogs.map((log) => (
              <div
                key={log.id}
                onClick={() => setSelectedAudit(log)}
                className="py-3 flex items-center justify-between gap-4 hover:bg-[var(--bg-hover)] px-3 rounded-xl transition cursor-pointer"
              >
                <div className="flex items-center gap-3 min-w-0">
                  <span
                    className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                      log.status === 'allow' ? 'bg-emerald-500' : log.status === 'deny' ? 'bg-rose-500' : 'bg-amber-500'
                    }`}
                  />
                  {log.client_name && (
                    <span className="font-mono-num text-[11.5px] px-2 py-0.5 rounded bg-sky-500/12 text-sky-400 shrink-0">
                      {log.client_name}
                    </span>
                  )}
                  <span
                    className={`font-mono-num text-[12.5px] px-2 py-0.5 rounded-md shrink-0 ${
                      log.status === 'deny' ? 'bg-rose-500/12 text-rose-400' : 'bg-[var(--bg-elevated)] text-[var(--text-main)]'
                    }`}
                  >
                    {log.tool_name}
                  </span>
                  <span className="text-[13.5px] text-[var(--text-sub)] truncate">
                    {log.target ? <code className="font-mono-num text-[var(--accent-cyan)] mr-2">{log.target}</code> : null}
                    {log.privacy_summary}
                  </span>
                </div>
                <div className="flex items-center gap-3.5 shrink-0 font-mono-num text-[12px] text-[var(--text-muted)]">
                  {log.est_tokens ? <span>≈{fmtTokens(log.est_tokens)} tok</span> : null}
                  <span>{log.token_name}</span>
                  <span className={log.status === 'deny' ? 'text-rose-400' : 'text-[var(--text-sub)]'}>{log.latency_ms}ms</span>
                </div>
              </div>
            ))}
          </div>
        )}
      </GlassCard>

      {/* Audit Detail Drill-Down Drawer */}
      <SlideDrawer
        open={Boolean(selectedAudit)}
        title={selectedAudit ? `审计详情 · ${selectedAudit.tool_name}` : '审计详情'}
        onClose={() => setSelectedAudit(null)}
        footer={
          selectedAudit && (
            <div className="flex items-center justify-between">
              <button onClick={() => setSelectedAudit(null)} className="px-4 py-2 rounded-xl text-[13.5px] text-[var(--text-muted)] cursor-pointer">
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
                <div className="text-[11px] text-[var(--text-muted)]">状态</div>
                <div className={`mt-1 font-semibold uppercase ${selectedAudit.status === 'allow' ? 'text-emerald-400' : selectedAudit.status === 'deny' ? 'text-rose-400' : 'text-amber-400'}`}>
                  {selectedAudit.status}
                </div>
              </div>
              <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
                <div className="text-[11px] text-[var(--text-muted)]">耗时</div>
                <div className="mt-1 font-semibold text-sky-400">{selectedAudit.latency_ms} ms</div>
              </div>
              <div className="p-3 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)]">
                <div className="text-[11px] text-[var(--text-muted)]">估算载荷</div>
                <div className="mt-1 font-semibold text-indigo-400">{fmtTokens(selectedAudit.est_tokens ?? 0)} tok</div>
              </div>
            </div>
            <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">发起 Agent</span><span className="text-sky-400">{selectedAudit.client_name || '—'}{selectedAudit.client_version ? ` v${selectedAudit.client_version}` : ''}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">Token</span><span>{selectedAudit.token_name}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">时间</span><span>{selectedAudit.ts.replace('T', ' ').slice(0, 19)}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">工具</span><span className="text-[var(--accent-cyan)]">{selectedAudit.tool_name}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">目标</span><span className="truncate">{selectedAudit.target || '—'}</span></div>
            </div>
            {(selectedAudit.decision_steps?.length ?? 0) > 0 && (
              <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
                <div className="text-[11.5px] text-[var(--text-muted)]">网关决策轨迹</div>
                {selectedAudit.decision_steps!.map((st, idx) => (
                  <div key={idx} className="text-[12.5px] leading-relaxed text-[var(--text-main)]">
                    {idx + 1}. {st}
                  </div>
                ))}
              </div>
            )}
            <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-1.5">
              <div className="text-[11.5px] text-[var(--text-muted)]">脱敏摘要</div>
              <div className="text-[var(--text-main)] break-all leading-relaxed">{selectedAudit.privacy_summary || '—'}</div>
            </div>
            {selectedAudit.args_preview || selectedAudit.response_preview ? (
              <>
                <PayloadPreviewBlock title="入参预览（已脱敏 · ≤1KB）" content={selectedAudit.args_preview} maxHeight="max-h-40" />
                <PayloadPreviewBlock title="返回结果预览（头部截断 · ≤2KB）" content={selectedAudit.response_preview} maxHeight="max-h-60" />
              </>
            ) : (
              <div className="p-3 rounded-xl border border-dashed border-[var(--border-subtle)] text-[12px] text-[var(--text-muted)]">
                该条历史记录未包含入参/出参预览（旧版本写入或已被分层清理）；新发起的 MCP 调用会自动记录脱敏入参与返回头预览。
              </div>
            )}
          </div>
        )}
      </SlideDrawer>
        </div>
      )}
    </div>
  );
}
