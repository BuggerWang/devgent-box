import { useEffect, useMemo, useRef, useState } from 'react';
import {
  BookOpen,
  Box,
  Check,
  CheckCircle2,
  ClipboardList,
  Copy,
  Cpu,
  Database,
  FolderGit2,
  GitBranch,
  Layers,
  Link2,
  ListChecks,
  Network,
  Pencil,
  Pin,
  Play,
  Plus,
  RefreshCw,
  Search,
  Server,
  Settings2,
  Sparkles,
  Square,
  Star,
  Terminal,
  Zap,
} from 'lucide-react';
import {
  api,
  type AISettings,
  type BranchListResult,
  type CodeGraphOverview,
  type DatabaseConfig,
  type ProjectHandoff,
  type ProjectPlan,
  type ProjectProfile,
  type ProjectRunbook,
  type ProjectService,
  type SearchEngine,
  type ServiceLogLine,
  type SSHHost,
  type Workspace,
  type WorkspaceBinding,
} from '../lib/api';
import {
  AetherSelect,
  AetherSwitch,
  AppTooltip,
  CenterModal,
  ConfirmAction,
  GlassCard,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  useToast,
} from '../components/Primitives';
import { GitBranchSwitcher } from '../components/GitBranchSwitcher';
import {
  DatabaseTargetPicker,
  LocalSubdirPicker,
  RedisPrefixPicker,
  RemoteContainerPicker,
  RemoteDirPicker,
  SearchIndexPicker,
} from '../components/ResourcePickers';
import { EnvPage } from './EnvPage';
import { CodePage, type CodeTab, type HistoryMode } from './CodePage';
import { ProjectPlansTab } from '../components/ProjectPlansTab';

const RUNBOOK_CATEGORIES = [
  { value: 'build', label: '构建与测试' },
  { value: 'debug', label: '排错指引' },
  { value: 'database', label: '数据与检索口径' },
  { value: 'guardrail', label: '红线与禁忌' },
  { value: 'architecture', label: '架构说明' },
];

export type ProjectSubTab = 'profile' | 'bindings' | 'services' | 'plans' | 'runbooks' | 'handoffs' | 'env' | 'code';

