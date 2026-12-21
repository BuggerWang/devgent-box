import { useCallback, useEffect, useState } from 'react';
import { ShieldCheck } from 'lucide-react';
import { api, type CodeRule } from '../lib/api';
import { ConfirmAction, GlassCard, useToast } from './Primitives';

export function CodeRulesPanel({
  workspaceId,
  onRulesCountChange,
}: {
  workspaceId: string;
  onRulesCountChange?: (count: number) => void;
}) {
  const toast = useToast();
  const [rules, setRules] = useState<CodeRule[]>([]);
  const [newGlob, setNewGlob] = useState('');
  const [newRuleContent, setNewRuleContent] = useState('');
  const [rulesSync, setRulesSync] = useState<{
    workspace_path: string;
    targets: { id: string; label: string; rel_path: string; exists: boolean; managed_by_devgent: boolean }[];
    preview_markdown: string;
  } | null>(null);
  const [selectedRuleTargets, setSelectedRuleTargets] = useState<string[]>(['agents_md', 'claude_md', 'cursor_mdc']);
  const [syncingRules, setSyncingRules] = useState(false);
  const [showRulePreview, setShowRulePreview] = useState(false);

  const reload = useCallback(async () => {
    if (!workspaceId) return;
    const list = await api.listRules(workspaceId).catch(() => [] as CodeRule[]);
    setRules(list);
    onRulesCountChange?.(list.length);
    api.getRulesSyncStatus(workspaceId).then(setRulesSync).catch(() => {});
  }, [workspaceId, onRulesCountChange]);

  useEffect(() => {
    reload();
  }, [reload]);

  const addRule = async () => {
    const glob = newGlob.trim() || '**/*';
    const content = newRuleContent.trim();
    if (!content) {
      toast('请填写规范内容', 'err');
      return;
    }
    try {
      await api.createRule(workspaceId, { scope_glob: newGlob.trim(), content: newRuleContent.trim() });
      setNewGlob('');
      setNewRuleContent('');
      await reload();
      toast('已添加编码规范');
    } catch (e: any) {
      toast(e?.message || '添加失败', 'err');
    }
  };

  return (
    <div className="space-y-4">
      <GlassCard className="p-5 space-y-4">
        <div className="flex items-center justify-between gap-3 flex-wrap">
          <div className="flex items-center gap-2">
            <ShieldCheck className="w-4 h-4 text-[var(--accent-primary)]" />
            <span className="text-[14.5px] font-semibold">路径级编码规范 (scope_globs)</span>
          </div>
          <span className="text-[12px] text-[var(--text-muted)]">
            AI 调用 project_context 时会自动按文件路径注入对应约束
          </span>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-12 gap-2.5">
          <input
            value={newGlob}
            onChange={(e) => setNewGlob(e.target.value)}
            placeholder="internal/api/**"
            className="field-input md:col-span-4 font-code text-[12.5px]"
          />
          <input
            value={newRuleContent}
            onChange={(e) => setNewRuleContent(e.target.value)}
            placeholder="规范内容"
            className="field-input md:col-span-6 text-[13px]"
            onKeyDown={(e) => {
              if (e.key === 'Enter') addRule();
            }}
          />
          <button
            type="button"
            onClick={addRule}
            className="btn-press cta-primary md:col-span-2 py-2 rounded-xl text-[13px] cursor-pointer"
          >
            添加规范
          </button>
        </div>

        {rules.length === 0 ? (
          <div className="py-6 text-center text-[13px] text-[var(--text-muted)]">
            暂无路径编码规范，可按模块目录添加约束供 AI 自动遵守
          </div>
        ) : (
          <div className="space-y-2 pt-1">
            {rules.map((r) => (
              <div
                key={r.id}
                className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] flex items-start justify-between gap-4"
              >
                <div className="min-w-0">
                  <div className="font-code text-[12px] text-[var(--accent-primary)] font-medium">{r.scope_glob}</div>
                  <div className="text-[13.5px] text-[var(--text-main)] mt-1">{r.content}</div>
                </div>
                <ConfirmAction
                  onConfirm={async () => {
                    await api.deleteRule(r.id);
                    await reload();
                    toast('规范已删除');
                  }}
                />
              </div>
            ))}
          </div>
        )}
      </GlassCard>

      <GlassCard className="p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="text-[14.5px] font-semibold">跨 IDE 规则单一事实源同步</div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={async () => {
                try {
                  const st = await api.getRulesSyncStatus(workspaceId);
                  setRulesSync(st);
                  setShowRulePreview((v) => !v);
                } catch (e: any) {
                  toast(e?.message || '读取预览失败', 'err');
                }
              }}
              className="px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] text-[var(--text-sub)] cursor-pointer"
            >
              {showRulePreview ? '收起预览' : '预览生成内容'}
            </button>
            <button
              type="button"
              disabled={syncingRules || selectedRuleTargets.length === 0}
              onClick={async () => {
                setSyncingRules(true);
                try {
                  const res = await api.syncWorkspaceRules(workspaceId, selectedRuleTargets);
                  const st = await api.getRulesSyncStatus(workspaceId);
                  setRulesSync(st);
                  toast(`已同步到 ${res.synced.join('、')}`, 'ok');
                } catch (e: any) {
                  toast(e?.message || '规则同步失败', 'err');
                } finally {
                  setSyncingRules(false);
                }
              }}
              className="btn-press cta-primary px-3.5 py-1.5 rounded-xl text-[12.5px] disabled:opacity-45 cursor-pointer"
            >
              {syncingRules ? '同步中...' : `一键同步到所选 (${selectedRuleTargets.length})`}
            </button>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          {(rulesSync?.targets ?? [
            { id: 'agents_md', label: 'AGENTS.md (Codex / Antigravity / 通用)', rel_path: 'AGENTS.md', exists: false, managed_by_devgent: false },
            { id: 'claude_md', label: 'CLAUDE.md (Claude Code)', rel_path: 'CLAUDE.md', exists: false, managed_by_devgent: false },
            { id: 'cursor_mdc', label: 'Cursor Rules (.cursor/rules/devgent-box.mdc)', rel_path: '.cursor/rules/devgent-box.mdc', exists: false, managed_by_devgent: false },
            { id: 'windsurf', label: 'Windsurf (.windsurfrules)', rel_path: '.windsurfrules', exists: false, managed_by_devgent: false },
          ]).map((t) => {
            const checked = selectedRuleTargets.includes(t.id);
            return (
              <button
                key={t.id}
                type="button"
                onClick={() =>
                  setSelectedRuleTargets((prev) =>
                    prev.includes(t.id) ? prev.filter((x) => x !== t.id) : [...prev, t.id]
                  )
                }
                className={`p-3 rounded-xl border text-left flex items-center justify-between gap-3 transition cursor-pointer ${
                  checked
                    ? 'border-[var(--accent-cyan)] bg-sky-500/8'
                    : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)]'
                }`}
              >
                <div className="min-w-0">
                  <div className="text-[13px] font-medium text-[var(--text-main)] truncate">{t.label}</div>
                  <div className="font-code text-[11px] text-[var(--text-muted)] mt-0.5 truncate">{t.rel_path}</div>
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  {t.managed_by_devgent ? (
                    <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-500 font-mono-num">已托管</span>
                  ) : t.exists ? (
                    <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-500 font-mono-num">已存在</span>
                  ) : (
                    <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)] font-mono-num">未创建</span>
                  )}
                  <span className={`w-4 h-4 rounded-md border flex items-center justify-center text-[11px] ${checked ? 'border-[var(--accent-cyan)] bg-[var(--accent-cyan)] text-white' : 'border-[var(--border-bright)]'}`}>
                    {checked ? '✓' : ''}
                  </span>
                </div>
              </button>
            );
          })}
        </div>

        {showRulePreview && rulesSync?.preview_markdown && (
          <pre className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/60 font-code text-[11.5px] text-[var(--text-sub)] whitespace-pre-wrap overflow-x-auto max-h-60 leading-relaxed">
            {rulesSync.preview_markdown}
          </pre>
        )}
      </GlassCard>
    </div>
  );
}
