import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  ArrowLeftRight,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  GitFork,
  KeyRound,
  Layers,
  Loader2,
  Lock,
  Package,
  Pencil,
  Play,
  Plus,
  Radar,
  Search,
  ShieldAlert,
  Sparkles,
  Square,
  Terminal,
} from 'lucide-react';
import {
  api,
  type DatabaseConfig,
  type EnvReferenceToken,
  type EnvironmentComparison,
  type EnvironmentHealthReport,
  type EnvironmentMount,
  type EnvironmentVerifyResult,
  type MountHealthItem,
  type ProjectService,
  type ResolvedEnvironment,
  type SearchEngine,
  type ServiceErrorReport,
  type ServiceLogLine,
  type SSHHost,
  type ToolchainRecord,
  type Workspace,
} from '../lib/api';
import { AppTooltip, ConfirmAction, PrimaryButton, useToast } from '../components/Primitives';
import { MorphCopyIcon, SlidingPill, SpotlightSurface } from '../components/MotionCraft';
import { type AssetSwitcherItem } from '../components/AssetSwitcherBar';
import {
  ContextPickerPill,
  TopbarButton,
  TopbarSlot,
  UnderlineTabs,
} from '../components/WorkbenchChrome';
import {
  EnvironmentDialogs,
  effectiveMountAccessMode,
  type BranchFormState,
  type EnvFormState,
  type MountFormState,
  type SvcFormState,
} from '../components/EnvironmentModals';
import { EnvironmentResourcesGrid } from '../components/EnvironmentResourcesGrid';
import { BundleTransferModal, PortRadarModal } from '../components/StackOpsModals';
import { EnvPage } from './EnvPage';
import { useI18n } from '../lib/i18n';