export function ProjectsPage({
  workspaces,
  activeWorkspace,
  initialSubTab = 'profile',
  onSelectWorkspace,
  onOpenCreateWorkspace,
  onWorkspacesChanged,
  onNavigate,
}: {
  workspaces: Workspace[];
  activeWorkspace: Workspace | null;
  initialSubTab?: ProjectSubTab;
  onSelectWorkspace: (id: string) => void;
  onOpenCreateWorkspace: () => void;
  onWorkspacesChanged: () => void;
  onNavigate: (tab: string) => void;
}) {
  const toast = useToast();
  const [subTab, setSubTab] = useState<ProjectSubTab>(initialSubTab);

  useEffect(() => {
    setSubTab(initialSubTab);
  }, [initialSubTab]);

  // Auto-profile, Git Branch & AI Intelligence
  const [profile, setProfile] = useState<ProjectProfile | null>(null);
  const [branchData, setBranchData] = useState<BranchListResult | null>(null);
  const [branchVersion, setBranchVersion] = useState(0);
  const [loadingProfile, setLoadingProfile] = useState(false);
  const [aiSettings, setAiSettings] = useState<AISettings | null>(null);
  const [aiModalOpen, setAiModalOpen] = useState(false);
  const [aiForm, setAiForm] = useState({ base_url: '', model: '', api_key: '' });
  const [aiAnalyzing, setAiAnalyzing] = useState(false);
  const [aiSaving, setAiSaving] = useState(false);

  // Bindings (multi-asset support: batch add + single edit)
  const [bindings, setBindings] = useState<WorkspaceBinding[]>([]);
  const [allDBs, setAllDBs] = useState<DatabaseConfig[]>([]);
  const [allServers, setAllServers] = useState<SSHHost[]>([]);
  const [allSearch, setAllSearch] = useState<SearchEngine[]>([]);
  const [showBindModal, setShowBindModal] = useState(false);
  const [editingBinding, setEditingBinding] = useState<WorkspaceBinding | null>(null);
  const [bindType, setBindType] = useState<'database' | 'search' | 'ssh'>('database');
  const [selectedResourceIds, setSelectedResourceIds] = useState<string[]>([]);
  const [bindIsDefault, setBindIsDefault] = useState(false);
  const [bindSchema, setBindSchema] = useState('');
  const [bindKeyPrefix, setBindKeyPrefix] = useState('');
  const [bindContainers, setBindContainers] = useState('');
  const [bindLogPaths, setBindLogPaths] = useState('');
  const [bindNote, setBindNote] = useState('');
  const [savingBinding, setSavingBinding] = useState(false);

  // Runbooks
  const [runbooks, setRunbooks] = useState<ProjectRunbook[]>([]);
  const [showRBModal, setShowRBModal] = useState(false);
  const [rbForm, setRbForm] = useState<{
    id: string;
    title: string;
    category: ProjectRunbook['category'];
    content: string;
    pinned: boolean;
  }>({ id: '', title: '', category: 'debug', content: '', pinned: true });

  // Cross-Agent Handoffs (Scratchpad)
  const [handoffs, setHandoffs] = useState<ProjectHandoff[]>([]);
  const [plans, setPlans] = useState<ProjectPlan[]>([]);
  const [cgOverview, setCgOverview] = useState<CodeGraphOverview | null>(null);
  const [codeInitialTab, setCodeInitialTab] = useState<CodeTab>('graph');
  const [codeInitialHistoryMode, setCodeInitialHistoryMode] = useState<HistoryMode>('commits');
  const [handoffBranchOnly, setHandoffBranchOnly] = useState(true);
  const [handoffShowResolved, setHandoffShowResolved] = useState(false);
  const [showHandoffModal, setShowHandoffModal] = useState(false);
  const [handoffForm, setHandoffForm] = useState<{
    id: string;
    title: string;
    branch: string;
    summary: string;
    status: 'open' | 'resolved';
  }>({ id: '', title: '', branch: '', summary: '', status: 'open' });

  // Local Service Runner
  const [services, setServices] = useState<ProjectService[]>([]);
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

  const loadWorkspaceAll = async (wsId: string) => {
    setLoadingProfile(true);
    try {
      const [prof, binds, dbs, srvs, srchs, rbs, svcs, branches, hnds, plns, cgOv] = await Promise.all([
        api.projectProfile(wsId),
        api.listBindings(wsId),
        api.listAllDatabases(),
        api.listAllServers(),
        api.listSearchEngines(),
        api.listRunbooks(wsId),
        api.listServices(wsId),
        api.scmBranches(wsId).catch(() => null),
        api.listHandoffs(wsId, '', true).catch(() => []),
        api.listPlans(wsId).catch(() => []),
        api.codeGraphOverview(wsId, false).catch(() => null),
      ]);
      setProfile(prof);
      setBindings(binds);
      setAllDBs(dbs);
      setAllServers(srvs);
      setAllSearch(srchs);
      setRunbooks(rbs);
      setServices(svcs);
      setBranchData(branches);
      setHandoffs(hnds);
      setPlans(plns);
      setCgOverview(cgOv);
      if (svcs.length > 0 && (!activeSvcId || !svcs.some((x) => x.id === activeSvcId))) {
        setActiveSvcId(svcs[0].id);
      }
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setLoadingProfile(false);
    }
  };

  useEffect(() => {
    api
      .getAISettings()
      .then((s) => {
        setAiSettings(s);
        setAiForm({ base_url: s.base_url || '', model: s.model || '', api_key: '' });
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    if (activeWorkspace) {
      loadWorkspaceAll(activeWorkspace.id);
    }
  }, [activeWorkspace?.id]);

  // Poll active local service logs when on Services tab
  useEffect(() => {
    if (subTab !== 'services' || !activeSvcId) return;
    let alive = true;
    const pull = async () => {
      try {
        const res = await api.serviceLogs(activeSvcId, 240);
        if (!alive) return;
        setSvcLogs(res.lines ?? []);
        setServices((prev) => prev.map((s) => (s.id === activeSvcId ? { ...s, runtime: res.runtime } : s)));
      } catch {
        // ignore transient polling error
      }
    };
    pull();
    const timer = setInterval(pull, 2500);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  }, [subTab, activeSvcId]);

  const activeService = useMemo(
    () => services.find((s) => s.id === activeSvcId) ?? services[0] ?? null,
    [services, activeSvcId]
  );

  const dbBindings = bindings.filter((b) => b.resource_type === 'database');
  const searchBindings = bindings.filter((b) => b.resource_type === 'search');
  const sshBindings = bindings.filter((b) => b.resource_type === 'ssh');

  const hasDefaultFor = (type: 'database' | 'search' | 'ssh', resourceId?: string) => {
    if (type === 'database') {
      const target = allDBs.find((d) => d.id === resourceId);
      const isRedis = target?.kind === 'redis';
      return dbBindings.some((b) => (b.kind === 'redis') === isRedis && b.is_default);
    }
    if (type === 'search') return searchBindings.some((b) => b.is_default);
    return sshBindings.some((b) => b.is_default);
  };

  const openBindModal = (type: 'database' | 'search' | 'ssh') => {
    setEditingBinding(null);
    setBindType(type);
    const list = type === 'database' ? allDBs : type === 'search' ? allSearch : allServers;
    const boundIds = new Set(bindings.filter((b) => b.resource_type === type).map((b) => b.resource_id));
    const firstUnbound = list.find((item) => !boundIds.has(item.id));
    setSelectedResourceIds(firstUnbound ? [firstUnbound.id] : []);
    setBindIsDefault(firstUnbound ? !hasDefaultFor(type, firstUnbound.id) : false);
    setBindSchema('');
    setBindKeyPrefix('');
    setBindContainers('');
    setBindLogPaths('');
    setBindNote('');
    setShowBindModal(true);
  };

  const openEditBindingModal = (b: WorkspaceBinding) => {
    setEditingBinding(b);
    setBindType(b.resource_type);
    setSelectedResourceIds([b.resource_id]);
    setBindIsDefault(b.is_default);
    setBindSchema(b.default_schema || '');
    setBindKeyPrefix(b.key_prefix || '');
    setBindContainers((b.containers ?? []).join(', '));
    setBindLogPaths((b.log_paths ?? []).join(', '));
    setBindNote(b.note || '');
    setShowBindModal(true);
  };

  const toggleSelectResource = (id: string) => {
    setSelectedResourceIds((prev) => {
      const next = prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id];
      if (next.length === 1) {
        setBindIsDefault(!hasDefaultFor(bindType, next[0]));
      }
      return next;
    });
  };

  const quickToggleDefault = async (b: WorkspaceBinding) => {
    if (!activeWorkspace) return;
    try {
      await api.upsertBinding(activeWorkspace.id, {
        resource_type: b.resource_type,
        resource_id: b.resource_id,
        is_default: !b.is_default,
        default_schema: b.default_schema || '',
        key_prefix: b.key_prefix || '',
        containers: b.containers ?? [],
        log_paths: b.log_paths ?? [],
        note: b.note || '',
      });
      toast(!b.is_default ? `已将「${b.alias}」设为默认目标` : `已取消「${b.alias}」默认标记`);
      await loadWorkspaceAll(activeWorkspace.id);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleSaveBinding = async () => {
    if (!activeWorkspace) return;
    const ids = editingBinding ? [editingBinding.resource_id] : selectedResourceIds;
    if (ids.length === 0) {
      toast('请先勾选至少一项公共资产', 'err');
      return;
    }
    setSavingBinding(true);
    try {
      if (editingBinding || ids.length === 1) {
        await api.upsertBinding(activeWorkspace.id, {
          resource_type: bindType,
          resource_id: ids[0],
          is_default: bindIsDefault,
          default_schema: bindSchema.trim(),
          key_prefix: bindKeyPrefix.trim(),
          containers: bindContainers.split(',').map((x) => x.trim()).filter(Boolean),
          log_paths: bindLogPaths.split(',').map((x) => x.trim()).filter(Boolean),
          note: bindNote.trim(),
        });
        toast(editingBinding ? '已更新资产配置' : '已关联资产到当前项目');
      } else {
        // Batch bind multiple selected assets sequentially so default flags remain deterministic
        let sqlDefAssigned = dbBindings.some((b) => b.kind !== 'redis' && b.is_default);
        let redisDefAssigned = dbBindings.some((b) => b.kind === 'redis' && b.is_default);
        let otherDefAssigned =
          bindType === 'search' ? searchBindings.some((b) => b.is_default) : sshBindings.some((b) => b.is_default);

        for (const resId of ids) {
          let makeDefault = false;
          if (bindType === 'database') {
            const isRedis = allDBs.find((d) => d.id === resId)?.kind === 'redis';
            if (isRedis && !redisDefAssigned) {
              makeDefault = true;
              redisDefAssigned = true;
            } else if (!isRedis && !sqlDefAssigned) {
              makeDefault = true;
              sqlDefAssigned = true;
            }
          } else if (!otherDefAssigned) {
            makeDefault = true;
            otherDefAssigned = true;
          }
          await api.upsertBinding(activeWorkspace.id, {
            resource_type: bindType,
            resource_id: resId,
            is_default: makeDefault,
            default_schema: '',
            key_prefix: '',
            containers: [],
            log_paths: [],
            note: '',
          });
        }
        toast(`已批量关联 ${ids.length} 项资产`);
      }
      setShowBindModal(false);
      setEditingBinding(null);
      await loadWorkspaceAll(activeWorkspace.id);
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setSavingBinding(false);
    }
  };

  const openHandoffCount = useMemo(() => {
    const curBranch = branchData?.current || '';
    return handoffs.filter(
      (h) => h.status === 'open' && (!curBranch || !h.branch || h.branch === curBranch)
    ).length;
  }, [handoffs, branchData?.current]);

  const activePlanCount = useMemo(
    () => plans.filter((p) => p.status !== 'completed').length,
    [plans]
  );

  const runningServiceCount = useMemo(
    () => services.filter((s) => s.runtime?.status === 'running').length,
    [services]
  );

  const visibleHandoffs = useMemo(() => {
    const curBranch = branchData?.current || '';
    return handoffs.filter((h) => {
      if (!handoffShowResolved && h.status === 'resolved') return false;
      if (handoffBranchOnly && curBranch && h.branch && h.branch !== curBranch) return false;
      return true;
    });
  }, [handoffs, handoffBranchOnly, handoffShowResolved, branchData?.current]);

  const handleSaveHandoff = async () => {
    if (!activeWorkspace || !handoffForm.title.trim() || !handoffForm.summary.trim()) {
      toast('请填写标题和交接摘要', 'err');
      return;
    }
    try {
      await api.upsertHandoff(activeWorkspace.id, {
        id: handoffForm.id || undefined,
        title: handoffForm.title.trim(),
        branch: handoffForm.branch.trim(),
        summary: handoffForm.summary.trim(),
        status: handoffForm.status,
      });
      toast('便签已保存，接入的 Agent 实时可见');
      setShowHandoffModal(false);
      await loadWorkspaceAll(activeWorkspace.id);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleSaveRunbook = async () => {
    if (!activeWorkspace || !rbForm.title.trim() || !rbForm.content.trim()) {
      toast('请填写标题和内容', 'err');
      return;
    }
    try {
      await api.upsertRunbook(activeWorkspace.id, {
        id: rbForm.id || undefined,
        title: rbForm.title.trim(),
        category: rbForm.category,
        content: rbForm.content.trim(),
        pinned: rbForm.pinned,
      });
      toast('Runbook 已保存，所有接入 Agent 实时可见');
      setShowRBModal(false);
      await loadWorkspaceAll(activeWorkspace.id);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleSaveService = async () => {
    if (!activeWorkspace || !svcForm.name.trim() || !svcForm.command.trim()) {
      toast('请填写服务名和启动命令', 'err');
      return;
    }
    try {
      const saved = await api.upsertService(activeWorkspace.id, {
        id: svcForm.id || undefined,
        name: svcForm.name.trim(),
        command: svcForm.command.trim(),
        work_dir: svcForm.work_dir.trim(),
        env_name: svcForm.env_name.trim() || 'dev',
        port: Number(svcForm.port) || 0,
        note: svcForm.note.trim(),
      });
      toast('本地服务已保存');
      setShowSvcModal(false);
      await loadWorkspaceAll(activeWorkspace.id);
      setActiveSvcId(saved.id);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const quickAdoptScript = async (sc: ProjectProfile['scripts'][number]) => {
    if (!activeWorkspace) return;
    try {
      const saved = await api.upsertService(activeWorkspace.id, {
        name: sc.name,
        command: sc.command,
        work_dir: sc.work_dir || '',
        env_name: 'dev',
        port: sc.port || 0,
        note: `从 ${sc.source} 自动识别`,
      });
      toast(`已加入本地服务：${sc.name}`);
      await loadWorkspaceAll(activeWorkspace.id);
      setActiveSvcId(saved.id);
      setSubTab('services');
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const copyAgentAnalyzePrompt = async () => {
    if (!activeWorkspace) return;
    const prompt = [
      `请分析本地项目「${activeWorkspace.name}」（目录：${activeWorkspace.path}），梳理技术架构、核心模块、本地启动命令、构建/测试规范和开发注意事项。`,
      `分析完成后，请调用 Devgent Box 的 MCP 工具 \`project_save_analysis\`，将结果写回：`,
      `- cwd: "${activeWorkspace.path}"`,
      `- summary: 一句话核心摘要`,
      `- architecture: 模块职责与关键目录说明（Markdown）`,
      `- services: 可直接运行的本地开发服务列表（name, command, work_dir, env_name, port, note）`,
      `- runbooks: 团队共享构建/排错/红线 Runbook 列表（title, category, content, pinned）`,
      `注意：不要读取或回传 .env 中的真实密钥值。`,
    ].join('\n');
    try {
      await navigator.clipboard.writeText(prompt);
      toast('已复制 Agent 分析指令！粘贴给 Codex / Antigravity / Pi / Claude Code 即可零成本深度回写');
    } catch {
      toast('复制失败，请检查浏览器剪贴板权限', 'err');
    }
  };

  const handleSaveAISettings = async () => {
    setAiSaving(true);
    try {
      const saved = await api.saveAISettings({
        base_url: aiForm.base_url.trim(),
        model: aiForm.model.trim(),
        api_key: aiForm.api_key.trim() || undefined,
      });
      setAiSettings(saved);
      setAiForm({ base_url: saved.base_url || '', model: saved.model || '', api_key: '' });
      setAiModalOpen(false);
      toast('AI 接口配置已保存（密钥经密库加密）');
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setAiSaving(false);
    }
  };

  const handleRunAIAnalyze = async () => {
    if (!activeWorkspace) return;
    if (!aiSettings?.base_url) {
      toast('请先配置本地 Magpie 或任意 OpenAI 兼容接口', 'info');
      setAiModalOpen(true);
      return;
    }
    setAiAnalyzing(true);
    try {
      const res = await api.projectAIAnalyze(activeWorkspace.id);
      toast(`AI 深度识别完成：同步 ${res.added_services} 个本地服务、${res.added_runbooks} 条 Runbook`);
      await loadWorkspaceAll(activeWorkspace.id);
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setAiAnalyzing(false);
    }
  };

  const singleSelectedId = editingBinding ? editingBinding.resource_id : selectedResourceIds.length === 1 ? selectedResourceIds[0] : '';

  const selectedResourceForBind = useMemo(() => {
    if (!singleSelectedId) return null;
    if (bindType === 'database') return allDBs.find((d) => d.id === singleSelectedId) ?? null;
    if (bindType === 'search') return allSearch.find((s) => s.id === singleSelectedId) ?? null;
    return allServers.find((h) => h.id === singleSelectedId) ?? null;
  }, [bindType, singleSelectedId, allDBs, allSearch, allServers]);

  const boundIdMapForBindType = useMemo(() => {
    const m = new Map<string, WorkspaceBinding>();
    for (const b of bindings) {
      if (b.resource_type === bindType) m.set(b.resource_id, b);
    }
    return m;
  }, [bindings, bindType]);

  const handleBranchSwitched = async (res: BranchListResult) => {
    setBranchData(res);
    setBranchVersion((v) => v + 1);
    if (activeWorkspace) {
      api.projectProfile(activeWorkspace.id).then(setProfile).catch(() => {});
    }
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden">
      {/* Compact Top Project Switcher Strip */}
      <GlassCard className="shrink-0 px-4 py-3 flex items-center justify-between gap-3 flex-wrap">
        <div className="flex items-center gap-2 flex-wrap">
          {workspaces.map((w) => {
            const active = activeWorkspace?.id === w.id;
            return (
              <button
                key={w.id}
                type="button"
                onClick={() => onSelectWorkspace(w.id)}
                className={`px-3 py-1.5 rounded-xl border text-[13px] flex items-center gap-2 transition cursor-pointer ${
                  active
                    ? 'border-indigo-500/45 bg-indigo-500/12 text-[var(--text-main)] font-medium'
                    : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)]'
                }`}
              >
                <FolderGit2 className="w-3.5 h-3.5 text-indigo-400" />
                <span>{w.name}</span>
                {w.vcs_kind && w.vcs_kind !== 'none' && (
                  <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)]">
                    {w.vcs_kind}
                  </span>
                )}
              </button>
            );
          })}
          <button
            type="button"
            onClick={onOpenCreateWorkspace}
            className="px-3 py-1.5 rounded-xl border border-dashed border-[var(--border-bright)] hover:border-indigo-400 text-[13px] text-[var(--text-sub)] hover:text-indigo-400 flex items-center gap-1.5 transition cursor-pointer"
          >
            <Plus className="w-3.5 h-3.5" /> 新增项目
          </button>
        </div>

        {activeWorkspace && (
          <div className="flex items-center gap-2.5 flex-wrap">
            <GitBranchSwitcher
              workspaceId={activeWorkspace.id}
              data={branchData}
              onSwitched={handleBranchSwitched}
              onReload={async () => {
                const br = await api.scmBranches(activeWorkspace.id);
                setBranchData(br);
              }}
            />
            <span className="text-[12px] font-code text-[var(--text-muted)] truncate max-w-[260px]" title={activeWorkspace.path}>
              {activeWorkspace.path}
            </span>
            {workspaces.length > 1 && (
              <ConfirmAction
                onConfirm={async () => {
                  await api.deleteWorkspace(activeWorkspace.id);
                  toast('已移除项目工作区');
                  onWorkspacesChanged();
                }}
              />
            )}
          </div>
        )}
      </GlassCard>

      {!activeWorkspace ? (
        <GlassCard className="p-12 text-center space-y-4">
          <div className="text-[16px] font-semibold">尚未添加项目工作区</div>
          <PrimaryButton onClick={onOpenCreateWorkspace}>
            <Plus className="w-4 h-4" /> 选择本地项目文件夹
          </PrimaryButton>
        </GlassCard>
      ) : (
        <>
          {/* Segmented Project Control Tabs */}
          <div className="shrink-0 flex items-center justify-between gap-3 flex-wrap">
            <SegmentedTabs
              value={subTab}
              onChange={setSubTab}
              items={[
                { id: 'profile', label: '画像' },
                { id: 'plans', label: `规划 (${activePlanCount})` },
                { id: 'bindings', label: `资产 (${bindings.length})` },
                { id: 'services', label: `服务 (${services.length})` },
                { id: 'runbooks', label: `Runbook (${runbooks.length})` },
                { id: 'handoffs', label: `便签 (${openHandoffCount})` },
                { id: 'env', label: '密钥' },
                { id: 'code', label: '代码' },
              ]}
            />
          </div>

          {/* 1. Project Auto-Profile Tab */}
          {subTab === 'profile' && (
            <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
              <GlassCard className="p-5 flex items-center justify-between gap-4 flex-wrap">
                <div className="space-y-1 min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <Sparkles className="w-4 h-4 text-[var(--accent-primary)] shrink-0" />
                    <span className="text-[15px] font-semibold">{activeWorkspace.name}</span>
                  </div>
                  <div className="text-[13px] text-[var(--text-sub)]">{profile?.summary || '扫描中...'}</div>
                </div>
                <div className="flex items-center gap-2 flex-wrap">
                  <SecondaryButton onClick={() => loadWorkspaceAll(activeWorkspace.id)}>
                    <RefreshCw className={`w-3.5 h-3.5 ${loadingProfile ? 'animate-spin' : ''}`} /> 重扫
                  </SecondaryButton>
                  <SecondaryButton onClick={copyAgentAnalyzePrompt}>
                    <Copy className="w-3.5 h-3.5" /> Agent 分析
                  </SecondaryButton>
                  <SecondaryButton
                    onClick={() => {
                      setAiForm({
                        base_url: aiSettings?.base_url || '',
                        model: aiSettings?.model || '',
                        api_key: '',
                      });
                      setAiModalOpen(true);
                    }}
                  >
                    <Settings2 className="w-3.5 h-3.5" />
                    AI 配置
                    {aiSettings?.base_url && <span className="w-1.5 h-1.5 rounded-full bg-emerald-400" />}
                  </SecondaryButton>
                  <PrimaryButton onClick={handleRunAIAnalyze} disabled={aiAnalyzing}>
                    <Sparkles className={`w-3.5 h-3.5 ${aiAnalyzing ? 'animate-spin' : ''}`} />
                    {aiAnalyzing ? '识别中...' : 'AI 识别'}
                  </PrimaryButton>
                </div>
              </GlassCard>

              {/* Project Cockpit Quick-Jump Strip */}
              <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-3">
                <button
                  type="button"
                  onClick={() => {
                    setCodeInitialTab('history');
                    setCodeInitialHistoryMode((branchData?.dirty_files ?? 0) > 0 ? 'working' : 'commits');
                    setSubTab('code');
                  }}
                  className="text-left p-3.5 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)] transition cursor-pointer space-y-1"
                >
                  <div className="flex items-center justify-between text-[11.5px] text-[var(--text-muted)]">
                    <span>Git 工作区</span>
                    <GitBranch className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
                  </div>
                  <div className="font-code text-[13.5px] font-semibold text-[var(--text-main)] truncate">
                    {branchData?.current || '—'}
                  </div>
                  <div className="text-[11.5px] font-mono-num text-[var(--text-sub)]">
                    {(branchData?.dirty_files ?? 0) > 0 ? (
                      <span className="text-amber-500">{branchData?.dirty_files} 个未提交改动 →</span>
                    ) : (
                      '工作区干净'
                    )}
                  </div>
                </button>

                <button
                  type="button"
                  onClick={() => {
                    setCodeInitialTab('graph');
                    setSubTab('code');
                  }}
                  className="text-left p-3.5 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)] transition cursor-pointer space-y-1"
                >
                  <div className="flex items-center justify-between text-[11.5px] text-[var(--text-muted)]">
                    <span>代码图谱</span>
                    <Network className="w-3.5 h-3.5 text-indigo-400" />
                  </div>
                  <div className="font-mono-num text-[15px] font-semibold text-[var(--text-main)]">
                    {cgOverview?.indexed_files ?? 0} <span className="text-[11.5px] font-normal text-[var(--text-muted)]">文件</span>
                  </div>
                  <div className="text-[11.5px] font-mono-num text-[var(--text-sub)]">
                    {cgOverview?.indexed_files ? `${cgOverview.total_symbols} 符号 · ${cgOverview.modules.length} 模块` : '点击建立多语言索引 →'}
                  </div>
                </button>

                <button
                  type="button"
                  onClick={() => setSubTab('plans')}
                  className="text-left p-3.5 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)] transition cursor-pointer space-y-1"
                >
                  <div className="flex items-center justify-between text-[11.5px] text-[var(--text-muted)]">
                    <span>开发规划</span>
                    <ListChecks className="w-3.5 h-3.5 text-emerald-500" />
                  </div>
                  <div className="font-mono-num text-[15px] font-semibold text-[var(--text-main)]">
                    {activePlanCount} <span className="text-[11.5px] font-normal text-[var(--text-muted)]">待推进</span>
                  </div>
                  <div className="text-[11.5px] font-mono-num text-[var(--text-sub)]">
                    共 {plans.length} 份实施文档
                  </div>
                </button>

                <button
                  type="button"
                  onClick={() => setSubTab('bindings')}
                  className="text-left p-3.5 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)] transition cursor-pointer space-y-1"
                >
                  <div className="flex items-center justify-between text-[11.5px] text-[var(--text-muted)]">
                    <span>关联资产</span>
                    <Link2 className="w-3.5 h-3.5 text-sky-400" />
                  </div>
                  <div className="font-mono-num text-[15px] font-semibold text-[var(--text-main)]">
                    {bindings.length} <span className="text-[11.5px] font-normal text-[var(--text-muted)]">项</span>
                  </div>
                  <div className="text-[11.5px] font-mono-num text-[var(--text-sub)]">
                    DB {dbBindings.length} · 检索 {searchBindings.length} · SSH {sshBindings.length}
                  </div>
                </button>

                <button
                  type="button"
                  onClick={() => setSubTab(runningServiceCount > 0 ? 'services' : 'handoffs')}
                  className="text-left p-3.5 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)] transition cursor-pointer space-y-1"
                >
                  <div className="flex items-center justify-between text-[11.5px] text-[var(--text-muted)]">
                    <span>运行与交接</span>
                    <Terminal className="w-3.5 h-3.5 text-amber-500" />
                  </div>
                  <div className="font-mono-num text-[15px] font-semibold text-[var(--text-main)]">
                    {runningServiceCount} <span className="text-[11.5px] font-normal text-[var(--text-muted)]">运行中</span>
                  </div>
                  <div className="text-[11.5px] font-mono-num text-[var(--text-sub)]">
                    {openHandoffCount} 条未归档便签
                  </div>
                </button>
              </div>

              {/* CodeGraph Live Architecture Snapshot (when indexed) */}
              {cgOverview && cgOverview.modules.length > 0 && (
                <GlassCard className="p-4 space-y-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 text-[13.5px] font-semibold">
                      <Layers className="w-4 h-4 text-[var(--accent-primary)]" />
                      代码架构模块快照
                    </div>
                    <button
                      type="button"
                      onClick={() => {
                        setCodeInitialTab('graph');
                        setSubTab('code');
                      }}
                      className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                    >
                      打开完整图谱与检索 →
                    </button>
                  </div>
                  <div className="flex flex-wrap gap-2">
                    {cgOverview.modules.slice(0, 10).map((m) => (
                      <button
                        key={m.name}
                        type="button"
                        onClick={() => {
                          setCodeInitialTab('graph');
                          setSubTab('code');
                        }}
                        className="px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-base)]/40 hover:border-[var(--border-bright)] text-left transition cursor-pointer flex items-center gap-2"
                      >
                        <span className="font-code text-[12px] font-medium text-[var(--text-main)]">{m.name}</span>
                        <span className="font-mono-num text-[11px] text-[var(--text-muted)]">
                          {m.files}f · {m.symbols}s
                        </span>
                      </button>
                    ))}
                  </div>
                </GlassCard>
              )}

              {(profile?.ai_summary || profile?.ai_architecture) && (
                <GlassCard className="p-5 space-y-3 border-[var(--accent-primary)]/25">
                  <div className="flex items-center justify-between gap-2 flex-wrap">
                    <div className="flex items-center gap-2">
                      <Sparkles className="w-4 h-4 text-[var(--accent-primary)]" />
                      <span className="text-[14px] font-semibold">AI 架构解读</span>
                      <span className="text-[11px] font-mono-num px-2 py-0.5 rounded-full bg-[var(--accent-soft)] text-[var(--accent-primary)]">
                        {profile.ai_source?.startsWith('agent:')
                          ? `Agent · ${profile.ai_source.slice(6)}`
                          : profile.ai_source?.startsWith('ai:')
                          ? profile.ai_source.slice(3)
                          : 'AI'}
                      </span>
                    </div>
                    {profile.ai_updated_at && (
                      <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">
                        更新于 {profile.ai_updated_at.slice(0, 16).replace('T', ' ')}
                      </span>
                    )}
                  </div>
                  {profile.ai_summary && (
                    <div className="text-[13.5px] font-medium text-[var(--text-main)] leading-relaxed">
                      {profile.ai_summary}
                    </div>
                  )}
                  {profile.ai_architecture && (
                    <pre className="text-[12.5px] font-mono-num text-[var(--text-sub)] whitespace-pre-wrap leading-relaxed bg-[var(--bg-elevated)]/45 p-3.5 rounded-xl border border-[var(--border-subtle)]/70 max-h-60 overflow-y-auto">
                      {profile.ai_architecture}
                    </pre>
                  )}
                </GlassCard>
              )}

              <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
                <GlassCard className="lg:col-span-5 p-5 space-y-4">
                  <div className="text-[13.5px] font-semibold flex items-center gap-2">
                    <Cpu className="w-4 h-4 text-sky-400" /> 技术栈与关键配置
                  </div>
                  <div className="space-y-3 text-[13px]">
                    <div>
                      <div className="text-[11.5px] text-[var(--text-muted)] mb-1.5">语言 / 框架 / 包管理</div>
                      <div className="flex flex-wrap gap-1.5">
                        {(profile?.languages ?? []).map((l) => (
                          <span key={l} className="px-2.5 py-0.5 rounded-lg bg-indigo-500/12 text-indigo-400 font-mono-num text-[12px]">{l}</span>
                        ))}
                        {(profile?.frameworks ?? []).map((f) => (
                          <span key={f} className="px-2.5 py-0.5 rounded-lg bg-sky-500/12 text-sky-400 font-mono-num text-[12px]">{f}</span>
                        ))}
                        {(profile?.package_managers ?? []).map((pm) => (
                          <span key={pm} className="px-2.5 py-0.5 rounded-lg bg-[var(--bg-elevated)] text-[var(--text-sub)] font-mono-num text-[12px]">{pm}</span>
                        ))}
                        {!(profile?.languages?.length) && <span className="text-[var(--text-muted)]">未识别到标准构建清单</span>}
                      </div>
                    </div>

                    <div>
                      <div className="text-[11.5px] text-[var(--text-muted)] mb-1.5">已识别关键清单文件</div>
                      <div className="flex flex-wrap gap-1.5">
                        {(profile?.key_files ?? []).map((kf) => (
                          <span key={kf} className="px-2 py-0.5 rounded border border-[var(--border-subtle)] font-mono-num text-[12px] text-[var(--text-sub)]">
                            {kf}
                          </span>
                        ))}
                      </div>
                    </div>

                    {(profile?.compose_services?.length ?? 0) > 0 && (
                      <div>
                        <div className="text-[11.5px] text-[var(--text-muted)] mb-1.5">Docker Compose 服务拓扑</div>
                        <div className="space-y-1.5">
                          {profile!.compose_services.map((cs) => (
                            <div key={cs.name} className="px-3 py-2 rounded-xl border border-[var(--border-subtle)] flex items-center justify-between text-[12.5px] font-mono-num">
                              <span className="font-medium text-[var(--text-main)]">{cs.name}</span>
                              <span className="text-[var(--text-muted)]">{cs.image || (cs.ports ?? []).join(', ') || '—'}</span>
                            </div>
                          ))}
                        </div>
                      </div>
                    )}

                    {(profile?.env_example_keys?.length ?? 0) > 0 && (
                      <div>
                        <div className="text-[11.5px] text-[var(--text-muted)] mb-1.5">
                          .env.example 变量键 ({profile!.env_example_keys.length})
                        </div>
                        <div className="flex flex-wrap gap-1.5 max-h-28 overflow-y-auto">
                          {profile!.env_example_keys.map((k) => (
                            <span key={k} className="px-2 py-0.5 rounded bg-amber-500/10 text-amber-400 font-mono-num text-[11.5px]">
                              {k}
                            </span>
                          ))}
                        </div>
                      </div>
                    )}
                  </div>
                </GlassCard>

                <GlassCard className="lg:col-span-7 p-5 space-y-3">
                  <div className="flex items-center justify-between">
                    <div className="text-[13.5px] font-semibold flex items-center gap-2">
                      <Zap className="w-4 h-4 text-emerald-400" /> 启动入口
                    </div>
                  </div>
                  {(profile?.scripts?.length ?? 0) === 0 ? (
                    <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">
                      未识别到启动脚本
                    </div>
                  ) : (
                    <div className="space-y-2">
                      {profile!.scripts.map((sc, i) => (
                        <div
                          key={`${sc.name}-${i}`}
                          className="p-3 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] flex items-center justify-between gap-3 transition"
                        >
                          <div className="min-w-0">
                            <div className="flex items-center gap-2">
                              <span className="text-[13.5px] font-semibold">{sc.name}</span>
                              <span className="text-[11px] font-mono-num px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)]">
                                {sc.source}
                              </span>
                              {sc.port ? (
                                <span className="text-[11px] font-mono-num text-emerald-400">:{sc.port}</span>
                              ) : null}
                            </div>
                            <div className="text-[12.5px] font-mono-num text-[var(--text-sub)] mt-0.5 truncate">
                              {sc.work_dir ? `(${sc.work_dir}) ` : ''}{sc.command}
                            </div>
                          </div>
                          <SecondaryButton onClick={() => quickAdoptScript(sc)} className="shrink-0">
                            <Plus className="w-3.5 h-3.5" /> 加入服务
                          </SecondaryButton>
                        </div>
                      ))}
                    </div>
                  )}
                </GlassCard>
              </div>
            </div>
          )}

          {/* 2. Bound Public Assets Tab (Multi-asset DB / ES & Solr / SSH) */}
          {subTab === 'bindings' && (
            <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
              <GlassCard className="px-4 py-3 flex items-center justify-between gap-3 flex-wrap">
                <div className="text-[14px] font-semibold">关联资产</div>
                <div className="flex items-center gap-2 flex-wrap">
                  <SecondaryButton onClick={() => openBindModal('database')}>
                    <Plus className="w-3.5 h-3.5 text-sky-400" /> 数据库 / Redis
                  </SecondaryButton>
                  <SecondaryButton onClick={() => openBindModal('search')}>
                    <Plus className="w-3.5 h-3.5 text-violet-400" /> ES / Solr
                  </SecondaryButton>
                  <SecondaryButton onClick={() => openBindModal('ssh')}>
                    <Plus className="w-3.5 h-3.5 text-emerald-400" /> 服务器
                  </SecondaryButton>
                </div>
              </GlassCard>

              <div className="grid grid-cols-1 xl:grid-cols-3 gap-4">
                {/* DBs */}
                <GlassCard className="p-5 space-y-3">
                  <div className="flex items-center justify-between gap-2">
                    <div className="text-[14px] font-semibold flex items-center gap-2">
                      <Database className="w-4 h-4 text-sky-400" /> 数据与缓存 ({dbBindings.length})
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => openBindModal('database')}
                        className="px-2 py-0.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1 cursor-pointer transition"
                      >
                        <Plus className="w-3 h-3" /> 添加
                      </button>
                      <button type="button" onClick={() => onNavigate('data')} className="text-[12px] text-[var(--accent-cyan)] hover:underline cursor-pointer">
                        公共池 →
                      </button>
                    </div>
                  </div>
                  {dbBindings.length === 0 ? (
                    <div className="py-6 text-center text-[12.5px] text-[var(--text-muted)]">暂未关联数据库 / Redis</div>
                  ) : (
                    dbBindings.map((b) => (
                      <div key={b.id} className="p-3 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] transition space-y-1">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <AppTooltip content={b.is_default ? '当前默认目标（点击取消）' : '设为默认目标'}>
                              <button
                                type="button"
                                onClick={() => quickToggleDefault(b)}
                                className="p-0.5 rounded hover:bg-amber-500/10 cursor-pointer shrink-0 transition"
                              >
                                <Star
                                  className={`w-3.5 h-3.5 ${
                                    b.is_default
                                      ? 'text-amber-400 fill-amber-400'
                                      : 'text-[var(--text-muted)]/45 hover:text-amber-400'
                                  }`}
                                />
                              </button>
                            </AppTooltip>
                            <span className="font-medium text-[13.5px] truncate">{b.alias}</span>
                            <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-sky-500/12 text-sky-400 shrink-0">{b.kind}</span>
                          </div>
                          <div className="flex items-center gap-0.5 shrink-0">
                            <AppTooltip content="编辑配置">
                              <button
                                type="button"
                                onClick={() => openEditBindingModal(b)}
                                className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] cursor-pointer transition"
                              >
                                <Pencil className="w-3.5 h-3.5" />
                              </button>
                            </AppTooltip>
                            <ConfirmAction
                              onConfirm={async () => {
                                await api.deleteBinding(b.id);
                                toast('已解除关联');
                                await loadWorkspaceAll(activeWorkspace.id);
                              }}
                            />
                          </div>
                        </div>
                        {b.host && <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{b.host}{b.port ? `:${b.port}` : ''}</div>}
                        {b.default_schema && <div className="text-[12px] font-code text-[var(--text-sub)]">默认 Schema: {b.default_schema}</div>}
                        {b.key_prefix && <div className="text-[12px] font-code text-[var(--text-sub)]">Key 前缀: {b.key_prefix}</div>}
                        {b.note && <div className="text-[12px] text-[var(--text-muted)]">{b.note}</div>}
                      </div>
                    ))
                  )}
                </GlassCard>

                {/* Search Engines */}
                <GlassCard className="p-5 space-y-3">
                  <div className="flex items-center justify-between gap-2">
                    <div className="text-[14px] font-semibold flex items-center gap-2">
                      <Search className="w-4 h-4 text-violet-400" /> ES / Solr 检索 ({searchBindings.length})
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => openBindModal('search')}
                        className="px-2 py-0.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1 cursor-pointer transition"
                      >
                        <Plus className="w-3 h-3" /> 添加
                      </button>
                      <button type="button" onClick={() => onNavigate('search')} className="text-[12px] text-violet-400 hover:underline cursor-pointer">
                        公共池 →
                      </button>
                    </div>
                  </div>
                  {searchBindings.length === 0 ? (
                    <div className="py-6 text-center text-[12.5px] text-[var(--text-muted)]">暂未关联 ES / Solr 集群</div>
                  ) : (
                    searchBindings.map((b) => (
                      <div key={b.id} className="p-3 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] transition space-y-1">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <AppTooltip content={b.is_default ? '当前默认目标（点击取消）' : '设为默认目标'}>
                              <button
                                type="button"
                                onClick={() => quickToggleDefault(b)}
                                className="p-0.5 rounded hover:bg-amber-500/10 cursor-pointer shrink-0 transition"
                              >
                                <Star
                                  className={`w-3.5 h-3.5 ${
                                    b.is_default
                                      ? 'text-amber-400 fill-amber-400'
                                      : 'text-[var(--text-muted)]/45 hover:text-amber-400'
                                  }`}
                                />
                              </button>
                            </AppTooltip>
                            <span className="font-medium text-[13.5px] truncate">{b.alias}</span>
                            <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-violet-500/12 text-violet-400 shrink-0">
                              {b.kind === 'solr' ? 'SOLR' : 'ES'}
                            </span>
                          </div>
                          <div className="flex items-center gap-0.5 shrink-0">
                            <AppTooltip content="编辑配置">
                              <button
                                type="button"
                                onClick={() => openEditBindingModal(b)}
                                className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] cursor-pointer transition"
                              >
                                <Pencil className="w-3.5 h-3.5" />
                              </button>
                            </AppTooltip>
                            <ConfirmAction
                              onConfirm={async () => {
                                await api.deleteBinding(b.id);
                                toast('已解除关联');
                                await loadWorkspaceAll(activeWorkspace.id);
                              }}
                            />
                          </div>
                        </div>
                        {b.host && <div className="text-[12px] font-code text-[var(--text-muted)] truncate">{b.host}</div>}
                        {b.default_schema && <div className="text-[12px] font-code text-[var(--text-sub)]">默认索引/Core: {b.default_schema}</div>}
                        {b.note && <div className="text-[12px] text-[var(--text-muted)]">{b.note}</div>}
                      </div>
                    ))
                  )}
                </GlassCard>

                {/* SSH */}
                <GlassCard className="p-5 space-y-3">
                  <div className="flex items-center justify-between gap-2">
                    <div className="text-[14px] font-semibold flex items-center gap-2">
                      <Server className="w-4 h-4 text-emerald-400" /> 服务器与容器 ({sshBindings.length})
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => openBindModal('ssh')}
                        className="px-2 py-0.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1 cursor-pointer transition"
                      >
                        <Plus className="w-3 h-3" /> 添加
                      </button>
                      <button type="button" onClick={() => onNavigate('servers')} className="text-[12px] text-emerald-400 hover:underline cursor-pointer">
                        公共池 →
                      </button>
                    </div>
                  </div>
                  {sshBindings.length === 0 ? (
                    <div className="py-6 text-center text-[12.5px] text-[var(--text-muted)]">暂未关联 SSH 服务器</div>
                  ) : (
                    sshBindings.map((b) => (
                      <div key={b.id} className="p-3 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] transition space-y-1">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5 min-w-0">
                            <AppTooltip content={b.is_default ? '当前默认目标（点击取消）' : '设为默认目标'}>
                              <button
                                type="button"
                                onClick={() => quickToggleDefault(b)}
                                className="p-0.5 rounded hover:bg-amber-500/10 cursor-pointer shrink-0 transition"
                              >
                                <Star
                                  className={`w-3.5 h-3.5 ${
                                    b.is_default
                                      ? 'text-amber-400 fill-amber-400'
                                      : 'text-[var(--text-muted)]/45 hover:text-amber-400'
                                  }`}
                                />
                              </button>
                            </AppTooltip>
                            <span className="font-medium text-[13.5px] truncate">{b.alias}</span>
                            <span className="text-[11.5px] font-code text-[var(--text-muted)] truncate">{b.host}</span>
                          </div>
                          <div className="flex items-center gap-0.5 shrink-0">
                            <AppTooltip content="编辑配置">
                              <button
                                type="button"
                                onClick={() => openEditBindingModal(b)}
                                className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] cursor-pointer transition"
                              >
                                <Pencil className="w-3.5 h-3.5" />
                              </button>
                            </AppTooltip>
                            <ConfirmAction
                              onConfirm={async () => {
                                await api.deleteBinding(b.id);
                                toast('已解除关联');
                                await loadWorkspaceAll(activeWorkspace.id);
                              }}
                            />
                          </div>
                        </div>
                        {b.containers?.length > 0 && (
                          <div className="text-[12px] font-code text-[var(--text-sub)]">容器: {b.containers.join(', ')}</div>
                        )}
                        {b.log_paths?.length > 0 && (
                          <div className="text-[12px] font-code text-[var(--text-sub)]">日志: {b.log_paths.join(', ')}</div>
                        )}
                        {b.note && <div className="text-[12px] text-[var(--text-muted)]">{b.note}</div>}
                      </div>
                    ))
                  )}
                </GlassCard>
              </div>
            </div>
          )}

          {/* 3. Local Service Runner Tab (.env memory injection + scrubbed logs for Agents) */}
          {subTab === 'services' && (
            <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-4 overflow-hidden">
              <GlassCard className="lg:col-span-4 h-full min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
                <div className="flex items-center justify-between shrink-0">
                  <div className="text-[14px] font-semibold flex items-center gap-2">
                    <Box className="w-4 h-4 text-emerald-400" /> 服务列表
                  </div>
                  <SecondaryButton
                    onClick={() => {
                      setSvcForm({ id: '', name: '', command: '', work_dir: '', env_name: 'dev', port: 0, note: '' });
                      setShowSvcModal(true);
                    }}
                  >
                    <Plus className="w-3.5 h-3.5" /> 新增
                  </SecondaryButton>
                </div>

                {services.length === 0 ? (
                  <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">
                    暂无服务
                  </div>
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
                              <span className={`w-2 h-2 rounded-full shrink-0 ${running ? 'bg-emerald-400 animate-pulse' : 'bg-[var(--text-muted)]/50'}`} />
                              <span className="font-medium text-[13.5px] truncate">{sv.name}</span>
                              <span className="text-[11px] font-mono-num px-1.5 py-0.5 rounded bg-amber-500/12 text-amber-400">
                                {sv.env_name}
                              </span>
                            </div>
                            <div className="flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
                              {running ? (
                                <button
                                  type="button"
                                  onClick={async () => {
                                    await api.stopService(sv.id);
                                    toast(`已停止 ${sv.name}`);
                                    await loadWorkspaceAll(activeWorkspace.id);
                                  }}
                                  className="px-2 py-1 rounded-lg bg-rose-500/15 text-rose-400 hover:bg-rose-500/25 text-[12px] flex items-center gap-1 cursor-pointer"
                                >
                                  <Square className="w-3 h-3" /> 停止
                                </button>
                              ) : (
                                <button
                                  type="button"
                                  onClick={async () => {
                                    try {
                                      await api.startService(sv.id);
                                      toast(`已启动 ${sv.name}（内存注入 .env）`);
                                      setActiveSvcId(sv.id);
                                      await loadWorkspaceAll(activeWorkspace.id);
                                    } catch (err: any) {
                                      toast(err.message, 'err');
                                    }
                                  }}
                                  className="px-2 py-1 rounded-lg bg-emerald-500/15 text-emerald-400 hover:bg-emerald-500/25 text-[12px] flex items-center gap-1 cursor-pointer"
                                >
                                  <Play className="w-3 h-3" /> 启动
                                </button>
                              )}
                              <ConfirmAction
                                onConfirm={async () => {
                                  await api.deleteService(sv.id);
                                  toast('已删除服务');
                                  await loadWorkspaceAll(activeWorkspace.id);
                                }}
                              />
                            </div>
                          </div>
                          <div className="text-[12px] font-mono-num text-[var(--text-muted)] mt-1 truncate">{sv.command}</div>
                          {running && (
                            <div className="text-[11.5px] font-mono-num text-emerald-400 mt-1">
                              PID {sv.runtime.pid} · 已注入 {sv.runtime.env_injected} 项 .env
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                )}
              </GlassCard>

              {/* Right: Live Scrubbed Log Console (Viewport-locked, internal scroll) */}
              <GlassCard className="lg:col-span-8 h-full min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
                <div className="flex items-center justify-between gap-2 flex-wrap shrink-0">
                  <div className="flex items-center gap-2 text-[13.5px] font-semibold">
                    <Terminal className="w-4 h-4 text-emerald-400" />
                    <span>{activeService ? `${activeService.name} 日志` : '日志'}</span>
                  </div>
                  {activeService && (
                    <div className="flex items-center gap-2">
                      <SecondaryButton
                        onClick={() => logEndRef.current?.scrollIntoView({ behavior: 'smooth' })}
                      >
                        滚到底部
                      </SecondaryButton>
                      <SecondaryButton
                        onClick={async () => {
                          const r = await api.serviceLogs(activeService.id, 240);
                          setSvcLogs(r.lines ?? []);
                        }}
                      >
                        <RefreshCw className="w-3.5 h-3.5" /> 刷新
                      </SecondaryButton>
                    </div>
                  )}
                </div>

                <div className="flex-1 min-h-0 rounded-xl bg-[#0c0e14] border border-[var(--border-subtle)] p-3.5 overflow-y-auto font-mono-num text-[12.5px] leading-relaxed text-zinc-200">
                  {svcLogs.length === 0 ? (
                    <div className="h-full flex items-center justify-center text-zinc-500">
                      {activeService ? '暂无日志' : '选择或新增服务'}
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

          {/* 4. Cross-Agent Shared Runbooks Tab */}
          {subTab === 'runbooks' && (
            <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
              <GlassCard className="px-4 py-3 flex items-center justify-between gap-3 flex-wrap">
                <div className="text-[14px] font-semibold">共享 Runbook</div>
                <PrimaryButton
                  onClick={() => {
                    setRbForm({ id: '', title: '', category: 'debug', content: '', pinned: true });
                    setShowRBModal(true);
                  }}
                >
                  <Plus className="w-4 h-4" /> 新增
                </PrimaryButton>
              </GlassCard>

              {runbooks.length === 0 ? (
                <GlassCard className="p-12 text-center space-y-2">
                  <BookOpen className="w-7 h-7 mx-auto text-[var(--text-muted)] opacity-50" />
                  <div className="text-[14px] text-[var(--text-muted)]">暂无 Runbook</div>
                </GlassCard>
              ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  {runbooks.map((rb) => (
                    <GlassCard key={rb.id} className="p-5 flex flex-col justify-between gap-3">
                      <div className="space-y-2">
                        <div className="flex items-start justify-between gap-2">
                          <div className="flex items-center gap-2 flex-wrap">
                            {rb.pinned && <Pin className="w-3.5 h-3.5 text-amber-400 shrink-0" />}
                            <span className="text-[14.5px] font-semibold">{rb.title}</span>
                            <span className="text-[11px] font-mono-num px-2 py-0.5 rounded bg-indigo-500/12 text-indigo-400">
                              {RUNBOOK_CATEGORIES.find((c) => c.value === rb.category)?.label || rb.category}
                            </span>
                          </div>
                          <div className="flex items-center gap-1 shrink-0">
                            <button
                              type="button"
                              onClick={() => {
                                setRbForm({
                                  id: rb.id,
                                  title: rb.title,
                                  category: rb.category,
                                  content: rb.content,
                                  pinned: rb.pinned,
                                });
                                setShowRBModal(true);
                              }}
                              className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] cursor-pointer"
                            >
                              编辑
                            </button>
                            <ConfirmAction
                              onConfirm={async () => {
                                await api.deleteRunbook(rb.id);
                                toast('已删除 Runbook');
                                await loadWorkspaceAll(activeWorkspace.id);
                              }}
                            />
                          </div>
                        </div>
                        <pre className="text-[12.5px] font-mono-num text-[var(--text-sub)] whitespace-pre-wrap leading-relaxed bg-[var(--bg-elevated)]/40 p-3 rounded-xl border border-[var(--border-subtle)]/60 max-h-48 overflow-y-auto">
                          {rb.content}
                        </pre>
                      </div>
                      <div className="text-[11.5px] text-[var(--text-muted)] flex items-center justify-between">
                        <span>{rb.pinned ? '常驻' : '按需'}</span>
                        <span className="font-mono-num">{rb.updated_at?.slice(0, 16).replace('T', ' ')}</span>
                      </div>
                    </GlassCard>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* 4.5 Cross-Agent Handoffs (Branch-Scoped Scratchpad) */}
          {subTab === 'handoffs' && (
            <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
              <GlassCard className="px-4 py-3 flex items-center justify-between gap-3 flex-wrap">
                <div className="flex items-center gap-3 flex-wrap">
                  <div className="text-[14px] font-semibold">跨 Agent 现场便签</div>
                  {branchData?.current && (
                    <button
                      type="button"
                      onClick={() => setHandoffBranchOnly((v) => !v)}
                      className={`px-2.5 py-1 rounded-lg border text-[12px] font-code flex items-center gap-1.5 transition cursor-pointer ${
                        handoffBranchOnly
                          ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                          : 'border-[var(--border-subtle)] text-[var(--text-sub)]'
                      }`}
                    >
                      <GitBranch className="w-3.5 h-3.5" />
                      {handoffBranchOnly ? `当前分支 · ${branchData.current}` : '全部分支'}
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => setHandoffShowResolved((v) => !v)}
                    className={`px-2.5 py-1 rounded-lg border text-[12px] transition cursor-pointer ${
                      handoffShowResolved
                        ? 'border-[var(--border-bright)] bg-[var(--bg-elevated)] text-[var(--text-main)]'
                        : 'border-[var(--border-subtle)] text-[var(--text-muted)]'
                    }`}
                  >
                    {handoffShowResolved ? '含已解决' : '仅进行中'}
                  </button>
                </div>
                <PrimaryButton
                  onClick={() => {
                    setHandoffForm({
                      id: '',
                      title: '',
                      branch: branchData?.current || '',
                      summary: '',
                      status: 'open',
                    });
                    setShowHandoffModal(true);
                  }}
                >
                  <Plus className="w-4 h-4" /> 新增便签
                </PrimaryButton>
              </GlassCard>

              {visibleHandoffs.length === 0 ? (
                <GlassCard className="p-12 text-center space-y-2">
                  <ClipboardList className="w-7 h-7 mx-auto text-[var(--text-muted)] opacity-50" />
                  <div className="text-[14px] text-[var(--text-muted)]">暂无现场便签</div>
                  <div className="text-[12.5px] text-[var(--text-muted)]">
                    Agent 调用 project_handoff 或在此记录排错结论，切分支/换 Agent 时自动注入上下文
                  </div>
                </GlassCard>
              ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  {visibleHandoffs.map((h) => {
                    const resolved = h.status === 'resolved';
                    return (
                      <GlassCard
                        key={h.id}
                        className={`p-5 flex flex-col justify-between gap-3 ${resolved ? 'opacity-65' : ''}`}
                      >
                        <div className="space-y-2">
                          <div className="flex items-start justify-between gap-2">
                            <div className="flex items-center gap-2 flex-wrap min-w-0">
                              <span
                                className={`w-2 h-2 rounded-full shrink-0 ${
                                  resolved ? 'bg-zinc-400' : 'bg-emerald-400'
                                }`}
                              />
                              <span className={`text-[14.5px] font-semibold ${resolved ? 'line-through' : ''}`}>
                                {h.title}
                              </span>
                              {h.branch && (
                                <span className="text-[11px] font-code px-2 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent-primary)]">
                                  {h.branch}
                                </span>
                              )}
                              {h.author_agent && (
                                <span className="text-[11px] font-mono-num px-2 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-sub)]">
                                  {h.author_agent}
                                </span>
                              )}
                            </div>
                            <div className="flex items-center gap-1 shrink-0">
                              <button
                                type="button"
                                onClick={async () => {
                                  await api.upsertHandoff(activeWorkspace.id, {
                                    ...h,
                                    status: resolved ? 'open' : 'resolved',
                                  });
                                  toast(resolved ? '已重新打开便签' : '已标记为已解决');
                                  await loadWorkspaceAll(activeWorkspace.id);
                                }}
                                title={resolved ? '重新打开' : '标记为已解决'}
                                className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] flex items-center gap-1 cursor-pointer"
                              >
                                <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400" />
                                {resolved ? '重开' : '解决'}
                              </button>
                              <button
                                type="button"
                                onClick={() => {
                                  setHandoffForm({
                                    id: h.id,
                                    title: h.title,
                                    branch: h.branch || '',
                                    summary: h.summary,
                                    status: h.status,
                                  });
                                  setShowHandoffModal(true);
                                }}
                                className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] cursor-pointer"
                              >
                                编辑
                              </button>
                              <ConfirmAction
                                onConfirm={async () => {
                                  await api.deleteHandoff(h.id);
                                  toast('已删除便签');
                                  await loadWorkspaceAll(activeWorkspace.id);
                                }}
                              />
                            </div>
                          </div>
                          <pre className="text-[12.5px] font-code text-[var(--text-sub)] whitespace-pre-wrap leading-relaxed bg-[var(--bg-elevated)]/40 p-3 rounded-xl border border-[var(--border-subtle)]/60 max-h-48 overflow-y-auto">
                            {h.summary}
                          </pre>
                        </div>
                        <div className="text-[11.5px] text-[var(--text-muted)] flex items-center justify-between">
                          <span>{resolved ? '已归档（不占用上下文）' : '自动注入 project_context'}</span>
                          <span className="font-mono-num">{h.updated_at?.slice(0, 16).replace('T', ' ')}</span>
                        </div>
                      </GlassCard>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {/* 4.5 Feature Implementation Plans Tab */}
          {subTab === 'plans' && (
            <ProjectPlansTab
              workspace={activeWorkspace}
              currentBranch={branchData?.current || ''}
              plans={plans}
              aiSettings={aiSettings}
              onReload={async () => {
                await loadWorkspaceAll(activeWorkspace.id);
              }}
              onOpenAISettings={() => {
                setAiForm({
                  base_url: aiSettings?.base_url || '',
                  model: aiSettings?.model || '',
                  api_key: '',
                });
                setAiModalOpen(true);
              }}
            />
          )}

          {/* 5. Env Vault Tab */}
          {subTab === 'env' && (
            <div className="flex-1 min-h-0 overflow-y-auto pr-1">
              <EnvPage workspaceId={activeWorkspace.id} workspaceName={activeWorkspace.name} />
            </div>
          )}

          {/* 6. Code, Graph, Diff & Rules Tab (Viewport-Locked, Zero Double Scroll) */}
          {subTab === 'code' && (
            <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
              <CodePage
                workspace={activeWorkspace}
                branchData={branchData}
                branchVersion={branchVersion}
                onBranchSwitched={handleBranchSwitched}
                onWorkspaceUpdated={onWorkspacesChanged}
                initialTab={codeInitialTab}
                initialHistoryMode={codeInitialHistoryMode}
              />
            </div>
          )}
        </>
      )}

      {/* Centered Modal: Bind / Edit Public Assets (supports multi-select batch add) */}
      <CenterModal
        open={showBindModal}
        title={
          editingBinding
            ? `编辑关联 · ${editingBinding.alias}`
            : bindType === 'database'
            ? '关联数据库 / Redis'
            : bindType === 'search'
            ? '关联 ES / Solr'
            : '关联服务器'
        }
        onClose={() => {
          setShowBindModal(false);
          setEditingBinding(null);
        }}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton
              onClick={() => {
                setShowBindModal(false);
                setEditingBinding(null);
              }}
            >
              取消
            </SecondaryButton>
            <PrimaryButton
              onClick={handleSaveBinding}
              disabled={savingBinding || (!editingBinding && selectedResourceIds.length === 0)}
            >
              <Link2 className="w-4 h-4" />
              {editingBinding
                ? '保存修改'
                : selectedResourceIds.length > 1
                ? `批量关联 (${selectedResourceIds.length})`
                : '保存关联'}
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5">
          {editingBinding ? (
            <div className="px-3.5 py-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/45 flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <span className="font-medium text-[14px] truncate">{editingBinding.alias}</span>
                {editingBinding.kind && (
                  <span className="text-[11px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent-primary)]">
                    {editingBinding.kind}
                  </span>
                )}
              </div>
              {editingBinding.host && (
                <span className="text-[12px] font-code text-[var(--text-muted)] truncate">
                  {editingBinding.host}
                  {editingBinding.port ? `:${editingBinding.port}` : ''}
                </span>
              )}
            </div>
          ) : (
            <div>
              <div className="flex items-center justify-between mb-1.5">
                <label className="text-[12.5px] text-[var(--text-sub)]">选择公共资产（支持多选）</label>
                {selectedResourceIds.length > 0 && (
                  <span className="text-[12px] font-mono-num text-[var(--accent-primary)]">
                    已选 {selectedResourceIds.length} 项
                  </span>
                )}
              </div>
              {(() => {
                const pool =
                  bindType === 'database'
                    ? allDBs.map((d) => ({ id: d.id, alias: d.alias, badge: d.kind, sub: d.host ? `${d.host}${d.port ? `:${d.port}` : ''}` : '' }))
                    : bindType === 'search'
                    ? allSearch.map((s) => ({ id: s.id, alias: s.alias, badge: s.kind, sub: s.endpoint }))
                    : allServers.map((h) => ({ id: h.id, alias: h.alias, badge: 'SSH', sub: `${h.host}:${h.port}` }));

                if (pool.length === 0) {
                  return (
                    <div className="p-4 rounded-xl border border-dashed border-[var(--border-subtle)] text-center space-y-2">
                      <div className="text-[13px] text-[var(--text-muted)]">公共池中暂无该类资产</div>
                      <SecondaryButton
                        onClick={() => {
                          setShowBindModal(false);
                          onNavigate(bindType === 'database' ? 'data' : bindType === 'search' ? 'search' : 'servers');
                        }}
                      >
                        前往公共池添加 →
                      </SecondaryButton>
                    </div>
                  );
                }

                return (
                  <div className="max-h-[220px] overflow-y-auto space-y-1.5 pr-0.5">
                    {pool.map((item) => {
                      const existing = boundIdMapForBindType.get(item.id);
                      const checked = selectedResourceIds.includes(item.id);
                      if (existing) {
                        return (
                          <div
                            key={item.id}
                            className="px-3 py-2 rounded-xl border border-[var(--border-subtle)]/70 bg-[var(--bg-elevated)]/30 flex items-center justify-between gap-2 opacity-75"
                          >
                            <div className="flex items-center gap-2 min-w-0">
                              <span className="w-4 h-4 rounded-md bg-emerald-500/15 text-emerald-500 flex items-center justify-center shrink-0">
                                <Check className="w-3 h-3" />
                              </span>
                              <span className="text-[13.5px] font-medium truncate">{item.alias}</span>
                              <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)] shrink-0">
                                {item.badge}
                              </span>
                            </div>
                            <div className="flex items-center gap-2 shrink-0">
                              <span className="text-[11.5px] text-emerald-500">已关联</span>
                              <button
                                type="button"
                                onClick={() => openEditBindingModal(existing)}
                                className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                              >
                                编辑
                              </button>
                            </div>
                          </div>
                        );
                      }
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => toggleSelectResource(item.id)}
                          className={`w-full px-3 py-2.5 rounded-xl border text-left flex items-center justify-between gap-2 transition cursor-pointer ${
                            checked
                              ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)]'
                              : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--input-bg)]'
                          }`}
                        >
                          <div className="flex items-center gap-2.5 min-w-0">
                            <span
                              className={`w-4 h-4 rounded-md border flex items-center justify-center shrink-0 transition ${
                                checked
                                  ? 'border-[var(--accent-primary)] bg-[var(--accent-primary)] text-white'
                                  : 'border-[var(--border-bright)] bg-transparent'
                              }`}
                            >
                              {checked && <Check className="w-3 h-3" />}
                            </span>
                            <div className="min-w-0">
                              <div className="flex items-center gap-1.5">
                                <span className="text-[13.5px] font-medium truncate">{item.alias}</span>
                                <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-sub)] shrink-0">
                                  {item.badge}
                                </span>
                              </div>
                              {item.sub && (
                                <div className="text-[11.5px] font-code text-[var(--text-muted)] truncate">{item.sub}</div>
                              )}
                            </div>
                          </div>
                        </button>
                      );
                    })}
                  </div>
                );
              })()}
            </div>
          )}

          {!editingBinding && selectedResourceIds.length > 1 && (
            <div className="px-3.5 py-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40 text-[12.5px] text-[var(--text-sub)]">
              将批量关联 {selectedResourceIds.length} 项资产，关联后可单独点击卡片星标或编辑专属参数。
            </div>
          )}

          {(editingBinding || selectedResourceIds.length === 1) && (
            <>
              <div className="flex items-center justify-between px-3.5 py-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40">
                <div>
                  <div className="text-[13px] font-medium">设为默认目标</div>
                  <div className="text-[11.5px] text-[var(--text-muted)]">Agent 未指定别名时优先命中</div>
                </div>
                <AetherSwitch checked={bindIsDefault} onChange={setBindIsDefault} />
              </div>

              {bindType === 'database' && (selectedResourceForBind as DatabaseConfig | null)?.kind !== 'redis' && (
                <div>
                  <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">默认 Schema / 租户库（可选）</label>
                  <DatabaseTargetPicker
                    dbId={singleSelectedId}
                    dbKind={(selectedResourceForBind as DatabaseConfig | null)?.kind}
                    mode="both"
                    value={bindSchema}
                    onChange={setBindSchema}
                    placeholder="例如：tenant_edu_01"
                  />
                </div>
              )}

              {bindType === 'database' && (selectedResourceForBind as DatabaseConfig | null)?.kind === 'redis' && (
                <div>
                  <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">Redis Key 前缀（可选）</label>
                  <RedisPrefixPicker
                    dbId={singleSelectedId}
                    value={bindKeyPrefix}
                    onChange={setBindKeyPrefix}
                    placeholder="例如：order:*"
                  />
                </div>
              )}

              {bindType === 'search' && (
                <div>
                  <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">默认索引 / Solr Core（可选）</label>
                  <SearchIndexPicker
                    engineId={singleSelectedId}
                    value={bindSchema}
                    onChange={setBindSchema}
                    placeholder="例如：books_index 或 articles_core"
                  />
                </div>
              )}

              {bindType === 'ssh' && (
                <>
                  <div>
                    <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">常用 Docker 容器名（逗号分隔）</label>
                    <RemoteContainerPicker
                      serverId={singleSelectedId}
                      value={bindContainers}
                      onChange={setBindContainers}
                      placeholder="order-api, order-worker"
                    />
                  </div>
                  <div>
                    <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">常用日志目录（逗号分隔）</label>
                    <RemoteDirPicker
                      serverId={singleSelectedId}
                      allowedRoots={(selectedResourceForBind as SSHHost | null)?.allowed_roots}
                      value={bindLogPaths}
                      onChange={setBindLogPaths}
                      placeholder="/var/log/order, /srv/app/logs"
                    />
                  </div>
                </>
              )}

              <div>
                <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">备注（可选）</label>
                <input
                  value={bindNote}
                  onChange={(e) => setBindNote(e.target.value)}
                  placeholder="自定义用途说明，例如：排查线上只读库"
                  className="field-input w-full text-[13.5px]"
                />
              </div>
            </>
          )}
        </div>
      </CenterModal>

      {/* Centered Modal: Create / Edit Cross-Agent Handoff Note */}
      <CenterModal
        open={showHandoffModal}
        title={handoffForm.id ? '编辑现场便签' : '新增现场便签'}
        size="md"
        onClose={() => setShowHandoffModal(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setShowHandoffModal(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleSaveHandoff}>保存便签</PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5">
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div className="sm:col-span-2">
              <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">标题</label>
              <input
                value={handoffForm.title}
                onChange={(e) => setHandoffForm({ ...handoffForm, title: e.target.value })}
                placeholder="例如：排查 huu-edu 租户提示词延迟"
                className="field-input w-full"
              />
            </div>
            <div>
              <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">绑定分支（留空全局）</label>
              <input
                value={handoffForm.branch}
                onChange={(e) => setHandoffForm({ ...handoffForm, branch: e.target.value })}
                placeholder={branchData?.current || 'main'}
                className="field-input w-full font-code text-[13px]"
              />
            </div>
          </div>
          <div>
            <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">现场结论与待办（自动同步给所有接入 Agent）</label>
            <textarea
              rows={6}
              value={handoffForm.summary}
              onChange={(e) => setHandoffForm({ ...handoffForm, summary: e.target.value })}
              placeholder="记录已查明的根因、关键表名/日志线索、涉及文件以及下一步待办..."
              className="field-input w-full font-code text-[13px] resize-y"
            />
          </div>
        </div>
      </CenterModal>

      {/* Centered Modal: Create / Edit Runbook */}
      <CenterModal
        open={showRBModal}
        title={rbForm.id ? '编辑 Runbook' : '新增 Runbook'}
        size="lg"
        onClose={() => setShowRBModal(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setShowRBModal(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleSaveRunbook}>保存 Runbook</PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5">
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div className="sm:col-span-2">
              <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">标题</label>
              <input
                value={rbForm.title}
                onChange={(e) => setRbForm({ ...rbForm, title: e.target.value })}
                placeholder="例如：单测命令与多租户查数规范"
                className="w-full px-3.5 py-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] text-[14px] outline-none"
              />
            </div>
            <div>
              <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">分类</label>
              <AetherSelect
                value={rbForm.category}
                onChange={(v) => setRbForm({ ...rbForm, category: v as ProjectRunbook['category'] })}
                options={RUNBOOK_CATEGORIES}
              />
            </div>
          </div>
          <div>
            <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">内容（Markdown / 纯文本）</label>
            <textarea
              rows={7}
              value={rbForm.content}
              onChange={(e) => setRbForm({ ...rbForm, content: e.target.value })}
              placeholder="写下构建步骤、关键表说明、排错入口或禁止触碰的红线..."
              className="w-full p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none resize-y"
            />
          </div>
          <div className="flex items-center justify-between px-3.5 py-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40">
            <div>
              <div className="text-[13px] font-medium">常驻注入 project_context</div>
              <div className="text-[11.5px] text-[var(--text-muted)]">开启后 Agent 首次进入项目即可直接看到此条目</div>
            </div>
            <AetherSwitch checked={rbForm.pinned} onChange={(v) => setRbForm({ ...rbForm, pinned: v })} />
          </div>
        </div>
      </CenterModal>

      {/* Centered Modal: Create Local Service */}
      <CenterModal
        open={showSvcModal}
        title="新增服务"
        onClose={() => setShowSvcModal(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setShowSvcModal(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleSaveService}>保存服务</PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">服务名</label>
              <input
                value={svcForm.name}
                onChange={(e) => setSvcForm({ ...svcForm, name: e.target.value })}
                placeholder="例如：api-server"
                className="w-full px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] text-[14px] outline-none"
              />
            </div>
            <div>
              <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">注入 .env 环境</label>
              <AetherSelect
                value={svcForm.env_name}
                onChange={(v) => setSvcForm({ ...svcForm, env_name: v })}
                options={[
                  { value: 'dev', label: 'dev（本地开发）' },
                  { value: 'staging', label: 'staging（测试）' },
                  { value: 'prod', label: 'prod（只读联调）' },
                ]}
              />
            </div>
          </div>
          <div>
            <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">启动命令</label>
            <input
              value={svcForm.command}
              onChange={(e) => setSvcForm({ ...svcForm, command: e.target.value })}
              placeholder="例如：go run ./cmd/server 或 pnpm dev"
              className="w-full px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13.5px] outline-none"
            />
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div className="sm:col-span-2">
              <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">子目录（可选，相对项目根）</label>
              <LocalSubdirPicker
                rootPath={activeWorkspace?.path}
                value={svcForm.work_dir}
                onChange={(v) => setSvcForm({ ...svcForm, work_dir: v })}
                placeholder="例如：web 或 backend"
              />
            </div>
            <div>
              <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">监听端口（可选）</label>
              <input
                type="number"
                value={svcForm.port || ''}
                onChange={(e) => setSvcForm({ ...svcForm, port: Number(e.target.value) || 0 })}
                placeholder="8080"
                className="field-input w-full font-mono-num text-[13.5px]"
              />
            </div>
          </div>
        </div>
      </CenterModal>

      {/* Centered Modal: Optional AI Endpoint Settings (Magpie / Ollama / OpenAI-Compatible) */}
      <CenterModal
        open={aiModalOpen}
        title="AI 接口配置"
        subtitle="OpenAI 兼容接口"
        onClose={() => setAiModalOpen(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setAiModalOpen(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleSaveAISettings} disabled={aiSaving}>
              {aiSaving ? '保存中...' : '保存'}
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5">
          <div>
            <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">Base URL</label>
            <input
              value={aiForm.base_url}
              onChange={(e) => setAiForm({ ...aiForm, base_url: e.target.value })}
              placeholder="http://127.0.0.1:3425/v1"
              className="w-full px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none"
            />
          </div>
          <div>
            <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">Model</label>
            <input
              value={aiForm.model}
              onChange={(e) => setAiForm({ ...aiForm, model: e.target.value })}
              placeholder="gpt-4o-mini / claude-sonnet-4"
              className="w-full px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none"
            />
          </div>
          <div>
            <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">
              API Key（可选{aiSettings?.has_api_key ? ' · 已配置' : ''}）
            </label>
            <input
              type="password"
              value={aiForm.api_key}
              onChange={(e) => setAiForm({ ...aiForm, api_key: e.target.value })}
              placeholder={aiSettings?.has_api_key ? '留空保持不变' : '本地免鉴权可留空'}
              className="w-full px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none"
            />
          </div>
        </div>
      </CenterModal>
    </div>
  );
}
