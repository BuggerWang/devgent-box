import { useEffect, useMemo, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Blocks,
  Copy,
  Database,
  FolderGit2,
  FolderOpen,
  LayoutGrid,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Server,
  ShieldCheck,
  Sun,
} from 'lucide-react';
import { api, type Workspace } from './lib/api';
import {
  AppTooltip,
  CenterModal,
  PrimaryButton,
  SPRING_SNAPPY,
  SecondaryButton,
  ToastProvider,
  useToast,
} from './components/Primitives';
import { FolderPickerModal } from './components/FolderPickerModal';
import { BrandMark } from './components/BrandMark';
import { LiveActivityHUD } from './components/LiveActivityHUD';
import { OverviewPage } from './pages/OverviewPage';
import { DataPage } from './pages/DataPage';
import { SearchPage } from './pages/SearchPage';
import { ServersPage } from './pages/ServersPage';
import { ProjectsPage, type ProjectSubTab } from './pages/ProjectsPage';
import { ExtensionsPage } from './pages/ExtensionsPage';
import { AccessPage } from './pages/AccessPage';

type TabID = 'overview' | 'databases' | 'search' | 'servers' | 'projects' | 'extensions' | 'access';

const PAGE_TITLES: Record<TabID, string> = {
  overview: '总览',
  databases: '数据库',
  search: '检索',
  servers: '服务器',
  projects: '项目',
  extensions: '扩展',
  access: '接入',
};

