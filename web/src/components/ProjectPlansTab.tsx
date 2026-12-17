import { useMemo, useState } from 'react';
import {
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Circle,
  Clock,
  Copy,
  FileCode2,
  GitBranch,
  ListChecks,
  Pencil,
  Plus,
  Sparkles,
  Trash2,
} from 'lucide-react';
import {
  api,
  type AISettings,
  type PlanStep,
  type ProjectPlan,
  type Workspace,
} from '../lib/api';
import {
  AetherSelect,
  AetherSwitch,
  CenterModal,
  ConfirmAction,
  GlassCard,
  PrimaryButton,
  SecondaryButton,
  useToast,
} from './Primitives';

const PLAN_STATUS_META: Record<ProjectPlan['status'], { label: string; cls: string }> = {
  draft: { label: '草稿', cls: 'bg-[var(--bg-elevated)] text-[var(--text-sub)] border-[var(--border-subtle)]' },
  approved: { label: '已批准', cls: 'bg-indigo-500/12 text-indigo-400 border-indigo-500/25' },
  in_progress: { label: '实施中', cls: 'bg-amber-500/12 text-amber-500 border-amber-500/25' },
  completed: { label: '已完成', cls: 'bg-emerald-500/12 text-emerald-500 border-emerald-500/25' },
};

const NEXT_STEP_STATUS: Record<PlanStep['status'], PlanStep['status']> = {
  pending: 'in_progress',
  in_progress: 'done',
  done: 'pending',
  skipped: 'pending',
};

function StepIcon({ status }: { status: PlanStep['status'] }) {
  if (status === 'done') return <CheckCircle2 className="w-4 h-4 text-emerald-500 shrink-0" />;
  if (status === 'in_progress') return <Clock className="w-4 h-4 text-amber-500 shrink-0" />;
  return <Circle className="w-4 h-4 text-[var(--text-muted)] shrink-0" />;
}

