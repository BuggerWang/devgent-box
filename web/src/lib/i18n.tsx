import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';

export type Locale = 'zh' | 'en';

const STORAGE_KEY = 'devgent-locale';

function detectInitialLocale(): Locale {
  if (typeof window === 'undefined') return 'zh';
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (stored === 'zh' || stored === 'en') return stored;
    const lang = (window.navigator.language || '').toLowerCase();
    return lang.startsWith('zh') ? 'zh' : 'en';
  } catch {
    return 'zh';
  }
}

const MESSAGES = {
  zh: {
    // Navigation & Page Titles
    'nav.group.assets': '资产池',
    'nav.group.workspace': '工作区',
    'nav.group.gateway': '网关',
    'nav.overview': '总览',
    'nav.memory': '记忆',
    'nav.databases': '数据库',
    'nav.search': '检索',
    'nav.servers': '服务器',
    'nav.tasks': '任务',
    'nav.projects': '代码库',
    'nav.environments': '环境',
    'nav.extensions': '扩展',
    'nav.access': '接入',
    'nav.settings': '设置',

    // Topbar & Shell
    'shell.expandSidebar': '展开侧边栏',
    'shell.collapseSidebar': '收起侧边栏',
    'shell.quickJump': '快速跳转...',
    'shell.switchDark': '切换暗色模式',
    'shell.switchLight': '切换亮色模式',
    'shell.switchLang': 'Switch to English',
    'shell.running': '运行中',
    'shell.offline': '离线',
    'shell.currentWorkspace': '当前工作区',
    'shell.cmdPlaceholder': '搜索页面、任务、环境或切换代码库...',
    'shell.cmdEmpty': '无匹配页面或项目',
    'shell.cmdAria': '快捷导航',
    'shell.addRepo': '添加本地代码库',
    'shell.repoName': '项目名称',
    'shell.repoPath': '本地目录路径',
    'shell.chooseFolder': '选择目录',
    'shell.cancel': '取消',
    'shell.create': '创建',
    'shell.save': '保存',
    'shell.confirm': '确认',
    'shell.close': '关闭',
    'shell.copy': '复制',
    'shell.copied': '已复制',

    // Settings Modal
    'settings.title': '设置',
    'settings.tab.appearance': '外观',
    'settings.tab.modules': '模块',
    'settings.tab.ai': 'AI 模型',
    'settings.tab.storage': '存储',
    'settings.tab.about': '关于',
    'settings.language': '界面语言',
    'settings.languageHint': '即时切换中英文界面，MCP 工具协议与提示词不受影响',
    'settings.themeMode': '外观模式',
    'settings.theme.dark': '暗色',
    'settings.theme.light': '亮色',
    'settings.theme.system': '跟随系统',
    'settings.uiStyle': '界面风格',
    'settings.palette': '主题配色',
    'settings.ambientFX': '背景微动效',

    // Memory Page
    'memory.tab.sessions': '会话记录',
    'memory.tab.entries': '长期记忆',
    'memory.sessionsUnit': '会话',
    'memory.turnsUnit': '轮',
    'memory.pendingCount': '待确认',
    'memory.sources': '来源',
    'memory.sourcesTip': '查看本机已检测到的 Agent 采集来源',
    'memory.import': '导入',
    'memory.importTip': '导入网页 AI 或 Markdown 历史对话',
    'memory.sync': '同步',
    'memory.syncing': '同步中',
    'memory.syncTip': '增量扫描本地各 Agent 会话目录',
    'memory.newEntry': '新建记忆',
    'memory.searchPlaceholder': 'FTS5 全文检索...',
    'memory.all': '全部',
    'memory.starredOnly': '仅看星标会话',
    'memory.noHits': '未命中相关对话片段',
    'memory.noSessions': '尚未采集到本地会话',
    'memory.scanSources': '扫描本机来源',
    'memory.star': '星标置顶',
    'memory.unstar': '取消星标',
    'memory.orderNewest': '最新优先',
    'memory.orderOldest': '最早优先',
    'memory.orderTip': '切换消息排序（最新优先 / 最早优先）',
    'memory.handoff': '接力摘要',
    'memory.handoffLoading': '生成中...',
    'memory.toTask': '转任务',
    'memory.noMessages': '暂无可展示消息',
    'memory.saveMemory': '沉淀记忆',
    'memory.selectSession': '选择左侧会话查看完整对话',
    'memory.justNow': '刚刚',
  },
  en: {
    // Navigation & Page Titles
    'nav.group.assets': 'Assets',
    'nav.group.workspace': 'Workspace',
    'nav.group.gateway': 'Gateway',
    'nav.overview': 'Overview',
    'nav.memory': 'Memory',
    'nav.databases': 'Databases',
    'nav.search': 'Search',
    'nav.servers': 'Servers',
    'nav.tasks': 'Tasks',
    'nav.projects': 'Repositories',
    'nav.environments': 'Environments',
    'nav.extensions': 'Extensions',
    'nav.access': 'Access',
    'nav.settings': 'Settings',

    // Topbar & Shell
    'shell.expandSidebar': 'Expand sidebar',
    'shell.collapseSidebar': 'Collapse sidebar',
    'shell.quickJump': 'Quick jump...',
    'shell.switchDark': 'Switch to dark mode',
    'shell.switchLight': 'Switch to light mode',
    'shell.switchLang': '切换为简体中文',
    'shell.running': 'Online',
    'shell.offline': 'Offline',
    'shell.currentWorkspace': 'Active workspace',
    'shell.cmdPlaceholder': 'Search pages, tasks, environments, or switch repo...',
    'shell.cmdEmpty': 'No matching pages or repositories',
    'shell.cmdAria': 'Quick Navigation',
    'shell.addRepo': 'Add Local Repository',
    'shell.repoName': 'Project Name',
    'shell.repoPath': 'Local Directory Path',
    'shell.chooseFolder': 'Browse',
    'shell.cancel': 'Cancel',
    'shell.create': 'Create',
    'shell.save': 'Save',
    'shell.confirm': 'Confirm',
    'shell.close': 'Close',
    'shell.copy': 'Copy',
    'shell.copied': 'Copied',

    // Settings Modal
    'settings.title': 'Settings',
    'settings.tab.appearance': 'Appearance',
    'settings.tab.modules': 'Modules',
    'settings.tab.ai': 'AI Model',
    'settings.tab.storage': 'Storage',
    'settings.tab.about': 'About',
    'settings.language': 'Interface Language',
    'settings.languageHint': 'Switches Web UI immediately without affecting MCP protocol prompts',
    'settings.themeMode': 'Theme Mode',
    'settings.theme.dark': 'Dark',
    'settings.theme.light': 'Light',
    'settings.theme.system': 'System',
    'settings.uiStyle': 'Visual Style',
    'settings.palette': 'Color Palette',
    'settings.ambientFX': 'Ambient Motion',

    // Memory Page
    'memory.tab.sessions': 'Sessions',
    'memory.tab.entries': 'Long-Term Memory',
    'memory.sessionsUnit': 'sessions',
    'memory.turnsUnit': 'turns',
    'memory.pendingCount': 'pending',
    'memory.sources': 'Sources',
    'memory.sourcesTip': 'Inspect detected local Agent session sources',
    'memory.import': 'Import',
    'memory.importTip': 'Import web AI or Markdown chat history',
    'memory.sync': 'Sync',
    'memory.syncing': 'Syncing',
    'memory.syncTip': 'Incrementally scan local Agent session folders',
    'memory.newEntry': 'New Memory',
    'memory.searchPlaceholder': 'FTS5 full-text search...',
    'memory.all': 'All',
    'memory.starredOnly': 'Starred sessions only',
    'memory.noHits': 'No matching snippets found',
    'memory.noSessions': 'No local sessions collected yet',
    'memory.scanSources': 'Scan Local Sources',
    'memory.star': 'Star & pin',
    'memory.unstar': 'Remove star',
    'memory.orderNewest': 'Newest first',
    'memory.orderOldest': 'Oldest first',
    'memory.orderTip': 'Toggle message order (Newest first / Oldest first)',
    'memory.handoff': 'Handoff Brief',
    'memory.handoffLoading': 'Generating...',
    'memory.toTask': 'To Task',
    'memory.noMessages': 'No messages to display',
    'memory.saveMemory': 'Save Memory',
    'memory.selectSession': 'Select a session on the left to read',
    'memory.justNow': 'Just now',
  },
} as const;

