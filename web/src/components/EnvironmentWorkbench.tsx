import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ArrowLeftRight, Check, ChevronDown, Settings2, Shield, ShieldAlert } from 'lucide-react';
import { api, type ActionGate, type ResolvedEnvironment } from '../lib/api';
import { useFloatingPosition, useToast } from './Primitives';

export const ENV_COLOR_TOKENS: Record<
  string,
  {
    dot: string;
    activePill: string;
    badgeBg: string;
    badgeText: string;
    badgeBorder: string;
    bannerBg: string;
    bannerBorder: string;
  }
> = {
  emerald: {
    dot: 'bg-emerald-400',
    activePill: 'border-emerald-500/40 bg-emerald-500/10 text-[var(--text-main)]',
    badgeBg: 'bg-emerald-500/12',
    badgeText: 'text-emerald-400',
    badgeBorder: 'border-emerald-500/25',
    bannerBg: 'bg-emerald-500/8',
    bannerBorder: 'border-emerald-500/25',
  },
  sky: {
    dot: 'bg-sky-400',
    activePill: 'border-sky-500/40 bg-sky-500/10 text-[var(--text-main)]',
    badgeBg: 'bg-sky-500/12',
    badgeText: 'text-sky-400',
    badgeBorder: 'border-sky-500/25',
    bannerBg: 'bg-sky-500/8',
    bannerBorder: 'border-sky-500/25',
  },
  amber: {
    dot: 'bg-amber-400',
    activePill: 'border-amber-500/40 bg-amber-500/10 text-[var(--text-main)]',
    badgeBg: 'bg-amber-500/12',
    badgeText: 'text-amber-400',
    badgeBorder: 'border-amber-500/25',
    bannerBg: 'bg-amber-500/8',
    bannerBorder: 'border-amber-500/28',
  },
  rose: {
    dot: 'bg-rose-400',
    activePill: 'border-rose-500/40 bg-rose-500/10 text-[var(--text-main)]',
    badgeBg: 'bg-rose-500/12',
    badgeText: 'text-rose-400',
    badgeBorder: 'border-rose-500/25',
    bannerBg: 'bg-rose-500/9',
    bannerBorder: 'border-rose-500/30',
  },
  violet: {
    dot: 'bg-violet-400',
    activePill: 'border-violet-500/40 bg-violet-500/10 text-[var(--text-main)]',
    badgeBg: 'bg-violet-500/12',
    badgeText: 'text-violet-400',
    badgeBorder: 'border-violet-500/25',
    bannerBg: 'bg-violet-500/8',
    bannerBorder: 'border-violet-500/25',
  },
  slate: {
    dot: 'bg-slate-400',
    activePill: 'border-slate-500/40 bg-slate-500/10 text-[var(--text-main)]',
    badgeBg: 'bg-slate-500/12',
    badgeText: 'text-slate-300',
    badgeBorder: 'border-slate-500/25',
    bannerBg: 'bg-slate-500/8',
    bannerBorder: 'border-slate-500/25',
  },
};

export function envPaletteFor(color?: string) {
  return ENV_COLOR_TOKENS[color || 'emerald'] || ENV_COLOR_TOKENS.emerald;
}

export function envGateLabel(g?: ActionGate, rwStyle = false): string {
  if (rwStyle) {
    switch (g) {
      case 'deny':
        return '只读';
      case 'ask':
        return '需确认';
      default:
        return '可写';
    }
  }
  switch (g) {
    case 'deny':
      return '禁止';
    case 'ask':
      return '需确认';
    default:
      return '允许';
  }
}

export function envGateBadgeClass(g?: ActionGate): string {
  switch (g) {
    case 'deny':
      return 'bg-rose-500/12 text-rose-400 border-rose-500/25';
    case 'ask':
      return 'bg-amber-500/12 text-amber-400 border-amber-500/25';
    default:
      return 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25';
  }
}

// --- Top-Bar Compact Environment Switcher Pill ---

