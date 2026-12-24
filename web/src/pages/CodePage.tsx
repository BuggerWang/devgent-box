import { useEffect, useMemo, useRef, useState } from 'react';
import { motion, useReducedMotion } from 'motion/react';
import {
  ArrowLeftRight,
  ArrowRight,
  FileCode2,
  GitBranch,
  GitCommitHorizontal,
  GitCompare,
  History,
  Network,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  X,
} from 'lucide-react';
import {
  api,
  type BranchCompareResult,
  type BranchListResult,
  type CodeFileDetail,
  type CodeGraphOverview,
  type CodeRule,
  type CodeSearchResult,
  type SCMCommit,
  type SCMDashboard,
  type StructuredDiff,
  type Workspace,
} from '../lib/api';
import { AetherSelect, ConfirmAction, EASE_OUT_EXPO, GlassCard, SegmentedTabs, useToast } from '../components/Primitives';
import { AnimatedNumber, SlidingPill, SpotlightSurface } from '../components/MotionCraft';
import { GitBranchSwitcher } from '../components/GitBranchSwitcher';
import { CodeDiffViewer } from '../components/CodeDiffViewer';
import { CodeGraphTab } from '../components/CodeGraphTab';

export type CodeTab = 'graph' | 'history' | 'insights' | 'rules';
export type HistoryMode = 'working' | 'commits' | 'compare';

