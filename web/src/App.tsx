import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, motion } from 'motion/react';
import {
  Blocks,
  Brain,
  Code2,
  Database,
  FolderGit2,
  FolderOpen,
  KeyRound,
  Languages,
  Layers,
  LayoutGrid,
  ListTodo,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Server,
  Settings,
  ShieldCheck,
  Sun,
  Terminal,
} from 'lucide-react';
import { api, type ModulesSnapshot, type Workspace } from './lib/api';
import { I18nProvider, useI18n, type I18nKey } from './lib/i18n';
import { isModuleEnabled, isTabEnabled, type ShellTabID } from './modules/registry';
import { SpotlightSurface } from './components/MotionCraft';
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
  VALID_UI_STYLES,
  type GatewayHealthInfo,
  type PaletteID,
  type SettingsTab,
  type ThemeMode,
  type UIStyleID,
} from './components/SettingsModal';
import type { ProjectSubTab } from './pages/ProjectsPage';
import type { EnvSubView } from './pages/EnvironmentsPage';
import type { AccessSubTab } from './pages/AccessPage';
import type { ExtSubTab } from './pages/ExtensionsPage';
import type { TaskFilterView } from './pages/TasksPage';

const OverviewPage = lazy(() => import('./pages/OverviewPage').then((m) => ({ default: m.OverviewPage })));
const MemoryPage = lazy(() => import('./pages/MemoryPage').then((m) => ({ default: m.MemoryPage })));
const DataPage = lazy(() => import('./pages/DataPage').then((m) => ({ default: m.DataPage })));
const SearchPage = lazy(() => import('./pages/SearchPage').then((m) => ({ default: m.SearchPage })));
const ServersPage = lazy(() => import('./pages/ServersPage').then((m) => ({ default: m.ServersPage })));
const TasksPage = lazy(() => import('./pages/TasksPage').then((m) => ({ default: m.TasksPage })));
const ProjectsPage = lazy(() => import('./pages/ProjectsPage').then((m) => ({ default: m.ProjectsPage })));
const EnvironmentsPage = lazy(() => import('./pages/EnvironmentsPage').then((m) => ({ default: m.EnvironmentsPage })));
const ExtensionsPage = lazy(() => import('./pages/ExtensionsPage').then((m) => ({ default: m.ExtensionsPage })));
const AccessPage = lazy(() => import('./pages/AccessPage').then((m) => ({ default: m.AccessPage })));

type TabID = ShellTabID;

const VALID_TABS: TabID[] = [
  'overview',
  'memory',
  'databases',
  'search',
  'servers',
  'tasks',
  'projects',
  'environments',
  'extensions',
  'access',
];

const VALID_PROJECT_SUBS: ProjectSubTab[] = [
  'profile',
  'environments',
  'bindings',
  'services',
  'plans',
  'runbooks',
  'handoffs',
  'env',
  'code',
];

const VALID_ENV_VIEWS: EnvSubView[] = ['resources', 'services', 'vars'];
const VALID_TASK_FILTERS: TaskFilterView[] = ['active', 'all', 'completed', 'checkpoints'];
const VALID_ACCESS_SUBS: AccessSubTab[] = ['clients', 'tokens', 'audit'];
const VALID_EXT_SUBS: ExtSubTab[] = ['mcps', 'tools', 'playground'];

const PAGE_TITLE_KEYS: Record<TabID, I18nKey> = {
  overview: 'nav.overview',
  memory: 'nav.memory',
  databases: 'nav.databases',
  search: 'nav.search',
  servers: 'nav.servers',
  tasks: 'nav.tasks',
  projects: 'nav.projects',
  environments: 'nav.environments',
  extensions: 'nav.extensions',
  access: 'nav.access',
};

interface ParsedHashRoute {
  tab: TabID;
  wsKey?: string;
  sub?: string;
}

