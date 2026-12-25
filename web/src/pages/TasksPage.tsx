import { useCallback, useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  ArrowUpRight,
  Bot,
  Check,
  CheckCircle2,
  Circle,
  Clock,
  ExternalLink,
  FileText,
  FolderGit2,
  GitBranch,
  GitFork,
  History,
  Layers,
  ListChecks,
  ListTodo,
  Loader2,
  Pencil,
  Play,
  Plus,
  Search,
  Trash2,
  User,
} from 'lucide-react';
import {
  api,
  type EnvironmentVerifyResult,
  type PlanStep,
  type ResolvedEnvironment,
  type TaskCheckpoint,
  type TaskRecord,
  type Workspace,
} from '../lib/api';
import { useI18n } from '../lib/i18n';
import {
  AetherSelect,
  AppTooltip,
  CenterModal,
  ConfirmAction,
  EASE_OUT_EXPO,
  PrimaryButton,
  SecondaryButton,
  SPRING_SNAPPY,
  useToast,
} from '../components/Primitives';
import { AnimatedNumber } from '../components/MotionCraft';
import {
  InspectorMicroTabs,
  TopbarButton,
  TopbarSlot,
  UnderlineTabs,
} from '../components/WorkbenchChrome';

export type TaskFilterView = 'active' | 'all' | 'completed' | 'checkpoints';
type DetailSection = 'steps' | 'checkpoints' | 'spec';

const STATUS_OPTIONS: Array<{ value: TaskRecord['status']; label: string }> = [
  { value: 'draft', label: '待确认' },
  { value: 'approved', label: '已就绪' },
  { value: 'in_progress', label: '进行中' },
  { value: 'completed', label: '已完成' },
];

function statusBadge(status: TaskRecord['status']) {
  switch (status) {
    case 'completed':
      return { label: '已完成', dot: 'bg-emerald-400', text: 'text-emerald-500 bg-emerald-500/10' };
    case 'in_progress':
      return { label: '进行中', dot: 'bg-sky-400', text: 'text-sky-500 bg-sky-500/10' };
    case 'approved':
      return { label: '已就绪', dot: 'bg-amber-400', text: 'text-amber-500 bg-amber-500/10' };
    default:
      return { label: '待确认', dot: 'bg-[var(--text-muted)]/60', text: 'text-[var(--text-sub)] bg-[var(--bg-subtle)]' };
  }
}