export function ProjectPlansTab({
  workspace,
  currentBranch,
  plans,
  aiSettings,
  onReload,
  onOpenAISettings,
  onSwitchModel,
}: {
  workspace: Workspace;
  currentBranch: string;
  plans: ProjectPlan[];
  aiSettings: AISettings | null;
  onReload: () => Promise<void>;
  onOpenAISettings: () => void;
  onSwitchModel?: (nextModel: string) => void;
}) {
  const toast = useToast();
  const [statusFilter, setStatusFilter] = useState<string>('active');
  const [branchOnly, setBranchOnly] = useState(false);
  const [expandedMap, setExpandedMap] = useState<Record<string, boolean>>({});

  // Manual Editor Modal
  const [showEditModal, setShowEditModal] = useState(false);
  const [saving, setSaving] = useState(false);
  const [form, setForm] = useState<{
    id: string;
    title: string;
    branch: string;
    status: ProjectPlan['status'];
    goal: string;
    design_md: string;
    target_files_text: string;
    steps: PlanStep[];
    acceptance_md: string;
  }>({
    id: '',
    title: '',
    branch: currentBranch || '',
    status: 'approved',
    goal: '',
    design_md: '',
    target_files_text: '',
    steps: [{ id: 's1', title: '', status: 'pending' }],
    acceptance_md: '',
  });

  // AI Plan Generator Modal
  const [showAIModal, setShowAIModal] = useState(false);
  const [aiRequirement, setAiRequirement] = useState('');
  const [aiGenerating, setAiGenerating] = useState(false);

  const visiblePlans = useMemo(() => {
    return plans.filter((p) => {
      if (branchOnly && currentBranch && p.branch && p.branch !== currentBranch) return false;
      if (statusFilter === 'active') return p.status !== 'completed';
      if (statusFilter !== 'all' && p.status !== statusFilter) return false;
      return true;
    });
  }, [plans, statusFilter, branchOnly, currentBranch]);

  const openCreateModal = () => {
    setForm({
      id: '',
      title: '',
      branch: currentBranch || '',
      status: 'approved',
      goal: '',
      design_md: '',
      target_files_text: '',
      steps: [
        { id: 's1', title: '', status: 'pending' },
        { id: 's2', title: '', status: 'pending' },
      ],
      acceptance_md: '',
    });
    setShowEditModal(true);
  };

  const openEditModal = (p: ProjectPlan) => {
    setForm({
      id: p.id,
      title: p.title,
      branch: p.branch || '',
      status: p.status,
      goal: p.goal || '',
      design_md: p.design_md || '',
      target_files_text: (p.target_files ?? []).join('\n'),
      steps:
        p.steps && p.steps.length > 0
          ? p.steps.map((s) => ({ ...s }))
          : [{ id: 's1', title: '', status: 'pending' }],
      acceptance_md: p.acceptance_md || '',
    });
    setShowEditModal(true);
  };

  const handleSavePlan = async () => {
    if (!form.title.trim()) {
      toast('请填写规划标题', 'err');
      return;
    }
    setSaving(true);
    try {
      const targetFiles = form.target_files_text
        .split(/[\n,]/)
        .map((s) => s.trim())
        .filter(Boolean);
      const cleanSteps = form.steps
        .map((s, idx) => ({
          id: s.id || `s${idx + 1}`,
          title: s.title.trim(),
          status: s.status || 'pending',
          note: s.note?.trim() || '',
        }))
        .filter((s) => s.title !== '');

      await api.upsertPlan(workspace.id, {
        id: form.id || undefined,
        title: form.title.trim(),
        branch: form.branch.trim(),
        status: form.status,
        goal: form.goal.trim(),
        design_md: form.design_md.trim(),
        target_files: targetFiles,
        steps: cleanSteps,
        acceptance_md: form.acceptance_md.trim(),
      });
      toast('开发规划已保存，接入的 Agent 可直接读取执行');
      setShowEditModal(false);
      await onReload();
    } catch (e: any) {
      toast(e.message || '保存失败', 'err');
    } finally {
      setSaving(false);
    }
  };

  const handleCycleStep = async (plan: ProjectPlan, step: PlanStep) => {
    const next = NEXT_STEP_STATUS[step.status] ?? 'done';
    try {
      await api.updatePlanStep(plan.id, step.id, next, step.note || '');
      await onReload();
    } catch (e: any) {
      toast(e.message || '更新步骤失败', 'err');
    }
  };

  const handleGenerateAIPlan = async () => {
    if (!aiRequirement.trim()) {
      toast('请描述需求或要开发的功能', 'err');
      return;
    }
    if (!aiSettings?.base_url) {
      toast('请先配置 AI 接口', 'info');
      setShowAIModal(false);
      onOpenAISettings();
      return;
    }
    setAiGenerating(true);
    try {
      const created = await api.generateAIPlan(workspace.id, aiRequirement.trim(), currentBranch);
      toast(`已生成实施规划「${created.title}」`);
      setShowAIModal(false);
      setAiRequirement('');
      setExpandedMap((prev) => ({ ...prev, [created.id]: true }));
      await onReload();
    } catch (e: any) {
      toast(e.message || 'AI 生成规划失败', 'err');
    } finally {
      setAiGenerating(false);
    }
  };

  const copyAgentPrompt = async (p: ProjectPlan) => {
    const prompt = [
      `请严格按照 Devgent Box 中已落盘的开发规划执行任务：`,
      `- 项目：${workspace.name}（${workspace.path}）`,
      `- 规划标题：${p.title}（ID: ${p.id}）`,
      ``,
      `执行要求：`,
      `1. 先调用 MCP 工具 \`project_plan(action="get", id="${p.id}")\` 读取完整设计方案、目标文件清单、实施步骤和验收标准。`,
      `2. 优先使用 \`code_search\` 和 \`code_graph\` 定位关联模块和影响面，再开始编码。`,
      `3. 每完成一个步骤，立即调用 \`project_plan(action="update_step", id="${p.id}", step_id="...", status="done", note="变更简述")\` 同步勾选进度。`,
      `4. 全部步骤完成后按验收标准运行构建与测试验证。`,
    ].join('\n');
    try {
      await navigator.clipboard.writeText(prompt);
      toast('已复制 Agent 执行指令，直接粘贴给 Claude Code / Codex / Antigravity 即可按规划推进');
    } catch {
      toast('复制失败，请检查剪贴板权限', 'err');
    }
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden">
      {/* Toolbar */}
      <div className="shrink-0 flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex items-center gap-2 flex-wrap">
          <div className="inline-flex items-center p-1 rounded-xl bg-[var(--pill-bg)] border border-[var(--border-subtle)] gap-0.5 text-[12px]">
            {[
              { id: 'active', label: '待推进' },
              { id: 'all', label: `全部 (${plans.length})` },
              { id: 'in_progress', label: '实施中' },
              { id: 'completed', label: '已完成' },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setStatusFilter(item.id)}
                className={`px-2.5 py-1 rounded-lg font-medium transition cursor-pointer ${
                  statusFilter === item.id
                    ? 'bg-[var(--bg-surface)] text-[var(--text-main)] shadow-xs'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                }`}
              >
                {item.label}
              </button>
            ))}
          </div>

          {currentBranch && (
            <div className="flex items-center gap-2 pl-2 text-[12.5px] text-[var(--text-sub)]">
              <AetherSwitch checked={branchOnly} onChange={setBranchOnly} />
              <span>仅当前分支 ({currentBranch})</span>
            </div>
          )}
        </div>

        <div className="flex items-center gap-2">
          <SecondaryButton
            onClick={() => {
              if (!aiSettings?.base_url) {
                toast('请先配置 AI 接口（支持本地 Magpie / OpenAI 兼容端点）', 'info');
                onOpenAISettings();
                return;
              }
              setShowAIModal(true);
            }}
          >
            <Sparkles className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
            AI 生成规划
          </SecondaryButton>
          <PrimaryButton onClick={openCreateModal}>
            <Plus className="w-3.5 h-3.5" /> 新建规划
          </PrimaryButton>
        </div>
      </div>

      {/* Plans List */}
      <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-3">
        {visiblePlans.length === 0 ? (
          <GlassCard className="p-10 text-center space-y-3">
            <ListChecks className="w-8 h-8 mx-auto text-[var(--text-muted)] opacity-50" />
            <div className="text-[14px] font-medium text-[var(--text-main)]">
              {plans.length === 0 ? '还没有开发实施规划' : '当前筛选条件下暂无规划'}
            </div>
            <div className="flex items-center justify-center gap-2 pt-1">
              <SecondaryButton onClick={() => setShowAIModal(true)}>
                <Sparkles className="w-3.5 h-3.5" /> AI 结合图谱生成
              </SecondaryButton>
              <PrimaryButton onClick={openCreateModal}>
                <Plus className="w-3.5 h-3.5" /> 手动创建规划
              </PrimaryButton>
            </div>
          </GlassCard>
        ) : (
          visiblePlans.map((p) => {
            const st = PLAN_STATUS_META[p.status] ?? PLAN_STATUS_META.draft;
            const totalSteps = p.steps?.length ?? 0;
            const doneSteps = (p.steps ?? []).filter((s) => s.status === 'done' || s.status === 'skipped').length;
            const pct = totalSteps > 0 ? Math.round((doneSteps / totalSteps) * 100) : 0;
            const expanded = !!expandedMap[p.id];

            return (
              <GlassCard key={p.id} className="p-4 space-y-3">
                {/* Header Row */}
                <div className="flex items-start justify-between gap-3 flex-wrap">
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className={`text-[11px] font-medium px-2 py-0.5 rounded-md border ${st.cls}`}>
                        {st.label}
                      </span>
                      <span className="text-[14.5px] font-semibold text-[var(--text-main)]">{p.title}</span>
                      {p.branch && (
                        <span className="text-[11px] font-code px-2 py-0.5 rounded-md bg-[var(--bg-elevated)] text-[var(--text-sub)] flex items-center gap-1">
                          <GitBranch className="w-3 h-3" />
                          {p.branch}
                        </span>
                      )}
                      {p.author && (
                        <span className="text-[11px] text-[var(--text-muted)]">· {p.author}</span>
                      )}
                    </div>
                    {p.goal && <p className="text-[13px] text-[var(--text-sub)] leading-relaxed">{p.goal}</p>}
                  </div>

                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      type="button"
                      onClick={() => copyAgentPrompt(p)}
                      className="btn-press px-2.5 py-1.5 rounded-lg border border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-primary)] text-[12px] font-medium flex items-center gap-1.5 cursor-pointer"
                      title="复制执行提示词给 Claude Code / Codex / Antigravity"
                    >
                      <Copy className="w-3.5 h-3.5" />
                      交给 Agent
                    </button>
                    <button
                      type="button"
                      onClick={() => openEditModal(p)}
                      className="btn-press p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer"
                      title="编辑规划"
                    >
                      <Pencil className="w-3.5 h-3.5" />
                    </button>
                    <ConfirmAction
                      onConfirm={async () => {
                        await api.deletePlan(p.id);
                        toast('规划已删除');
                        await onReload();
                      }}
                    />
                  </div>
                </div>

                {/* Progress Bar & Target Files */}
                {totalSteps > 0 && (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-[11.5px] font-mono-num">
                      <span className="text-[var(--text-muted)]">实施进度（点击下方步骤可切换状态）</span>
                      <span className="text-[var(--text-main)] font-medium">
                        {doneSteps} / {totalSteps} ({pct}%)
                      </span>
                    </div>
                    <div className="h-1.5 rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                      <div
                        className="h-full rounded-full transition-[width] duration-300 ease-out"
                        style={{
                          width: `${pct}%`,
                          background: pct === 100 ? 'var(--accent-emerald)' : 'var(--accent-primary)',
                        }}
                      />
                    </div>
                  </div>
                )}

                {/* Interactive Steps Checklist */}
                {totalSteps > 0 && (
                  <div className="grid grid-cols-1 md:grid-cols-2 gap-1.5">
                    {p.steps.map((step) => (
                      <button
                        key={step.id}
                        type="button"
                        onClick={() => handleCycleStep(p, step)}
                        className={`text-left px-3 py-2 rounded-xl border transition flex items-start gap-2 cursor-pointer ${
                          step.status === 'done'
                            ? 'border-emerald-500/20 bg-emerald-500/5 text-[var(--text-muted)]'
                            : step.status === 'in_progress'
                            ? 'border-amber-500/30 bg-amber-500/8 text-[var(--text-main)]'
                            : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)] text-[var(--text-main)]'
                        }`}
                      >
                        <div className="mt-0.5">
                          <StepIcon status={step.status} />
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className={`text-[12.5px] leading-snug ${step.status === 'done' ? 'line-through' : 'font-medium'}`}>
                            {step.title}
                          </div>
                          {step.note && (
                            <div className="text-[11px] text-[var(--text-muted)] mt-0.5 truncate">{step.note}</div>
                          )}
                        </div>
                      </button>
                    ))}
                  </div>
                )}

                {/* Target Files + Collapsible Design/Acceptance Details */}
                <div className="flex flex-wrap items-center justify-between gap-2 pt-1 border-t border-[var(--border-subtle)]/70">
                  <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                    {(p.target_files ?? []).slice(0, 6).map((fp) => (
                      <span
                        key={fp}
                        className="font-code text-[11px] px-2 py-0.5 rounded-md bg-[var(--bg-elevated)] text-[var(--text-sub)] flex items-center gap-1"
                      >
                        <FileCode2 className="w-3 h-3 text-[var(--text-muted)]" />
                        {fp}
                      </span>
                    ))}
                    {(p.target_files?.length ?? 0) > 6 && (
                      <span className="text-[11px] text-[var(--text-muted)]">+{p.target_files.length - 6}</span>
                    )}
                  </div>

                  {(p.design_md || p.acceptance_md) && (
                    <button
                      type="button"
                      onClick={() => setExpandedMap((prev) => ({ ...prev, [p.id]: !prev[p.id] }))}
                      className="text-[12px] text-[var(--accent-primary)] flex items-center gap-1 hover:underline cursor-pointer shrink-0"
                    >
                      {expanded ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
                      {expanded ? '收起设计方案' : '查看设计与验收'}
                    </button>
                  )}
                </div>

                {expanded && (p.design_md || p.acceptance_md) && (
                  <div className="grid grid-cols-1 lg:grid-cols-2 gap-3 pt-1">
                    {p.design_md && (
                      <div className="space-y-1">
                        <div className="text-[11.5px] font-semibold text-[var(--text-sub)]">技术设计方案</div>
                        <pre className="text-[12px] font-code text-[var(--text-sub)] bg-[var(--bg-base)]/50 border border-[var(--border-subtle)] rounded-xl p-3 whitespace-pre-wrap leading-relaxed max-h-56 overflow-y-auto">
                          {p.design_md}
                        </pre>
                      </div>
                    )}
                    {p.acceptance_md && (
                      <div className="space-y-1">
                        <div className="text-[11.5px] font-semibold text-[var(--text-sub)]">验收标准</div>
                        <pre className="text-[12px] font-code text-[var(--text-sub)] bg-[var(--bg-base)]/50 border border-[var(--border-subtle)] rounded-xl p-3 whitespace-pre-wrap leading-relaxed max-h-56 overflow-y-auto">
                          {p.acceptance_md}
                        </pre>
                      </div>
                    )}
                  </div>
                )}
              </GlassCard>
            );
          })
        )}
      </div>

      {/* Modal: Create / Edit Plan */}
      <CenterModal
        open={showEditModal}
        title={form.id ? '编辑开发规划' : '新建开发规划'}
        onClose={() => setShowEditModal(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setShowEditModal(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleSavePlan} disabled={saving}>
              <Check className="w-4 h-4" />
              {saving ? '保存中...' : '保存规划'}
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5 max-h-[68vh] overflow-y-auto pr-1">
          <div className="grid grid-cols-1 sm:grid-cols-12 gap-3">
            <div className="sm:col-span-6">
              <label className="block text-[12px] text-[var(--text-sub)] mb-1">规划标题</label>
              <input
                value={form.title}
                onChange={(e) => setForm({ ...form, title: e.target.value })}
                placeholder="例如：订单导出支持异步任务与进度查询"
                className="field-input w-full text-[13px]"
              />
            </div>
            <div className="sm:col-span-3">
              <label className="block text-[12px] text-[var(--text-sub)] mb-1">状态</label>
              <AetherSelect
                value={form.status}
                onChange={(v) => setForm({ ...form, status: v as ProjectPlan['status'] })}
                options={[
                  { value: 'draft', label: '草稿' },
                  { value: 'approved', label: '已批准' },
                  { value: 'in_progress', label: '实施中' },
                  { value: 'completed', label: '已完成' },
                ]}
              />
            </div>
            <div className="sm:col-span-3">
              <label className="block text-[12px] text-[var(--text-sub)] mb-1">关联分支</label>
              <input
                value={form.branch}
                onChange={(e) => setForm({ ...form, branch: e.target.value })}
                placeholder="留空全局生效"
                className="field-input w-full font-code text-[12.5px]"
              />
            </div>
          </div>

          <div>
            <label className="block text-[12px] text-[var(--text-sub)] mb-1">核心目标 (Goal)</label>
            <input
              value={form.goal}
              onChange={(e) => setForm({ ...form, goal: e.target.value })}
              placeholder="一句话说明本次改动要解决的业务/技术问题"
              className="field-input w-full text-[13px]"
            />
          </div>

          {/* Steps Editor */}
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <label className="text-[12px] text-[var(--text-sub)]">实施步骤清单</label>
              <button
                type="button"
                onClick={() =>
                  setForm({
                    ...form,
                    steps: [...form.steps, { id: `s${form.steps.length + 1}`, title: '', status: 'pending' }],
                  })
                }
                className="text-[12px] text-[var(--accent-primary)] hover:underline flex items-center gap-1 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" /> 添加步骤
              </button>
            </div>
            <div className="space-y-1.5">
              {form.steps.map((step, idx) => (
                <div key={step.id + idx} className="flex items-center gap-2">
                  <span className="font-mono-num text-[11.5px] text-[var(--text-muted)] w-6 shrink-0">
                    #{idx + 1}
                  </span>
                  <input
                    value={step.title}
                    onChange={(e) => {
                      const next = [...form.steps];
                      next[idx] = { ...step, title: e.target.value };
                      setForm({ ...form, steps: next });
                    }}
                    placeholder={`步骤 ${idx + 1} 描述`}
                    className="field-input flex-1 py-1.5 text-[12.5px]"
                  />
                  {form.steps.length > 1 && (
                    <button
                      type="button"
                      onClick={() => setForm({ ...form, steps: form.steps.filter((_, i) => i !== idx) })}
                      className="p-1.5 rounded-lg text-[var(--text-muted)] hover:text-rose-500 cursor-pointer"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  )}
                </div>
              ))}
            </div>
          </div>

          <div>
            <label className="block text-[12px] text-[var(--text-sub)] mb-1">涉及目标文件（每行一个路径）</label>
            <textarea
              rows={3}
              value={form.target_files_text}
              onChange={(e) => setForm({ ...form, target_files_text: e.target.value })}
              placeholder={'internal/api/export.go\nweb/src/pages/ExportPage.tsx'}
              className="field-input w-full font-code text-[12px]"
            />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[12px] text-[var(--text-sub)] mb-1">技术设计要点 (Markdown)</label>
              <textarea
                rows={4}
                value={form.design_md}
                onChange={(e) => setForm({ ...form, design_md: e.target.value })}
                placeholder="接口契约、表结构、关键边界..."
                className="field-input w-full font-code text-[12px]"
              />
            </div>
            <div>
              <label className="block text-[12px] text-[var(--text-sub)] mb-1">验收标准 (Markdown)</label>
              <textarea
                rows={4}
                value={form.acceptance_md}
                onChange={(e) => setForm({ ...form, acceptance_md: e.target.value })}
                placeholder="- go test 全量通过\n- 前端构建无类型报错"
                className="field-input w-full font-code text-[12px]"
              />
            </div>
          </div>
        </div>
      </CenterModal>

      {/* Modal: AI Generate Implementation Plan */}
      <CenterModal
        open={showAIModal}
        title="AI 结合代码图谱生成实施规划"
        onClose={() => setShowAIModal(false)}
        footer={
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              {aiSettings?.base_url && (
                <AetherSelect
                  size="sm"
                  leadingDot
                  menuMinWidth={228}
                  ariaLabel="选择规划生成模型"
                  value={aiSettings.model || (aiSettings.models?.[0] ?? '')}
                  options={(() => {
                    const list = aiSettings.models ? [...aiSettings.models] : [];
                    const cur = aiSettings.model?.trim();
                    if (cur && !list.includes(cur)) list.unshift(cur);
                    return list.map((m) => ({ value: m, label: m }));
                  })()}
                  onChange={(m) => onSwitchModel?.(m)}
                  footerAction={{
                    label: '管理 AI 接口与拉取模型列表…',
                    onClick: () => {
                      setShowAIModal(false);
                      onOpenAISettings();
                    },
                  }}
                />
              )}
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <SecondaryButton onClick={() => setShowAIModal(false)}>取消</SecondaryButton>
              <PrimaryButton onClick={handleGenerateAIPlan} disabled={aiGenerating || !aiRequirement.trim()}>
                <Sparkles className={`w-4 h-4 ${aiGenerating ? 'animate-spin' : ''}`} />
                {aiGenerating ? '生成中...' : '生成规划'}
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div>
          <label className="block text-[12.5px] text-[var(--text-sub)] mb-1.5">描述你要开发的功能或改造目标</label>
          <textarea
            rows={5}
            value={aiRequirement}
            onChange={(e) => setAiRequirement(e.target.value)}
            placeholder="例如：为数据库查询增加只读慢查询超时保护（超过 5 秒自动取消），并在审计日志中记录慢查询标记..."
            className="field-input w-full text-[13px] leading-relaxed"
          />
        </div>
      </CenterModal>
    </div>
  );
}