export type EnvSubView = 'resources' | 'services' | 'vars';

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
  const { tx } = useI18n();
  const [view, setView] = useState<EnvSubView>(initialView);
  useEffect(() => {
    setView(initialView);
  }, [initialView]);

  const [environments, setEnvironments] = useState<ResolvedEnvironment[]>([]);
  const [selectedEnvId, setSelectedEnvId] = useState('');
  const [toolchains, setToolchains] = useState<ToolchainRecord[]>([]);
  const [databases, setDatabases] = useState<DatabaseConfig[]>([]);
  const [servers, setServers] = useState<SSHHost[]>([]);
  const [searchEngines, setSearchEngines] = useState<SearchEngine[]>([]);
  const [services, setServices] = useState<ProjectService[]>([]);
  const [refTokens, setRefTokens] = useState<EnvReferenceToken[]>([]);
  const [showRefTokens, setShowRefTokens] = useState(false);
  const [envVarCount, setEnvVarCount] = useState(0);

  const [checkingHealth, setCheckingHealth] = useState(false);
  const [healthReport, setHealthReport] = useState<EnvironmentHealthReport | null>(null);
  const [runningVerify, setRunningVerify] = useState(false);
  const [verifyResult, setVerifyResult] = useState<EnvironmentVerifyResult | null>(null);
  const [busyMountId, setBusyMountId] = useState('');
  const [scanningTC, setScanningTC] = useState(false);

  const [activeSvcId, setActiveSvcId] = useState('');
  const [svcLogs, setSvcLogs] = useState<ServiceLogLine[]>([]);
  const [svcLogMode, setSvcLogMode] = useState<'all' | 'error' | 'clusters'>('all');
  const [svcLogQuery, setSvcLogQuery] = useState('');
  const [copiedLogs, setCopiedLogs] = useState(false);
  const [svcErrorReport, setSvcErrorReport] = useState<ServiceErrorReport | null>(null);
  const [stackBusy, setStackBusy] = useState(false);
  const [showPortRadar, setShowPortRadar] = useState(false);
  const [showBundleModal, setShowBundleModal] = useState(false);
  const [showSvcModal, setShowSvcModal] = useState(false);
  const [svcForm, setSvcForm] = useState<SvcFormState>({
    id: '',
    workspace_id: '',
    name: '',
    command: '',
    work_dir: '',
    env_name: 'dev',
    port: 8080,
    depends_on: [],
    ready_probe: '',
    auto_restart: false,
    note: '',
  });

  const [envModalMode, setEnvModalMode] = useState<'create' | 'edit' | null>(null);
  const [envForm, setEnvForm] = useState<EnvFormState>({
    id: '',
    slug: '',
    name: '',
    repo_ids: [],
    base_env_id: '',
    read_only_locked: false,
    verify_cmd: '',
    health_url: '',
    activate: true,
    note: '',
  });

  const [showBranchModal, setShowBranchModal] = useState(false);
  const [branchForm, setBranchForm] = useState<BranchFormState>({
    slug: '',
    name: '',
    branch: '',
    isolate_ports: true,
    isolate_prefix: true,
    copy_env_vars: true,
    activate: true,
    note: '',
  });

  const [showMountModal, setShowMountModal] = useState(false);
  const [editingMountId, setEditingMountId] = useState('');
  const [copiedKey, setCopiedKey] = useState('');
  const [mountForm, setMountForm] = useState<MountFormState>({
    slot_kind: 'datastore',
    slot_key: '',
    target_type: 'database',
    target_id: '',
    access_mode: 'rw',
    is_default: true,
    config: {},
    note: '',
  });

  const [showCompare, setShowCompare] = useState(false);
  const [cmpSlugA, setCmpSlugA] = useState('');
  const [cmpSlugB, setCmpSlugB] = useState('');
  const [cmpData, setCmpData] = useState<EnvironmentComparison | null>(null);
  const [loadingCmp, setLoadingCmp] = useState(false);

  const loadAll = useCallback(async () => {
    try {
      const [envs, tcs, dbs, srvs, srchs] = await Promise.all([
        api.listGlobalEnvironments(),
        api.listToolchains(),
        api.listAllDatabases(),
        api.listAllServers(),
        api.listSearchEngines(),
      ]);
      setEnvironments(envs);
      setToolchains(tcs);
      setDatabases(dbs);
      setServers(srvs);
      setSearchEngines(srchs);
      setSelectedEnvId((prev) => {
        if (prev && envs.some((e) => e.id === prev)) return prev;
        const activeInWs = activeWorkspace
          ? envs.find((e) => e.workspace_id === activeWorkspace.id && e.is_active)
          : null;
        const anyActive = envs.find((e) => e.is_active);
        return activeInWs?.id || anyActive?.id || envs[0]?.id || '';
      });
    } catch (e: any) {
      toast(e.message, 'err');
    }
  }, [activeWorkspace?.id, toast]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const currentEnv = useMemo(
    () => environments.find((e) => e.id === selectedEnvId) || environments[0] || null,
    [environments, selectedEnvId]
  );

  const repoMounts = useMemo(
    () => (currentEnv?.mounts || []).filter((m) => m.slot_kind === 'code_repo' || m.target_type === 'workspace'),
    [currentEnv]
  );

  const linkedWorkspaceIds = useMemo(() => {
    const ids = new Set<string>();
    for (const m of repoMounts) {
      if (m.target_id) ids.add(m.target_id);
    }
    if (currentEnv?.workspace_id) ids.add(currentEnv.workspace_id);
    else if (ids.size === 0 && activeWorkspace?.id) ids.add(activeWorkspace.id);
    return Array.from(ids);
  }, [repoMounts, currentEnv?.workspace_id, activeWorkspace?.id]);

  const primaryWs = useMemo(() => {
    const firstId = currentEnv?.workspace_id || linkedWorkspaceIds[0] || activeWorkspace?.id || '';
    return workspaces.find((w) => w.id === firstId) || activeWorkspace || workspaces[0] || null;
  }, [currentEnv?.workspace_id, linkedWorkspaceIds, activeWorkspace, workspaces]);

  const loadEnvRuntimeDetails = useCallback(async () => {
    if (!currentEnv) return;
    try {
      const svcLists = await Promise.all(
        linkedWorkspaceIds
          .filter((id) => workspaces.some((w) => w.id === id))
          .map((id) => api.listServices(id).catch(() => [] as ProjectService[]))
      );
      const merged = svcLists.flat();
      setServices(merged);
      if (merged.length > 0 && (!activeSvcId || !merged.some((s) => s.id === activeSvcId))) {
        setActiveSvcId(merged[0].id);
      }
    } catch {
      setServices([]);
    }
    try {
      const tokRes = await api.getEnvironmentReferenceTokens(currentEnv.id);
      setRefTokens(tokRes.tokens || []);
    } catch {
      setRefTokens([]);
    }
  }, [currentEnv?.id, linkedWorkspaceIds, workspaces, activeSvcId]);

  useEffect(() => {
    setHealthReport(null);
    setVerifyResult(null);
    loadEnvRuntimeDetails();
  }, [currentEnv?.id, loadEnvRuntimeDetails]);

  const activeService = useMemo(
    () => services.find((s) => s.id === activeSvcId) || services[0] || null,
    [services, activeSvcId]
  );

  useEffect(() => {
    if (view !== 'services' || !activeService) return;
    let alive = true;
    const pull = async () => {
      try {
        const res = await api.serviceLogs(
          activeService.id,
          240,
          svcLogMode === 'clusters'
            ? { mode: 'errors' }
            : { level: svcLogMode === 'error' ? 'error' : undefined, q: svcLogQuery.trim() || undefined }
        );
        if (alive) {
          setSvcLogs(res.lines ?? []);
          setSvcErrorReport(res.error_report ?? null);
        }
      } catch {}
    };
    pull();
    const timer = window.setInterval(pull, 2200);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, [view, activeService?.id, svcLogMode, svcLogQuery]);

  useEffect(() => {
    if (!showCompare || !primaryWs || !cmpSlugA || !cmpSlugB || cmpSlugA === cmpSlugB) return;
    let cancelled = false;
    setLoadingCmp(true);
    api
      .compareEnvironments(primaryWs.id, cmpSlugA, cmpSlugB)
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
  }, [showCompare, primaryWs?.id, cmpSlugA, cmpSlugB, toast]);

  const healthByMountId = useMemo(() => {
    const map = new Map<string, MountHealthItem>();
    for (const item of healthReport?.items || []) map.set(item.mount_id, item);
    return map;
  }, [healthReport]);

  const datastoreMounts = useMemo(
    () => (currentEnv?.mounts || []).filter((m) => m.slot_kind === 'datastore'),
    [currentEnv]
  );
  const workloadMounts = useMemo(
    () => (currentEnv?.mounts || []).filter((m) => m.slot_kind === 'workload'),
    [currentEnv]
  );
  const toolchainMounts = useMemo(
    () => (currentEnv?.mounts || []).filter((m) => m.slot_kind === 'toolchain'),
    [currentEnv]
  );
  const boundEnvGroup = useMemo(() => {
    const eg = (currentEnv?.mounts || []).find((m) => m.slot_kind === 'env_group');
    return eg?.target_id || currentEnv?.slug || 'dev';
  }, [currentEnv]);

  useEffect(() => {
    if (!primaryWs?.id) {
      setEnvVarCount(0);
      return;
    }
    let alive = true;
    api
      .listEnv(primaryWs.id, boundEnvGroup)
      .then((list) => {
        if (alive) setEnvVarCount(list.length);
      })
      .catch(() => {
        if (alive) setEnvVarCount(0);
      });
    return () => {
      alive = false;
    };
  }, [primaryWs?.id, boundEnvGroup]);

  const runningSvcCount = services.filter((s) => s.runtime?.status === 'running').length;

  const switcherItems: AssetSwitcherItem[] = useMemo(
    () =>
      environments.map((env) => ({
        id: env.id,
        label: env.name,
        subtitle: `env="${env.slug}"` + (env.mounts?.length ? ` · ${env.mounts.length} 项资源` : ''),
        badge: env.read_only_locked ? '只读保护' : env.is_active ? '默认' : env.is_branch ? '分支' : '',
        activeClass: '',
        dotClass: env.read_only_locked
          ? 'bg-amber-400'
          : env.is_active
          ? 'bg-emerald-400'
          : 'bg-[var(--text-muted)]/50',
        tags: [
          ...(env.is_active ? [{ label: '默认', tone: 'emerald' as const }] : []),
          ...(env.read_only_locked ? [{ label: '只读保护', tone: 'amber' as const }] : []),
          ...(env.is_branch ? [{ label: '分支', tone: 'sky' as const }] : []),
        ],
      })),
    [environments]
  );

  const handleCheckHealth = async () => {
    if (!currentEnv) return;
    setCheckingHealth(true);
    try {
      const report = await api.checkEnvironmentHealth(currentEnv.id);
      setHealthReport(report);
      toast(`连接检测完成：${report.ready_count}/${report.total_count} 项资源就绪`);
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setCheckingHealth(false);
    }
  };

  const handleToggleReadOnlyLock = async () => {
    if (!currentEnv) return;
    const next = !currentEnv.read_only_locked;
    try {
      await api.setEnvironmentReadOnlyLock(currentEnv.id, next);
      toast(next ? `已开启「${currentEnv.name}」只读保护` : `已解除「${currentEnv.name}」只读保护`);
      await loadAll();
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleRunVerify = async () => {
    if (!currentEnv) return;
    setRunningVerify(true);
    try {
      const res = await api.runEnvironmentVerify(currentEnv.id);
      setVerifyResult(res);
      toast(res.ok ? '环境验证通过' : '环境验证未通过', res.ok ? 'ok' : 'err');
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setRunningVerify(false);
    }
  };

  const handleMountAccessChange = async (m: EnvironmentMount, mode: string) => {
    if (!currentEnv) return;
    setBusyMountId(m.id);
    try {
      if (m.inherited) {
        const updated = await api.upsertEnvironmentMount(currentEnv.id, {
          slot_kind: m.slot_kind,
          slot_key: m.slot_key,
          target_type: m.target_type,
          target_id: m.target_id,
          is_default: m.is_default,
          config: m.config,
          enabled: true,
          note: m.note,
        });
        const own = updated.mounts.find(
          (x) => !x.inherited && x.slot_kind === m.slot_kind && x.slot_key === m.slot_key
        );
        if (own) await api.setMountAccessMode(own.id, mode);
      } else {
        await api.setMountAccessMode(m.id, mode);
      }
      await loadAll();
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setBusyMountId('');
    }
  };

  const openCreateEnvironment = () => {
    const defaultRepos = activeWorkspace ? [activeWorkspace.id] : workspaces[0] ? [workspaces[0].id] : [];
    setEnvForm({
      id: '',
      slug: '',
      name: '',
      repo_ids: defaultRepos,
      base_env_id: '',
      read_only_locked: false,
      verify_cmd: '',
      health_url: '',
      activate: true,
      note: '',
    });
    setEnvModalMode('create');
  };

  const openEditEnvironment = () => {
    if (!currentEnv) return;
    setEnvForm({
      id: currentEnv.id,
      slug: currentEnv.slug,
      name: currentEnv.name,
      repo_ids: linkedWorkspaceIds,
      base_env_id: currentEnv.base_env_id || '',
      read_only_locked: Boolean(currentEnv.read_only_locked),
      verify_cmd: currentEnv.verify_cmd || '',
      health_url: currentEnv.health_url || '',
      activate: currentEnv.is_active,
      note: currentEnv.note || '',
    });
    setEnvModalMode('edit');
  };

  const handleSaveEnvironment = async () => {
    if (!envForm.slug.trim() || !envForm.name.trim()) {
      toast('请填写环境名称与英文标识', 'err');
      return;
    }
    try {
      if (envModalMode === 'create') {
        const created = await api.createGlobalEnvironment({
          workspace_id: envForm.repo_ids[0] || primaryWs?.id || '',
          repo_ids: envForm.repo_ids,
          slug: envForm.slug.trim(),
          name: envForm.name.trim(),
          base_env_id: envForm.base_env_id || undefined,
          policy_profile_id: envForm.read_only_locked ? 'pol_strict_audit' : 'pol_free_dev',
          read_only_locked: envForm.read_only_locked,
          verify_cmd: envForm.verify_cmd.trim(),
          health_url: envForm.health_url.trim(),
          activate: envForm.activate,
          note: envForm.note.trim(),
        });
        setSelectedEnvId(created.id);
        toast(`环境「${created.name}」已创建`);
      } else if (currentEnv) {
        await api.updateEnvironment(currentEnv.id, {
          slug: envForm.slug.trim(),
          name: envForm.name.trim(),
          base_env_id: envForm.base_env_id,
          verify_cmd: envForm.verify_cmd.trim(),
          health_url: envForm.health_url.trim(),
          note: envForm.note.trim(),
        });
        if (Boolean(currentEnv.read_only_locked) !== envForm.read_only_locked) {
          await api.setEnvironmentReadOnlyLock(currentEnv.id, envForm.read_only_locked);
        }
        toast(`环境「${envForm.name}」已更新`);
      }
      setEnvModalMode(null);
      await loadAll();
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleCreateBranchEnv = async () => {
    if (!currentEnv) return;
    if (!branchForm.slug.trim() || !branchForm.name.trim()) {
      toast('请填写分支环境名称与标识', 'err');
      return;
    }
    try {
      const created = await api.createBranchEnvironment(currentEnv.id, {
        slug: branchForm.slug.trim(),
        name: branchForm.name.trim(),
        branch: branchForm.branch.trim() || undefined,
        isolate_ports: branchForm.isolate_ports,
        isolate_prefix: branchForm.isolate_prefix,
        copy_env_vars: branchForm.copy_env_vars,
        activate: branchForm.activate,
        note: branchForm.note.trim() || undefined,
      });
      setShowBranchModal(false);
      setSelectedEnvId(created.id);
      toast(`分支环境「${created.name}」已创建`);
      await loadAll();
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
        access_mode: effectiveMountAccessMode(preset, false),
        is_default: preset.is_default,
        config: { ...(preset.config || {}) },
        note: preset.note || '',
      });
      setShowMountModal(true);
      return;
    }
    setEditingMountId('');
    let tType: EnvironmentMount['target_type'] = preferredType || 'database';
    if (slotKind === 'code_repo') tType = 'workspace';
    else if (slotKind === 'workload' && !preferredType) tType = services.length > 0 ? 'local_service' : 'ssh';
    else if (slotKind === 'toolchain') tType = 'toolchain';

    const defaultTarget =
      tType === 'workspace'
        ? workspaces.find((w) => !linkedWorkspaceIds.includes(w.id))?.id || workspaces[0]?.id || ''
        : tType === 'database'
        ? databases.find((d) => d.kind !== 'redis')?.id || ''
        : tType === 'redis'
        ? databases.find((d) => d.kind === 'redis')?.id || ''
        : tType === 'search'
        ? searchEngines[0]?.id || ''
        : tType === 'ssh'
        ? servers[0]?.id || ''
        : tType === 'local_service'
        ? services[0]?.id || ''
        : toolchains[0]?.id || '';

    const defaultKey =
      slotKind === 'code_repo'
        ? workspaces.find((w) => w.id === defaultTarget)?.name || 'repo'
        : tType === 'database'
        ? 'main_db'
        : tType === 'redis'
        ? 'cache'
        : tType === 'search'
        ? 'search'
        : tType === 'local_service'
        ? 'api'
        : tType === 'ssh'
        ? 'app_host'
        : 'runtime';

    setMountForm({
      slot_kind: slotKind,
      slot_key: defaultKey,
      target_type: tType,
      target_id: defaultTarget,
      access_mode: tType === 'ssh' ? 'log_only' : 'rw',
      is_default: slotKind === 'datastore' ? datastoreMounts.length === 0 : true,
      config: {},
      note: '',
    });
    setShowMountModal(true);
  };

  const handleSaveMount = async () => {
    if (!currentEnv) return;
    if (!mountForm.target_id) {
      toast('请选择要挂载的资源', 'err');
      return;
    }
    if (!mountForm.slot_key.trim()) {
      toast('请填写角色名', 'err');
      return;
    }
    try {
      if (editingMountId) {
        await api.updateEnvironmentMount(editingMountId, {
          slot_kind: mountForm.slot_kind,
          slot_key: mountForm.slot_key.trim(),
          target_type: mountForm.target_type,
          target_id: mountForm.target_id,
          is_default: mountForm.is_default,
          config: mountForm.config,
          enabled: true,
          note: mountForm.note.trim(),
        });
        if (mountForm.slot_kind === 'datastore' || mountForm.slot_kind === 'workload') {
          await api.setMountAccessMode(editingMountId, mountForm.access_mode).catch(() => {});
        }
      } else {
        const updated = await api.upsertEnvironmentMount(currentEnv.id, {
          slot_kind: mountForm.slot_kind,
          slot_key: mountForm.slot_key.trim(),
          target_type: mountForm.target_type,
          target_id: mountForm.target_id,
          is_default: mountForm.is_default,
          config: mountForm.config,
          enabled: true,
          note: mountForm.note.trim(),
        });
        const createdMount = updated.mounts.find(
          (x) => !x.inherited && x.slot_kind === mountForm.slot_kind && x.slot_key === mountForm.slot_key.trim()
        );
        if (createdMount && (mountForm.slot_kind === 'datastore' || mountForm.slot_kind === 'workload')) {
          await api.setMountAccessMode(createdMount.id, mountForm.access_mode).catch(() => {});
        }
      }
      setShowMountModal(false);
      await loadAll();
      await loadEnvRuntimeDetails();
      toast('资源挂载已保存');
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleDeleteMount = async (m: EnvironmentMount, label: string) => {
    try {
      await api.deleteEnvironmentMount(m.id);
      await loadAll();
      await loadEnvRuntimeDetails();
      toast(`已移除${label}`);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleSaveService = async () => {
    const wsId = svcForm.workspace_id || primaryWs?.id;
    if (!wsId || !svcForm.name.trim() || !svcForm.command.trim()) {
      toast('请填写服务名称与启动命令', 'err');
      return;
    }
    try {
      await api.upsertService(wsId, {
        id: svcForm.id || undefined,
        name: svcForm.name.trim(),
        command: svcForm.command.trim(),
        work_dir: svcForm.work_dir.trim(),
        env_name: boundEnvGroup,
        port: svcForm.port,
        depends_on: svcForm.depends_on,
        ready_probe: svcForm.ready_probe.trim(),
        auto_restart: svcForm.auto_restart,
        note: svcForm.note.trim(),
      });
      setShowSvcModal(false);
      await loadEnvRuntimeDetails();
      toast('服务已保存');
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleStartAllStack = async () => {
    if (!primaryWs || !currentEnv || stackBusy) return;
    setStackBusy(true);
    try {
      const rep = await api.startWorkspaceStack(primaryWs.id, currentEnv.id, 20);
      await loadEnvRuntimeDetails();
      toast(
        rep.ok
          ? `DAG 编排完成：${rep.wave_count} 批共启动 ${rep.steps.length} 个服务 (${rep.duration_ms}ms)`
          : `部分服务未就绪：${rep.steps.find((s) => s.error)?.error || '请查看日志'}`,
        rep.ok ? 'ok' : 'err'
      );
    } catch (e: any) {
      toast(e?.message || '拓扑启动失败', 'err');
    } finally {
      setStackBusy(false);
    }
  };

  const handleStopAllStack = async () => {
    if (!primaryWs || stackBusy) return;
    setStackBusy(true);
    try {
      const res = await api.stopWorkspaceStack(primaryWs.id);
      await loadEnvRuntimeDetails();
      toast(`已按逆序停止 ${res.stopped} 个服务`);
    } catch (e: any) {
      toast(e?.message || '停止失败', 'err');
    } finally {
      setStackBusy(false);
    }
  };

  const handleScanToolchains = async () => {
    setScanningTC(true);
    try {
      const res = await api.scanToolchains(primaryWs?.id || '');
      toast(`已探测本机运行时，共发现 ${res.toolchains.length} 项`);
      await loadAll();
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setScanningTC(false);
    }
  };

  return (
    <div className="flex-1 min-h-0 overflow-y-auto space-y-4 pb-8 pr-0.5">
      <TopbarSlot
        context={
          <>
            {environments.length > 0 && (
              <>
                <span className="text-[var(--border-bright)] text-[13px] select-none">/</span>
                <ContextPickerPill
                  items={switcherItems}
                  activeId={currentEnv?.id || ''}
                  onSelect={(id) => setSelectedEnvId(id)}
                  searchPlaceholder={tx('搜索环境名称或标识...', 'Search environment name or slug...')}
                  addLabel={tx('新建环境', 'New Environment')}
                  onAdd={openCreateEnvironment}
                />
              </>
            )}
            <UnderlineTabs<EnvSubView>
              value={view}
              onChange={setView}
              items={[
                {
                  id: 'resources',
                  label: tx('资源', 'Resources'),
                  icon: <Layers className="w-3.5 h-3.5" />,
                  badge: currentEnv?.mounts?.length || undefined,
                },
                {
                  id: 'services',
                  label: tx('服务', 'Services'),
                  icon: <Play className="w-3.5 h-3.5" />,
                  badge: runningSvcCount > 0 ? `${runningSvcCount}/${services.length}` : services.length || undefined,
                },
                {
                  id: 'vars',
                  label: tx('变量', 'Variables'),
                  icon: <KeyRound className="w-3.5 h-3.5" />,
                  badge: envVarCount > 0 ? envVarCount : undefined,
                },
              ]}
            />
          </>
        }
        actions={
          <>
            {currentEnv && (
              <>
                <TopbarButton onClick={() => setShowPortRadar(true)} title={tx('扫描本机监听端口并检测冲突', 'Scan local ports and detect conflicts')}>
                  <Radar className="w-3.5 h-3.5" />
                  <span>{tx('端口雷达', 'Port Radar')}</span>
                </TopbarButton>
                {primaryWs && (
                  <TopbarButton onClick={() => setShowBundleModal(true)} title={tx('导出或导入脱敏 .devgent.json 配置包', 'Export or import sanitized .devgent.json bundle')}>
                    <Package className="w-3.5 h-3.5" />
                    <span>{tx('配置包', 'Bundle')}</span>
                  </TopbarButton>
                )}
                <TopbarButton onClick={handleCheckHealth} disabled={checkingHealth} title={tx('并发实测当前环境所有挂载资源的连通性与延迟', 'Probe connectivity and latency across mounted resources')}>
                  {checkingHealth ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Activity className="w-3.5 h-3.5" />}
                  <span>{tx('检测连接', 'Health Check')}</span>
                </TopbarButton>
                <TopbarButton
                  onClick={() => {
                    setBranchForm({
                      slug: `${currentEnv.slug}-branch`,
                      name: `${currentEnv.name} · ${tx('分支', 'Branch')}`,
                      branch: '',
                      isolate_ports: true,
                      isolate_prefix: true,
                      copy_env_vars: true,
                      activate: true,
                      note: '',
                    });
                    setShowBranchModal(true);
                  }}
                  title={tx('基于当前环境一键派生隔离端口与缓存前缀的分支环境', 'Fork an isolated branch environment with offset ports & prefixes')}
                >
                  <GitFork className="w-3.5 h-3.5" />
                  <span>{tx('创建分支环境', 'Fork Branch Env')}</span>
                </TopbarButton>
                <button
                  type="button"
                  onClick={handleToggleReadOnlyLock}
                  title={tx('一键冻结当前环境的所有写入与服务变更操作', 'Freeze all writes and service mutations in this environment')}
                  className={`btn-press h-[30px] px-2.5 rounded-lg text-[13px] font-medium inline-flex items-center gap-1.5 border transition-colors cursor-pointer ${
                    currentEnv.read_only_locked
                      ? 'border-amber-500/40 bg-amber-500/12 text-amber-500'
                      : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/85 text-[var(--text-sub)] hover:text-[var(--text-main)]'
                  }`}
                >
                  <Lock className="w-3.5 h-3.5" />
                  <span>{currentEnv.read_only_locked ? tx('只读保护中', 'Read-Only Locked') : tx('只读保护', 'Read-Only Lock')}</span>
                </button>
              </>
            )}
            <TopbarButton primary onClick={openCreateEnvironment}>
              <Plus className="w-3.5 h-3.5" />
              <span>{tx('新建环境', 'New Env')}</span>
            </TopbarButton>
          </>
        }
      />

      {!currentEnv ? (
        <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] p-12 text-center space-y-3">
          <div className="text-[15.5px] font-semibold text-[var(--text-main)]">尚未创建运行环境</div>
          <p className="text-[13.5px] text-[var(--text-sub)] max-w-md mx-auto">
            环境是连接多个代码库、数据库、缓存、服务器与变量的独立组合。你可以随时创建本地开发、测试验证或线上排查环境。
          </p>
          <div className="pt-1">
            <PrimaryButton onClick={openCreateEnvironment}>
              <Plus className="w-4 h-4" /> 新建环境
            </PrimaryButton>
          </div>
        </div>
      ) : (
        <>
          <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] px-4 py-3 flex flex-col gap-2.5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-2.5 flex-wrap min-w-0">
                <span
                  className={`w-2 h-2 rounded-full shrink-0 ${
                    currentEnv.read_only_locked
                      ? 'bg-amber-400'
                      : currentEnv.is_active
                      ? 'bg-emerald-400'
                      : 'bg-[var(--text-muted)]'
                  }`}
                />
                <h1 className="text-[15.5px] font-semibold text-[var(--text-main)] tracking-tight">{currentEnv.name}</h1>
                <button
                  type="button"
                  onClick={() => {
                    navigator.clipboard.writeText(currentEnv.slug);
                    setCopiedKey('env-slug');
                    setTimeout(() => setCopiedKey((cur) => (cur === 'env-slug' ? '' : cur)), 1500);
                    toast(`已复制环境标识 ${currentEnv.slug}`);
                  }}
                  title="点击复制环境标识（Agent 调用 env 参数时使用）"
                  className="px-2 py-0.5 rounded-md bg-[var(--bg-subtle)] border border-[var(--border-subtle)] font-code text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                >
                  <span>env=&quot;{currentEnv.slug}&quot;</span>
                  <MorphCopyIcon copied={copiedKey === 'env-slug'} className="w-3 h-3 opacity-65" checkClassName="text-emerald-500" />
                </button>
                {currentEnv.base_env_slug && (
                  <span className="px-2 py-0.5 rounded-md bg-[var(--bg-subtle)] text-[12px] text-[var(--text-sub)] inline-flex items-center gap-1">
                    <GitFork className="w-3 h-3" />
                    <span>继承自 {currentEnv.base_env_name || currentEnv.base_env_slug}</span>
                  </span>
                )}
                {currentEnv.is_active ? (
                  <span className="px-2 py-0.5 rounded-md bg-emerald-500/12 text-emerald-500 text-[12px] font-medium inline-flex items-center gap-1">
                    <Check className="w-3 h-3" /> 当前默认
                  </span>
                ) : (
                  <button
                    type="button"
                    onClick={async () => {
                      await api.activateEnvironment(currentEnv.id);
                      toast(`已将「${currentEnv.name}」设为默认环境`);
                      await loadAll();
                    }}
                    className="px-2 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] transition cursor-pointer"
                  >
                    设为默认
                  </button>
                )}
                {healthReport && healthReport.env_id === currentEnv.id && (
                  <span
                    className={`px-2 py-0.5 rounded-md text-[12px] font-medium inline-flex items-center gap-1 ${
                      healthReport.ready_count === healthReport.total_count
                        ? 'bg-emerald-500/12 text-emerald-500'
                        : 'bg-amber-500/12 text-amber-500'
                    }`}
                  >
                    <CheckCircle2 className="w-3 h-3" />
                    <span>连接 {healthReport.ready_count}/{healthReport.total_count} 正常</span>
                  </span>
                )}
              </div>

              <div className="flex items-center gap-1.5 flex-wrap">
                {environments.length >= 2 && (
                  <button
                    type="button"
                    onClick={() => {
                      const other = environments.find((e) => e.id !== currentEnv.id) || environments[0];
                      setCmpSlugA(currentEnv.slug);
                      setCmpSlugB(other.slug);
                      setShowCompare(true);
                    }}
                    className="h-[28px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 transition cursor-pointer"
                  >
                    <ArrowLeftRight className="w-3.5 h-3.5" />
                    <span>对比差异</span>
                  </button>
                )}
                <button
                  type="button"
                  onClick={openEditEnvironment}
                  className="h-[28px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 transition cursor-pointer"
                >
                  <Pencil className="w-3.5 h-3.5" />
                  <span>设置</span>
                </button>
                <ConfirmAction
                  label="确认删除"
                  onConfirm={async () => {
                    try {
                      await api.deleteEnvironment(currentEnv.id);
                      setSelectedEnvId('');
                      toast(`环境「${currentEnv.name}」已删除`);
                      await loadAll();
                    } catch (e: any) {
                      toast(e?.message || '删除环境失败', 'err');
                    }
                  }}
                />
              </div>
            </div>

            {currentEnv.note && <div className="text-[13px] text-[var(--text-sub)]">{currentEnv.note}</div>}

            {currentEnv.read_only_locked && (
              <div className="rounded-lg bg-amber-500/10 border border-amber-500/25 px-3 py-1.5 text-[12.5px] text-amber-500 flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5">
                  <ShieldAlert className="w-3.5 h-3.5 shrink-0" />
                  <span>只读保护已开启，写入与启停已冻结</span>
                </span>
                <button
                  type="button"
                  onClick={handleToggleReadOnlyLock}
                  className="text-[12px] font-medium underline underline-offset-2 hover:opacity-80 cursor-pointer shrink-0"
                >
                  解除保护
                </button>
              </div>
            )}
          </div>

          {view === 'resources' && (
            <EnvironmentResourcesGrid
              currentEnv={currentEnv}
              workspaces={workspaces}
              primaryWs={primaryWs}
              repoMounts={repoMounts}
              datastoreMounts={datastoreMounts}
              workloadMounts={workloadMounts}
              toolchainMounts={toolchainMounts}
              healthByMountId={healthByMountId}
              busyMountId={busyMountId}
              scanningTC={scanningTC}
              runningVerify={runningVerify}
              verifyResult={verifyResult}
              onOpenCreateWorkspace={onOpenCreateWorkspace}
              onSelectWorkspace={onSelectWorkspace}
              onNavigate={onNavigate}
              onOpenMountDialog={openMountDialog}
              onDeleteMount={handleDeleteMount}
              onMountAccessChange={handleMountAccessChange}
              onScanToolchains={handleScanToolchains}
              onOpenEditEnvironment={openEditEnvironment}
              onRunVerify={handleRunVerify}
            />
          )}

          {view === 'services' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 min-h-[480px]">
              <div className="lg:col-span-4 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] flex flex-col overflow-hidden">
                <div className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
                  <span className="text-[13.5px] font-semibold text-[var(--text-main)]">本地服务进程</span>
                  <div className="flex items-center gap-1.5">
                    {services.length > 0 && (
                      <>
                        <button
                          type="button"
                          disabled={stackBusy || Boolean(currentEnv.read_only_locked)}
                          onClick={handleStartAllStack}
                          title="按 depends_on 依赖拓扑分批启动并等待就绪探针"
                          className="h-[26px] px-2 rounded-lg bg-[var(--cta-bg)] text-[var(--cta-fg)] text-[11.5px] font-medium inline-flex items-center gap-1 cursor-pointer disabled:opacity-45"
                        >
                          {stackBusy ? <Loader2 className="w-3 h-3 animate-spin" /> : <Play className="w-3 h-3" />}
                          <span>全启</span>
                        </button>
                        <button
                          type="button"
                          disabled={stackBusy || runningSvcCount === 0}
                          onClick={handleStopAllStack}
                          title="按依赖逆序停止全部服务"
                          className="h-[26px] px-2 rounded-lg border border-[var(--border-subtle)] hover:border-rose-500/40 text-[11.5px] text-[var(--text-sub)] hover:text-rose-400 inline-flex items-center gap-1 cursor-pointer disabled:opacity-40"
                        >
                          <Square className="w-3 h-3" />
                        </button>
                      </>
                    )}
                    <button
                      type="button"
                      onClick={() => {
                        setSvcForm({
                          id: '',
                          workspace_id: primaryWs?.id || '',
                          name: '',
                          command: '',
                          work_dir: '',
                          env_name: boundEnvGroup,
                          port: 8080,
                          depends_on: [],
                          ready_probe: '',
                          auto_restart: false,
                          note: '',
                        });
                        setShowSvcModal(true);
                      }}
                      className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                    >
                      <Plus className="w-3 h-3" /> 新增
                    </button>
                  </div>
                </div>
                <div className="divide-y divide-[var(--border-subtle)] flex-1 overflow-y-auto">
                  {services.length === 0 ? (
                    <div className="p-8 text-center text-[13px] text-[var(--text-muted)]">暂无本地服务</div>
                  ) : (
                    services.map((svc) => {
                      const running = svc.runtime?.status === 'running';
                      const selected = activeService?.id === svc.id;
                      const repoName = workspaces.find((w) => w.id === svc.workspace_id)?.name;
                      return (
                        <div
                          key={svc.id}
                          onClick={() => setActiveSvcId(svc.id)}
                          className={`px-4 py-3 cursor-pointer transition-colors ${
                            selected ? 'bg-[var(--bg-subtle)]' : 'hover:bg-[var(--bg-subtle)]/40'
                          }`}
                        >
                          <div className="flex items-center justify-between gap-2">
                            <div className="flex items-center gap-2 min-w-0">
                              <span className={`w-2 h-2 rounded-full shrink-0 ${running ? 'bg-emerald-400' : 'bg-[var(--text-muted)]/45'}`} />
                              <span className="text-[13.5px] font-medium text-[var(--text-main)] truncate">{svc.name}</span>
                              {repoName && linkedWorkspaceIds.length > 1 && (
                                <span className="px-1.5 py-0.2 rounded bg-[var(--bg-elevated)] text-[11.5px] text-[var(--text-muted)]">
                                  {repoName}
                                </span>
                              )}
                            </div>
                            <div className="flex items-center gap-1 shrink-0" onClick={(e) => e.stopPropagation()}>
                              <button
                                type="button"
                                title="编辑服务配置（依赖与探针）"
                                onClick={() => {
                                  setSvcForm({
                                    id: svc.id,
                                    workspace_id: svc.workspace_id,
                                    name: svc.name,
                                    command: svc.command,
                                    work_dir: svc.work_dir || '',
                                    env_name: svc.env_name || boundEnvGroup,
                                    port: svc.port || 0,
                                    depends_on: svc.depends_on || [],
                                    ready_probe: svc.ready_probe || '',
                                    auto_restart: Boolean(svc.auto_restart),
                                    note: svc.note || '',
                                  });
                                  setShowSvcModal(true);
                                }}
                                className="h-[24px] w-[24px] rounded-md border border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-main)] inline-flex items-center justify-center cursor-pointer"
                              >
                                <Pencil className="w-3 h-3" />
                              </button>
                              {running ? (
                                <button
                                  type="button"
                                  disabled={Boolean(currentEnv.read_only_locked)}
                                  onClick={async () => {
                                    await api.stopService(svc.id);
                                    await loadEnvRuntimeDetails();
                                  }}
                                  className="h-[24px] px-2 rounded-md border border-[var(--border-subtle)] text-[12px] text-[var(--text-sub)] hover:text-rose-400 inline-flex items-center gap-1 cursor-pointer disabled:opacity-40"
                                >
                                  <Square className="w-3 h-3" /> 停止
                                </button>
                              ) : (
                                <button
                                  type="button"
                                  disabled={Boolean(currentEnv.read_only_locked)}
                                  onClick={async () => {
                                    await api.startService(svc.id, currentEnv.id);
                                    setActiveSvcId(svc.id);
                                    await loadEnvRuntimeDetails();
                                  }}
                                  className="h-[24px] px-2 rounded-md bg-[var(--cta-bg)] text-[var(--cta-fg)] text-[12px] inline-flex items-center gap-1 cursor-pointer disabled:opacity-40"
                                >
                                  <Play className="w-3 h-3" /> 启动
                                </button>
                              )}
                            </div>
                          </div>
                          <div className="mt-1 text-[12px] font-code text-[var(--text-muted)] truncate">
                            {svc.port ? `:${svc.port} · ` : ''}
                            {svc.command}
                          </div>
                          {((svc.depends_on?.length ?? 0) > 0 || svc.ready_probe || (svc.runtime?.error_count ?? 0) > 0 || svc.runtime?.ready) && (
                            <div className="mt-1.5 flex items-center gap-1.5 flex-wrap text-[10.5px]">
                              {svc.runtime?.ready && (
                                <span className="px-1.5 py-0.2 rounded bg-emerald-500/12 text-emerald-500 border border-emerald-500/25">
                                  已就绪
                                </span>
                              )}
                              {(svc.runtime?.error_count ?? 0) > 0 && (
                                <span className="px-1.5 py-0.2 rounded bg-rose-500/12 text-rose-400 border border-rose-500/25 font-mono-num">
                                  {svc.runtime.error_count} 错误
                                </span>
                              )}
                              {(svc.depends_on ?? []).map((dep) => (
                                <span
                                  key={dep}
                                  className="px-1.5 py-0.2 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)] font-code"
                                >
                                  依赖 {dep}
                                </span>
                              ))}
                              {svc.ready_probe && (
                                <span className="px-1.5 py-0.2 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)] font-code truncate max-w-[160px]">
                                  {svc.ready_probe}
                                </span>
                              )}
                            </div>
                          )}
                        </div>
                      );
                    })
                  )}
                </div>
              </div>

              <div className="lg:col-span-8 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] flex flex-col overflow-hidden">
                <div className="px-4 py-2.5 border-b border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <Terminal className="w-4 h-4 text-[var(--text-sub)] shrink-0" />
                    <span className="text-[13.5px] font-semibold text-[var(--text-main)] truncate">
                      {activeService ? `${activeService.name} · 实时输出` : '实时日志控制台'}
                    </span>
                  </div>
                  <div className="flex items-center gap-2 shrink-0 flex-wrap">
                    {activeService && svcLogMode !== 'clusters' && (
                      <div className="relative w-[150px]">
                        <Search className="w-3 h-3 text-[var(--text-muted)] absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none" />
                        <input
                          value={svcLogQuery}
                          onChange={(e) => setSvcLogQuery(e.target.value)}
                          placeholder="过滤关键词/trace..."
                          className="field-input !pl-6.5 !py-1 !h-[26px] !text-[11.5px]"
                        />
                      </div>
                    )}
                    {activeService && (
                      <div className="inline-flex items-center rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-0.5 text-[11.5px]">
                        {(
                          [
                            { id: 'all', label: '全部' },
                            { id: 'error', label: '仅错误' },
                            { id: 'clusters', label: 'AI 异常聚类' },
                          ] as const
                        ).map((m) => {
                          const active = svcLogMode === m.id;
                          return (
                            <button
                              key={m.id}
                              type="button"
                              onClick={() => setSvcLogMode(m.id)}
                              className={`relative px-2 py-0.5 rounded-md transition-colors cursor-pointer ${
                                active ? 'text-[var(--text-main)] font-medium' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                              }`}
                            >
                              {active && (
                                <SlidingPill
                                  layoutId="env-svc-log-mode"
                                  className="bg-[var(--bg-surface-solid)] border border-[var(--pill-active-border)] shadow-xs"
                                />
                              )}
                              <span className="relative z-10 inline-flex items-center gap-1">
                                {m.id === 'clusters' && <Sparkles className="w-3 h-3 text-[var(--accent-primary)]" />}
                                {m.label}
                              </span>
                            </button>
                          );
                        })}
                      </div>
                    )}
                    {activeService && svcLogs.length > 0 && (
                      <button
                        type="button"
                        title="复制当前日志"
                        onClick={async () => {
                          const txt = svcLogs.map((l) => `${l.ts} [${(l.level || l.stream).toUpperCase()}] ${l.text}`).join('\n');
                          await navigator.clipboard.writeText(txt).catch(() => {});
                          setCopiedLogs(true);
                          setTimeout(() => setCopiedLogs(false), 1600);
                        }}
                        className="h-[26px] px-2 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 text-[11.5px] transition-colors cursor-pointer"
                      >
                        <MorphCopyIcon copied={copiedLogs} className="w-3 h-3" />
                      </button>
                    )}
                    {activeService && (
                      <ConfirmAction
                        label="删除服务"
                        onConfirm={async () => {
                          await api.deleteService(activeService.id);
                          await loadEnvRuntimeDetails();
                          toast('服务已删除');
                        }}
                      />
                    )}
                  </div>
                </div>
                <div className="flex-1 p-4 bg-[var(--bg-subtle)]/45 font-code text-[12px] overflow-y-auto max-h-[500px] space-y-1">
                  {!activeService ? (
                    <div className="text-[var(--text-muted)] py-12 text-center">选择左侧服务查看实时日志输出</div>
                  ) : svcLogMode === 'clusters' ? (
                    !svcErrorReport || svcErrorReport.clusters.length === 0 ? (
                      <div className="text-[var(--text-muted)] py-12 text-center">
                        未检测到错误或异常堆栈（已扫描 {svcErrorReport?.total_log_lines ?? svcLogs.length} 行日志）
                      </div>
                    ) : (
                      <div className="space-y-3">
                        {svcErrorReport.clusters.map((cl, idx) => (
                          <SpotlightSurface
                            key={idx}
                            className="rounded-xl border border-rose-500/25 border-l-2 border-l-rose-500 bg-[var(--bg-surface-solid)] p-3 space-y-1.5"
                          >
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[12px] font-semibold text-rose-400 truncate">{cl.signature}</span>
                              <div className="flex items-center gap-1.5 shrink-0 text-[11px]">
                                {cl.trace_id && (
                                  <span className="px-1.5 py-0.2 rounded bg-sky-500/12 text-sky-400">
                                    trace={cl.trace_id}
                                  </span>
                                )}
                                <span className="px-1.5 py-0.2 rounded bg-rose-500/15 text-rose-400 font-semibold">
                                  ×{cl.count}
                                </span>
                                <span className="text-[var(--text-muted)]">{cl.last_ts}</span>
                              </div>
                            </div>
                            <pre className="text-[11.5px] leading-relaxed text-[var(--text-sub)] whitespace-pre-wrap break-all select-text">
                              {cl.context.join('\n')}
                            </pre>
                          </SpotlightSurface>
                        ))}
                      </div>
                    )
                  ) : svcLogs.length === 0 ? (
                    <div className="text-[var(--text-muted)] py-12 text-center">
                      {svcLogMode === 'error' ? '暂无错误日志' : '暂无日志输出'}
                    </div>
                  ) : (
                    svcLogs.map((line, idx) => {
                      const lvl = line.level || (line.stream === 'stderr' ? 'warn' : 'info');
                      const tone =
                        lvl === 'error'
                          ? 'text-rose-400'
                          : lvl === 'warn'
                          ? 'text-amber-400'
                          : 'text-[var(--text-main)]';
                      return (
                        <div key={`${line.ts}-${idx}`} className={`leading-relaxed break-all flex items-start gap-2 ${tone}`}>
                          <span className="text-[var(--text-muted)] select-none shrink-0">{line.ts || ''}</span>
                          <span
                            className={`text-[10px] px-1 py-0.2 rounded uppercase shrink-0 mt-0.5 ${
                              lvl === 'error'
                                ? 'bg-rose-500/15 text-rose-400'
                                : lvl === 'warn'
                                ? 'bg-amber-500/15 text-amber-400'
                                : 'bg-[var(--bg-elevated)] text-[var(--text-muted)]'
                            }`}
                          >
                            {lvl.slice(0, 3)}
                          </span>
                          {line.trace_id && (
                            <span className="text-[10px] px-1 py-0.2 rounded bg-sky-500/12 text-sky-400 shrink-0 mt-0.5">
                              {line.trace_id}
                            </span>
                          )}
                          <span className="min-w-0 flex-1 select-text">{line.text}</span>
                        </div>
                      );
                    })
                  )}
                </div>
              </div>
            </div>
          )}

          {view === 'vars' && (
            <div className="space-y-4">
              {refTokens.length > 0 && (
                <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] overflow-hidden">
                  <button
                    type="button"
                    onClick={() => setShowRefTokens((v) => !v)}
                    className="w-full px-4 py-2.5 flex items-center justify-between gap-2 text-left hover:bg-[var(--bg-hover)]/60 transition-colors cursor-pointer"
                  >
                    <div className="flex items-center gap-2 text-[13px]">
                      {showRefTokens ? (
                        <ChevronDown className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                      ) : (
                        <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                      )}
                      <span className="font-medium text-[var(--text-main)]">可用引用占位符</span>
                      <span className="font-mono-num text-[11.5px] text-[var(--text-muted)]">{refTokens.length}</span>
                    </div>
                    <span className="font-code text-[11.5px] text-[var(--text-muted)]">
                      {showRefTokens ? '收起' : '展开复制 ${...}'}
                    </span>
                  </button>
                  {showRefTokens && (
                    <div className="px-4 pb-3.5 pt-1 border-t border-[var(--border-subtle)]/70 flex flex-wrap gap-1.5">
                      {refTokens.map((t) => (
                        <AppTooltip key={t.token} content={`${t.target_alias} → ${t.preview_value}（点击复制）`}>
                          <button
                            type="button"
                            onClick={() => {
                              navigator.clipboard.writeText(t.token);
                              setCopiedKey(t.token);
                              setTimeout(() => setCopiedKey((cur) => (cur === t.token ? '' : cur)), 1500);
                              toast(`已复制 ${t.token}`);
                            }}
                            className="h-[26px] px-2 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-subtle)]/60 font-code text-[11.5px] text-[var(--text-main)] inline-flex items-center gap-1.5 cursor-pointer"
                          >
                            <span>{t.token}</span>
                            <span className="text-[var(--text-muted)] max-w-[160px] truncate">{t.preview_value}</span>
                            <MorphCopyIcon copied={copiedKey === t.token} className="w-3 h-3 text-[var(--text-muted)]" checkClassName="text-emerald-500" />
                          </button>
                        </AppTooltip>
                      ))}
                    </div>
                  )}
                </div>
              )}

              {primaryWs ? (
                <EnvPage
                  workspaceId={primaryWs.id}
                  workspaceName={currentEnv.name}
                  fixedEnvName={boundEnvGroup}
                  onCountChange={setEnvVarCount}
                />
              ) : (
                <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] p-8 text-center text-[13px] text-[var(--text-muted)]">
                  请先关联代码库
                </div>
              )}
            </div>
          )}
        </>
      )}

      <EnvironmentDialogs
        currentEnv={currentEnv}
        environments={environments}
        workspaces={workspaces}
        databases={databases}
        servers={servers}
        searchEngines={searchEngines}
        services={services}
        toolchains={toolchains}
        primaryWs={primaryWs}
        envModalMode={envModalMode}
        setEnvModalMode={setEnvModalMode}
        envForm={envForm}
        setEnvForm={setEnvForm}
        onSaveEnvironment={handleSaveEnvironment}
        showBranchModal={showBranchModal}
        setShowBranchModal={setShowBranchModal}
        branchForm={branchForm}
        setBranchForm={setBranchForm}
        onCreateBranchEnv={handleCreateBranchEnv}
        showMountModal={showMountModal}
        setShowMountModal={setShowMountModal}
        editingMountId={editingMountId}
        mountForm={mountForm}
        setMountForm={setMountForm}
        onSaveMount={handleSaveMount}
        showSvcModal={showSvcModal}
        setShowSvcModal={setShowSvcModal}
        svcForm={svcForm}
        setSvcForm={setSvcForm}
        onSaveService={handleSaveService}
        showCompare={showCompare}
        setShowCompare={setShowCompare}
        cmpSlugA={cmpSlugA}
        setCmpSlugA={setCmpSlugA}
        cmpSlugB={cmpSlugB}
        setCmpSlugB={setCmpSlugB}
        cmpData={cmpData}
        loadingCmp={loadingCmp}
      />

      <PortRadarModal open={showPortRadar} onClose={() => setShowPortRadar(false)} />

      <BundleTransferModal
        open={showBundleModal}
        workspaceId={primaryWs?.id || ''}
        workspaceName={primaryWs?.name || ''}
        envSlug={currentEnv?.slug || ''}
        onImported={() => {
          void loadAll();
          void loadEnvRuntimeDetails();
        }}
        onOpenVars={() => {
          setShowBundleModal(false);
          setView('vars');
        }}
        onClose={() => setShowBundleModal(false)}
      />
    </div>
  );
}
