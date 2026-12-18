import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowLeftRight,
  Box,
  Check,
  Copy,
  Cpu,
  Database,
  FolderGit2,
  GitFork,
  KeyRound,
  Lock,
  LockOpen,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Server,
  Shield,
  SlidersHorizontal,
  Sparkles,
  Square,
  Star,
  Terminal,
} from 'lucide-react';
import {
  api,
  type ActionGate,
  type DatabaseConfig,
  type EnvironmentComparison,
  type EnvironmentMount,
  type EnvVar,
  type GuardrailSpec,
  type MountConfig,
  type PolicyProfile,
  type ProjectService,
  type ResolvedEnvironment,
  type SearchEngine,
  type ServiceLogLine,
  type SSHHost,
  type ToolchainRecord,
  type Workspace,
} from '../lib/api';
import {
  AetherSelect,
  AetherSwitch,
  AppTooltip,
  CenterModal,
  ConfirmAction,
  GlassCard,
  HoldConfirmButton,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  SlideDrawer,
  useToast,
} from '../components/Primitives';
import { AssetSwitcherBar, type AssetSwitcherItem } from '../components/AssetSwitcherBar';
import {
  DatabaseTargetPicker,
  LocalSubdirPicker,
  RedisPrefixPicker,
  RemoteContainerPicker,
  RemoteDirPicker,
  SearchIndexPicker,
} from '../components/ResourcePickers';
import { envGateBadgeClass, envGateLabel, envPaletteFor } from '../components/EnvironmentWorkbench';
import { EnvPage } from './EnvPage';

export type EnvSubView = 'resources' | 'services' | 'vars';

const PERMISSION_ROWS: Array<{
  key: keyof Pick<GuardrailSpec, 'data_mutate' | 'process_lifecycle' | 'host_exec' | 'fs_write' | 'traffic_replay'>;
  label: string;
  desc: string;
}> = [
  { key: 'data_mutate', label: '数据库与缓存写入', desc: 'INSERT / UPDATE / DELETE / DDL 及 Redis、MongoDB 写操作' },
  { key: 'process_lifecycle', label: '本地服务启停', desc: '启动、停止或重启当前项目托管的本地开发进程' },
  { key: 'host_exec', label: '远程服务器命令', desc: '在关联的 SSH 主机上执行终端诊断或运维指令' },
  { key: 'fs_write', label: '远程文件修改', desc: '通过 SFTP 上传文件或修改远端服务器配置' },
  { key: 'traffic_replay', label: '自动化请求触发', desc: '触发外部接口调用、Webhook 或浏览器动作回放' },
];

function kindDisplayLabel(kind?: string): string {
  const k = (kind || '').toLowerCase();
  switch (k) {
    case 'postgres':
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
      return '本地服务';
    case 'conda':
      return 'CONDA';
    case 'venv':
      return 'VENV';
    case 'jdk':
      return 'JDK';
    case 'node':
      return 'NODE';
    case 'go':
      return 'GO';
    default:
      return (kind || 'ASSET').toUpperCase();
  }
}

