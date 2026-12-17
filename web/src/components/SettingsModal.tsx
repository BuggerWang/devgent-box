import { useEffect, useState } from 'react';
import {
  Check,
  Copy,
  Database,
  ExternalLink,
  HardDrive,
  Info,
  Monitor,
  Moon,
  Palette,
  RefreshCw,
  Sparkles,
  Sun,
  Trash2,
} from 'lucide-react';
import { api, type AISettings, type AuditStorageStats } from '../lib/api';
import {
  CenterModal,
  ConfirmAction,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  useToast,
} from './Primitives';

export type SettingsTab = 'appearance' | 'ai' | 'storage' | 'about';
export type ThemeMode = 'dark' | 'light' | 'system';
export type PaletteID = 'magpie' | 'claude' | 'linear';

export interface GatewayHealthInfo {
  status: string;
  version?: string;
  vault_mode?: string;
}

const PALETTES: {
  id: PaletteID;
  label: string;
  darkBg: string;
  darkSurface: string;
  lightBg: string;
  lightSurface: string;
  accent: string;
}[] = [
  {
    id: 'magpie',
    label: '曜石深松',
    darkBg: '#090b0e',
    darkSurface: '#13171e',
    lightBg: '#eef1f4',
    lightSurface: '#ffffff',
    accent: '#10b981',
  },
  {
    id: 'claude',
    label: '墨砚暖瓷',
    darkBg: '#11100e',
    darkSurface: '#1e1b18',
    lightBg: '#f0ece4',
    lightSurface: '#ffffff',
    accent: '#d97757',
  },
  {
    id: 'linear',
    label: '深海钛银',
    darkBg: '#0a0d12',
    darkSurface: '#151b26',
    lightBg: '#edf1f6',
    lightSurface: '#ffffff',
    accent: '#3b82f6',
  },
];

const AI_PRESETS = [
  { label: 'Ollama 本地', base_url: 'http://127.0.0.1:11434/v1', model: 'qwen2.5-coder:7b' },
  { label: 'DeepSeek', base_url: 'https://api.deepseek.com/v1', model: 'deepseek-chat' },
  { label: 'OpenAI 兼容', base_url: 'https://api.openai.com/v1', model: 'gpt-4o-mini' },
];

function fmtBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}