export function TasksPage({
  workspaces,
  activeWorkspace,
  initialFilter = 'active',
  onSelectWorkspace,
  onNavigate,
}: {
  workspaces: Workspace[];
  activeWorkspace: Workspace | null;
  initialFilter?: TaskFilterView;
  onSelectWorkspace: (id: string) => void;
  onNavigate: (target: string) => void;
}) {
  const toast = useToast();
  const { tx } = useI18n();
  const [filter, setFilter] = useState<TaskFilterView>(initialFilter);
  useEffect(() => {
    setFilter(initialFilter);
  }, [initialFilter]);

  const [tasks, setTasks] = useState<TaskRecord[]>([]);
  const [standaloneCheckpoints, setStandaloneCheckpoints] = useState<TaskCheckpoint[]>([]);
  const [environments, setEnvironments] = useState<ResolvedEnvironment[]>([]);
  const [selectedTaskId, setSelectedTaskId] = useState('');
  const [taskDetail, setTaskDetail] = useState<TaskRecord | null>(null);
  const [detailSection, setDetailSection] = useState<DetailSection>('steps');

  const [envFilter, setEnvFilter] = useState('');
  const [repoFilter, setRepoFilter] = useState('');
  const [searchQuery, setSearchQuery] = useState('');

  // Inline step composer & spec editing
  const [newStepTitle, setNewStepTitle] = useState('');
  const [specDraft, setSpecDraft] = useState({ design_md: '', acceptance_md: '', target_files_raw: '' });
  const [specDirty, setSpecDirty] = useState(false);

  // Inline checkpoint composer
  const [cpTitle, setCpTitle] = useState('');
  const [cpSummary, setCpSummary] = useState('');
  const [cpVerify, setCpVerify] = useState<'' | 'passed' | 'failed'>('');
  const [cpFilesRaw, setCpFilesRaw] = useState('');
  const [runningVerify, setRunningVerify] = useState(false);
  const [verifyRes, setVerifyRes] = useState<{ taskId: string; res: EnvironmentVerifyResult } | null>(null);

  // Task Create/Edit Modal
  const [taskModalMode, setTaskModalMode] = useState<'create' | 'edit' | null>(null);
  const [taskForm, setTaskForm] = useState({
    id: '',
    title: '',
    goal: '',
    env_id: '',
    repo_ids: [] as string[],
    branch: '',
    priority: 'medium' as TaskRecord['priority'],
    status: 'in_progress' as TaskRecord['status'],
    steps_raw: '',
  });

  // Standalone checkpoint modal
  const [showCpModal, setShowCpModal] = useState(false);
  const [standaloneForm, setStandaloneForm] = useState({
    title: '',
    summary: '',
    workspace_id: '',
    env_id: '',
    branch: '',
    verify_status: '' as '' | 'passed' | 'failed',
  });

  const loadData = useCallback(async () => {
    try {
      const [taskList, cpList, envList] = await Promise.all([
        api.listTasks({
          workspace_id: repoFilter || undefined,
          env_id: envFilter || undefined,
        }),
        api.listCheckpoints({
          workspace_id: repoFilter || undefined,
          env_id: envFilter || undefined,
          include_resolved: true,
        }),
        api.listGlobalEnvironments(),
      ]);
      setTasks(taskList);
      setStandaloneCheckpoints(cpList.filter((c) => !c.plan_id));
      setEnvironments(envList);
      setSelectedTaskId((prev) => {
        if (prev && taskList.some((t) => t.id === prev)) return prev;
        const firstActive = taskList.find((t) => t.status !== 'completed');
        return firstActive?.id || taskList[0]?.id || '';
      });
    } catch (e: any) {
      toast(e.message, 'err');
    }
  }, [repoFilter, envFilter, toast]);

  useEffect(() => {
    loadData();
  }, [loadData]);

  const loadSelectedDetail = useCallback(async (id: string) => {
    if (!id) {
      setTaskDetail(null);
      return;
    }
    try {
      const full = await api.getTask(id);
      setTaskDetail(full);
      setSpecDraft({
        design_md: full.design_md || '',
        acceptance_md: full.acceptance_md || '',
        target_files_raw: (full.target_files || []).join(', '),
      });
      setSpecDirty(false);
    } catch {
      setTaskDetail(null);
    }
  }, []);

  useEffect(() => {
    if (selectedTaskId) {
      loadSelectedDetail(selectedTaskId);
    } else {
      setTaskDetail(null);
    }
  }, [selectedTaskId, loadSelectedDetail]);

  const activeCount = useMemo(() => tasks.filter((t) => t.status !== 'completed').length, [tasks]);
  const completedCount = useMemo(() => tasks.filter((t) => t.status === 'completed').length, [tasks]);

  const filteredTasks = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return tasks.filter((t) => {
      if (filter === 'active' && t.status === 'completed') return false;
      if (filter === 'completed' && t.status !== 'completed') return false;
      if (!q) return true;
      return (
        t.title.toLowerCase().includes(q) ||
        (t.goal || '').toLowerCase().includes(q) ||
        (t.branch || '').toLowerCase().includes(q) ||
        (t.env_name || '').toLowerCase().includes(q)
      );
    });
  }, [tasks, filter, searchQuery]);

  const currentTask = useMemo(() => {
    if (taskDetail && filteredTasks.some((t) => t.id === taskDetail.id)) return taskDetail;
    if (filteredTasks.length > 0) {
      const match = filteredTasks.find((t) => t.id === selectedTaskId) || filteredTasks[0];
      return taskDetail?.id === match.id ? taskDetail : match;
    }
    return null;
  }, [taskDetail, filteredTasks, selectedTaskId]);

  const openCreateTask = () => {
    const activeEnv = environments.find((e) => e.is_active) || environments[0];
    const defaultRepos = activeWorkspace
      ? [activeWorkspace.id]
      : workspaces[0]
      ? [workspaces[0].id]
      : [];
    setTaskForm({
      id: '',
      title: '',
      goal: '',
      env_id: activeEnv?.id || '',
      repo_ids: defaultRepos,
      branch: '',
      priority: 'medium',
      status: 'in_progress',
      steps_raw: '',
    });
    setTaskModalMode('create');
  };

  const openEditTask = () => {
    if (!currentTask) return;
    setTaskForm({
      id: currentTask.id,
      title: currentTask.title,
      goal: currentTask.goal || '',
      env_id: currentTask.env_id || '',
      repo_ids: currentTask.repo_ids?.length
        ? currentTask.repo_ids
        : currentTask.workspace_id
        ? [currentTask.workspace_id]
        : [],
      branch: currentTask.branch || '',
      priority: currentTask.priority || 'medium',
      status: currentTask.status,
      steps_raw: '',
    });
    setTaskModalMode('edit');
  };

  const handleSaveTaskModal = async () => {
    if (!taskForm.title.trim()) {
      toast('请填写任务标题', 'err');
      return;
    }
    try {
      if (taskModalMode === 'create') {
        const parsedSteps: PlanStep[] = taskForm.steps_raw
          .split('\n')
          .map((line) => line.trim())
          .filter(Boolean)
          .map((title, idx) => ({
            id: `s${idx + 1}`,
            title: title.replace(/^[-*\d.\s]+/, '').trim(),
            status: 'pending',
          }));
        const created = await api.createTask({
          title: taskForm.title.trim(),
          goal: taskForm.goal.trim(),
          workspace_id: taskForm.repo_ids[0] || activeWorkspace?.id || workspaces[0]?.id || '',
          repo_ids: taskForm.repo_ids,
          env_id: taskForm.env_id,
          branch: taskForm.branch.trim(),
          priority: taskForm.priority,
          status: taskForm.status,
          steps: parsedSteps,
        });
        setTaskModalMode(null);
        await loadData();
        setSelectedTaskId(created.id);
        toast(`任务「${created.title}」已创建`);
      } else if (currentTask) {
        await api.updateTask(currentTask.id, {
          title: taskForm.title.trim(),
          goal: taskForm.goal.trim(),
          workspace_id: taskForm.repo_ids[0] || currentTask.workspace_id,
          repo_ids: taskForm.repo_ids,
          env_id: taskForm.env_id,
          branch: taskForm.branch.trim(),
          priority: taskForm.priority,
          status: taskForm.status,
          steps: currentTask.steps,
          design_md: currentTask.design_md,
          acceptance_md: currentTask.acceptance_md,
          target_files: currentTask.target_files,
        });
        setTaskModalMode(null);
        await loadData();
        await loadSelectedDetail(currentTask.id);
        toast('任务信息已更新');
      }
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleCycleStep = async (step: PlanStep) => {
    if (!currentTask) return;
    const next =
      step.status === 'done' ? 'pending' : step.status === 'in_progress' ? 'done' : 'in_progress';
    try {
      const updated = await api.patchTaskStep(currentTask.id, step.id, next, step.note || '');
      setTaskDetail(updated);
      await loadData();
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleAddStep = async () => {
    if (!currentTask || !newStepTitle.trim()) return;
    const nextSteps: PlanStep[] = [
      ...(currentTask.steps || []),
      {
        id: `s${Date.now().toString(36)}`,
        title: newStepTitle.trim(),
        status: 'pending',
      },
    ];
    try {
      const updated = await api.updateTask(currentTask.id, {
        ...currentTask,
        steps: nextSteps,
      });
      setNewStepTitle('');
      setTaskDetail(updated);
      await loadData();
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleAppendTaskCheckpoint = async () => {
    if (!currentTask) return;
    if (!cpTitle.trim() && !cpSummary.trim()) {
      toast('请填写交接标题或进展摘要', 'err');
      return;
    }
    try {
      await api.appendCheckpoint({
        plan_id: currentTask.id,
        workspace_id: currentTask.workspace_id || activeWorkspace?.id || '',
        env_id: currentTask.env_id || '',
        branch: currentTask.branch || '',
        title: cpTitle.trim() || '阶段交接记录',
        summary: cpSummary.trim(),
        author_agent: '人工记录',
        verify_status: cpVerify,
        files: cpFilesRaw
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
      });
      setCpTitle('');
      setCpSummary('');
      setCpVerify('');
      setCpFilesRaw('');
      await loadData();
      await loadSelectedDetail(currentTask.id);
      toast('交接记录已追加');
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleForkBranchEnvForTask = async () => {
    if (!currentTask) return;
    const baseEnv =
      environments.find((e) => e.id === currentTask.env_id) ||
      environments.find((e) => e.is_active) ||
      environments[0];
    if (!baseEnv) {
      toast('请先创建一个基础运行环境', 'err');
      return;
    }
    const shortId = currentTask.id.slice(-4).toLowerCase().replace(/[^a-z0-9]/g, 'x');
    const slug = `${baseEnv.slug}-task-${shortId}`;
    try {
      const branched = await api.createBranchEnvironment(baseEnv.id, {
        slug,
        name: `${baseEnv.name} · ${currentTask.title.slice(0, 14)}`,
        branch: currentTask.branch || undefined,
        isolate_ports: true,
        isolate_prefix: true,
        copy_env_vars: true,
        activate: false,
        note: `关联任务：${currentTask.title}`,
      });
      await api.updateTask(currentTask.id, {
        ...currentTask,
        env_id: branched.id,
      });
      await loadData();
      await loadSelectedDetail(currentTask.id);
      toast(`已派生并绑定任务分支环境「${branched.name}」`);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const promoteCheckpointToTask = async (cp: TaskCheckpoint) => {
    try {
      const created = await api.createTask({
        title: cp.title || '从交接记录转入的任务',
        goal: cp.summary,
        workspace_id: cp.workspace_id || activeWorkspace?.id || workspaces[0]?.id || '',
        repo_ids: cp.workspace_id ? [cp.workspace_id] : [],
        env_id: cp.env_id || '',
        branch: cp.branch || '',
        status: 'in_progress',
        priority: 'medium',
      });
      await api.appendCheckpoint({
        plan_id: created.id,
        workspace_id: created.workspace_id,
        env_id: cp.env_id,
        branch: cp.branch,
        title: cp.title,
        summary: cp.summary,
        author_agent: cp.author_agent || 'Agent',
        files: cp.files || [],
        verify_status: cp.verify_status || '',
      });
      await api.updateCheckpointStatus(cp.id, 'resolved').catch(() => {});
      setFilter('active');
      await loadData();
      setSelectedTaskId(created.id);
      toast(`已转为正式任务「${created.title}」`);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
      <TopbarSlot
        context={
          <UnderlineTabs<TaskFilterView>
            value={filter}
            onChange={setFilter}
            items={[
              {
                id: 'active',
                label: tx('进行中', 'Active'),
                icon: <ListTodo className="w-3.5 h-3.5" />,
                badge: activeCount || undefined,
              },
              {
                id: 'all',
                label: tx('全部', 'All'),
                icon: <Layers className="w-3.5 h-3.5" />,
                badge: tasks.length || undefined,
              },
              {
                id: 'completed',
                label: tx('已完成', 'Done'),
                icon: <CheckCircle2 className="w-3.5 h-3.5" />,
                badge: completedCount || undefined,
              },
              {
                id: 'checkpoints',
                label: tx('独立交接', 'Handoffs'),
                icon: <History className="w-3.5 h-3.5" />,
                badge: standaloneCheckpoints.filter((c) => c.status === 'open').length || undefined,
              },
            ]}
          />
        }
        actions={
          <>
            {environments.length > 0 && (
              <AetherSelect
                size="sm"
                ariaLabel={tx('按环境筛选', 'Filter by environment')}
                value={envFilter}
                onChange={setEnvFilter}
                options={[
                  { value: '', label: tx('全部环境', 'All Envs') },
                  ...environments.map((e) => ({ value: e.id, label: e.name })),
                ]}
              />
            )}
            {workspaces.length > 1 && (
              <AetherSelect
                size="sm"
                ariaLabel={tx('按代码库筛选', 'Filter by repository')}
                value={repoFilter}
                onChange={setRepoFilter}
                options={[
                  { value: '', label: tx('全部代码库', 'All Repos') },
                  ...workspaces.map((w) => ({ value: w.id, label: w.name })),
                ]}
              />
            )}
            <TopbarButton
              onClick={() => {
                setStandaloneForm({
                  title: '',
                  summary: '',
                  workspace_id: activeWorkspace?.id || workspaces[0]?.id || '',
                  env_id: environments.find((e) => e.is_active)?.id || '',
                  branch: '',
                  verify_status: '',
                });
                setShowCpModal(true);
              }}
            >
              <History className="w-3.5 h-3.5" />
              <span>{tx('记录交接', 'Log Handoff')}</span>
            </TopbarButton>
            <TopbarButton primary onClick={openCreateTask}>
              <Plus className="w-3.5 h-3.5" />
              <span>{tx('新建任务', 'New Task')}</span>
            </TopbarButton>
          </>
        }
      />

      {filter === 'checkpoints' ? (
        <div className="flex-1 min-h-0 flex flex-col rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] overflow-hidden">
          <div className="h-9 px-4 bg-[var(--bg-subtle)]/55 border-b border-[var(--border-subtle)] flex items-center justify-between">
            <span className="text-[12.5px] font-medium text-[var(--text-sub)]">
              未绑定具体任务的独立会话交接记录（共 {standaloneCheckpoints.length} 条）
            </span>
          </div>
          {standaloneCheckpoints.length === 0 ? (
            <div className="p-12 text-center text-[13.5px] text-[var(--text-muted)]">
              暂无独立交接记录。Agent 通过 <code className="font-code">task_hub(action=&quot;handoff&quot;)</code> 写入的阶段总结会自动汇总到对应任务或此处。
            </div>
          ) : (
            <div className="divide-y divide-[var(--border-subtle)] overflow-y-auto flex-1">
              {standaloneCheckpoints.map((cp) => {
                const wsName = workspaces.find((w) => w.id === cp.workspace_id)?.name;
                return (
                  <div key={cp.id} className="p-4 flex items-start justify-between gap-4 hover:bg-[var(--bg-subtle)]/35">
                    <div className="space-y-1.5 min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span
                          className={`w-2 h-2 rounded-full ${
                            cp.status === 'resolved' ? 'bg-[var(--text-muted)]/40' : 'bg-sky-400'
                          }`}
                        />
                        <span className="text-[14px] font-semibold text-[var(--text-main)]">{cp.title}</span>
                        {cp.author_agent && (
                          <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[11.5px] text-[var(--text-sub)]">
                            {cp.author_agent}
                          </span>
                        )}
                        {wsName && (
                          <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[11.5px] text-[var(--text-muted)]">
                            {wsName}
                          </span>
                        )}
                        {cp.branch && (
                          <span className="font-code text-[11.5px] text-[var(--text-muted)] inline-flex items-center gap-1">
                            <GitBranch className="w-3 h-3" /> {cp.branch}
                          </span>
                        )}
                        <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">
                          {cp.updated_at?.slice(0, 16).replace('T', ' ')}
                        </span>
                      </div>
                      <p className="text-[13.5px] text-[var(--text-sub)] whitespace-pre-wrap leading-relaxed">
                        {cp.summary}
                      </p>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      <button
                        type="button"
                        onClick={() => promoteCheckpointToTask(cp)}
                        className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                      >
                        <ArrowUpRight className="w-3.5 h-3.5" />
                        <span>转为任务</span>
                      </button>
                      <button
                        type="button"
                        onClick={async () => {
                          await api.updateCheckpointStatus(cp.id, cp.status === 'open' ? 'resolved' : 'open');
                          await loadData();
                        }}
                        className="h-[26px] px-2.5 rounded-lg border border-[var(--border-subtle)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer"
                      >
                        {cp.status === 'open' ? '归档' : '重开'}
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      ) : (
        <div className="flex-1 min-h-0 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] overflow-hidden grid grid-cols-1 lg:grid-cols-12">
          {/* Left Pane: Task List */}
          <div className="lg:col-span-4 border-b lg:border-b-0 lg:border-r border-[var(--border-subtle)] flex flex-col min-h-[300px]">
            <div className="h-9 px-3 bg-[var(--bg-subtle)]/55 border-b border-[var(--border-subtle)] flex items-center gap-2">
              <Search className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
              <input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="筛选任务标题、分支或环境..."
                className="w-full bg-transparent text-[12.5px] text-[var(--text-main)] outline-none placeholder:text-[var(--text-muted)]"
              />
              <span className="text-[11.5px] font-mono-num text-[var(--text-muted)] shrink-0">
                {filteredTasks.length}
              </span>
            </div>

            <div className="divide-y divide-[var(--border-subtle)] overflow-y-auto flex-1">
              {filteredTasks.length === 0 ? (
                <div className="p-10 text-center space-y-2.5">
                  <div className="text-[13.5px] text-[var(--text-muted)]">当前列表暂无任务</div>
                  <button
                    type="button"
                    onClick={openCreateTask}
                    className="h-[28px] px-3 rounded-lg bg-[var(--cta-bg)] text-[var(--cta-fg)] text-[12.5px] font-medium inline-flex items-center gap-1 cursor-pointer"
                  >
                    <Plus className="w-3.5 h-3.5" /> 新建任务
                  </button>
                </div>
              ) : (
                filteredTasks.map((t) => {
                  const selected = currentTask?.id === t.id;
                  const st = statusBadge(t.status);
                  const doneSteps = (t.steps || []).filter((s) => s.status === 'done').length;
                  const totalSteps = (t.steps || []).length;
                  const stepPct = totalSteps > 0 ? Math.round((doneSteps / totalSteps) * 100) : 0;
                  return (
                    <button
                      key={t.id}
                      type="button"
                      onClick={() => setSelectedTaskId(t.id)}
                      className={`relative w-full text-left px-3.5 py-3 transition-colors cursor-pointer block ${
                        selected ? 'bg-[var(--bg-subtle)]' : 'hover:bg-[var(--bg-subtle)]/40'
                      }`}
                    >
                      {selected && (
                        <motion.span
                          layoutId="task-selected-rail"
                          transition={SPRING_SNAPPY}
                          className="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-r-full bg-[var(--accent-primary)]"
                        />
                      )}
                      <div className="flex items-start justify-between gap-2">
                        <div className="flex items-center gap-2 min-w-0">
                          <span className={`w-2 h-2 rounded-full shrink-0 ${st.dot}`} />
                          <span className="text-[13.5px] font-medium text-[var(--text-main)] truncate">
                            {t.title}
                          </span>
                        </div>
                        {totalSteps > 0 && (
                          <span className="text-[11.5px] font-mono-num text-[var(--text-muted)] shrink-0">
                            {doneSteps}/{totalSteps}
                          </span>
                        )}
                      </div>
                      <div className="mt-1.5 flex items-center gap-1.5 flex-wrap text-[11.5px] text-[var(--text-muted)]">
                        <span className={`px-1.5 py-0.2 rounded ${st.text}`}>{st.label}</span>
                        {t.priority === 'high' && (
                          <span className="px-1.5 py-0.2 rounded bg-rose-500/10 text-rose-400">高优</span>
                        )}
                        {t.env_name && (
                          <span className="px-1.5 py-0.2 rounded bg-[var(--bg-elevated)] text-[var(--text-sub)] inline-flex items-center gap-1">
                            <Layers className="w-3 h-3" /> {t.env_name}
                          </span>
                        )}
                        {(t.repo_names || []).slice(0, 2).map((rn) => (
                          <span key={rn} className="px-1.5 py-0.2 rounded bg-[var(--bg-elevated)]">
                            {rn}
                          </span>
                        ))}
                        {t.handoff_count > 0 && (
                          <span className="ml-auto font-mono-num">{t.handoff_count} 交接</span>
                        )}
                      </div>
                      {totalSteps > 0 && (
                        <div className="mt-2 h-[2.5px] w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                          <div
                            className={`h-full rounded-full transition-[width] duration-300 ${
                              stepPct === 100 ? 'bg-emerald-500' : 'bg-[var(--accent-primary)]'
                            }`}
                            style={{ width: `${stepPct}%` }}
                          />
                        </div>
                      )}
                    </button>
                  );
                })
              )}
            </div>
          </div>

          {/* Right Pane: Task Detail & Handoff Stream */}
          <div className="lg:col-span-8 flex flex-col min-w-0">
            <div className="h-9 px-4 bg-[var(--bg-subtle)]/55 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
              <InspectorMicroTabs<DetailSection>
                value={detailSection}
                onChange={setDetailSection}
                items={[
                  {
                    id: 'steps',
                    label: '执行步骤',
                    badge: currentTask?.steps?.length || undefined,
                  },
                  {
                    id: 'checkpoints',
                    label: '交接记录',
                    badge: currentTask?.handoffs?.length || currentTask?.handoff_count || undefined,
                  },
                  {
                    id: 'spec',
                    label: '方案与验收',
                  },
                ]}
              />
              {currentTask && (
                <div className="flex items-center gap-1.5">
                  <AetherSelect
                    size="sm"
                    value={currentTask.status}
                    onChange={async (v) => {
                      const updated = await api.updateTask(currentTask.id, {
                        ...currentTask,
                        status: v as TaskRecord['status'],
                      });
                      setTaskDetail(updated);
                      await loadData();
                    }}
                    options={STATUS_OPTIONS}
                  />
                  <button
                    type="button"
                    onClick={openEditTask}
                    className="p-1.5 rounded-md text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] cursor-pointer"
                    title="编辑任务属性"
                  >
                    <Pencil className="w-3.5 h-3.5" />
                  </button>
                  <ConfirmAction
                    label="删除"
                    onConfirm={async () => {
                      await api.deleteTask(currentTask.id);
                      await loadData();
                      toast('任务已删除');
                    }}
                  />
                </div>
              )}
            </div>

            {!currentTask ? (
              <div className="flex-1 flex flex-col items-center justify-center p-12 text-center space-y-2">
                <ListChecks className="w-7 h-7 text-[var(--text-muted)]/60" />
                <div className="text-[14px] font-medium text-[var(--text-sub)]">选择或新建一项任务</div>
              </div>
            ) : (
              <motion.div
                key={currentTask.id}
                initial={{ opacity: 0.72, y: 4 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ duration: 0.16, ease: EASE_OUT_EXPO }}
                className="flex-1 overflow-y-auto"
              >
                {/* Task Header & Context Bindings */}
                <div className="px-5 py-4 border-b border-[var(--border-subtle)] space-y-3">
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between gap-3 flex-wrap">
                      <h1 className="text-[16.5px] font-semibold text-[var(--text-main)] tracking-tight">
                        {currentTask.title}
                      </h1>
                      {(currentTask.steps || []).length > 0 && (() => {
                        const done = (currentTask.steps || []).filter((s) => s.status === 'done').length;
                        const total = (currentTask.steps || []).length;
                        const pct = Math.round((done / total) * 100);
                        return (
                          <div className="inline-flex items-center gap-2 px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-subtle)]/70 font-mono-num text-[11.5px] shrink-0">
                            <div className="w-16 h-1.5 rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                              <div
                                className={`h-full rounded-full transition-[width] duration-300 ${
                                  pct === 100 ? 'bg-emerald-500' : 'bg-[var(--accent-primary)]'
                                }`}
                                style={{ width: `${pct}%` }}
                              />
                            </div>
                            <span className={pct === 100 ? 'text-emerald-500 font-semibold' : 'text-[var(--text-main)] font-medium'}>
                              <AnimatedNumber value={pct} />%
                            </span>
                            <span className="text-[var(--text-muted)]">
                              ({done}/{total})
                            </span>
                          </div>
                        );
                      })()}
                    </div>
                    {currentTask.goal && (
                      <p className="text-[13.5px] text-[var(--text-sub)] leading-relaxed">{currentTask.goal}</p>
                    )}
                  </div>

                  <div className="flex items-center gap-2 flex-wrap text-[12px]">
                    {/* Environment Selector + Branch Env Action */}
                    <div className="inline-flex items-center gap-1.5">
                      <span className="text-[var(--text-muted)]">运行环境:</span>
                      <AetherSelect
                        size="sm"
                        value={currentTask.env_id || ''}
                        onChange={async (envId) => {
                          const updated = await api.updateTask(currentTask.id, {
                            ...currentTask,
                            env_id: envId,
                          });
                          setTaskDetail(updated);
                          await loadData();
                          toast('已更新任务关联环境');
                        }}
                        options={[
                          { value: '', label: '未指定环境' },
                          ...environments.map((e) => ({ value: e.id, label: `${e.name} (${e.slug})` })),
                        ]}
                      />
                      {currentTask.env_id ? (
                        <>
                          <button
                            type="button"
                            onClick={() => onNavigate('environments')}
                            className="h-[26px] px-2 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                            title="查看关联环境详情"
                          >
                            <span>打开环境</span>
                            <ExternalLink className="w-3 h-3" />
                          </button>
                          {(() => {
                            const boundEnv = environments.find((e) => e.id === currentTask.env_id);
                            if (!boundEnv || (!boundEnv.verify_cmd && !boundEnv.health_url)) return null;
                            return (
                              <button
                                type="button"
                                disabled={runningVerify}
                                onClick={async () => {
                                  setRunningVerify(true);
                                  try {
                                    const res = await api.runEnvironmentVerify(boundEnv.id);
                                    setVerifyRes({ taskId: currentTask.id, res });
                                    toast(res.ok ? `验证通过 (${res.duration_ms}ms)` : '验证未通过', res.ok ? 'ok' : 'err');
                                  } catch (err: any) {
                                    toast(err?.message || '运行验证失败', 'err');
                                  } finally {
                                    setRunningVerify(false);
                                  }
                                }}
                                className="h-[26px] px-2 rounded-md bg-[var(--accent-soft)] border border-[var(--accent-border)] text-[var(--accent-primary)] hover:brightness-110 inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
                              >
                                {runningVerify ? <Loader2 className="w-3 h-3 animate-spin" /> : <Play className="w-3 h-3" />}
                                <span>运行验证</span>
                              </button>
                            );
                          })()}
                        </>
                      ) : null}
                      <AppTooltip content="为当前任务一键派生隔离端口与缓存前缀的专属分支环境">
                        <button
                          type="button"
                          onClick={handleForkBranchEnvForTask}
                          className="h-[26px] px-2 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                        >
                          <GitFork className="w-3 h-3" />
                          <span>创建分支环境</span>
                        </button>
                      </AppTooltip>
                    </div>

                    {/* Linked Repositories */}
                    {(currentTask.repo_ids?.length ? currentTask.repo_ids : [currentTask.workspace_id])
                      .filter(Boolean)
                      .map((wsId) => {
                        const ws = workspaces.find((w) => w.id === wsId);
                        if (!ws) return null;
                        return (
                          <button
                            key={ws.id}
                            type="button"
                            onClick={() => {
                              onSelectWorkspace(ws.id);
                              onNavigate('projects:code');
                            }}
                            className="h-[26px] px-2 rounded-md bg-[var(--bg-subtle)] hover:bg-[var(--bg-hover)] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                          >
                            <FolderGit2 className="w-3 h-3" />
                            <span>{ws.name}</span>
                          </button>
                        );
                      })}

                    {currentTask.branch && (
                      <span className="h-[26px] px-2 rounded-md bg-[var(--bg-subtle)] font-code text-[var(--text-sub)] inline-flex items-center gap-1">
                        <GitBranch className="w-3 h-3" />
                        <span>{currentTask.branch}</span>
                      </span>
                    )}
                    {/* Linked Target Files (click to open directly in Code Preview) */}
                    {(currentTask.target_files || []).length > 0 && (
                      <div className="w-full flex items-center gap-1.5 flex-wrap pt-1">
                        <span className="text-[11.5px] text-[var(--text-muted)]">目标文件:</span>
                        {(currentTask.target_files || []).slice(0, 8).map((f) => (
                          <button
                            key={f}
                            type="button"
                            onClick={() => {
                              const wsId = currentTask.repo_ids?.[0] || currentTask.workspace_id;
                              if (wsId) onSelectWorkspace(wsId);
                              onNavigate(`code:file:${f}`);
                            }}
                            title={`在代码预览中打开 ${f}`}
                            className="h-[22px] px-2 rounded-md bg-[var(--bg-subtle)] hover:bg-[var(--accent-soft)] border border-[var(--border-subtle)] hover:border-[var(--accent-border)] font-code text-[11px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] inline-flex items-center gap-1 transition-colors cursor-pointer"
                          >
                            <FileText className="w-2.5 h-2.5 shrink-0" />
                            <span className="max-w-[220px] truncate">{f}</span>
                          </button>
                        ))}
                      </div>
                    )}

                    {/* Inline Environment Verify Result + 1-click Save as Handoff Checkpoint */}
                    {verifyRes && verifyRes.taskId === currentTask.id && (
                      <div className="w-full rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-subtle)]/50 px-3 py-2 flex items-center justify-between gap-2 flex-wrap">
                        <div className="flex items-center gap-2 text-[12px] min-w-0">
                          <span className={verifyRes.res.ok ? 'text-emerald-500 font-medium' : 'text-rose-400 font-medium'}>
                            {verifyRes.res.ok ? '环境验证通过' : `验证失败 (exit ${verifyRes.res.exit_code ?? -1})`}
                          </span>
                          <span className="font-mono-num text-[var(--text-muted)]">{verifyRes.res.duration_ms}ms</span>
                          {verifyRes.res.output && (
                            <span className="font-code text-[11.5px] text-[var(--text-sub)] truncate max-w-[360px]">
                              {verifyRes.res.output.trim().split('\n')[0]}
                            </span>
                          )}
                        </div>
                        <button
                          type="button"
                          onClick={async () => {
                            await api.appendCheckpoint({
                              plan_id: currentTask.id,
                              workspace_id: currentTask.workspace_id || activeWorkspace?.id || '',
                              env_id: currentTask.env_id || '',
                              branch: currentTask.branch || '',
                              author_agent: '环境验证',
                              title: verifyRes.res.ok ? '环境验证通过' : '环境验证失败',
                              summary: (verifyRes.res.output || '').slice(0, 600),
                              verify_status: verifyRes.res.ok ? 'passed' : 'failed',
                              files: currentTask.target_files || [],
                            });
                            await loadSelectedDetail(currentTask.id);
                            await loadData();
                            setVerifyRes(null);
                            toast('已写入交接记录');
                          }}
                          className="h-[24px] px-2 rounded-md bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] hover:border-[var(--accent-border)] text-[11.5px] text-[var(--text-main)] hover:text-[var(--accent-primary)] cursor-pointer shrink-0"
                        >
                          写入交接记录
                        </button>
                      </div>
                    )}
                  </div>
                </div>

                {/* Section 1: Execution Steps */}
                {detailSection === 'steps' && (
                  <div className="p-5 space-y-3">
                    {(currentTask.steps || []).length === 0 ? (
                      <div className="py-6 text-center text-[13px] text-[var(--text-muted)]">
                        尚未拆解执行步骤。可在下方快速添加，或由 Agent 通过 <code className="font-code">task_hub</code> 自动同步。
                      </div>
                    ) : (
                      <div className="divide-y divide-[var(--border-subtle)] rounded-xl border border-[var(--border-subtle)]">
                        {(currentTask.steps || []).map((step) => (
                          <div
                            key={step.id}
                            className="px-3.5 py-2.5 flex items-start justify-between gap-3 hover:bg-[var(--bg-subtle)]/35"
                          >
                            <button
                              type="button"
                              onClick={() => handleCycleStep(step)}
                              className="flex items-start gap-2.5 text-left min-w-0 flex-1 cursor-pointer group/step"
                            >
                              <motion.span
                                whileTap={{ scale: 0.8 }}
                                className="mt-0.5 shrink-0 inline-flex items-center justify-center"
                              >
                                <AnimatePresence mode="popLayout" initial={false}>
                                  {step.status === 'done' ? (
                                    <motion.span
                                      key="done"
                                      initial={{ scale: 0.55, opacity: 0 }}
                                      animate={{ scale: 1, opacity: 1 }}
                                      exit={{ scale: 0.55, opacity: 0 }}
                                      transition={{ duration: 0.14 }}
                                    >
                                      <CheckCircle2 className="w-4 h-4 text-emerald-500" />
                                    </motion.span>
                                  ) : step.status === 'in_progress' ? (
                                    <motion.span
                                      key="prog"
                                      initial={{ scale: 0.55, opacity: 0 }}
                                      animate={{ scale: 1, opacity: 1 }}
                                      exit={{ scale: 0.55, opacity: 0 }}
                                      transition={{ duration: 0.14 }}
                                    >
                                      <Clock className="w-4 h-4 text-sky-400" />
                                    </motion.span>
                                  ) : (
                                    <motion.span
                                      key="todo"
                                      initial={{ scale: 0.7, opacity: 0 }}
                                      animate={{ scale: 1, opacity: 1 }}
                                      exit={{ scale: 0.7, opacity: 0 }}
                                      transition={{ duration: 0.14 }}
                                    >
                                      <Circle className="w-4 h-4 text-[var(--text-muted)] group-hover/step:text-[var(--text-sub)] transition-colors" />
                                    </motion.span>
                                  )}
                                </AnimatePresence>
                              </motion.span>
                              <div className="min-w-0 space-y-0.5">
                                <div
                                  className={`text-[13.5px] transition-colors ${
                                    step.status === 'done'
                                      ? 'line-through text-[var(--text-muted)]'
                                      : 'text-[var(--text-main)]'
                                  }`}
                                >
                                  {step.title}
                                </div>
                                {step.note && (
                                  <div className="text-[12px] text-[var(--text-sub)]">{step.note}</div>
                                )}
                              </div>
                            </button>
                            <button
                              type="button"
                              onClick={async () => {
                                const next = (currentTask.steps || []).filter((x) => x.id !== step.id);
                                const updated = await api.updateTask(currentTask.id, {
                                  ...currentTask,
                                  steps: next,
                                });
                                setTaskDetail(updated);
                                await loadData();
                              }}
                              className="p-1 rounded text-[var(--text-muted)] hover:text-rose-400 cursor-pointer shrink-0"
                              title="移除步骤"
                            >
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          </div>
                        ))}
                      </div>
                    )}

                    <div className="flex items-center gap-2 pt-1">
                      <input
                        className="field-input"
                        placeholder="输入新步骤，按回车快速添加..."
                        value={newStepTitle}
                        onChange={(e) => setNewStepTitle(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            handleAddStep();
                          }
                        }}
                      />
                      <SecondaryButton onClick={handleAddStep}>添加步骤</SecondaryButton>
                    </div>
                  </div>
                )}

                {/* Section 2: Chronological Agent & Human Handoff Checkpoints */}
                {detailSection === 'checkpoints' && (
                  <div className="p-5 space-y-4">
                    <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-subtle)]/30 p-3.5 space-y-2.5">
                      <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                        <input
                          className="field-input sm:col-span-2"
                          placeholder="阶段标题"
                          value={cpTitle}
                          onChange={(e) => setCpTitle(e.target.value)}
                        />
                        <AetherSelect
                          value={cpVerify}
                          onChange={(v) => setCpVerify(v as '' | 'passed' | 'failed')}
                          options={[
                            { value: '', label: '验证状态：未标注' },
                            { value: 'passed', label: '验证通过' },
                            { value: 'failed', label: '验证未通过' },
                          ]}
                        />
                      </div>
                      <textarea
                        rows={2}
                        className="field-input"
                        placeholder="交接说明"
                        value={cpSummary}
                        onChange={(e) => setCpSummary(e.target.value)}
                      />
                      <div className="flex items-center justify-between gap-2">
                        <input
                          className="field-input font-code text-[12.5px]"
                          placeholder="涉及文件（逗号分隔）"
                          value={cpFilesRaw}
                          onChange={(e) => setCpFilesRaw(e.target.value)}
                        />
                        <PrimaryButton onClick={handleAppendTaskCheckpoint} className="shrink-0 whitespace-nowrap">
                          追加交接
                        </PrimaryButton>
                      </div>
                    </div>

                    {(currentTask.handoffs || []).length === 0 ? (
                      <div className="py-8 text-center text-[13px] text-[var(--text-muted)]">
                        暂无交接记录。每次会话切换或关键验证完成后，可在此沉淀阶段上下文。
                      </div>
                    ) : (
                      <div className="relative pl-4 space-y-3 before:content-[''] before:absolute before:left-[5px] before:top-3 before:bottom-3 before:w-px before:bg-[var(--border-subtle)]">
                        {(currentTask.handoffs || []).map((cp) => (
                          <div
                            key={cp.id}
                            className="relative rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] p-3.5 space-y-2"
                          >
                            <span
                              aria-hidden="true"
                              className={`absolute -left-[15px] top-4 w-2.5 h-2.5 rounded-full ring-2 ring-[var(--bg-surface-solid)] ${
                                cp.verify_status === 'passed'
                                  ? 'bg-emerald-500'
                                  : cp.verify_status === 'failed'
                                  ? 'bg-rose-500'
                                  : 'bg-[var(--accent-primary)]'
                              }`}
                            />
                            <div className="flex items-center justify-between gap-2 flex-wrap">
                              <div className="flex items-center gap-2 flex-wrap">
                                {cp.author_agent && cp.author_agent !== '人工记录' ? (
                                  <Bot className="w-3.5 h-3.5 text-sky-400" />
                                ) : (
                                  <User className="w-3.5 h-3.5 text-[var(--text-sub)]" />
                                )}
                                <span className="text-[13.5px] font-semibold text-[var(--text-main)]">
                                  {cp.title}
                                </span>
                                {cp.author_agent && (
                                  <span className="px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[11.5px] text-[var(--text-sub)]">
                                    {cp.author_agent}
                                  </span>
                                )}
                                {cp.verify_status === 'passed' && (
                                  <span className="px-1.5 py-0.2 rounded bg-emerald-500/12 text-emerald-500 text-[11.5px] font-medium">
                                    验证通过
                                  </span>
                                )}
                                {cp.verify_status === 'failed' && (
                                  <span className="px-1.5 py-0.2 rounded bg-rose-500/12 text-rose-400 text-[11.5px] font-medium">
                                    验证未通过
                                  </span>
                                )}
                              </div>
                              <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">
                                {cp.created_at?.slice(0, 16).replace('T', ' ')}
                              </span>
                            </div>
                            {cp.summary && (
                              <p className="text-[13.5px] text-[var(--text-sub)] whitespace-pre-wrap leading-relaxed">
                                {cp.summary}
                              </p>
                            )}
                            {(cp.files || []).length > 0 && (
                              <div className="flex flex-wrap gap-1.5 pt-0.5">
                                {cp.files.map((f) => (
                                  <button
                                    key={f}
                                    type="button"
                                    onClick={() => {
                                      const wsId = currentTask.repo_ids?.[0] || currentTask.workspace_id;
                                      if (wsId) onSelectWorkspace(wsId);
                                      onNavigate(`code:file:${f}`);
                                    }}
                                    title={`在源码预览中打开 ${f}`}
                                    className="px-2 py-0.5 rounded-md bg-[var(--bg-subtle)] hover:bg-[var(--accent-soft)] border border-transparent hover:border-[var(--accent-border)] font-code text-[11.5px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] inline-flex items-center gap-1 transition-colors cursor-pointer"
                                  >
                                    <FileText className="w-3 h-3" />
                                    <span>{f}</span>
                                  </button>
                                ))}
                              </div>
                            )}
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}

                {/* Section 3: Technical Design & Acceptance Criteria */}
                {detailSection === 'spec' && (
                  <div className="p-5 space-y-4">
                    <div>
                      <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1.5">
                        技术方案与实现要点
                      </label>
                      <textarea
                        rows={6}
                        className="field-input font-code text-[13px]"
                        value={specDraft.design_md}
                        onChange={(e) => {
                          setSpecDraft((d) => ({ ...d, design_md: e.target.value }));
                          setSpecDirty(true);
                        }}
                      />
                    </div>
                    <div>
                      <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1.5">
                        验收标准
                      </label>
                      <textarea
                        rows={4}
                        className="field-input text-[13.5px]"
                        value={specDraft.acceptance_md}
                        onChange={(e) => {
                          setSpecDraft((d) => ({ ...d, acceptance_md: e.target.value }));
                          setSpecDirty(true);
                        }}
                      />
                    </div>
                    <div>
                      <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1.5">
                        涉及文件（逗号分隔）
                      </label>
                      <input
                        className="field-input font-code text-[12.5px]"
                        value={specDraft.target_files_raw}
                        onChange={(e) => {
                          setSpecDraft((d) => ({ ...d, target_files_raw: e.target.value }));
                          setSpecDirty(true);
                        }}
                      />
                    </div>
                    {specDirty && (
                      <div className="flex justify-end">
                        <PrimaryButton
                          onClick={async () => {
                            const updated = await api.updateTask(currentTask.id, {
                              ...currentTask,
                              design_md: specDraft.design_md,
                              acceptance_md: specDraft.acceptance_md,
                              target_files: specDraft.target_files_raw
                                .split(',')
                                .map((s) => s.trim())
                                .filter(Boolean),
                            });
                            setTaskDetail(updated);
                            setSpecDirty(false);
                            toast('方案与验收标准已保存');
                          }}
                        >
                          保存方案
                        </PrimaryButton>
                      </div>
                    )}
                  </div>
                )}
              </motion.div>
            )}
          </div>
        </div>
      )}

      {/* Modal 1: Create / Edit Task */}
      <CenterModal
        open={taskModalMode !== null}
        onClose={() => setTaskModalMode(null)}
        title={taskModalMode === 'create' ? '新建任务' : '编辑任务'}
        size="lg"
      >
        <div className="space-y-4">
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">任务标题</label>
            <input
              className="field-input"
              value={taskForm.title}
              onChange={(e) => setTaskForm((f) => ({ ...f, title: e.target.value }))}
            />
          </div>
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">目标概述</label>
            <textarea
              rows={2}
              className="field-input"
              value={taskForm.goal}
              onChange={(e) => setTaskForm((f) => ({ ...f, goal: e.target.value }))}
            />
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">关联环境</label>
              <AetherSelect
                value={taskForm.env_id}
                onChange={(v) => setTaskForm((f) => ({ ...f, env_id: v }))}
                options={[
                  { value: '', label: '暂不绑定' },
                  ...environments.map((e) => ({ value: e.id, label: `${e.name} (${e.slug})` })),
                ]}
              />
            </div>
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">Git 分支</label>
              <input
                className="field-input font-code"
                value={taskForm.branch}
                onChange={(e) => setTaskForm((f) => ({ ...f, branch: e.target.value }))}
              />
            </div>
          </div>
          {workspaces.length > 0 && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1.5">
                关联代码库
              </label>
              <div className="flex flex-wrap gap-1.5">
                {workspaces.map((w) => {
                  const checked = taskForm.repo_ids.includes(w.id);
                  return (
                    <button
                      key={w.id}
                      type="button"
                      onClick={() =>
                        setTaskForm((f) => ({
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
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">状态</label>
              <AetherSelect
                value={taskForm.status}
                onChange={(v) => setTaskForm((f) => ({ ...f, status: v as TaskRecord['status'] }))}
                options={STATUS_OPTIONS}
              />
            </div>
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">优先级</label>
              <AetherSelect
                value={taskForm.priority}
                onChange={(v) => setTaskForm((f) => ({ ...f, priority: v as TaskRecord['priority'] }))}
                options={[
                  { value: 'low', label: '普通' },
                  { value: 'medium', label: '常规' },
                  { value: 'high', label: '高优' },
                ]}
              />
            </div>
          </div>
          {taskModalMode === 'create' && (
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">
                执行步骤（每行一条）
              </label>
              <textarea
                rows={3}
                className="field-input"
                value={taskForm.steps_raw}
                onChange={(e) => setTaskForm((f) => ({ ...f, steps_raw: e.target.value }))}
              />
            </div>
          )}
          <div className="flex justify-end gap-2 pt-2">
            <SecondaryButton onClick={() => setTaskModalMode(null)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleSaveTaskModal}>保存</PrimaryButton>
          </div>
        </div>
      </CenterModal>

      {/* Modal 2: Standalone Session Checkpoint */}
      <CenterModal
        open={showCpModal}
        onClose={() => setShowCpModal(false)}
        title="记录会话交接"
        size="md"
      >
        <div className="space-y-3.5">
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">交接标题</label>
            <input
              className="field-input"
              value={standaloneForm.title}
              onChange={(e) => setStandaloneForm((f) => ({ ...f, title: e.target.value }))}
            />
          </div>
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">交接说明</label>
            <textarea
              rows={3}
              className="field-input"
              value={standaloneForm.summary}
              onChange={(e) => setStandaloneForm((f) => ({ ...f, summary: e.target.value }))}
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">关联环境</label>
              <AetherSelect
                value={standaloneForm.env_id}
                onChange={(v) => setStandaloneForm((f) => ({ ...f, env_id: v }))}
                options={[
                  { value: '', label: '不指定' },
                  ...environments.map((e) => ({ value: e.id, label: e.name })),
                ]}
              />
            </div>
            <div>
              <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1">关联代码库</label>
              <AetherSelect
                value={standaloneForm.workspace_id}
                onChange={(v) => setStandaloneForm((f) => ({ ...f, workspace_id: v }))}
                options={workspaces.map((w) => ({ value: w.id, label: w.name }))}
              />
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <SecondaryButton onClick={() => setShowCpModal(false)}>取消</SecondaryButton>
            <PrimaryButton
              onClick={async () => {
                if (!standaloneForm.title.trim()) {
                  toast('请填写交接标题', 'err');
                  return;
                }
                await api.appendCheckpoint({
                  title: standaloneForm.title.trim(),
                  summary: standaloneForm.summary.trim(),
                  workspace_id: standaloneForm.workspace_id,
                  env_id: standaloneForm.env_id,
                  branch: standaloneForm.branch,
                  author_agent: '人工记录',
                  verify_status: standaloneForm.verify_status,
                });
                setShowCpModal(false);
                setFilter('checkpoints');
                await loadData();
                toast('交接记录已保存');
              }}
            >
              保存
            </PrimaryButton>
          </div>
        </div>
      </CenterModal>
    </div>
  );
}
