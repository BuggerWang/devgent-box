import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  ArrowDownWideNarrow,
  ArrowRightLeft,
  ArrowUpNarrowWide,
  BookmarkPlus,
  Bot,
  Brain,
  Check,
  CheckCircle2,
  FolderGit2,
  ListTodo,
  MessageSquare,
  Pencil,
  Plus,
  Radar,
  RefreshCw,
  Search,
  Send,
  Sparkles,
  Star,
  Upload,
  User,
  X,
} from 'lucide-react';
import {
  api,
  type MemoryEntry,
  type MemoryExportResult,
  type MemoryHandoffDraft,
  type MemoryMessage,
  type MemorySearchHit,
  type MemorySession,
  type MemoryStats,
} from '../lib/api';
import { TopbarButton, TopbarSlot, UnderlineTabs } from '../components/WorkbenchChrome';
import {
  AetherSelect,
  CenterModal,
  ConfirmAction,
  EASE_OUT_EXPO,
  FormField,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  SPRING_SNAPPY,
  useToast,
} from '../components/Primitives';
import { AnimatedNumber, MorphCopyIcon, SlidingPill, SpotlightSurface } from '../components/MotionCraft';
import { useI18n } from '../lib/i18n';

export type MemorySubTab = 'sessions' | 'entries';

const CLIENT_META: Record<string, { label: string; short: string; cls: string }> = {
  antigravity: { label: 'Antigravity', short: 'AGY', cls: 'bg-emerald-500/12 text-emerald-500 border-emerald-500/25' },
  codex: { label: 'Codex', short: 'CDX', cls: 'bg-sky-500/12 text-sky-500 border-sky-500/25' },
  claude_code: { label: 'Claude Code', short: 'CC', cls: 'bg-amber-500/12 text-amber-500 border-amber-500/25' },
  cursor: { label: 'Cursor', short: 'CUR', cls: 'bg-cyan-500/12 text-cyan-500 border-cyan-500/25' },
  opencode: { label: 'OpenCode', short: 'OC', cls: 'bg-teal-500/12 text-teal-500 border-teal-500/25' },
  cline: { label: 'Cline / Roo', short: 'CLN', cls: 'bg-rose-500/12 text-rose-500 border-rose-500/25' },
  pi: { label: 'Pi CLI', short: 'PI', cls: 'bg-violet-500/12 text-violet-500 border-violet-500/25' },
  gemini_cli: { label: 'Gemini CLI', short: 'GEM', cls: 'bg-indigo-500/12 text-indigo-500 border-indigo-500/25' },
  workbuddy: { label: 'WorkBuddy', short: 'WB', cls: 'bg-lime-500/12 text-lime-500 border-lime-500/25' },
  deepseek_harness: { label: 'DeepSeek', short: 'DSH', cls: 'bg-blue-500/12 text-blue-500 border-blue-500/25' },
  qwen_code: { label: 'Qwen Code', short: 'QWN', cls: 'bg-purple-500/12 text-purple-500 border-purple-500/25' },
  markdown_import: { label: '归档 / 导入', short: 'MD', cls: 'bg-zinc-500/12 text-zinc-400 border-zinc-500/25' },
  chatgpt: { label: 'ChatGPT', short: 'GPT', cls: 'bg-emerald-500/12 text-emerald-500 border-emerald-500/25' },
  claude: { label: 'Claude Web', short: 'CLD', cls: 'bg-amber-500/12 text-amber-500 border-amber-500/25' },
  deepseek: { label: 'DeepSeek Web', short: 'DS', cls: 'bg-blue-500/12 text-blue-500 border-blue-500/25' },
};

const KIND_META: Record<MemoryEntry['kind'], { label: string; cls: string }> = {
  decision: { label: '决策', cls: 'bg-sky-500/12 text-sky-500 border-sky-500/25' },
  fact: { label: '事实', cls: 'bg-emerald-500/12 text-emerald-500 border-emerald-500/25' },
  rule: { label: '规范', cls: 'bg-violet-500/12 text-violet-500 border-violet-500/25' },
  open_question: { label: '待解', cls: 'bg-amber-500/12 text-amber-500 border-amber-500/25' },
};

const STATUS_META: Record<MemoryEntry['status'], { label: string; cls: string; rail: string }> = {
  proposed: { label: '待确认', cls: 'bg-amber-500/14 text-amber-500 border-amber-500/30', rail: 'border-l-amber-500' },
  confirmed: { label: '已确认', cls: 'bg-emerald-500/12 text-emerald-500 border-emerald-500/25', rail: 'border-l-emerald-500' },
  to_verify: { label: '待验证', cls: 'bg-sky-500/12 text-sky-500 border-sky-500/25', rail: 'border-l-sky-500' },
  superseded: {
    label: '已替代',
    cls: 'bg-[var(--bg-subtle)] text-[var(--text-muted)] border-[var(--border-subtle)]',
    rail: 'border-l-[var(--border-bright)]',
  },
};

function fmtRelative(iso: string, locale: 'zh' | 'en' = 'zh'): string {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return iso.slice(0, 10);
  const diff = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (locale === 'en') {
    if (diff < 60) return 'Just now';
    if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
    if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
    if (diff < 86400 * 30) return `${Math.floor(diff / 86400)}d ago`;
    return iso.slice(0, 10);
  }
  if (diff < 60) return '刚刚';
  if (diff < 3600) return `${Math.floor(diff / 60)}m 前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h 前`;
  if (diff < 86400 * 30) return `${Math.floor(diff / 86400)}d 前`;
  return iso.slice(0, 10);
}

function baseName(p: string): string {
  if (!p) return '';
  const parts = p.replace(/[\\/]+$/, '').split(/[\\/]/);
  return parts[parts.length - 1] || p;
}

function renderSnippet(raw: string) {
  const parts = raw.split(/(\[\[.*?\]\])/g);
  return parts.map((seg, i) => {
    if (seg.startsWith('[[') && seg.endsWith(']]')) {
      return (
        <mark key={i} className="px-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent-primary)] font-medium">
          {seg.slice(2, -2)}
        </mark>
      );
    }
    return <span key={i}>{seg}</span>;
  });
}

