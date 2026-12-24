import { useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Activity,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  ListChecks,
  Radio,
  ShieldAlert,
  Sparkles,
} from 'lucide-react';
import { api, type AuditLog, type ProjectPlan } from '../lib/api';
import { SPRING_SNAPPY } from './Primitives';

function fmtTok(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return `${n}`;
}

export function LiveActivityHUD({
  workspaceId,
  onNavigate,
}: {
  workspaceId?: string;
  onNavigate: (tab: string) => void;
}) {
  const [expanded, setExpanded] = useState(false);
  const [recentCalls, setRecentCalls] = useState<AuditLog[]>([]);
  const [sessionTokens, setSessionTokens] = useState(0);
  const [sessionCalls, setSessionCalls] = useState(0);
  const [pulsing, setPulsing] = useState(false);
  const [activePlan, setActivePlan] = useState<ProjectPlan | null>(null);

  const fetchActivePlan = async (wsId: string) => {
    if (!wsId) {
      setActivePlan(null);
      return;
    }
    try {
      const plans = await api.listPlans(wsId, '', 'in_progress');
      if (plans.length > 0) {
        setActivePlan(plans[0]);
        return;
      }
      const drafts = await api.listPlans(wsId, '', 'draft');
      setActivePlan(drafts[0] ?? null);
    } catch {
      // ignore background HUD refresh errors
    }
  };

  useEffect(() => {
    fetchActivePlan(workspaceId || '');
  }, [workspaceId]);

  useEffect(() => {
    let pulseTimer: number | undefined;
    const es = new EventSource('/api/events');
    es.addEventListener('audit', (e) => {
      try {
        const parsed = JSON.parse((e as MessageEvent).data);
        const rec = parsed.payload as AuditLog;
        if (!rec) return;
        setRecentCalls((prev) => [rec, ...prev].slice(0, 6));
        setSessionCalls((c) => c + 1);
        setSessionTokens((t) => t + (rec.est_tokens ?? 0));
        setPulsing(true);
        window.clearTimeout(pulseTimer);
        pulseTimer = window.setTimeout(() => setPulsing(false), 6000);
        if (rec.tool_name === 'project_plan' && workspaceId) {
          fetchActivePlan(workspaceId);
        }
      } catch {
        // ignore malformed frames
      }
    });
    return () => {
      window.clearTimeout(pulseTimer);
      es.close();
    };
  }, [workspaceId]);

  const latest = recentCalls[0] ?? null;

  const planStats = useMemo(() => {
    if (!activePlan || !activePlan.steps?.length) return null;
    const total = activePlan.steps.length;
    const done = activePlan.steps.filter((s) => s.status === 'done').length;
    const current =
      activePlan.steps.find((s) => s.status === 'in_progress') ??
      activePlan.steps.find((s) => s.status === 'pending') ??
      null;
    const pct = Math.round((done / total) * 100);
    return { total, done, current, pct };
  }, [activePlan]);

  // Keep HUD ultra-quiet when nothing is running and no active plan exists
  if (!latest && !planStats) {
    return null;
  }

  const isAlert = latest && (latest.status === 'deny' || latest.status === 'error');
  const isWrite = latest && latest.tool_name === 'db_execute';

  return (
    <div className="fixed bottom-4 right-5 z-40 flex flex-col items-end gap-2 pointer-events-none">
      <AnimatePresence>
        {expanded && (
          <motion.div
            initial={{ opacity: 0, y: 10, scale: 0.96 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: 8, scale: 0.96 }}
            transition={SPRING_SNAPPY}
            className="pointer-events-auto w-[340px] rounded-2xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/95 backdrop-blur-xl shadow-2xl overflow-hidden"
          >
            <div className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Activity className="w-3.5 h-3.5 text-[var(--accent-cyan)]" />
                <span className="text-[12.5px] font-semibold">实时执行 HUD</span>
              </div>
              <div className="flex items-center gap-2 text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <span>{sessionCalls} 次调用</span>
                <span>·</span>
                <span>≈{fmtTok(sessionTokens)} tok</span>
              </div>
            </div>

            {activePlan && planStats && (
              <div className="px-4 py-3 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40 space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setExpanded(false);
                      onNavigate('code');
                    }}
                    className="text-[12px] font-semibold text-[var(--text-main)] hover:text-[var(--accent-cyan)] flex items-center gap-1.5 truncate cursor-pointer"
                  >
                    <ListChecks className="w-3.5 h-3.5 text-indigo-400 shrink-0" />
                    <span className="truncate">{activePlan.title}</span>
                  </button>
                  <span className="text-[11px] font-mono-num text-indigo-400 shrink-0">
                    {planStats.done}/{planStats.total} ({planStats.pct}%)
                  </span>
                </div>
                <div className="h-1.5 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                  <div
                    className="h-full rounded-full transition-[width] duration-300 ease-out"
                    style={{ width: `${Math.max(4, planStats.pct)}%`, background: 'var(--accent-indigo)' }}
                  />
                </div>
                {planStats.current && (
                  <div className="text-[11.5px] text-[var(--text-sub)] truncate">
                    当前步骤：{planStats.current.title}
                  </div>
                )}
              </div>
            )}

            <div className="p-3 space-y-1.5 max-h-56 overflow-y-auto">
              {recentCalls.length === 0 ? (
                <div className="py-4 text-center text-[12px] text-[var(--text-muted)]">等待 Agent 实时工具调用...</div>
              ) : (
                recentCalls.map((c) => (
                  <button
                    key={c.id}
                    type="button"
                    onClick={() => {
                      setExpanded(false);
                      onNavigate('overview');
                    }}
                    className="w-full text-left px-2.5 py-2 rounded-xl hover:bg-[var(--bg-elevated)]/70 transition flex items-center justify-between gap-2 cursor-pointer"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span
                          className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                            c.status === 'allow'
                              ? c.tool_name === 'db_execute'
                                ? 'bg-amber-400'
                                : 'bg-emerald-400'
                              : 'bg-rose-400'
                          }`}
                        />
                        <span className="font-code text-[12px] font-medium text-[var(--text-main)] truncate">
                          {c.tool_name}
                        </span>
                      </div>
                      <div className="text-[11px] text-[var(--text-muted)] truncate pl-3">
                        {c.client_name || c.token_name} {c.target ? `· ${c.target}` : ''}
                      </div>
                    </div>
                    <div className="text-right font-mono-num text-[10.5px] text-[var(--text-muted)] shrink-0">
                      <div>{c.latency_ms}ms</div>
                      <div>≈{fmtTok(c.est_tokens ?? 0)}</div>
                    </div>
                  </button>
                ))
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      {/* Compact Floating Glass Capsule */}
      <motion.button
        type="button"
        whileTap={{ scale: 0.98 }}
        onClick={() => setExpanded((v) => !v)}
        className={`pointer-events-auto px-3.5 py-2 rounded-full border backdrop-blur-xl shadow-lg flex items-center gap-2.5 text-[12px] transition cursor-pointer ${
          isAlert
            ? 'border-rose-500/45 bg-rose-500/12 text-rose-300'
            : isWrite && pulsing
            ? 'border-amber-500/45 bg-amber-500/12 text-amber-300'
            : 'border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/90 text-[var(--text-main)] hover:border-[var(--accent-cyan)]'
        }`}
      >
        <span className="relative flex h-2 w-2 shrink-0">
          {pulsing && (
            <span
              className={`animate-ping absolute inline-flex h-full w-full rounded-full opacity-75 ${
                isAlert ? 'bg-rose-400' : isWrite ? 'bg-amber-400' : 'bg-emerald-400'
              }`}
            />
          )}
          <span
            className={`relative inline-flex rounded-full h-2 w-2 ${
              isAlert ? 'bg-rose-400' : isWrite ? 'bg-amber-400' : pulsing ? 'bg-emerald-400' : 'bg-sky-400'
            }`}
          />
        </span>

        {latest ? (
          <span className="flex items-center gap-1.5 font-mono-num max-w-[200px] truncate">
            {isAlert ? (
              <ShieldAlert className="w-3.5 h-3.5 text-rose-400 shrink-0" />
            ) : (
              <Radio className="w-3.5 h-3.5 text-[var(--accent-cyan)] shrink-0" />
            )}
            <span className="font-code font-medium truncate">{latest.tool_name}</span>
            <span className="text-[var(--text-muted)]">· {latest.latency_ms}ms</span>
          </span>
        ) : (
          <span className="flex items-center gap-1.5 text-[var(--text-sub)]">
            <Sparkles className="w-3.5 h-3.5 text-indigo-400" />
            <span>Live HUD</span>
          </span>
        )}

        {planStats && (
          <span className="px-1.5 py-0.5 rounded-full bg-indigo-500/15 text-indigo-400 font-mono-num text-[11px] flex items-center gap-1 shrink-0">
            <CheckCircle2 className="w-3 h-3" />
            {planStats.done}/{planStats.total}
          </span>
        )}

        {expanded ? (
          <ChevronDown className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
        ) : (
          <ChevronUp className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
        )}
      </motion.button>
    </div>
  );
}