function Shell() {
  const toast = useToast();
  const [tab, setTab] = useState<TabID>('overview');
  const [projectSubTab, setProjectSubTab] = useState<ProjectSubTab>('profile');
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [activeWsId, setActiveWsId] = useState('');
  const [isLight, setIsLight] = useState(() => localStorage.getItem('loreline-theme') === 'light');
  const [palette, setPalette] = useState<'magpie' | 'claude' | 'linear'>(
    () => (localStorage.getItem('loreline-palette') as 'magpie' | 'claude' | 'linear') || 'magpie'
  );
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);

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
      setProjectSubTab('env');
      setTab('projects');
      return;
    }
    if (target === 'projects') {
      setProjectSubTab('profile');
      setTab('projects');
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
          { id: 'databases' as TabID, label: '数据库', keywords: 'db database sql postgres mysql sqlite redis schema 数据库 缓存', icon: Database, toneClass: 'text-sky-400', badge: '' },
          { id: 'search' as TabID, label: '检索', keywords: 'search elasticsearch es solr index core mapping 检索 索引', icon: Search, toneClass: 'text-violet-400', badge: '' },
          { id: 'servers' as TabID, label: '服务器', keywords: 'ssh server docker sftp pty terminal 服务器 容器 终端', icon: Server, toneClass: 'text-emerald-400', badge: '' },
        ],
      },
      {
        label: '工作区',
        items: [
          { id: 'projects' as TabID, label: '项目', keywords: 'project workspace git svn env secret bindings runbook service 项目 代码 密钥 关联 画像 服务', icon: FolderGit2, toneClass: 'text-indigo-400', badge: workspaces.length > 0 ? String(workspaces.length) : '' },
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
    document.documentElement.classList.toggle('light-theme', isLight);
    localStorage.setItem('loreline-theme', isLight ? 'light' : 'dark');
  }, [isLight]);

  useEffect(() => {
    document.documentElement.setAttribute('data-palette', palette);
    localStorage.setItem('loreline-palette', palette);
  }, [palette]);

  const toggleTheme = () => setIsLight((v) => !v);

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
          sidebarCollapsed ? 'w-[68px] px-2.5' : 'w-[224px] px-3.5'
        } shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-sidebar)] flex flex-col justify-between py-4 z-20 transition-[width] duration-200 ease-out`}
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
                            className="absolute inset-0 rounded-xl bg-[var(--pill-bg)] border border-[var(--pill-active-border)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]"
                          >
                            <span
                              className="absolute left-0 top-2.5 bottom-2.5 w-[3px] rounded-r-full"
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

        <AppTooltip content={`点击复制 ${window.location.origin}/mcp`} side="right">
          <button
            type="button"
            onClick={async () => {
              const url = `${window.location.origin}/mcp`;
              await navigator.clipboard.writeText(url).catch(() => {});
              toast(`已复制 ${url}`);
            }}
            className={`group rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] transition-colors ${
              sidebarCollapsed ? 'px-0 py-2.5 justify-center' : 'px-3 py-2.5 justify-between'
            } flex items-center gap-2 cursor-pointer`}
          >
            <div className="flex items-center gap-2 min-w-0">
              <span className="w-2 h-2 rounded-full bg-emerald-500 shrink-0" />
              {!sidebarCollapsed && (
                <span className="text-[13px] font-code text-[var(--text-sub)] group-hover:text-[var(--text-main)] truncate">
                  {window.location.host}/mcp
                </span>
              )}
            </div>
            {!sidebarCollapsed && (
              <Copy className="w-3.5 h-3.5 text-[var(--text-muted)] group-hover:text-[var(--text-main)] shrink-0 transition-colors" />
            )}
          </button>
        </AppTooltip>
      </aside>

      {/* Main Content — True Single-Viewport 100dvh Shell */}
      <div className="flex-1 flex flex-col min-w-0 h-full overflow-hidden">
        <header className="h-[56px] shrink-0 px-5 border-b border-[var(--border-subtle)] bg-[var(--bg-header)] flex items-center justify-between gap-4 z-10">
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

          <div className="flex items-center gap-2.5">
            {/* Minimal 3-Dot Palette Swatch Switcher */}
            <div className="hidden sm:flex items-center gap-1.5 px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]">
              {(
                [
                  { id: 'magpie', label: '曜石深松', dot: '#10b981' },
                  { id: 'claude', label: '墨砚暖瓷', dot: '#d97757' },
                  { id: 'linear', label: '深海钛银', dot: '#3b82f6' },
                ] as const
              ).map((p) => {
                const active = palette === p.id;
                return (
                  <AppTooltip key={p.id} content={p.label} side="bottom">
                    <button
                      type="button"
                      onClick={() => setPalette(p.id)}
                      aria-label={p.label}
                      className={`w-5 h-5 rounded-full flex items-center justify-center transition cursor-pointer ${
                        active ? 'ring-2 ring-offset-1 ring-offset-[var(--bg-surface-solid)] ring-[var(--border-bright)] scale-105' : 'opacity-60 hover:opacity-100'
                      }`}
                    >
                      <span className="w-3 h-3 rounded-full" style={{ backgroundColor: p.dot }} />
                    </button>
                  </AppTooltip>
                );
              })}
            </div>

            <motion.button
              whileTap={{ scale: 0.98 }}
              onClick={() => setCmdOpen(true)}
              className="px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] text-[13.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-2.5 transition-colors cursor-pointer"
            >
              <span className="flex items-center gap-1.5">
                <Search className="w-3.5 h-3.5 text-[var(--text-muted)]" /> 搜索
              </span>
              <kbd className="font-code text-[11.5px] px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] border border-[var(--border-subtle)] text-[var(--text-sub)]">⌘K</kbd>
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
                initial={{ opacity: 0, y: 3 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0 }}
                transition={{ duration: 0.12, ease: [0.22, 1, 0.36, 1] }}
                className="flex-1 min-h-0 flex flex-col overflow-hidden"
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
                    onSelectWorkspace={setActiveWsId}
                    onOpenCreateWorkspace={() => setWsDrawerOpen(true)}
                    onWorkspacesChanged={loadWorkspaces}
                    onNavigate={handleNavigate}
                  />
                )}
                {tab === 'extensions' && (
                  <ExtensionsPage workspaces={workspaces} activeWorkspace={activeWs ?? null} />
                )}
                {tab === 'access' && activeWs && <AccessPage workspaceId={activeWs.id} />}
              </motion.div>
            </AnimatePresence>
          </div>
        </main>
      </div>

      {/* Searchable Spring Cmd+K Command Palette */}
      <AnimatePresence>
        {cmdOpen && (
          <motion.div
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.15 }}
            className="fixed inset-0 z-50 flex items-start justify-center pt-28 px-4 bg-black/50 backdrop-blur-sm"
            onClick={(e) => {
              if (e.target === e.currentTarget) setCmdOpen(false);
            }}
          >
            <motion.div
              initial={{ opacity: 0, scale: 0.96, y: -8 }}
              animate={{ opacity: 1, scale: 1, y: 0 }}
              exit={{ opacity: 0, scale: 0.96, y: -6 }}
              transition={SPRING_SNAPPY}
              className="w-full max-w-lg rounded-2xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden"
              style={{ boxShadow: 'var(--popover-shadow)' }}
            >
              <div className="px-4 py-3.5 border-b border-[var(--border-subtle)] flex items-center gap-3">
                <Search className="w-4 h-4 text-[var(--text-muted)] shrink-0" />
                <input
                  ref={cmdInputRef}
                  value={cmdQuery}
                  onChange={(e) => setCmdQuery(e.target.value)}
                  placeholder="输入关键词跳转模块..."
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
                        onMouseEnter={() => setCmdIdx(idx)}
                        onClick={() => {
                          setTab(it.id);
                          setCmdOpen(false);
                        }}
                        className={`w-full text-left px-3.5 py-2.5 rounded-xl flex items-center justify-between transition cursor-pointer ${
                          active ? 'bg-[var(--pill-bg)] text-[var(--text-main)]' : 'text-[var(--text-sub)]'
                        }`}
                      >
                        <span className="flex items-center gap-3">
                          <Icon className={`w-4 h-4 ${it.toneClass}`} />
                          <span className="font-medium">{it.label}</span>
                        </span>
                        <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">{it.id}</span>
                      </button>
                    );
                  })
                )}
              </div>
            </motion.div>
          </motion.div>
        )}
      </AnimatePresence>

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
