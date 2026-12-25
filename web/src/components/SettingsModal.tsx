import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { motion } from 'motion/react';
import {
  Blocks,
  Brain,
  Check,
  ChevronDown,
  Copy,
  Database,
  ExternalLink,
  FolderGit2,
  HardDrive,
  Info,
  Layers,
  Lock,
  Monitor,
  Moon,
  Palette,
  RefreshCw,
  Search,
  Server,
  ShieldCheck,
  Sparkles,
  Sun,
  Terminal,
  Trash2,
  Zap,
} from 'lucide-react';
import { api, type AISettings, type AuditStorageStats, type ModuleID, type ModulesSnapshot } from '../lib/api';
import { useI18n, type Locale } from '../lib/i18n';
import { TAB_LABELS } from '../modules/registry';
import { useAmbientFXMode, type AmbientFXMode } from './AmbientEffect';
import {
  AetherSwitch,
  CenterModal,
  ConfirmAction,
  EASE_OUT_EXPO,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  useFloatingPosition,
  useToast,
} from './Primitives';
import { AnimatedNumber, SlidingPill, SpotlightSurface } from './MotionCraft';

export type SettingsTab = 'appearance' | 'modules' | 'ai' | 'storage' | 'about';
export type ThemeMode = 'dark' | 'light' | 'system';
export type PaletteID = 'magpie' | 'claude' | 'linear' | 'celadon' | 'amethyst' | 'graphite' | 'amber' | 'rose' | 'nord';
export type UIStyleID = 'precision' | 'glass' | 'cyber' | 'brutal' | 'soft';

export const VALID_PALETTES: PaletteID[] = [
  'magpie',
  'claude',
  'linear',
  'celadon',
  'amethyst',
  'graphite',
  'amber',
  'rose',
  'nord',
];

export const VALID_UI_STYLES: UIStyleID[] = ['precision', 'glass', 'cyber', 'brutal', 'soft'];

const UI_STYLES: { id: UIStyleID; label: string; tag: string }[] = [
  { id: 'precision', label: '精工极简', tag: '1px 细线' },
  { id: 'glass', label: '液态玻璃', tag: '毛玻璃极光' },
  { id: 'cyber', label: '赛博终端', tag: '锐角网格' },
  { id: 'brutal', label: '硬核印刷', tag: '粗框硬影' },
  { id: 'soft', label: '柔光无框', tag: '大圆角柔影' },
];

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
    accent: '#2ce8a2',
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
  {
    id: 'celadon',
    label: '青釉寒玉',
    darkBg: '#080d0f',
    darkSurface: '#111a1e',
    lightBg: '#ebf2f3',
    lightSurface: '#ffffff',
    accent: '#14b8a6',
  },
  {
    id: 'amethyst',
    label: '暮紫玄晶',
    darkBg: '#0b0a10',
    darkSurface: '#15131f',
    lightBg: '#f0eff6',
    lightSurface: '#ffffff',
    accent: '#9d74f7',
  },
  {
    id: 'graphite',
    label: '素墨纯银',
    darkBg: '#09090b',
    darkSurface: '#141417',
    lightBg: '#f3f4f6',
    lightSurface: '#ffffff',
    accent: '#a1a1aa',
  },
  {
    id: 'amber',
    label: '琥珀熔金',
    darkBg: '#0b0a08',
    darkSurface: '#191611',
    lightBg: '#ece6db',
    lightSurface: '#ffffff',
    accent: '#f5a524',
  },
  {
    id: 'rose',
    label: '绯樱暮雪',
    darkBg: '#0d0b12',
    darkSurface: '#1a1624',
    lightBg: '#efe6e4',
    lightSurface: '#ffffff',
    accent: '#eb6f92',
  },
  {
    id: 'nord',
    label: '极光冰蓝',
    darkBg: '#0c1118',
    darkSurface: '#182130',
    lightBg: '#e2ebf4',
    lightSurface: '#ffffff',
    accent: '#7dd3fc',
  },
];

const AI_PRESETS = [
  { label: 'Ollama 本地', base_url: 'http://127.0.0.1:11434/v1', model: 'qwen2.5-coder:7b' },
  { label: 'DeepSeek', base_url: 'https://api.deepseek.com/v1', model: 'deepseek-chat' },
  { label: 'OpenAI 兼容', base_url: 'https://api.openai.com/v1', model: 'gpt-4o-mini' },
];