export type I18nKey = keyof typeof MESSAGES.zh;

interface I18nContextValue {
  locale: Locale;
  setLocale: (next: Locale) => void;
  toggleLocale: () => void;
  t: (key: I18nKey) => string;
  tx: (zh: string, en: string) => string;
}

const I18nContext = createContext<I18nContextValue>({
  locale: 'zh',
  setLocale: () => {},
  toggleLocale: () => {},
  t: (k) => MESSAGES.zh[k],
  tx: (zh) => zh,
});

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(detectInitialLocale);

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next);
    try {
      window.localStorage.setItem(STORAGE_KEY, next);
    } catch {}
  }, []);

  const toggleLocale = useCallback(() => {
    setLocaleState((prev) => {
      const next: Locale = prev === 'zh' ? 'en' : 'zh';
      try {
        window.localStorage.setItem(STORAGE_KEY, next);
      } catch {}
      return next;
    });
  }, []);

  useEffect(() => {
    if (typeof document !== 'undefined') {
      document.documentElement.lang = locale === 'zh' ? 'zh-CN' : 'en';
    }
  }, [locale]);

  const value = useMemo<I18nContextValue>(
    () => ({
      locale,
      setLocale,
      toggleLocale,
      t: (key: I18nKey) => MESSAGES[locale][key] ?? MESSAGES.zh[key],
      tx: (zh: string, en: string) => (locale === 'en' ? en : zh),
    }),
    [locale, setLocale, toggleLocale]
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n() {
  return useContext(I18nContext);
}
