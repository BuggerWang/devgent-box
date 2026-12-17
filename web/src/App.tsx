import { Suspense, lazy, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import {
  Blocks,
  Database,
  FolderGit2,
  FolderOpen,
  Layers,
  LayoutGrid,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Server,
  Settings,
  ShieldCheck,
  Sun,
} from 'lucide-react';
import { api, type Workspace } from './lib/api';
import {
  AppTooltip,
  CenterModal,
  EASE_OUT_EXPO,
  PrimaryButton,
  SPRING_SNAPPY,
  SecondaryButton,
  ToastProvider,
  useToast,
} from './components/Primitives';
import { FolderPickerModal } from './components/FolderPickerModal';
import { BrandMark } from './components/BrandMark';
import { LiveActivityHUD } from './components/LiveActivityHUD';
import {
  SettingsModal,
  VALID_PALETTES,
  type GatewayHealthInfo,
  type PaletteID,
  type SettingsTab,
  type ThemeMode,
} from './components/SettingsModal';
import type { ProjectSubTab } from './pages/ProjectsPage';
import type { EnvSubView } from './pages/EnvironmentsPage';
import type { AccessSubTab } from './pages/AccessPage';
import type { ExtSubTab } from './pages/ExtensionsPage';

const OverviewPage = lazy(() => import('./pages/OverviewPage').then((m) => ({ default: m.OverviewPage })));
const DataPage = lazy(() => import('./pages/DataPage').then((m) => ({ default: m.DataPage })));
const SearchPage = lazy(() => import('./pages/SearchPage').then((m) => ({ default: m.SearchPage })));
const ServersPage = lazy(() => import('./pages/ServersPage').then((m) => ({ default: m.ServersPage })));
const ProjectsPage = lazy(() => import('./pages/ProjectsPage').then((m) => ({ default: m.ProjectsPage })));
const EnvironmentsPage = lazy(() => import('./pages/EnvironmentsPage').then((m) => ({ default: m.EnvironmentsPage })));
const ExtensionsPage = lazy(() => import('./pages/ExtensionsPage').then((m) => ({ default: m.ExtensionsPage })));
const AccessPage = lazy(() => import('./pages/AccessPage').then((m) => ({ default: m.AccessPage })));

type TabID = 'overview' | 'databases' | 'search' | 'servers' | 'projects' | 'environments' | 'extensions' | 'access';

const PAGE_TITLES: Record<TabID, string> = {
  overview: '总览',
  databases: '数据库',
  search: '检索',
  servers: '服务器',
  projects: '项目',
  environments: '环境',
  extensions: '扩展',
  access: '接入',
};

function Shell() {
  const toast = useToast();
  const [tab, setTab] = useState<TabID>('overview');
  const [projectSubTab, setProjectSubTab] = useState<ProjectSubTab>('profile');
  const [envSubView, setEnvSubView] = useState<EnvSubView>('resources');
  const [accessSubTab, setAccessSubTab] = useState<AccessSubTab>('clients');
  const [extSubTab, setExtSubTab] = useState<ExtSubTab>('mcps');
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [activeWsId, setActiveWsId] = useState('');
  const [themeMode, setThemeMode] = useState<ThemeMode>(() => {
    const stored = localStorage.getItem('loreline-theme');
    return stored === 'light' || stored === 'dark' || stored === 'system' ? stored : 'dark';
  });
  const [systemLight, setSystemLight] = useState(
    () => typeof window !== 'undefined' && window.matchMedia('(prefers-color-scheme: light)').matches
  );
  const isLight = themeMode === 'light' || (themeMode === 'system' && systemLight);
  const [palette, setPalette] = useState<PaletteID>(() => {
    const stored = localStorage.getItem('loreline-palette') as PaletteID | null;
    return stored && VALID_PALETTES.includes(stored) ? stored : 'magpie';
  });
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [settingsTab, setSettingsTab] = useState<SettingsTab>('appearance');
  const [aiSettingsVersion, setAiSettingsVersion] = useState(0);
  const [health, setHealth] = useState<GatewayHealthInfo | null>(null);
  const shortcutLabel = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘K' : 'Ctrl K';

  const openSettings = (targetTab: SettingsTab = 'appearance') => {
    setSettingsTab(targetTab);
    setSettingsOpen(true);
  };

  const [cmdOpen, setCmdOpen] = useState(false);
  const [cmdQuery, setCmdQuery] = useState('');
  const [cmdIdx, setCmdIdx] = useState(0);
  const cmdInputRef = useRef<HTMLInputElement>(null);

  const [wsDrawerOpen, setWsDrawerOpen] = useState(false);
  const [folderPickerOpen, setFolderPickerOpen] = useState(false);
  const [newWsName, setNewWsName] = useState('');
  const [newWsPath, setNewWsPath] = useState('');

  const activeWs = workspaces.find((w) => w.id === activeWsId) ?? workspaces[0];

  const loadWorkspaces = async () => {
    const list = await api.listWorkspaces();
    setWorkspaces(list);
    if (list.length > 0 && !list.some((w) => w.id === activeWsId)) {
      setActiveWsId(list[0].id);
    }
  };

  useEffect(() => {
    loadWorkspaces();
    fetch('/api/health', { cache: 'no-store' })
      .then((r) => (r.ok ? r.json() : null))
      .then((h) => h && setHealth(h))
      .catch(() => {});
  }, []);

  const handleNavigate = (target: string) => {
    if (target === 'data') {
      setTab('databases');
      return;
    }
    if (target === 'code') {
      setProjectSubTab('code');
      setTab('projects');
      return;
    }
    if (target === 'env') {
      setEnvSubView('vars');
      setTab('environments');
      return;
    }
    if (target === 'environments' || target.startsWith('environments:')) {
      const sub = target.split(':')[1] as EnvSubView | undefined;
      setEnvSubView(sub || 'resources');
      setTab('environments');
      return;
    }
    if (target === 'projects') {
      setProjectSubTab('profile');
      setTab('projects');
      return;
    }
    if (target.startsWith('access:')) {
      setAccessSubTab(target.slice('access:'.length) as AccessSubTab);
      setTab('access');
      return;
    }
    if (target === 'access') {
      setAccessSubTab('clients');
      setTab('access');
      return;
    }
    if (target.startsWith('extensions:')) {
      setExtSubTab(target.slice('extensions:'.length) as ExtSubTab);
      setTab('extensions');
      return;
    }
    setTab(target as TabID);
  };

  const navGroups = useMemo(
    () => [
      {
        label: '',
        items: [
          { id: 'overview' as TabID, label: '总览', keywords: 'overview home dashboard telemetry 总览 统计 路由', icon: LayoutGrid, toneClass: 'text-sky-400', badge: '' },
        ],
      },
      {
        label: '资产',
        items: [
          { id: 'databases' as TabID, label: '数据库', keywords: 'db database sql postgres mysql clickhouse mssql oracle mongodb sqlite redis schema 数据库 缓存', icon: Database, toneClass: 'text-sky-400', badge: '' },
          { id: 'search' as TabID, label: '检索', keywords: 'search elasticsearch es solr index core mapping 检索 索引', icon: Search, toneClass: 'text-violet-400', badge: '' },
          { id: 'servers' as TabID, label: '服务器', keywords: 'ssh server docker sftp pty terminal 服务器 容器 终端', icon: Server, toneClass: 'text-emerald-400', badge: '' },
        ],
      },
      {
        label: '工作区',
        items: [
          { id: 'projects' as TabID, label: '项目', keywords: 'project workspace git svn code plan runbook 项目 代码 规划 知识库 画像', icon: FolderGit2, toneClass: 'text-indigo-400', badge: workspaces.length > 0 ? String(workspaces.length) : '' },
          { id: 'environments' as TabID, label: '环境', keywords: 'environment runtime conda python jdk node go service secret env 环境 服务 密钥 工具链 联调', icon: Layers, toneClass: 'text-teal-400', badge: '' },
        ],
      },
      {
        label: '网关',
        items: [
          { id: 'extensions' as TabID, label: '扩展', keywords: 'ext mcp upstream custom http cli tool playground 扩展 插件 自定义 工具 演练场', icon: Blocks, toneClass: 'text-amber-400', badge: '' },
          { id: 'access' as TabID, label: '接入', keywords: 'mcp token skill audit link agent 接入 审计', icon: ShieldCheck, toneClass: 'text-rose-400', badge: '' },
        ],
      },
    ],
    [workspaces.length]
  );

  const flatNavItems = useMemo(() => navGroups.flatMap((g) => g.items), [navGroups]);

  const filteredCmds = useMemo(() => {
    const q = cmdQuery.trim().toLowerCase();
    if (!q) return flatNavItems;
    return flatNavItems.filter((it) => it.label.toLowerCase().includes(q) || it.keywords.includes(q));
  }, [cmdQuery, flatNavItems]);

  useEffect(() => {
    setCmdIdx(0);
  }, [cmdQuery, cmdOpen]);

  useEffect(() => {
    if (cmdOpen) {
      setCmdQuery('');
      setTimeout(() => cmdInputRef.current?.focus(), 30);
    }
  }, [cmdOpen]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCmdOpen((o) => !o);
      }
      if (!cmdOpen) return;
      if (e.key === 'Escape') setCmdOpen(false);
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setCmdIdx((i) => Math.min(filteredCmds.length - 1, i + 1));
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        setCmdIdx((i) => Math.max(0, i - 1));
      }
      if (e.key === 'Enter' && filteredCmds[cmdIdx]) {
        e.preventDefault();
        setTab(filteredCmds[cmdIdx].id);
        setCmdOpen(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
    };
  }, [cmdOpen, cmdIdx, filteredCmds]);

  useEffect(() => {
    const mq = window.matchMedia('(prefers-color-scheme: light)');
    const onChange = (e: MediaQueryListEvent) => setSystemLight(e.matches);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

  useEffect(() => {
    document.documentElement.classList.toggle('light-theme', isLight);
    localStorage.setItem('loreline-theme', themeMode);
  }, [isLight, themeMode]);

  useEffect(() => {
    document.documentElement.setAttribute('data-palette', palette);
    localStorage.setItem('loreline-palette', palette);
  }, [palette]);

  const toggleTheme = () => setThemeMode(isLight ? 'dark' : 'light');

  const createWs = async () => {
    if (!newWsPath.trim()) {
      toast('请填写本地仓库路径', 'err');
      return;
    }
    try {
      const created = await api.createWorkspace({ name: newWsName.trim(), path: newWsPath.trim() });
      setWsDrawerOpen(false);
      setNewWsName('');
      setNewWsPath('');
      await loadWorkspaces();
      setActiveWsId(created.id);
      setTab('projects');
      toast(`项目 ${created.name} 已创建`);
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  return (
    <div className="h-[100dvh] w-screen overflow-hidden flex select-none">
      {/* Left Navigation Sidebar (Clean Grouped Hierarchy: Overview | Global Pool | Projects | Gateway) */}
      <aside
        className={`${
          sidebarCollapsed ? 'w-[68px] px-2.5' : 'w-[228px] px-3.5'
        } shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-sidebar)]/88 backdrop-blur-md flex flex-col justify-between py-4 z-20 transition-[width] duration-200 ease-out`}
      >
        <div className="space-y-5">
          {/* Brand Mark */}
          <div className={`flex items-center ${sidebarCollapsed ? 'justify-center' : 'gap-2.5 px-1.5'} pt-0.5`}>
            <AppTooltip content="Devgent Box · MCP Gateway" side="right" disabled={!sidebarCollapsed}>
              <button
                type="button"
                onClick={() => setTab('overview')}
                className="rounded-xl transition hover:scale-[1.03] active:scale-[0.97] shrink-0 cursor-pointer shadow-sm"
              >
                <BrandMark size={34} />
              </button>
            </AppTooltip>
            {!sidebarCollapsed && (
              <div className="min-w-0">
                <div className="text-[16px] font-semibold tracking-tight leading-tight truncate text-[var(--text-main)]">Devgent Box</div>
                <div className="text-[11px] font-medium tracking-wide text-[var(--text-muted)] leading-tight mt-0.5">MCP Gateway</div>
              </div>
            )}
          </div>

          <nav className="space-y-4">
            {navGroups.map((group, gi) => (
              <div key={gi} className="space-y-1">
                {!sidebarCollapsed && group.label && (
                  <div className="px-3 pb-1 text-[12px] font-medium text-[var(--text-muted)]">
                    {group.label}
                  </div>
                )}
                {group.items.map((item) => {
                  const Icon = item.icon;
                  const isAct = tab === item.id;
                  return (
                    <AppTooltip key={item.id} content={item.label} side="right" disabled={!sidebarCollapsed}>
                      <button
                        onClick={() => setTab(item.id)}
                        className={`relative w-full flex items-center ${
                          sidebarCollapsed ? 'justify-center px-0 py-2.5' : 'justify-between px-3 py-2.5'
                        } rounded-xl text-[15px] font-medium transition-colors cursor-pointer ${
                          isAct ? 'text-[var(--text-main)]' : 'text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                        }`}
                      >
                        {isAct && (
                          <motion.span
                            layoutId="sidebar-active-pill"
                            transition={SPRING_SNAPPY}
                            className="absolute inset-0 rounded-xl bg-[var(--pill-bg)] border border-[var(--pill-active-border)] shadow-[0_1px_3px_rgba(0,0,0,0.08)]"
                          >
                            <span
                              className="absolute left-0 top-2.5 bottom-2.5 w-[3px] rounded-r-full shadow-[0_0_10px_var(--accent-primary)]"
                              style={{ backgroundColor: 'var(--accent-primary)' }}
                            />
                          </motion.span>
                        )}
                        <span className="relative z-10 flex items-center gap-3">
                          <Icon className={`w-[18px] h-[18px] transition-colors ${isAct ? 'text-[var(--accent-primary)]' : 'text-[var(--text-muted)]'}`} />
                          {!sidebarCollapsed && item.label}
                        </span>
                        {!sidebarCollapsed && item.badge && (
                          <span className="relative z-10 text-[12.5px] font-mono-num text-[var(--text-muted)]">
                            {item.badge}
                          </span>
                        )}
                      </button>
                    </AppTooltip>
                  );
                })}
              </div>
            ))}
          </nav>
        </div>

        <div className="pt-3 border-t border-[var(--border-subtle)]/70">
          <AppTooltip
            content={
              sidebarCollapsed
                ? `设置 · ${health?.status === 'ok' ? '运行中' : '离线'} ${health?.version ? `v${health.version.replace(/^v/i, '')}` : ''}`
                : undefined
            }
            side="right"
            disabled={!sidebarCollapsed}
          >
            <button
              type="button"
              onClick={() => openSettings('appearance')}
              className={`group w-full rounded-xl transition-colors cursor-pointer flex items-center ${
                sidebarCollapsed
                  ? 'justify-center px-0 py-2.5 hover:bg-[var(--bg-hover)]'
                  : 'justify-between px-3 py-2.5 hover:bg-[var(--bg-hover)]'
              } text-[var(--text-sub)] hover:text-[var(--text-main)]`}
            >
              <span className="flex items-center gap-3 min-w-0">
                <span className="relative flex items-center justify-center shrink-0">
                  <Settings className="w-[18px] h-[18px] text-[var(--text-muted)] group-hover:text-[var(--text-main)] transition-colors" />
                  {sidebarCollapsed && (
                    <span
                      className={`absolute -top-0.5 -right-0.5 w-2 h-2 rounded-full ring-2 ring-[var(--bg-sidebar)] ${
                        health?.status === 'ok' ? 'bg-emerald-500' : 'bg-zinc-500'
                      }`}
                    />
                  )}
                </span>
                {!sidebarCollapsed && <span className="text-[14.5px] font-medium">设置</span>}
              </span>
              {!sidebarCollapsed && (
                <span className="inline-flex items-center gap-1.5 text-[11.5px] font-code text-[var(--text-muted)] shrink-0">
                  <span
                    className={`w-1.5 h-1.5 rounded-full ${
                      health?.status === 'ok' ? 'bg-emerald-500' : 'bg-zinc-500'
                    }`}
                  />
                  <span>{health?.version ? `v${health.version.replace(/^v/i, '')}` : 'v0.1.0'}</span>
                </span>
              )}
            </button>
          </AppTooltip>
        </div>
      </aside>

      {/* Main Content — True Single-Viewport 100dvh Shell */}
      <div className="flex-1 flex flex-col min-w-0 h-full overflow-hidden">
        <header className="h-[56px] shrink-0 px-5 border-b border-[var(--border-subtle)] bg-[var(--bg-header)]/86 backdrop-blur-md flex items-center justify-between gap-4 z-10">
          <div className="flex items-center gap-3 min-w-0">
            <AppTooltip content={sidebarCollapsed ? '展开侧边栏' : '收起侧边栏'} side="bottom">
              <motion.button
                whileTap={{ scale: 0.94 }}
                onClick={() => setSidebarCollapsed((c) => !c)}
                className="w-8 h-8 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] flex items-center justify-center text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer shrink-0"
              >
                {sidebarCollapsed ? <PanelLeftOpen className="w-4 h-4" /> : <PanelLeftClose className="w-4 h-4" />}
              </motion.button>
            </AppTooltip>
            <h1 className="text-[17px] font-semibold tracking-tight text-[var(--text-main)]">{PAGE_TITLES[tab]}</h1>
          </div>

          <div className="flex items-center gap-2">
            <motion.button
              whileTap={{ scale: 0.98 }}
              onClick={() => setCmdOpen(true)}
              className="px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] text-[13.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-2.5 transition-colors cursor-pointer"
            >
              <span className="flex items-center gap-1.5">
                <Search className="w-3.5 h-3.5 text-[var(--text-muted)]" /> 搜索
              </span>
              <kbd className="font-code text-[11.5px] px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] border border-[var(--border-subtle)] text-[var(--text-sub)]">{shortcutLabel}</kbd>
            </motion.button>

            <AppTooltip content={isLight ? '暗色模式' : '亮色模式'} side="bottom">
              <motion.button
                whileTap={{ scale: 0.94 }}
                onClick={toggleTheme}
                className="w-8.5 h-8.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] flex items-center justify-center text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
              >
                {isLight ? <Moon className="w-4 h-4" /> : <Sun className="w-4 h-4" />}
              </motion.button>
            </AppTooltip>
          </div>
        </header>

        <main className="flex-1 min-h-0 flex flex-col overflow-hidden px-5 py-4">
          <div className="w-full max-w-[1840px] mx-auto flex-1 min-h-0 flex flex-col overflow-hidden">
            <AnimatePresence mode="wait">
              <motion.div
                key={tab}
                initial={{ opacity: 0, y: 4 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0 }}
                transition={{ duration: 0.14, ease: EASE_OUT_EXPO }}
                className="flex-1 min-h-0 flex flex-col overflow-hidden"
              >
                <Suspense
                  fallback={
                    <div className="flex-1 min-h-0 p-4 space-y-3">
                      <div className="h-12 rounded-2xl shimmer-skeleton" />
                      <div className="h-64 rounded-2xl shimmer-skeleton" />
                    </div>
                  }
                >
                  {tab === 'overview' && (
                    <OverviewPage workspaceId={activeWs?.id ?? ''} onNavigate={handleNavigate} />
                  )}
                  {tab === 'databases' && <DataPage workspaceId={activeWs?.id ?? 'global'} />}
                  {tab === 'search' && <SearchPage />}
                  {tab === 'servers' && <ServersPage workspaceId={activeWs?.id ?? 'global'} />}
                  {tab === 'projects' && (
                    <ProjectsPage
                      workspaces={workspaces}
                      activeWorkspace={activeWs ?? null}
                      initialSubTab={projectSubTab}
                      aiSettingsVersion={aiSettingsVersion}
                      onSelectWorkspace={setActiveWsId}
                      onOpenCreateWorkspace={() => setWsDrawerOpen(true)}
                      onWorkspacesChanged={loadWorkspaces}
                      onNavigate={handleNavigate}
                      onOpenSettings={openSettings}
                    />
                  )}
                  {tab === 'environments' && (
                    <EnvironmentsPage
                      workspaces={workspaces}
                      activeWorkspace={activeWs ?? null}
                      initialView={envSubView}
                      onSelectWorkspace={setActiveWsId}
                      onOpenCreateWorkspace={() => setWsDrawerOpen(true)}
                      onNavigate={handleNavigate}
                    />
                  )}
                  {tab === 'extensions' && (
                    <ExtensionsPage
                      workspaces={workspaces}
                      activeWorkspace={activeWs ?? null}
                      initialSubTab={extSubTab}
                    />
                  )}
                  {tab === 'access' && activeWs && (
                    <AccessPage
                      workspaceId={activeWs.id}
                      initialSubTab={accessSubTab}
                      onNavigate={handleNavigate}
                    />
                  )}
                </Suspense>
              </motion.div>
            </AnimatePresence>
          </div>
        </main>
      </div>

      {/* Portal Searchable Spring Cmd+K Command Palette */}
      {typeof document !== 'undefined' &&
        createPortal(
          <AnimatePresence>
            {cmdOpen && (
              <motion.div
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                exit={{ opacity: 0 }}
                transition={{ duration: 0.15, ease: EASE_OUT_EXPO }}
                className="fixed inset-0 z-[70] flex items-start justify-center pt-[14vh] px-4 bg-black/52 backdrop-blur-[3px]"
                onClick={(e) => {
                  if (e.target === e.currentTarget) setCmdOpen(false);
                }}
              >
                <motion.div
                  role="dialog"
                  aria-modal="true"
                  aria-label="快捷导航"
                  initial={{ opacity: 0, scale: 0.965, y: -8 }}
                  animate={{ opacity: 1, scale: 1, y: 0 }}
                  exit={{ opacity: 0, scale: 0.97, y: -6 }}
                  transition={{ duration: 0.18, ease: EASE_OUT_EXPO }}
                  className="w-full max-w-lg rounded-2xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden"
                  style={{ boxShadow: 'var(--popover-shadow)' }}
                >
                  <div className="px-4 py-3.5 border-b border-[var(--border-subtle)] flex items-center gap-3">
                    <Search className="w-4 h-4 text-[var(--text-muted)] shrink-0" />
                    <input
                      ref={cmdInputRef}
                      value={cmdQuery}
                      onChange={(e) => setCmdQuery(e.target.value)}
                      placeholder="搜索页面或功能..."
                      className="w-full bg-transparent text-[14.5px] text-[var(--text-main)] outline-none placeholder:text-[var(--text-muted)]"
                    />
                    <kbd className="text-[11px] font-mono-num px-1.5 py-0.5 rounded border border-[var(--border-subtle)] text-[var(--text-muted)]">ESC</kbd>
                  </div>
                  <div className="p-2 text-[14px] space-y-0.5">
                    {filteredCmds.length === 0 ? (
                      <div className="py-6 text-center text-[13px] text-[var(--text-muted)]">无匹配项</div>
                    ) : (
                      filteredCmds.map((it, idx) => {
                        const Icon = it.icon;
                        const active = idx === cmdIdx;
                        return (
                          <button
                            key={it.id}
                            type="button"
                            onMouseEnter={() => setCmdIdx(idx)}
                            onClick={() => {
                              setTab(it.id);
                              setCmdOpen(false);
                            }}
                            className={`relative w-full text-left px-3.5 py-2.5 rounded-xl flex items-center justify-between transition-colors cursor-pointer ${
                              active ? 'text-[var(--text-main)]' : 'text-[var(--text-sub)]'
                            }`}
                          >
                            {active && (
                              <motion.span
                                layoutId="cmd-palette-active"
                                transition={SPRING_SNAPPY}
                                className="absolute inset-0 rounded-xl bg-[var(--pill-bg)] border border-[var(--pill-active-border)]"
                              />
                            )}
                            <span className="relative z-10 flex items-center gap-3">
                              <Icon className={`w-4 h-4 ${it.toneClass}`} />
                              <span className="font-medium">{it.label}</span>
                            </span>
                            <span className="relative z-10 text-[11.5px] font-code text-[var(--text-muted)]">{it.id}</span>
                          </button>
                        );
                      })
                    )}
                  </div>
                </motion.div>
              </motion.div>
            )}
          </AnimatePresence>,
          document.body,
        )}

      {/* Add Project Workspace Centered Modal + Native/Built-in Local Folder Picker */}
      <CenterModal
        open={wsDrawerOpen}
        title="新增项目"
        onClose={() => setWsDrawerOpen(false)}
        footer={
          <div className="flex justify-end gap-2.5">
            <SecondaryButton onClick={() => setWsDrawerOpen(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={createWs}>创建项目</PrimaryButton>
          </div>
        }
      >
        <div className="space-y-4">
          <div>
            <label className="block text-[13px] text-[var(--text-sub)] mb-1.5">本地仓库路径</label>
            <div className="flex items-center gap-2">
              <input
                value={newWsPath}
                onChange={(e) => setNewWsPath(e.target.value)}
                placeholder="/home/user/project/my-service"
                className="field-input font-mono-num flex-1"
              />
              <SecondaryButton onClick={() => setFolderPickerOpen(true)} className="shrink-0 py-2.5">
                <FolderOpen className="w-4 h-4 text-indigo-400" /> 选择文件夹
              </SecondaryButton>
            </div>
          </div>
          <div>
            <label className="block text-[13px] text-[var(--text-sub)] mb-1.5">显示名称（可选）</label>
            <input value={newWsName} onChange={(e) => setNewWsName(e.target.value)} placeholder="默认使用目录名" className="field-input font-mono-num" />
          </div>
        </div>
      </CenterModal>

      <FolderPickerModal
        open={folderPickerOpen}
        initialPath={newWsPath}
        onClose={() => setFolderPickerOpen(false)}
        onSelect={(picked) => {
          setNewWsPath(picked);
          if (!newWsName.trim()) {
            const parts = picked.replace(/[\\/]+$/, '').split(/[\\/]/);
            const base = parts[parts.length - 1];
            if (base) setNewWsName(base);
          }
        }}
      />

      <SettingsModal
        open={settingsOpen}
        initialTab={settingsTab}
        themeMode={themeMode}
        resolvedLight={isLight}
        palette={palette}
        health={health}
        onChangeThemeMode={setThemeMode}
        onChangePalette={setPalette}
        onAISettingsSaved={() => setAiSettingsVersion((v) => v + 1)}
        onClose={() => setSettingsOpen(false)}
      />

      <LiveActivityHUD workspaceId={activeWs?.id} onNavigate={handleNavigate} />
    </div>
  );
}

export default function App() {
  return (
    <ToastProvider>
      <Shell />
    </ToastProvider>
  );
}