function normalizeBaseUrl(raw: string): string {
  let u = raw.trim().replace(/\/+$/, '');
  for (const suffix of ['/chat/completions', '/models']) {
    if (u.toLowerCase().endsWith(suffix)) {
      u = u.slice(0, -suffix.length).replace(/\/+$/, '');
    }
  }
  return u;
}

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
  uiStyle,
  health,
  moduleSnapshot,
  onChangeThemeMode,
  onChangePalette,
  onChangeUIStyle,
  onModulesChanged,
  onAISettingsSaved,
  onClose,
}: {
  open: boolean;
  initialTab?: SettingsTab;
  themeMode: ThemeMode;
  resolvedLight: boolean;
  palette: PaletteID;
  uiStyle: UIStyleID;
  health: GatewayHealthInfo | null;
  moduleSnapshot?: ModulesSnapshot | null;
  onChangeThemeMode: (mode: ThemeMode) => void;
  onChangePalette: (p: PaletteID) => void;
  onChangeUIStyle: (s: UIStyleID) => void;
  onModulesChanged?: (snap: ModulesSnapshot) => void;
  onAISettingsSaved?: (saved: AISettings) => void;
  onClose: () => void;
}) {
  const toast = useToast();
  const { locale, setLocale, t, tx } = useI18n();
  const [tab, setTab] = useState<SettingsTab>(initialTab);
  const [ambientFX, setAmbientFX] = useAmbientFXMode();
  const [modulesState, setModulesState] = useState<ModulesSnapshot | null>(moduleSnapshot ?? null);
  const [modulesSaving, setModulesSaving] = useState(false);

  // AI Model settings & fetched model catalog
  const [aiSettings, setAiSettings] = useState<AISettings | null>(null);
  const [aiForm, setAiForm] = useState({ base_url: '', model: '', api_key: '' });
  const [modelList, setModelList] = useState<string[]>([]);
  const [aiLoading, setAiLoading] = useState(false);
  const [aiSaving, setAiSaving] = useState(false);
  const [fetchingModels, setFetchingModels] = useState(false);

  // Floating model picker dropdown state
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const [modelQuery, setModelQuery] = useState('');
  const modelAnchorRef = useRef<HTMLDivElement>(null);
  const modelMenuRef = useRef<HTMLDivElement>(null);
  const modelSearchInputRef = useRef<HTMLInputElement>(null);
  const modelMenuPos = useFloatingPosition(modelMenuOpen, modelAnchorRef, {
    align: 'left',
    matchWidth: true,
    minWidth: 260,
    preferredMaxHeight: 268,
    gap: 6,
  });

  // Storage stats
  const [storage, setStorage] = useState<AuditStorageStats | null>(null);
  const [storageLoading, setStorageLoading] = useState(false);
  const [compactingDays, setCompactingDays] = useState<number | null>(null);

  const isMac = /Mac|iPhone|iPad/.test(navigator.platform);
  const mcpUrl = `${window.location.origin}/mcp`;

  useEffect(() => {
    if (open) {
      setTab(initialTab);
    } else {
      setModelMenuOpen(false);
    }
  }, [open, initialTab]);

  const loadAI = async () => {
    setAiLoading(true);
    try {
      const cfg = await api.getAISettings();
      setAiSettings(cfg);
      setAiForm({ base_url: cfg.base_url || '', model: cfg.model || '', api_key: '' });
      setModelList(cfg.models ?? []);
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
    if (moduleSnapshot) setModulesState(moduleSnapshot);
  }, [moduleSnapshot]);

  const loadModules = async () => {
    try {
      const snap = await api.getModules();
      setModulesState(snap);
      onModulesChanged?.(snap);
    } catch {
      // ignore if unavailable
    }
  };

  const applyModuleProfile = async (profileId: string) => {
    if (modulesSaving) return;
    setModulesSaving(true);
    try {
      const updated = await api.updateModules({ profile: profileId });
      setModulesState(updated);
      onModulesChanged?.(updated);
      const profName = updated.profiles.find((p) => p.id === profileId)?.name || profileId;
      toast(`已切换至「${profName}」模式，MCP 工具已实时同步`);
    } catch (e: any) {
      toast(e?.message || '切换模式失败', 'err');
    } finally {
      setModulesSaving(false);
    }
  };

  const toggleModule = async (id: ModuleID, enabled: boolean) => {
    if (modulesSaving || id === 'core') return;
    setModulesSaving(true);
    try {
      const updated = await api.updateModules({ toggle: { id, enabled } });
      setModulesState(updated);
      onModulesChanged?.(updated);
      const modName = updated.modules.find((m) => m.id === id)?.name || id;
      toast(`${enabled ? '已启用' : '已关闭'}「${modName}」`);
    } catch (e: any) {
      toast(e?.message || '更新模块失败', 'err');
    } finally {
      setModulesSaving(false);
    }
  };

  useEffect(() => {
    if (!open) return;
    if (tab === 'modules') loadModules();
    if (tab === 'ai' && !aiLoading) loadAI();
    if (tab === 'storage') loadStorage();
  }, [open, tab]);

  useEffect(() => {
    if (!modelMenuOpen) {
      setModelQuery('');
      return;
    }
    if (modelList.length > 8) {
      requestAnimationFrame(() => modelSearchInputRef.current?.focus());
    }
    const onOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      if (modelAnchorRef.current?.contains(target) || modelMenuRef.current?.contains(target)) return;
      setModelMenuOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        setModelMenuOpen(false);
      }
    };
    window.addEventListener('mousedown', onOutside);
    window.addEventListener('keydown', onKey, true);
    return () => {
      window.removeEventListener('mousedown', onOutside);
      window.removeEventListener('keydown', onKey, true);
    };
  }, [modelMenuOpen, modelList.length]);

  const filteredModels = useMemo(() => {
    const q = modelQuery.trim().toLowerCase();
    if (!q) return modelList;
    return modelList.filter((m) => m.toLowerCase().includes(q));
  }, [modelList, modelQuery]);

  const handleBaseUrlChange = (nextUrl: string) => {
    setAiForm((prev) => ({ ...prev, base_url: nextUrl }));
    const savedNorm = normalizeBaseUrl(aiSettings?.base_url || '');
    const nextNorm = normalizeBaseUrl(nextUrl);
    if (savedNorm && savedNorm.toLowerCase() === nextNorm.toLowerCase()) {
      setModelList(aiSettings?.models ?? []);
    } else {
      setModelList([]);
      setModelMenuOpen(false);
    }
  };

  const handleFetchModels = async () => {
    const base = aiForm.base_url.trim();
    if (!base) {
      toast('请先填写 Base URL', 'err');
      return;
    }
    setFetchingModels(true);
    try {
      const res = await api.fetchAIModels({
        base_url: base,
        api_key: aiForm.api_key.trim() || undefined,
      });
      const fetched = res.models ?? [];
      setModelList(fetched);
      if (fetched.length === 0) {
        toast('接口返回成功，但未发现可用模型，请手动输入模型名', 'info');
        return;
      }
      if (!aiForm.model.trim()) {
        setAiForm((prev) => ({ ...prev, model: fetched[0] }));
      }
      if (res.cached && aiSettings) {
        const updated = { ...aiSettings, models: fetched };
        setAiSettings(updated);
        onAISettingsSaved?.(updated);
      }
      setModelMenuOpen(true);
      toast(`已获取 ${fetched.length} 个可用模型`);
    } catch (e: any) {
      toast(e?.message || '获取模型列表失败', 'err');
    } finally {
      setFetchingModels(false);
    }
  };

  const handleSaveAI = async () => {
    setAiSaving(true);
    try {
      const cleanModel = aiForm.model.trim();
      const mergedModels =
        cleanModel && modelList.length > 0 && !modelList.includes(cleanModel)
          ? [cleanModel, ...modelList]
          : modelList;
      const saved = await api.saveAISettings({
        base_url: aiForm.base_url.trim(),
        model: cleanModel,
        models: mergedModels,
        api_key: aiForm.api_key.trim() || undefined,
      });
      setAiSettings(saved);
      setAiForm({ base_url: saved.base_url || '', model: saved.model || '', api_key: '' });
      setModelList(saved.models ?? []);
      setModelMenuOpen(false);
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
    { id: 'appearance', label: t('settings.tab.appearance'), icon: Palette },
    { id: 'modules', label: tx('功能模块', 'Modules'), icon: Blocks },
    { id: 'ai', label: t('settings.tab.ai'), icon: Sparkles },
    { id: 'storage', label: tx('存储清理', 'Storage'), icon: HardDrive },
    { id: 'about', label: tx('关于与网关', 'About & Gateway'), icon: Info },
  ];

  return (
    <CenterModal
      open={open}
      title={t('settings.title')}
      size="lg"
      onClose={onClose}
      footer={
        tab === 'ai' ? (
          <div className="flex items-center justify-between gap-3 min-h-[36px]">
            <span className="text-[12px] text-[var(--text-muted)] truncate min-w-0">
              {aiSettings?.base_url
                ? `${aiSettings.model || tx('已配置', 'Configured')}${
                    (aiSettings.models?.length ?? 0) > 0
                      ? ` · ${aiSettings.models!.length} ${tx('个模型', 'models')}`
                      : ''
                  }`
                : ''}
            </span>
            <div className="flex items-center gap-2 shrink-0">
              <SecondaryButton onClick={onClose}>{t('shell.close')}</SecondaryButton>
              <PrimaryButton onClick={handleSaveAI} disabled={aiSaving}>
                {aiSaving ? tx('保存中...', 'Saving...') : tx('保存配置', 'Save Settings')}
              </PrimaryButton>
            </div>
          </div>
        ) : (
          <div className="flex items-center justify-end min-h-[36px]">
            <SecondaryButton onClick={onClose}>{t('shell.close')}</SecondaryButton>
          </div>
        )
      }
    >
      <div className="flex flex-col sm:flex-row gap-5 sm:h-[448px] sm:max-h-[calc(86vh-160px)]">
        {/* Left Category Rail */}
        <div className="sm:w-[148px] shrink-0 flex sm:flex-col gap-1 overflow-x-auto sm:overflow-visible pb-2 sm:pb-0 border-b sm:border-b-0 sm:border-r border-[var(--border-subtle)] sm:pr-3">
          {navItems.map((it) => {
            const Icon = it.icon;
            const active = tab === it.id;
            return (
              <button
                key={it.id}
                type="button"
                onClick={() => setTab(it.id)}
                className={`relative px-3 py-2 rounded-xl text-[13.5px] font-medium flex items-center gap-2.5 shrink-0 transition-colors cursor-pointer ${
                  active
                    ? 'text-[var(--text-main)]'
                    : 'text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                }`}
              >
                {active && (
                  <SlidingPill
                    layoutId="settings-nav-pill"
                    className="bg-[var(--pill-bg)] border border-[var(--pill-active-border)] !rounded-xl"
                  />
                )}
                <Icon className={`relative z-10 w-4 h-4 shrink-0 ${active ? 'text-[var(--accent-primary)]' : 'text-[var(--text-muted)]'}`} />
                <span className="relative z-10">{it.label}</span>
              </button>
            );
          })}
        </div>

        {/* Right Detail Pane */}
        <motion.div
          key={tab}
          initial={{ opacity: 0.72, y: 4 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.15, ease: EASE_OUT_EXPO }}
          className="flex-1 min-w-0 sm:h-full sm:overflow-y-auto px-0.5 py-0.5 space-y-5"
        >
          {tab === 'appearance' && (
            <>
              <div className="space-y-2.5">
                <div className="text-[13px] font-semibold text-[var(--text-main)]">{t('settings.language')}</div>
                <SegmentedTabs<Locale>
                  value={locale}
                  onChange={setLocale}
                  items={[
                    { id: 'zh', label: '简体中文' },
                    { id: 'en', label: 'English' },
                  ]}
                />
                <div className="text-[12px] text-[var(--text-muted)]">{t('settings.languageHint')}</div>
              </div>

              <div className="space-y-2.5 pt-1 border-t border-[var(--border-subtle)]">
                <div className="pt-3 text-[13px] font-semibold text-[var(--text-main)]">{t('settings.themeMode')}</div>
                <SegmentedTabs
                  value={themeMode}
                  onChange={onChangeThemeMode}
                  items={[
                    { id: 'dark', label: t('settings.theme.dark') },
                    { id: 'light', label: t('settings.theme.light') },
                    { id: 'system', label: t('settings.theme.system') },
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
                      ? tx(
                          `当前随系统自动切换为${resolvedLight ? '亮色' : '暗色'}`,
                          `Following system (${resolvedLight ? 'Light' : 'Dark'})`
                        )
                      : tx(
                          `当前使用${resolvedLight ? '亮色' : '暗色'}模式`,
                          `Using ${resolvedLight ? 'Light' : 'Dark'} mode`
                        )}
                  </span>
                </div>
              </div>

              <div className="space-y-2.5 pt-1 border-t border-[var(--border-subtle)]">
                <div className="pt-3">
                  <span className="text-[13px] font-semibold text-[var(--text-main)]">{t('settings.uiStyle')}</span>
                </div>
                <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">
                  {UI_STYLES.map((st) => {
                    const active = uiStyle === st.id;
                    const isGlass = st.id === 'glass';
                    const isCyber = st.id === 'cyber';
                    const isBrutal = st.id === 'brutal';
                    const isSoft = st.id === 'soft';
                    return (
                      <button
                        key={st.id}
                        type="button"
                        onClick={() => onChangeUIStyle(st.id)}
                        className={`p-2 rounded-xl border text-left space-y-1.5 transition-[border-color,box-shadow,transform] duration-150 hover:-translate-y-[1px] cursor-pointer ${
                          active
                            ? 'border-[var(--accent-primary)] ring-2 ring-[var(--accent-soft)] bg-[var(--bg-elevated)]/40'
                            : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--input-bg)]'
                        }`}
                      >
                        {/* Architectural Style Miniature Preview */}
                        <div
                          className="relative h-10 overflow-hidden p-1.5 flex items-end gap-1"
                          style={{
                            borderRadius: isCyber ? 2 : isBrutal ? 4 : isSoft ? 10 : 7,
                            backgroundColor: 'var(--bg-base)',
                            backgroundImage: isGlass
                              ? 'radial-gradient(circle at 20% 20%, color-mix(in srgb, var(--accent-primary) 42%, transparent), transparent 72%), radial-gradient(circle at 85% 85%, color-mix(in srgb, var(--accent-indigo) 36%, transparent), transparent 70%)'
                              : isCyber
                              ? 'linear-gradient(to right, color-mix(in srgb, var(--accent-primary) 16%, transparent) 1px, transparent 1px), linear-gradient(to bottom, color-mix(in srgb, var(--accent-primary) 16%, transparent) 1px, transparent 1px)'
                              : undefined,
                            backgroundSize: isCyber ? '8px 8px' : undefined,
                            border: isBrutal
                              ? '1.5px solid var(--text-main)'
                              : isSoft
                              ? '1px solid transparent'
                              : '1px solid var(--border-subtle)',
                          }}
                        >
                          <div
                            className="w-1/3 h-full"
                            style={{
                              borderRadius: isCyber ? 1 : isBrutal ? 3 : isSoft ? 7 : 4,
                              backgroundColor: isGlass
                                ? 'color-mix(in srgb, var(--bg-surface-solid) 62%, transparent)'
                                : 'var(--bg-surface-solid)',
                              border: isBrutal
                                ? '1.2px solid var(--text-main)'
                                : isCyber
                                ? '1px solid color-mix(in srgb, var(--accent-primary) 55%, transparent)'
                                : isSoft
                                ? 'none'
                                : '1px solid var(--border-subtle)',
                              boxShadow: isBrutal
                                ? '2px 2px 0 var(--text-main)'
                                : isSoft
                                ? '0 3px 8px rgba(0,0,0,0.22)'
                                : undefined,
                            }}
                          />
                          <div
                            className="flex-1 h-full flex flex-col justify-between p-1"
                            style={{
                              borderRadius: isCyber ? 1 : isBrutal ? 3 : isSoft ? 7 : 4,
                              backgroundColor: isGlass
                                ? 'color-mix(in srgb, var(--bg-surface-solid) 66%, transparent)'
                                : 'var(--bg-surface-solid)',
                              border: isBrutal
                                ? '1.2px solid var(--text-main)'
                                : isCyber
                                ? '1px solid color-mix(in srgb, var(--accent-primary) 65%, transparent)'
                                : isSoft
                                ? 'none'
                                : '1px solid var(--border-subtle)',
                              boxShadow: isBrutal
                                ? '2px 2px 0 var(--text-main)'
                                : isSoft
                                ? '0 3px 8px rgba(0,0,0,0.22)'
                                : isGlass
                                ? 'inset 0 1px 0 rgba(255,255,255,0.28)'
                                : undefined,
                            }}
                          >
                            <span
                              className="block h-1 w-2/3 rounded-full"
                              style={{ backgroundColor: 'var(--accent-primary)' }}
                            />
                            <span
                              className="block h-1 w-full rounded-full opacity-30"
                              style={{ backgroundColor: 'var(--text-muted)' }}
                            />
                          </div>
                        </div>

                        <div className="flex items-center justify-between gap-1">
                          <span className="text-[11.5px] font-medium text-[var(--text-main)] truncate">{st.label}</span>
                          {active && (
                            <motion.span
                              initial={{ scale: 0.5, opacity: 0 }}
                              animate={{ scale: 1, opacity: 1 }}
                              transition={{ duration: 0.14 }}
                              className="inline-flex shrink-0"
                            >
                              <Check className="w-3 h-3 text-[var(--accent-primary)]" />
                            </motion.span>
                          )}
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>

              <div className="space-y-2.5 pt-1 border-t border-[var(--border-subtle)]">
                <div className="text-[13px] font-semibold text-[var(--text-main)] pt-3">主题配色</div>
                <div className="grid grid-cols-2 sm:grid-cols-3 gap-2.5">
                  {PALETTES.map((p) => {
                    const active = palette === p.id;
                    const bg = resolvedLight ? p.lightBg : p.darkBg;
                    const surface = resolvedLight ? p.lightSurface : p.darkSurface;
                    return (
                      <button
                        key={p.id}
                        type="button"
                        onClick={() => onChangePalette(p.id)}
                        className={`p-2.5 rounded-xl border text-left space-y-2 transition-[border-color,box-shadow,transform] duration-150 hover:-translate-y-[1px] cursor-pointer ${
                          active
                            ? 'border-[var(--accent-primary)] ring-2 ring-[var(--accent-soft)] bg-[var(--bg-elevated)]/40'
                            : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--input-bg)]'
                        }`}
                      >
                        {/* Mini UI Swatch Preview */}
                        <div
                          className="h-12 rounded-lg border border-black/10 p-2 flex flex-col justify-between overflow-hidden"
                          style={{ backgroundColor: bg }}
                        >
                          <div className="flex items-center gap-1.5">
                            <span className="w-2 h-2 rounded-full" style={{ backgroundColor: p.accent }} />
                            <span className="h-1.5 w-10 rounded-full opacity-35" style={{ backgroundColor: p.accent }} />
                          </div>
                          <div className="grid grid-cols-3 gap-1.5">
                            <div className="h-4 rounded" style={{ backgroundColor: surface }} />
                            <div className="col-span-2 h-4 rounded" style={{ backgroundColor: surface }} />
                          </div>
                        </div>
                        <div className="flex items-center justify-between gap-1.5">
                          <span className="text-[12.5px] font-medium text-[var(--text-main)]">{p.label}</span>
                          {active && (
                            <motion.span
                              initial={{ scale: 0.5, opacity: 0 }}
                              animate={{ scale: 1, opacity: 1 }}
                              transition={{ duration: 0.15 }}
                              className="inline-flex shrink-0"
                            >
                              <Check className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
                            </motion.span>
                          )}
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>

              <div className="space-y-2.5 pt-1 border-t border-[var(--border-subtle)]">
                <div className="flex items-center justify-between gap-2 pt-3">
                  <span className="text-[13px] font-semibold text-[var(--text-main)]">氛围微效</span>
                  <SegmentedTabs<AmbientFXMode>
                    value={ambientFX}
                    onChange={setAmbientFX}
                    items={[
                      { id: 'tech', label: '科技光尘' },
                      { id: 'snow', label: '冬日微雪' },
                      { id: 'off', label: '关闭' },
                    ]}
                  />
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
                      onClick={() => {
                        handleBaseUrlChange(preset.base_url);
                        setAiForm((f) => ({ ...f, base_url: preset.base_url, model: preset.model }));
                      }}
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
                      onChange={(e) => handleBaseUrlChange(e.target.value)}
                      placeholder="http://127.0.0.1:11434/v1"
                      className="field-input font-code text-[13px]"
                    />
                  </div>

                  <div>
                    <div className="flex items-center justify-between gap-2 mb-1">
                      <div className="flex items-center gap-2">
                        <label className="text-[12.5px] text-[var(--text-sub)]">Model</label>
                        {modelList.length > 0 && (
                          <span className="text-[11.5px] font-mono-num px-1.5 py-0.5 rounded-md bg-[var(--accent-soft)] text-[var(--accent-primary)]">
                            {modelList.length} 个可选
                          </span>
                        )}
                      </div>
                      <button
                        type="button"
                        onClick={handleFetchModels}
                        disabled={fetchingModels || !aiForm.base_url.trim()}
                        className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[11.5px] font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 transition-colors cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
                      >
                        <RefreshCw className={`w-3 h-3 ${fetchingModels ? 'animate-spin text-[var(--accent-primary)]' : ''}`} />
                        <span>{fetchingModels ? '获取中...' : modelList.length > 0 ? '刷新模型列表' : '获取模型列表'}</span>
                      </button>
                    </div>

                    <div ref={modelAnchorRef} className="relative">
                      <input
                        value={aiForm.model}
                        onChange={(e) => setAiForm({ ...aiForm, model: e.target.value })}
                        onFocus={() => {
                          if (modelList.length > 0) setModelMenuOpen(true);
                        }}
                        className={`field-input font-code text-[13px] ${modelList.length > 0 ? 'pr-9' : ''}`}
                      />
                      {modelList.length > 0 && (
                        <button
                          type="button"
                          aria-label="展开模型列表"
                          onClick={() => setModelMenuOpen((o) => !o)}
                          className="absolute right-2 top-1/2 -translate-y-1/2 p-1 rounded-md text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                        >
                          <ChevronDown className={`w-4 h-4 transition-transform duration-150 ${modelMenuOpen ? 'rotate-180 text-[var(--text-main)]' : ''}`} />
                        </button>
                      )}
                    </div>

                    {modelMenuOpen &&
                      modelList.length > 0 &&
                      modelMenuPos &&
                      typeof document !== 'undefined' &&
                      createPortal(
                        <div
                          ref={modelMenuRef}
                          style={{
                            position: 'fixed',
                            left: modelMenuPos.left,
                            width: modelMenuPos.width,
                            top: modelMenuPos.top,
                            bottom: modelMenuPos.bottom,
                            maxHeight: modelMenuPos.maxHeight,
                            boxShadow: 'var(--popover-shadow)',
                          }}
                          className="z-[95] rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] flex flex-col overflow-hidden"
                        >
                          {modelList.length > 8 && (
                            <div className="px-3 py-2 border-b border-[var(--border-subtle)] flex items-center gap-2 shrink-0">
                              <Search className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                              <input
                                ref={modelSearchInputRef}
                                value={modelQuery}
                                onChange={(e) => setModelQuery(e.target.value)}
                                placeholder={`在 ${modelList.length} 个模型中搜索...`}
                                className="w-full bg-transparent text-[12.5px] font-code text-[var(--text-main)] outline-none placeholder:text-[var(--text-muted)]"
                              />
                            </div>
                          )}
                          <div className="overflow-y-auto p-1.5 space-y-0.5">
                            {filteredModels.length === 0 ? (
                              <div className="px-3 py-3 text-center text-[12px] text-[var(--text-muted)]">
                                无匹配模型，可直接在输入框手输自定义模型名
                              </div>
                            ) : (
                              filteredModels.map((m) => {
                                const selected = aiForm.model.trim() === m;
                                return (
                                  <button
                                    key={m}
                                    type="button"
                                    onClick={() => {
                                      setAiForm((prev) => ({ ...prev, model: m }));
                                      setModelMenuOpen(false);
                                    }}
                                    className={`w-full px-2.5 py-1.5 rounded-lg text-left font-code text-[12.5px] flex items-center justify-between gap-2 transition-colors cursor-pointer ${
                                      selected
                                        ? 'bg-[var(--accent-soft)] text-[var(--text-main)] font-medium'
                                        : 'text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                                    }`}
                                  >
                                    <span className="truncate">{m}</span>
                                    {selected && <Check className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />}
                                  </button>
                                );
                              })
                            )}
                          </div>
                        </div>,
                        document.body
                      )}
                  </div>

                  <div>
                    <label className="block text-[12.5px] text-[var(--text-sub)] mb-1">
                      API Key{aiSettings?.has_api_key ? ' · 已加密保存' : ''}
                    </label>
                    <input
                      type="password"
                      autoComplete="new-password"
                      value={aiForm.api_key}
                      onChange={(e) => setAiForm({ ...aiForm, api_key: e.target.value })}
                      placeholder={aiSettings?.has_api_key ? '留空保持不变' : undefined}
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

          {tab === 'modules' && (
            <div className="space-y-4">
              {/* Live MCP Token Budget Strip with Motion Progress Bar */}
              {modulesState?.exposure && (
                <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3.5 py-3 space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <Zap className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />
                      <span className="text-[12.5px] font-medium text-[var(--text-main)]">MCP Schema 预算</span>
                      <span className="text-[12px] font-mono-num text-[var(--text-muted)]">
                        <AnimatedNumber value={modulesState.exposure.exposed_count} />/
                        {modulesState.exposure.total_available} 工具 · ≈
                        <AnimatedNumber value={modulesState.exposure.est_schema_tokens} /> tok
                      </span>
                    </div>
                    {modulesState.exposure.full_schema_tokens > 0 && modulesState.exposure.saved_schema_tokens > 0 && (
                      <span className="text-[11px] font-mono-num font-medium px-2 py-0.5 rounded-full bg-emerald-500/12 text-emerald-500 border border-emerald-500/20">
                        已省{' '}
                        <AnimatedNumber
                          value={Math.round(
                            (modulesState.exposure.saved_schema_tokens / modulesState.exposure.full_schema_tokens) * 100
                          )}
                        />
                        %
                      </span>
                    )}
                  </div>
                  {modulesState.exposure.full_schema_tokens > 0 && (
                    <div className="h-1.5 rounded-full bg-[var(--bg-subtle)] overflow-hidden">
                      <motion.div
                        className="h-full rounded-full bg-[var(--accent-primary)]"
                        initial={false}
                        animate={{
                          width: `${Math.max(
                            6,
                            Math.min(
                              100,
                              Math.round(
                                (modulesState.exposure.est_schema_tokens / modulesState.exposure.full_schema_tokens) *
                                  100
                              )
                            )
                          )}%`,
                        }}
                        transition={{ duration: 0.35, ease: EASE_OUT_EXPO }}
                      />
                    </div>
                  )}
                </div>
              )}

              {/* One-Click Role Presets */}
              <div className="space-y-2">
                <div className="text-[13px] font-semibold text-[var(--text-main)]">角色模式</div>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                  {(modulesState?.profiles ?? []).map((p) => {
                    const active = modulesState?.profile === p.id;
                    return (
                      <SpotlightSurface
                        key={p.id}
                        className={`rounded-xl border transition-[border-color,box-shadow,transform] duration-150 hover:-translate-y-[1px] ${
                          active
                            ? 'border-[var(--accent-primary)] ring-2 ring-[var(--accent-soft)] bg-[var(--bg-elevated)]/55'
                            : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--input-bg)]'
                        }`}
                      >
                        <button
                          type="button"
                          disabled={modulesSaving}
                          onClick={() => applyModuleProfile(p.id)}
                          className="w-full h-full p-3 text-left space-y-1.5 cursor-pointer disabled:opacity-60"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <span className="text-[12.5px] font-semibold text-[var(--text-main)] whitespace-nowrap shrink-0">
                              {p.name}
                            </span>
                            {active ? (
                              <motion.span initial={{ scale: 0.5 }} animate={{ scale: 1 }}>
                                <Check className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />
                              </motion.span>
                            ) : (
                              <span className="text-[10.5px] text-[var(--text-muted)] truncate">{p.tagline}</span>
                            )}
                          </div>
                          <p className="text-[11.5px] leading-relaxed text-[var(--text-muted)]">{p.description}</p>
                        </button>
                      </SpotlightSurface>
                    );
                  })}
                </div>
              </div>

              {/* Granular Module Switches */}
              <div className="space-y-2 pt-2 border-t border-[var(--border-subtle)]">
                <div className="text-[13px] font-semibold text-[var(--text-main)]">按需启停能力</div>
                <div className="divide-y divide-[var(--border-subtle)] rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/25 overflow-hidden">
                  {(modulesState?.modules ?? []).map((m) => {
                    const depNames = (m.requires ?? [])
                      .map((depId) => modulesState?.modules.find((x) => x.id === depId)?.name || depId)
                      .join('、');
                    const ModIcon =
                      m.id === 'core'
                        ? ShieldCheck
                        : m.id === 'memory'
                        ? Brain
                        : m.id === 'code'
                        ? FolderGit2
                        : m.id === 'workflow'
                        ? Layers
                        : m.id === 'runtime'
                        ? Terminal
                        : m.id === 'data'
                        ? Database
                        : Server;
                    return (
                      <div
                        key={m.id}
                        className={`px-3.5 py-2.5 flex items-center justify-between gap-3 transition-[background-color,opacity] duration-150 hover:bg-[var(--bg-hover)]/45 ${
                          m.enabled ? '' : 'opacity-65'
                        }`}
                      >
                        <div className="flex items-start gap-2.5 min-w-0">
                          <span
                            className={`mt-0.5 w-7 h-7 rounded-lg border flex items-center justify-center shrink-0 transition-colors ${
                              m.enabled
                                ? 'border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                                : 'border-[var(--border-subtle)] bg-[var(--bg-subtle)] text-[var(--text-muted)]'
                            }`}
                          >
                            <ModIcon className="w-3.5 h-3.5" />
                          </span>
                          <div className="min-w-0 space-y-0.5">
                            <div className="flex items-center gap-2 flex-wrap">
                              <span className="text-[13px] font-medium text-[var(--text-main)]">{m.name}</span>
                              {m.required && (
                                <span className="inline-flex items-center gap-1 text-[10.5px] px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] text-[var(--text-muted)]">
                                  <Lock className="w-2.5 h-2.5" /> 核心
                                </span>
                              )}
                              {depNames && (
                                <span className="text-[10.5px] px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] text-[var(--text-muted)]">
                                  依赖 {depNames}
                                </span>
                              )}
                              {(m.tabs ?? []).length > 0 && (
                                <span className="text-[10.5px] text-[var(--text-muted)]">
                                  {m.tabs.map((t) => TAB_LABELS[t] || t).join(' · ')}
                                </span>
                              )}
                            </div>
                            <div className="text-[11.5px] text-[var(--text-muted)] truncate">{m.description}</div>
                          </div>
                        </div>
                        <div className="shrink-0">
                          <AetherSwitch
                            checked={m.enabled}
                            disabled={Boolean(m.required) || modulesSaving}
                            onChange={(next) => toggleModule(m.id, next)}
                          />
                        </div>
                      </div>
                    );
                  })}
                </div>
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
        </motion.div>
      </div>
    </CenterModal>
  );
}