export function MemoryPage({
  workspaceId,
  initialSubTab = 'sessions',
  onNavigate,
}: {
  workspaceId: string;
  initialSubTab?: MemorySubTab;
  onNavigate: (target: string) => void;
}) {
  const toast = useToast();
  const { locale, t, tx } = useI18n();
  const [subTab, setSubTab] = useState<MemorySubTab>(initialSubTab);
  const [stats, setStats] = useState<MemoryStats | null>(null);
  const [syncing, setSyncing] = useState(false);

  // Sessions & FTS5 search
  const [clientFilter, setClientFilter] = useState('all');
  const [starredOnly, setStarredOnly] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [sessions, setSessions] = useState<MemorySession[]>([]);
  const [searchHits, setSearchHits] = useState<MemorySearchHit[]>([]);
  const [searching, setSearching] = useState(false);

  // Selected session detail (newest-first by default so latest turns appear at the top)
  const [activeSession, setActiveSession] = useState<MemorySession | null>(null);
  const [messages, setMessages] = useState<MemoryMessage[]>([]);
  const [msgOrder, setMsgOrder] = useState<'desc' | 'asc'>('desc');
  const [loadingMsgs, setLoadingMsgs] = useState(false);
  const [highlightIdx, setHighlightIdx] = useState<number | null>(null);
  const [copiedMsgId, setCopiedMsgId] = useState<number | null>(null);
  const msgRefs = useRef<Map<number, HTMLDivElement>>(new Map());

  // Handoff modal & native Agent exporter modal
  const [handoffDraft, setHandoffDraft] = useState<MemoryHandoffDraft | null>(null);
  const [handoffLoading, setHandoffLoading] = useState(false);
  const [copiedHandoff, setCopiedHandoff] = useState(false);
  const [convertingTask, setConvertingTask] = useState(false);
  const [exportModalOpen, setExportModalOpen] = useState(false);
  const [exportForm, setExportForm] = useState<{ target: 'codex' | 'claude_code'; work_dir: string; max_turns: number }>({
    target: 'codex',
    work_dir: '',
    max_turns: 24,
  });
  const [exporting, setExporting] = useState(false);
  const [exportResult, setExportResult] = useState<MemoryExportResult | null>(null);
  const [copiedResumeCmd, setCopiedResumeCmd] = useState(false);

  // Curated memory entries
  const [entries, setEntries] = useState<MemoryEntry[]>([]);
  const [statusFilter, setStatusFilter] = useState('all');
  const [kindFilter, setKindFilter] = useState('all');
  const [entryQuery, setEntryQuery] = useState('');

  // Modals
  const [entryModalOpen, setEntryModalOpen] = useState(false);
  const [sourcesModalOpen, setSourcesModalOpen] = useState(false);
  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importForm, setImportForm] = useState({ client: 'chatgpt', title: '', content: '' });
  const [importing, setImporting] = useState(false);
  const [editingEntry, setEditingEntry] = useState<MemoryEntry | null>(null);
  const [entryForm, setEntryForm] = useState({
    title: '',
    content: '',
    kind: 'decision' as MemoryEntry['kind'],
    scope: 'project' as MemoryEntry['scope'],
    status: 'confirmed' as 'confirmed' | 'to_verify' | 'proposed',
    source_session: '',
    source_msg_idx: -1,
  });
  const [entrySaving, setEntrySaving] = useState(false);

  const loadStats = useCallback(async () => {
    try {
      setStats(await api.memoryStats());
    } catch {}
  }, []);

  const loadSessions = useCallback(async () => {
    try {
      const list = await api.memorySessions({
        client: clientFilter === 'all' ? '' : clientFilter,
        starred: starredOnly,
        limit: 80,
      });
      setSessions(list);
      setActiveSession((prev) => {
        if (prev && list.some((s) => s.id === prev.id)) return prev;
        return list[0] ?? null;
      });
    } catch {}
  }, [clientFilter, starredOnly]);

  const loadEntries = useCallback(async () => {
    try {
      const list = await api.memoryListEntries({
        status: statusFilter === 'all' ? '' : statusFilter,
        kind: kindFilter === 'all' ? '' : kindFilter,
        q: entryQuery.trim(),
      });
      setEntries(list);
    } catch {}
  }, [statusFilter, kindFilter, entryQuery]);

  const openSession = useCallback(
    async (sessionId: string, jumpToIdx: number | null = null, orderOverride?: 'desc' | 'asc') => {
      const targetOrder = orderOverride ?? msgOrder;
      setLoadingMsgs(true);
      setHighlightIdx(jumpToIdx);
      try {
        let res = await api.memorySessionMessages(sessionId, 300, 0, targetOrder);
        // When jumping to a search hit outside the latest/earliest 300 window, load a centered window around jumpToIdx
        if (jumpToIdx !== null && !res.messages.some((m) => m.msg_index === jumpToIdx)) {
          const offset = Math.max(0, jumpToIdx - 20);
          res = await api.memorySessionMessages(sessionId, 300, offset, 'asc');
          if (targetOrder === 'desc') {
            res = { ...res, messages: [...res.messages].reverse() };
          }
        }
        setActiveSession(res.session);
        setMessages(res.messages);
        if (jumpToIdx !== null) {
          requestAnimationFrame(() => {
            msgRefs.current.get(jumpToIdx)?.scrollIntoView({ behavior: 'smooth', block: 'center' });
          });
        }
      } catch (e: any) {
        toast(e?.message || tx('读取会话失败', 'Failed to load session'), 'err');
      } finally {
        setLoadingMsgs(false);
      }
    },
    [toast, msgOrder, tx]
  );

  const handleToggleMsgOrder = () => {
    const next: 'desc' | 'asc' = msgOrder === 'desc' ? 'asc' : 'desc';
    setMsgOrder(next);
    if (activeSession) {
      void openSession(activeSession.id, null, next);
    }
  };

  useEffect(() => {
    loadStats();
    loadSessions();
    loadEntries();
  }, [loadStats, loadSessions, loadEntries]);

  useEffect(() => {
    if (activeSession && messages.length === 0 && !loadingMsgs) {
      void openSession(activeSession.id, null);
    }
  }, [activeSession?.id]);

  // Debounced hybrid FTS5 search
  useEffect(() => {
    const q = searchQuery.trim();
    if (!q) {
      setSearchHits([]);
      setSearching(false);
      return;
    }
    setSearching(true);
    const timer = window.setTimeout(async () => {
      try {
        const hits = await api.memorySearch(q, '', clientFilter === 'all' ? '' : clientFilter, 30);
        setSearchHits(hits);
      } catch {
        setSearchHits([]);
      } finally {
        setSearching(false);
      }
    }, 180);
    return () => window.clearTimeout(timer);
  }, [searchQuery, clientFilter]);

  const handleSync = async () => {
    if (syncing) return;
    setSyncing(true);
    try {
      const res = await api.memorySync();
      setStats(res.stats);
      await loadSessions();
      const rep = res.report;
      const failSuffix =
        rep.failed_files && rep.failed_files > 0
          ? tx(`，${rep.failed_files} 个文件解析失败`, `, ${rep.failed_files} failed`)
          : '';
      toast(
        rep.new_turns > 0
          ? tx(
              `同步完成：扫描 ${rep.scanned_files} 文件，新增 ${rep.new_turns} 轮${failSuffix} (${rep.duration_ms}ms)`,
              `Synced: ${rep.scanned_files} files, +${rep.new_turns} turns${failSuffix} (${rep.duration_ms}ms)`
            )
          : tx(
              `已最新：扫描 ${rep.scanned_files} 文件${failSuffix} (${rep.duration_ms}ms)`,
              `Up to date: ${rep.scanned_files} files${failSuffix} (${rep.duration_ms}ms)`
            ),
        rep.failed_files && rep.failed_files > 0 ? 'info' : 'ok'
      );
    } catch (e: any) {
      toast(e?.message || '同步失败', 'err');
    } finally {
      setSyncing(false);
    }
  };

  const handleToggleStar = async (sess: MemorySession) => {
    const next = !sess.starred;
    try {
      await api.memoryToggleStar(sess.id, next);
      setSessions((prev) => prev.map((s) => (s.id === sess.id ? { ...s, starred: next } : s)));
      if (activeSession?.id === sess.id) {
        setActiveSession({ ...activeSession, starred: next });
      }
    } catch (e: any) {
      toast(e?.message || '操作失败', 'err');
    }
  };

  const openCreateEntryModal = (prefill?: Partial<typeof entryForm>) => {
    setEditingEntry(null);
    setEntryForm({
      title: prefill?.title ?? '',
      content: prefill?.content ?? '',
      kind: prefill?.kind ?? 'decision',
      scope: prefill?.scope ?? 'project',
      status: prefill?.status ?? 'confirmed',
      source_session: prefill?.source_session ?? '',
      source_msg_idx: prefill?.source_msg_idx ?? -1,
    });
    setEntryModalOpen(true);
  };

  const openEditEntryModal = (m: MemoryEntry) => {
    setEditingEntry(m);
    setEntryForm({
      title: m.title,
      content: m.content,
      kind: m.kind,
      scope: m.scope,
      status: m.status === 'superseded' ? 'confirmed' : m.status,
      source_session: m.source_session,
      source_msg_idx: m.source_msg_idx,
    });
    setEntryModalOpen(true);
  };

  const handleSaveEntry = async () => {
    if (!entryForm.title.trim() || !entryForm.content.trim()) {
      toast('请填写标题和正文', 'err');
      return;
    }
    setEntrySaving(true);
    try {
      if (editingEntry) {
        await api.memoryUpdateEntry(editingEntry.id, {
          title: entryForm.title.trim(),
          content: entryForm.content.trim(),
          kind: entryForm.kind,
          scope: entryForm.scope,
          status: entryForm.status,
        });
        toast('记忆已更新');
      } else {
        await api.memoryCreateEntry({
          workspace_id: activeSession?.workspace_id || workspaceId || '',
          title: entryForm.title.trim(),
          content: entryForm.content.trim(),
          kind: entryForm.kind,
          scope: entryForm.scope,
          status: entryForm.status,
          source_session: entryForm.source_session,
          source_msg_idx: entryForm.source_msg_idx,
        });
        toast('已沉淀至长期记忆，MCP 可即时召回');
      }
      setEntryModalOpen(false);
      await Promise.all([loadEntries(), loadStats()]);
    } catch (e: any) {
      toast(e?.message || '保存失败', 'err');
    } finally {
      setEntrySaving(false);
    }
  };

  const handleQuickConfirm = async (m: MemoryEntry) => {
    try {
      await api.memoryUpdateEntry(m.id, { status: 'confirmed' });
      toast('已确认采纳，现已进入 AI 默认召回');
      await Promise.all([loadEntries(), loadStats()]);
    } catch (e: any) {
      toast(e?.message || '操作失败', 'err');
    }
  };

  const handleDeleteEntry = async (id: string) => {
    try {
      await api.memoryDeleteEntry(id);
      toast('已删除记忆条目');
      await Promise.all([loadEntries(), loadStats()]);
    } catch (e: any) {
      toast(e?.message || '删除失败', 'err');
    }
  };

  const openExportModal = (sess: MemorySession) => {
    setExportResult(null);
    setCopiedResumeCmd(false);
    setExportForm({
      target: sess.client === 'codex' ? 'claude_code' : 'codex',
      work_dir: sess.work_dir || '',
      max_turns: 24,
    });
    setExportModalOpen(true);
  };

  const handleRunExport = async () => {
    if (!activeSession || exporting) return;
    setExporting(true);
    try {
      const res = await api.memoryExportSession(activeSession.id, {
        target: exportForm.target,
        work_dir: exportForm.work_dir.trim() || undefined,
        max_turns: exportForm.max_turns,
        max_tokens: 6000,
      });
      setExportResult(res);
      toast(
        tx(
          `已写入 ${res.target_name} 原生历史（${res.exported_turns} 轮）`,
          `Exported ${res.exported_turns} turns to ${res.target_name}`
        )
      );
    } catch (e: any) {
      toast(e?.message || tx('导出失败', 'Export failed'), 'err');
    } finally {
      setExporting(false);
    }
  };

  const handleBuildHandoff = async (sess: MemorySession) => {
    setHandoffLoading(true);
    try {
      setHandoffDraft(await api.memoryHandoff({ session_id: sess.id, max_tokens: 1200 }));
    } catch (e: any) {
      toast(e?.message || '生成接力摘要失败', 'err');
    } finally {
      setHandoffLoading(false);
    }
  };

  const handleConvertToTask = async (sessionId: string) => {
    setConvertingTask(true);
    try {
      const res = await api.memoryHandoffToTask({
        session_id: sessionId,
        workspace_id: activeSession?.workspace_id || workspaceId || '',
      });
      setHandoffDraft(null);
      toast(`已转入任务中心：${res.task.title}`);
      onNavigate('tasks');
    } catch (e: any) {
      toast(e?.message || '转入任务失败', 'err');
    } finally {
      setConvertingTask(false);
    }
  };

  const handleImportConversation = async () => {
    if (!importForm.content.trim()) {
      toast('请粘贴或上传对话内容', 'err');
      return;
    }
    setImporting(true);
    try {
      const res = await api.memoryImport({
        client: importForm.client,
        title: importForm.title.trim(),
        content: importForm.content,
      });
      setStats(res.stats);
      setImportModalOpen(false);
      setImportForm({ client: 'chatgpt', title: '', content: '' });
      toast(`已导入对话（${res.turns} 轮），可直接搜索与召回`);
      await loadSessions();
      void openSession(res.session.id, null);
    } catch (e: any) {
      toast(e?.message || '导入失败', 'err');
    } finally {
      setImporting(false);
    }
  };

  const detectedSourceCount = useMemo(
    () => (stats?.sources ?? []).filter((s) => s.detected).length,
    [stats]
  );

  const availableClients = useMemo(() => {
    const counts = stats?.by_client ?? {};
    const keys = Object.keys(counts)
      .filter((k) => (counts[k] ?? 0) > 0)
      .sort((a, b) => (counts[b] ?? 0) - (counts[a] ?? 0));
    return keys.length > 0 ? keys : ['antigravity', 'codex', 'claude_code', 'cursor', 'pi'];
  }, [stats]);

  const inSearchMode = searchQuery.trim().length > 0;

  return (
    <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
      {/* Unified Topbar Chrome */}
      <TopbarSlot
        context={
          <UnderlineTabs
            value={subTab}
            onChange={setSubTab}
            items={[
              {
                id: 'sessions',
                label: t('memory.tab.sessions'),
                icon: <MessageSquare className="w-3.5 h-3.5" />,
                badge: stats ? stats.total_sessions : undefined,
              },
              {
                id: 'entries',
                label: t('memory.tab.entries'),
                icon: <Brain className="w-3.5 h-3.5" />,
                badge: stats ? stats.confirmed_count + stats.proposed_count : undefined,
              },
            ]}
          />
        }
        actions={
          <>
            {stats && (
              <span className="hidden xl:inline-flex items-center gap-1.5 h-[30px] px-2.5 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]/75 text-[12px] font-mono-num text-[var(--text-muted)]">
                <AnimatedNumber value={stats.total_sessions} /> {t('memory.sessionsUnit')} ·{' '}
                <AnimatedNumber value={stats.total_messages} /> {t('memory.turnsUnit')}
                {stats.proposed_count > 0 && (
                  <button
                    type="button"
                    onClick={() => {
                      setSubTab('entries');
                      setStatusFilter('proposed');
                    }}
                    className="ml-1 px-1.5 py-0.2 rounded bg-amber-500/15 text-amber-500 text-[11px] hover:bg-amber-500/25 transition-colors cursor-pointer"
                  >
                    {stats.proposed_count} {t('memory.pendingCount')}
                  </button>
                )}
              </span>
            )}
            <TopbarButton onClick={() => setSourcesModalOpen(true)} title={t('memory.sourcesTip')}>
              <Radar className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
              <span>
                {t('memory.sources')} <AnimatedNumber value={detectedSourceCount} />/{stats?.sources?.length ?? 12}
              </span>
            </TopbarButton>
            <TopbarButton onClick={() => setImportModalOpen(true)} title={t('memory.importTip')}>
              <Upload className="w-3.5 h-3.5" />
              <span>{t('memory.import')}</span>
            </TopbarButton>
            <TopbarButton onClick={handleSync} disabled={syncing} title={t('memory.syncTip')}>
              <RefreshCw className={`w-3.5 h-3.5 ${syncing ? 'animate-spin' : ''}`} />
              <span>{syncing ? t('memory.syncing') : t('memory.sync')}</span>
            </TopbarButton>
            <TopbarButton primary onClick={() => openCreateEntryModal()}>
              <Plus className="w-3.5 h-3.5" />
              <span>{t('memory.newEntry')}</span>
            </TopbarButton>
          </>
        }
      />

      {/* Main Content Area with Smooth SubTab Transition */}
      <AnimatePresence mode="wait">
        {subTab === 'sessions' ? (
          <motion.div
            key="sessions-view"
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.15, ease: EASE_OUT_EXPO }}
            className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-[336px_1fr] gap-3.5 overflow-hidden"
          >
            {/* Left Rail: Search + Sliding Client Filters + Session / Hit List */}
            <div className="min-h-0 flex flex-col rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] overflow-hidden">
              <div className="p-2.5 space-y-2 border-b border-[var(--border-subtle)] shrink-0">
                <div className="relative flex items-center">
                  <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 pointer-events-none" />
                  <input
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder={t('memory.searchPlaceholder')}
                    className="field-input !pl-8 !pr-7 !py-1.5 !text-[12.5px]"
                  />
                  {searchQuery && (
                    <button
                      type="button"
                      onClick={() => setSearchQuery('')}
                      className="absolute right-2 text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                    >
                      <X className="w-3.5 h-3.5" />
                    </button>
                  )}
                </div>

                <div className="flex items-center gap-1 overflow-x-auto no-scrollbar">
                  <div className="inline-flex items-center gap-0.5 p-0.5 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)]">
                    <button
                      type="button"
                      onClick={() => setClientFilter('all')}
                      className={`relative px-2 py-0.5 rounded-md text-[11.5px] font-medium shrink-0 transition-colors cursor-pointer ${
                        clientFilter === 'all' ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                      }`}
                    >
                      {clientFilter === 'all' && (
                        <SlidingPill
                          layoutId="memory-client-pill"
                          className="bg-[var(--bg-surface-solid)] border border-[var(--pill-active-border)] shadow-xs"
                        />
                      )}
                      <span className="relative z-10">{t('memory.all')}</span>
                    </button>
                    {availableClients.map((cl) => {
                      const meta = CLIENT_META[cl];
                      const cnt = stats?.by_client?.[cl] ?? 0;
                      const active = clientFilter === cl;
                      return (
                        <button
                          key={cl}
                          type="button"
                          onClick={() => setClientFilter(cl)}
                          className={`relative px-2 py-0.5 rounded-md text-[11.5px] font-medium shrink-0 inline-flex items-center gap-1 transition-colors cursor-pointer ${
                            active ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                          }`}
                        >
                          {active && (
                            <SlidingPill
                              layoutId="memory-client-pill"
                              className="bg-[var(--bg-surface-solid)] border border-[var(--pill-active-border)] shadow-xs"
                            />
                          )}
                          <span className="relative z-10">{meta?.short || cl}</span>
                          {cnt > 0 && (
                            <span className="relative z-10 text-[10px] font-mono-num opacity-70">{cnt}</span>
                          )}
                        </button>
                      );
                    })}
                  </div>
                  <button
                    type="button"
                    onClick={() => setStarredOnly((v) => !v)}
                    title={t('memory.starredOnly')}
                    className={`ml-auto p-1.5 rounded-lg border shrink-0 transition-colors cursor-pointer ${
                      starredOnly
                        ? 'text-amber-400 bg-amber-500/12 border-amber-500/30'
                        : 'text-[var(--text-muted)] border-transparent hover:bg-[var(--bg-hover)] hover:text-[var(--text-main)]'
                    }`}
                  >
                    <Star className={`w-3.5 h-3.5 ${starredOnly ? 'fill-amber-400' : ''}`} />
                  </button>
                </div>
              </div>

              <div className="flex-1 min-h-0 overflow-y-auto p-1.5 space-y-1">
                {inSearchMode ? (
                  searching ? (
                    <div className="p-2 space-y-2">
                      <div className="h-16 rounded-lg shimmer-skeleton" />
                      <div className="h-16 rounded-lg shimmer-skeleton" />
                    </div>
                  ) : searchHits.length === 0 ? (
                    <div className="py-12 text-center text-[12.5px] text-[var(--text-muted)]">{t('memory.noHits')}</div>
                  ) : (
                    searchHits.map((hit) => {
                      const cMeta = CLIENT_META[hit.client];
                      const active = activeSession?.id === hit.session_id && highlightIdx === hit.msg_index;
                      return (
                        <button
                          key={hit.anchor}
                          type="button"
                          onClick={() => openSession(hit.session_id, hit.msg_index)}
                          className={`relative w-full text-left p-2.5 rounded-lg border transition-colors cursor-pointer space-y-1 ${
                            active
                              ? 'bg-[var(--sidebar-active-bg)] border-[var(--pill-active-border)]'
                              : 'border-transparent hover:bg-[var(--bg-hover)]'
                          }`}
                        >
                          <div className="flex items-center justify-between gap-1.5">
                            <span
                              className={`text-[10px] font-code font-medium px-1.5 py-0.2 rounded border ${
                                cMeta?.cls || 'bg-[var(--bg-subtle)] text-[var(--text-muted)] border-[var(--border-subtle)]'
                              }`}
                            >
                              {cMeta?.short || hit.client}
                            </span>
                            <span className="text-[11px] font-code text-[var(--text-muted)] truncate">#{hit.msg_index}</span>
                            <span className="ml-auto text-[11px] text-[var(--text-muted)] shrink-0">
                              {fmtRelative(hit.ts, locale)}
                            </span>
                          </div>
                          <div className="text-[12.5px] font-medium text-[var(--text-main)] truncate">
                            {hit.session_title}
                          </div>
                          <div className="text-[11.5px] leading-relaxed text-[var(--text-sub)] line-clamp-2">
                            {renderSnippet(hit.snippet)}
                          </div>
                        </button>
                      );
                    })
                  )
                ) : sessions.length === 0 ? (
                  <div className="py-12 px-4 text-center space-y-3">
                    <Brain className="w-7 h-7 mx-auto text-[var(--text-muted)]/60" />
                    <div className="text-[13px] font-medium text-[var(--text-sub)]">{t('memory.noSessions')}</div>
                    <SecondaryButton onClick={handleSync} disabled={syncing} className="mx-auto">
                      <RefreshCw className={`w-3.5 h-3.5 ${syncing ? 'animate-spin' : ''}`} /> {t('memory.scanSources')}
                    </SecondaryButton>
                  </div>
                ) : (
                  sessions.map((s) => {
                    const cMeta = CLIENT_META[s.client];
                    const active = activeSession?.id === s.id;
                    return (
                      <button
                        key={s.id}
                        type="button"
                        onClick={() => openSession(s.id, null)}
                        className={`relative w-full text-left p-2.5 rounded-lg border transition-colors cursor-pointer space-y-1 ${
                          active
                            ? 'bg-[var(--sidebar-active-bg)] border-[var(--pill-active-border)]'
                            : 'border-transparent hover:bg-[var(--bg-hover)]'
                        }`}
                      >
                        {active && (
                          <motion.span
                            layoutId="memory-session-rail"
                            transition={SPRING_SNAPPY}
                            className="absolute left-0 top-2 bottom-2 w-[2.5px] rounded-full bg-[var(--accent-primary)]"
                          />
                        )}
                        <div className="flex items-center gap-1.5">
                          <span
                            className={`text-[10px] font-code font-medium px-1.5 py-0.2 rounded border shrink-0 ${
                              cMeta?.cls || 'bg-[var(--bg-subtle)] text-[var(--text-muted)] border-[var(--border-subtle)]'
                            }`}
                          >
                            {cMeta?.short || s.client}
                          </span>
                          {s.work_dir && (
                            <span className="text-[11px] font-code text-[var(--text-muted)] truncate">
                              {baseName(s.work_dir)}
                            </span>
                          )}
                          <span className="ml-auto flex items-center gap-1.5 shrink-0 text-[11px] font-mono-num text-[var(--text-muted)]">
                            {s.starred && <Star className="w-3 h-3 text-amber-400 fill-amber-400" />}
                            <span>
                              {s.msg_count}
                              {locale === 'en' ? 't' : '轮'}
                            </span>
                            <span>{fmtRelative(s.updated_at, locale)}</span>
                          </span>
                        </div>
                        <div className="text-[12.5px] font-medium text-[var(--text-main)] truncate">{s.title}</div>
                        {s.preview && s.preview !== s.title && (
                          <div className="text-[11.5px] text-[var(--text-muted)] truncate">{s.preview}</div>
                        )}
                      </button>
                    );
                  })
                )}
              </div>
            </div>

            {/* Right Pane: Conversation Reader & Provenance Actions */}
            <div className="min-h-0 flex flex-col rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] overflow-hidden">
              {activeSession ? (
                <>
                  <div className="px-4 py-2.5 border-b border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2 shrink-0">
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center gap-2 min-w-0">
                        <span
                          className={`text-[10.5px] font-code font-medium px-1.5 py-0.5 rounded border shrink-0 ${
                            CLIENT_META[activeSession.client]?.cls ||
                            'bg-[var(--bg-subtle)] text-[var(--text-muted)] border-[var(--border-subtle)]'
                          }`}
                        >
                          {CLIENT_META[activeSession.client]?.label || activeSession.client}
                        </span>
                        <h2 className="text-[14px] font-semibold text-[var(--text-main)] truncate">
                          {activeSession.title}
                        </h2>
                      </div>
                      <div className="flex items-center gap-2 text-[11.5px] text-[var(--text-muted)] font-code truncate">
                        <span>{activeSession.id}</span>
                        {activeSession.work_dir && (
                          <>
                            <span>·</span>
                            <span className="inline-flex items-center gap-1 truncate">
                              <FolderGit2 className="w-3 h-3 shrink-0" />
                              {activeSession.work_dir}
                            </span>
                          </>
                        )}
                      </div>
                    </div>

                    <div className="flex items-center gap-1.5 shrink-0">
                      <button
                        type="button"
                        onClick={handleToggleMsgOrder}
                        title={t('memory.orderTip')}
                        className="h-[30px] px-2 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 text-[11.5px] transition-colors cursor-pointer"
                      >
                        {msgOrder === 'desc' ? (
                          <ArrowDownWideNarrow className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
                        ) : (
                          <ArrowUpNarrowWide className="w-3.5 h-3.5" />
                        )}
                        <span className="hidden sm:inline">
                          {msgOrder === 'desc' ? t('memory.orderNewest') : t('memory.orderOldest')}
                        </span>
                      </button>
                      <button
                        type="button"
                        onClick={() => handleToggleStar(activeSession)}
                        title={activeSession.starred ? t('memory.unstar') : t('memory.star')}
                        className="h-[30px] px-2 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
                      >
                        <Star
                          className={`w-3.5 h-3.5 ${activeSession.starred ? 'text-amber-400 fill-amber-400' : ''}`}
                        />
                      </button>
                      <SecondaryButton
                        onClick={() => openExportModal(activeSession)}
                        className="!h-[30px] !px-2.5 !text-[12px]"
                      >
                        <Send className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
                        {tx('转到 Agent', 'Send to Agent')}
                      </SecondaryButton>
                      <SecondaryButton
                        onClick={() => handleBuildHandoff(activeSession)}
                        disabled={handoffLoading}
                        className="!h-[30px] !px-2.5 !text-[12px]"
                      >
                        <ArrowRightLeft className="w-3.5 h-3.5" />
                        {handoffLoading ? t('memory.handoffLoading') : t('memory.handoff')}
                      </SecondaryButton>
                      <PrimaryButton
                        onClick={() => handleConvertToTask(activeSession.id)}
                        disabled={convertingTask}
                        className="!h-[30px] !px-2.5 !text-[12px]"
                      >
                        <ListTodo className="w-3.5 h-3.5" />
                        {t('memory.toTask')}
                      </PrimaryButton>
                    </div>
                  </div>

                  <div className="flex-1 min-h-0 overflow-y-auto px-4 py-3.5 space-y-2.5">
                    {loadingMsgs ? (
                      <div className="space-y-3">
                        <div className="h-16 rounded-xl shimmer-skeleton" />
                        <div className="h-24 rounded-xl shimmer-skeleton" />
                        <div className="h-20 rounded-xl shimmer-skeleton" />
                      </div>
                    ) : messages.length === 0 ? (
                      <div className="py-12 text-center text-[12.5px] text-[var(--text-muted)]">{t('memory.noMessages')}</div>
                    ) : (
                      <AnimatePresence mode="wait">
                        <motion.div
                          key={activeSession.id}
                          initial={{ opacity: 0, y: 4 }}
                          animate={{ opacity: 1, y: 0 }}
                          transition={{ duration: 0.16, ease: EASE_OUT_EXPO }}
                          className="space-y-2.5"
                        >
                          {messages.map((m) => {
                            const isUser = m.role === 'user';
                            const isHit = highlightIdx === m.msg_index;
                            const isCopied = copiedMsgId === m.id;
                            return (
                              <div
                                key={m.id}
                                ref={(el) => {
                                  if (el) msgRefs.current.set(m.msg_index, el);
                                  else msgRefs.current.delete(m.msg_index);
                                }}
                                className={`group rounded-xl border px-3.5 py-2.5 transition-[border-color,background-color,box-shadow] duration-150 ${
                                  isHit
                                    ? 'border-[var(--accent-primary)] ring-2 ring-[var(--accent-soft)] bg-[var(--bg-elevated)]/65'
                                    : isUser
                                    ? 'border-[var(--border-subtle)] bg-[var(--bg-elevated)]/38 hover:border-[var(--border-bright)]'
                                    : 'border-[var(--border-subtle)]/75 bg-[var(--bg-canvas)]/55 hover:border-[var(--border-bright)]'
                                }`}
                              >
                                <div className="flex items-center justify-between gap-2 mb-1.5">
                                  <div className="flex items-center gap-2 text-[11.5px]">
                                    <span
                                      className={`inline-flex items-center gap-1 px-1.5 py-0.2 rounded-md font-medium ${
                                        isUser
                                          ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                                          : 'bg-[var(--bg-subtle)] text-[var(--text-sub)]'
                                      }`}
                                    >
                                      {isUser ? <User className="w-3 h-3" /> : <Bot className="w-3 h-3" />}
                                      {isUser ? 'User' : 'Assistant'}
                                    </span>
                                    <span className="font-code text-[10.5px] text-[var(--text-muted)]">#{m.msg_index}</span>
                                    {m.ts && (
                                      <span className="text-[11px] text-[var(--text-muted)]">{fmtRelative(m.ts, locale)}</span>
                                    )}
                                  </div>
                                  <div className="opacity-0 group-hover:opacity-100 focus-within:opacity-100 flex items-center gap-1.5 transition-opacity">
                                    <button
                                      type="button"
                                      onClick={async () => {
                                        await navigator.clipboard.writeText(m.content).catch(() => {});
                                        setCopiedMsgId(m.id);
                                        setTimeout(() => setCopiedMsgId((cur) => (cur === m.id ? null : cur)), 1500);
                                      }}
                                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[11px] text-[var(--text-sub)] hover:text-[var(--text-main)] transition cursor-pointer"
                                    >
                                      <MorphCopyIcon copied={isCopied} className="w-3 h-3" />
                                      <span>{isCopied ? t('shell.copied') : t('shell.copy')}</span>
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() =>
                                        openCreateEntryModal({
                                          title: m.content.split('\n')[0].slice(0, 48),
                                          content: m.content.slice(0, 800),
                                          source_session: activeSession.id,
                                          source_msg_idx: m.msg_index,
                                        })
                                      }
                                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--accent-primary)] bg-[var(--bg-surface-solid)] text-[11px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] transition cursor-pointer"
                                    >
                                      <BookmarkPlus className="w-3 h-3" /> {t('memory.saveMemory')}
                                    </button>
                                  </div>
                                </div>
                                <div className="text-[13px] leading-relaxed text-[var(--text-main)] whitespace-pre-wrap break-words select-text">
                                  {m.content}
                                </div>
                              </div>
                            );
                          })}
                        </motion.div>
                      </AnimatePresence>
                    )}
                  </div>
                </>
              ) : (
                <div className="flex-1 flex flex-col items-center justify-center p-6 text-center space-y-2 text-[var(--text-muted)]">
                  <MessageSquare className="w-7 h-7 opacity-35" />
                  <div className="text-[13px] font-medium text-[var(--text-sub)]">选择左侧会话</div>
                </div>
              )}
            </div>
          </motion.div>
        ) : (
          /* Curated Traceable Long-Term Memory Vault */
          <motion.div
            key="entries-view"
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.15, ease: EASE_OUT_EXPO }}
            className="flex-1 min-h-0 flex flex-col gap-3 overflow-hidden"
          >
            <div className="flex flex-wrap items-center justify-between gap-2 shrink-0">
              <div className="flex flex-wrap items-center gap-2">
                <div className="inline-flex items-center p-0.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]">
                  {(
                    [
                      { id: 'all', label: '全部状态' },
                      {
                        id: 'proposed',
                        label: `待确认${stats?.proposed_count ? ` (${stats.proposed_count})` : ''}`,
                      },
                      { id: 'confirmed', label: '已确认' },
                      { id: 'to_verify', label: '待验证' },
                      { id: 'superseded', label: '已替代' },
                    ] as const
                  ).map((st) => {
                    const active = statusFilter === st.id;
                    return (
                      <button
                        key={st.id}
                        type="button"
                        onClick={() => setStatusFilter(st.id)}
                        className={`relative px-2.5 py-1 rounded-lg text-[12px] font-medium transition-colors cursor-pointer ${
                          active ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                        }`}
                      >
                        {active && (
                          <SlidingPill
                            layoutId="memory-entry-status-pill"
                            className="bg-[var(--pill-bg)] border border-[var(--pill-active-border)] !rounded-lg"
                          />
                        )}
                        <span className="relative z-10">{st.label}</span>
                      </button>
                    );
                  })}
                </div>
                <div className="w-[136px]">
                  <AetherSelect
                    value={kindFilter}
                    onChange={setKindFilter}
                    options={[
                      { value: 'all', label: '全部类型' },
                      { value: 'decision', label: '决策' },
                      { value: 'fact', label: '事实' },
                      { value: 'rule', label: '规范' },
                      { value: 'open_question', label: '待解' },
                    ]}
                  />
                </div>
              </div>
              <div className="relative w-full sm:w-[240px]">
                <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  value={entryQuery}
                  onChange={(e) => setEntryQuery(e.target.value)}
                  placeholder="搜索记忆..."
                  className="field-input !pl-8 !py-1.5 !text-[12.5px]"
                />
              </div>
            </div>

            <div className="flex-1 min-h-0 overflow-y-auto pr-0.5">
              {entries.length === 0 ? (
                <div className="h-full min-h-[260px] rounded-xl border border-dashed border-[var(--border-subtle)] flex flex-col items-center justify-center p-6 text-center space-y-2.5">
                  <Sparkles className="w-7 h-7 text-[var(--accent-primary)]/70" />
                  <div className="text-[13.5px] font-medium text-[var(--text-main)]">暂无长期记忆</div>
                  <PrimaryButton onClick={() => openCreateEntryModal()}>
                    <Plus className="w-3.5 h-3.5" /> 新建记忆
                  </PrimaryButton>
                </div>
              ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
                  {entries.map((m) => {
                    const kMeta = KIND_META[m.kind];
                    const sMeta = STATUS_META[m.status];
                    return (
                      <SpotlightSurface
                        key={m.id}
                        className={`rounded-xl border border-[var(--border-subtle)] border-l-2 ${sMeta.rail} bg-[var(--bg-surface-solid)] p-3.5 flex flex-col justify-between gap-3 transition-[border-color,transform] duration-150 hover:-translate-y-[1px] hover:border-[var(--border-bright)]`}
                      >
                        <div className="space-y-2">
                          <div className="flex items-center justify-between gap-2">
                            <div className="flex items-center gap-1.5 flex-wrap">
                              <span className={`text-[10.5px] font-medium px-1.5 py-0.5 rounded border ${kMeta.cls}`}>
                                {kMeta.label}
                              </span>
                              <span className={`text-[10.5px] font-medium px-1.5 py-0.5 rounded border ${sMeta.cls}`}>
                                {sMeta.label}
                              </span>
                              <span className="text-[10.5px] px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] text-[var(--text-muted)]">
                                {m.scope === 'global' ? '全局' : '项目'}
                              </span>
                            </div>
                            <span className="text-[11px] text-[var(--text-muted)] shrink-0">
                              {fmtRelative(m.updated_at)}
                            </span>
                          </div>

                          <div
                            onClick={() => openEditEntryModal(m)}
                            className="text-[13.5px] font-semibold text-[var(--text-main)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer line-clamp-1"
                          >
                            {m.title}
                          </div>
                          <p className="text-[12.5px] leading-relaxed text-[var(--text-sub)] whitespace-pre-wrap line-clamp-4">
                            {m.content}
                          </p>
                        </div>

                        <div className="pt-2 border-t border-[var(--border-subtle)]/70 flex items-center justify-between gap-2">
                          {m.source_session ? (
                            <button
                              type="button"
                              onClick={() => {
                                setSubTab('sessions');
                                void openSession(m.source_session, m.source_msg_idx >= 0 ? m.source_msg_idx : null);
                              }}
                              className="text-[11px] font-code text-[var(--accent-primary)] hover:underline truncate cursor-pointer"
                              title="跳转回原始对话出处"
                            >
                              [{m.source_session}
                              {m.source_msg_idx >= 0 ? `#${m.source_msg_idx}` : ''}]
                            </button>
                          ) : (
                            <span className="text-[11px] text-[var(--text-muted)]">手动录入</span>
                          )}

                          <div className="flex items-center gap-1 shrink-0">
                            {m.status === 'proposed' && (
                              <button
                                type="button"
                                onClick={() => handleQuickConfirm(m)}
                                className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-emerald-500/15 hover:bg-emerald-500/25 text-emerald-500 text-[11.5px] font-medium transition-colors cursor-pointer"
                              >
                                <CheckCircle2 className="w-3 h-3" /> 采纳
                              </button>
                            )}
                            <button
                              type="button"
                              onClick={() => openEditEntryModal(m)}
                              className="p-1 rounded-md text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
                              title="编辑"
                            >
                              <Pencil className="w-3.5 h-3.5" />
                            </button>
                            <ConfirmAction iconOnly onConfirm={() => handleDeleteEntry(m.id)} />
                          </div>
                        </div>
                      </SpotlightSurface>
                    );
                  })}
                </div>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      {/* Create / Edit Memory Modal — Zero Native Selects */}
      <CenterModal
        open={entryModalOpen}
        title={editingEntry ? '编辑长期记忆' : '沉淀长期记忆'}
        size="lg"
        onClose={() => setEntryModalOpen(false)}
        footer={
          <div className="flex items-center justify-between gap-3">
            <span className="text-[11.5px] font-code text-[var(--text-muted)] truncate">
              {entryForm.source_session
                ? `溯源：${entryForm.source_session}${entryForm.source_msg_idx >= 0 ? `#${entryForm.source_msg_idx}` : ''}`
                : ''}
            </span>
            <div className="flex items-center gap-2 shrink-0">
              <SecondaryButton onClick={() => setEntryModalOpen(false)}>取消</SecondaryButton>
              <PrimaryButton onClick={handleSaveEntry} disabled={entrySaving}>
                {entrySaving ? '保存中...' : '保存'}
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          <FormField label="标题" required>
            <input
              value={entryForm.title}
              onChange={(e) => setEntryForm((f) => ({ ...f, title: e.target.value }))}
              className="field-input"
            />
          </FormField>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <FormField label="类型">
              <SegmentedTabs
                value={entryForm.kind}
                onChange={(v) => setEntryForm((f) => ({ ...f, kind: v }))}
                items={[
                  { id: 'decision', label: '决策' },
                  { id: 'fact', label: '事实' },
                  { id: 'rule', label: '规范' },
                  { id: 'open_question', label: '待解' },
                ]}
              />
            </FormField>
            <FormField label="作用域">
              <SegmentedTabs
                value={entryForm.scope}
                onChange={(v) => setEntryForm((f) => ({ ...f, scope: v }))}
                items={[
                  { id: 'project', label: '当前项目' },
                  { id: 'global', label: '全局通用' },
                ]}
              />
            </FormField>
          </div>

          <FormField label="状态">
            <SegmentedTabs
              value={entryForm.status}
              onChange={(v) => setEntryForm((f) => ({ ...f, status: v }))}
              items={[
                { id: 'confirmed', label: '已确认' },
                { id: 'to_verify', label: '待验证' },
                { id: 'proposed', label: '待确认' },
              ]}
            />
          </FormField>

          <FormField label="记忆正文" required>
            <textarea
              rows={5}
              value={entryForm.content}
              onChange={(e) => setEntryForm((f) => ({ ...f, content: e.target.value }))}
              className="field-input resize-y font-sans leading-relaxed"
            />
          </FormField>
        </div>
      </CenterModal>

      {/* Local Agent Sources Status Modal — Spotlight Cards + Click-to-Filter */}
      <CenterModal
        open={sourcesModalOpen}
        title="本地采集来源"
        size="lg"
        onClose={() => setSourcesModalOpen(false)}
        footer={
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11.5px] font-code text-[var(--text-muted)] truncate">
              归档目录：~/.devgent-box/memory-imports/
            </span>
            <div className="flex items-center gap-2 shrink-0">
              <SecondaryButton onClick={() => setSourcesModalOpen(false)}>关闭</SecondaryButton>
              <PrimaryButton onClick={handleSync} disabled={syncing}>
                <RefreshCw className={`w-3.5 h-3.5 ${syncing ? 'animate-spin' : ''}`} />
                {syncing ? '同步中...' : '增量同步'}
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div className="space-y-3">
          <div className="grid grid-cols-3 gap-2.5">
            <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3.5 py-2">
              <div className="text-[11px] text-[var(--text-muted)]">已探测来源</div>
              <div className="text-[17px] font-semibold font-mono-num text-[var(--text-main)]">
                <AnimatedNumber value={detectedSourceCount} />
                <span className="text-[12px] text-[var(--text-muted)] font-normal">/{stats?.sources?.length ?? 12}</span>
              </div>
            </div>
            <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3.5 py-2">
              <div className="text-[11px] text-[var(--text-muted)]">已索引会话</div>
              <div className="text-[17px] font-semibold font-mono-num text-[var(--accent-primary)]">
                <AnimatedNumber value={stats?.total_sessions ?? 0} />
              </div>
            </div>
            <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/35 px-3.5 py-2">
              <div className="text-[11px] text-[var(--text-muted)]">累计对话轮次</div>
              <div className="text-[17px] font-semibold font-mono-num text-[var(--text-main)]">
                <AnimatedNumber value={stats?.total_messages ?? 0} />
              </div>
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-[50vh] overflow-y-auto pr-0.5">
            {(stats?.sources ?? []).map((src) => {
              const cMeta = CLIENT_META[src.id];
              const clickable = src.session_count > 0;
              return (
                <SpotlightSurface
                  key={src.id}
                  className={`rounded-xl border transition-[border-color,transform] duration-150 ${
                    src.detected
                      ? 'border-[var(--border-bright)] bg-[var(--bg-elevated)]/40 hover:-translate-y-[1px]'
                      : 'border-[var(--border-subtle)] bg-[var(--bg-canvas)]/40 opacity-60'
                  }`}
                >
                  <button
                    type="button"
                    disabled={!clickable}
                    onClick={() => {
                      if (!clickable) return;
                      setClientFilter(src.id);
                      setSubTab('sessions');
                      setSourcesModalOpen(false);
                    }}
                    className={`w-full px-3 py-2.5 flex items-center justify-between gap-3 text-left ${
                      clickable ? 'cursor-pointer' : 'cursor-default'
                    }`}
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center gap-2">
                        <span
                          className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                            src.detected ? 'bg-emerald-500' : 'bg-[var(--text-muted)]/40'
                          }`}
                        />
                        <span
                          className={`text-[10px] font-code font-medium px-1.5 py-0.2 rounded border ${
                            cMeta?.cls || 'bg-[var(--bg-subtle)] text-[var(--text-muted)] border-[var(--border-subtle)]'
                          }`}
                        >
                          {cMeta?.short || src.id}
                        </span>
                        <span className="text-[13px] font-medium text-[var(--text-main)] truncate">{src.name}</span>
                        <span className="text-[10px] font-code uppercase px-1.5 py-0.2 rounded bg-[var(--bg-subtle)] text-[var(--text-muted)]">
                          {src.driver}
                        </span>
                      </div>
                      <div className="text-[11px] font-code text-[var(--text-muted)] truncate pl-3.5" title={src.roots?.[0] || ''}>
                        {src.roots?.[0] || '自动探测'}
                      </div>
                    </div>
                    <div className="text-right shrink-0">
                      {src.detected ? (
                        <div className="text-[12px] font-mono-num font-medium text-emerald-500">
                          {src.session_count} 会话
                        </div>
                      ) : (
                        <div className="text-[11px] text-[var(--text-muted)]">未检测到</div>
                      )}
                      {src.files_found > 0 && (
                        <div className="text-[10.5px] font-mono-num text-[var(--text-muted)]">{src.files_found} 文件</div>
                      )}
                    </div>
                  </button>
                </SpotlightSurface>
              );
            })}
          </div>
        </div>
      </CenterModal>

      {/* Import Web AI / Markdown Conversation Modal — AetherSelect + Clean Fields */}
      <CenterModal
        open={importModalOpen}
        title="导入历史对话"
        size="lg"
        onClose={() => setImportModalOpen(false)}
        footer={
          <div className="flex items-center justify-end gap-2">
            <SecondaryButton onClick={() => setImportModalOpen(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleImportConversation} disabled={importing}>
              {importing ? '导入中...' : '导入并索引'}
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-4">
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <FormField label="来源平台">
              <AetherSelect
                value={importForm.client}
                onChange={(v) => setImportForm((f) => ({ ...f, client: v }))}
                options={[
                  { value: 'chatgpt', label: 'ChatGPT' },
                  { value: 'claude', label: 'Claude Web' },
                  { value: 'deepseek', label: 'DeepSeek Web' },
                  { value: 'markdown_import', label: '其他 / Markdown' },
                ]}
              />
            </FormField>
            <div className="sm:col-span-2">
              <FormField label="会话标题">
                <input
                  value={importForm.title}
                  onChange={(e) => setImportForm((f) => ({ ...f, title: e.target.value }))}
                  className="field-input"
                />
              </FormField>
            </div>
          </div>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <label className="text-[12.5px] font-medium text-[var(--text-sub)]">
                对话正文 <span className="text-rose-400">*</span>
              </label>
              <label className="inline-flex items-center gap-1 text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer">
                <Upload className="w-3 h-3" />
                <span>读取本地 .md / .txt 文件</span>
                <input
                  type="file"
                  accept=".md,.markdown,.txt"
                  className="hidden"
                  onChange={async (e) => {
                    const file = e.target.files?.[0];
                    if (!file) return;
                    const txt = await file.text();
                    setImportForm((f) => ({
                      ...f,
                      title: f.title || file.name.replace(/\.(md|markdown|txt)$/i, ''),
                      content: txt,
                    }));
                  }}
                />
              </label>
            </div>
            <textarea
              rows={9}
              value={importForm.content}
              onChange={(e) => setImportForm((f) => ({ ...f, content: e.target.value }))}
              placeholder={'## User\n...\n\n## Assistant\n...'}
              className="field-input resize-y font-code text-[12.5px] leading-relaxed"
            />
          </div>
        </div>
      </CenterModal>

      {/* Native Cross-Agent Export Modal (Codex / Claude Code JSONL) */}
      <CenterModal
        open={exportModalOpen && Boolean(activeSession)}
        title={tx('转到目标 Agent 原生会话历史', 'Export to Native Agent History')}
        subtitle={activeSession ? `${activeSession.title} (${activeSession.msg_count}${locale === 'en' ? 't' : '轮'})` : undefined}
        size="lg"
        onClose={() => setExportModalOpen(false)}
        footer={
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11.5px] text-[var(--text-muted)] truncate">
              {tx('按 Token 预算裁剪为标准干净消息，原子写入目标目录', 'Trimmed to clean standard turns and atomically written')}
            </span>
            <div className="flex items-center gap-2 shrink-0">
              <SecondaryButton onClick={() => setExportModalOpen(false)}>{t('shell.close')}</SecondaryButton>
              <PrimaryButton onClick={handleRunExport} disabled={exporting}>
                <Send className="w-3.5 h-3.5" />
                {exporting
                  ? tx('写入中...', 'Exporting...')
                  : exportResult
                  ? tx('重新生成', 'Re-export')
                  : tx('一键写入会话', 'Export Session')}
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <FormField label={tx('目标 Agent 客户端', 'Target Agent Client')}>
              <SegmentedTabs<'codex' | 'claude_code'>
                value={exportForm.target}
                onChange={(v) => {
                  setExportForm((f) => ({ ...f, target: v }));
                  setExportResult(null);
                }}
                items={[
                  { id: 'codex', label: 'Codex' },
                  { id: 'claude_code', label: 'Claude Code' },
                ]}
              />
            </FormField>
            <FormField label={tx('携带最近轮次', 'Recent Turns')}>
              <SegmentedTabs<'16' | '24' | '48'>
                value={String(exportForm.max_turns) as '16' | '24' | '48'}
                onChange={(v) => setExportForm((f) => ({ ...f, max_turns: Number(v) }))}
                items={[
                  { id: '16', label: tx('16 轮 (精简)', '16 (Lean)') },
                  { id: '24', label: tx('24 轮 (推荐)', '24 (Balanced)') },
                  { id: '48', label: tx('48 轮 (深度)', '48 (Deep)') },
                ]}
              />
            </FormField>
          </div>

          <FormField label={tx('绑定项目目录 (WorkDir)', 'Target Project Directory (WorkDir)')}>
            <input
              value={exportForm.work_dir}
              onChange={(e) => setExportForm((f) => ({ ...f, work_dir: e.target.value }))}
              placeholder="/path/to/project"
              className="field-input font-code text-[12.5px]"
            />
          </FormField>

          {exportResult && (
            <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/[0.06] p-3.5 space-y-2.5">
              <div className="flex items-center justify-between gap-2 text-[12.5px]">
                <span className="font-medium text-emerald-500">
                  {tx(
                    `已写入 ${exportResult.target_name}（${exportResult.exported_turns}/${exportResult.total_turns} 轮 · ≈ ${exportResult.est_tokens} tok）`,
                    `Written to ${exportResult.target_name} (${exportResult.exported_turns}/${exportResult.total_turns} turns · ~${exportResult.est_tokens} tok)`
                  )}
                </span>
                <button
                  type="button"
                  onClick={async () => {
                    await navigator.clipboard.writeText(exportResult.resume_command).catch(() => {});
                    setCopiedResumeCmd(true);
                    toast(tx('恢复命令已复制', 'Resume command copied'));
                    setTimeout(() => setCopiedResumeCmd(false), 1800);
                  }}
                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-emerald-500/35 bg-[var(--bg-surface-solid)] text-[11.5px] text-emerald-500 hover:bg-emerald-500/10 cursor-pointer"
                >
                  <MorphCopyIcon copied={copiedResumeCmd} className="w-3 h-3" />
                  <span>{copiedResumeCmd ? t('shell.copied') : tx('复制启动命令', 'Copy Resume Cmd')}</span>
                </button>
              </div>
              <pre className="p-2.5 rounded-lg bg-[var(--bg-canvas)] border border-[var(--border-subtle)] text-[12px] font-code text-[var(--text-main)] overflow-x-auto select-text">
                {exportResult.resume_command}
              </pre>
              <div className="text-[11px] font-code text-[var(--text-muted)] break-all">
                {tx('生成文件：', 'File: ')}
                {exportResult.file_path}
              </div>
            </div>
          )}
        </div>
      </CenterModal>

      {/* Cross-Agent Handoff Draft Modal */}
      <CenterModal
        open={Boolean(handoffDraft)}
        title="跨 Agent 接力摘要"
        subtitle={
          handoffDraft
            ? `${handoffDraft.session_title} · ${handoffDraft.range} · ≈ ${handoffDraft.est_tokens} tok`
            : undefined
        }
        size="lg"
        onClose={() => setHandoffDraft(null)}
        footer={
          handoffDraft && (
            <div className="flex items-center justify-between gap-2">
              <SecondaryButton
                onClick={async () => {
                  await navigator.clipboard.writeText(handoffDraft.markdown).catch(() => {});
                  setCopiedHandoff(true);
                  toast('接力摘要已复制');
                  setTimeout(() => setCopiedHandoff(false), 1800);
                }}
              >
                <MorphCopyIcon copied={copiedHandoff} className="w-3.5 h-3.5" />
                {copiedHandoff ? '已复制' : '复制 Markdown'}
              </SecondaryButton>
              <div className="flex items-center gap-2">
                <SecondaryButton onClick={() => setHandoffDraft(null)}>关闭</SecondaryButton>
                <PrimaryButton onClick={() => handleConvertToTask(handoffDraft.session_id)} disabled={convertingTask}>
                  <Check className="w-3.5 h-3.5" />
                  {convertingTask ? '创建中...' : '保存为任务'}
                </PrimaryButton>
              </div>
            </div>
          )
        }
      >
        {handoffDraft && (
          <pre className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-canvas)] text-[12.5px] font-code leading-relaxed text-[var(--text-main)] whitespace-pre-wrap max-h-[55vh] overflow-y-auto select-text">
            {handoffDraft.markdown}
          </pre>
        )}
      </CenterModal>
    </div>
  );
}