export function EnvironmentsPage({
  workspaces,
  activeWorkspace,
  initialView = 'resources',
  onSelectWorkspace,
  onOpenCreateWorkspace,
  onNavigate,
}: {
  workspaces: Workspace[];
  activeWorkspace: Workspace | null;
  initialView?: EnvSubView;
  onSelectWorkspace: (id: string) => void;
  onOpenCreateWorkspace: () => void;
  onNavigate: (target: string) => void;
}) {
  const toast = useToast();
  const [view, setView] = useState<EnvSubView>(initialView);
  useEffect(() => {
    setView(initialView);
  }, [initialView]);

  const [environments, setEnvironments] = useState<ResolvedEnvironment[]>([]);
  const [selectedEnvId, setSelectedEnvId] = useState('');
  const [policyProfiles, setPolicyProfiles] = useState<PolicyProfile[]>([]);
  const [toolchains, setToolchains] = useState<ToolchainRecord[]>([]);
  const [databases, setDatabases] = useState<DatabaseConfig[]>([]);
  const [servers, setServers] = useState<SSHHost[]>([]);
  const [searchEngines, setSearchEngines] = useState<SearchEngine[]>([]);
  const [services, setServices] = useState<ProjectService[]>([]);
  const [envVarsPreview, setEnvVarsPreview] = useState<EnvVar[]>([]);
  const [scanningTC, setScanningTC] = useState(false);

  // Local Service Runner console state
  const [activeSvcId, setActiveSvcId] = useState('');
  const [svcLogs, setSvcLogs] = useState<ServiceLogLine[]>([]);
  const [showSvcModal, setShowSvcModal] = useState(false);
  const [svcForm, setSvcForm] = useState({
    id: '',
    name: '',
    command: '',
    work_dir: '',
    env_name: 'dev',
    port: 0,
    note: '',
  });
  const logEndRef = useRef<HTMLDivElement>(null);

  // Create / Edit Environment Modal
  const [envModalMode, setEnvModalMode] = useState<'create' | 'edit' | null>(null);
  const [envForm, setEnvForm] = useState({
    id: '',
    slug: '',
    name: '',
    base_env_id: '',
    policy_profile_id: 'pol_free_dev',
    activate: true,
    note: '',
  });

  // Clone Modal
  const [showCloneModal, setShowCloneModal] = useState(false);
  const [cloneForm, setCloneForm] = useState({
    slug: '',
    name: '',
    mode: 'inherit' as 'inherit' | 'snapshot',
    policy_profile_id: 'pol_hybrid_ro_db',
    copy_env_vars: true,
    activate: true,
    note: '',
  });

  // Add / Edit Resource Mount Modal
  const [showMountModal, setShowMountModal] = useState(false);
  const [editingMountId, setEditingMountId] = useState('');
  const [mountForm, setMountForm] = useState<{
    slot_kind: EnvironmentMount['slot_kind'];
    slot_key: string;
    target_type: EnvironmentMount['target_type'];
    target_id: string;
    is_default: boolean;
    config: MountConfig;
    note: string;
  }>({
    slot_kind: 'datastore',
    slot_key: '',
    target_type: 'database',
    target_id: '',
    is_default: true,
    config: {},
    note: '',
  });

  // Per-Mount Permission Lock Modal
  const [lockMount, setLockMount] = useState<EnvironmentMount | null>(null);
  const [mountLockSpec, setMountLockSpec] = useState<GuardrailSpec>({});

  // Custom Permission Rules Modal
  const [showPolicyModal, setShowPolicyModal] = useState(false);
  const [studioSpec, setStudioSpec] = useState<GuardrailSpec>({});
  const [newTemplateName, setNewTemplateName] = useState('');
  const [newTemplateColor, setNewTemplateColor] = useState('violet');
  const [newTemplateBanner, setNewTemplateBanner] = useState(true);

  // Manual Toolchain Modal
  const [showTCModal, setShowTCModal] = useState(false);
  const [tcForm, setTcForm] = useState({
    alias: '',
    kind: 'conda',
    version: '',
    home_dir: '',
    bin_dir: '',
    note: '',
  });

  // Side-by-Side Environment Compare Drawer
  const [showCompare, setShowCompare] = useState(false);
  const [cmpSlugA, setCmpSlugA] = useState('');
  const [cmpSlugB, setCmpSlugB] = useState('');
  const [cmpData, setCmpData] = useState<EnvironmentComparison | null>(null);
  const [loadingCmp, setLoadingCmp] = useState(false);

  const loadAll = async (wsId: string) => {
    try {
      const [envs, profs, tcs, dbs, srvs, srchs, svcs] = await Promise.all([
        api.listEnvironments(wsId),
        api.listPolicyProfiles(),
        api.listToolchains(),
        api.listAllDatabases(),
        api.listAllServers(),
        api.listSearchEngines(),
        api.listServices(wsId),
      ]);
      setEnvironments(envs);
      setPolicyProfiles(profs);
      setToolchains(tcs);
      setDatabases(dbs);
      setServers(srvs);
      setSearchEngines(srchs);
      setServices(svcs);
      if (svcs.length > 0 && (!activeSvcId || !svcs.some((x) => x.id === activeSvcId))) {
        setActiveSvcId(svcs[0].id);
      }
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  useEffect(() => {
    if (activeWorkspace?.id) {
      loadAll(activeWorkspace.id);
    }
  }, [activeWorkspace?.id]);

  useEffect(() => {
    if (environments.length === 0) return;
    if (!selectedEnvId || !environments.some((e) => e.id === selectedEnvId)) {
      const act = environments.find((e) => e.is_active) || environments[0];
      setSelectedEnvId(act.id);
    }
  }, [environments, selectedEnvId]);

  const currentEnv = useMemo(
    () => environments.find((e) => e.id === selectedEnvId) || environments[0] || null,
    [environments, selectedEnvId]
  );

  // Determine the .env vault group bound to currentEnv
  const boundEnvGroup = useMemo(() => {
    if (!currentEnv) return 'dev';
    const m = (currentEnv.mounts || []).find((x) => x.slot_kind === 'env_group' && x.target_type === 'env_vault' && x.target_id);
    return m?.target_id || currentEnv.slug || 'dev';
  }, [currentEnv]);

  const loadEnvPreview = async () => {
    if (!activeWorkspace?.id || !boundEnvGroup) return;
    try {
      const list = await api.listEnv(activeWorkspace.id, boundEnvGroup);
      setEnvVarsPreview(list);
    } catch {
      setEnvVarsPreview([]);
    }
  };

  useEffect(() => {
    loadEnvPreview();
  }, [activeWorkspace?.id, boundEnvGroup]);

  // Poll logs when viewing the `services` console
  const activeService = useMemo(
    () => services.find((s) => s.id === activeSvcId) || services[0] || null,
    [services, activeSvcId]
  );

  useEffect(() => {
    if (view !== 'services' || !activeService) return;
    let alive = true;
    const pull = async () => {
      try {
        const res = await api.serviceLogs(activeService.id, 240);
        if (alive) setSvcLogs(res.lines ?? []);
      } catch {}
    };
    pull();
    const timer = window.setInterval(pull, 2200);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, [view, activeService?.id]);

  // Compare effect
  useEffect(() => {
    if (!showCompare || !activeWorkspace || !cmpSlugA || !cmpSlugB || cmpSlugA === cmpSlugB) return;
    let cancelled = false;
    setLoadingCmp(true);
    api
      .compareEnvironments(activeWorkspace.id, cmpSlugA, cmpSlugB)
      .then((res) => {
        if (!cancelled) setCmpData(res);
      })
      .catch((e: any) => {
        if (!cancelled) toast(e.message, 'err');
      })
      .finally(() => {
        if (!cancelled) setLoadingCmp(false);
      });
    return () => {
      cancelled = true;
    };
  }, [showCompare, activeWorkspace?.id, cmpSlugA, cmpSlugB]);

  if (!activeWorkspace) {
    return (
      <GlassCard className="p-12 text-center space-y-4">
        <div className="text-[16px] font-semibold">尚未添加项目工作区</div>
        <PrimaryButton onClick={onOpenCreateWorkspace}>
          <Plus className="w-4 h-4" /> 选择本地项目文件夹
        </PrimaryButton>
      </GlassCard>
    );
  }

  const switcherItems: AssetSwitcherItem[] = environments.map((env) => {
    const pal = envPaletteFor(env.policy_profile?.ui_meta?.color);
    const badge = env.is_active ? '当前' : env.policy_profile?.ui_meta?.badge || env.policy_profile?.name;
    return {
      id: env.id,
      label: env.name,
      subtitle: `env="${env.slug}" · ${env.policy_profile?.name || ''}`,
      badge,
      dotClass: pal.dot,
      activeClass: pal.activePill,
      tags: [
        ...(env.is_active ? [{ label: '当前生效', tone: 'emerald' as const }] : []),
        ...(env.base_env_slug ? [{ label: `继承 ${env.base_env_slug}`, tone: 'sky' as const }] : []),
      ],
    };
  });

  const datastoreMounts = (currentEnv?.mounts || []).filter((m) => m.slot_kind === 'datastore');
  const workloadMounts = (currentEnv?.mounts || []).filter((m) => m.slot_kind === 'workload');
  const toolchainMounts = (currentEnv?.mounts || []).filter((m) => m.slot_kind === 'toolchain');
  const runningSvcCount = services.filter((s) => s.runtime?.status === 'running').length;

  const handleScanToolchains = async () => {
    setScanningTC(true);
    try {
      const res = await api.scanToolchains(activeWorkspace.id);
      toast(`已扫描本机运行时，共可用 ${res.toolchains.length} 项工具链`);
      await loadAll(activeWorkspace.id);
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setScanningTC(false);
    }
  };

  const handleQuickToggleDefault = async (m: EnvironmentMount) => {
    if (!currentEnv) return;
    try {
      await api.upsertEnvironmentMount(currentEnv.id, {
        id: m.inherited ? undefined : m.id,
        slot_kind: m.slot_kind,
        slot_key: m.slot_key,
        target_type: m.target_type,
        target_id: m.target_id,
        is_default: !m.is_default,
        config: m.config,
        policy_override: m.policy_override,
        enabled: true,
        note: m.note,
      });
      await loadAll(activeWorkspace.id);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const openMountDialog = (
    slotKind: EnvironmentMount['slot_kind'],
    preferredType?: EnvironmentMount['target_type'],
    preset?: EnvironmentMount
  ) => {
    if (preset) {
      setEditingMountId(preset.inherited ? '' : preset.id);
      setMountForm({
        slot_kind: preset.slot_kind,
        slot_key: preset.slot_key,
        target_type: preset.target_type,
        target_id: preset.target_id,
        is_default: preset.is_default,
        config: { ...(preset.config || {}) },
        note: preset.note || '',
      });
      setShowMountModal(true);
      return;
    }

    let tt: EnvironmentMount['target_type'] = preferredType || 'database';
    let tid = '';
    if (slotKind === 'datastore') {
      const sqls = databases.filter((d) => d.kind !== 'redis');
      const reds = databases.filter((d) => d.kind === 'redis');
      if (!preferredType) {
        if (sqls.length > 0) tt = 'database';
        else if (reds.length > 0) tt = 'redis';
        else if (searchEngines.length > 0) tt = 'search';
      }
      if (tt === 'database') tid = sqls[0]?.id || '';
      else if (tt === 'redis') tid = reds[0]?.id || '';
      else if (tt === 'search') tid = searchEngines[0]?.id || '';
    } else if (slotKind === 'workload') {
      if (!preferredType) {
        tt = servers.length > 0 ? 'ssh' : 'local_service';
      }
      if (tt === 'ssh') tid = servers[0]?.id || '';
      else tid = services[0]?.id || '';
    } else if (slotKind === 'toolchain') {
      tt = 'toolchain';
      tid = toolchains[0]?.id || '';
    } else {
      tt = 'env_vault';
      tid = currentEnv?.slug || 'dev';
    }

    setEditingMountId('');
    setMountForm({
      slot_kind: slotKind,
      slot_key: '',
      target_type: tt,
      target_id: tid,
      is_default: datastoreMounts.length === 0 && slotKind === 'datastore',
      config: {},
      note: '',
    });
    setShowMountModal(true);
  };

  const targetOptionsForType = (tType: EnvironmentMount['target_type']) => {
    switch (tType) {
      case 'database':
        return databases
          .filter((d) => d.kind !== 'redis')
          .map((d) => ({ value: d.id, label: `${d.alias} (${kindDisplayLabel(d.kind)})`, description: d.db_name || `${d.host}:${d.port}` }));
      case 'redis':
        return databases
          .filter((d) => d.kind === 'redis')
          .map((d) => ({ value: d.id, label: d.alias, description: `${d.host}:${d.port}/${d.db_name || '0'}` }));
      case 'search':
        return searchEngines.map((se) => ({ value: se.id, label: `${se.alias} (${kindDisplayLabel(se.kind)})`, description: se.endpoint }));
      case 'ssh':
        return servers.map((h) => ({ value: h.id, label: h.alias, description: `${h.username}@${h.host}:${h.port}` }));
      case 'local_service':
        return services.map((sv) => ({ value: sv.id, label: sv.name, description: sv.command }));
      case 'toolchain':
        return toolchains.map((tc) => ({ value: tc.id, label: tc.alias, description: tc.bin_dir }));
      default:
        return [];
    }
  };

  const selectedDBForPicker = databases.find((d) => d.id === mountForm.target_id);
  const selectedServerForPicker = servers.find((h) => h.id === mountForm.target_id);

  const handleSaveMount = async () => {
    if (!currentEnv) return;
    if (!mountForm.target_id.trim()) {
      toast('请先选择目标资源', 'err');
      return;
    }
    try {
      // Auto-derive a clean deterministic slot_key if creating a brand-new mount without overriding an existing slot
      let slotKey = mountForm.slot_key.trim();
      if (!slotKey) {
        if (mountForm.target_type === 'env_vault') {
          slotKey = 'primary-env';
        } else if (mountForm.target_type === 'toolchain') {
          const tc = toolchains.find((x) => x.id === mountForm.target_id);
          slotKey = `tc-${tc?.kind || 'custom'}-${mountForm.target_id.slice(-4)}`;
        } else {
          slotKey = `${mountForm.target_type}-${mountForm.target_id}`;
        }
      }
      const payload = {
        ...mountForm,
        slot_key: slotKey,
        enabled: true,
      };
      if (editingMountId) {
        await api.updateEnvironmentMount(editingMountId, payload);
      } else {
        await api.upsertEnvironmentMount(currentEnv.id, payload);
      }
      setShowMountModal(false);
      toast('已保存环境资源配置');
      await loadAll(activeWorkspace.id);
      await loadEnvPreview();
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleSavePolicyChange = async (profileId: string) => {
    if (!currentEnv) return;
    try {
      await api.updateEnvironment(currentEnv.id, {
        slug: currentEnv.slug,
        name: currentEnv.name,
        base_env_id: currentEnv.base_env_id,
        policy_profile_id: profileId,
        policy_override: {},
        note: currentEnv.note,
      });
      toast('已更新环境安全模式');
      await loadAll(activeWorkspace.id);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden">
      {/* Row 1: Unified Top Bar — Project Selector + Horizontal Environment Pills + 3 Clean Views */}
      <div className="shrink-0 flex items-center justify-between gap-3 flex-wrap pb-2.5 border-b border-[var(--border-subtle)]">
        <div className="flex items-center gap-2.5 flex-1 min-w-0">
          <AetherSelect
            size="sm"
            ariaLabel="切换项目"
            value={activeWorkspace.id}
            onChange={onSelectWorkspace}
            menuMinWidth={240}
            leadingIcon={<FolderGit2 className="w-3.5 h-3.5 text-indigo-400" />}
            options={workspaces.map((w) => ({
              value: w.id,
              label: w.name,
              description: w.path,
            }))}
            footerAction={{
              label: '+ 新增项目工作区',
              onClick: onOpenCreateWorkspace,
            }}
          />

          <div className="h-4 w-[1px] bg-[var(--border-subtle)] shrink-0" />

          <div className="flex-1 min-w-[200px]">
            <AssetSwitcherBar
              items={switcherItems}
              activeId={currentEnv?.id || ''}
              onSelect={setSelectedEnvId}
              addLabel="新建环境"
              searchPlaceholder="搜索环境名称或标识..."
              onAdd={() => {
                setEnvForm({
                  id: '',
                  slug: '',
                  name: '',
                  base_env_id: currentEnv?.id || '',
                  policy_profile_id: 'pol_hybrid_ro_db',
                  activate: true,
                  note: '',
                });
                setEnvModalMode('create');
              }}
            />
          </div>
        </div>

        <SegmentedTabs
          value={view}
          onChange={setView}
          items={[
            { id: 'resources', label: '资源配置' },
            {
              id: 'services',
              label: `本地服务${services.length > 0 ? ` (${runningSvcCount > 0 ? `${runningSvcCount}/` : ''}${services.length})` : ''}`,
            },
            { id: 'vars', label: `环境变量${envVarsPreview.length > 0 ? ` (${envVarsPreview.length})` : ''}` },
          ]}
        />
      </div>

      {/* View 1: Resource Mounts & Safety Policy Board */}
      {view === 'resources' && currentEnv && (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
          {/* Sleek Single-Line Control Strip (Zero tutorial walls, zero redundant dropdowns) */}
          <GlassCard className="px-4 py-3 flex items-center justify-between gap-3 flex-wrap">
            <div className="flex items-center gap-2.5 flex-wrap">
              <span className={`w-2.5 h-2.5 rounded-full shrink-0 ${envPaletteFor(currentEnv.policy_profile?.ui_meta?.color).dot}`} />
              <span className="text-[15.5px] font-semibold tracking-tight">{currentEnv.name}</span>

              <AppTooltip content={`Agent 工具可通过 env="${currentEnv.slug}" 指定此环境`}>
                <span className="px-2 py-0.5 rounded-md bg-[var(--bg-elevated)] border border-[var(--border-subtle)] font-code text-[11.5px] text-[var(--text-muted)]">
                  {currentEnv.slug}
                </span>
              </AppTooltip>

              {currentEnv.base_env_slug && (
                <span className="px-2 py-0.5 rounded-md bg-sky-500/10 border border-sky-500/25 text-sky-400 text-[11.5px] inline-flex items-center gap-1">
                  <GitFork className="w-3 h-3" /> 继承自 {currentEnv.base_env_name || currentEnv.base_env_slug}
                </span>
              )}

              <AppTooltip content="修改环境名称、标识或继承关系">
                <button
                  type="button"
                  onClick={() => {
                    setEnvForm({
                      id: currentEnv.id,
                      slug: currentEnv.slug,
                      name: currentEnv.name,
                      base_env_id: currentEnv.base_env_id || '',
                      policy_profile_id: currentEnv.policy_profile_id,
                      activate: currentEnv.is_active,
                      note: currentEnv.note || '',
                    });
                    setEnvModalMode('edit');
                  }}
                  className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] transition cursor-pointer"
                >
                  <Pencil className="w-3.5 h-3.5" />
                </button>
              </AppTooltip>

              {currentEnv.is_active ? (
                <span className="px-2 py-0.5 rounded-md bg-emerald-500/12 border border-emerald-500/25 text-emerald-400 text-[11.5px] font-medium inline-flex items-center gap-1">
                  <Check className="w-3 h-3" /> 当前默认环境
                </span>
              ) : (
                <button
                  type="button"
                  onClick={async () => {
                    await api.activateEnvironment(currentEnv.id);
                    toast(`已将「${currentEnv.name}」设为当前默认环境`);
                    await loadAll(activeWorkspace.id);
                  }}
                  className="px-2.5 py-1 rounded-lg bg-[var(--accent-soft)] border border-[var(--accent-primary)]/35 text-[var(--accent-primary)] text-[12px] font-medium hover:opacity-90 transition cursor-pointer"
                >
                  设为默认环境
                </button>
              )}
            </div>

            {/* Right Controls: Clean Policy Selector + Live Micro Tags + Clone / Compare */}
            <div className="flex items-center gap-2 flex-wrap">
              <div className="flex items-center gap-1.5">
                <Shield className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                <AetherSelect
                  size="sm"
                  ariaLabel="安全策略模式"
                  value={currentEnv.policy_profile_id}
                  onChange={handleSavePolicyChange}
                  menuMinWidth={272}
                  options={policyProfiles.map((p) => ({
                    value: p.id,
                    label: p.name,
                    description: p.description,
                  }))}
                />
              </div>

              <div className="hidden md:flex items-center gap-1.5 text-[11.5px]">
                <span className={`px-2 py-0.5 rounded-md border ${envGateBadgeClass(currentEnv.effective_policy.data_mutate)}`}>
                  数据{envGateLabel(currentEnv.effective_policy.data_mutate, true)}
                </span>
                <span className="px-2 py-0.5 rounded-md bg-[var(--bg-elevated)] border border-[var(--border-subtle)] font-mono-num text-[var(--text-sub)]">
                  {((currentEnv.effective_policy.query_timeout_ms || 5000) / 1000).toFixed(0)}s · {currentEnv.effective_policy.max_rows || 200}行
                </span>
              </div>

              <AppTooltip content="自定义细粒度权限与查询配额">
                <button
                  type="button"
                  onClick={() => {
                    setStudioSpec({ ...currentEnv.effective_policy });
                    setShowPolicyModal(true);
                  }}
                  className="px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 transition cursor-pointer"
                >
                  <SlidersHorizontal className="w-3.5 h-3.5" /> 权限细项
                </button>
              </AppTooltip>

              <button
                type="button"
                onClick={() => {
                  setCloneForm({
                    slug: `${currentEnv.slug}-ro`,
                    name: `${currentEnv.name} · 联调`,
                    mode: 'inherit',
                    policy_profile_id: 'pol_hybrid_ro_db',
                    copy_env_vars: true,
                    activate: true,
                    note: '',
                  });
                  setShowCloneModal(true);
                }}
                className="px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 transition cursor-pointer"
              >
                <Copy className="w-3.5 h-3.5" /> 克隆
              </button>

              {environments.length >= 2 && (
                <button
                  type="button"
                  onClick={() => {
                    const a = currentEnv.slug;
                    const b = environments.find((e) => e.slug !== a)?.slug || environments[0].slug;
                    setCmpSlugA(a);
                    setCmpSlugB(b);
                    setShowCompare(true);
                  }}
                  className="px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 transition cursor-pointer"
                >
                  <ArrowLeftRight className="w-3.5 h-3.5" /> 对比
                </button>
              )}

              {environments.length > 1 && (
                <ConfirmAction
                  onConfirm={async () => {
                    await api.deleteEnvironment(currentEnv.id);
                    toast('已删除环境');
                    await loadAll(activeWorkspace.id);
                  }}
                />
              )}
            </div>
          </GlassCard>

          {/* Clean 3-Column Bento Grid */}
          <div className="grid grid-cols-1 xl:grid-cols-3 gap-4 items-start">
            {/* Column 1: Databases, Redis & Search */}
            <GlassCard className="p-5 space-y-3">
              <div className="flex items-center justify-between gap-2">
                <div className="text-[14px] font-semibold flex items-center gap-2">
                  <Database className="w-4 h-4 text-sky-400" />
                  <span>数据与检索</span>
                  <span className="text-[12px] font-mono-num text-[var(--text-muted)]">{datastoreMounts.length}</span>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => openMountDialog('datastore')}
                    className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer transition"
                  >
                    <Plus className="w-3 h-3" /> 添加
                  </button>
                  <button
                    type="button"
                    onClick={() => onNavigate('data')}
                    className="text-[12px] text-[var(--text-muted)] hover:text-[var(--accent-primary)] cursor-pointer transition"
                  >
                    资产池 →
                  </button>
                </div>
              </div>

              {datastoreMounts.length === 0 ? (
                <div className="py-8 rounded-xl border border-dashed border-[var(--border-subtle)] text-center space-y-2">
                  <div className="text-[12.5px] text-[var(--text-muted)]">暂未关联数据库、缓存或检索集群</div>
                  <button
                    type="button"
                    onClick={() => openMountDialog('datastore')}
                    className="text-[12.5px] text-[var(--accent-primary)] font-medium hover:underline cursor-pointer"
                  >
                    + 选择全局数据源
                  </button>
                </div>
              ) : (
                <div className="space-y-2.5">
                  {datastoreMounts.map((m) => {
                    const eff = m.effective_guardrail || currentEnv.effective_policy;
                    const isRO = eff.data_mutate === 'deny' || Boolean(eff.force_ro_tx);
                    const hasLocalLock =
                      Boolean(m.policy_override?.data_mutate) ||
                      Boolean(m.policy_override?.query_timeout_ms) ||
                      Boolean(m.policy_override?.max_rows) ||
                      m.policy_override?.force_ro_tx !== undefined;
                    return (
                      <div
                        key={m.id}
                        className={`p-3.5 rounded-xl border transition space-y-1.5 ${
                          m.inherited
                            ? 'border-dashed border-sky-500/35 bg-sky-500/[0.03]'
                            : 'group border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-subtle)]'
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <AppTooltip content={m.is_default ? '当前默认数据源（Agent 不传别名时自动命中）' : '设为默认数据源'}>
                              <button
                                type="button"
                                onClick={() => handleQuickToggleDefault(m)}
                                className="p-0.5 rounded hover:bg-amber-500/10 cursor-pointer shrink-0 transition"
                              >
                                <Star
                                  className={`w-3.5 h-3.5 ${
                                    m.is_default
                                      ? 'text-amber-400 fill-amber-400'
                                      : 'text-[var(--text-muted)]/40 hover:text-amber-400'
                                  }`}
                                />
                              </button>
                            </AppTooltip>
                            <span className="font-medium text-[13.5px] truncate">{m.target_alias || m.target_id}</span>
                            <span className="text-[10.5px] font-mono-num px-1.5 py-0.5 rounded bg-sky-500/12 text-sky-400 shrink-0">
                              {kindDisplayLabel(m.target_kind || m.target_type)}
                            </span>
                          </div>

                          <div className="flex items-center gap-0.5 shrink-0 row-actions-reveal">
                            {m.target_type !== 'search' && (
                              <AppTooltip content={hasLocalLock ? '已启用单独限权锁（点击调整）' : '单独收紧此数据源读写与行数限制'}>
                                <button
                                  type="button"
                                  onClick={() => {
                                    setLockMount(m);
                                    setMountLockSpec({ ...(m.policy_override || {}) });
                                  }}
                                  className={`p-1.5 rounded-lg transition cursor-pointer ${
                                    hasLocalLock
                                      ? 'text-amber-400 bg-amber-500/12'
                                      : 'text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                                  }`}
                                >
                                  {isRO ? <Lock className="w-3.5 h-3.5" /> : <LockOpen className="w-3.5 h-3.5" />}
                                </button>
                              </AppTooltip>
                            )}

                            <AppTooltip content={m.inherited ? '在此环境中替换为其他数据源' : '编辑库名 / Schema / 索引'}>
                              <button
                                type="button"
                                onClick={() => openMountDialog('datastore', m.target_type, m)}
                                className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] transition cursor-pointer"
                              >
                                <Pencil className="w-3.5 h-3.5" />
                              </button>
                            </AppTooltip>

                            {m.overrides_parent ? (
                              <AppTooltip content={`还原为 ${m.parent_env_slug} 的继承数据源`}>
                                <button
                                  type="button"
                                  onClick={async () => {
                                    await api.deleteEnvironmentMount(m.id);
                                    toast('已还原为继承配置');
                                    await loadAll(activeWorkspace.id);
                                  }}
                                  className="p-1.5 rounded-lg text-sky-400 hover:bg-sky-500/10 transition cursor-pointer"
                                >
                                  <RotateCcw className="w-3.5 h-3.5" />
                                </button>
                              </AppTooltip>
                            ) : !m.inherited ? (
                              <ConfirmAction
                                onConfirm={async () => {
                                  await api.deleteEnvironmentMount(m.id);
                                  toast('已移除');
                                  await loadAll(activeWorkspace.id);
                                }}
                              />
                            ) : null}
                          </div>
                        </div>

                        {m.target_endpoint && (
                          <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{m.target_endpoint}</div>
                        )}

                        <div className="flex items-center gap-1.5 flex-wrap pt-0.5 text-[11px]">
                          {m.inherited && (
                            <span className="px-1.5 py-0.5 rounded bg-sky-500/12 text-sky-400">
                              继承自 {m.inherited_from_slug}
                            </span>
                          )}
                          {m.config?.database_override && (
                            <span className="px-1.5 py-0.5 rounded bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] font-code text-[var(--text-sub)]">
                              库: {m.config.database_override}
                            </span>
                          )}
                          {m.config?.schema_override && (
                            <span className="px-1.5 py-0.5 rounded bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] font-code text-[var(--text-sub)]">
                              Schema: {m.config.schema_override}
                            </span>
                          )}
                          {m.config?.key_prefix && (
                            <span className="px-1.5 py-0.5 rounded bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] font-code text-[var(--text-sub)]">
                              前缀: {m.config.key_prefix}
                            </span>
                          )}
                          {m.config?.index_override && (
                            <span className="px-1.5 py-0.5 rounded bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] font-code text-[var(--text-sub)]">
                              索引: {m.config.index_override}
                            </span>
                          )}
                          {m.target_type !== 'search' && (
                            <span
                              className={`px-1.5 py-0.5 rounded ${
                                isRO ? 'bg-rose-500/10 text-rose-400' : 'bg-emerald-500/10 text-emerald-400'
                              }`}
                            >
                              {isRO ? '只读' : eff.data_mutate === 'ask' ? '写需确认' : '可写'}
                            </span>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </GlassCard>

            {/* Column 2: Remote Servers & Local Services */}
            <GlassCard className="p-5 space-y-3">
              <div className="flex items-center justify-between gap-2">
                <div className="text-[14px] font-semibold flex items-center gap-2">
                  <Server className="w-4 h-4 text-emerald-400" />
                  <span>服务与服务器</span>
                  <span className="text-[12px] font-mono-num text-[var(--text-muted)]">{workloadMounts.length}</span>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => openMountDialog('workload', 'ssh')}
                    className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer transition"
                  >
                    <Plus className="w-3 h-3" /> 服务器
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setSvcForm({
                        id: '',
                        name: '',
                        command: '',
                        work_dir: '',
                        env_name: currentEnv.slug,
                        port: 0,
                        note: '',
                      });
                      setShowSvcModal(true);
                    }}
                    className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer transition"
                  >
                    <Plus className="w-3 h-3" /> 本地服务
                  </button>
                </div>
              </div>

              {workloadMounts.length === 0 && services.length === 0 ? (
                <div className="py-8 rounded-xl border border-dashed border-[var(--border-subtle)] text-center space-y-2">
                  <div className="text-[12.5px] text-[var(--text-muted)]">暂未配置远程服务器或本地启动服务</div>
                  <div className="flex items-center justify-center gap-3 text-[12.5px]">
                    <button
                      type="button"
                      onClick={() => openMountDialog('workload', 'ssh')}
                      className="text-[var(--accent-primary)] font-medium hover:underline cursor-pointer"
                    >
                      + 关联服务器
                    </button>
                    <button
                      type="button"
                      onClick={() => onNavigate('servers')}
                      className="text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                    >
                      服务器池 →
                    </button>
                  </div>
                </div>
              ) : (
                <div className="space-y-2.5">
                  {workloadMounts.map((m) => {
                    const isLocalSvc = m.target_type === 'local_service';
                    const liveSvc = isLocalSvc ? services.find((s) => s.id === m.target_id) : undefined;
                    const running = liveSvc?.runtime?.status === 'running';
                    const eff = m.effective_guardrail || currentEnv.effective_policy;

                    return (
                      <div
                        key={m.id}
                        className={`p-3.5 rounded-xl border transition space-y-1.5 ${
                          m.inherited
                            ? 'border-dashed border-sky-500/35 bg-sky-500/[0.03]'
                            : 'group border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-subtle)]'
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5 min-w-0">
                            {isLocalSvc ? (
                              <span
                                className={`w-2 h-2 rounded-full shrink-0 ${
                                  running ? 'bg-emerald-400 animate-pulse' : 'bg-[var(--text-muted)]/45'
                                }`}
                              />
                            ) : (
                              <AppTooltip content={m.is_default ? '当前默认服务器' : '设为默认服务器'}>
                                <button
                                  type="button"
                                  onClick={() => handleQuickToggleDefault(m)}
                                  className="p-0.5 rounded hover:bg-amber-500/10 cursor-pointer shrink-0 transition"
                                >
                                  <Star
                                    className={`w-3.5 h-3.5 ${
                                      m.is_default
                                        ? 'text-amber-400 fill-amber-400'
                                        : 'text-[var(--text-muted)]/40 hover:text-amber-400'
                                    }`}
                                  />
                                </button>
                              </AppTooltip>
                            )}
                            <span className="font-medium text-[13.5px] truncate">{m.target_alias || m.target_id}</span>
                            <span
                              className={`text-[10.5px] px-1.5 py-0.5 rounded shrink-0 ${
                                isLocalSvc
                                  ? 'bg-indigo-500/12 text-indigo-400'
                                  : 'bg-emerald-500/12 text-emerald-400 font-mono-num'
                              }`}
                            >
                              {isLocalSvc ? '本地进程' : 'SSH'}
                            </span>
                          </div>

                          <div className="flex items-center gap-1 shrink-0">
                            {isLocalSvc && liveSvc ? (
                              <>
                                {running ? (
                                  <HoldConfirmButton
                                    tone="rose"
                                    holdMs={900}
                                    icon={<Square className="w-2.5 h-2.5" />}
                                    label="停止"
                                    holdLabel="停服中..."
                                    title="按住 0.9 秒停止该本地服务（防误触）"
                                    className="px-2 py-0.5 rounded-lg text-[11.5px]"
                                    onConfirm={async () => {
                                      await api.stopService(liveSvc.id);
                                      toast(`已停止 ${liveSvc.name}`);
                                      await loadAll(activeWorkspace.id);
                                    }}
                                  />
                                ) : (
                                  <button
                                    type="button"
                                    onClick={async () => {
                                      try {
                                        await api.startService(liveSvc.id);
                                        toast(`已启动 ${liveSvc.name}`);
                                        await loadAll(activeWorkspace.id);
                                      } catch (err: any) {
                                        toast(err.message, 'err');
                                      }
                                    }}
                                    className="px-2 py-0.5 rounded-lg bg-emerald-500/15 text-emerald-400 hover:bg-emerald-500/25 text-[11.5px] inline-flex items-center gap-1 cursor-pointer"
                                  >
                                    <Play className="w-2.5 h-2.5" /> 启动
                                  </button>
                                )}
                                <button
                                  type="button"
                                  onClick={() => {
                                    setActiveSvcId(liveSvc.id);
                                    setView('services');
                                  }}
                                  className="px-2 py-0.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[11.5px] text-[var(--text-sub)] cursor-pointer"
                                >
                                  日志
                                </button>
                              </>
                            ) : (
                              <AppTooltip content="配置容器与日志路径">
                                <button
                                  type="button"
                                  onClick={() => openMountDialog('workload', m.target_type, m)}
                                  className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] cursor-pointer"
                                >
                                  <Pencil className="w-3.5 h-3.5" />
                                </button>
                              </AppTooltip>
                            )}

                            {!m.inherited && (
                              <ConfirmAction
                                onConfirm={async () => {
                                  await api.deleteEnvironmentMount(m.id);
                                  toast('已移除');
                                  await loadAll(activeWorkspace.id);
                                }}
                              />
                            )}
                          </div>
                        </div>

                        {m.target_endpoint && (
                          <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{m.target_endpoint}</div>
                        )}

                        <div className="flex items-center gap-1.5 flex-wrap text-[11px]">
                          {m.inherited && (
                            <span className="px-1.5 py-0.5 rounded bg-sky-500/12 text-sky-400">
                              继承自 {m.inherited_from_slug}
                            </span>
                          )}
                          {m.config?.containers && m.config.containers.length > 0 && (
                            <span className="px-1.5 py-0.5 rounded bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] font-code text-[var(--text-sub)]">
                              容器: {m.config.containers.join(', ')}
                            </span>
                          )}
                          {m.config?.log_paths && m.config.log_paths.length > 0 && (
                            <span className="px-1.5 py-0.5 rounded bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] font-code text-[var(--text-sub)]">
                              日志: {m.config.log_paths.join(', ')}
                            </span>
                          )}
                          {!isLocalSvc && (
                            <span className={`px-1.5 py-0.5 rounded ${eff.host_exec === 'deny' ? 'bg-rose-500/10 text-rose-400' : 'bg-emerald-500/10 text-emerald-400'}`}>
                              命令{envGateLabel(eff.host_exec)}
                            </span>
                          )}
                          {running && liveSvc?.runtime && (
                            <span className="text-emerald-400 font-mono-num">
                              PID {liveSvc.runtime.pid}
                              {liveSvc.runtime.toolchains?.length ? ` · ${liveSvc.runtime.toolchains.join(', ')}` : ''}
                            </span>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </GlassCard>

            {/* Column 3: Runtime Toolchains & Environment Variables */}
            <div className="space-y-4">
              {/* 3A: Runtime Toolchains */}
              <GlassCard className="p-5 space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <div className="text-[14px] font-semibold flex items-center gap-2">
                    <Cpu className="w-4 h-4 text-violet-400" />
                    <span>运行工具链</span>
                    <span className="text-[12px] font-mono-num text-[var(--text-muted)]">{toolchainMounts.length}</span>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      disabled={scanningTC}
                      onClick={handleScanToolchains}
                      className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer transition"
                    >
                      <RefreshCw className={`w-3 h-3 ${scanningTC ? 'animate-spin' : ''}`} /> 扫描本机
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        if (toolchains.length === 0) {
                          setTcForm({ alias: '', kind: 'conda', version: '', home_dir: '', bin_dir: '', note: '' });
                          setShowTCModal(true);
                        } else {
                          openMountDialog('toolchain', 'toolchain');
                        }
                      }}
                      className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer transition"
                    >
                      <Plus className="w-3 h-3" /> 选择
                    </button>
                  </div>
                </div>

                {toolchainMounts.length === 0 ? (
                  <div className="py-6 px-3 rounded-xl border border-dashed border-[var(--border-subtle)] text-center space-y-2">
                    <div className="text-[12.5px] text-[var(--text-muted)]">
                      {toolchains.length > 0
                        ? `本机已识别 ${toolchains.length} 个运行时（Conda / Python / JDK / Node / Go），可按环境绑定指定版本`
                        : '暂未绑定特定语言版本，启动本地服务时默认使用系统 PATH'}
                    </div>
                    <div className="flex items-center justify-center gap-3 text-[12.5px]">
                      {toolchains.length > 0 ? (
                        <button
                          type="button"
                          onClick={() => openMountDialog('toolchain', 'toolchain')}
                          className="text-[var(--accent-primary)] font-medium hover:underline cursor-pointer"
                        >
                          + 绑定运行时版本
                        </button>
                      ) : (
                        <button
                          type="button"
                          onClick={handleScanToolchains}
                          className="text-[var(--accent-primary)] font-medium hover:underline inline-flex items-center gap-1 cursor-pointer"
                        >
                          <Sparkles className="w-3.5 h-3.5" /> 自动扫描本机环境
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => {
                          setTcForm({ alias: '', kind: 'conda', version: '', home_dir: '', bin_dir: '', note: '' });
                          setShowTCModal(true);
                        }}
                        className="text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                      >
                        手动添加
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="space-y-2">
                    {toolchainMounts.map((m) => (
                      <div
                        key={m.id}
                        className={`p-3 rounded-xl border flex items-center justify-between gap-2 ${
                          m.inherited
                            ? 'border-dashed border-sky-500/35 bg-sky-500/[0.03]'
                            : 'group border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-subtle)]'
                        }`}
                      >
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="text-[10.5px] font-mono-num px-1.5 py-0.5 rounded bg-violet-500/12 text-violet-400">
                              {kindDisplayLabel(m.target_kind)}
                            </span>
                            <span className="text-[13px] font-medium truncate">{m.target_alias}</span>
                          </div>
                          <div className="text-[11.5px] font-code text-[var(--text-muted)] truncate mt-0.5">
                            {m.target_endpoint}
                          </div>
                        </div>
                        {!m.inherited && (
                          <ConfirmAction
                            onConfirm={async () => {
                              await api.deleteEnvironmentMount(m.id);
                              toast('已解绑运行时');
                              await loadAll(activeWorkspace.id);
                            }}
                          />
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </GlassCard>

              {/* 3B: Scoped .env Vault Summary */}
              <GlassCard className="p-5 space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <div className="text-[14px] font-semibold flex items-center gap-2">
                    <KeyRound className="w-4 h-4 text-amber-400" />
                    <span>环境变量</span>
                    <span className="px-1.5 py-0.5 rounded bg-amber-500/12 text-amber-400 font-code text-[11px]">
                      {boundEnvGroup}
                    </span>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => openMountDialog('env_group', 'env_vault', (currentEnv.mounts || []).find((x) => x.slot_kind === 'env_group'))}
                      className="text-[12px] text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                    >
                      切换分组
                    </button>
                    <button
                      type="button"
                      onClick={() => setView('vars')}
                      className="text-[12px] text-[var(--accent-primary)] font-medium hover:underline cursor-pointer"
                    >
                      管理变量 →
                    </button>
                  </div>
                </div>

                {envVarsPreview.length === 0 ? (
                  <div className="py-4 text-[12.5px] text-[var(--text-muted)] flex items-center justify-between">
                    <span>暂无环境变量</span>
                    <button
                      type="button"
                      onClick={() => setView('vars')}
                      className="text-[var(--accent-primary)] hover:underline cursor-pointer"
                    >
                      + 添加或导入 .env
                    </button>
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    <div className="text-[12px] text-[var(--text-muted)]">
                      已配置 {envVarsPreview.length} 项（其中 {envVarsPreview.filter((v) => v.is_secret).length} 项加密）
                    </div>
                    <div className="divide-y divide-[var(--border-subtle)]/60 rounded-xl border border-[var(--border-subtle)] overflow-hidden">
                      {envVarsPreview.slice(0, 5).map((ev) => (
                        <div key={ev.id} className="px-3 py-1.5 flex items-center justify-between text-[12px] font-mono-num">
                          <span className="text-[var(--text-main)] truncate">{ev.var_key}</span>
                          <span className="text-[var(--text-muted)] shrink-0 ml-2">
                            {ev.is_secret ? '••••••' : ev.value || '—'}
                          </span>
                        </div>
                      ))}
                    </div>
                  </div>
                )}
              </GlassCard>
            </div>
          </div>
        </div>
      )}

      {/* View 2: Local Service Runner & Live Terminal Log Stream */}
      {view === 'services' && (
        <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-4 overflow-hidden">
          <GlassCard className="lg:col-span-4 h-full min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
            <div className="flex items-center justify-between shrink-0">
              <div className="text-[14px] font-semibold flex items-center gap-2">
                <Box className="w-4 h-4 text-emerald-400" /> 本地服务
              </div>
              <SecondaryButton
                onClick={() => {
                  setSvcForm({
                    id: '',
                    name: '',
                    command: '',
                    work_dir: '',
                    env_name: currentEnv?.slug || 'local',
                    port: 0,
                    note: '',
                  });
                  setShowSvcModal(true);
                }}
                className="py-1 px-2.5 text-[12.5px]"
              >
                <Plus className="w-3.5 h-3.5" /> 新增服务
              </SecondaryButton>
            </div>

            {services.length === 0 ? (
              <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">暂无本地服务</div>
            ) : (
              <div className="space-y-2 flex-1 overflow-y-auto min-h-0 pr-0.5">
                {services.map((sv) => {
                  const active = activeService?.id === sv.id;
                  const running = sv.runtime?.status === 'running';
                  return (
                    <div
                      key={sv.id}
                      onClick={() => setActiveSvcId(sv.id)}
                      className={`p-3 rounded-xl border transition cursor-pointer ${
                        active
                          ? 'border-emerald-500/45 bg-emerald-500/10'
                          : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)]'
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-2 min-w-0">
                          <span
                            className={`w-2 h-2 rounded-full shrink-0 ${
                              running ? 'bg-emerald-400 animate-pulse' : 'bg-[var(--text-muted)]/50'
                            }`}
                          />
                          <span className="font-medium text-[13.5px] truncate">{sv.name}</span>
                          <span className="text-[11px] font-mono-num px-1.5 py-0.5 rounded bg-amber-500/12 text-amber-400">
                            {sv.env_name}
                          </span>
                        </div>
                        <div className="flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
                          {running ? (
                            <HoldConfirmButton
                              tone="rose"
                              holdMs={900}
                              icon={<Square className="w-3 h-3" />}
                              label="停止"
                              holdLabel="停服中..."
                              title="按住 0.9 秒停止该本地服务（防误触）"
                              className="px-2 py-1 rounded-lg text-[12px]"
                              onConfirm={async () => {
                                await api.stopService(sv.id);
                                toast(`已停止 ${sv.name}`);
                                await loadAll(activeWorkspace.id);
                              }}
                            />
                          ) : (
                            <button
                              type="button"
                              onClick={async () => {
                                try {
                                  await api.startService(sv.id);
                                  toast(`已启动 ${sv.name}`);
                                  setActiveSvcId(sv.id);
                                  await loadAll(activeWorkspace.id);
                                } catch (err: any) {
                                  toast(err.message, 'err');
                                }
                              }}
                              className="px-2 py-1 rounded-lg bg-emerald-500/15 text-emerald-400 hover:bg-emerald-500/25 text-[12px] flex items-center gap-1 cursor-pointer"
                            >
                              <Play className="w-3 h-3" /> 启动
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => {
                              setSvcForm({
                                id: sv.id,
                                name: sv.name,
                                command: sv.command,
                                work_dir: sv.work_dir || '',
                                env_name: sv.env_name || currentEnv?.slug || 'local',
                                port: sv.port || 0,
                                note: sv.note || '',
                              });
                              setShowSvcModal(true);
                            }}
                            className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                          >
                            <Pencil className="w-3.5 h-3.5" />
                          </button>
                          <ConfirmAction
                            onConfirm={async () => {
                              await api.deleteService(sv.id);
                              toast('已删除服务');
                              await loadAll(activeWorkspace.id);
                            }}
                          />
                        </div>
                      </div>
                      <div className="text-[12px] font-mono-num text-[var(--text-muted)] mt-1 truncate">{sv.command}</div>
                      {running && sv.runtime && (
                        <div className="text-[11.5px] font-mono-num text-emerald-400 mt-1">
                          PID {sv.runtime.pid} · 注入 {sv.runtime.env_injected} 项变量
                          {sv.runtime.toolchains?.length ? ` · ${sv.runtime.toolchains.join(', ')}` : ''}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </GlassCard>

          <GlassCard className="lg:col-span-8 h-full min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
            <div className="flex items-center justify-between gap-2 flex-wrap shrink-0">
              <div className="flex items-center gap-2 text-[13.5px] font-semibold">
                <Terminal className="w-4 h-4 text-emerald-400" />
                <span>{activeService ? `${activeService.name} 实时输出` : '实时输出'}</span>
              </div>
              {activeService && (
                <div className="flex items-center gap-2">
                  <SecondaryButton
                    onClick={() => logEndRef.current?.scrollIntoView({ behavior: 'smooth' })}
                    className="py-1 px-2.5 text-[12px]"
                  >
                    滚到底部
                  </SecondaryButton>
                  <SecondaryButton
                    onClick={async () => {
                      const r = await api.serviceLogs(activeService.id, 240);
                      setSvcLogs(r.lines ?? []);
                    }}
                    className="py-1 px-2.5 text-[12px]"
                  >
                    <RefreshCw className="w-3.5 h-3.5" /> 刷新
                  </SecondaryButton>
                </div>
              )}
            </div>

            <div className="flex-1 min-h-0 rounded-xl bg-[#0c0e14] border border-[var(--border-subtle)] p-3.5 overflow-y-auto font-mono-num text-[12.5px] leading-relaxed text-zinc-200">
              {svcLogs.length === 0 ? (
                <div className="h-full flex items-center justify-center text-zinc-500">
                  {activeService ? '暂无日志输出' : '请选择或新增本地服务'}
                </div>
              ) : (
                svcLogs.map((ln, idx) => (
                  <div key={idx} className="flex gap-2.5">
                    <span className="text-zinc-500 shrink-0 select-none">{ln.ts}</span>
                    <span
                      className={
                        ln.stream === 'stderr'
                          ? 'text-rose-400 break-all'
                          : ln.stream === 'system'
                            ? 'text-sky-400 break-all'
                            : 'text-zinc-200 break-all'
                      }
                    >
                      {ln.text}
                    </span>
                  </div>
                ))
              )}
              <div ref={logEndRef} />
            </div>
          </GlassCard>
        </div>
      )}

      {/* View 3: Environment Variables Vault (Directly bound to selected environment) */}
      {view === 'vars' && (
        <EnvPage
          workspaceId={activeWorkspace.id}
          workspaceName={activeWorkspace.name}
          fixedEnvName={boundEnvGroup}
          onChanged={loadEnvPreview}
        />
      )}

      {/* Modal: Create / Edit Environment */}
      <CenterModal
        open={envModalMode !== null}
        title={envModalMode === 'edit' ? '编辑环境信息' : '新建环境'}
        onClose={() => setEnvModalMode(null)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setEnvModalMode(null)}>取消</SecondaryButton>
            <PrimaryButton
              onClick={async () => {
                try {
                  if (envModalMode === 'edit' && envForm.id) {
                    await api.updateEnvironment(envForm.id, {
                      slug: envForm.slug,
                      name: envForm.name,
                      base_env_id: envForm.base_env_id,
                      policy_profile_id: envForm.policy_profile_id,
                      note: envForm.note,
                    });
                    toast('已更新环境信息');
                  } else {
                    const created = await api.createEnvironment(activeWorkspace.id, {
                      slug: envForm.slug,
                      name: envForm.name,
                      base_env_id: envForm.base_env_id,
                      policy_profile_id: envForm.policy_profile_id,
                      is_active: envForm.activate,
                      note: envForm.note,
                    });
                    setSelectedEnvId(created.id);
                    toast(`已创建环境「${created.name}」`);
                  }
                  setEnvModalMode(null);
                  await loadAll(activeWorkspace.id);
                } catch (e: any) {
                  toast(e.message, 'err');
                }
              }}
            >
              保存
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5 text-[13px]">
          <div className="grid grid-cols-2 gap-3">
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">环境名称</span>
              <input
                value={envForm.name}
                onChange={(e) => setEnvForm({ ...envForm, name: e.target.value })}
                placeholder="例如：预发联调 / 线上排查"
                className="field-input text-[13px]"
              />
            </label>
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">英文标识 (Slug)</span>
              <input
                value={envForm.slug}
                onChange={(e) => setEnvForm({ ...envForm, slug: e.target.value })}
                placeholder="例如：staging / prod-ro"
                className="field-input font-code text-[13px]"
              />
            </label>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <span className="text-[12px] text-[var(--text-sub)]">安全模式</span>
              <AetherSelect
                value={envForm.policy_profile_id}
                onChange={(v) => setEnvForm({ ...envForm, policy_profile_id: v })}
                options={policyProfiles.map((p) => ({ value: p.id, label: p.name, description: p.description }))}
              />
            </div>

            {environments.filter((e) => e.id !== envForm.id).length > 0 && (
              <div className="space-y-1">
                <span className="text-[12px] text-[var(--text-sub)]">基准继承环境（可选）</span>
                <AetherSelect
                  value={envForm.base_env_id || '__none__'}
                  onChange={(v) => setEnvForm({ ...envForm, base_env_id: v === '__none__' ? '' : v })}
                  options={[
                    { value: '__none__', label: '不继承（独立配置）' },
                    ...environments
                      .filter((e) => e.id !== envForm.id)
                      .map((e) => ({ value: e.id, label: `继承自 ${e.name} (${e.slug})` })),
                  ]}
                />
              </div>
            )}
          </div>

          {envModalMode === 'create' && (
            <div className="flex items-center justify-between pt-1">
              <span className="text-[12.5px] text-[var(--text-sub)]">创建后设为当前默认环境</span>
              <AetherSwitch checked={envForm.activate} onChange={(v) => setEnvForm({ ...envForm, activate: v })} />
            </div>
          )}
        </div>
      </CenterModal>

      {/* Modal: 1-Click Clone Environment */}
      <CenterModal
        open={showCloneModal}
        title={`克隆环境 · 源自「${currentEnv?.name || ''}」`}
        onClose={() => setShowCloneModal(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setShowCloneModal(false)}>取消</SecondaryButton>
            <PrimaryButton
              onClick={async () => {
                if (!currentEnv) return;
                try {
                  const cloned = await api.cloneEnvironment(currentEnv.id, cloneForm);
                  setShowCloneModal(false);
                  setSelectedEnvId(cloned.id);
                  toast(`已克隆「${cloned.name}」`);
                  await loadAll(activeWorkspace.id);
                } catch (e: any) {
                  toast(e.message, 'err');
                }
              }}
            >
              确认克隆
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5 text-[13px]">
          <SegmentedTabs
            value={cloneForm.mode}
            onChange={(v) => setCloneForm({ ...cloneForm, mode: v as 'inherit' | 'snapshot' })}
            items={[
              { id: 'inherit', label: '继承复用（随源环境同步，可按需替换差异项）' },
              { id: 'snapshot', label: '独立副本（完整复制所有资源项）' },
            ]}
          />
          <div className="grid grid-cols-2 gap-3">
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">新环境名称</span>
              <input
                value={cloneForm.name}
                onChange={(e) => setCloneForm({ ...cloneForm, name: e.target.value })}
                className="field-input"
              />
            </label>
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">英文标识 (Slug)</span>
              <input
                value={cloneForm.slug}
                onChange={(e) => setCloneForm({ ...cloneForm, slug: e.target.value })}
                className="field-input font-code"
              />
            </label>
          </div>
          <div className="space-y-1">
            <span className="text-[12px] text-[var(--text-sub)]">新环境安全模式</span>
            <AetherSelect
              value={cloneForm.policy_profile_id}
              onChange={(v) => setCloneForm({ ...cloneForm, policy_profile_id: v })}
              options={policyProfiles.map((p) => ({ value: p.id, label: p.name, description: p.description }))}
            />
          </div>
          <div className="flex items-center justify-between pt-1">
            <span className="text-[12.5px] text-[var(--text-sub)]">同步复制加密环境变量</span>
            <AetherSwitch checked={cloneForm.copy_env_vars} onChange={(v) => setCloneForm({ ...cloneForm, copy_env_vars: v })} />
          </div>
          <div className="flex items-center justify-between">
            <span className="text-[12.5px] text-[var(--text-sub)]">克隆后立即切换至新环境</span>
            <AetherSwitch checked={cloneForm.activate} onChange={(v) => setCloneForm({ ...cloneForm, activate: v })} />
          </div>
        </div>
      </CenterModal>

      {/* Modal: Add / Edit Resource Mount (with Rich Visual ResourcePickers!) */}
      <CenterModal
        open={showMountModal}
        title={editingMountId ? '编辑环境资源' : '添加资源至当前环境'}
        onClose={() => setShowMountModal(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setShowMountModal(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleSaveMount}>保存</PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5 text-[13px]">
          {mountForm.slot_kind === 'datastore' && (
            <SegmentedTabs
              value={mountForm.target_type as 'database' | 'redis' | 'search'}
              onChange={(tt) => {
                const opts = targetOptionsForType(tt);
                setMountForm({ ...mountForm, target_type: tt, target_id: opts[0]?.value || '', config: {} });
              }}
              items={[
                { id: 'database', label: '数据库' },
                { id: 'redis', label: 'Redis 缓存' },
                { id: 'search', label: 'ES / Solr 检索' },
              ]}
            />
          )}

          {mountForm.slot_kind === 'workload' && (
            <SegmentedTabs
              value={mountForm.target_type as 'ssh' | 'local_service'}
              onChange={(tt) => {
                const opts = targetOptionsForType(tt);
                setMountForm({ ...mountForm, target_type: tt, target_id: opts[0]?.value || '', config: {} });
              }}
              items={[
                { id: 'ssh', label: '远程 SSH 服务器' },
                { id: 'local_service', label: '本地托管服务' },
              ]}
            />
          )}

          {mountForm.target_type === 'env_vault' ? (
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">环境变量分组名称</span>
              <input
                value={mountForm.target_id}
                onChange={(e) => setMountForm({ ...mountForm, target_id: e.target.value })}
                placeholder="例如：dev / staging"
                className="field-input font-code"
              />
            </label>
          ) : (
            <div className="space-y-1">
              <span className="text-[12px] text-[var(--text-sub)]">选择目标资源</span>
              <AetherSelect
                value={mountForm.target_id}
                onChange={(v) => setMountForm({ ...mountForm, target_id: v })}
                options={targetOptionsForType(mountForm.target_type)}
              />
            </div>
          )}

          {/* Visual Pickers for Database / Redis / Search / SSH */}
          {mountForm.target_type === 'database' && mountForm.target_id && (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
              <div className="space-y-1">
                <span className="text-[12px] text-[var(--text-sub)]">指定库名（可选，留空用默认库）</span>
                <DatabaseTargetPicker
                  dbId={mountForm.target_id}
                  dbKind={selectedDBForPicker?.kind}
                  mode="catalog"
                  value={mountForm.config.database_override || ''}
                  onChange={(v) =>
                    setMountForm({ ...mountForm, config: { ...mountForm.config, database_override: v } })
                  }
                  placeholder="点击选择或输入库名"
                />
              </div>
              <div className="space-y-1">
                <span className="text-[12px] text-[var(--text-sub)]">默认 Schema（可选）</span>
                <DatabaseTargetPicker
                  dbId={mountForm.target_id}
                  dbKind={selectedDBForPicker?.kind}
                  mode="schema"
                  value={mountForm.config.schema_override || ''}
                  onChange={(v) =>
                    setMountForm({ ...mountForm, config: { ...mountForm.config, schema_override: v } })
                  }
                  placeholder="例如：public / njt"
                />
              </div>
            </div>
          )}

          {mountForm.target_type === 'redis' && mountForm.target_id && (
            <div className="space-y-1">
              <span className="text-[12px] text-[var(--text-sub)]">Key 前缀过滤（可选）</span>
              <RedisPrefixPicker
                dbId={mountForm.target_id}
                value={mountForm.config.key_prefix || ''}
                onChange={(v) => setMountForm({ ...mountForm, config: { ...mountForm.config, key_prefix: v } })}
              />
            </div>
          )}

          {mountForm.target_type === 'search' && mountForm.target_id && (
            <div className="space-y-1">
              <span className="text-[12px] text-[var(--text-sub)]">默认索引 / Core（可选）</span>
              <SearchIndexPicker
                engineId={mountForm.target_id}
                value={mountForm.config.index_override || ''}
                onChange={(v) => setMountForm({ ...mountForm, config: { ...mountForm.config, index_override: v } })}
              />
            </div>
          )}

          {mountForm.target_type === 'ssh' && mountForm.target_id && (
            <div className="space-y-3">
              <div className="space-y-1">
                <span className="text-[12px] text-[var(--text-sub)]">关联 Docker 容器（可选）</span>
                <RemoteContainerPicker
                  serverId={mountForm.target_id}
                  value={(mountForm.config.containers || []).join(', ')}
                  onChange={(v) =>
                    setMountForm({
                      ...mountForm,
                      config: {
                        ...mountForm.config,
                        containers: v
                          .split(',')
                          .map((x) => x.trim())
                          .filter(Boolean),
                      },
                    })
                  }
                />
              </div>
              <div className="space-y-1">
                <span className="text-[12px] text-[var(--text-sub)]">远程日志目录（可选）</span>
                <RemoteDirPicker
                  serverId={mountForm.target_id}
                  allowedRoots={selectedServerForPicker?.allowed_roots}
                  value={(mountForm.config.log_paths || []).join(', ')}
                  onChange={(v) =>
                    setMountForm({
                      ...mountForm,
                      config: {
                        ...mountForm.config,
                        log_paths: v
                          .split(',')
                          .map((x) => x.trim())
                          .filter(Boolean),
                      },
                    })
                  }
                />
              </div>
            </div>
          )}

          {(mountForm.slot_kind === 'datastore' || mountForm.target_type === 'ssh') && (
            <div className="flex items-center justify-between pt-1">
              <span className="text-[12.5px] text-[var(--text-sub)]">设为当前环境同类资源的默认目标</span>
              <AetherSwitch checked={mountForm.is_default} onChange={(v) => setMountForm({ ...mountForm, is_default: v })} />
            </div>
          )}
        </div>
      </CenterModal>

      {/* Modal: Local Service Create / Edit */}
      <CenterModal
        open={showSvcModal}
        title={svcForm.id ? '编辑本地服务' : '新增本地服务'}
        onClose={() => setShowSvcModal(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setShowSvcModal(false)}>取消</SecondaryButton>
            <PrimaryButton
              onClick={async () => {
                if (!svcForm.name.trim() || !svcForm.command.trim()) {
                  toast('请填写服务名称和启动命令', 'err');
                  return;
                }
                try {
                  const saved = await api.upsertService(activeWorkspace.id, svcForm);
                  if (currentEnv && !svcForm.id) {
                    await api.upsertEnvironmentMount(currentEnv.id, {
                      slot_kind: 'workload',
                      slot_key: `svc-${saved.id}`,
                      target_type: 'local_service',
                      target_id: saved.id,
                      is_default: false,
                      config: { work_dir: saved.work_dir, port_override: saved.port },
                      enabled: true,
                    });
                  }
                  setShowSvcModal(false);
                  setActiveSvcId(saved.id);
                  toast('已保存本地服务');
                  await loadAll(activeWorkspace.id);
                } catch (e: any) {
                  toast(e.message, 'err');
                }
              }}
            >
              保存服务
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3 text-[13px]">
          <div className="grid grid-cols-2 gap-3">
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">服务名称</span>
              <input
                value={svcForm.name}
                onChange={(e) => setSvcForm({ ...svcForm, name: e.target.value })}
                placeholder="例如：api-server / web"
                className="field-input"
              />
            </label>
            <div className="space-y-1">
              <span className="text-[12px] text-[var(--text-sub)]">关联运行环境</span>
              <AetherSelect
                value={svcForm.env_name}
                onChange={(v) => setSvcForm({ ...svcForm, env_name: v })}
                options={environments.map((e) => ({ value: e.slug, label: `${e.name} (${e.slug})` }))}
              />
            </div>
          </div>
          <label className="space-y-1 block">
            <span className="text-[12px] text-[var(--text-sub)]">启动命令</span>
            <input
              value={svcForm.command}
              onChange={(e) => setSvcForm({ ...svcForm, command: e.target.value })}
              placeholder="例如：poetry run python main.py dev 或 pnpm dev"
              className="field-input font-code"
            />
          </label>
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <span className="text-[12px] text-[var(--text-sub)]">子目录（可选，默认项目根目录）</span>
              <LocalSubdirPicker
                rootPath={activeWorkspace.path}
                value={svcForm.work_dir}
                onChange={(v) => setSvcForm({ ...svcForm, work_dir: v })}
              />
            </div>
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">监听端口（可选）</span>
              <input
                type="number"
                value={svcForm.port || ''}
                onChange={(e) => setSvcForm({ ...svcForm, port: Number(e.target.value) || 0 })}
                placeholder="例如：8080"
                className="field-input font-mono-num"
              />
            </label>
          </div>
        </div>
      </CenterModal>

      {/* Modal: Per-Resource Local Safety Lock */}
      <CenterModal
        open={Boolean(lockMount)}
        title={`单独限权 · ${lockMount?.target_alias || ''}`}
        subtitle="仅对当前资源进一步收紧权限（例如在本地开发环境中单独将某个线上从库锁为只读）"
        onClose={() => setLockMount(null)}
        footer={
          <div className="flex items-center justify-between w-full">
            <SecondaryButton onClick={() => setMountLockSpec({})}>恢复跟随环境</SecondaryButton>
            <div className="flex items-center gap-2">
              <SecondaryButton onClick={() => setLockMount(null)}>取消</SecondaryButton>
              <PrimaryButton
                onClick={async () => {
                  if (!currentEnv || !lockMount) return;
                  try {
                    if (lockMount.inherited) {
                      await api.upsertEnvironmentMount(currentEnv.id, {
                        slot_kind: lockMount.slot_kind,
                        slot_key: lockMount.slot_key,
                        target_type: lockMount.target_type,
                        target_id: lockMount.target_id,
                        is_default: lockMount.is_default,
                        config: lockMount.config,
                        policy_override: mountLockSpec,
                        enabled: true,
                        note: lockMount.note,
                      });
                    } else {
                      await api.updateEnvironmentMount(lockMount.id, {
                        ...lockMount,
                        policy_override: mountLockSpec,
                      });
                    }
                    setLockMount(null);
                    toast('已更新资源限权规则');
                    await loadAll(activeWorkspace.id);
                  } catch (e: any) {
                    toast(e.message, 'err');
                  }
                }}
              >
                保存
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div className="space-y-3.5 text-[13px]">
          <div className="space-y-1">
            <span className="text-[12px] text-[var(--text-sub)]">写入权限</span>
            <AetherSelect
              value={mountLockSpec.data_mutate || '__inherit__'}
              onChange={(v) =>
                setMountLockSpec({ ...mountLockSpec, data_mutate: v === '__inherit__' ? '' : (v as ActionGate) })
              }
              options={[
                { value: '__inherit__', label: '跟随当前环境模式' },
                { value: 'ask', label: '写入前需确认' },
                { value: 'deny', label: '强制只读（禁止任何写入）' },
              ]}
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">查询超时上限 (毫秒)</span>
              <input
                type="number"
                value={mountLockSpec.query_timeout_ms || ''}
                onChange={(e) =>
                  setMountLockSpec({ ...mountLockSpec, query_timeout_ms: Number(e.target.value) || undefined })
                }
                placeholder="默认跟随环境"
                className="field-input font-mono-num"
              />
            </label>
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">单次返回行数上限</span>
              <input
                type="number"
                value={mountLockSpec.max_rows || ''}
                onChange={(e) => setMountLockSpec({ ...mountLockSpec, max_rows: Number(e.target.value) || undefined })}
                placeholder="默认跟随环境"
                className="field-input font-mono-num"
              />
            </label>
          </div>
        </div>
      </CenterModal>

      {/* Modal: Fine-Grained Permission Rules */}
      <CenterModal
        open={showPolicyModal}
        size="lg"
        title={`环境权限细项 · ${currentEnv?.name || ''}`}
        onClose={() => setShowPolicyModal(false)}
        footer={
          <div className="flex items-center justify-between gap-3 w-full flex-wrap">
            <div className="flex items-center gap-2">
              <input
                value={newTemplateName}
                onChange={(e) => setNewTemplateName(e.target.value)}
                placeholder="输入名称可另存为策略模板..."
                className="field-input py-1.5 px-2.5 text-[12px] w-[200px]"
              />
              <SecondaryButton
                onClick={async () => {
                  if (!currentEnv) return;
                  if (!newTemplateName.trim()) {
                    toast('请输入模板名称', 'err');
                    return;
                  }
                  try {
                    const created = await api.createPolicyProfile({
                      name: newTemplateName.trim(),
                      description: '自定义安全策略模板',
                      spec: studioSpec,
                      ui_meta: {
                        color: newTemplateColor,
                        icon: 'layers',
                        banner: newTemplateBanner,
                        badge: newTemplateName.trim().slice(0, 6),
                      },
                    });
                    await api.updateEnvironment(currentEnv.id, {
                      slug: currentEnv.slug,
                      name: currentEnv.name,
                      base_env_id: currentEnv.base_env_id,
                      policy_profile_id: created.id,
                      policy_override: {},
                      note: currentEnv.note,
                    });
                    setNewTemplateName('');
                    setShowPolicyModal(false);
                    toast(`已保存模板「${created.name}」`);
                    await loadAll(activeWorkspace.id);
                  } catch (e: any) {
                    toast(e.message, 'err');
                  }
                }}
                className="py-1.5 text-[12px]"
              >
                另存为模板
              </SecondaryButton>
            </div>
            <div className="flex items-center gap-2">
              <SecondaryButton onClick={() => setShowPolicyModal(false)}>取消</SecondaryButton>
              <PrimaryButton
                onClick={async () => {
                  if (!currentEnv) return;
                  try {
                    await api.updateEnvironment(currentEnv.id, {
                      slug: currentEnv.slug,
                      name: currentEnv.name,
                      base_env_id: currentEnv.base_env_id,
                      policy_profile_id: currentEnv.policy_profile_id,
                      policy_override: studioSpec,
                      note: currentEnv.note,
                    });
                    setShowPolicyModal(false);
                    toast('已更新当前环境权限');
                    await loadAll(activeWorkspace.id);
                  } catch (e: any) {
                    toast(e.message, 'err');
                  }
                }}
              >
                保存权限
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div className="space-y-4 text-[13px]">
          <div className="space-y-2">
            {PERMISSION_ROWS.map((row) => (
              <div
                key={row.key}
                className="p-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 flex items-center justify-between gap-3 flex-wrap"
              >
                <div>
                  <div className="font-medium text-[13px]">{row.label}</div>
                  <div className="text-[11.5px] text-[var(--text-muted)]">{row.desc}</div>
                </div>
                <SegmentedTabs
                  value={(studioSpec[row.key] as string) || 'allow'}
                  onChange={(v) => setStudioSpec({ ...studioSpec, [row.key]: v as ActionGate })}
                  items={[
                    { id: 'allow', label: '允许' },
                    { id: 'ask', label: '需确认' },
                    { id: 'deny', label: '禁止' },
                  ]}
                />
              </div>
            ))}
          </div>

          <div className="grid grid-cols-3 gap-3">
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">查询超时上限 (毫秒)</span>
              <input
                type="number"
                value={studioSpec.query_timeout_ms || 5000}
                onChange={(e) => setStudioSpec({ ...studioSpec, query_timeout_ms: Number(e.target.value) || 5000 })}
                className="field-input font-mono-num"
              />
            </label>
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">单次最大返回行数</span>
              <input
                type="number"
                value={studioSpec.max_rows || 200}
                onChange={(e) => setStudioSpec({ ...studioSpec, max_rows: Number(e.target.value) || 200 })}
                className="field-input font-mono-num"
              />
            </label>
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">单次日志拉取行数</span>
              <input
                type="number"
                value={studioSpec.log_max_lines || 300}
                onChange={(e) => setStudioSpec({ ...studioSpec, log_max_lines: Number(e.target.value) || 300 })}
                className="field-input font-mono-num"
              />
            </label>
          </div>

          <div className="flex items-center justify-between pt-1">
            <span className="text-[12.5px] text-[var(--text-sub)]">强制数据库只读事务保护</span>
            <AetherSwitch
              checked={Boolean(studioSpec.force_ro_tx)}
              onChange={(v) => setStudioSpec({ ...studioSpec, force_ro_tx: v })}
            />
          </div>
          <div className="flex items-center justify-between">
            <span className="text-[12.5px] text-[var(--text-sub)]">另存为模板时的标识色与顶部保护提示</span>
            <div className="flex items-center gap-2">
              <AetherSelect
                size="sm"
                value={newTemplateColor}
                onChange={setNewTemplateColor}
                options={[
                  { value: 'emerald', label: '绿色' },
                  { value: 'sky', label: '蓝色' },
                  { value: 'amber', label: '琥珀橙' },
                  { value: 'rose', label: '红色' },
                  { value: 'violet', label: '紫色' },
                ]}
              />
              <AetherSwitch checked={newTemplateBanner} onChange={setNewTemplateBanner} />
            </div>
          </div>
        </div>
      </CenterModal>

      {/* Modal: Manual Toolchain Registration */}
      <CenterModal
        open={showTCModal}
        title="添加本地运行时路径"
        onClose={() => setShowTCModal(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setShowTCModal(false)}>取消</SecondaryButton>
            <PrimaryButton
              onClick={async () => {
                try {
                  const created = await api.createToolchain(tcForm);
                  if (currentEnv) {
                    await api.upsertEnvironmentMount(currentEnv.id, {
                      slot_kind: 'toolchain',
                      slot_key: `tc-${created.kind}-${created.id.slice(-4)}`,
                      target_type: 'toolchain',
                      target_id: created.id,
                      is_default: true,
                      enabled: true,
                    });
                  }
                  setShowTCModal(false);
                  toast('已添加并绑定运行时');
                  await loadAll(activeWorkspace.id);
                } catch (e: any) {
                  toast(e.message, 'err');
                }
              }}
            >
              添加
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3 text-[13px]">
          <div className="grid grid-cols-2 gap-3">
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">名称</span>
              <input
                value={tcForm.alias}
                onChange={(e) => setTcForm({ ...tcForm, alias: e.target.value })}
                placeholder="例如：conda:maxkb-py311"
                className="field-input font-code"
              />
            </label>
            <div className="space-y-1">
              <span className="text-[12px] text-[var(--text-sub)]">类型</span>
              <AetherSelect
                value={tcForm.kind}
                onChange={(v) => setTcForm({ ...tcForm, kind: v })}
                options={[
                  { value: 'conda', label: 'Conda 环境' },
                  { value: 'venv', label: 'Python Virtualenv' },
                  { value: 'jdk', label: 'Java JDK' },
                  { value: 'node', label: 'Node.js' },
                  { value: 'go', label: 'Go SDK' },
                  { value: 'custom', label: '其他自定义路径' },
                ]}
              />
            </div>
          </div>
          <label className="space-y-1 block">
            <span className="text-[12px] text-[var(--text-sub)]">可执行目录 (bin_dir)</span>
            <input
              value={tcForm.bin_dir}
              onChange={(e) => setTcForm({ ...tcForm, bin_dir: e.target.value })}
              placeholder="例如：/home/user/miniconda3/envs/maxkb/bin"
              className="field-input font-code"
            />
          </label>
          <div className="grid grid-cols-2 gap-3">
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">主目录 (home_dir，可选)</span>
              <input
                value={tcForm.home_dir}
                onChange={(e) => setTcForm({ ...tcForm, home_dir: e.target.value })}
                placeholder="例如：/home/user/miniconda3/envs/maxkb"
                className="field-input font-code"
              />
            </label>
            <label className="space-y-1 block">
              <span className="text-[12px] text-[var(--text-sub)]">版本号（可选）</span>
              <input
                value={tcForm.version}
                onChange={(e) => setTcForm({ ...tcForm, version: e.target.value })}
                placeholder="例如：3.11.8"
                className="field-input font-code"
              />
            </label>
          </div>
        </div>
      </CenterModal>

      {/* Drawer: Side-by-Side Environment Compare */}
      <SlideDrawer open={showCompare} title="环境差异对比" onClose={() => setShowCompare(false)}>
        <div className="space-y-4 text-[13px]">
          <div className="grid grid-cols-2 gap-2.5">
            <div className="space-y-1">
              <span className="text-[11.5px] text-[var(--text-muted)]">基准环境</span>
              <AetherSelect
                value={cmpSlugA}
                onChange={setCmpSlugA}
                options={environments.map((e) => ({ value: e.slug, label: `${e.name} (${e.slug})` }))}
              />
            </div>
            <div className="space-y-1">
              <span className="text-[11.5px] text-[var(--text-muted)]">对比环境</span>
              <AetherSelect
                value={cmpSlugB}
                onChange={setCmpSlugB}
                options={environments.map((e) => ({ value: e.slug, label: `${e.name} (${e.slug})` }))}
              />
            </div>
          </div>

          {cmpSlugA === cmpSlugB ? (
            <div className="p-6 text-center text-[var(--text-muted)]">请选择两个不同的环境</div>
          ) : loadingCmp ? (
            <div className="p-6 text-center text-[var(--text-muted)]">正在比对...</div>
          ) : cmpData ? (
            <div className="space-y-4">
              <div className="space-y-2">
                <div className="text-[12.5px] font-semibold">权限差异 ({cmpData.policy_diffs?.length || 0})</div>
                {!cmpData.policy_diffs || cmpData.policy_diffs.length === 0 ? (
                  <div className="p-3 rounded-xl border border-[var(--border-subtle)] text-[12px] text-[var(--text-muted)]">
                    权限策略一致
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    {cmpData.policy_diffs.map((d) => (
                      <div
                        key={d.field}
                        className="px-3 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40 flex items-center justify-between text-[12px] font-code"
                      >
                        <span className="text-[var(--text-sub)]">{d.field}</span>
                        <span>
                          <span className="text-sky-400">{d.value_a || '—'}</span>
                          <span className="mx-1.5 text-[var(--text-muted)]">→</span>
                          <span className="text-amber-400">{d.value_b || '—'}</span>
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              <div className="space-y-2">
                <div className="text-[12.5px] font-semibold">关联资源差异 ({cmpData.mount_diffs?.length || 0})</div>
                <div className="space-y-1.5">
                  {(cmpData.mount_diffs || []).map((md) => (
                    <div
                      key={`${md.slot_kind}:${md.slot_key}`}
                      className="p-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40 space-y-1"
                    >
                      <div className="flex items-center justify-between text-[12px]">
                        <span className="font-medium">
                          {md.mount_a?.target_alias || md.mount_b?.target_alias || md.slot_key}
                        </span>
                        <span
                          className={`px-1.5 py-0.5 rounded text-[10.5px] ${
                            md.status === 'identical'
                              ? 'bg-emerald-500/12 text-emerald-400'
                              : md.status === 'changed'
                                ? 'bg-amber-500/12 text-amber-400'
                                : 'bg-sky-500/12 text-sky-400'
                          }`}
                        >
                          {md.status === 'identical'
                            ? '一致'
                            : md.status === 'changed'
                              ? '已变更'
                              : md.status === 'only_in_a'
                                ? `仅在 ${cmpData.env_a.name}`
                                : `仅在 ${cmpData.env_b.name}`}
                        </span>
                      </div>
                      <div className="text-[11.5px] text-[var(--text-muted)] font-code">
                        {md.mount_a?.target_alias || '未关联'} → {md.mount_b?.target_alias || '未关联'}
                      </div>
                    </div>
                  ))}
                </div>
              </div>

              <div className="space-y-2">
                <div className="text-[12.5px] font-semibold">环境变量键名比对 ({cmpData.env_key_diffs?.length || 0})</div>
                {!cmpData.env_key_diffs || cmpData.env_key_diffs.length === 0 ? (
                  <div className="p-3 rounded-xl border border-[var(--border-subtle)] text-[12px] text-[var(--text-muted)]">
                    均未配置变量
                  </div>
                ) : (
                  <div className="space-y-1">
                    {cmpData.env_key_diffs.map((ek) => (
                      <div
                        key={ek.key}
                        className="px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] flex items-center justify-between text-[12px]"
                      >
                        <span className="font-code">{ek.key}</span>
                        <span className={`text-[11px] ${ek.status === 'both_set' ? 'text-emerald-400' : 'text-rose-400 font-medium'}`}>
                          {ek.status === 'both_set'
                            ? '均已配置'
                            : ek.status === 'only_in_a'
                              ? `${cmpData.env_b.name} 缺失`
                              : ek.status === 'only_in_b'
                                ? `${cmpData.env_a.name} 缺失`
                                : '存在空值'}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          ) : null}
        </div>
      </SlideDrawer>
    </div>
  );
}
