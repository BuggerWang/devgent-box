import { useCallback, useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  Download,
  RefreshCw,
  Search,
  ShieldCheck,
  Skull,
  Upload,
} from 'lucide-react';
import { api, type BundleImportReport, type ListeningPortInfo } from '../lib/api';
import {
  CenterModal,
  ConfirmAction,
  EASE_OUT_EXPO,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  useToast,
} from './Primitives';
import { AnimatedNumber, MorphCopyIcon, SlidingPill } from './MotionCraft';

export function PortRadarModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const toast = useToast();
  const [ports, setPorts] = useState<ListeningPortInfo[]>([]);
  const [loading, setLoading] = useState(false);
  const [query, setQuery] = useState('');
  const [filterMode, setFilterMode] = useState<'all' | 'managed' | 'conflict'>('all');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setPorts(await api.listPorts());
    } catch (e: any) {
      toast(e?.message || '扫描端口失败', 'err');
    } finally {
      setLoading(false);
    }
  }, [toast]);

  useEffect(() => {
    if (open) void load();
  }, [open, load]);

  const conflictCount = useMemo(() => ports.filter((p) => p.conflict).length, [ports]);
  const managedCount = useMemo(() => ports.filter((p) => p.service_name && !p.conflict).length, [ports]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return ports.filter((p) => {
      if (filterMode === 'conflict' && !p.conflict) return false;
      if (filterMode === 'managed' && (!p.service_name || p.conflict)) return false;
      if (!q) return true;
      return (
        String(p.port).includes(q) ||
        (p.process || '').toLowerCase().includes(q) ||
        (p.service_name || '').toLowerCase().includes(q) ||
        String(p.pid).includes(q)
      );
    });
  }, [ports, query, filterMode]);

  return (
    <CenterModal
      open={open}
      onClose={onClose}
      title="本机端口雷达"
      size="lg"
      footer={
        <div className="flex items-center justify-between gap-2">
          <SecondaryButton onClick={load} disabled={loading}>
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            刷新扫描
          </SecondaryButton>
          <SecondaryButton onClick={onClose}>关闭</SecondaryButton>
        </div>
      }
    >
      <div className="space-y-3.5">
        {/* Live KPI Strip */}
        <div className="grid grid-cols-3 gap-2.5">
          <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3.5 py-2">
            <div className="text-[11px] text-[var(--text-muted)]">监听端口</div>
            <div className="text-[17px] font-semibold font-mono-num text-[var(--text-main)]">
              <AnimatedNumber value={ports.length} />
            </div>
          </div>
          <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3.5 py-2">
            <div className="text-[11px] text-[var(--text-muted)]">托管服务</div>
            <div className="text-[17px] font-semibold font-mono-num text-sky-400">
              <AnimatedNumber value={managedCount} />
            </div>
          </div>
          <div
            className={`rounded-xl border px-3.5 py-2 transition-colors ${
              conflictCount > 0
                ? 'border-rose-500/35 bg-rose-500/8'
                : 'border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35'
            }`}
          >
            <div className="text-[11px] text-[var(--text-muted)]">端口冲突</div>
            <div
              className={`text-[17px] font-semibold font-mono-num ${
                conflictCount > 0 ? 'text-rose-400' : 'text-emerald-500'
              }`}
            >
              <AnimatedNumber value={conflictCount} />
            </div>
          </div>
        </div>

        {/* Search + Sliding Filter Bar */}
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative flex-1 min-w-[200px]">
            <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="端口、进程名、PID..."
              className="field-input !pl-8 !py-1.5 !text-[12.5px]"
            />
          </div>
          <div className="inline-flex items-center p-0.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-canvas)] text-[12px]">
            {(
              [
                { id: 'all', label: '全部' },
                { id: 'managed', label: `托管 (${managedCount})` },
                { id: 'conflict', label: `冲突 (${conflictCount})` },
              ] as const
            ).map((opt) => {
              const active = filterMode === opt.id;
              return (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setFilterMode(opt.id)}
                  className={`relative px-2.5 py-1 rounded-lg font-medium inline-flex items-center gap-1 transition-colors cursor-pointer ${
                    active ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                  }`}
                >
                  {active && (
                    <SlidingPill
                      layoutId="port-radar-filter-pill"
                      className="bg-[var(--bg-surface-solid)] border border-[var(--pill-active-border)] !rounded-lg shadow-xs"
                    />
                  )}
                  {opt.id === 'conflict' && conflictCount > 0 && (
                    <AlertTriangle className="relative z-10 w-3 h-3 text-rose-400" />
                  )}
                  <span className="relative z-10">{opt.label}</span>
                </button>
              );
            })}
          </div>
        </div>

        <div className="rounded-xl border border-[var(--border-subtle)] overflow-hidden">
          <div className="max-h-[42vh] overflow-y-auto divide-y divide-[var(--border-subtle)]">
            {loading && ports.length === 0 ? (
              <div className="p-3 space-y-2">
                <div className="h-9 rounded-lg shimmer-skeleton" />
                <div className="h-9 rounded-lg shimmer-skeleton" />
                <div className="h-9 rounded-lg shimmer-skeleton" />
              </div>
            ) : filtered.length === 0 ? (
              <div className="py-10 text-center text-[12.5px] text-[var(--text-muted)]">无匹配的监听端口</div>
            ) : (
              <AnimatePresence initial={false}>
                {filtered.map((p) => (
                  <motion.div
                    key={`${p.protocol}:${p.address}:${p.port}:${p.pid}`}
                    initial={{ opacity: 0, y: 3 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, height: 0 }}
                    transition={{ duration: 0.14, ease: EASE_OUT_EXPO }}
                    className={`px-3.5 py-2.5 flex items-center justify-between gap-3 text-[12.5px] transition-colors ${
                      p.conflict ? 'bg-rose-500/6 hover:bg-rose-500/10' : 'hover:bg-[var(--bg-hover)]/60'
                    }`}
                  >
                    <div className="flex items-center gap-2.5 min-w-0">
                      <span className="font-code font-semibold text-[var(--text-main)] w-[66px] shrink-0">
                        :{p.port}
                      </span>
                      <span className="text-[11px] font-code text-[var(--text-muted)] w-[110px] truncate shrink-0">
                        {p.address}
                      </span>
                      <span className="font-medium text-[var(--text-main)] truncate">
                        {p.process || 'unknown'}
                      </span>
                      {p.pid > 0 && (
                        <span className="text-[11px] font-code text-[var(--text-muted)] shrink-0">PID {p.pid}</span>
                      )}
                      {p.is_self && (
                        <span className="text-[10.5px] px-1.5 py-0.2 rounded bg-emerald-500/12 text-emerald-500 border border-emerald-500/25 shrink-0">
                          本服务
                        </span>
                      )}
                      {p.service_name && (
                        <span
                          className={`text-[10.5px] px-1.5 py-0.2 rounded border shrink-0 ${
                            p.conflict
                              ? 'bg-rose-500/12 text-rose-400 border-rose-500/30'
                              : 'bg-sky-500/12 text-sky-400 border-sky-500/25'
                          }`}
                        >
                          {p.conflict ? `冲突: ${p.service_name}` : `托管: ${p.service_name}`}
                        </span>
                      )}
                    </div>
                    <div className="shrink-0">
                      {!p.is_self && p.pid > 1 ? (
                        <ConfirmAction
                          label="终止"
                          onConfirm={async () => {
                            await api.killPortPID(p.pid);
                            toast(`已终止 PID ${p.pid} (:${p.port})`);
                            await load();
                          }}
                        />
                      ) : (
                        <span className="text-[11px] text-[var(--text-muted)] inline-flex items-center gap-1">
                          <Skull className="w-3 h-3 opacity-35" /> 保护
                        </span>
                      )}
                    </div>
                  </motion.div>
                ))}
              </AnimatePresence>
            )}
          </div>
        </div>
      </div>
    </CenterModal>
  );
}