export function CodePage({
  workspace,
  branchData,
  branchVersion = 0,
  onBranchSwitched,
  initialTab,
  initialHistoryMode,
  initialFile,
  hideBranchSwitcher = false,
}: {
  workspace: Workspace;
  branchData?: BranchListResult | null;
  branchVersion?: number;
  onBranchSwitched?: (res: BranchListResult) => void;
  onWorkspaceUpdated?: () => void;
  initialTab?: CodeTab;
  initialHistoryMode?: HistoryMode;
  initialFile?: { path: string; nonce: number } | null;
  hideBranchSwitcher?: boolean;
}) {
  const toast = useToast();
  const reduced = useReducedMotion();
  const [tab, setTab] = useState<CodeTab>(initialTab === 'rules' ? 'graph' : (initialTab ?? 'graph'));
  const [historyMode, setHistoryMode] = useState<HistoryMode>(initialHistoryMode ?? 'commits');

  // Shared Git & Rules state
  const [dash, setDash] = useState<SCMDashboard | null>(null);
  const [localBranches, setLocalBranches] = useState<BranchListResult | null>(branchData ?? null);
  const [loadingDash, setLoadingDash] = useState(false);

  // CodeGraph & Local fast-context search state
  const [cgOverview, setCgOverview] = useState<CodeGraphOverview | null>(null);
  const [cgLoading, setCgLoading] = useState(false);
  const [cgIndexing, setCgIndexing] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [searchLang, setSearchLang] = useState('');
  const [searchError, setSearchError] = useState('');
  const graphEpoch = useRef(0);
  const fileRequest = useRef(0);
  const [searchResult, setSearchResult] = useState<CodeSearchResult | null>(null);
  const [searching, setSearching] = useState(false);
  const [selectedFilePath, setSelectedFilePath] = useState('');
  const [fileDetail, setFileDetail] = useState<CodeFileDetail | null>(null);
  const [loadingFileDetail, setLoadingFileDetail] = useState(false);
  const [activeModule, setActiveModule] = useState('');
  const searchTimerRef = useRef<number | null>(null);

  // Structured Diff / Working / Compare / Single-File History state
  const [commitFilter, setCommitFilter] = useState('');
  const [authorFilter, setAuthorFilter] = useState('');
  const [selectedHash, setSelectedHash] = useState('');
  const [commitDiff, setCommitDiff] = useState<StructuredDiff | null>(null);
  const [loadingCommitDiff, setLoadingCommitDiff] = useState(false);

  const [workingDiff, setWorkingDiff] = useState<StructuredDiff | null>(null);
  const [loadingWorkingDiff, setLoadingWorkingDiff] = useState(false);

  const [compareBase, setCompareBase] = useState('');
  const [compareHead, setCompareHead] = useState('');
  const [compareRes, setCompareRes] = useState<BranchCompareResult | null>(null);
  const [loadingCompare, setLoadingCompare] = useState(false);

  const [fileHistoryPath, setFileHistoryPath] = useState('');
  const [fileHistoryCommits, setFileHistoryCommits] = useState<SCMCommit[]>([]);
  const [loadingFileHistory, setLoadingFileHistory] = useState(false);

  useEffect(() => {
    if (initialTab) setTab(initialTab);
  }, [initialTab]);

  useEffect(() => {
    if (initialHistoryMode) setHistoryMode(initialHistoryMode);
  }, [initialHistoryMode]);

  useEffect(() => {
    if (initialFile?.path) {
      setTab('graph');
    }
  }, [initialFile?.nonce]);

  useEffect(() => {
    if (branchData !== undefined) setLocalBranches(branchData);
  }, [branchData]);

  const loadCodeGraphOverview = async () => {
    const epoch = ++graphEpoch.current;
    setCgLoading(true);
    try {
      const ov = await api.codeGraphOverview(workspace.id, true);
      if (epoch !== graphEpoch.current) return;
      setCgOverview(ov);
      if (ov.top_hubs.length > 0 && !selectedFilePath) {
        inspectFileInGraph(ov.top_hubs[0].path);
      }
    } catch (e: any) {
      if (epoch === graphEpoch.current) toast(e.message || "索引读取失败", "err");
    } finally {
      if (epoch === graphEpoch.current) setCgLoading(false);
    }
  };

  const reindexCodeGraph = async (force = false) => {
    const epoch = ++graphEpoch.current;
    setCgIndexing(true);
    try {
      const ov = await api.codeGraphIndex(workspace.id, force);
      if (epoch !== graphEpoch.current) return;
      setCgOverview(ov);
      toast(
        `索引完成：${ov.indexed_files} 文件 · ${ov.total_symbols} 符号` +
          (ov.duration_ms ? ` (${ov.duration_ms}ms)` : '')
      );
      if (selectedFilePath) {
        inspectFileInGraph(selectedFilePath);
      } else if (ov.top_hubs.length > 0) {
        inspectFileInGraph(ov.top_hubs[0].path);
      }
    } catch (e: any) {
      toast(e.message || '索引构建失败', 'err');
    } finally {
      if (epoch === graphEpoch.current) {
        setCgLoading(false);
        setCgIndexing(false);
      }
    }
  };

  const inspectFileInGraph = async (filePath: string) => {
    const seq = ++fileRequest.current;
    setFileDetail(null);
    setSelectedFilePath(filePath);
    setLoadingFileDetail(true);
    try {
      const det = await api.codeGraphFile(workspace.id, filePath);
      if (seq === fileRequest.current) setFileDetail(det);
    } catch {
      if (seq === fileRequest.current) setFileDetail(null);
    } finally {
      if (seq === fileRequest.current) setLoadingFileDetail(false);
    }
  };

  const loadStructuredCommitDiff = async (hash: string) => {
    if (!hash) return;
    setSelectedHash(hash);
    setLoadingCommitDiff(true);
    try {
      const sd = await api.scmStructuredDiff(workspace.id, hash);
      setCommitDiff(sd);
    } catch (e: any) {
      setCommitDiff(null);
      toast(e.message || '加载 Diff 失败', 'err');
    } finally {
      setLoadingCommitDiff(false);
    }
  };

  const loadWorkingDiff = async () => {
    setLoadingWorkingDiff(true);
    try {
      const sd = await api.scmWorkingDiff(workspace.id);
      setWorkingDiff(sd);
    } catch {
      setWorkingDiff(null);
    } finally {
      setLoadingWorkingDiff(false);
    }
  };

  const loadCompare = async (base: string, head: string) => {
    if (!base || !head || base === head) {
      setCompareRes(null);
      return;
    }
    setLoadingCompare(true);
    try {
      const res = await api.scmCompareBranches(workspace.id, base, head);
      setCompareRes(res);
    } catch (e: any) {
      setCompareRes(null);
      toast(e.message || '分支对比失败', 'err');
    } finally {
      setLoadingCompare(false);
    }
  };

  const openSingleFileHistory = async (path: string) => {
    setFileHistoryPath(path);
    setTab('history');
    setHistoryMode('commits');
    setLoadingFileHistory(true);
    try {
      const commits = await api.scmFileHistory(workspace.id, path, 40);
      setFileHistoryCommits(commits);
      if (commits.length > 0) {
        loadStructuredCommitDiff(commits[0].short_hash);
      }
    } catch (e: any) {
      setFileHistoryCommits([]);
      toast(e.message || '加载文件历史失败', 'err');
    } finally {
      setLoadingFileHistory(false);
    }
  };

  const jumpToGraphFile = (path: string) => {
    setTab('graph');
    inspectFileInGraph(path);
  };

  const loadAll = async () => {
    setLoadingDash(true);
    try {
      const [d, br] = await Promise.all([
        api.scmDashboard(workspace.id),
        api.scmBranches(workspace.id).catch(() => null),
      ]);
      setDash(d);
      if (br) {
        setLocalBranches(br);
        const branchNames = br.branches.map((b) => b.name);
        const defHead = br.current || branchNames[0] || '';
        const defBase =
          branchNames.find((n) => n !== defHead && (n === 'main' || n === 'master' || n === 'develop')) ??
          branchNames.find((n) => n !== defHead) ??
          '';
        setCompareHead((prev) => prev || defHead);
        setCompareBase((prev) => prev || defBase);
      }
      if (d.commits.length > 0) {
        loadStructuredCommitDiff(d.commits[0].short_hash);
      } else {
        setSelectedHash('');
        setCommitDiff(null);
      }
      if (d.dirty_files > 0) {
        loadWorkingDiff();
      } else {
        setWorkingDiff(null);
      }
    } finally {
      setLoadingDash(false);
    }
  };

  useEffect(() => {
    fileRequest.current++;
    setCgOverview(null);
    setCgIndexing(false);
    setLoadingFileDetail(false);
    setSelectedFilePath('');
    setFileDetail(null);
    setSearchQuery('');
    setSearchLang('');
    setSearchResult(null);
    setActiveModule('');
    setFileHistoryPath('');
    setFileHistoryCommits([]);
    setCompareBase('');
    setCompareHead('');
    setCompareRes(null);
    loadAll();
    loadCodeGraphOverview();
  }, [workspace.id, branchVersion]);

  // Trigger working diff when switching to working mode
  useEffect(() => {
    if (tab === 'history' && historyMode === 'working') {
      loadWorkingDiff();
    }
    if (tab === 'history' && historyMode === 'compare' && compareBase && compareHead && compareBase !== compareHead) {
      loadCompare(compareBase, compareHead);
    }
  }, [tab, historyMode]);

  // Debounced CodeGraph local fast-context search
  useEffect(() => {
    if (searchTimerRef.current) window.clearTimeout(searchTimerRef.current);
    let current = true;
    setSearchError('');
    setSearchResult(null);
    const q = searchQuery.trim();
    if (!q) {
      setSearchResult(null);
      setSearching(false);
      return;
    }
    setSearching(true);
    searchTimerRef.current = window.setTimeout(async () => {
      try {
        const res = await api.codeGraphSearch(workspace.id, q, searchLang, activeModule, 30);
        if (current) setSearchResult(res);
      } catch (e: any) {
        if (current) setSearchError(e.message || '检索失败，请重试');
      } finally {
        if (current) setSearching(false);
      }
    }, 200);
    return () => {
      current = false;
      if (searchTimerRef.current) window.clearTimeout(searchTimerRef.current);
    };
  }, [workspace.id, searchQuery, searchLang, activeModule, cgOverview?.checked_at]);


  const languageEntries = useMemo(() => {
    if (!cgOverview?.languages) return [];
    return Object.entries(cgOverview.languages).sort((a, b) => b[1] - a[1]);
  }, [cgOverview]);

  const branchOptions = useMemo(() => {
    const list = localBranches?.branches ?? [];
    return list.map((b) => ({
      value: b.name,
      label: b.name,
      badge: b.current ? '当前' : b.is_remote ? '远程' : undefined,
    }));
  }, [localBranches]);

  const displayedCommits = useMemo(() => {
    const src = fileHistoryPath ? fileHistoryCommits : dash?.commits ?? [];
    return src
      .filter((c) => {
        if (authorFilter && c.author !== authorFilter) return false;
        const q = commitFilter.trim().toLowerCase();
        if (!q) return true;
        return (
          c.message.toLowerCase().includes(q) ||
          c.short_hash.toLowerCase().includes(q) ||
          c.author.toLowerCase().includes(q)
        );
      })
      .slice(0, 50);
  }, [fileHistoryPath, fileHistoryCommits, dash, authorFilter, commitFilter]);

  const maxWeek = Math.max(1, ...(dash?.weekly ?? []).map((w) => w.count));
  const maxContrib = Math.max(1, ...(dash?.contributors ?? []).map((c) => c.count));

  // Deduplicated high-frequency files from dash.risks (natural wording, zero "回滚/震荡")
  const hotFiles = useMemo(() => {
    const map = new Map<string, { path: string; count: number; last_message: string }>();
    for (const r of dash?.risks ?? []) {
      const prev = map.get(r.path);
      if (!prev || r.count > prev.count) {
        map.set(r.path, { path: r.path, count: r.count, last_message: r.last_message });
      }
    }
    return Array.from(map.values()).sort((a, b) => b.count - a.count);
  }, [dash]);

  const studioModeSwitch = (
    <div className="inline-flex items-center h-[30px] p-0.5 rounded-lg bg-[var(--bg-subtle)]/90 border border-[var(--border-subtle)] text-[13px] shrink-0">
      {([
        { id: 'graph' as CodeTab, label: '图谱', icon: <Network className="w-3.5 h-3.5" /> },
        {
          id: 'history' as CodeTab,
          label: '变更',
          icon: <GitCompare className="w-3.5 h-3.5" />,
          badge: (dash?.dirty_files ?? 0) > 0 ? dash!.dirty_files : undefined,
        },
        { id: 'insights' as CodeTab, label: '历史', icon: <History className="w-3.5 h-3.5" /> },
      ]).map((m) => {
        const act = tab === m.id;
        return (
          <button
            key={m.id}
            type="button"
            onClick={() => setTab(m.id)}
            className={`relative px-2.5 h-full rounded-[6px] inline-flex items-center gap-1.5 transition-colors cursor-pointer ${
              act
                ? 'text-[var(--text-main)] font-semibold'
                : 'text-[var(--text-sub)] hover:text-[var(--text-main)]'
            }`}
          >
            {act && (
              <SlidingPill
                layoutId="code-studio-mode-pill"
                className="bg-[var(--bg-surface-solid)] shadow-[0_1px_2px_rgba(0,0,0,0.06)] !rounded-[6px]"
              />
            )}
            <span className={`relative z-10 ${act ? 'text-[var(--accent-primary)]' : 'text-[var(--text-muted)]'}`}>{m.icon}</span>
            <span className="relative z-10">{m.label}</span>
            {m.badge !== undefined && (
              <span className="relative z-10 px-1 py-0.2 rounded text-[10px] font-mono-num bg-amber-500/20 text-amber-500">
                {m.badge}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );

  const refreshButton = (
    <button
      type="button"
      onClick={() => {
        loadAll();
        if (tab === 'graph') reindexCodeGraph(false);
      }}
      className="btn-press h-[30px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[12.5px] font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1.5 cursor-pointer shrink-0"
    >
      <RefreshCw className={`w-3.5 h-3.5 ${loadingDash || cgIndexing ? 'animate-spin' : ''}`} />
      <span>刷新</span>
    </button>
  );

  return (
    <div className="h-full min-h-0 flex flex-col gap-2.5 overflow-hidden">
      {/* ================================================================= */}
      {/* TAB 1: CODE GRAPH & LOCAL FAST-CONTEXT SEARCH                      */}
      {/* ================================================================= */}
      {tab === 'graph' && (
        <CodeGraphTab
          leadingSlot={studioModeSwitch}
          workspaceId={workspace.id}
          cgOverview={cgOverview}
          cgLoading={cgLoading}
          cgIndexing={cgIndexing}
          onReindex={reindexCodeGraph}
          searchQuery={searchQuery}
          setSearchQuery={setSearchQuery}
          searchLang={searchLang}
          setSearchLang={setSearchLang}
          activeModule={activeModule}
          setActiveModule={setActiveModule}
          searchResult={searchResult}
          searching={searching}
          searchError={searchError}
          languageEntries={languageEntries}
          selectedFilePath={selectedFilePath}
          fileDetail={fileDetail}
          loadingFileDetail={loadingFileDetail}
          onSelectFile={inspectFileInGraph}
          onOpenFileHistory={openSingleFileHistory}
          initialFile={initialFile}
        />
      )}

      {/* ================================================================= */}
      {/* TAB 2: GIT DIFF, WORKING TREE, COMMIT HISTORY & BRANCH COMPARE     */}
      {/* ================================================================= */}
      {tab === 'history' && (
        <div className="flex-1 min-h-0 flex flex-col gap-3 overflow-hidden">
          {/* Unified L1 Studio Command Bar for Git Diff & History */}
          <div className="shrink-0 flex flex-wrap items-center justify-between gap-2 px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)]">
            <div className="flex items-center gap-2 flex-wrap">
              {studioModeSwitch}
              <span className="h-4 w-[1px] bg-[var(--border-subtle)] mx-0.5" />
              <div className="inline-flex items-center h-[30px] p-0.5 rounded-lg bg-[var(--bg-subtle)]/85 border border-[var(--border-subtle)] gap-0.5">
              <button
                type="button"
                onClick={() => setHistoryMode('working')}
                className={`relative px-3 py-1 rounded-md text-[12.5px] font-medium flex items-center gap-1.5 transition-colors cursor-pointer ${
                  historyMode === 'working'
                    ? 'text-[var(--text-main)]'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                }`}
              >
                {historyMode === 'working' && (
                  <SlidingPill layoutId="code-history-mode-pill" className="bg-[var(--bg-surface-solid)] shadow-xs" />
                )}
                <FileCode2 className="relative z-10 w-3.5 h-3.5" />
                <span className="relative z-10">工作区改动</span>
                {(dash?.dirty_files ?? 0) > 0 && (
                  <span className="relative z-10 font-mono-num text-[10.5px] px-1.5 py-0.2 rounded-full bg-amber-500/20 text-amber-500">
                    {dash?.dirty_files}
                  </span>
                )}
              </button>
              <button
                type="button"
                onClick={() => setHistoryMode('commits')}
                className={`relative px-3 py-1 rounded-md text-[12.5px] font-medium flex items-center gap-1.5 transition-colors cursor-pointer ${
                  historyMode === 'commits'
                    ? 'text-[var(--text-main)]'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                }`}
              >
                {historyMode === 'commits' && (
                  <SlidingPill layoutId="code-history-mode-pill" className="bg-[var(--bg-surface-solid)] shadow-xs" />
                )}
                <GitCommitHorizontal className="relative z-10 w-3.5 h-3.5" />
                <span className="relative z-10">提交历史</span>
              </button>
              <button
                type="button"
                onClick={() => setHistoryMode('compare')}
                className={`relative px-3 py-1 rounded-md text-[12.5px] font-medium flex items-center gap-1.5 transition-colors cursor-pointer ${
                  historyMode === 'compare'
                    ? 'text-[var(--text-main)]'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                }`}
              >
                {historyMode === 'compare' && (
                  <SlidingPill layoutId="code-history-mode-pill" className="bg-[var(--bg-surface-solid)] shadow-xs" />
                )}
                <GitCompare className="relative z-10 w-3.5 h-3.5" />
                <span className="relative z-10">分支对比</span>
              </button>
            </div>

            {historyMode === 'compare' && (
              <div className="flex items-center gap-2 flex-wrap">
                <div className="w-44">
                  <AetherSelect
                    value={compareBase}
                    options={branchOptions}
                    onChange={(v) => {
                      setCompareBase(v);
                      if (v && compareHead && v !== compareHead) loadCompare(v, compareHead);
                    }}
                    placeholder="基准分支 (base)"
                  />
                </div>
                <button
                  type="button"
                  onClick={() => {
                    const nb = compareHead;
                    const nh = compareBase;
                    setCompareBase(nb);
                    setCompareHead(nh);
                    if (nb && nh && nb !== nh) loadCompare(nb, nh);
                  }}
                  className="btn-press p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
                  title="互换对比方向"
                >
                  <ArrowLeftRight className="w-3.5 h-3.5" />
                </button>
                <div className="w-44">
                  <AetherSelect
                    value={compareHead}
                    options={branchOptions}
                    onChange={(v) => {
                      setCompareHead(v);
                      if (compareBase && v && compareBase !== v) loadCompare(compareBase, v);
                    }}
                    placeholder="目标分支 (head)"
                  />
                </div>
                {compareRes && (
                  <span className="text-[12px] font-mono-num px-2.5 py-1 rounded-lg bg-[var(--accent-soft)] text-[var(--accent-primary)]">
                    领先 {compareRes.commits.length} 次提交
                  </span>
                )}
              </div>
            )}

            {historyMode === 'commits' && fileHistoryPath && (
              <div className="flex items-center gap-2 px-2.5 py-1 rounded-xl border border-[var(--accent-border)] bg-[var(--accent-soft)] text-[12px]">
                <History className="w-3.5 h-3.5 text-[var(--accent-primary)]" />
                <span className="font-code text-[var(--accent-primary)] max-w-[340px] truncate">{fileHistoryPath}</span>
                <button
                  type="button"
                  onClick={() => {
                    setFileHistoryPath('');
                    setFileHistoryCommits([]);
                    if (dash?.commits.length) loadStructuredCommitDiff(dash.commits[0].short_hash);
                  }}
                  className="text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer"
                  title="退出单文件历史筛选"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              </div>
            )}
            </div>
            <div className="flex items-center gap-2 ml-auto">{refreshButton}</div>
          </div>

          {/* Mode A: Working Tree Diff */}
          {historyMode === 'working' && (
            <GlassCard className="flex-1 min-h-0 overflow-hidden">
              <CodeDiffViewer
                diff={workingDiff}
                loading={loadingWorkingDiff}
                emptyText="当前工作区干净，没有未提交的代码改动"
                onInspectFileHistory={openSingleFileHistory}
                onInspectFileGraph={jumpToGraphFile}
              />
            </GlassCard>
          )}

          {/* Mode B: Commit History + Structured Split/Unified Diff */}
          {historyMode === 'commits' && (
            <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-3.5 overflow-hidden">
              {/* Commit Timeline */}
              <GlassCard className="lg:col-span-4 flex flex-col min-h-0 overflow-hidden !bg-[var(--bg-tree)]">
                <div className="shrink-0 p-3 border-b border-[var(--border-subtle)] flex items-center gap-2">
                  <div className="relative flex-1">
                    <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
                    <input
                      value={commitFilter}
                      onChange={(e) => setCommitFilter(e.target.value)}
                      placeholder="筛选提交信息 / Hash / 作者..."
                      className="field-input w-full pl-8 pr-2.5 py-1.5 text-[12px]"
                    />
                  </div>
                  {authorFilter && (
                    <button
                      type="button"
                      onClick={() => setAuthorFilter('')}
                      className="shrink-0 text-[11px] font-mono-num px-2 py-1 rounded-lg bg-indigo-500/15 text-indigo-400 flex items-center gap-1 cursor-pointer"
                    >
                      {authorFilter} <X className="w-3 h-3" />
                    </button>
                  )}
                </div>

                <div className="flex-1 min-h-0 overflow-y-auto p-2.5 space-y-1.5">
                  {loadingFileHistory ? (
                    <div className="space-y-2 p-2">
                      <div className="h-14 rounded-xl shimmer-skeleton" />
                      <div className="h-14 rounded-xl shimmer-skeleton" />
                    </div>
                  ) : displayedCommits.length === 0 ? (
                    <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">暂无匹配的提交记录</div>
                  ) : (
                    displayedCommits.map((c) => {
                      const active = selectedHash === c.short_hash;
                      return (
                        <button
                          key={c.hash}
                          type="button"
                          onClick={() => loadStructuredCommitDiff(c.short_hash)}
                          className={`w-full text-left p-2.5 rounded-xl border transition cursor-pointer ${
                            active
                              ? 'border-[var(--accent-border)] bg-[var(--accent-soft)]/50'
                              : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)]'
                          }`}
                        >
                          <div className="flex items-start justify-between gap-2">
                            <span className="text-[12.5px] font-medium text-[var(--text-main)] line-clamp-2 leading-snug">
                              {c.message}
                            </span>
                            <span className="font-code text-[11px] text-[var(--accent-primary)] shrink-0 mt-0.5">
                              {c.short_hash}
                            </span>
                          </div>
                          <div className="mt-1.5 flex items-center justify-between text-[11px] font-mono-num text-[var(--text-muted)]">
                            <span className="truncate">{c.author}</span>
                            <span className="shrink-0">
                              {c.date.slice(0, 10)} · {c.files.length} 文件
                            </span>
                          </div>
                        </button>
                      );
                    })
                  )}
                </div>
              </GlassCard>

              {/* Right Structured Diff Viewer */}
              <GlassCard className="lg:col-span-8 flex flex-col min-h-0 overflow-hidden">
                <CodeDiffViewer
                  diff={commitDiff}
                  loading={loadingCommitDiff}
                  emptyText="选择左侧任意提交查看结构化代码对比"
                  onInspectFileHistory={openSingleFileHistory}
                  onInspectFileGraph={jumpToGraphFile}
                />
              </GlassCard>
            </div>
          )}

          {/* Mode C: Branch Compare */}
          {historyMode === 'compare' && (
            <GlassCard className="flex-1 min-h-0 overflow-hidden">
              {compareBase && compareHead && compareBase === compareHead ? (
                <div className="h-full flex flex-col items-center justify-center gap-2 text-[var(--text-muted)] text-[13.5px]">
                  <GitBranch className="w-7 h-7 opacity-40" />
                  请选择两个不同的分支进行差异对比
                </div>
              ) : (
                <CodeDiffViewer
                  diff={compareRes?.diff ?? null}
                  loading={loadingCompare}
                  emptyText={compareBase && compareHead ? '两个分支代码完全一致' : '请在上方选择基准分支与目标分支'}
                  onInspectFileHistory={openSingleFileHistory}
                  onInspectFileGraph={jumpToGraphFile}
                />
              )}
            </GlassCard>
          )}
        </div>
      )}

      {/* ================================================================= */}
      {/* TAB 3: EVOLUTION INSIGHTS (Natural wording, zero "回滚/震荡")       */}
      {/* ================================================================= */}
      {tab === 'insights' && (
        <div className="flex-1 min-h-0 flex flex-col gap-2.5 overflow-hidden">
          <div className="shrink-0 flex items-center justify-between gap-2 px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] shadow-[var(--card-shadow)]">
            <div className="flex items-center gap-2.5">
              {studioModeSwitch}
              <span className="text-[12px] text-[var(--text-muted)]">提交历史、贡献分布与高频变更文件分析</span>
            </div>
            {refreshButton}
          </div>
          <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
            {/* 12-week cadence */}
            <GlassCard spotlight className="lg:col-span-8 p-5 space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-[14.5px] font-semibold">近 12 周提交节奏</span>
                <span className="text-[12.5px] font-mono-num text-[var(--accent-primary)]">
                  {dash?.total_known && (
                    <>
                      当前分支 <AnimatedNumber value={dash.total_commits} /> 次提交 ·{' '}
                    </>
                  )}
                  统计样本 <AnimatedNumber value={dash?.commits_sampled ?? 0} /> 条
                </span>
              </div>
              <div className="grid grid-cols-12 gap-2 h-32 items-end pt-3">
                {(dash?.weekly ?? []).map((w, idx) => {
                  const pct = Math.max(8, Math.round((w.count / maxWeek) * 100));
                  const isPeak = w.count > maxWeek * 0.7;
                  return (
                    <div key={w.label} className="h-full flex flex-col items-center justify-end gap-1 group">
                      <span className="text-[10px] font-mono-num text-[var(--text-muted)] opacity-0 group-hover:opacity-100 transition-opacity">
                        {w.count}
                      </span>
                      <motion.div
                        initial={reduced ? false : { scaleY: 0, opacity: 0.4 }}
                        animate={{ scaleY: 1, opacity: w.count === 0 ? 0.14 : 0.88 }}
                        transition={{
                          duration: 0.42,
                          delay: Math.min(idx * 0.025, 0.28),
                          ease: EASE_OUT_EXPO,
                        }}
                        title={`${w.label}: ${w.count} 次提交`}
                        className="w-full rounded-t-md transition-[filter,transform] duration-150 group-hover:brightness-115 group-hover:scale-y-[1.03]"
                        style={{
                          height: `${w.count === 0 ? 6 : pct}%`,
                          transformOrigin: 'bottom',
                          background: isPeak ? 'var(--accent-indigo)' : 'var(--accent-primary)',
                          boxShadow:
                            w.count > 0
                              ? 'inset 0 1px 0 rgba(255,255,255,0.28)'
                              : undefined,
                        }}
                      />
                    </div>
                  );
                })}
              </div>
              <div className="flex justify-between text-[11.5px] font-mono-num text-[var(--text-muted)]">
                <span>12 周前</span>
                <span>8 周前</span>
                <span>4 周前</span>
                <span>本周</span>
              </div>
            </GlassCard>

            {/* Contributors */}
            <GlassCard spotlight className="lg:col-span-4 p-5 space-y-3">
              <div className="text-[14.5px] font-semibold">贡献者分布</div>
              {(dash?.contributors ?? []).length === 0 ? (
                <div className="text-[13px] text-[var(--text-muted)]">暂无记录</div>
              ) : (
                <div className="space-y-2">
                  {dash!.contributors.slice(0, 6).map((c, idx) => (
                    <button
                      key={c.author}
                      type="button"
                      onClick={() => {
                        setAuthorFilter(c.author);
                        setTab('history');
                        setHistoryMode('commits');
                      }}
                      title="点击查看该作者的所有提交"
                      className="w-full text-left p-1.5 -mx-1.5 rounded-lg hover:bg-[var(--bg-hover)] transition cursor-pointer"
                    >
                      <div className="flex justify-between text-[12.5px] mb-1">
                        <span className="font-mono-num truncate text-[var(--text-main)]">{c.author}</span>
                        <span className="font-mono-num text-[var(--text-muted)] shrink-0">{c.count}</span>
                      </div>
                      <div className="h-1.5 rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                        <motion.div
                          initial={reduced ? false : { scaleX: 0 }}
                          animate={{ scaleX: 1 }}
                          transition={{
                            duration: 0.46,
                            delay: Math.min(idx * 0.04, 0.24),
                            ease: EASE_OUT_EXPO,
                          }}
                          className="h-full rounded-full origin-left"
                          style={{
                            width: `${Math.round((c.count / maxContrib) * 100)}%`,
                            background: 'var(--accent-primary)',
                          }}
                        />
                      </div>
                    </button>
                  ))}
                </div>
              )}
            </GlassCard>
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            {/* Frequently Changed Files */}
            <GlassCard className="p-5 space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-[14.5px] font-semibold">高频变更文件</span>
                <span className="text-[11.5px] text-[var(--text-muted)]">点击查看单文件演化历史</span>
              </div>
              {hotFiles.length === 0 ? (
                <div className="text-[13px] text-[var(--text-muted)] py-6">近期提交分布平稳</div>
              ) : (
                <div className="space-y-2">
                  {hotFiles.slice(0, 10).map((item) => (
                    <SpotlightSurface key={item.path} className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-bright)] transition">
                      <button
                        type="button"
                        onClick={() => openSingleFileHistory(item.path)}
                        className="w-full text-left p-3 cursor-pointer space-y-1"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-code text-[12.5px] font-semibold text-[var(--text-main)] truncate">
                            {item.path}
                          </span>
                          <span className="font-mono-num text-[11.5px] px-2 py-0.5 rounded-md bg-amber-500/12 text-amber-500 shrink-0">
                            近期修改 {item.count} 次
                          </span>
                        </div>
                        <div className="text-[12px] text-[var(--text-muted)] truncate">{item.last_message}</div>
                      </button>
                    </SpotlightSurface>
                  ))}
                </div>
              )}
            </GlassCard>

            {/* Co-changed File Pairs */}
            <GlassCard className="p-5 space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-[14.5px] font-semibold">关联修改文件</span>
                <span className="text-[11.5px] text-[var(--text-muted)]">经常在同一提交中成对改动</span>
              </div>
              {(dash?.cochanges ?? []).length === 0 ? (
                <div className="text-[13px] text-[var(--text-muted)] py-6">暂无显著的关联修改文件对</div>
              ) : (
                <div className="space-y-2">
                  {dash!.cochanges.slice(0, 10).map((c) => (
                    <SpotlightSurface
                      key={c.file_a + c.file_b}
                      className="p-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] space-y-1.5"
                    >
                      <div className="flex items-center justify-between text-[11.5px] font-mono-num">
                        <span className="text-[var(--accent-primary)] font-semibold">
                          同步率 {Math.round(c.confidence * 100)}%
                        </span>
                        <span className="text-[var(--text-muted)]">共同修改 {c.count} 次</span>
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5 font-code text-[12px]">
                        <button
                          type="button"
                          onClick={() => jumpToGraphFile(c.file_a)}
                          className="text-[var(--text-main)] hover:text-[var(--accent-primary)] hover:underline cursor-pointer break-all text-left"
                        >
                          {c.file_a}
                        </button>
                        <ArrowRight className="w-3 h-3 text-[var(--text-muted)] shrink-0" />
                        <button
                          type="button"
                          onClick={() => jumpToGraphFile(c.file_b)}
                          className="text-[var(--text-main)] hover:text-[var(--accent-primary)] hover:underline cursor-pointer break-all text-left"
                        >
                          {c.file_b}
                        </button>
                      </div>
                    </SpotlightSurface>
                  ))}
                </div>
              )}
            </GlassCard>
          </div>
          </div>
        </div>
      )}
    </div>
  );
}