export function EnvironmentSwitcherPill({
  environments,
  activeEnv,
  onActivated,
  onManageEnvironments,
}: {
  environments: ResolvedEnvironment[];
  activeEnv: ResolvedEnvironment | null;
  onActivated: () => void;
  onManageEnvironments: () => void;
}) {
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const [switchingId, setSwitchingId] = useState('');
  const btnRef = useRef<HTMLButtonElement>(null);
  const pos = useFloatingPosition(open, btnRef, {
    align: 'right',
    matchWidth: false,
    minWidth: 288,
    preferredMaxHeight: 340,
  });

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (btnRef.current?.contains(target)) return;
      const portalEl = document.getElementById('devgent-env-switcher-menu');
      if (portalEl?.contains(target)) return;
      setOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    return () => window.removeEventListener('mousedown', onDown);
  }, [open]);

  if (!activeEnv) return null;
  const pal = envPaletteFor(activeEnv.policy_profile?.ui_meta?.color);
  const badgeTxt = activeEnv.policy_profile?.ui_meta?.badge || activeEnv.policy_profile?.name || '读写开发';

  const handleSelect = async (env: ResolvedEnvironment) => {
    if (env.is_active) {
      setOpen(false);
      return;
    }
    setSwitchingId(env.id);
    try {
      await api.activateEnvironment(env.id);
      toast(`已切换至 ${env.name}`);
      setOpen(false);
      onActivated();
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setSwitchingId('');
    }
  };

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="inline-flex items-center gap-1.5 h-[30px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/85 hover:bg-[var(--bg-surface-solid)] text-[13px] transition-colors cursor-pointer shrink-0"
      >
        <span className={`w-2 h-2 rounded-full shrink-0 ${pal.dot}`} />
        <span className="font-medium text-[var(--text-main)] max-w-[128px] truncate">{activeEnv.name}</span>
        <span className={`px-1.5 py-0.5 rounded-md border text-[10.5px] font-medium leading-none ${pal.badgeBg} ${pal.badgeText} ${pal.badgeBorder}`}>
          {badgeTxt}
        </span>
        <ChevronDown className="w-3.5 h-3.5 text-[var(--text-muted)]" />
      </button>

      {open &&
        pos &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            id="devgent-env-switcher-menu"
            style={{
              position: 'fixed',
              left: pos.left,
              top: pos.top,
              bottom: pos.bottom,
              minWidth: pos.minWidth,
              maxHeight: pos.maxHeight,
              boxShadow: 'var(--popover-shadow)',
            }}
            className="z-[85] rounded-2xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden flex flex-col"
          >
            <div className="px-3.5 py-2 border-b border-[var(--border-subtle)] flex items-center justify-between">
              <span className="text-[11.5px] font-medium text-[var(--text-muted)]">当前连接环境</span>
              <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">{environments.length} 个</span>
            </div>
            <div className="flex-1 overflow-y-auto p-1.5 space-y-0.5">
              {environments.map((env) => {
                const p = envPaletteFor(env.policy_profile?.ui_meta?.color);
                const b = env.policy_profile?.ui_meta?.badge || env.policy_profile?.name;
                return (
                  <button
                    key={env.id}
                    type="button"
                    disabled={switchingId === env.id}
                    onClick={() => handleSelect(env)}
                    className={`w-full text-left px-3 py-2 rounded-xl flex items-center justify-between gap-2.5 transition-colors cursor-pointer ${
                      env.is_active
                        ? 'bg-[var(--bg-elevated)] border border-[var(--border-bright)]'
                        : 'hover:bg-[var(--bg-hover)] border border-transparent'
                    }`}
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className={`w-2 h-2 rounded-full shrink-0 ${p.dot}`} />
                        <span className="text-[13px] font-medium truncate">{env.name}</span>
                        <span className="text-[11px] font-code text-[var(--text-muted)]">{env.slug}</span>
                      </div>
                      <div className="mt-1 flex items-center gap-1.5 text-[11px] text-[var(--text-muted)]">
                        <span className={`px-1.5 py-0.5 rounded border text-[10px] ${p.badgeBg} ${p.badgeText} ${p.badgeBorder}`}>
                          {b}
                        </span>
                        <span>· {env.mounts?.length || 0} 项资源</span>
                      </div>
                    </div>
                    {env.is_active && <Check className="w-4 h-4 text-emerald-400 shrink-0" />}
                  </button>
                );
              })}
            </div>
            <div className="p-1.5 border-t border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40">
              <button
                type="button"
                onClick={() => {
                  setOpen(false);
                  onManageEnvironments();
                }}
                className="w-full px-3 py-1.5 rounded-xl text-[12px] font-medium text-[var(--accent-primary)] hover:bg-[var(--bg-hover)] flex items-center justify-between cursor-pointer"
              >
                <span>打开环境配置</span>
                <Settings2 className="w-3.5 h-3.5" />
              </button>
            </div>
          </div>,
          document.body
        )}
    </>
  );
}

// --- Compact Protective Status Strip (Only visible when active environment enables banner protection) ---

export function EnvironmentProtectiveBanner({
  activeEnv,
  canCompare,
  onOpenWorkbench,
  onOpenCompare,
}: {
  activeEnv: ResolvedEnvironment | null;
  canCompare: boolean;
  onOpenWorkbench: () => void;
  onOpenCompare?: () => void;
}) {
  if (!activeEnv || !activeEnv.policy_profile?.ui_meta?.banner) return null;
  const pal = envPaletteFor(activeEnv.policy_profile.ui_meta.color);
  const eff = activeEnv.effective_policy;

  return (
    <div className={`shrink-0 px-3.5 py-2 rounded-xl border ${pal.bannerBg} ${pal.bannerBorder} flex items-center justify-between gap-3 flex-wrap`}>
      <div className="flex items-center gap-2 flex-wrap text-[12.5px]">
        <ShieldAlert className={`w-4 h-4 shrink-0 ${pal.badgeText}`} />
        <span className="font-medium text-[var(--text-main)]">
          当前处于「{activeEnv.name}」保护模式：
        </span>
        <span className={`px-1.5 py-0.5 rounded border text-[11.5px] ${envGateBadgeClass(eff.data_mutate)}`}>
          数据库 {envGateLabel(eff.data_mutate, true)}
        </span>
        <span className={`px-1.5 py-0.5 rounded border text-[11.5px] ${envGateBadgeClass(eff.process_lifecycle)}`}>
          本地服务 {envGateLabel(eff.process_lifecycle)}
        </span>
        <span className={`px-1.5 py-0.5 rounded border text-[11.5px] ${envGateBadgeClass(eff.host_exec)}`}>
          远程命令 {envGateLabel(eff.host_exec)}
        </span>
      </div>
      <div className="flex items-center gap-2">
        {canCompare && onOpenCompare && (
          <button
            type="button"
            onClick={onOpenCompare}
            className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[11.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
          >
            <ArrowLeftRight className="w-3 h-3" /> 环境对比
          </button>
        )}
        <button
          type="button"
          onClick={onOpenWorkbench}
          className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[11.5px] text-[var(--text-main)] font-medium inline-flex items-center gap-1 cursor-pointer"
        >
          <Shield className="w-3 h-3" /> 环境设置
        </button>
      </div>
    </div>
  );
}
