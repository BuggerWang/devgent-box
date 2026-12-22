import { useEffect, useState } from 'react';
import { motion, useReducedMotion } from 'motion/react';
import {
  AlertTriangle,
  ArrowRight,
  Database,
  GitCommitHorizontal,
  ListTodo,
  Plus,
  Route,
  ShieldAlert,
  Sparkles,
  TestTube2,
  Trash2,
} from 'lucide-react';
import {
  api,
  type CodeConstraintItem,
  type CodeContextPackResult,
  type CodeFileDetail,
  type CodeImpactResult,
  type CodeTableImpactResult,
  type CodeTraceResult,
} from '../lib/api';
import { AetherSelect, AetherSwitch, EASE_OUT_EXPO, useToast } from './Primitives';
import { AnimatedNumber, MorphCopyIcon } from './MotionCraft';

export type WorkbenchMode = 'impact' | 'trace' | 'pack' | 'table';

const evidenceLabels: Record<string, string> = {
  import: '导入',
  package: '同包',
  basename: '文件名',
  unique_symbol_reference: '符号调用',
};

const tierLabels: Record<string, { text: string; cls: string }> = {
  confirmed: { text: '已确认', cls: 'text-emerald-500' },
  high: { text: '高可信', cls: 'text-sky-400' },
  inferred: { text: '推断', cls: 'text-amber-400' },
};

const riskStyles: Record<string, { label: string; cls: string; stroke: string; glow: string }> = {
  critical: {
    label: '极高风险',
    cls: 'text-rose-400 border-rose-500/30 bg-rose-500/10',
    stroke: '#f43f5e',
    glow: 'rgba(244,63,94,0.45)',
  },
  high: {
    label: '高风险',
    cls: 'text-amber-400 border-amber-500/30 bg-amber-500/10',
    stroke: '#f59e0b',
    glow: 'rgba(245,158,11,0.42)',
  },
  medium: {
    label: '中风险',
    cls: 'text-sky-400 border-sky-500/30 bg-sky-500/10',
    stroke: '#38bdf8',
    glow: 'rgba(56,189,248,0.4)',
  },
  low: {
    label: '低风险',
    cls: 'text-emerald-400 border-emerald-500/30 bg-emerald-500/10',
    stroke: '#10b981',
    glow: 'rgba(16,185,129,0.4)',
  },
};

const tableRoleLabels: Record<string, string> = {
  sql_query: 'SQL 查询',
  migration: 'DDL / 迁移',
  model: '模型 / 存储',
  test: '测试',
  reference: '代码引用',
};

export function formatWhyReason(r: string): string {
  if (r === 'exact_symbol_match') return '精确符号匹配';
  if (r === 'prefix_symbol_match') return '前缀符号匹配';
  if (r === 'symbol_substring_match') return '符号包含匹配';
  if (r === 'exact_token_symbol_match') return '词元精确符号';
  if (r === 'path_match') return '路径命中';
  if (r === 'fts5_content_match') return '全文命中';
  if (r === 'focus_file') return '锚点文件';
  if (r.startsWith('multi_token_symbol_match')) return '多词符号 ' + r.slice('multi_token_symbol_match'.length);
  if (r.startsWith('multi_token_path_match')) return '多词路径 ' + r.slice('multi_token_path_match'.length);
  if (r.startsWith('hub_centrality')) return '枢纽加权 ' + r.slice('hub_centrality'.length);
  return r;
}

