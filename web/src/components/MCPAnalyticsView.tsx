import { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowDownUp,
  Bot,
  CalendarDays,
  Clock,
  Flame,
  Grid2x2,
  Layers,
  RefreshCw,
  Search,
  Sparkles,
  Wrench,
} from 'lucide-react';
import {
  api,
  type AuditLog,
  type AuditStorageStats,
  type CalendarHeatCell,
  type MatrixCell,
  type ToolBillingRow,
  type ToolObservabilityReport,
} from '../lib/api';
import { AetherSelect, GlassCard, PayloadPreviewBlock, SegmentedTabs, SkeletonBlock, SlideDrawer, useToast } from './Primitives';
import { AnimatedNumber } from './MotionCraft';

type RangeKey = '24h' | '7d' | '30d' | '90d';
type HeatView = 'time' | 'agent' | 'calendar';
type HeatMetric = 'tokens' | 'calls' | 'latency';
type SortKey = 'tokens' | 'calls' | 'avg_tokens' | 'saved_tokens' | 'p95_latency_ms' | 'error_rate';

function fmtTok(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return `${n}`;
}

function fmtLatency(ms: number): string {
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)}s`;
  return `${ms}ms`;
}

// Compute 0..4 intensity bucket using sqrt scaling so medium cells stay distinguishable next to spikes.
function heatLevel(val: number, maxVal: number): 0 | 1 | 2 | 3 | 4 {
  if (val <= 0 || maxVal <= 0) return 0;
  const r = Math.sqrt(val / maxVal);
  if (r <= 0.25) return 1;
  if (r <= 0.5) return 2;
  if (r <= 0.78) return 3;
  return 4;
}

// Theme-adaptive heat fill colors via CSS color-mix over semantic accent variables.
function heatCellStyle(level: 0 | 1 | 2 | 3 | 4, metric: HeatMetric): React.CSSProperties {
  if (level === 0) {
    return { background: 'var(--bg-elevated)', opacity: 0.48 };
  }
  const baseColor =
    metric === 'tokens'
      ? 'var(--accent-primary)'
      : metric === 'calls'
      ? 'var(--accent-indigo)'
      : 'var(--accent-amber)';
  const pct = level === 1 ? 24 : level === 2 ? 46 : level === 3 ? 72 : 96;
  return {
    background: `color-mix(in srgb, ${baseColor} ${pct}%, var(--bg-surface))`,
  };
}

function sourceBadgeMeta(source: string) {
  switch (source) {
    case 'upstream':
      return { text: '外部 MCP', cls: 'bg-indigo-500/12 text-indigo-400 border-indigo-500/25' };
    case 'custom':
      return { text: '自定义', cls: 'bg-amber-500/12 text-amber-500 border-amber-500/25' };
    default:
      return { text: '内置', cls: 'bg-emerald-500/12 text-emerald-500 border-emerald-500/25' };
  }
}

export function MCPAnalyticsView({ workspaceId }: { workspaceId: string }) {
  const [range, setRange] = useState<RangeKey>('7d');
  const [globalScope, setGlobalScope] = useState(false);
  const [report, setReport] = useState<ToolObservabilityReport | null>(null);
  const [loading, setLoading] = useState(false);

  const [heatView, setHeatView] = useState<HeatView>('time');
  const [heatMetric, setHeatMetric] = useState<HeatMetric>('tokens');
  const [hoverInfo, setHoverInfo] = useState<string>('');

  // Billing Table Filters & Sort
  const [sourceFilter, setSourceFilter] = useState<'all' | 'builtin' | 'upstream' | 'custom'>('all');
  const [searchTool, setSearchTool] = useState('');
  const [sortBy, setSortBy] = useState<SortKey>('tokens');
  const [sortAsc, setSortAsc] = useState(false);

  // Drill-down Audit Drawer
  const [drillTitle, setDrillTitle] = useState('');
  const [drillOpen, setDrillOpen] = useState(false);
  const [drillLogs, setDrillLogs] = useState<AuditLog[]>([]);
  const [drillLoading, setDrillLoading] = useState(false);

  // SQLite Tiered Storage Maintenance
  const toast = useToast();
  const [storage, setStorage] = useState<AuditStorageStats | null>(null);
  const [retainDays, setRetainDays] = useState('14');
  const [compacting, setCompacting] = useState(false);

  const effectiveWs = globalScope ? '' : workspaceId;

  const load = async () => {
    setLoading(true);
    try {
      const [rep, st] = await Promise.all([
        api.toolObservability(effectiveWs, range),
        api.getAuditStorage().catch(() => null),
      ]);
      setReport(rep);
      if (st) setStorage(st);
    } finally {
      setLoading(false);
    }
  };

  const handleCompactPayloads = async () => {
    setCompacting(true);
    try {
      const res = await api.compactAuditPayloads(Number(retainDays), true);
      setStorage(res.storage);
      toast(`已清理 ${res.cleared_rows} 条历史载荷（保留全部统计元数据），释放 ${(res.freed_bytes / 1024).toFixed(1)} KB`, 'ok');
    } catch (e: any) {
      toast(e?.message || '清理失败', 'err');
    } finally {
      setCompacting(false);
    }
  };

  useEffect(() => {
    load();
  }, [effectiveWs, range]);

  const openDrilldown = async (
    title: string,
    filters: { tool?: string; client?: string; date?: string }
  ) => {
    setDrillTitle(title);
    setDrillOpen(true);
    setDrillLoading(true);
    try {
      const logs = await api.listAudits(effectiveWs, 60, filters);
      setDrillLogs(logs);
    } catch {
      setDrillLogs([]);
    } finally {
      setDrillLoading(false);
    }
  };

  const metricVal = (cell: MatrixCell | CalendarHeatCell): number => {
    if (heatMetric === 'calls') return cell.calls;
    if (heatMetric === 'latency') return cell.avg_latency_ms;
    return cell.tokens;
  };

  const timeMax = useMemo(() => {
    let m = 0;
    for (const r of report?.matrix_time.rows ?? []) {
      for (const c of r.cells) {
        const v = metricVal(c);
        if (v > m) m = v;
      }
    }
    return m;
  }, [report, heatMetric]);

  const agentMax = useMemo(() => {
    let m = 0;
    for (const r of report?.matrix_agent.rows ?? []) {
      for (const c of r.cells) {
        const v = metricVal(c);
        if (v > m) m = v;
      }
    }
    return m;
  }, [report, heatMetric]);

  const calMax = useMemo(() => {
    let m = 0;
    for (const c of report?.calendar_84d ?? []) {
      const v = metricVal(c);
      if (v > m) m = v;
    }
    return m;
  }, [report, heatMetric]);

  // Organize calendar_84d into 7-row × N-week columns (Monday=0 .. Sunday=6)
  const calendarWeeks = useMemo(() => {
    const cells = report?.calendar_84d ?? [];
    if (cells.length === 0) return [] as (CalendarHeatCell | null)[][];
    const weeks: (CalendarHeatCell | null)[][] = [];
    let currentWeek: (CalendarHeatCell | null)[] = new Array(7).fill(null);
    for (const cell of cells) {
      if (cell.weekday === 0 && currentWeek.some((x) => x !== null)) {
        weeks.push(currentWeek);
        currentWeek = new Array(7).fill(null);
      }
      currentWeek[cell.weekday] = cell;
    }
    if (currentWeek.some((x) => x !== null)) {
      weeks.push(currentWeek);
    }
    return weeks;
  }, [report]);

  const sortedTools = useMemo(() => {
    const q = searchTool.trim().toLowerCase();
    const filtered = (report?.tools ?? []).filter((t) => {
      if (sourceFilter !== 'all' && t.source !== sourceFilter) return false;
      if (q && !t.tool_name.toLowerCase().includes(q) && !t.source_label.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
    const dir = sortAsc ? 1 : -1;
    return [...filtered].sort((a, b) => {
      const diff = (a[sortBy] - b[sortBy]) * dir;
      if (diff !== 0) return diff;
      return b.calls - a.calls;
    });
  }, [report, sourceFilter, searchTool, sortBy, sortAsc]);

  const toggleSort = (key: SortKey) => {
    if (sortBy === key) {
      setSortAsc((v) => !v);
    } else {
      setSortBy(key);
      setSortAsc(false);
    }
  };

  if (!report && loading) {
    return (
      <div className="space-y-4">
        <SkeletonBlock className="h-24" />
        <SkeletonBlock className="h-72" />
        <SkeletonBlock className="h-64" />
      </div>
    );
  }

  const sum = report?.summary;
  const maxSourceTok = Math.max(1, ...(report?.sources ?? []).map((s) => s.tokens));

  return (
    <div className="space-y-5">
      {/* Top Controls: Scope + Range + Refresh */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5 flex-wrap">
          <SegmentedTabs
            value={range}
            onChange={setRange}
            items={[
              { id: '24h', label: '24 小时' },
              { id: '7d', label: '近 7 天' },
              { id: '30d', label: '近 30 天' },
              { id: '90d', label: '近 12 周' },
            ]}
          />
          <div className="inline-flex items-center p-1 rounded-xl bg-[var(--pill-bg)] border border-[var(--border-subtle)] text-[12px]">
            <button
              type="button"
              onClick={() => setGlobalScope(false)}
              className={`px-2.5 py-1 rounded-lg font-medium transition cursor-pointer ${
                !globalScope
                  ? 'bg-[var(--bg-surface)] text-[var(--text-main)] shadow-xs'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
              }`}
            >
              当前项目
            </button>
            <button
              type="button"
              onClick={() => setGlobalScope(true)}
              className={`px-2.5 py-1 rounded-lg font-medium transition cursor-pointer ${
                globalScope
                  ? 'bg-[var(--bg-surface)] text-[var(--text-main)] shadow-xs'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
              }`}
            >
              全部项目
            </button>
          </div>
        </div>

        <button
          type="button"
          onClick={load}
          className="btn-press px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface)] text-[12.5px] font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1.5 cursor-pointer"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          刷新统计
        </button>
      </div>

      {/* 5 Executive KPI Cards */}
      <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-5 gap-3.5">
        <GlassCard spotlight className="p-4 space-y-1">
          <div className="text-[12px] text-[var(--text-muted)] flex items-center justify-between">
            <span>返回载荷 Token</span>
            <Flame className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
          </div>
          <div className="text-[22px] font-semibold font-mono-num text-[var(--text-main)] leading-tight">
            <AnimatedNumber value={sum?.total_tokens ?? 0} format={fmtTok} />
          </div>
          <div className="text-[11.5px] font-mono-num text-emerald-500">
            {(sum?.total_saved_tokens ?? 0) > 0
              ? `折叠已省 ${fmtTok(sum!.total_saved_tokens)} tok`
              : '未触发大载荷折叠'}
          </div>
        </GlassCard>

        <GlassCard spotlight className="p-4 space-y-1">
          <div className="text-[12px] text-[var(--text-muted)] flex items-center justify-between">
            <span>工具调用总次</span>
            <Activity className="w-3.5 h-3.5 text-indigo-400" />
          </div>
          <div className="text-[22px] font-semibold font-mono-num text-[var(--text-main)] leading-tight">
            <AnimatedNumber value={sum?.total_calls ?? 0} />
          </div>
          <div className="text-[11.5px] font-mono-num text-[var(--text-sub)]">
            放行率 {sum?.total_calls ? `${sum.allow_rate}%` : '—'}
          </div>
        </GlassCard>

        <GlassCard spotlight className="p-4 space-y-1">
          <div className="text-[12px] text-[var(--text-muted)] flex items-center justify-between">
            <span>响应延迟 (P95)</span>
            <Clock className="w-3.5 h-3.5 text-amber-500" />
          </div>
          <div className="text-[22px] font-semibold font-mono-num text-[var(--text-main)] leading-tight">
            <AnimatedNumber value={sum?.p95_latency_ms ?? 0} format={fmtLatency} />
          </div>
          <div className="text-[11.5px] font-mono-num text-[var(--text-sub)]">
            均值 {fmtLatency(sum?.avg_latency_ms ?? 0)}
          </div>
        </GlassCard>

        <GlassCard spotlight className="p-4 space-y-1">
          <div className="text-[12px] text-[var(--text-muted)] flex items-center justify-between">
            <span>活跃工具 / Agent</span>
            <Wrench className="w-3.5 h-3.5 text-sky-400" />
          </div>
          <div className="text-[22px] font-semibold font-mono-num text-[var(--text-main)] leading-tight">
            <AnimatedNumber value={sum?.unique_tools ?? 0} />{' '}
            <span className="text-[13px] font-normal text-[var(--text-muted)]">
              / <AnimatedNumber value={sum?.unique_agents ?? 0} />
            </span>
          </div>
          <div className="text-[11.5px] text-[var(--text-sub)]">穿透统计真实工具归因</div>
        </GlassCard>

        <GlassCard spotlight className="p-4 space-y-1">
          <div className="text-[12px] text-[var(--text-muted)] flex items-center justify-between">
            <span>拦截与报错</span>
            <AlertTriangle className="w-3.5 h-3.5 text-rose-400" />
          </div>
          <div
            className={`text-[22px] font-semibold font-mono-num leading-tight ${
              (sum?.deny_calls ?? 0) + (sum?.error_calls ?? 0) > 0 ? 'text-rose-400' : 'text-[var(--text-main)]'
            }`}
          >
            <AnimatedNumber value={(sum?.deny_calls ?? 0) + (sum?.error_calls ?? 0)} />
          </div>
          <div className="text-[11.5px] font-mono-num text-[var(--text-sub)]">
            拦截 {sum?.deny_calls ?? 0} · 报错 {sum?.error_calls ?? 0}
          </div>
        </GlassCard>
      </div>

      {/* Auto-generated Actionable Insights */}
      {(report?.insights.length ?? 0) > 0 && (
        <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
          {report!.insights.map((ins, idx) => (
            <button
              key={idx}
              type="button"
              onClick={() => ins.tool && openDrilldown(`工具明细 · ${ins.tool}`, { tool: ins.tool })}
              className={`text-left p-3.5 rounded-2xl border transition flex items-start gap-2.5 ${
                ins.tool ? 'cursor-pointer hover:brightness-105' : 'cursor-default'
              } ${
                ins.level === 'warn'
                  ? 'border-amber-500/30 bg-amber-500/[0.06]'
                  : ins.level === 'tip'
                  ? 'border-indigo-500/30 bg-indigo-500/[0.06]'
                  : 'border-[var(--border-subtle)] bg-[var(--bg-surface)]'
              }`}
            >
              <Sparkles
                className={`w-4 h-4 mt-0.5 shrink-0 ${
                  ins.level === 'warn' ? 'text-amber-500' : 'text-indigo-400'
                }`}
              />
              <div className="min-w-0">
                <div className="text-[12.5px] font-semibold text-[var(--text-main)] leading-snug">{ins.title}</div>
                <div className="text-[11.5px] text-[var(--text-muted)] mt-0.5 leading-relaxed">{ins.detail}</div>
              </div>
            </button>
          ))}
        </div>
      )}

      {/* ================================================================= */}
      {/* INTERACTIVE 3-VIEW HEATMAP CARD                                    */}
      {/* ================================================================= */}
      <GlassCard className="p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2 flex-wrap">
            <div className="inline-flex items-center p-1 rounded-xl bg-[var(--pill-bg)] border border-[var(--border-subtle)] gap-0.5 text-[12.5px]">
              <button
                type="button"
                onClick={() => {
                  setHeatView('time');
                  setHoverInfo('');
                }}
                className={`px-3 py-1 rounded-lg font-medium flex items-center gap-1.5 transition cursor-pointer ${
                  heatView === 'time'
                    ? 'bg-[var(--bg-surface)] text-[var(--text-main)] shadow-xs'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                }`}
              >
                <Grid2x2 className="w-3.5 h-3.5" />
                工具 × 时间
              </button>
              <button
                type="button"
                onClick={() => {
                  setHeatView('agent');
                  setHoverInfo('');
                }}
                className={`px-3 py-1 rounded-lg font-medium flex items-center gap-1.5 transition cursor-pointer ${
                  heatView === 'agent'
                    ? 'bg-[var(--bg-surface)] text-[var(--text-main)] shadow-xs'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                }`}
              >
                <Bot className="w-3.5 h-3.5" />
                Agent × 工具
              </button>
              <button
                type="button"
                onClick={() => {
                  setHeatView('calendar');
                  setHoverInfo('');
                }}
                className={`px-3 py-1 rounded-lg font-medium flex items-center gap-1.5 transition cursor-pointer ${
                  heatView === 'calendar'
                    ? 'bg-[var(--bg-surface)] text-[var(--text-main)] shadow-xs'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                }`}
              >
                <CalendarDays className="w-3.5 h-3.5" />
                近 12 周日历
              </button>
            </div>
          </div>

          <div className="flex items-center gap-3 flex-wrap">
            {/* Metric Toggle */}
            <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--pill-bg)] border border-[var(--border-subtle)] text-[11.5px]">
              {(
                [
                  { id: 'tokens', label: 'Token 消耗' },
                  { id: 'calls', label: '调用次数' },
                  { id: 'latency', label: '平均延迟' },
                ] as const
              ).map((m) => (
                <button
                  key={m.id}
                  type="button"
                  onClick={() => setHeatMetric(m.id)}
                  className={`px-2.5 py-1 rounded-md font-medium transition cursor-pointer ${
                    heatMetric === m.id
                      ? 'bg-[var(--bg-surface)] text-[var(--text-main)] shadow-xs'
                      : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                  }`}
                >
                  {m.label}
                </button>
              ))}
            </div>

            {/* 5-step Adaptive Heat Legend */}
            <div className="flex items-center gap-1 text-[11.5px] text-[var(--text-muted)]">
              <span>低</span>
              {([0, 1, 2, 3, 4] as const).map((lv) => (
                <span
                  key={lv}
                  className="w-3 h-3 rounded-[3px] border border-[var(--border-subtle)]/60"
                  style={heatCellStyle(lv, heatMetric)}
                />
              ))}
              <span>高</span>
            </div>
          </div>
        </div>

        {/* Live Hover Readout Strip */}
        <div className="min-h-[22px] text-[12px] font-mono-num text-[var(--text-sub)] flex items-center justify-between gap-2">
          <span>{hoverInfo || ''}</span>
        </div>

        {/* HEATMAP VIEW 1: Tool × Time Matrix */}
        {heatView === 'time' && (
          (report?.matrix_time.rows.length ?? 0) === 0 ? (
            <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">
              当前时间范围内暂无工具调用记录
            </div>
          ) : (
            <div className="overflow-x-auto pb-1">
              <div className="min-w-[680px] space-y-1">
                {/* Column Header */}
                <div className="flex items-center gap-1">
                  <div className="w-[210px] shrink-0 text-[11.5px] text-[var(--text-muted)] pl-1">
                    Top 工具（点击行钻取）
                  </div>
                  <div
                    className="flex-1 grid gap-1"
                    style={{ gridTemplateColumns: `repeat(${report!.matrix_time.columns.length}, minmax(0, 1fr))` }}
                  >
                    {report!.matrix_time.columns.map((col, idx) => (
                      <div
                        key={col + idx}
                        className="text-center font-mono-num text-[10px] text-[var(--text-muted)] truncate"
                      >
                        {report!.matrix_time.columns.length > 16 && idx % 2 === 1 ? '' : col}
                      </div>
                    ))}
                  </div>
                  <div className="w-[68px] shrink-0 text-right text-[11.5px] text-[var(--text-muted)] pr-1">
                    {heatMetric === 'calls' ? '总次' : '总 Tok'}
                  </div>
                </div>

                {/* Matrix Rows */}
                {report!.matrix_time.rows.map((row) => {
                  const dotColor =
                    row.source === 'upstream'
                      ? 'bg-indigo-400'
                      : row.source === 'custom'
                      ? 'bg-amber-400'
                      : 'bg-emerald-400';
                  return (
                    <div key={row.key} className="flex items-center gap-1 group">
                      <button
                        type="button"
                        onClick={() => openDrilldown(`工具明细 · ${row.label}`, { tool: row.key })}
                        title={`${row.label} (${row.source_label || ''})`}
                        className="w-[210px] shrink-0 flex items-center gap-1.5 text-left px-1.5 py-1 rounded-lg hover:bg-[var(--bg-hover)] cursor-pointer transition"
                      >
                        <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${dotColor}`} />
                        <span className="font-code text-[11.5px] text-[var(--text-main)] truncate">{row.label}</span>
                      </button>

                      <div
                        className="flex-1 grid gap-1"
                        style={{ gridTemplateColumns: `repeat(${row.cells.length}, minmax(0, 1fr))` }}
                      >
                        {row.cells.map((cell, cIdx) => {
                          const lv = heatLevel(metricVal(cell), timeMax);
                          const colLbl = report!.matrix_time.columns[cIdx];
                          const summaryTxt = `${row.label} · ${range === '24h' ? colLbl + ':00' : colLbl} · ${cell.calls} 次 · ${fmtTok(cell.tokens)} tok · 均耗时 ${fmtLatency(cell.avg_latency_ms)}${cell.errors > 0 ? ` · 异常 ${cell.errors}` : ''}`;
                          return (
                            <button
                              key={cIdx}
                              type="button"
                              onMouseEnter={() => setHoverInfo(summaryTxt)}
                              onMouseLeave={() => setHoverInfo('')}
                              onClick={() =>
                                cell.calls > 0 &&
                                openDrilldown(`工具明细 · ${row.label}`, { tool: row.key })
                              }
                              title={summaryTxt}
                              className={`h-6 rounded-[5px] border transition-transform ${
                                cell.errors > 0
                                  ? 'border-rose-500/60'
                                  : 'border-[var(--border-subtle)]/40'
                              } ${cell.calls > 0 ? 'hover:scale-110 cursor-pointer' : 'cursor-default'}`}
                              style={heatCellStyle(lv, heatMetric)}
                            />
                          );
                        })}
                      </div>

                      <div className="w-[68px] shrink-0 text-right font-mono-num text-[11.5px] text-[var(--text-sub)] pr-1">
                        {heatMetric === 'calls' ? row.total_calls : fmtTok(row.total_tokens)}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )
        )}

        {/* HEATMAP VIEW 2: Agent × Tool Matrix */}
        {heatView === 'agent' && (
          (report?.matrix_agent.rows.length ?? 0) === 0 ? (
            <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">
              当前时间范围内暂无 Agent 调用记录
            </div>
          ) : (
            <div className="overflow-x-auto pb-1">
              <div className="min-w-[660px] space-y-1.5">
                <div className="flex items-end gap-1.5">
                  <div className="w-[155px] shrink-0 text-[11.5px] text-[var(--text-muted)] pl-1">Agent 客户端</div>
                  <div
                    className="flex-1 grid gap-1.5"
                    style={{ gridTemplateColumns: `repeat(${report!.matrix_agent.columns.length}, minmax(0, 1fr))` }}
                  >
                    {report!.matrix_agent.columns.map((tool) => (
                      <div
                        key={tool}
                        title={tool}
                        className="text-center font-code text-[10.5px] text-[var(--text-sub)] truncate px-0.5"
                      >
                        {tool.replace(/^ext_[^_]+__/, '')}
                      </div>
                    ))}
                  </div>
                  <div className="w-[68px] shrink-0 text-right text-[11.5px] text-[var(--text-muted)] pr-1">合计</div>
                </div>

                {report!.matrix_agent.rows.map((row) => (
                  <div key={row.key} className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => openDrilldown(`Agent 明细 · ${row.label}`, { client: row.key })}
                      className="w-[155px] shrink-0 text-left px-2 py-1.5 rounded-lg hover:bg-[var(--bg-hover)] font-medium text-[12px] text-[var(--text-main)] truncate cursor-pointer transition"
                    >
                      {row.label}
                    </button>

                    <div
                      className="flex-1 grid gap-1.5"
                      style={{ gridTemplateColumns: `repeat(${row.cells.length}, minmax(0, 1fr))` }}
                    >
                      {row.cells.map((cell, cIdx) => {
                        const toolName = report!.matrix_agent.columns[cIdx];
                        const lv = heatLevel(metricVal(cell), agentMax);
                        const txt = `${row.label} → ${toolName} · ${cell.calls} 次 · ${fmtTok(cell.tokens)} tok · 均耗时 ${fmtLatency(cell.avg_latency_ms)}`;
                        return (
                          <button
                            key={cIdx}
                            type="button"
                            onMouseEnter={() => setHoverInfo(txt)}
                            onMouseLeave={() => setHoverInfo('')}
                            onClick={() =>
                              cell.calls > 0 &&
                              openDrilldown(`${row.label} · ${toolName}`, { client: row.key, tool: toolName })
                            }
                            title={txt}
                            className={`h-8 rounded-md border font-mono-num text-[10.5px] flex items-center justify-center transition-transform ${
                              cell.errors > 0 ? 'border-rose-500/60' : 'border-[var(--border-subtle)]/40'
                            } ${cell.calls > 0 ? 'hover:scale-105 cursor-pointer text-[var(--text-main)] font-medium' : 'cursor-default text-transparent'}`}
                            style={heatCellStyle(lv, heatMetric)}
                          >
                            {cell.calls > 0
                              ? heatMetric === 'calls'
                                ? cell.calls
                                : heatMetric === 'latency'
                                ? fmtLatency(cell.avg_latency_ms)
                                : fmtTok(cell.tokens)
                              : ''}
                          </button>
                        );
                      })}
                    </div>

                    <div className="w-[68px] shrink-0 text-right font-mono-num text-[11.5px] text-[var(--text-sub)] pr-1">
                      {heatMetric === 'calls' ? row.total_calls : fmtTok(row.total_tokens)}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )
        )}

        {/* HEATMAP VIEW 3: GitHub-style 12-Week Calendar Heatmap */}
        {heatView === 'calendar' && (
          <div className="overflow-x-auto pb-1">
            <div className="inline-flex gap-2 items-start min-w-full justify-between">
              <div className="flex gap-2">
                {/* Weekday Axis */}
                <div className="flex flex-col gap-1.5 pt-5 text-[11.5px] text-[var(--text-muted)] pr-1 select-none">
                  {['一', '', '三', '', '五', '', '日'].map((d, i) => (
                    <div key={i} className="h-[18px] leading-[18px] w-4 text-right">
                      {d}
                    </div>
                  ))}
                </div>

                {/* Week Columns */}
                <div className="flex gap-1.5">
                  {calendarWeeks.map((week, wIdx) => {
                    const firstValid = week.find((c) => c !== null);
                    const prevFirst = wIdx > 0 ? calendarWeeks[wIdx - 1].find((c) => c !== null) : null;
                    const monthLabel =
                      firstValid && (!prevFirst || firstValid.date.slice(0, 7) !== prevFirst.date.slice(0, 7))
                        ? firstValid.date.slice(5, 7) + '月'
                        : '';
                    return (
                      <div key={wIdx} className="flex flex-col gap-1.5">
                        <div className="h-3.5 text-[10px] font-mono-num text-[var(--text-muted)] leading-none">
                          {monthLabel}
                        </div>
                        {week.map((cell, dIdx) => {
                          if (!cell) {
                            return <div key={dIdx} className="w-[18px] h-[18px]" />;
                          }
                          const lv = heatLevel(metricVal(cell), calMax);
                          const txt = `${cell.date} · ${cell.calls} 次调用 · ${fmtTok(cell.tokens)} tok${
                            cell.saved_tokens > 0 ? ` · 折叠省 ${fmtTok(cell.saved_tokens)}` : ''
                          }${cell.errors > 0 ? ` · 异常 ${cell.errors}` : ''}`;
                          return (
                            <button
                              key={cell.date}
                              type="button"
                              onMouseEnter={() => setHoverInfo(txt)}
                              onMouseLeave={() => setHoverInfo('')}
                              onClick={() =>
                                cell.calls > 0 && openDrilldown(`当日调用明细 · ${cell.date}`, { date: cell.date })
                              }
                              title={txt}
                              className={`w-[18px] h-[18px] rounded-[4px] border transition-transform ${
                                cell.errors > 0 ? 'border-rose-500/60' : 'border-[var(--border-subtle)]/50'
                              } ${cell.calls > 0 ? 'hover:scale-125 cursor-pointer' : 'cursor-default'}`}
                              style={heatCellStyle(lv, heatMetric)}
                            />
                          );
                        })}
                      </div>
                    );
                  })}
                </div>
              </div>

              {/* 12-week compact totals */}
              <div className="hidden lg:flex flex-col justify-center gap-2 pl-4 border-l border-[var(--border-subtle)] min-w-[180px] text-[12px] font-mono-num">
                <div className="text-[var(--text-muted)]">近 12 周累计</div>
                <div>
                  <span className="text-[var(--text-muted)]">活跃天数：</span>
                  <span className="font-semibold text-[var(--text-main)]">
                    {(report?.calendar_84d ?? []).filter((c) => c.calls > 0).length} 天
                  </span>
                </div>
                <div>
                  <span className="text-[var(--text-muted)]">累计调用：</span>
                  <span className="font-semibold text-[var(--text-main)]">
                    {(report?.calendar_84d ?? []).reduce((a, b) => a + b.calls, 0)} 次
                  </span>
                </div>
                <div>
                  <span className="text-[var(--text-muted)]">累计载荷：</span>
                  <span className="font-semibold text-[var(--accent-primary)]">
                    {fmtTok((report?.calendar_84d ?? []).reduce((a, b) => a + b.tokens, 0))} tok
                  </span>
                </div>
              </div>
            </div>
          </div>
        )}
      </GlassCard>

      {/* ================================================================= */}
      {/* SOURCE BREAKDOWN + SORTABLE TOOL BILLING TABLE                     */}
      {/* ================================================================= */}
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-5">
        {/* Source / MCP Server Cost Breakdown */}
        <GlassCard className="xl:col-span-4 p-5 space-y-3.5">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2 text-[14.5px] font-semibold">
              <Layers className="w-4 h-4 text-sky-400" />
              来源与 MCP 消耗占比
            </div>
            <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">
              {report?.sources.length ?? 0} 分组
            </span>
          </div>

          {(report?.sources.length ?? 0) === 0 ? (
            <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">暂无来源统计数据</div>
          ) : (
            <div className="space-y-3">
              {report!.sources.map((src) => {
                const pctBar = Math.max(4, Math.round((src.tokens / maxSourceTok) * 100));
                const barColor =
                  src.source === 'upstream'
                    ? 'var(--accent-indigo)'
                    : src.source === 'custom'
                    ? 'var(--accent-amber)'
                    : 'var(--accent-primary)';
                return (
                  <div key={src.label} className="space-y-1.5">
                    <div className="flex items-center justify-between gap-2 text-[12.5px]">
                      <span className="font-medium text-[var(--text-main)] truncate">{src.label}</span>
                      <span className="font-mono-num text-[var(--text-sub)] shrink-0">
                        {fmtTok(src.tokens)} tok ({src.share_pct}%)
                      </span>
                    </div>
                    <div className="h-2 rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                      <div
                        className="h-full rounded-full transition-[width] duration-300 ease-out"
                        style={{ width: `${pctBar}%`, background: barColor }}
                      />
                    </div>
                    <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                      <span>
                        {src.calls} 次 · {src.tool_count} 工具
                      </span>
                      <span>
                        均耗时 {fmtLatency(src.avg_latency_ms)}
                        {src.saved_tokens > 0 ? ` · 省 ${fmtTok(src.saved_tokens)}` : ''}
                      </span>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </GlassCard>

        {/* Full Sortable Tool Consumption Billing Table */}
        <GlassCard className="xl:col-span-8 p-5 space-y-3.5 overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex items-center gap-2 flex-wrap">
              <span className="text-[14.5px] font-semibold">工具消耗账单明细</span>
              <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--pill-bg)] border border-[var(--border-subtle)] text-[11.5px]">
                {(
                  [
                    { id: 'all', label: '全部' },
                    { id: 'builtin', label: '内置' },
                    { id: 'upstream', label: '外部 MCP' },
                    { id: 'custom', label: '自定义' },
                  ] as const
                ).map((f) => (
                  <button
                    key={f.id}
                    type="button"
                    onClick={() => setSourceFilter(f.id)}
                    className={`px-2 py-0.5 rounded-md font-medium transition cursor-pointer ${
                      sourceFilter === f.id
                        ? 'bg-[var(--bg-surface)] text-[var(--text-main)] shadow-xs'
                        : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                    }`}
                  >
                    {f.label}
                  </button>
                ))}
              </div>
            </div>

            <div className="relative w-48">
              <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
              <input
                value={searchTool}
                onChange={(e) => setSearchTool(e.target.value)}
                placeholder="筛选工具名..."
                className="field-input w-full pl-8 pr-2.5 py-1 text-[12px] font-code"
              />
            </div>
          </div>

          {sortedTools.length === 0 ? (
            <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">暂无匹配的工具消耗记录</div>
          ) : (
            <div className="overflow-x-auto">
              <table className="data-grid-lite w-full text-left border-collapse text-[12.5px]">
                <thead>
                  <tr className="border-b border-[var(--border-subtle)] text-[11.5px] text-[var(--text-muted)] select-none">
                    <th className="py-2 pr-3 font-medium">工具与来源</th>
                    {(
                      [
                        { k: 'calls', label: '调用' },
                        { k: 'tokens', label: '总 Token' },
                        { k: 'avg_tokens', label: '单次均值' },
                        { k: 'saved_tokens', label: '网关省流' },
                        { k: 'p95_latency_ms', label: 'P95 延迟' },
                        { k: 'error_rate', label: '异常率' },
                      ] as const
                    ).map((col) => (
                      <th key={col.k} className="py-2 px-2 font-medium text-right">
                        <button
                          type="button"
                          onClick={() => toggleSort(col.k)}
                          className={`inline-flex items-center gap-1 hover:text-[var(--text-main)] cursor-pointer ${
                            sortBy === col.k ? 'text-[var(--accent-primary)] font-semibold' : ''
                          }`}
                        >
                          {col.label}
                          <ArrowDownUp className="w-3 h-3 opacity-60" />
                        </button>
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border-subtle)]/60">
                  {sortedTools.map((row: ToolBillingRow) => {
                    const sb = sourceBadgeMeta(row.source);
                    return (
                      <tr
                        key={row.tool_name}
                        onClick={() => openDrilldown(`工具调用明细 · ${row.tool_name}`, { tool: row.tool_name })}
                        className="hover:bg-[var(--bg-hover)] transition cursor-pointer"
                      >
                        <td className="py-2.5 pr-3">
                          <div className="flex items-center gap-2 min-w-0">
                            <span className={`text-[10px] px-1.5 py-0.5 rounded border shrink-0 ${sb.cls}`}>
                              {sb.text}
                            </span>
                            <div className="min-w-0">
                              <div className="font-code font-semibold text-[var(--text-main)] truncate max-w-[240px]">
                                {row.tool_name}
                              </div>
                              <div className="text-[11px] text-[var(--text-muted)] truncate">{row.source_label}</div>
                            </div>
                          </div>
                        </td>
                        <td className="py-2.5 px-2 text-right font-mono-num text-[var(--text-main)]">{row.calls}</td>
                        <td className="py-2.5 px-2 text-right font-mono-num">
                          <div className="font-semibold text-[var(--text-main)]">{fmtTok(row.tokens)}</div>
                          <div className="mt-1 h-1 w-16 ml-auto rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                            <div
                              className="h-full rounded-full"
                              style={{
                                width: `${Math.min(100, Math.max(4, row.token_share_pct))}%`,
                                background: 'var(--accent-primary)',
                              }}
                            />
                          </div>
                        </td>
                        <td className="py-2.5 px-2 text-right font-mono-num text-[var(--text-sub)]">
                          {fmtTok(row.avg_tokens)}
                        </td>
                        <td className="py-2.5 px-2 text-right font-mono-num">
                          {row.saved_tokens > 0 ? (
                            <div className="inline-flex flex-col items-end">
                              <span className="text-emerald-500 font-medium">+{fmtTok(row.saved_tokens)}</span>
                              <span className="text-[10px] text-emerald-500/80">
                                -{Math.round((row.saved_tokens / Math.max(1, row.tokens + row.saved_tokens)) * 100)}%
                              </span>
                            </div>
                          ) : (
                            <span className="text-[var(--text-muted)]">—</span>
                          )}
                        </td>
                        <td className="py-2.5 px-2 text-right font-mono-num text-[var(--text-sub)]">
                          <div>{fmtLatency(row.p95_latency_ms)}</div>
                          <div className="mt-1 h-1 w-14 ml-auto rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                            <div
                              className={`h-full rounded-full ${row.p95_latency_ms > 500 ? 'bg-amber-500' : 'bg-sky-500/80'}`}
                              style={{ width: `${Math.min(100, Math.max(6, Math.round((row.p95_latency_ms / 600) * 100)))}%` }}
                            />
                          </div>
                        </td>
                        <td className="py-2.5 pl-2 text-right font-mono-num">
                          <span className={row.error_rate > 0 ? 'text-rose-400 font-medium' : 'text-[var(--text-muted)]'}>
                            {row.error_rate > 0 ? `${row.error_rate}%` : '0%'}
                          </span>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </GlassCard>
      </div>

      {/* SQLite Tiered Storage Maintenance (Clear historical payloads, preserve metadata & heatmaps) */}
      {storage && (
        <GlassCard className="p-4 flex flex-wrap items-center justify-between gap-4">
          <div className="space-y-0.5 min-w-0">
            <div className="text-[13px] font-semibold text-[var(--text-main)]">
              SQLite 长期存储维护 · 分层留存策略
            </div>
            <div className="text-[12px] text-[var(--text-muted)] font-mono-num">
              总审计 {storage.total_rows} 条 · 含入参/返回载荷 {storage.rows_with_payload} 条（{(storage.payload_bytes / 1024).toFixed(1)} KB）· hub.db 占用 {(storage.db_bytes / 1024 / 1024).toFixed(2)} MB
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2.5 shrink-0">
            <div className="w-40">
              <AetherSelect
                value={retainDays}
                onChange={setRetainDays}
                options={[
                  { value: '30', label: '清理 30 天前载荷' },
                  { value: '14', label: '清理 14 天前载荷' },
                  { value: '7', label: '清理 7 天前载荷' },
                  { value: '0', label: '清空全部历史载荷' },
                ]}
              />
            </div>
            <button
              type="button"
              disabled={compacting || storage.rows_with_payload === 0}
              onClick={handleCompactPayloads}
              className="btn-press px-3.5 py-2 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-elevated)] hover:bg-[var(--bg-hover)] text-[12.5px] font-medium text-[var(--text-main)] disabled:opacity-45 cursor-pointer"
            >
              {compacting ? '压缩回收中...' : '清理载荷并回收磁盘（保留元数据）'}
            </button>
          </div>
        </GlassCard>
      )}

      {/* Audit Drill-Down Slide Drawer */}
      <SlideDrawer
        open={drillOpen}
        title={drillTitle || '调用明细'}
        onClose={() => setDrillOpen(false)}
      >
        <div className="space-y-3">
          {drillLoading ? (
            <div className="space-y-2.5">
              <SkeletonBlock className="h-16" />
              <SkeletonBlock className="h-16" />
              <SkeletonBlock className="h-16" />
            </div>
          ) : drillLogs.length === 0 ? (
            <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">无匹配的调用审计记录</div>
          ) : (
            drillLogs.map((log) => (
              <div
                key={log.id}
                className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] space-y-1.5"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <span
                      className={`text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded font-semibold shrink-0 ${
                        log.status === 'allow'
                          ? 'bg-emerald-500/15 text-emerald-500'
                          : log.status === 'deny'
                          ? 'bg-rose-500/15 text-rose-400'
                          : 'bg-amber-500/15 text-amber-500'
                      }`}
                    >
                      {log.status}
                    </span>
                    <span className="font-code text-[12.5px] font-semibold text-[var(--text-main)] truncate">
                      {log.tool_name}
                    </span>
                  </div>
                  <span className="font-mono-num text-[11px] text-[var(--text-muted)] shrink-0">
                    {log.ts.slice(0, 19).replace('T', ' ')}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-2 text-[11.5px] font-mono-num text-[var(--text-sub)]">
                  <span>{log.client_name || log.token_name}</span>
                  {log.target && <span className="text-[var(--text-muted)]">→ {log.target}</span>}
                  <span className="ml-auto">
                    {fmtLatency(log.latency_ms)} · ≈{fmtTok(log.est_tokens ?? 0)} tok
                    {(log.saved_tokens ?? 0) > 0 ? ` (省 ${fmtTok(log.saved_tokens!)})` : ''}
                  </span>
                </div>
                {log.privacy_summary && (
                  <div className="text-[11.5px] text-[var(--text-muted)] break-all">{log.privacy_summary}</div>
                )}
                {(log.args_preview || log.response_preview) && (
                  <div className="pt-1.5 space-y-2">
                    <PayloadPreviewBlock title="入参预览" content={log.args_preview} maxHeight="max-h-28" />
                    <PayloadPreviewBlock title="返回预览" content={log.response_preview} maxHeight="max-h-36" />
                  </div>
                )}
              </div>
            ))
          )}
        </div>
      </SlideDrawer>
    </div>
  );
}
