import { Cpu, Database, ExternalLink, FolderGit2, Loader2, Pencil, Play, Plus, RefreshCw, Server, Trash2 } from 'lucide-react';
import {
  type EnvironmentMount,
  type EnvironmentVerifyResult,
  type MountHealthItem,
  type ResolvedEnvironment,
  type Workspace,
} from '../lib/api';
import { motion } from 'motion/react';
import { AppTooltip } from './Primitives';
import { SpotlightSurface } from './MotionCraft';
import { AccessModeSegment, kindTagLabel, mountScopeSummary } from './EnvironmentModals';

export function EnvironmentResourcesGrid({
  currentEnv,
  workspaces,
  primaryWs,
  repoMounts,
  datastoreMounts,
  workloadMounts,
  toolchainMounts,
  healthByMountId,
  busyMountId,
  scanningTC,
  runningVerify,
  verifyResult,
  onOpenCreateWorkspace,
  onSelectWorkspace,
  onNavigate,
  onOpenMountDialog,
  onDeleteMount,
  onMountAccessChange,
  onScanToolchains,
  onOpenEditEnvironment,
  onRunVerify,
}: {
  currentEnv: ResolvedEnvironment;
  workspaces: Workspace[];
  primaryWs: Workspace | null;
  repoMounts: EnvironmentMount[];
  datastoreMounts: EnvironmentMount[];
  workloadMounts: EnvironmentMount[];
  toolchainMounts: EnvironmentMount[];
  healthByMountId: Map<string, MountHealthItem>;
  busyMountId: string;
  scanningTC: boolean;
  runningVerify: boolean;
  verifyResult: EnvironmentVerifyResult | null;
  onOpenCreateWorkspace: () => void;
  onSelectWorkspace: (id: string) => void;
  onNavigate: (target: string) => void;
  onOpenMountDialog: (
    slotKind: EnvironmentMount['slot_kind'],
    preferredType?: EnvironmentMount['target_type'],
    preset?: EnvironmentMount
  ) => void;
  onDeleteMount: (m: EnvironmentMount, label: string) => void;
  onMountAccessChange: (m: EnvironmentMount, mode: string) => void;
  onScanToolchains: () => void;
  onOpenEditEnvironment: () => void;
  onRunVerify: () => void;
}) {
  const renderHealthDot = (mountId: string) => {
    const item = healthByMountId.get(mountId);
    if (!item) return null;
    const isOk = item.status === 'ok';
    const isWarn = item.status === 'warn';
    const dotCls = isOk ? 'bg-emerald-400' : isWarn ? 'bg-amber-400' : 'bg-rose-400';
    const latCls =
      !isOk
        ? isWarn
          ? 'text-amber-400'
          : 'text-rose-400'
        : item.latency_ms > 200
        ? 'text-amber-400'
        : 'text-emerald-500';
    return (
      <AppTooltip content={`${item.detail}${item.latency_ms > 0 ? ` (${item.latency_ms}ms)` : ''}`}>
        <motion.span
          initial={{ opacity: 0, scale: 0.88 }}
          animate={{ opacity: 1, scale: 1 }}
          transition={{ duration: 0.18 }}
          className="inline-flex items-center gap-1 px-1.5 py-0.2 rounded-md bg-[var(--bg-subtle)] text-[11px] shrink-0"
        >
          <span className={`w-1.5 h-1.5 rounded-full ${dotCls}`} />
          {item.latency_ms > 0 ? <span className={`font-mono-num font-medium ${latCls}`}>{item.latency_ms}ms</span> : null}
        </motion.span>
      </AppTooltip>
    );
  };

  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
      {/* Card 1: Multi-Repository Code Mounts */}
      <SpotlightSurface className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] flex flex-col">
        <header className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <FolderGit2 className="w-4 h-4 text-[var(--text-sub)]" />
            <span className="text-[14px] font-semibold text-[var(--text-main)]">关联代码库</span>
            <span className="text-[12px] font-mono-num text-[var(--text-muted)]">
              {repoMounts.length || (primaryWs ? 1 : 0)}
            </span>
          </div>
          {workspaces.length === 0 ? (
            <button
              type="button"
              onClick={onOpenCreateWorkspace}
              className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
            >
              <Plus className="w-3 h-3" /> 导入代码库
            </button>
          ) : (
            <button
              type="button"
              onClick={() => onOpenMountDialog('code_repo', 'workspace')}
              className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
            >
              <Plus className="w-3 h-3" /> 关联代码库
            </button>
          )}
        </header>
        <div className="divide-y divide-[var(--border-subtle)] flex-1">
          {repoMounts.length > 0 ? (
            repoMounts.map((m) => {
              const ws = workspaces.find((w) => w.id === m.target_id);
              return (
                <div key={m.id} className="px-4 py-3 flex items-center justify-between gap-3 hover:bg-[var(--bg-subtle)]/35">
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="font-code text-[13px] font-medium text-[var(--text-main)]">{m.slot_key}</span>
                      <span className="text-[13px] text-[var(--text-sub)]">→ {ws?.name || m.target_alias || m.target_id}</span>
                      {m.inherited && <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[11.5px] text-[var(--text-muted)]">继承</span>}
                      {renderHealthDot(m.id)}
                    </div>
                    <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{mountScopeSummary(m)}</div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    {ws && (
                      <button
                        type="button"
                        onClick={() => {
                          onSelectWorkspace(ws.id);
                          onNavigate('projects:code');
                        }}
                        className="h-[24px] px-2 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                      >
                        <span>查看代码</span>
                        <ExternalLink className="w-3 h-3" />
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => onOpenMountDialog('code_repo', 'workspace', m)}
                      className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] cursor-pointer"
                    >
                      <Pencil className="w-3.5 h-3.5" />
                    </button>
                    {!m.inherited && repoMounts.length > 1 && (
                      <button
                        type="button"
                        onClick={() => onDeleteMount(m, '代码库挂载')}
                        className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-rose-400 hover:bg-[var(--bg-hover)] cursor-pointer"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    )}
                  </div>
                </div>
              );
            })
          ) : primaryWs ? (
            <div className="px-4 py-3 flex items-center justify-between gap-3">
              <div className="min-w-0 space-y-0.5">
                <div className="text-[13.5px] font-medium text-[var(--text-main)]">{primaryWs.name}</div>
                <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{primaryWs.path}</div>
              </div>
              <button
                type="button"
                onClick={() => {
                  onSelectWorkspace(primaryWs.id);
                  onNavigate('projects:code');
                }}
                className="h-[24px] px-2 rounded-md border border-[var(--border-subtle)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer"
              >
                查看代码
              </button>
            </div>
          ) : (
            <div className="px-4 py-7 text-center text-[13px] text-[var(--text-muted)]">
              暂无关联代码库
            </div>
          )}
        </div>
      </SpotlightSurface>

      {/* Card 2: Datastores */}
      <SpotlightSurface className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] flex flex-col">
        <header className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Database className="w-4 h-4 text-[var(--text-sub)]" />
            <span className="text-[14px] font-semibold text-[var(--text-main)]">数据与检索</span>
            <span className="text-[12px] font-mono-num text-[var(--text-muted)]">{datastoreMounts.length}</span>
          </div>
          <button
            type="button"
            onClick={() => onOpenMountDialog('datastore', 'database')}
            className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
          >
            <Plus className="w-3 h-3" /> 关联数据源
          </button>
        </header>
        <div className="divide-y divide-[var(--border-subtle)] flex-1">
          {datastoreMounts.length === 0 ? (
            <div className="px-4 py-7 text-center text-[13px] text-[var(--text-muted)]">
              暂无关联数据源
            </div>
          ) : (
            datastoreMounts.map((m) => (
              <div key={m.id} className="px-4 py-3 flex items-center justify-between gap-3 hover:bg-[var(--bg-subtle)]/35">
                <div className="min-w-0 space-y-0.5">
                  <div className="flex items-center gap-1.5 flex-wrap">
                    <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] font-code text-[11.5px] text-[var(--text-sub)]">
                      {kindTagLabel(m.target_kind || m.target_type)}
                    </span>
                    <span className="font-code text-[13px] font-medium text-[var(--text-main)]">{m.slot_key}</span>
                    <span className="text-[13px] text-[var(--text-sub)] truncate">→ {m.target_alias || m.target_id}</span>
                    {m.is_default && <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[11.5px] text-[var(--text-muted)]">默认</span>}
                    {m.inherited && <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[11.5px] text-[var(--text-muted)]">继承</span>}
                    {renderHealthDot(m.id)}
                  </div>
                  <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{mountScopeSummary(m)}</div>
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  <AccessModeSegment
                    mount={m}
                    envReadOnlyLocked={currentEnv.read_only_locked}
                    busy={busyMountId === m.id}
                    onChange={(mode) => onMountAccessChange(m, mode)}
                  />
                  <button
                    type="button"
                    onClick={() => onOpenMountDialog('datastore', m.target_type, m)}
                    className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] cursor-pointer"
                  >
                    <Pencil className="w-3.5 h-3.5" />
                  </button>
                  {!m.inherited && (
                    <button
                      type="button"
                      onClick={() => onDeleteMount(m, '数据源挂载')}
                      className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-rose-400 hover:bg-[var(--bg-hover)] cursor-pointer"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  )}
                </div>
              </div>
            ))
          )}
        </div>
      </SpotlightSurface>

      {/* Card 3: Services & SSH Hosts */}
      <SpotlightSurface className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] flex flex-col">
        <header className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Server className="w-4 h-4 text-[var(--text-sub)]" />
            <span className="text-[14px] font-semibold text-[var(--text-main)]">服务与服务器</span>
            <span className="text-[12px] font-mono-num text-[var(--text-muted)]">{workloadMounts.length}</span>
          </div>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={() => onOpenMountDialog('workload', 'local_service')}
              className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
            >
              <Plus className="w-3 h-3" /> 本地服务
            </button>
            <button
              type="button"
              onClick={() => onOpenMountDialog('workload', 'ssh')}
              className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
            >
              <Plus className="w-3 h-3" /> 服务器
            </button>
          </div>
        </header>
        <div className="divide-y divide-[var(--border-subtle)] flex-1">
          {workloadMounts.length === 0 ? (
            <div className="px-4 py-7 text-center text-[13px] text-[var(--text-muted)]">
              暂无关联服务或服务器
            </div>
          ) : (
            workloadMounts.map((m) => (
              <div key={m.id} className="px-4 py-3 flex items-center justify-between gap-3 hover:bg-[var(--bg-subtle)]/35">
                <div className="min-w-0 space-y-0.5">
                  <div className="flex items-center gap-1.5 flex-wrap">
                    <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] font-code text-[11.5px] text-[var(--text-sub)]">
                      {kindTagLabel(m.target_type)}
                    </span>
                    <span className="font-code text-[13px] font-medium text-[var(--text-main)]">{m.slot_key}</span>
                    <span className="text-[13px] text-[var(--text-sub)] truncate">→ {m.target_alias || m.target_id}</span>
                    {m.inherited && <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[11.5px] text-[var(--text-muted)]">继承</span>}
                    {renderHealthDot(m.id)}
                  </div>
                  <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{mountScopeSummary(m)}</div>
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  <AccessModeSegment
                    mount={m}
                    envReadOnlyLocked={currentEnv.read_only_locked}
                    busy={busyMountId === m.id}
                    onChange={(mode) => onMountAccessChange(m, mode)}
                  />
                  <button
                    type="button"
                    onClick={() => onOpenMountDialog('workload', m.target_type, m)}
                    className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] cursor-pointer"
                  >
                    <Pencil className="w-3.5 h-3.5" />
                  </button>
                  {!m.inherited && (
                    <button
                      type="button"
                      onClick={() => onDeleteMount(m, '服务/服务器挂载')}
                      className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-rose-400 hover:bg-[var(--bg-hover)] cursor-pointer"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  )}
                </div>
              </div>
            ))
          )}
        </div>
      </SpotlightSurface>

      {/* Card 4: Runtime Toolchains & Verification */}
      <SpotlightSurface className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] flex flex-col justify-between">
        <div>
          <header className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Cpu className="w-4 h-4 text-[var(--text-sub)]" />
              <span className="text-[14px] font-semibold text-[var(--text-main)]">运行时与验证</span>
              <span className="text-[12px] font-mono-num text-[var(--text-muted)]">{toolchainMounts.length}</span>
            </div>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                onClick={onScanToolchains}
                disabled={scanningTC}
                className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
              >
                <RefreshCw className={`w-3 h-3 ${scanningTC ? 'animate-spin' : ''}`} />
                <span>扫描本机</span>
              </button>
              <button
                type="button"
                onClick={() => onOpenMountDialog('toolchain', 'toolchain')}
                className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
              >
                <Plus className="w-3 h-3" /> 添加运行时
              </button>
            </div>
          </header>
          <div className="divide-y divide-[var(--border-subtle)]">
            {toolchainMounts.length === 0 ? (
              <div className="px-4 py-5 text-[13px] text-[var(--text-muted)]">
                默认使用系统 PATH
              </div>
            ) : (
              toolchainMounts.map((m) => (
                <div key={m.id} className="px-4 py-2.5 flex items-center justify-between gap-3 hover:bg-[var(--bg-subtle)]/35">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] font-code text-[11.5px] text-[var(--text-sub)]">
                        {kindTagLabel(m.target_kind)}
                      </span>
                      <span className="font-code text-[13px] font-medium text-[var(--text-main)]">{m.target_alias || m.slot_key}</span>
                    </div>
                    <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{m.target_endpoint}</div>
                  </div>
                  {!m.inherited && (
                    <button
                      type="button"
                      onClick={() => onDeleteMount(m, '运行时挂载')}
                      className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-rose-400 cursor-pointer"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  )}
                </div>
              ))
            )}
          </div>
        </div>

        <div className="border-t border-[var(--border-subtle)] bg-[var(--bg-subtle)]/35 px-4 py-3 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <div className="min-w-0">
              <div className="text-[12.5px] font-medium text-[var(--text-main)]">验证命令与健康地址</div>
              <div className="text-[12px] font-code text-[var(--text-muted)] truncate">
                {currentEnv.verify_cmd || currentEnv.health_url
                  ? [currentEnv.verify_cmd, currentEnv.health_url].filter(Boolean).join(' · ')
                  : '未配置'}
              </div>
            </div>
            <div className="flex items-center gap-1.5 shrink-0">
              {!currentEnv.verify_cmd && !currentEnv.health_url ? (
                <button
                  type="button"
                  onClick={onOpenEditEnvironment}
                  className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer"
                >
                  配置验证
                </button>
              ) : (
                <button
                  type="button"
                  onClick={onRunVerify}
                  disabled={runningVerify}
                  className="h-[26px] px-2.5 rounded-lg bg-[var(--cta-bg)] text-[var(--cta-fg)] hover:bg-[var(--cta-hover)] text-[12px] font-medium inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
                >
                  {runningVerify ? <Loader2 className="w-3 h-3 animate-spin" /> : <Play className="w-3 h-3" />}
                  <span>执行验证</span>
                </button>
              )}
            </div>
          </div>
          {verifyResult && verifyResult.env_id === currentEnv.id && (
            <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] p-2.5 space-y-1.5">
              <div className="flex items-center justify-between text-[12px]">
                <span className={verifyResult.ok ? 'text-emerald-500 font-medium' : 'text-rose-400 font-medium'}>
                  {verifyResult.ok ? '验证通过' : `验证失败 (exit ${verifyResult.exit_code ?? -1})`}
                </span>
                <span className="font-mono-num text-[var(--text-muted)]">{verifyResult.duration_ms}ms</span>
              </div>
              {verifyResult.output && (
                <pre className="max-h-[110px] overflow-y-auto text-[11.5px] font-code text-[var(--text-sub)] whitespace-pre-wrap leading-relaxed">
                  {verifyResult.output}
                </pre>
              )}
            </div>
          )}
        </div>
      </SpotlightSurface>
    </div>
  );
}
