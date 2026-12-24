import React, { useId } from 'react';
import { Check, FolderGit2, Lock } from 'lucide-react';
import {
  type DatabaseConfig,
  type EnvironmentComparison,
  type EnvironmentMount,
  type MountConfig,
  type ProjectService,
  type ResolvedEnvironment,
  type SearchEngine,
  type SSHHost,
  type ToolchainRecord,
  type Workspace,
} from '../lib/api';
import {
  AetherSelect,
  AetherSwitch,
  AppTooltip,
  CenterModal,
  NumericInput,
  PrimaryButton,
  SecondaryButton,
  SlideDrawer,
} from './Primitives';
import {
  DatabaseTargetPicker,
  LocalSubdirPicker,
  RedisPrefixPicker,
  RemoteContainerPicker,
  RemoteDirPicker,
  SearchIndexPicker,
} from './ResourcePickers';
import { SlidingPill } from './MotionCraft';

export interface EnvFormState {
  id: string;
  slug: string;
  name: string;
  repo_ids: string[];
  base_env_id: string;
  read_only_locked: boolean;
  verify_cmd: string;
  health_url: string;
  activate: boolean;
  note: string;
}

export interface BranchFormState {
  slug: string;
  name: string;
  branch: string;
  isolate_ports: boolean;
  isolate_prefix: boolean;
  copy_env_vars: boolean;
  activate: boolean;
  note: string;
}

export interface MountFormState {
  slot_kind: EnvironmentMount['slot_kind'];
  slot_key: string;
  target_type: EnvironmentMount['target_type'];
  target_id: string;
  access_mode: string;
  is_default: boolean;
  config: MountConfig;
  note: string;
}

export interface SvcFormState {
  id: string;
  workspace_id: string;
  name: string;
  command: string;
  work_dir: string;
  env_name: string;
  port: number;
  depends_on: string[];
  ready_probe: string;
  auto_restart: boolean;
  note: string;
}

export function kindTagLabel(kind?: string): string {
  switch ((kind || '').toLowerCase()) {
    case 'workspace':
      return 'GIT';
    case 'postgres':
    case 'postgresql':
      return 'PG';
    case 'mysql':
      return 'MYSQL';
    case 'redis':
      return 'REDIS';
    case 'clickhouse':
      return 'CK';
    case 'mongodb':
      return 'MONGO';
    case 'sqlite':
      return 'SQLITE';
    case 'elasticsearch':
      return 'ES';
    case 'solr':
      return 'SOLR';
    case 'ssh':
      return 'SSH';
    case 'local_service':
      return '服务';
    default:
      return (kind || 'ASSET').toUpperCase();
  }
}

export function effectiveMountAccessMode(m: EnvironmentMount, envLocked?: boolean): string {
  const isSSH = m.target_type === 'ssh';
  if (envLocked || m.pool_locked || !m.target_writable) {
    return isSSH ? 'log_only' : 'ro';
  }
  if (m.access_mode) {
    if (m.access_mode === 'confirm') return isSSH ? 'log_only' : 'ro';
    return m.access_mode;
  }
  if (isSSH) {
    const g = m.effective_guardrail?.host_exec;
    if (g === 'allow') return 'allow_cmd';
    return 'log_only';
  }
  const g =
    m.target_type === 'local_service'
      ? m.effective_guardrail?.process_lifecycle
      : m.effective_guardrail?.data_mutate;
  if (g === 'allow') return 'rw';
  return 'ro';
}