export function ConstraintListPanel({
  workspaceId,
  target,
  targetType = 'file',
  constraints,
  onChanged,
}: {
  workspaceId: string;
  target: string;
  targetType?: 'file' | 'module' | 'table';
  constraints: CodeConstraintItem[];
  onChanged: () => void;
}) {
  const toast = useToast();
  const [openAdd, setOpenAdd] = useState(false);
  const [summary, setSummary] = useState('');
  const [text, setText] = useState('');
  const [saving, setSaving] = useState(false);

  const save = async () => {
    if (!text.trim()) return;
    setSaving(true);
    try {
      await api.codeGraphSaveConstraint(workspaceId, {
        target,
        target_type: targetType,
        summary: summary.trim(),
        constraints: text.trim(),
      });
      setSummary('');
      setText('');
      setOpenAdd(false);
      toast('已保存约束', 'ok');
      onChanged();
    } catch (e: any) {
      toast(e?.message || '保存失败', 'err');
    } finally {
      setSaving(false);
    }
  };

  const remove = async (id: string) => {
    try {
      await api.codeGraphDeleteConstraint(workspaceId, id);
      toast('已删除约束', 'ok');
      onChanged();
    } catch (e: any) {
      toast(e?.message || '删除失败', 'err');
    }
  };

  return (
    <div className="pt-3 border-t border-[var(--border-subtle)] space-y-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[12px] font-semibold text-[var(--text-sub)] flex items-center gap-1.5">
          <ShieldAlert className="w-3.5 h-3.5 text-amber-400" />
          文件约束 ({constraints.length})
        </span>
        <button
          type="button"
          onClick={() => setOpenAdd((v) => !v)}
          className="text-[11.5px] text-[var(--accent-primary)] hover:underline flex items-center gap-1 cursor-pointer"
        >
          <Plus className="w-3 h-3" />
          {openAdd ? '取消' : '添加约束'}
        </button>
      </div>

      {openAdd && (
        <div className="space-y-2 p-2.5 rounded-lg bg-[var(--bg-base)]/60 border border-[var(--border-subtle)]">
          <input
            value={summary}
            onChange={(e) => setSummary(e.target.value)}
            placeholder="文件职责（可选）"
            className="w-full px-2.5 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-main)] outline-none focus:border-[var(--accent-border)]"
          />
          <textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            rows={2}
            placeholder="约束内容"
            className="w-full px-2.5 py-1.5 rounded-md bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-main)] outline-none focus:border-[var(--accent-border)] resize-none"
          />
          <div className="flex justify-end">
            <button
              type="button"
              disabled={saving || !text.trim()}
              onClick={save}
              className="btn-press cta-primary px-3 py-1 rounded-md text-[12px] cursor-pointer disabled:opacity-50"
            >
              {saving ? '保存中...' : '保存并绑定基线'}
            </button>
          </div>
        </div>
      )}

      {constraints.length === 0 && !openAdd ? (
        <div className="text-[12px] text-[var(--text-muted)]">暂无约束</div>
      ) : (
        <div className="space-y-1.5">
          {constraints.map((c) => (
            <div
              key={c.id}
              className={`px-2.5 py-2 rounded-lg border text-[12px] space-y-1 ${
                c.stale
                  ? 'border-amber-500/40 bg-amber-500/8'
                  : 'border-[var(--border-subtle)] bg-[var(--bg-base)]/40'
              }`}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 space-y-0.5">
                  {c.summary && <div className="font-medium text-[var(--text-main)]">{c.summary}</div>}
                  <div className="text-[var(--text-sub)] leading-relaxed">{c.constraints}</div>
                </div>
                <button
                  type="button"
                  onClick={() => remove(c.id)}
                  title="删除红线"
                  className="text-[var(--text-muted)] hover:text-rose-400 transition-colors cursor-pointer shrink-0 p-0.5"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
              <div className="flex items-center justify-between gap-2 text-[11px] text-[var(--text-muted)] font-mono-num">
                <span>
                  {c.target_type} · {c.target}
                </span>
                {c.stale ? (
                  <span className="text-amber-400 flex items-center gap-1" title={c.stale_reason}>
                    <AlertTriangle className="w-3 h-3" />
                    已漂移，请复核
                  </span>
                ) : (
                  <span className="text-emerald-500">已对齐</span>
                )}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function CodeIntelligenceWorkbench({
  workspaceId,
  mode,
  selectedFilePath,
  fileDetail,
  initialQuery,
  onSelectFile,
  onConstraintChanged,
}: {
  workspaceId: string;
  mode: WorkbenchMode;
  selectedFilePath: string;
  fileDetail: CodeFileDetail | null;
  initialQuery: string;
  onSelectFile: (path: string) => void;
  onConstraintChanged: () => void;
}) {
  const toast = useToast();
  const reduced = useReducedMotion();
  const [copiedPack, setCopiedPack] = useState(false);

  // Impact state
  const [impact, setImpact] = useState<CodeImpactResult | null>(null);
  const [loadingImpact, setLoadingImpact] = useState(false);

  // Trace state
  const [traceSource, setTraceSource] = useState('');
  const [traceTarget, setTraceTarget] = useState('');
  const [traceRes, setTraceRes] = useState<CodeTraceResult | null>(null);
  const [tracing, setTracing] = useState(false);

  // Context pack state
  const [packQuery, setPackQuery] = useState(initialQuery);
  const [packBudget, setPackBudget] = useState(4000);
  const [packSnippets, setPackSnippets] = useState(false);
  const [packRes, setPackRes] = useState<CodeContextPackResult | null>(null);
  const [packing, setPacking] = useState(false);
  const [creatingTask, setCreatingTask] = useState(false);

  const createTaskFromCode = async (title: string, goal: string, files: string[]) => {
    const uniqFiles = Array.from(new Set(files.filter(Boolean))).slice(0, 15);
    setCreatingTask(true);
    try {
      await api.createTask({
        workspace_id: workspaceId,
        repo_ids: [workspaceId],
        title,
        goal,
        target_files: uniqFiles,
        status: 'in_progress',
        priority: 'medium',
      });
      toast(`已创建任务「${title}」（关联 ${uniqFiles.length} 个文件）`, 'ok');
    } catch (e: any) {
      toast(e?.message || '创建任务失败', 'err');
    } finally {
      setCreatingTask(false);
    }
  };

  // Table impact state
  const [tableInput, setTableInput] = useState('');
  const [tableRes, setTableRes] = useState<CodeTableImpactResult | null>(null);
  const [loadingTable, setLoadingTable] = useState(false);

  useEffect(() => {
    if (selectedFilePath) {
      setTraceSource((prev) => prev || selectedFilePath);
    }
  }, [selectedFilePath]);

  useEffect(() => {
    if (initialQuery && !packQuery) {
      setPackQuery(initialQuery);
    }
  }, [initialQuery]);

  // Auto-run multi-hop impact when entering impact mode with a selected file
  useEffect(() => {
    if (mode !== 'impact' || !selectedFilePath) return;
    let active = true;
    setLoadingImpact(true);
    api
      .codeGraphImpact(workspaceId, selectedFilePath, 3)
      .then((res) => {
        if (active) setImpact(res);
      })
      .catch(() => {
        if (active) setImpact(null);
      })
      .finally(() => {
        if (active) setLoadingImpact(false);
      });
    return () => {
      active = false;
    };
  }, [workspaceId, mode, selectedFilePath]);

  const runTrace = async () => {
    if (!traceSource.trim() || !traceTarget.trim()) return;
    setTracing(true);
    try {
      const res = await api.codeGraphTrace(workspaceId, traceSource.trim(), traceTarget.trim(), 5);
      setTraceRes(res);
    } catch (e: any) {
      toast(e?.message || '路径追踪失败', 'err');
    } finally {
      setTracing(false);
    }
  };

  const runPack = async () => {
    if (!packQuery.trim() && !selectedFilePath) return;
    setPacking(true);
    try {
      const res = await api.codeGraphContextPack(workspaceId, {
        query: packQuery.trim() || selectedFilePath,
        focus_files: selectedFilePath ? [selectedFilePath] : [],
        token_budget: packBudget,
        include_snippets: packSnippets,
        include_tests: true,
        include_history: true,
      });
      setPackRes(res);
    } catch (e: any) {
      toast(e?.message || '上下文打包失败', 'err');
    } finally {
      setPacking(false);
    }
  };

  const runTableLookup = async () => {
    if (!tableInput.trim()) return;
    setLoadingTable(true);
    try {
      const res = await api.codeGraphTableImpact(workspaceId, tableInput.trim(), 20);
      setTableRes(res);
    } catch (e: any) {
      toast(e?.message || '库表联动检索失败', 'err');
    } finally {
      setLoadingTable(false);
    }
  };

  const copyPackJSON = async () => {
    if (!packRes) return;
    try {
      await navigator.clipboard.writeText(JSON.stringify(packRes, null, 2));
      setCopiedPack(true);
      setTimeout(() => setCopiedPack(false), 1500);
      toast(`已复制上下文包（约 ${packRes.estimated_tokens} tokens）`, 'ok');
    } catch {
      toast('复制失败，请检查浏览器剪贴板权限', 'err');
    }
  };

  if (mode === 'impact') {
    if (!selectedFilePath) {
      return (
        <div className="py-12 text-center text-[12.5px] text-[var(--text-muted)]">
          先在左侧选择一个文件，即可自动计算多跳影响面、关联测试与历史共变风险
        </div>
      );
    }
    if (loadingImpact) {
      return (
        <div className="space-y-2.5">
          <div className="h-14 rounded-lg shimmer-skeleton" />
          <div className="h-24 rounded-lg shimmer-skeleton" />
          <div className="h-24 rounded-lg shimmer-skeleton" />
        </div>
      );
    }
    if (!impact) {
      return <div className="py-10 text-center text-[12.5px] text-[var(--text-muted)]">无法加载当前文件的影响分析</div>;
    }
    const rs = riskStyles[impact.risk_level] ?? riskStyles.low;
    const scoreRatio = Math.max(0.02, Math.min(1, impact.risk_score / 100));
    const gaugeR = 22;
    const gaugeC = 2 * Math.PI * gaugeR;
    return (
      <div className="space-y-4">
        <div className="flex items-center justify-between gap-3 pb-3 border-b border-[var(--border-subtle)]">
          <div className="flex items-center gap-3 min-w-0">
            <div className="relative w-14 h-14 shrink-0 flex items-center justify-center">
              <svg viewBox="0 0 56 56" className="w-14 h-14 -rotate-90">
                <circle
                  cx="28"
                  cy="28"
                  r={gaugeR}
                  fill="none"
                  stroke="var(--border-subtle)"
                  strokeWidth="4.5"
                />
                <motion.circle
                  key={`${impact.resolved_path}-${impact.risk_score}`}
                  cx="28"
                  cy="28"
                  r={gaugeR}
                  fill="none"
                  stroke={rs.stroke}
                  strokeWidth="4.5"
                  strokeLinecap="round"
                  strokeDasharray={gaugeC}
                  initial={reduced ? { strokeDashoffset: gaugeC * (1 - scoreRatio) } : { strokeDashoffset: gaugeC }}
                  animate={{ strokeDashoffset: gaugeC * (1 - scoreRatio) }}
                  transition={{ duration: 0.65, ease: EASE_OUT_EXPO }}
                  style={{ filter: `drop-shadow(0 0 5px ${rs.glow})` }}
                />
              </svg>
              <div className="absolute inset-0 flex items-center justify-center">
                <AnimatedNumber
                  value={impact.risk_score}
                  className="text-[15px] font-semibold font-mono-num text-[var(--text-main)]"
                />
              </div>
            </div>
            <div className="space-y-1 min-w-0">
              <div className="text-[12px] text-[var(--text-muted)]">改前综合风险</div>
              <div className="flex items-center gap-1.5 flex-wrap">
                <span className={`text-[11.5px] px-2 py-0.5 rounded border ${rs.cls}`}>{rs.label}</span>
                <span className="text-[11px] text-[var(--text-muted)] font-mono-num">/ 100</span>
              </div>
            </div>
          </div>
          <div className="flex flex-col items-end gap-1.5 text-right text-[11.5px] font-mono-num text-[var(--text-sub)]">
            <div>
              直接 {impact.direct_callers} · 间接 {impact.indirect_callers}
            </div>
            <div>
              跨模块 {impact.affected_modules.length} · 测试 {impact.related_tests.length}
            </div>
            <button
              type="button"
              disabled={creatingTask}
              onClick={() => {
                const base = selectedFilePath.split('/').pop() || selectedFilePath;
                const files = [selectedFilePath, ...impact.impacted_files.slice(0, 10).map((f) => f.path)];
                createTaskFromCode(
                  `变更影响评估：${base}`,
                  `涉及 ${impact.impacted_files.length} 个上游文件，风险分 ${impact.risk_score}/100`,
                  files
                );
              }}
              className="mt-0.5 px-2 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--accent-border)] text-[11.5px] font-sans text-[var(--text-sub)] hover:text-[var(--accent-primary)] inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
            >
              <ListTodo className="w-3 h-3" />
              创建任务
            </button>
          </div>
        </div>

        {impact.risk_factors.length > 0 && (
          <div className="space-y-1">
            {impact.risk_factors.map((f, i) => (
              <div key={i} className="text-[12px] text-[var(--text-sub)] flex items-start gap-1.5">
                <span className="text-amber-400 mt-0.5">·</span>
                <span>{f}</span>
              </div>
            ))}
          </div>
        )}

        <div className="space-y-1.5">
          <div className="text-[12px] font-semibold text-[var(--text-sub)]">
            多跳受影响文件 ({impact.impacted_files.length})
          </div>
          {impact.impacted_files.length === 0 ? (
            <div className="text-[12px] text-[var(--text-muted)]">暂无上游调用方</div>
          ) : (
            <div className="divide-y divide-[var(--border-subtle)]/60 border border-[var(--border-subtle)] rounded-lg overflow-hidden">
              {impact.impacted_files.slice(0, 14).map((n) => {
                const t = tierLabels[n.tier] ?? tierLabels.inferred;
                return (
                  <button
                    key={n.path}
                    type="button"
                    onClick={() => onSelectFile(n.path)}
                    className="w-full px-2.5 py-2 text-left hover:bg-[var(--bg-hover)] transition-colors flex items-center justify-between gap-2 cursor-pointer"
                  >
                    <div className="min-w-0">
                      <div className="font-code text-[12px] text-[var(--text-main)] truncate">{n.path}</div>
                      {n.via && (
                        <div className="font-code text-[11.5px] text-[var(--text-muted)] truncate">经由 {n.via}</div>
                      )}
                    </div>
                    <div className="shrink-0 flex items-center gap-2 text-[11px] font-mono-num">
                      <span className="text-[var(--text-muted)]">Hop {n.hop}</span>
                      <span className={t.cls}>
                        {t.text} {Math.round(n.confidence * 100)}%
                      </span>
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </div>

        {impact.cochanged_files && impact.cochanged_files.length > 0 && (
          <div className="space-y-1.5">
            <div className="text-[12px] font-semibold text-[var(--text-sub)] flex items-center gap-1.5">
              <GitCommitHorizontal className="w-3.5 h-3.5 text-indigo-400" />
              Git 历史共变文件 ({impact.cochanged_files.length})
            </div>
            <div className="space-y-1">
              {impact.cochanged_files.slice(0, 6).map((cc) => (
                <button
                  key={cc.path}
                  type="button"
                  onClick={() => onSelectFile(cc.path)}
                  className="w-full px-2.5 py-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] transition-colors flex items-center justify-between gap-2 text-left cursor-pointer"
                >
                  <span className="font-code text-[11.5px] text-[var(--text-main)] truncate">{cc.path}</span>
                  <span className="shrink-0 text-[11.5px] font-mono-num text-[var(--text-muted)]">
                    同改 {cc.count} 次 · {!cc.static_edge ? '隐式耦合' : '静态关联'}
                  </span>
                </button>
              ))}
            </div>
          </div>
        )}

        <div className="space-y-1.5">
          <div className="text-[12px] font-semibold text-[var(--text-sub)] flex items-center gap-1.5">
            <TestTube2 className="w-3.5 h-3.5 text-emerald-500" />
            建议回归测试 ({impact.related_tests.length})
          </div>
          {impact.related_tests.length === 0 ? (
            <div className="text-[12px] text-[var(--text-muted)]">未匹配到直接关联的测试文件</div>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {impact.related_tests.map((tf) => (
                <button
                  key={tf}
                  type="button"
                  onClick={() => onSelectFile(tf)}
                  className="font-code text-[11.5px] px-2 py-1 rounded-md border border-emerald-500/25 bg-emerald-500/8 text-emerald-400 hover:bg-emerald-500/15 transition-colors cursor-pointer"
                >
                  {tf}
                </button>
              ))}
            </div>
          )}
        </div>

        <ConstraintListPanel
          workspaceId={workspaceId}
          target={impact.resolved_path}
          targetType="file"
          constraints={impact.constraints ?? fileDetail?.constraints ?? []}
          onChanged={onConstraintChanged}
        />
      </div>
    );
  }

  if (mode === 'trace') {
    return (
      <div className="space-y-3.5">
        <div className="space-y-2">
          <input
            value={traceSource}
            onChange={(e) => setTraceSource(e.target.value)}
            placeholder="起点文件或符号"
            className="w-full px-2.5 py-1.5 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] font-code text-[var(--text-main)] outline-none focus:border-[var(--accent-border)]"
          />
          <input
            value={traceTarget}
            onChange={(e) => setTraceTarget(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && runTrace()}
            placeholder="终点文件或符号"
            className="w-full px-2.5 py-1.5 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] font-code text-[var(--text-main)] outline-none focus:border-[var(--accent-border)]"
          />
          <div className="flex items-center justify-between gap-2">
            <button
              type="button"
              onClick={() => {
                setTraceSource(traceTarget);
                setTraceTarget(traceSource);
              }}
              className="text-[11.5px] text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
            >
              对调起终点
            </button>
            <button
              type="button"
              disabled={tracing || !traceSource.trim() || !traceTarget.trim()}
              onClick={runTrace}
              className="btn-press cta-primary px-3 py-1.5 rounded-lg text-[12px] flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
            >
              <Route className="w-3.5 h-3.5" />
              {tracing ? '追踪中...' : '追踪调用链'}
            </button>
          </div>
        </div>

        {traceRes && (
          <div className="space-y-3 pt-2 border-t border-[var(--border-subtle)]">
            <div className="text-[12px] text-[var(--text-sub)] flex items-center justify-between">
              <span>
                {traceRes.direction === 'forward'
                  ? `找到 ${traceRes.paths.length} 条正向链路`
                  : traceRes.direction === 'reverse'
                    ? `正向无连接，找到 ${traceRes.paths.length} 条反向依赖`
                    : '未在 5 跳内发现依赖路径'}
              </span>
              {traceRes.resolved_source && traceRes.resolved_target && (
                <span className="font-mono-num text-[11.5px] text-[var(--text-muted)]">最大深度 {traceRes.max_depth}</span>
              )}
            </div>

            {traceRes.paths.map((p, idx) => (
              <motion.div
                key={idx}
                initial={reduced ? false : { opacity: 0, y: 6 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ duration: 0.24, delay: Math.min(idx * 0.05, 0.25), ease: EASE_OUT_EXPO }}
                className="p-2.5 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-base)]/40 space-y-2"
              >
                <div className="flex items-center justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                  <span>路径 #{idx + 1} · {p.length} 跳</span>
                  <span>链路最低置信度 {Math.round(p.min_confidence * 100)}%</span>
                </div>
                <div className="relative pl-3 space-y-2 before:content-[''] before:absolute before:left-[4px] before:top-1.5 before:bottom-1.5 before:w-px before:bg-[var(--border-bright)]">
                  {p.hops.map((h, hi) => {
                    const t = tierLabels[h.tier] ?? tierLabels.inferred;
                    return (
                      <div key={hi} className="relative text-[11.5px] font-code space-y-0.5">
                        <span className="absolute -left-[11.5px] top-[5px] w-2 h-2 rounded-full bg-[var(--accent-primary)] ring-2 ring-[var(--bg-surface-solid)]" />
                        <div className="flex items-center gap-1.5 flex-wrap">
                          <button
                            type="button"
                            onClick={() => onSelectFile(h.from)}
                            className="text-[var(--text-main)] hover:text-[var(--accent-primary)] cursor-pointer"
                          >
                            {h.from}
                          </button>
                          <ArrowRight className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
                          <button
                            type="button"
                            onClick={() => onSelectFile(h.to)}
                            className="text-[var(--text-main)] hover:text-[var(--accent-primary)] cursor-pointer"
                          >
                            {h.to}
                          </button>
                        </div>
                        <div className="text-[10.5px] font-mono-num text-[var(--text-muted)] pl-1">
                          {h.kinds.map((k) => evidenceLabels[k] ?? k).join(' + ')} ·{' '}
                          <span className={t.cls}>{Math.round(h.confidence * 100)}%</span>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </motion.div>
            ))}
          </div>
        )}
      </div>
    );
  }

  if (mode === 'pack') {
    return (
      <div className="space-y-3.5">
        <div className="space-y-2">
          <input
            value={packQuery}
            onChange={(e) => setPackQuery(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && runPack()}
            placeholder="任务关键词或符号..."
            className="w-full px-2.5 py-1.5 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] text-[var(--text-main)] outline-none focus:border-[var(--accent-border)]"
          />
          <div className="flex flex-wrap items-center justify-between gap-2 text-[12px]">
            <div className="flex items-center gap-3">
              <div className="flex items-center gap-2 text-[var(--text-sub)]">
                <AetherSwitch size="sm" checked={packSnippets} onChange={setPackSnippets} />
                <button
                  type="button"
                  onClick={() => setPackSnippets((v) => !v)}
                  className="text-[12px] cursor-pointer select-none hover:text-[var(--text-main)] transition-colors"
                >
                  内联代码片段
                </button>
              </div>
              <AetherSelect
                size="sm"
                ariaLabel="Token 预算"
                value={String(packBudget)}
                onChange={(v) => setPackBudget(Number(v))}
                menuMinWidth={132}
                options={[
                  { value: '2000', label: '2K tok' },
                  { value: '4000', label: '4K tok' },
                  { value: '8000', label: '8K tok' },
                  { value: '16000', label: '16K tok' },
                ]}
              />
            </div>
            <button
              type="button"
              disabled={packing || (!packQuery.trim() && !selectedFilePath)}
              onClick={runPack}
              className="btn-press cta-primary px-3 py-1.5 rounded-lg text-[12px] flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
            >
              <Sparkles className="w-3.5 h-3.5" />
              {packing ? '打包中...' : '生成上下文包'}
            </button>
          </div>
        </div>

        {packRes && (
          <div className="space-y-3 pt-2 border-t border-[var(--border-subtle)]">
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2 text-[12px]">
                <div className="font-mono-num text-[var(--text-sub)]">
                  {packRes.mode === 'lightweight' ? '轻量行号模式' : '代码片段模式'} · {packRes.entries.length} 文件 · 约{' '}
                  <span className="text-[var(--text-main)] font-semibold">
                    <AnimatedNumber value={packRes.estimated_tokens} />
                  </span>{' '}
                  / {packRes.token_budget.toLocaleString()} tok
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={creatingTask}
                    onClick={() =>
                      createTaskFromCode(
                        packQuery.trim() ? `开发任务：${packQuery.trim().slice(0, 32)}` : '代码上下文任务',
                        packQuery.trim(),
                        packRes.entries.map((e) => e.path)
                      )
                    }
                    className="px-2 py-1 rounded-md border border-[var(--border-subtle)] hover:border-[var(--accent-border)] text-[11.5px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] flex items-center gap-1 cursor-pointer disabled:opacity-50"
                  >
                    <ListTodo className="w-3 h-3" />
                    创建任务
                  </button>
                  <button
                    type="button"
                    onClick={copyPackJSON}
                    className="px-2 py-1 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[11.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1 cursor-pointer"
                  >
                    <MorphCopyIcon copied={copiedPack} className="w-3 h-3" />
                    {copiedPack ? '已复制' : '复制 JSON'}
                  </button>
                </div>
              </div>

              {/* EvilCharts-style Token Budget Utilization Gauge */}
              {(() => {
                const ratio = packRes.token_budget > 0 ? Math.min(100, Math.round((packRes.estimated_tokens / packRes.token_budget) * 100)) : 0;
                const barCls =
                  ratio >= 92 ? 'bg-rose-500' : ratio >= 72 ? 'bg-amber-500' : 'bg-emerald-500';
                return (
                  <div className="flex items-center gap-2.5">
                    <div className="relative flex-1 h-2 rounded-full bg-[var(--bg-elevated)] border border-[var(--border-subtle)]/70 overflow-hidden">
                      <motion.div
                        key={`${packRes.estimated_tokens}-${packRes.token_budget}`}
                        initial={reduced ? false : { scaleX: 0 }}
                        animate={{ scaleX: 1 }}
                        transition={{ duration: 0.45, ease: EASE_OUT_EXPO }}
                        style={{
                          width: `${Math.max(3, ratio)}%`,
                          transformOrigin: 'left',
                          backgroundImage:
                            'repeating-linear-gradient(45deg, rgba(255,255,255,0.16) 0, rgba(255,255,255,0.16) 4px, transparent 4px, transparent 8px)',
                        }}
                        className={`h-full rounded-full ${barCls}`}
                      />
                    </div>
                    <span className="font-mono-num text-[11px] text-[var(--text-muted)] w-12 text-right shrink-0">
                      <AnimatedNumber value={ratio} />% 预算
                    </span>
                  </div>
                );
              })()}
            </div>

            {packRes.stale_constraints ? (
              <div className="text-[11.5px] text-amber-400 flex items-center gap-1.5">
                <AlertTriangle className="w-3.5 h-3.5" />
                包含 {packRes.stale_constraints} 条已过期约束，建议核对
              </div>
            ) : null}

            <div className="divide-y divide-[var(--border-subtle)]/60 border border-[var(--border-subtle)] rounded-lg overflow-hidden">
              {packRes.entries.map((e) => (
                <button
                  key={e.path}
                  type="button"
                  onClick={() => onSelectFile(e.path)}
                  className="w-full px-2.5 py-2 text-left hover:bg-[var(--bg-hover)] transition-colors space-y-1 cursor-pointer"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-code text-[12px] font-medium text-[var(--text-main)] truncate">{e.path}</span>
                    {e.line_ranges && e.line_ranges.length > 0 && (
                      <span className="font-mono-num text-[11px] text-[var(--accent-primary)] shrink-0">
                        {e.line_ranges.slice(0, 2).join(', ')}
                      </span>
                    )}
                  </div>
                  <div className="text-[11px] text-[var(--text-muted)]">
                    {e.why_included.map(formatWhyReason).join(' · ')}
                  </div>
                </button>
              ))}
            </div>

            {packRes.related_tests && packRes.related_tests.length > 0 && (
              <div className="text-[11.5px] text-[var(--text-sub)]">
                关联测试：{packRes.related_tests.slice(0, 4).join('、')}
              </div>
            )}
          </div>
        )}
      </div>
    );
  }

  // mode === 'table'
  return (
    <div className="space-y-3.5">
      <div className="flex gap-2">
        <input
          value={tableInput}
          onChange={(e) => setTableInput(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && runTableLookup()}
          placeholder="表名..."
          className="flex-1 px-2.5 py-1.5 rounded-lg bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[12px] font-code text-[var(--text-main)] outline-none focus:border-[var(--accent-border)]"
        />
        <button
          type="button"
          disabled={loadingTable || !tableInput.trim()}
          onClick={runTableLookup}
          className="btn-press cta-primary px-3 py-1.5 rounded-lg text-[12px] flex items-center gap-1.5 cursor-pointer disabled:opacity-50 shrink-0"
        >
          <Database className="w-3.5 h-3.5" />
          {loadingTable ? '查找中...' : '反查代码'}
        </button>
      </div>

      {tableRes && (
        <div className="space-y-3 pt-2 border-t border-[var(--border-subtle)]">
          <div className="text-[12px] text-[var(--text-sub)] font-mono-num">
            表 <span className="font-code text-[var(--text-main)]">{tableRes.normalized}</span> · 命中{' '}
            {tableRes.total_matches} 处代码引用
          </div>

          {tableRes.references.length === 0 ? (
            <div className="text-[12px] text-[var(--text-muted)]">当前仓库索引中未发现该表名引用</div>
          ) : (
            <div className="divide-y divide-[var(--border-subtle)]/60 border border-[var(--border-subtle)] rounded-lg overflow-hidden">
              {tableRes.references.map((ref, idx) => (
                <button
                  key={`${ref.path}:${ref.line}:${idx}`}
                  type="button"
                  onClick={() => onSelectFile(ref.path)}
                  className="w-full px-2.5 py-2 text-left hover:bg-[var(--bg-hover)] transition-colors space-y-1 cursor-pointer"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-code text-[12px] text-[var(--text-main)] truncate">
                      {ref.path}:{ref.line_range}
                    </span>
                    <span className="text-[11px] text-[var(--accent-primary)] shrink-0">
                      {tableRoleLabels[ref.role] ?? ref.role}
                    </span>
                  </div>
                  {ref.snippet && (
                    <div className="font-code text-[11px] text-[var(--text-muted)] truncate">{ref.snippet}</div>
                  )}
                </button>
              ))}
            </div>
          )}

          <ConstraintListPanel
            workspaceId={workspaceId}
            target={tableRes.normalized}
            targetType="table"
            constraints={tableRes.constraints ?? []}
            onChanged={runTableLookup}
          />
        </div>
      )}
    </div>
  );
}