function parseHashRoute(hash: string): ParsedHashRoute | null {
  const clean = hash.replace(/^#\/?/, '').trim();
  if (!clean) return null;
  const parts = clean.split('/').map((s) => decodeURIComponent(s));
  const rawTab = parts[0] as TabID;
  if (!VALID_TABS.includes(rawTab)) return null;
  if (rawTab === 'projects') {
    if (parts[2] === 'plans' || parts[2] === 'handoffs') {
      return { tab: 'tasks', wsKey: parts[1] || undefined, sub: parts[2] === 'handoffs' ? 'checkpoints' : 'active' };
    }
    return { tab: 'projects', wsKey: parts[1] || undefined, sub: parts[2] || undefined };
  }
  if (rawTab === 'environments') {
    if (parts[1] && VALID_ENV_VIEWS.includes(parts[1] as EnvSubView)) {
      return { tab: 'environments', sub: parts[1] };
    }
    return { tab: 'environments', wsKey: parts[1] || undefined, sub: parts[2] || undefined };
  }
  return { tab: rawTab, sub: parts[1] || undefined };
}

function Shell() {
  const toast = useToast();
  const { locale, toggleLocale, t, tx } = useI18n();
  const initialRoute = useMemo(() => (typeof window !== 'undefined' ? parseHashRoute(window.location.hash) : null), []);

  const [tab, setTab] = useState<TabID>(initialRoute?.tab ?? 'overview');
  const [pendingCodeFile, setPendingCodeFile] = useState<{ path: string; nonce: number } | null>(null);
  const [projectSubTab, setProjectSubTab] = useState<ProjectSubTab>(() =>
    initialRoute?.tab === 'projects' && initialRoute.sub && VALID_PROJECT_SUBS.includes(initialRoute.sub as ProjectSubTab)
      ? (initialRoute.sub as ProjectSubTab)
      : 'profile'
  );
  const [taskFilter, setTaskFilter] = useState<TaskFilterView>(() =>
    initialRoute?.tab === 'tasks' && initialRoute.sub && VALID_TASK_FILTERS.includes(initialRoute.sub as TaskFilterView)
      ? (initialRoute.sub as TaskFilterView)
      : 'active'
  );
  const [envSubView, setEnvSubView] = useState<EnvSubView>(() =>
    initialRoute?.tab === 'environments' && initialRoute.sub && VALID_ENV_VIEWS.includes(initialRoute.sub as EnvSubView)
      ? (initialRoute.sub as EnvSubView)
      : 'resources'
  );
  const [accessSubTab, setAccessSubTab] = useState<AccessSubTab>(() =>
    initialRoute?.tab === 'access' && initialRoute.sub && VALID_ACCESS_SUBS.includes(initialRoute.sub as AccessSubTab)
      ? (initialRoute.sub as AccessSubTab)
      : 'clients'
  );
  const [extSubTab, setExtSubTab] = useState<ExtSubTab>(() =>
    initialRoute?.tab === 'extensions' && initialRoute.sub && VALID_EXT_SUBS.includes(initialRoute.sub as ExtSubTab)
      ? (initialRoute.sub as ExtSubTab)
      : 'mcps'
  );
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [activeWsId, setActiveWsId] = useState(initialRoute?.wsKey ?? '');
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
  const [uiStyle, setUiStyle] = useState<UIStyleID>(() => {
    const stored = localStorage.getItem('loreline-style') as UIStyleID | null;
    return stored && VALID_UI_STYLES.includes(stored) ? stored : 'precision';
  });
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [settingsTab, setSettingsTab] = useState<SettingsTab>('appearance');
  const [aiSettingsVersion, setAiSettingsVersion] = useState(0);
  const [health, setHealth] = useState<GatewayHealthInfo | null>(null);
  const [moduleSnapshot, setModuleSnapshot] = useState<ModulesSnapshot | null>(null);
  const [onboardingSaving, setOnboardingSaving] = useState(false);
  const [serversMounted, setServersMounted] = useState(tab === 'servers');
  const [liveTerminalCount, setLiveTerminalCount] = useState(0);
  const shortcutLabel = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘K' : 'Ctrl K';

  useEffect(() => {
    if (tab === 'servers') setServersMounted(true);
  }, [tab]);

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

  const activeWs = useMemo(
    () => workspaces.find((w) => w.id === activeWsId || w.name === activeWsId) ?? workspaces[0],
    [workspaces, activeWsId]
  );

  const loadWorkspaces = useCallback(async () => {
    const list = await api.listWorkspaces();
    setWorkspaces(list);
    setActiveWsId((prev) => {
      if (prev && list.some((w) => w.id === prev)) return prev;
      const byName = prev ? list.find((w) => w.name === prev) : undefined;
      if (byName) return byName.id;
      return list[0]?.id ?? '';
    });
  }, []);

  useEffect(() => {
    loadWorkspaces();
    api
      .getModules()
      .then((snap) => setModuleSnapshot(snap))
      .catch(() => {});
    fetch('/api/health', { cache: 'no-store' })
      .then((r) => (r.ok ? r.json() : null))
      .then((h) => h && setHealth(h))
      .catch(() => {});
  }, [loadWorkspaces]);

  const enabledModules = moduleSnapshot?.enabled;

  // Redirect to overview cleanly if the user disables the module owning the current tab.
  useEffect(() => {
    if (enabledModules && !isTabEnabled(enabledModules, tab)) {
      setTab('overview');
    }
  }, [enabledModules, tab]);

  const handleOnboardingPick = async (profileId: string) => {
    setOnboardingSaving(true);
    try {
      const updated = await api.updateModules({ profile: profileId });
      setModuleSnapshot(updated);
      const label = updated.profiles.find((p) => p.id === profileId)?.name || profileId;
      toast(`已启用「${label}」工作台`);
    } catch (e: any) {
      toast(e?.message || '保存失败', 'err');
    } finally {
      setOnboardingSaving(false);
    }
  };

  // Keep URL hash synchronized so browser refresh & multi-tab project views preserve state
  useEffect(() => {
    if (typeof window === 'undefined') return;
    let nextHash = `#/${tab}`;
    if (tab === 'projects') {
      const wsSeg = activeWs?.id || activeWsId || 'default';
      nextHash = `#/projects/${encodeURIComponent(wsSeg)}/${projectSubTab}`;
    } else if (tab === 'tasks') {
      nextHash = taskFilter === 'active' ? '#/tasks' : `#/tasks/${taskFilter}`;
    } else if (tab === 'environments') {
      nextHash = envSubView === 'resources' ? '#/environments' : `#/environments/${envSubView}`;
    } else if (tab === 'access' && accessSubTab !== 'clients') {
      nextHash = `#/access/${accessSubTab}`;
    } else if (tab === 'extensions' && extSubTab !== 'mcps') {
      nextHash = `#/extensions/${extSubTab}`;
    }
    if (window.location.hash !== nextHash) {
      window.history.replaceState(null, '', nextHash);
    }
  }, [tab, activeWs?.id, activeWsId, taskFilter, projectSubTab, envSubView, accessSubTab, extSubTab]);

  useEffect(() => {
    const onHashChange = () => {
      const parsed = parseHashRoute(window.location.hash);
      if (!parsed) return;
      setTab(parsed.tab);
      if (parsed.wsKey && parsed.wsKey !== 'default') {
        const matched = workspaces.find((w) => w.id === parsed.wsKey || w.name === parsed.wsKey);
        if (matched) setActiveWsId(matched.id);
      }
      if (parsed.tab === 'tasks' && parsed.sub && VALID_TASK_FILTERS.includes(parsed.sub as TaskFilterView)) {
        setTaskFilter(parsed.sub as TaskFilterView);
      } else if (parsed.tab === 'projects' && parsed.sub && VALID_PROJECT_SUBS.includes(parsed.sub as ProjectSubTab)) {
        setProjectSubTab(parsed.sub as ProjectSubTab);
      } else if (parsed.tab === 'environments' && parsed.sub && VALID_ENV_VIEWS.includes(parsed.sub as EnvSubView)) {
        setEnvSubView(parsed.sub as EnvSubView);
      } else if (parsed.tab === 'access' && parsed.sub && VALID_ACCESS_SUBS.includes(parsed.sub as AccessSubTab)) {
        setAccessSubTab(parsed.sub as AccessSubTab);
      } else if (parsed.tab === 'extensions' && parsed.sub && VALID_EXT_SUBS.includes(parsed.sub as ExtSubTab)) {
        setExtSubTab(parsed.sub as ExtSubTab);
      }
    };
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, [workspaces]);

  const handleNavigate = (target: string) => {
    const goTab = (next: TabID) => {
      if (!isTabEnabled(enabledModules, next)) {
        toast('该功能模块当前已关闭，可在「设置 → 功能模块」中开启', 'err');
        openSettings('modules');
        return false;
      }
      setTab(next);
      return true;
    };
    if (target === 'data') {
      goTab('databases');
      return;
    }
    if (target === 'code') {
      if (goTab('projects')) setProjectSubTab('code');
      return;
    }
    if (target.startsWith('code:file:')) {
      const fp = target.slice('code:file:'.length).trim();
      if (goTab('projects')) {
        if (fp) setPendingCodeFile({ path: fp, nonce: Date.now() });
        setProjectSubTab('code');
      }
      return;
    }
    if (target === 'env') {
      if (goTab('environments')) setEnvSubView('vars');
      return;
    }
    if (target === 'environments' || target.startsWith('environments:')) {
      const sub = target.split(':')[1] as EnvSubView | undefined;
      if (goTab('environments')) setEnvSubView(sub || 'resources');
      return;
    }
    if (target === 'tasks' || target.startsWith('tasks:')) {
      const sub = target.split(':')[1] as TaskFilterView | undefined;
      if (goTab('tasks')) setTaskFilter(sub && VALID_TASK_FILTERS.includes(sub) ? sub : 'active');
      return;
    }
    if (target === 'plans' || target === 'projects:plans') {
      if (goTab('tasks')) setTaskFilter('active');
      return;
    }
    if (target === 'handoffs' || target === 'projects:handoffs') {
      if (goTab('tasks')) setTaskFilter('checkpoints');
      return;
    }
    if (target === 'projects' || target.startsWith('projects:')) {
      const sub = target.split(':')[1] as ProjectSubTab | undefined;
      if (goTab('projects')) setProjectSubTab(sub || 'profile');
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
    goTab(target as TabID);
  };

  const navGroups = useMemo(
    () => [
      {
        label: '',
        items: [
          {
            id: 'overview' as TabID,
            label: t('nav.overview'),
            keywords: 'overview home dashboard telemetry 总览 统计 路由',
            icon: LayoutGrid,
            toneClass: 'text-sky-400',
            badge: '',
          },
          {
            id: 'memory' as TabID,
            label: t('nav.memory'),
            keywords: 'memory session recall fts5 handoff claude codex antigravity pi 记忆 会话 历史 接力 决策',
            icon: Brain,
            toneClass: 'text-emerald-400',
            badge: '',
          },
        ],
      },
      {
        label: t('nav.group.assets'),
        items: [
          {
            id: 'databases' as TabID,
            label: t('nav.databases'),
            keywords: 'db database sql postgres mysql clickhouse mssql oracle mongodb sqlite redis schema 数据库 缓存',
            icon: Database,
            toneClass: 'text-sky-400',
            badge: '',
          },
          {
            id: 'search' as TabID,
            label: t('nav.search'),
            keywords: 'search elasticsearch es solr index core mapping 检索 索引',
            icon: Search,
            toneClass: 'text-violet-400',
            badge: '',
          },
          {
            id: 'servers' as TabID,
            label: t('nav.servers'),
            keywords: 'ssh server docker sftp pty terminal 服务器 容器 终端',
            icon: Server,
            toneClass: 'text-emerald-400',
            badge: liveTerminalCount > 0 ? String(liveTerminalCount) : '',
            liveBadge: liveTerminalCount > 0,
          },
        ],
      },
      {
        label: t('nav.group.workspace'),
        items: [
          {
            id: 'tasks' as TabID,
            label: t('nav.tasks'),
            keywords: 'task plan handoff checkpoint step 任务 计划 交接 步骤 进度',
            icon: ListTodo,
            toneClass: 'text-sky-400',
            badge: '',
          },
          {
            id: 'environments' as TabID,
            label: t('nav.environments'),
            keywords: 'environment runtime conda python jdk node go service secret env 环境 服务 变量 运行时 分支环境',
            icon: Layers,
            toneClass: 'text-teal-400',
            badge: '',
          },
          {
            id: 'projects' as TabID,
            label: t('nav.projects'),
            keywords: 'repo project workspace git svn code graph rule 代码库 仓库 图谱 架构规则 文档',
            icon: FolderGit2,
            toneClass: 'text-indigo-400',
            badge: workspaces.length > 0 ? String(workspaces.length) : '',
          },
        ],
      },
      {
        label: t('nav.group.gateway'),
        items: [
          {
            id: 'extensions' as TabID,
            label: t('nav.extensions'),
            keywords: 'ext mcp upstream custom http cli tool playground 扩展 插件 自定义 工具 调试台',
            icon: Blocks,
            toneClass: 'text-amber-400',
            badge: '',
          },
          {
            id: 'access' as TabID,
            label: t('nav.access'),
            keywords: 'mcp token skill audit link agent 接入 审计',
            icon: ShieldCheck,
            toneClass: 'text-rose-400',
            badge: '',
          },
        ],
      },
    ]
      .map((group) => ({
        ...group,
        items: group.items.filter((it) => isTabEnabled(enabledModules, it.id)),
      }))
      .filter((group) => group.items.length > 0),
    [workspaces.length, enabledModules, liveTerminalCount, t]
  );

  const cmdEntries = useMemo(() => {
    const pages = navGroups.flatMap((g) =>
      g.items.map((it) => ({
        key: `nav:${it.id}`,
        label: it.label,
        hint: tx('页面', 'Page'),
        keywords: it.keywords,
        icon: it.icon,
        toneClass: it.toneClass,
        run: () => setTab(it.id),
      }))
    );
    const shortcuts = [
      ...(isModuleEnabled(enabledModules, 'code')
        ? [
            {
              key: 'sub:codegraph',
              label: tx('代码图谱与目录树', 'CodeGraph & File Tree'),
              hint: tx('代码库 · 代码', 'Repos · Code'),
              keywords: 'code graph tree ast directory symbol 代码图谱 目录树 依赖',
              icon: Code2,
              toneClass: 'text-indigo-400',
              run: () => handleNavigate('code'),
            },
          ]
        : []),
      ...(isModuleEnabled(enabledModules, 'workflow') && isModuleEnabled(enabledModules, 'runtime')
        ? [
            {
              key: 'sub:services',
              label: tx('本地服务控制台', 'Local Services Console'),
              hint: tx('环境 · 服务', 'Envs · Services'),
              keywords: 'service process runner logs 本地服务 进程 日志',
              icon: Terminal,
              toneClass: 'text-emerald-400',
              run: () => handleNavigate('environments:services'),
            },
          ]
        : []),
      ...(isModuleEnabled(enabledModules, 'workflow')
        ? [
            {
              key: 'sub:vars',
              label: tx('环境变量与密钥库', 'Environment Vars & Vault'),
              hint: tx('环境 · 变量', 'Envs · Vars'),
              keywords: 'env secret variable dotenv 环境变量 密钥',
              icon: KeyRound,
              toneClass: 'text-amber-400',
              run: () => handleNavigate('environments:vars'),
            },
          ]
        : []),
      {
        key: 'settings:modules',
        label: tx('功能模块与角色模式', 'Modules & Role Profiles'),
        hint: tx('设置 · 模块裁剪', 'Settings · Modules'),
        keywords: 'module profile role assistant developer fullstack 模块 角色 按需 裁剪',
        icon: Blocks,
        toneClass: 'text-emerald-400',
        run: () => openSettings('modules'),
      },
    ];
    const wsEntries = isModuleEnabled(enabledModules, 'code')
      ? workspaces.map((w) => ({
          key: `ws:${w.id}`,
          label: `${tx('切换代码库', 'Switch Repo')}: ${w.name}`,
          hint: w.path,
          keywords: `project workspace ${w.name.toLowerCase()} ${w.path.toLowerCase()}`,
          icon: FolderGit2,
          toneClass: 'text-indigo-400',
          run: () => {
            setActiveWsId(w.id);
            setTab('projects');
          },
        }))
      : [];
    return [...pages, ...shortcuts, ...wsEntries];
  }, [navGroups, workspaces, enabledModules, tx]);

  const filteredCmds = useMemo(() => {
    const q = cmdQuery.trim().toLowerCase();
    if (!q) return cmdEntries.slice(0, 12);
    return cmdEntries.filter(
      (it) => it.label.toLowerCase().includes(q) || it.keywords.includes(q) || it.hint.toLowerCase().includes(q)
    );
  }, [cmdQuery, cmdEntries]);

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
        filteredCmds[cmdIdx].run();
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

  useEffect(() => {
    document.documentElement.setAttribute('data-style', uiStyle);
    localStorage.setItem('loreline-style', uiStyle);
  }, [uiStyle]);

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

  const showWorkspaceCrumb =
    activeWs && (tab === 'overview' || tab === 'projects' || tab === 'access');

  return (
    <div className="app-shell h-[100dvh] w-screen overflow-hidden flex select-none bg-[var(--bg-base)]">
      {/* Left Navigation Sidebar — Unified Inverted-L Frame (zero T-junction seams, exact 48px optical baseline) */}
      <aside
        className={`app-sidebar ${
          sidebarCollapsed ? 'w-[58px] px-2' : 'w-[208px] px-3'
        } shrink-0 bg-[var(--bg-sidebar)] flex flex-col justify-between pb-3 z-20 transition-[width] duration-200 ease-out`}
      >
        <div className="space-y-2.5">
          {/* Brand Header — exact 48px height so logo & wordmark align pixel-for-pixel with topbar baseline */}
          <div className={`flex items-center ${sidebarCollapsed ? 'justify-center' : 'gap-2.5 px-1.5'} h-[48px] shrink-0`}>
            <AppTooltip content="Devgent Box · MCP Gateway" side="right" disabled={!sidebarCollapsed}>
              <button
                type="button"
                onClick={() => setTab('overview')}
                className="rounded-lg transition hover:scale-[1.03] active:scale-[0.97] shrink-0 cursor-pointer"
              >
                <BrandMark size={28} />
              </button>
            </AppTooltip>
            {!sidebarCollapsed && (
              <div className="min-w-0 flex items-baseline gap-1.5">
                <span className="text-[14.5px] font-semibold tracking-tight truncate text-[var(--text-main)]">
                  Devgent Box
                </span>
              </div>
            )}
          </div>

          <nav className="space-y-3.5">
            {navGroups.map((group, gi) => (
              <div key={gi} className="space-y-0.5">
                {!sidebarCollapsed && group.label && (
                  <div className="px-2.5 pb-1 text-[11px] font-medium tracking-wide text-[var(--text-muted)]">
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
                          sidebarCollapsed ? 'justify-center px-0 py-2' : 'justify-between px-2.5 py-1.5'
                        } rounded-lg text-[13.5px] transition-colors cursor-pointer ${
                          isAct
                            ? 'font-medium text-[var(--text-main)]'
                            : 'font-normal text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                        }`}
                      >
                        {isAct && (
                          <motion.span
                            layoutId="sidebar-active-pill"
                            transition={SPRING_SNAPPY}
                            className="absolute inset-0 rounded-lg bg-[var(--sidebar-active-bg)] border border-[var(--pill-active-border)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]"
                          />
                        )}
                        <span className="relative z-10 flex items-center gap-2.5">
                          <Icon
                            className={`w-[16px] h-[16px] transition-colors ${
                              isAct ? 'text-[var(--accent-primary)]' : 'text-[var(--text-muted)]'
                            }`}
                          />
                          {!sidebarCollapsed && item.label}
                        </span>
                        {!sidebarCollapsed && item.badge && (
                          <span
                            className={`relative z-10 text-[11.5px] font-mono-num px-1.5 py-0.2 rounded inline-flex items-center gap-1 ${
                              (item as any).liveBadge
                                ? 'bg-emerald-500/15 text-emerald-500 border border-emerald-500/25'
                                : 'bg-[var(--bg-hover)] text-[var(--text-muted)]'
                            }`}
                          >
                            {(item as any).liveBadge && (
                              <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 animate-pulse" />
                            )}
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

        <div className="pt-2.5 border-t border-[var(--border-subtle)]/60">
          <AppTooltip
            content={
              sidebarCollapsed
                ? `${t('nav.settings')} · ${health?.status === 'ok' ? t('shell.running') : t('shell.offline')} ${
                    health?.version ? `v${health.version.replace(/^v/i, '')}` : ''
                  }`
                : undefined
            }
            side="right"
            disabled={!sidebarCollapsed}
          >
            <button
              type="button"
              onClick={() => openSettings('appearance')}
              className={`group w-full rounded-lg transition-colors cursor-pointer flex items-center ${
                sidebarCollapsed
                  ? 'justify-center px-0 py-2 hover:bg-[var(--bg-hover)]'
                  : 'justify-between px-2.5 py-1.5 hover:bg-[var(--bg-hover)]'
              } text-[var(--text-sub)] hover:text-[var(--text-main)]`}
            >
              <span className="flex items-center gap-2.5 shrink-0">
                <span className="relative flex items-center justify-center shrink-0">
                  <Settings className="w-[15.5px] h-[15.5px] text-[var(--text-muted)] group-hover:text-[var(--text-main)] group-hover:rotate-45 transition-all duration-300" />
                  {sidebarCollapsed && (
                    <span
                      className={`absolute -top-0.5 -right-0.5 w-1.5 h-1.5 rounded-full ring-2 ring-[var(--bg-sidebar)] ${
                        health?.status === 'ok' ? 'bg-emerald-500' : 'bg-zinc-500'
                      }`}
                    />
                  )}
                </span>
                {!sidebarCollapsed && <span className="text-[13.5px] whitespace-nowrap">{t('nav.settings')}</span>}
              </span>
              {!sidebarCollapsed && (
                <span
                  title={health?.version ? `v${health.version.replace(/^v/i, '')}` : 'v2.1.0'}
                  className="inline-flex items-center gap-1.5 text-[11px] font-code text-[var(--text-muted)] min-w-0 max-w-[96px] ml-2"
                >
                  <span
                    className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                      health?.status === 'ok' ? 'bg-emerald-500' : 'bg-zinc-500'
                    }`}
                  />
                  <span className="truncate">
                    {health?.version
                      ? `v${health.version.replace(/^v/i, '').replace(/-\d+-g[0-9a-f]+(-dirty)?$/i, '-dev')}`
                      : 'v2.1.0'}
                  </span>
                </span>
              )}
            </button>
          </AppTooltip>
        </div>
      </aside>

      {/* Right Column: Unified Inverted-L Header + Single-Arc Flush Workspace Viewport */}
      <div className="flex-1 flex flex-col min-w-0 h-full overflow-hidden">
        <header
          id="app-topbar-root"
          className="group/topbar h-[48px] shrink-0 px-3 sm:px-4 bg-[var(--bg-header)] flex items-center justify-between gap-2 z-10"
        >
          <div className="flex items-center gap-1.5 min-w-0 flex-1 h-full">
            <AppTooltip content={sidebarCollapsed ? t('shell.expandSidebar') : t('shell.collapseSidebar')} side="bottom">
              <button
                type="button"
                onClick={() => setSidebarCollapsed((c) => !c)}
                className="w-[30px] h-[30px] rounded-lg hover:bg-[var(--bg-hover)] flex items-center justify-center text-[var(--text-muted)] hover:text-[var(--text-main)] transition-colors cursor-pointer shrink-0"
              >
                {sidebarCollapsed ? <PanelLeftOpen className="w-4 h-4" /> : <PanelLeftClose className="w-4 h-4" />}
              </button>
            </AppTooltip>

            <div className="flex items-center gap-1.5 min-w-0 h-full">
              <h1 className="text-[15px] font-semibold tracking-tight text-[var(--text-main)] whitespace-nowrap">
                {t(PAGE_TITLE_KEYS[tab])}
              </h1>
              {showWorkspaceCrumb && (
                <span className="inline-flex items-center gap-1.5 group-data-[hide-crumb=true]/topbar:hidden shrink-0">
                  <span className="text-[var(--text-muted)]/55 text-[13px]">/</span>
                  <button
                    type="button"
                    onClick={() => {
                      if (tab !== 'projects') setTab('projects');
                      else setCmdOpen(true);
                    }}
                    title={`${t('shell.currentWorkspace')}: ${activeWs.path}`}
                    className="inline-flex items-center gap-1.5 h-[30px] px-2.5 rounded-lg bg-[var(--bg-hover)] hover:bg-[var(--sidebar-active-bg)] text-[13px] font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer max-w-[170px]"
                  >
                    <FolderGit2 className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />
                    <span className="truncate">{activeWs.name}</span>
                  </button>
                </span>
              )}
            </div>

            <div id="app-topbar-context" className="flex items-center gap-1.5 min-w-0 h-full overflow-x-auto no-scrollbar" />
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            <div id="app-topbar-actions" className="flex items-center gap-1.5" />
            <button
              type="button"
              onClick={() => setCmdOpen(true)}
              className="h-[30px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/80 hover:bg-[var(--bg-surface-solid)] text-[13px] text-[var(--text-muted)] hover:text-[var(--text-main)] flex items-center gap-3 transition-colors cursor-pointer"
            >
              <span className="flex items-center gap-1.5">
                <Search className="w-3.5 h-3.5" />
                <span>{t('shell.quickJump')}</span>
              </span>
              <kbd className="font-code text-[10.5px] px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-[var(--text-muted)]">
                {shortcutLabel}
              </kbd>
            </button>

            <AppTooltip content={t('shell.switchLang')} side="bottom">
              <button
                type="button"
                onClick={toggleLocale}
                className="h-[30px] px-2 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/80 hover:bg-[var(--bg-surface-solid)] inline-flex items-center gap-1 text-[11.5px] font-code font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
              >
                <Languages className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                <span>{locale === 'zh' ? '中' : 'EN'}</span>
              </button>
            </AppTooltip>

            <AppTooltip content={isLight ? t('shell.switchDark') : t('shell.switchLight')} side="bottom">
              <button
                type="button"
                onClick={toggleTheme}
                className="w-[30px] h-[30px] rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)]/80 hover:bg-[var(--bg-surface-solid)] flex items-center justify-center text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
              >
                {isLight ? <Moon className="w-3.5 h-3.5" /> : <Sun className="w-3.5 h-3.5" />}
              </button>
            </AppTooltip>
          </div>
        </header>

        {/* Single-Arc Flush Workspace Viewport — seamless top-left inner curve, flush right & bottom */}
        <main className="workspace-sheet flex-1 min-h-0 flex flex-col overflow-hidden rounded-tl-2xl border-t border-l border-[var(--border-subtle)]/85 bg-[var(--bg-canvas)] px-4 sm:px-5 py-3.5 shadow-[inset_0_1px_0_var(--border-rim)]">
          <div className="w-full max-w-[1860px] mx-auto flex-1 min-h-0 flex flex-col overflow-hidden">
            {/* Persistent Keep-Alive Layer for ServersPage so active SSH PTY terminals survive cross-page navigation */}
            {serversMounted && (
              <div className={tab === 'servers' ? 'flex-1 min-h-0 flex flex-col overflow-hidden' : 'hidden'}>
                <Suspense
                  fallback={
                    <div className="flex-1 min-h-0 p-3 space-y-3">
                      <div className="h-10 rounded-xl shimmer-skeleton" />
                      <div className="h-64 rounded-xl shimmer-skeleton" />
                    </div>
                  }
                >
                  <ServersPage
                    workspaceId={activeWs?.id ?? 'global'}
                    isActive={tab === 'servers'}
                    onActiveTerminalsChange={setLiveTerminalCount}
                  />
                </Suspense>
              </div>
            )}

            {tab !== 'servers' && (
              <AnimatePresence mode="wait">
                <motion.div
                  key={tab}
                  initial={{ opacity: 0, y: 3 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0 }}
                  transition={{ duration: 0.12, ease: EASE_OUT_EXPO }}
                  className="flex-1 min-h-0 flex flex-col overflow-hidden"
                >
                  <Suspense
                    fallback={
                      <div className="flex-1 min-h-0 p-3 space-y-3">
                        <div className="h-10 rounded-xl shimmer-skeleton" />
                        <div className="h-64 rounded-xl shimmer-skeleton" />
                      </div>
                    }
                  >
                    {tab === 'overview' && (
                      <OverviewPage workspaceId={activeWs?.id ?? ''} onNavigate={handleNavigate} />
                    )}
                    {tab === 'memory' && (
                      <MemoryPage workspaceId={activeWs?.id ?? ''} onNavigate={handleNavigate} />
                    )}
                    {tab === 'databases' && <DataPage workspaceId={activeWs?.id ?? 'global'} />}
                    {tab === 'search' && <SearchPage />}
                    {tab === 'tasks' && (
                      <TasksPage
                        workspaces={workspaces}
                        activeWorkspace={activeWs ?? null}
                        initialFilter={taskFilter}
                        onSelectWorkspace={setActiveWsId}
                        onNavigate={handleNavigate}
                      />
                    )}
                    {tab === 'projects' && (
                      <ProjectsPage
                        workspaces={workspaces}
                        activeWorkspace={activeWs ?? null}
                        initialSubTab={projectSubTab}
                        initialCodeFile={pendingCodeFile}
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
                    {tab === 'access' && (
                      <AccessPage
                        workspaceId={activeWs?.id ?? 'global'}
                        initialSubTab={accessSubTab}
                        onNavigate={handleNavigate}
                      />
                    )}
                  </Suspense>
                </motion.div>
              </AnimatePresence>
            )}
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
                transition={{ duration: 0.14, ease: EASE_OUT_EXPO }}
                className="fixed inset-0 z-[70] flex items-start justify-center pt-[13vh] px-4 bg-black/48 backdrop-blur-[2px]"
                onClick={(e) => {
                  if (e.target === e.currentTarget) setCmdOpen(false);
                }}
              >
                <motion.div
                  role="dialog"
                  aria-modal="true"
                  aria-label={t('shell.cmdAria')}
                  initial={{ opacity: 0, scale: 0.97, y: -6 }}
                  animate={{ opacity: 1, scale: 1, y: 0 }}
                  exit={{ opacity: 0, scale: 0.98, y: -4 }}
                  transition={{ duration: 0.16, ease: EASE_OUT_EXPO }}
                  className="cyber-shimmer-frame w-full max-w-lg rounded-xl border border-[var(--accent-border)] bg-[var(--bg-surface-solid)] overflow-hidden"
                >
                  <div className="px-3.5 py-3 border-b border-[var(--border-subtle)] flex items-center gap-2.5">
                    <Search className="w-4 h-4 text-[var(--text-muted)] shrink-0" />
                    <input
                      ref={cmdInputRef}
                      value={cmdQuery}
                      onChange={(e) => setCmdQuery(e.target.value)}
                      placeholder={t('shell.cmdPlaceholder')}
                      className="w-full bg-transparent text-[13.5px] text-[var(--text-main)] outline-none placeholder:text-[var(--text-muted)]"
                    />
                    <kbd className="text-[10.5px] font-mono-num px-1.5 py-0.5 rounded border border-[var(--border-subtle)] text-[var(--text-muted)]">
                      ESC
                    </kbd>
                  </div>
                  <div className="p-1.5 max-h-[340px] overflow-y-auto text-[13.5px] space-y-0.5">
                    {filteredCmds.length === 0 ? (
                      <div className="py-6 text-center text-[12.5px] text-[var(--text-muted)]">{t('shell.cmdEmpty')}</div>
                    ) : (
                      filteredCmds.map((it, idx) => {
                        const Icon = it.icon;
                        const active = idx === cmdIdx;
                        return (
                          <button
                            key={it.key}
                            type="button"
                            onMouseEnter={() => setCmdIdx(idx)}
                            onClick={() => {
                              it.run();
                              setCmdOpen(false);
                            }}
                            className={`relative w-full text-left px-3 py-2 rounded-lg flex items-center justify-between gap-3 transition-colors cursor-pointer ${
                              active ? 'text-[var(--text-main)]' : 'text-[var(--text-sub)]'
                            }`}
                          >
                            {active && (
                              <motion.span
                                layoutId="cmd-palette-active"
                                transition={SPRING_SNAPPY}
                                className="absolute inset-0 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)]"
                              />
                            )}
                            <span className="relative z-10 flex items-center gap-2.5 min-w-0">
                              <Icon className={`w-4 h-4 shrink-0 ${it.toneClass}`} />
                              <span className="font-medium truncate">{it.label}</span>
                            </span>
                            <span className="relative z-10 text-[11.5px] font-code text-[var(--text-muted)] truncate max-w-[180px]">
                              {it.hint}
                            </span>
                          </button>
                        );
                      })
                    )}
                  </div>
                </motion.div>
              </motion.div>
            )}
          </AnimatePresence>,
          document.body
        )}

      {/* Add Project Workspace Centered Modal */}
      <CenterModal
        open={wsDrawerOpen}
        title={t('shell.addRepo')}
        onClose={() => setWsDrawerOpen(false)}
        footer={
          <div className="flex justify-end gap-2">
            <SecondaryButton onClick={() => setWsDrawerOpen(false)}>{t('shell.cancel')}</SecondaryButton>
            <PrimaryButton onClick={createWs}>{t('shell.create')}</PrimaryButton>
          </div>
        }
      >
        <div className="space-y-4">
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1.5">{t('shell.repoPath')}</label>
            <div className="flex items-center gap-2">
              <input
                value={newWsPath}
                onChange={(e) => setNewWsPath(e.target.value)}
                placeholder="/path/to/repo"
                className="field-input font-code flex-1"
              />
              <SecondaryButton onClick={() => setFolderPickerOpen(true)} className="shrink-0">
                <FolderOpen className="w-4 h-4 text-indigo-400" /> {t('shell.chooseFolder')}
              </SecondaryButton>
            </div>
          </div>
          <div>
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)] mb-1.5">{t('shell.repoName')}</label>
            <input
              value={newWsName}
              onChange={(e) => setNewWsName(e.target.value)}
              placeholder={tx('默认使用目录名', 'Defaults to folder name')}
              className="field-input"
            />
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
        uiStyle={uiStyle}
        health={health}
        moduleSnapshot={moduleSnapshot}
        onChangeThemeMode={setThemeMode}
        onChangePalette={setPalette}
        onChangeUIStyle={setUiStyle}
        onModulesChanged={setModuleSnapshot}
        onAISettingsSaved={() => setAiSettingsVersion((v) => v + 1)}
        onClose={() => setSettingsOpen(false)}
      />

      {/* First-Run Role Profile Picker (shown only on fresh installs with zero infra assets) */}
      <CenterModal
        open={Boolean(moduleSnapshot?.needs_onboarding)}
        title="选择工作台模式"
        subtitle="随时可在设置中调整"
        size="lg"
        onClose={() => handleOnboardingPick(moduleSnapshot?.profile || 'fullstack')}
      >
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
          {(moduleSnapshot?.profiles ?? []).map((p) => {
            const RoleIcon = p.id === 'assistant' ? Brain : p.id === 'developer' ? Code2 : Layers;
            return (
              <SpotlightSurface
                key={p.id}
                className="rounded-xl border border-[var(--border-subtle)] hover:border-[var(--accent-primary)] bg-[var(--bg-elevated)]/40 transition-[border-color,transform] duration-150 hover:-translate-y-[2px]"
              >
                <button
                  type="button"
                  disabled={onboardingSaving}
                  onClick={() => handleOnboardingPick(p.id)}
                  className="w-full h-full p-4 text-left flex flex-col justify-between gap-3.5 cursor-pointer disabled:opacity-60"
                >
                  <div className="space-y-2">
                    <div className="flex items-center justify-between gap-2">
                      <span className="w-8 h-8 rounded-lg border border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-primary)] flex items-center justify-center shrink-0">
                        <RoleIcon className="w-4 h-4" />
                      </span>
                      <span className="text-[10.5px] px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] text-[var(--text-muted)]">
                        {p.tagline}
                      </span>
                    </div>
                    <div className="text-[14px] font-semibold text-[var(--text-main)]">{p.name}</div>
                    <p className="text-[12px] leading-relaxed text-[var(--text-sub)]">{p.description}</p>
                  </div>
                  <div className="flex items-center justify-between text-[11.5px] pt-2 border-t border-[var(--border-subtle)]/70">
                    <span className="font-mono-num text-[var(--text-muted)]">含 {p.modules.length} 个模块</span>
                    <span className="font-medium text-[var(--accent-primary)]">启用 →</span>
                  </div>
                </button>
              </SpotlightSurface>
            );
          })}
        </div>
      </CenterModal>

      <LiveActivityHUD workspaceId={activeWs?.id} onNavigate={handleNavigate} />
    </div>
  );
}

export default function App() {
  return (
    <I18nProvider>
      <ToastProvider>
        <Shell />
      </ToastProvider>
    </I18nProvider>
  );
}