export function mountScopeSummary(m: EnvironmentMount): string {
  const cfg = m.config || {};
  const parts: string[] = [];
  if (m.target_type === 'workspace') {
    if (cfg.branch_override) parts.push(`分支 ${cfg.branch_override}`);
    if (m.target_endpoint) parts.push(m.target_endpoint);
    return parts.join(' · ') || '默认工作分支';
  }
  if (cfg.database_override) parts.push(`库 ${cfg.database_override}`);
  if (cfg.schema_override) parts.push(`Schema ${cfg.schema_override}`);
  if (cfg.redis_db_override !== undefined && cfg.redis_db_override > 0) parts.push(`DB ${cfg.redis_db_override}`);
  if (cfg.key_prefix) parts.push(`前缀 ${cfg.key_prefix}`);
  if (cfg.index_override) parts.push(`索引 ${cfg.index_override}`);
  if (cfg.port_override) parts.push(`端口 :${cfg.port_override}`);
  if (cfg.base_url) parts.push(cfg.base_url);
  if (cfg.work_dir) parts.push(cfg.work_dir);
  if (cfg.containers && cfg.containers.length > 0) parts.push(`容器 ${cfg.containers.join(', ')}`);
  if (parts.length === 0 && m.target_endpoint) parts.push(m.target_endpoint);
  return parts.join(' · ') || '默认配置';
}

export function AccessModeSegment({
  mount,
  envReadOnlyLocked,
  busy,
  onChange,
}: {
  mount: EnvironmentMount;
  envReadOnlyLocked?: boolean;
  busy?: boolean;
  onChange: (mode: string) => void;
}) {
  const uid = useId();
  const isSSH = mount.target_type === 'ssh';
  const isLocalService = mount.target_type === 'local_service';
  const poolLocked = Boolean(mount.pool_locked || !mount.target_writable);
  const current = effectiveMountAccessMode(mount, envReadOnlyLocked);
  const options = isSSH
    ? [
        { id: 'log_only', label: '只读', write: false },
        { id: 'allow_cmd', label: '允许命令', write: true },
      ]
    : isLocalService
    ? [
        { id: 'ro', label: '仅看日志', write: false },
        { id: 'rw', label: '允许启停', write: true },
      ]
    : [
        { id: 'ro', label: '只读', write: false },
        { id: 'rw', label: '可写', write: true },
      ];

  return (
    <div className="inline-flex items-center rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-subtle)]/70 p-0.5 shrink-0">
      {poolLocked && (
        <AppTooltip content="该资源在资产池中已设为物理只读，环境层无法放宽写入权限">
          <span className="px-1.5 text-[var(--text-muted)] inline-flex items-center">
            <Lock className="w-3 h-3" />
          </span>
        </AppTooltip>
      )}
      {options.map((opt) => {
        const active = current === opt.id;
        const blockedByLock = opt.write && (poolLocked || Boolean(envReadOnlyLocked));
        return (
          <button
            key={opt.id}
            type="button"
            disabled={busy || blockedByLock}
            onClick={() => {
              if (!active && !blockedByLock) onChange(opt.id);
            }}
            title={
              poolLocked && opt.write
                ? '资产池已锁定物理只读'
                : envReadOnlyLocked && opt.write
                ? '当前环境已开启只读保护'
                : opt.label
            }
            className={`relative h-[24px] px-2 rounded-md text-[12px] transition-colors ${
              active
                ? opt.id === 'confirm'
                  ? 'text-amber-500 font-medium'
                  : 'text-[var(--text-main)] font-medium'
                : blockedByLock
                ? 'text-[var(--text-muted)]/45 cursor-not-allowed'
                : 'text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer'
            }`}
          >
            {active && (
              <SlidingPill
                layoutId={`access-seg-${uid}`}
                className={
                  opt.id === 'confirm'
                    ? 'bg-amber-500/14'
                    : 'bg-[var(--bg-surface-solid)] shadow-xs'
                }
              />
            )}
            <span className="relative z-10">{opt.label}</span>
          </button>
        );
      })}
    </div>
  );
}

