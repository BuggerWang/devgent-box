import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import { Check, ChevronDown, GitBranch, Loader2, RefreshCw, Search } from 'lucide-react';
import { api, type BranchListResult } from '../lib/api';
import { AppTooltip, EASE_OUT_EXPO, useFloatingPosition, useToast } from './Primitives';

export function GitBranchSwitcher({
  workspaceId,
  data,
  align = 'right',
  onSwitched,
  onReload,
}: {
  workspaceId: string;
  data: BranchListResult | null;
  align?: 'left' | 'right';
  onSwitched?: (res: BranchListResult) => void;
  onReload?: () => Promise<void> | void;
}) {
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [switching, setSwitching] = useState<string | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const pos = useFloatingPosition(open, triggerRef, {
    align,
    matchWidth: false,
    minWidth: 296,
    preferredMaxHeight: 380,
  });

  useEffect(() => {
    if (!open) {
      setQuery('');
      return;
    }
    const onOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
        triggerRef.current?.focus();
      }
    };
    window.addEventListener('mousedown', onOutside);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onOutside);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const branches = data?.branches ?? [];
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return branches;
    return branches.filter((b) => b.name.toLowerCase().includes(q));
  }, [branches, query]);

  const localBranches = useMemo(() => filtered.filter((b) => !b.is_remote), [filtered]);
  const remoteBranches = useMemo(() => filtered.filter((b) => b.is_remote), [filtered]);

  if (!data || data.vcs_kind !== 'git') return null;

  const handleCheckout = async (branchName: string) => {
    if (!branchName || branchName === data.current || switching) {
      setOpen(false);
      return;
    }
    setSwitching(branchName);
    try {
      const updated = await api.scmCheckout(workspaceId, branchName);
      setOpen(false);
      toast(`已切换至分支 ${updated.current || branchName}`);
      onSwitched?.(updated);
    } catch (e: any) {
      toast(e?.message || '切换分支失败', 'err');
    } finally {
      setSwitching(null);
    }
  };

  const handleRefresh = async () => {
    if (!onReload || refreshing) return;
    setRefreshing(true);
    try {
      await onReload();
    } finally {
      setRefreshing(false);
    }
  };

  return (
    <div className="relative inline-block">
      <AppTooltip
        content={
          data.dirty_files > 0
            ? `当前分支 ${data.current || 'HEAD'} · ${data.dirty_files} 处未提交改动`
            : `切换 Git 分支（${data.current || 'HEAD'}${data.head ? ` · ${data.head}` : ''}）`
        }
      >
        <motion.button
          ref={triggerRef}
          type="button"
          whileTap={{ scale: 0.98 }}
          onClick={() => setOpen((v) => !v)}
          disabled={Boolean(switching)}
          className={`h-[30px] px-2.5 rounded-lg border text-[13px] inline-flex items-center gap-1.5 transition-[border-color,background-color] duration-150 cursor-pointer shrink-0 ${
            open
              ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--text-main)]'
              : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[var(--text-main)]'
          }`}
        >
          {switching ? (
            <Loader2 className="w-3.5 h-3.5 animate-spin text-[var(--accent-primary)] shrink-0" />
          ) : (
            <GitBranch className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />
          )}
          <span className="font-code text-[12.5px] font-medium max-w-[160px] truncate">
            {switching || data.current || 'HEAD'}
          </span>
          {data.dirty_files > 0 && (
            <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-md bg-amber-500/15 text-amber-500 text-[11px] font-mono-num">
              <span className="w-1.5 h-1.5 rounded-full bg-amber-500" />
              {data.dirty_files}
            </span>
          )}
          <ChevronDown className={`w-3.5 h-3.5 text-[var(--text-muted)] transition-transform duration-200 ${open ? 'rotate-180 text-[var(--text-main)]' : ''}`} />
        </motion.button>
      </AppTooltip>

      {typeof document !== 'undefined' &&
        createPortal(
          <AnimatePresence>
            {open && pos && (
              <motion.div
                ref={menuRef}
                initial={{ opacity: 0, y: pos.placement === 'top' ? 6 : -6, scale: 0.98 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: pos.placement === 'top' ? 4 : -4, scale: 0.98 }}
                transition={{ duration: 0.15, ease: EASE_OUT_EXPO }}
                style={{
                  position: 'fixed',
                  left: pos.left,
                  width: 296,
                  top: pos.top,
                  bottom: pos.bottom,
                  transformOrigin: pos.placement === 'top' ? 'bottom right' : 'top right',
                  boxShadow: 'var(--popover-shadow)',
                }}
                className="z-[80] rounded-2xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden flex flex-col"
              >
                <div className="p-2.5 border-b border-[var(--border-subtle)] flex items-center gap-2 shrink-0">
                  <div className="relative flex-1">
                    <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                    <input
                      value={query}
                      onChange={(e) => setQuery(e.target.value)}
                      placeholder="筛选分支..."
                      autoFocus
                      className="field-input w-full pl-8 pr-2.5 py-1.5 text-[12.5px]"
                    />
                  </div>
                  {onReload && (
                    <button
                      type="button"
                      onClick={handleRefresh}
                      title="刷新分支"
                      className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer shrink-0"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${refreshing ? 'animate-spin' : ''}`} />
                    </button>
                  )}
                </div>

                <div className="overflow-y-auto p-1.5 space-y-2" style={{ maxHeight: Math.max(140, pos.maxHeight - 96) }}>
                  {localBranches.length > 0 && (
                    <div>
                      <div className="px-2 py-1 text-[11.5px] font-medium text-[var(--text-muted)]">
                        本地分支 ({localBranches.length})
                      </div>
                      <div className="space-y-0.5">
                        {localBranches.map((b) => (
                          <button
                            key={b.name}
                            type="button"
                            onClick={() => handleCheckout(b.name)}
                            className={`w-full px-2.5 py-1.5 rounded-lg text-left flex items-center justify-between gap-2 transition-colors cursor-pointer ${
                              b.current
                                ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)] font-medium'
                                : 'hover:bg-[var(--bg-hover)] text-[var(--text-main)]'
                            }`}
                          >
                            <div className="flex items-center gap-2 min-w-0">
                              {b.current ? (
                                <Check className="w-3.5 h-3.5 shrink-0" />
                              ) : (
                                <span className="w-3.5 h-3.5 shrink-0" />
                              )}
                              <span className="font-code text-[12.5px] truncate">{b.name}</span>
                            </div>
                            <span className="font-code text-[11px] text-[var(--text-muted)] shrink-0">{b.hash}</span>
                          </button>
                        ))}
                      </div>
                    </div>
                  )}

                  {remoteBranches.length > 0 && (
                    <div>
                      <div className="px-2 py-1 text-[11.5px] font-medium text-[var(--text-muted)]">
                        远程分支 ({remoteBranches.length})
                      </div>
                      <div className="space-y-0.5">
                        {remoteBranches.map((b) => (
                          <button
                            key={b.name}
                            type="button"
                            onClick={() => handleCheckout(b.name)}
                            className="w-full px-2.5 py-1.5 rounded-lg text-left flex items-center justify-between gap-2 hover:bg-[var(--bg-hover)] text-[var(--text-sub)] transition-colors cursor-pointer"
                          >
                            <div className="flex items-center gap-2 min-w-0">
                              <span className="w-3.5 h-3.5 shrink-0" />
                              <span className="font-code text-[12.5px] truncate">{b.name}</span>
                            </div>
                            <span className="font-code text-[11px] text-[var(--text-muted)] shrink-0">{b.hash}</span>
                          </button>
                        ))}
                      </div>
                    </div>
                  )}

                  {localBranches.length === 0 && remoteBranches.length === 0 && (
                    <div className="py-6 text-center text-[12.5px] text-[var(--text-muted)]">无匹配分支</div>
                  )}
                </div>

                {data.dirty_files > 0 && (
                  <div className="px-3 py-2 border-t border-[var(--border-subtle)] bg-amber-500/8 text-[11.5px] text-amber-500 shrink-0">
                    有 {data.dirty_files} 处未提交改动，冲突时自动中止切换
                  </div>
                )}
              </motion.div>
            )}
          </AnimatePresence>,
          document.body,
        )}
    </div>
  );
}