export function SettingsModal({
  open,
  initialTab = 'appearance',
  themeMode,
  resolvedLight,
  palette,
  health,
  onChangeThemeMode,
  onChangePalette,
  onAISettingsSaved,
  onClose,
}: {
  open: boolean;
  initialTab?: SettingsTab;
  themeMode: ThemeMode;
  resolvedLight: boolean;
  palette: PaletteID;
  health: GatewayHealthInfo | null;
  onChangeThemeMode: (mode: ThemeMode) => void;
  onChangePalette: (p: PaletteID) => void;
  onAISettingsSaved?: (saved: AISettings) => void;
  onClose: () => void;
}) {
  const toast = useToast();
  const [tab, setTab] = useState<SettingsTab>(initialTab);

  // AI Model settings
  const [aiSettings, setAiSettings] = useState<AISettings | null>(null);
  const [aiForm, setAiForm] = useState({ base_url: '', model: '', api_key: '' });
  const [aiLoading, setAiLoading] = useState(false);
  const [aiSaving, setAiSaving] = useState(false);

  // Storage stats
  const [storage, setStorage] = useState<AuditStorageStats | null>(null);
  const [storageLoading, setStorageLoading] = useState(false);
  const [compactingDays, setCompactingDays] = useState<number | null>(null);

  const isMac = /Mac|iPhone|iPad/.test(navigator.platform);
  const mcpUrl = `${window.location.origin}/mcp`;

  useEffect(() => {
    if (open) {
      setTab(initialTab);
    }
  }, [open, initialTab]);

  const loadAI = async () => {
    setAiLoading(true);
    try {
      const cfg = await api.getAISettings();
      setAiSettings(cfg);
      setAiForm({ base_url: cfg.base_url || '', model: cfg.model || '', api_key: '' });
    } catch {
      // ignore if unavailable
    } finally {
      setAiLoading(false);
    }
  };

  const loadStorage = async () => {
    setStorageLoading(true);
    try {
      const st = await api.getAuditStorage();
      setStorage(st);
    } catch {
      // ignore
    } finally {
      setStorageLoading(false);
    }
  };

  useEffect(() => {
    if (!open) return;
    if (tab === 'ai' && !aiSettings && !aiLoading) loadAI();
    if (tab === 'storage') loadStorage();
  }, [open, tab]);

  const handleSaveAI = async () => {
    setAiSaving(true);
    try {
      const saved = await api.saveAISettings({
        base_url: aiForm.base_url.trim(),
        model: aiForm.model.trim(),
        api_key: aiForm.api_key.trim() || undefined,
      });
      setAiSettings(saved);
      setAiForm({ base_url: saved.base_url || '', model: saved.model || '', api_key: '' });
      onAISettingsSaved?.(saved);
      toast('AI 模型配置已保存');
    } catch (e: any) {
      toast(e?.message || '保存失败', 'err');
    } finally {
      setAiSaving(false);
    }
  };

  const handleCompact = async (days: number) => {
    setCompactingDays(days);
    try {
      const res = await api.compactAuditPayloads(days, true);
      setStorage(res.storage);
      toast(
        res.cleared_rows > 0
          ? `已清理 ${res.cleared_rows} 条审计载荷，释放 ${fmtBytes(res.freed_bytes)}`
          : '没有可清理的历史载荷'
      );
    } catch (e: any) {
      toast(e?.message || '清理失败', 'err');
    } finally {
      setCompactingDays(null);
    }
  };

  const navItems: { id: SettingsTab; label: string; icon: typeof Palette }[] = [
    { id: 'appearance', label: '外观', icon: Palette },
    { id: 'ai', label: 'AI 模型', icon: Sparkles },
    { id: 'storage', label: '存储清理', icon: HardDrive },
    { id: 'about', label: '关于与网关', icon: Info },
  ];

  return (
    <CenterModal
      open={open}
      title="设置"
      size="lg"
      onClose={onClose}
      footer={
        tab === 'ai' ? (
          <div className="flex items-center justify-between gap-3">
            <span className="text-[12px] text-[var(--text-muted)]">
              {aiSettings?.base_url ? '已配置全局内置模型' : '未配置时仅使用规则扫描'}
            </span>
            <div className="flex items-center gap-2">
              <SecondaryButton onClick={onClose}>关闭</SecondaryButton>
              <PrimaryButton onClick={handleSaveAI} disabled={aiSaving}>
                {aiSaving ? '保存中...' : '保存配置'}
              </PrimaryButton>
            </div>
          </div>
        ) : (
          <div className="flex justify-end">
            <SecondaryButton onClick={onClose}>关闭</SecondaryButton>
          </div>
        )
      }
    >
      <div className="flex flex-col sm:flex-row gap-5 min-h-[340px]">
        {/* Left Category Rail */}
        <div className="sm:w-[144px] shrink-0 flex sm:flex-col gap-1 overflow-x-auto sm:overflow-visible pb-2 sm:pb-0 border-b sm:border-b-0 sm:border-r border-[var(--border-subtle)] sm:pr-3">
          {navItems.map((it) => {
            const Icon = it.icon;
            const active = tab === it.id;
            return (
              <button
                key={it.id}
                type="button"
                onClick={() => setTab(it.id)}
                className={`px-3 py-2 rounded-xl text-[13.5px] font-medium flex items-center gap-2.5 shrink-0 transition-colors cursor-pointer ${
                  active
                    ? 'bg-[var(--pill-bg)] text-[var(--text-main)] border border-[var(--pill-active-border)]'
                    : 'text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] border border-transparent'
                }`}
              >
                <Icon className={`w-4 h-4 shrink-0 ${active ? 'text-[var(--accent-primary)]' : 'text-[var(--text-muted)]'}`} />
                <span>{it.label}</span>
              </button>
            );
          })}
        </div>

        {/* Right Detail Pane */}
        <div className="flex-1 min-w-0 space-y-5">
          {tab === 'appearance' && (
            <>
              <div className="space-y-2.5">
                <div className="text-[13px] font-semibold text-[var(--text-main)]">显示模式</div>
                <SegmentedTabs
                  value={themeMode}
                  onChange={onChangeThemeMode}
                  items={[
                    { id: 'dark', label: '暗色' },
                    { id: 'light', label: '亮色' },
                    { id: 'system', label: '跟随系统' },
                  ]}
                />
                <div className="flex items-center gap-2 text-[12px] text-[var(--text-muted)]">
                  {themeMode === 'system' ? (
                    <Monitor className="w-3.5 h-3.5" />
                  ) : resolvedLight ? (
                    <Sun className="w-3.5 h-3.5" />
                  ) : (
                    <Moon className="w-3.5 h-3.5" />
                  )}
                  <span>
                    {themeMode === 'system'
                      ? `当前随系统自动切换为${resolvedLight ? '亮色' : '暗色'}`
                      : `当前使用${resolvedLight ? '亮色' : '暗色'}模式`}
                  </span>
                </div>
              </div>

              <div className="space-y-2.5 pt-1 border-t border-[var(--border-subtle)]">
                <div className="text-[13px] font-semibold text-[var(--text-main)] pt-3">主题配色</div>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  {PALETTES.map((p) => {
                    const active = palette === p.id;
                    const bg = resolvedLight ? p.lightBg : p.darkBg;
                    const surface = resolvedLight ? p.lightSurface : p.darkSurface;
                    return (
                      <button
                        key={p.id}
                        type="button"
                        onClick={() => onChangePalette(p.id)}
                        className={`p-3 rounded-xl border text-left space-y-2.5 transition-[border-color,box-shadow] duration-150 cursor-pointer ${
                          active
                            ? 'border-[var(--accent-primary)] ring-2 ring-[var(--accent-soft)] bg-[var(--bg-elevated)]/40'
                            : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--input-bg)]'
                        }`}
                      >
                        {/* Mini UI Swatch Preview */}
                        <div
                          className="h-14 rounded-lg border border-black/10 p-2 flex flex-col justify-between overflow-hidden"
                          style={{ backgroundColor: bg }}
                        >
                          <div className="flex items-center gap-1.5">
                            <span className="w-2 h-2 rounded-full" style={{ backgroundColor: p.accent }} />
                            <span className="h-1.5 w-10 rounded-full opacity-30" style={{ backgroundColor: p.accent }} />
                          </div>
                          <div className="grid grid-cols-3 gap-1.5">
                            <div className="h-5 rounded" style={{ backgroundColor: surface }} />
                            <div className="col-span-2 h-5 rounded" style={{ backgroundColor: surface }} />
                          </div>
                        </div>
                        <div className="flex items-center justify-between gap-1.5">
                          <span className="text-[13px] font-medium text-[var(--text-main)]">{p.label}</span>
                          {active && <Check className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />}
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>
            </>
          )}

          {tab === 'ai' && (
            <div className="space-y-4">
              <div className="flex items-center justify-between gap-2 flex-wrap">
                <div className="text-[12.5px] text-[var(--text-muted)]">
                  用于网关内部的「项目 AI 识别」与「AI 规划生成」，兼容任意 OpenAI 接口。
                </div>
                <div className="flex items-center gap-1.5 flex-wrap">
                  {AI_PRESETS.map((preset) => (
                    <button
                      key={preset.label}
                      type="button"
                      onClick={() => setAiForm((f) => ({ ...f, base_url: preset.base_url, model: preset.model }))}
                      className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[11.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
                    >
                      {preset.label}
                    </button>
                  ))}
                </div>
              </div>

              {aiLoading ? (
                <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">读取配置中...</div>
              ) : (
                <div className="space-y-3.5">
                  <div>
                    <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">Base URL</label>
                    <input
                      value={aiForm.base_url}
                      onChange={(e) => setAiForm({ ...aiForm, base_url: e.target.value })}
                      placeholder="http://127.0.0.1:11434/v1"
                      className="field-input font-code text-[13px]"
                    />
                  </div>
                  <div>
                    <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">Model</label>
                    <input
                      value={aiForm.model}
                      onChange={(e) => setAiForm({ ...aiForm, model: e.target.value })}
                      placeholder="deepseek-chat / gpt-4o-mini / qwen2.5-coder:7b"
                      className="field-input font-code text-[13px]"
                    />
                  </div>
                  <div>
                    <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">
                      API Key（可选{aiSettings?.has_api_key ? ' · 已加密保存' : ''}）
                    </label>
                    <input
                      type="password"
                      autoComplete="new-password"
                      value={aiForm.api_key}
                      onChange={(e) => setAiForm({ ...aiForm, api_key: e.target.value })}
                      placeholder={aiSettings?.has_api_key ? '留空保持不变' : '本地免鉴权可留空'}
                      className="field-input font-code text-[13px]"
                    />
                  </div>
                </div>
              )}
            </div>
          )}

          {tab === 'storage' && (
            <div className="space-y-4">
              <div className="flex items-center justify-between gap-2">
                <div className="text-[13px] font-semibold text-[var(--text-main)] flex items-center gap-2">
                  <Database className="w-4 h-4 text-[var(--accent-primary)]" />
                  <span>本地存储概览</span>
                </div>
                <button
                  type="button"
                  onClick={loadStorage}
                  disabled={storageLoading}
                  className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] flex items-center gap-1.5 transition-colors cursor-pointer"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${storageLoading ? 'animate-spin' : ''}`} /> 刷新
                </button>
              </div>

              <div className="grid grid-cols-3 gap-3 font-mono-num">
                <div className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/45">
                  <div className="text-[11.5px] text-[var(--text-muted)]">主库体积</div>
                  <div className="mt-1 text-[17px] font-semibold text-[var(--text-main)]">
                    {storage ? fmtBytes(storage.db_bytes) : '—'}
                  </div>
                </div>
                <div className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/45">
                  <div className="text-[11.5px] text-[var(--text-muted)]">审计载荷</div>
                  <div className="mt-1 text-[17px] font-semibold text-sky-400">
                    {storage ? fmtBytes(storage.payload_bytes) : '—'}
                  </div>
                </div>
                <div className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/45">
                  <div className="text-[11.5px] text-[var(--text-muted)]">审计记录</div>
                  <div className="mt-1 text-[17px] font-semibold text-[var(--text-main)]">
                    {storage ? storage.total_rows.toLocaleString() : '—'}
                  </div>
                </div>
              </div>

              <div className="p-4 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/30 space-y-3">
                <div className="text-[12.5px] text-[var(--text-sub)] leading-relaxed">
                  清理仅移除入参与返回预览大载荷并执行 SQLite VACUUM 回收空间，保留所有调用次数、耗时与 Token 热力图统计。
                </div>
                <div className="flex items-center gap-2 flex-wrap">
                  <SecondaryButton
                    disabled={compactingDays !== null}
                    onClick={() => handleCompact(30)}
                    className="py-1.5 px-3 text-[12.5px]"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    {compactingDays === 30 ? '清理中...' : '清理 30 天前载荷'}
                  </SecondaryButton>
                  <SecondaryButton
                    disabled={compactingDays !== null}
                    onClick={() => handleCompact(7)}
                    className="py-1.5 px-3 text-[12.5px]"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    {compactingDays === 7 ? '清理中...' : '清理 7 天前载荷'}
                  </SecondaryButton>
                  <ConfirmAction
                    iconOnly={false}
                    label="清理全部载荷"
                    className="px-3 py-1.5 border border-rose-500/30 rounded-xl text-[12.5px] text-rose-400 hover:bg-rose-500/10"
                    onConfirm={() => handleCompact(0)}
                  />
                </div>
                {storage?.oldest_ts && (
                  <div className="text-[11.5px] font-mono-num text-[var(--text-muted)]">
                    最早记录：{storage.oldest_ts.replace('T', ' ').slice(0, 19)} · 含载荷 {storage.rows_with_payload} 条
                  </div>
                )}
              </div>
            </div>
          )}

          {tab === 'about' && (
            <div className="space-y-4">
              <div className="divide-y divide-[var(--border-subtle)] rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/30 px-4 text-[13px]">
                <div className="py-2.5 flex items-center justify-between gap-3">
                  <span className="text-[var(--text-muted)]">版本</span>
                  <span className="font-code font-medium text-[var(--text-main)]">
                    {health?.version ? `v${health.version.replace(/^v/i, '')}` : 'v0.1.0'}
                  </span>
                </div>
                <div className="py-2.5 flex items-center justify-between gap-3">
                  <span className="text-[var(--text-muted)]">密库加密</span>
                  <span className="font-code text-emerald-400">{health?.vault_mode || 'AES-256-GCM'}</span>
                </div>
                <div className="py-2.5 flex items-center justify-between gap-3">
                  <span className="text-[var(--text-muted)] shrink-0">MCP 端点</span>
                  <div className="flex items-center gap-2 min-w-0">
                    <span className="font-code text-[12.5px] text-[var(--text-main)] truncate">{mcpUrl}</span>
                    <button
                      type="button"
                      onClick={async () => {
                        await navigator.clipboard.writeText(mcpUrl).catch(() => {});
                        toast(`已复制 ${mcpUrl}`);
                      }}
                      className="p-1 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer shrink-0"
                      title="复制 MCP 端点"
                    >
                      <Copy className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              </div>

              <div className="space-y-2">
                <div className="text-[12.5px] font-semibold text-[var(--text-sub)]">常用快捷键</div>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 text-[12.5px]">
                  {[
                    { key: isMac ? '⌘ K' : 'Ctrl K', desc: '快捷导航' },
                    { key: isMac ? '⌘ ↵' : 'Ctrl ↵', desc: '执行查询' },
                    { key: 'Esc', desc: '关闭浮层' },
                  ].map((sc) => (
                    <div
                      key={sc.desc}
                      className="px-3 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/30 flex items-center justify-between gap-2"
                    >
                      <span className="text-[var(--text-sub)]">{sc.desc}</span>
                      <kbd className="font-code text-[11px] px-1.5 py-0.5 rounded bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] text-[var(--text-main)]">
                        {sc.key}
                      </kbd>
                    </div>
                  ))}
                </div>
              </div>

              <div className="pt-1 flex items-center gap-3 text-[12.5px]">
                <a
                  href="https://github.com/BuggerWang/devgent-box"
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1.5 text-[var(--accent-primary)] hover:underline"
                >
                  GitHub 仓库 <ExternalLink className="w-3.5 h-3.5" />
                </a>
                <span className="text-[var(--border-bright)]">·</span>
                <a
                  href="https://github.com/BuggerWang/devgent-box/issues"
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1.5 text-[var(--text-sub)] hover:text-[var(--text-main)] hover:underline"
                >
                  提交 Issue <ExternalLink className="w-3.5 h-3.5" />
                </a>
              </div>
            </div>
          )}
        </div>
      </div>
    </CenterModal>
  );
}