export function EnvironmentDialogs({
  currentEnv,
  environments,
  workspaces,
  databases,
  servers,
  searchEngines,
  services,
  toolchains,
  primaryWs,
  envModalMode,
  setEnvModalMode,
  envForm,
  setEnvForm,
  onSaveEnvironment,
  showBranchModal,
  setShowBranchModal,
  branchForm,
  setBranchForm,
  onCreateBranchEnv,
  showMountModal,
  setShowMountModal,
  editingMountId,
  mountForm,
  setMountForm,
  onSaveMount,
  showSvcModal,
  setShowSvcModal,
  svcForm,
  setSvcForm,
  onSaveService,
  showCompare,
  setShowCompare,
  cmpSlugA,
  setCmpSlugA,
  cmpSlugB,
  setCmpSlugB,
  cmpData,
  loadingCmp,
}: {
  currentEnv: ResolvedEnvironment | null;
  environments: ResolvedEnvironment[];
  workspaces: Workspace[];
  databases: DatabaseConfig[];
  servers: SSHHost[];
  searchEngines: SearchEngine[];
  services: ProjectService[];
  toolchains: ToolchainRecord[];
  primaryWs: Workspace | null;
  envModalMode: 'create' | 'edit' | null;
  setEnvModalMode: (m: 'create' | 'edit' | null) => void;
  envForm: EnvFormState;
  setEnvForm: React.Dispatch<React.SetStateAction<EnvFormState>>;
  onSaveEnvironment: () => void;
  showBranchModal: boolean;
  setShowBranchModal: (v: boolean) => void;
  branchForm: BranchFormState;
  setBranchForm: React.Dispatch<React.SetStateAction<BranchFormState>>;
  onCreateBranchEnv: () => void;
  showMountModal: boolean;
  setShowMountModal: (v: boolean) => void;
  editingMountId: string;
  mountForm: MountFormState;
  setMountForm: React.Dispatch<React.SetStateAction<MountFormState>>;
  onSaveMount: () => void;
  showSvcModal: boolean;
  setShowSvcModal: (v: boolean) => void;
  svcForm: SvcFormState;
  setSvcForm: React.Dispatch<React.SetStateAction<SvcFormState>>;
  onSaveService: () => void;
  showCompare: boolean;
  setShowCompare: (v: boolean) => void;
  cmpSlugA: string;
  setCmpSlugA: (v: string) => void;
  cmpSlugB: string;
  setCmpSlugB: (v: string) => void;
  cmpData: EnvironmentComparison | null;
  loadingCmp: boolean;
}) {
  const selectedDbAsset = databases.find((d) => d.id === mountForm.target_id);
  const selectedServerAsset = servers.find((s) => s.id === mountForm.target_id);
  const svcWorkspace = workspaces.find((w) => w.id === svcForm.workspace_id) || primaryWs;

  return (
    <>
      {/* Modal 1: Create / Edit Global Environment */}
      <CenterModal
        open={envModalMode !== null}
        onClose={() => setEnvModalMode(null)}
        title={envModalMode === 'create' ? '新建环境' : '环境设置'}
        size="lg"
      >
        <div className="space-y-4">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">环境名称</label>
              <input
                className="field-input"
                value={envForm.name}
                onChange={(e) => setEnvForm((f) => ({ ...f, name: e.target.value }))}
              />
            </div>
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">英文标识</label>
              <input
                className="field-input font-code"
                value={envForm.slug}
                onChange={(e) => setEnvForm((f) => ({ ...f, slug: e.target.value }))}
              />
            </div>
          </div>

          {envModalMode === 'create' && workspaces.length > 0 && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1.5">
                关联代码库
              </label>
              <div className="flex flex-wrap gap-1.5">
                {workspaces.map((w) => {
                  const checked = envForm.repo_ids.includes(w.id);
                  return (
                    <button
                      key={w.id}
                      type="button"
                      onClick={() =>
                        setEnvForm((f) => ({
                          ...f,
                          repo_ids: checked ? f.repo_ids.filter((x) => x !== w.id) : [...f.repo_ids, w.id],
                        }))
                      }
                      className={`h-[30px] px-2.5 rounded-lg border text-[12.5px] inline-flex items-center gap-1.5 cursor-pointer ${
                        checked
                          ? 'border-[var(--text-main)] bg-[var(--bg-subtle)] text-[var(--text-main)] font-medium'
                          : 'border-[var(--border-subtle)] text-[var(--text-sub)]'
                      }`}
                    >
                      <FolderGit2 className="w-3.5 h-3.5" />
                      <span>{w.name}</span>
                      {checked && <Check className="w-3 h-3" />}
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">继承父环境</label>
            <AetherSelect
              value={envForm.base_env_id}
              onChange={(v) => setEnvForm((f) => ({ ...f, base_env_id: v }))}
              options={[
                { value: '', label: '不继承' },
                ...environments
                  .filter((e) => e.id !== envForm.id)
                  .map((e) => ({ value: e.id, label: `${e.name} (${e.slug})` })),
              ]}
            />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">验证命令</label>
              <input
                className="field-input font-code"
                value={envForm.verify_cmd}
                onChange={(e) => setEnvForm((f) => ({ ...f, verify_cmd: e.target.value }))}
              />
            </div>
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">健康检查 URL</label>
              <input
                className="field-input font-code"
                placeholder="http://127.0.0.1:8080/healthz"
                value={envForm.health_url}
                onChange={(e) => setEnvForm((f) => ({ ...f, health_url: e.target.value }))}
              />
            </div>
          </div>

          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">备注</label>
            <input
              className="field-input"
              value={envForm.note}
              onChange={(e) => setEnvForm((f) => ({ ...f, note: e.target.value }))}
            />
          </div>

          <div className="space-y-2.5 pt-1">
            <div className="flex items-center justify-between gap-3">
              <span className="text-[13px] text-[var(--text-main)]">只读保护</span>
              <AetherSwitch
                checked={envForm.read_only_locked}
                onChange={(v) => setEnvForm((f) => ({ ...f, read_only_locked: v }))}
              />
            </div>
            {envModalMode === 'create' && (
              <div className="flex items-center justify-between gap-3">
                <span className="text-[13px] text-[var(--text-main)]">创建后设为默认环境</span>
                <AetherSwitch
                  checked={envForm.activate}
                  onChange={(v) => setEnvForm((f) => ({ ...f, activate: v }))}
                />
              </div>
            )}
          </div>

          <div className="flex justify-end gap-2 pt-2">
            <SecondaryButton onClick={() => setEnvModalMode(null)}>取消</SecondaryButton>
            <PrimaryButton onClick={onSaveEnvironment}>保存</PrimaryButton>
          </div>
        </div>
      </CenterModal>

      {/* Modal 2: Create Branch Environment */}
      <CenterModal
        open={showBranchModal}
        onClose={() => setShowBranchModal(false)}
        title={`从「${currentEnv?.name || ''}」创建分支环境`}
        size="md"
      >
        <div className="space-y-4">
          <p className="text-[13px] text-[var(--text-sub)] leading-relaxed">
            分支环境自动继承当前环境的全部资源配置，并可自动偏移本地服务端口、隔离 Redis 键前缀，适合多任务或多 Agent 并行开发验证。
          </p>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">分支环境名称</label>
              <input
                className="field-input"
                value={branchForm.name}
                onChange={(e) => setBranchForm((f) => ({ ...f, name: e.target.value }))}
              />
            </div>
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">英文标识</label>
              <input
                className="field-input font-code"
                value={branchForm.slug}
                onChange={(e) => setBranchForm((f) => ({ ...f, slug: e.target.value }))}
              />
            </div>
          </div>
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">绑定 Git 分支</label>
            <input
              className="field-input font-code"
              value={branchForm.branch}
              onChange={(e) => setBranchForm((f) => ({ ...f, branch: e.target.value }))}
            />
          </div>
          <div className="space-y-2.5 pt-1">
            <div className="flex items-center justify-between gap-3">
              <span className="text-[13px] text-[var(--text-main)]">自动偏移本地服务端口</span>
              <AetherSwitch
                checked={branchForm.isolate_ports}
                onChange={(v) => setBranchForm((f) => ({ ...f, isolate_ports: v }))}
              />
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-[13px] text-[var(--text-main)]">自动隔离 Redis 键前缀</span>
              <AetherSwitch
                checked={branchForm.isolate_prefix}
                onChange={(v) => setBranchForm((f) => ({ ...f, isolate_prefix: v }))}
              />
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-[13px] text-[var(--text-main)]">复制当前环境变量与密钥组</span>
              <AetherSwitch
                checked={branchForm.copy_env_vars}
                onChange={(v) => setBranchForm((f) => ({ ...f, copy_env_vars: v }))}
              />
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <SecondaryButton onClick={() => setShowBranchModal(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={onCreateBranchEnv}>创建分支环境</PrimaryButton>
          </div>
        </div>
      </CenterModal>

      {/* Modal 3: Mount / Edit Resource */}
      <CenterModal
        open={showMountModal}
        onClose={() => setShowMountModal(false)}
        title={editingMountId ? '编辑关联资源' : '关联环境资源'}
        size="lg"
      >
        <div className="space-y-4">
          {mountForm.slot_kind === 'datastore' && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">资源类型</label>
              <AetherSelect
                value={mountForm.target_type}
                onChange={(v) => {
                  const nextType = v as EnvironmentMount['target_type'];
                  const nextTarget =
                    nextType === 'database'
                      ? databases.find((d) => d.kind !== 'redis')?.id || ''
                      : nextType === 'redis'
                      ? databases.find((d) => d.kind === 'redis')?.id || ''
                      : searchEngines[0]?.id || '';
                  setMountForm((f) => ({
                    ...f,
                    target_type: nextType,
                    target_id: nextTarget,
                    slot_key: nextType === 'database' ? 'main_db' : nextType === 'redis' ? 'cache' : 'search',
                    config: {},
                  }));
                }}
                options={[
                  { value: 'database', label: '关系型 / 分析型数据库' },
                  { value: 'redis', label: 'Redis 缓存实例' },
                  { value: 'search', label: '搜索引擎 (Elasticsearch / Solr)' },
                ]}
              />
            </div>
          )}

          {mountForm.slot_kind === 'workload' && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">资源类型</label>
              <AetherSelect
                value={mountForm.target_type}
                onChange={(v) => {
                  const nextType = v as EnvironmentMount['target_type'];
                  setMountForm((f) => ({
                    ...f,
                    target_type: nextType,
                    target_id: nextType === 'local_service' ? services[0]?.id || '' : servers[0]?.id || '',
                    slot_key: nextType === 'local_service' ? 'api' : 'app_host',
                    access_mode: nextType === 'ssh' ? 'log_only' : 'rw',
                    config: {},
                  }));
                }}
                options={[
                  { value: 'local_service', label: '本地启动服务' },
                  { value: 'ssh', label: '远程 SSH 服务器' },
                ]}
              />
            </div>
          )}

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">选择资产实例</label>
              <AetherSelect
                value={mountForm.target_id}
                onChange={(v) => setMountForm((f) => ({ ...f, target_id: v }))}
                options={
                  mountForm.target_type === 'workspace'
                    ? workspaces.map((w) => ({ value: w.id, label: `${w.name} (${w.path})` }))
                    : mountForm.target_type === 'database'
                    ? databases
                        .filter((d) => d.kind !== 'redis')
                        .map((d) => ({
                          value: d.id,
                          label: `${d.alias} (${d.kind.toUpperCase()}${d.readonly ? ' · 资产池只读' : ''})`,
                        }))
                    : mountForm.target_type === 'redis'
                    ? databases
                        .filter((d) => d.kind === 'redis')
                        .map((d) => ({
                          value: d.id,
                          label: `${d.alias}${d.readonly ? ' · 资产池只读' : ''}`,
                        }))
                    : mountForm.target_type === 'search'
                    ? searchEngines.map((s) => ({
                        value: s.id,
                        label: `${s.alias} (${s.kind.toUpperCase()}${(s as { allow_write?: boolean }).allow_write === false ? ' · 资产池只读' : ''})`,
                      }))
                    : mountForm.target_type === 'ssh'
                    ? servers.map((s) => ({
                        value: s.id,
                        label: `${s.alias} (${s.host}${s.read_only ? ' · 资产池仅读日志' : ''})`,
                      }))
                    : mountForm.target_type === 'local_service'
                    ? services.map((s) => ({ value: s.id, label: `${s.name} (:${s.port || 0})` }))
                    : toolchains.map((t) => ({ value: t.id, label: `${t.alias} (${t.kind} ${t.version})` }))
                }
              />
            </div>
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">环境内角色名</label>
              <input
                className="field-input font-code"
                value={mountForm.slot_key}
                onChange={(e) => setMountForm((f) => ({ ...f, slot_key: e.target.value }))}
              />
            </div>
          </div>

          {mountForm.target_type === 'workspace' && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">绑定分支</label>
              <input
                className="field-input font-code"
                placeholder="留空跟随当前分支"
                value={mountForm.config.branch_override || ''}
                onChange={(e) =>
                  setMountForm((f) => ({ ...f, config: { ...f.config, branch_override: e.target.value } }))
                }
              />
            </div>
          )}

          {mountForm.target_type === 'database' && mountForm.target_id && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">数据库名覆盖</label>
                <DatabaseTargetPicker
                  dbId={mountForm.target_id}
                  dbKind={selectedDbAsset?.kind}
                  mode="catalog"
                  value={mountForm.config.database_override || ''}
                  onChange={(v) =>
                    setMountForm((f) => ({ ...f, config: { ...f.config, database_override: v } }))
                  }
                />
              </div>
              <div>
                <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">Schema 覆盖</label>
                <DatabaseTargetPicker
                  dbId={mountForm.target_id}
                  dbKind={selectedDbAsset?.kind}
                  mode="schema"
                  value={mountForm.config.schema_override || ''}
                  onChange={(v) =>
                    setMountForm((f) => ({ ...f, config: { ...f.config, schema_override: v } }))
                  }
                />
              </div>
            </div>
          )}

          {mountForm.target_type === 'redis' && mountForm.target_id && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">Redis 键前缀隔离（可选）</label>
              <RedisPrefixPicker
                dbId={mountForm.target_id}
                value={mountForm.config.key_prefix || ''}
                onChange={(v) => setMountForm((f) => ({ ...f, config: { ...f.config, key_prefix: v } }))}
              />
            </div>
          )}

          {mountForm.target_type === 'search' && mountForm.target_id && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">索引范围（可选）</label>
              <SearchIndexPicker
                engineId={mountForm.target_id}
                value={mountForm.config.index_override || ''}
                onChange={(v) => setMountForm((f) => ({ ...f, config: { ...f.config, index_override: v } }))}
              />
            </div>
          )}

          {mountForm.target_type === 'local_service' && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">端口覆盖</label>
                <NumericInput
                  className="field-input font-mono-num"
                  value={mountForm.config.port_override}
                  onChange={(port) =>
                    setMountForm((f) => ({
                      ...f,
                      config: { ...f.config, port_override: port || undefined },
                    }))
                  }
                  max={65535}
                  maxLength={5}
                />
              </div>
              <div>
                <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">访问地址</label>
                <input
                  className="field-input font-code"
                  placeholder="http://127.0.0.1:8081"
                  value={mountForm.config.base_url || ''}
                  onChange={(e) =>
                    setMountForm((f) => ({ ...f, config: { ...f.config, base_url: e.target.value } }))
                  }
                />
              </div>
            </div>
          )}

          {mountForm.target_type === 'ssh' && selectedServerAsset && (
            <div className="space-y-3">
              <div>
                <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">允许访问的日志目录</label>
                <RemoteDirPicker
                  serverId={selectedServerAsset.id}
                  value={(mountForm.config.log_paths || []).join(', ')}
                  onChange={(csv) =>
                    setMountForm((f) => ({
                      ...f,
                      config: {
                        ...f.config,
                        log_paths: csv.split(',').map((x) => x.trim()).filter(Boolean),
                      },
                    }))
                  }
                />
              </div>
              <div>
                <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">关联容器（可选）</label>
                <RemoteContainerPicker
                  serverId={selectedServerAsset.id}
                  value={(mountForm.config.containers || []).join(', ')}
                  onChange={(csv) =>
                    setMountForm((f) => ({
                      ...f,
                      config: {
                        ...f.config,
                        containers: csv.split(',').map((x) => x.trim()).filter(Boolean),
                      },
                    }))
                  }
                />
              </div>
            </div>
          )}

          {(mountForm.slot_kind === 'datastore' || mountForm.slot_kind === 'workload') && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">访问权限</label>
              <AetherSelect
                value={mountForm.access_mode === 'confirm' ? (mountForm.target_type === 'ssh' ? 'log_only' : 'ro') : mountForm.access_mode}
                onChange={(v) => setMountForm((f) => ({ ...f, access_mode: v }))}
                options={
                  mountForm.target_type === 'ssh'
                    ? [
                        { value: 'log_only', label: '仅看日志' },
                        { value: 'allow_cmd', label: '允许命令' },
                      ]
                    : mountForm.target_type === 'local_service'
                    ? [
                        { value: 'ro', label: '仅看日志' },
                        { value: 'rw', label: '允许启停' },
                      ]
                    : [
                        { value: 'ro', label: '只读' },
                        { value: 'rw', label: '可写' },
                      ]
                }
              />
            </div>
          )}

          {mountForm.slot_kind === 'datastore' && (
            <div className="flex items-center justify-between gap-3">
              <span className="text-[13px] text-[var(--text-main)]">设为默认实例</span>
              <AetherSwitch
                checked={mountForm.is_default}
                onChange={(v) => setMountForm((f) => ({ ...f, is_default: v }))}
              />
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <SecondaryButton onClick={() => setShowMountModal(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={onSaveMount}>保存</PrimaryButton>
          </div>
        </div>
      </CenterModal>

      {/* Modal 4: Register / Edit Local Service */}
      <CenterModal
        open={showSvcModal}
        onClose={() => setShowSvcModal(false)}
        title={svcForm.id ? '编辑本地服务' : '新增本地启动服务'}
        size="md"
      >
        <div className="space-y-3.5">
          {workspaces.length > 1 && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">所属代码库</label>
              <AetherSelect
                value={svcForm.workspace_id}
                onChange={(v) => setSvcForm((f) => ({ ...f, workspace_id: v }))}
                options={workspaces.map((w) => ({ value: w.id, label: w.name }))}
              />
            </div>
          )}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div className="sm:col-span-2">
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">服务名称</label>
              <input
                className="field-input"
                value={svcForm.name}
                onChange={(e) => setSvcForm((f) => ({ ...f, name: e.target.value }))}
              />
            </div>
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">监听端口</label>
              <NumericInput
                className="field-input font-mono-num"
                value={svcForm.port}
                onChange={(port) => setSvcForm((f) => ({ ...f, port }))}
                max={65535}
                maxLength={5}
              />
            </div>
          </div>
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">启动命令</label>
            <input
              className="field-input font-code"
              value={svcForm.command}
              onChange={(e) => setSvcForm((f) => ({ ...f, command: e.target.value }))}
            />
          </div>
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">就绪探针</label>
            <input
              className="field-input font-code text-[12.5px]"
              value={svcForm.ready_probe}
              onChange={(e) => setSvcForm((f) => ({ ...f, ready_probe: e.target.value }))}
            />
            <div className="mt-1.5 flex items-center gap-1.5 flex-wrap">
              {[
                { label: `tcp:${svcForm.port || 8080}`, value: `tcp:${svcForm.port || 8080}` },
                {
                  label: `http://127.0.0.1:${svcForm.port || 8080}/health`,
                  value: `http://127.0.0.1:${svcForm.port || 8080}/health`,
                },
                { label: 'log:listening', value: 'log:listening' },
              ].map((preset) => (
                <button
                  key={preset.label}
                  type="button"
                  onClick={() => setSvcForm((f) => ({ ...f, ready_probe: preset.value }))}
                  className="text-[11px] font-code px-2 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--accent-primary)] text-[var(--text-muted)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer"
                >
                  {preset.label}
                </button>
              ))}
            </div>
          </div>
          {services.filter((s) => s.id !== svcForm.id && s.name !== svcForm.name).length > 0 && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1.5">前置依赖</label>
              <div className="flex flex-wrap gap-1.5">
                {services
                  .filter((s) => s.id !== svcForm.id && s.name !== svcForm.name)
                  .map((s) => {
                    const selected = svcForm.depends_on.includes(s.name);
                    return (
                      <button
                        key={s.id}
                        type="button"
                        onClick={() =>
                          setSvcForm((f) => ({
                            ...f,
                            depends_on: selected
                              ? f.depends_on.filter((d) => d !== s.name)
                              : [...f.depends_on, s.name],
                          }))
                        }
                        className={`px-2.5 py-1 rounded-lg border text-[12px] font-medium inline-flex items-center gap-1 transition-colors cursor-pointer ${
                          selected
                            ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                            : 'border-[var(--border-subtle)] text-[var(--text-sub)] hover:border-[var(--border-bright)]'
                        }`}
                      >
                        {selected && <Check className="w-3 h-3" />}
                        {s.name}
                      </button>
                    );
                  })}
              </div>
            </div>
          )}
          {svcWorkspace && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">子目录</label>
              <LocalSubdirPicker
                rootPath={svcWorkspace.path}
                value={svcForm.work_dir}
                onChange={(v) => setSvcForm((f) => ({ ...f, work_dir: v }))}
              />
            </div>
          )}
          <div className="flex items-center justify-between pt-1">
            <span className="text-[12.5px] text-[var(--text-sub)]">异常自动重启</span>
            <AetherSwitch
              size="sm"
              checked={svcForm.auto_restart}
              onChange={(v) => setSvcForm((f) => ({ ...f, auto_restart: v }))}
            />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <SecondaryButton onClick={() => setShowSvcModal(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={onSaveService}>保存</PrimaryButton>
          </div>
        </div>
      </CenterModal>

      {/* Drawer: Side-by-Side Environment Comparison */}
      <SlideDrawer open={showCompare} onClose={() => setShowCompare(false)} title="环境配置对比">
        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-3">
            <AetherSelect
              value={cmpSlugA}
              onChange={setCmpSlugA}
              options={environments.map((e) => ({ value: e.slug, label: `${e.name} (${e.slug})` }))}
            />
            <AetherSelect
              value={cmpSlugB}
              onChange={setCmpSlugB}
              options={environments.map((e) => ({ value: e.slug, label: `${e.name} (${e.slug})` }))}
            />
          </div>
          {loadingCmp ? (
            <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">正在比对环境差异...</div>
          ) : cmpData ? (
            <div className="space-y-4">
              <div className="rounded-xl border border-[var(--border-subtle)] overflow-hidden">
                <div className="px-3.5 py-2.5 bg-[var(--bg-subtle)]/60 border-b border-[var(--border-subtle)] text-[13px] font-semibold">
                  资源挂载差异 ({cmpData.mount_diffs.filter((d) => d.status !== 'identical').length})
                </div>
                <div className="divide-y divide-[var(--border-subtle)] text-[12.5px]">
                  {cmpData.mount_diffs.map((d) => (
                    <div key={`${d.slot_kind}:${d.slot_key}`} className="px-3.5 py-2.5 flex items-center justify-between gap-2">
                      <span className="font-code font-medium text-[var(--text-main)]">{d.slot_key}</span>
                      <span className="text-[var(--text-sub)]">
                        {d.status === 'identical' ? '一致' : d.differences?.join(' · ') || d.status}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
              {cmpData.env_key_diffs.length > 0 && (
                <div className="rounded-xl border border-[var(--border-subtle)] overflow-hidden">
                  <div className="px-3.5 py-2.5 bg-[var(--bg-subtle)]/60 border-b border-[var(--border-subtle)] text-[13px] font-semibold">
                    变量键差异
                  </div>
                  <div className="divide-y divide-[var(--border-subtle)] text-[12.5px]">
                    {cmpData.env_key_diffs.map((k) => (
                      <div key={k.key} className="px-3.5 py-2 flex items-center justify-between">
                        <span className="font-code">{k.key}</span>
                        <span className="text-[var(--text-sub)]">
                          {k.status === 'both_set'
                            ? '两侧均已配置'
                            : k.status === 'only_in_a'
                            ? `仅 ${cmpSlugA} 存在`
                            : `仅 ${cmpSlugB} 存在`}
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          ) : null}
        </div>
      </SlideDrawer>
    </>
  );
}