export function BundleTransferModal({
  open,
  workspaceId,
  workspaceName,
  envSlug,
  onImported,
  onOpenVars,
  onClose,
}: {
  open: boolean;
  workspaceId: string;
  workspaceName: string;
  envSlug: string;
  onImported: () => void;
  onOpenVars?: () => void;
  onClose: () => void;
}) {
  const toast = useToast();
  const [mode, setMode] = useState<'export' | 'import'>('export');
  const [bundleObj, setBundleObj] = useState<Record<string, any> | null>(null);
  const [exportJson, setExportJson] = useState('');
  const [loadingExport, setLoadingExport] = useState(false);
  const [copied, setCopied] = useState(false);

  const [importJson, setImportJson] = useState('');
  const [importing, setImporting] = useState(false);
  const [importReport, setImportReport] = useState<BundleImportReport | null>(null);

  useEffect(() => {
    if (!open || !workspaceId) return;
    setImportReport(null);
    if (mode === 'export') {
      setLoadingExport(true);
      api
        .exportBundle(workspaceId, envSlug)
        .then((b) => {
          setBundleObj(b);
          setExportJson(JSON.stringify(b, null, 2));
        })
        .catch((e: any) => toast(e?.message || '导出配置包失败', 'err'))
        .finally(() => setLoadingExport(false));
    }
  }, [open, workspaceId, envSlug, mode, toast]);

  const handleDownload = () => {
    if (!exportJson) return;
    const blob = new Blob([exportJson], { type: 'application/json;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${(workspaceName || 'workspace').replace(/[^a-zA-Z0-9_-]/g, '-')}.devgent.json`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleImport = async () => {
    if (!importJson.trim()) {
      toast('请粘贴或选择 .devgent.json 文件', 'err');
      return;
    }
    setImporting(true);
    try {
      const rep = await api.importBundle(workspaceId, importJson);
      setImportReport(rep);
      toast(`导入完成：${rep.services_upserted} 服务 · ${rep.env_vars_upserted} 变量 · ${rep.rules_upserted} 规则`);
      onImported();
    } catch (e: any) {
      toast(e?.message || '导入失败', 'err');
    } finally {
      setImporting(false);
    }
  };

  const svcCount = Array.isArray(bundleObj?.services) ? bundleObj.services.length : 0;
  const varCount = Array.isArray(bundleObj?.env_template) ? bundleObj.env_template.length : 0;
  const ruleCount = Array.isArray(bundleObj?.code_rules) ? bundleObj.code_rules.length : 0;

  return (
    <CenterModal
      open={open}
      onClose={onClose}
      title="脱敏配置包 (.devgent.json)"
      size="lg"
      footer={
        mode === 'export' ? (
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5 text-[12px] text-emerald-500">
              <ShieldCheck className="w-3.5 h-3.5" /> 已自动脱敏
            </span>
            <div className="flex items-center gap-2">
              <SecondaryButton
                onClick={async () => {
                  await navigator.clipboard.writeText(exportJson).catch(() => {});
                  setCopied(true);
                  toast('已复制脱敏配置包 JSON');
                  setTimeout(() => setCopied(false), 1800);
                }}
                disabled={!exportJson}
              >
                <MorphCopyIcon copied={copied} className="w-3.5 h-3.5" />
                {copied ? '已复制' : '复制 JSON'}
              </SecondaryButton>
              <PrimaryButton onClick={handleDownload} disabled={!exportJson}>
                <Download className="w-3.5 h-3.5" />
                下载文件
              </PrimaryButton>
            </div>
          </div>
        ) : (
          <div className="flex items-center justify-end gap-2">
            <SecondaryButton onClick={onClose}>关闭</SecondaryButton>
            <PrimaryButton onClick={handleImport} disabled={importing}>
              <Upload className="w-3.5 h-3.5" />
              {importing ? '导入中...' : '幂等导入'}
            </PrimaryButton>
          </div>
        )
      }
    >
      <div className="space-y-3.5">
        <SegmentedTabs
          value={mode}
          onChange={setMode}
          items={[
            { id: 'export', label: '导出脱敏配置包' },
            { id: 'import', label: '导入配置包' },
          ]}
        />

        <AnimatePresence mode="wait">
          {mode === 'export' ? (
            <motion.div
              key="bundle-export"
              initial={{ opacity: 0, y: 4 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.14, ease: EASE_OUT_EXPO }}
              className="space-y-2.5"
            >
              <div className="grid grid-cols-3 gap-2">
                <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3 py-1.5 flex items-center justify-between text-[12px]">
                  <span className="text-[var(--text-muted)]">服务编排</span>
                  <AnimatedNumber value={svcCount} className="font-mono-num font-semibold text-[var(--text-main)]" />
                </div>
                <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3 py-1.5 flex items-center justify-between text-[12px]">
                  <span className="text-[var(--text-muted)]">变量模板</span>
                  <AnimatedNumber value={varCount} className="font-mono-num font-semibold text-[var(--text-main)]" />
                </div>
                <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3 py-1.5 flex items-center justify-between text-[12px]">
                  <span className="text-[var(--text-muted)]">代码规范</span>
                  <AnimatedNumber value={ruleCount} className="font-mono-num font-semibold text-[var(--text-main)]" />
                </div>
              </div>

              {loadingExport ? (
                <div className="h-56 rounded-xl shimmer-skeleton" />
              ) : (
                <pre className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-canvas)] font-code text-[12px] leading-relaxed text-[var(--text-main)] max-h-[42vh] overflow-auto select-text">
                  {exportJson}
                </pre>
              )}
            </motion.div>
          ) : (
            <motion.div
              key="bundle-import"
              initial={{ opacity: 0, y: 4 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.14, ease: EASE_OUT_EXPO }}
              className="space-y-3"
            >
              <div className="flex items-center justify-end">
                <label className="inline-flex items-center gap-1 text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer">
                  <Upload className="w-3 h-3" />
                  <span>读取本地 .devgent.json</span>
                  <input
                    type="file"
                    accept=".json"
                    className="hidden"
                    onChange={async (e) => {
                      const f = e.target.files?.[0];
                      if (f) setImportJson(await f.text());
                    }}
                  />
                </label>
              </div>
              <textarea
                rows={10}
                value={importJson}
                onChange={(e) => setImportJson(e.target.value)}
                placeholder='{"schema_version": "1", "services": [...], "env_template": [...]}'
                className="field-input font-code text-[12px] leading-relaxed resize-y"
              />
              {importReport && (
                <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/8 p-3 text-[12.5px] space-y-2">
                  <div className="flex items-center gap-1.5 font-medium text-emerald-500">
                    <CheckCircle2 className="w-4 h-4 shrink-0" />
                    <span>
                      导入成功：{importReport.services_upserted} 服务 · {importReport.env_vars_upserted} 变量 ·{' '}
                      {importReport.rules_upserted} 规则
                    </span>
                  </div>
                  {importReport.missing_secrets.length > 0 && (
                    <div className="flex items-center justify-between gap-2 text-[12px] text-amber-500">
                      <span className="truncate">待补填密钥：{importReport.missing_secrets.join('、')}</span>
                      {onOpenVars && (
                        <button
                          type="button"
                          onClick={onOpenVars}
                          className="inline-flex items-center gap-1 font-medium underline underline-offset-2 shrink-0 cursor-pointer"
                        >
                          前往变量页 <ArrowRight className="w-3 h-3" />
                        </button>
                      )}
                    </div>
                  )}
                </div>
              )}
            </motion.div>
          )}
        </AnimatePresence>
      </div>
    </CenterModal>
  );
}
