import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  Code2,
  FileCode2,
  History,
  Info,
  Network,
  Search,
  Sparkles,
  X,
} from 'lucide-react';
import {
  type CodeEdgeLink,
  type CodeFileDetail,
  type CodeGraphOverview,
  type CodeSearchResult,
} from '../lib/api';
import { AetherSelect, GlassCard, SegmentedTabs } from './Primitives';
import {
  CodeIntelligenceWorkbench,
  ConstraintListPanel,
  formatWhyReason,
} from './CodeIntelligenceWorkbench';

type LeftStageMode = 'modules' | 'hubs' | 'tools' | 'table';
type ToolSubMode = 'pack' | 'trace';
type InspectorTab = 'structure' | 'impact';

const evidenceLabels: Record<string, string> = {
  import: '导入',
  package: '同包',
  basename: '文件名',
  unique_symbol_reference: '符号调用',
};

const skipLabels: Record<string, string> = {
  directories: '忽略目录',
  unsupported: '排除格式',
  oversized: '超过 384 KiB',
  binary: '二进制文件',
  empty_or_special: '空/特殊文件',
  symlink: '符号链接',
};

function formatEvidence(kinds?: string[]) {
  if (!kinds || kinds.length === 0) return '';
  return kinds.map((k) => evidenceLabels[k] ?? k).join(' · ');
}

function matchKindText(mt: string) {
  switch (mt) {
    case 'symbol':
      return { text: '符号', cls: 'text-emerald-500' };
    case 'path':
      return { text: '路径', cls: 'text-indigo-400' };
    default:
      return { text: '全文', cls: 'text-amber-500' };
  }
}

export function CodeGraphTab({
  workspaceId,
  cgOverview,
  cgLoading,
  cgIndexing,
  onReindex,
  searchQuery,
  setSearchQuery,
  searchLang,
  setSearchLang,
  activeModule,
  setActiveModule,
  searchResult,
  searching,
  searchError,
  languageEntries,
  selectedFilePath,
  fileDetail,
  loadingFileDetail,
  onSelectFile,
  onOpenFileHistory,
}: {
  workspaceId: string;
  cgOverview: CodeGraphOverview | null;
  cgLoading: boolean;
  cgIndexing: boolean;
  onReindex: (force?: boolean) => void;
  searchQuery: string;
  setSearchQuery: (q: string) => void;
  searchLang: string;
  setSearchLang: (lang: string) => void;
  activeModule: string;
  setActiveModule: (mod: string) => void;
  searchResult: CodeSearchResult | null;
  searching: boolean;
  searchError: string;
  languageEntries: [string, number][];
  selectedFilePath: string;
  fileDetail: CodeFileDetail | null;
  loadingFileDetail: boolean;
  onSelectFile: (path: string) => void;
  onOpenFileHistory: (path: string) => void;
}) {
  const [leftMode, setLeftMode] = useState<LeftStageMode>('modules');
  const [toolSubMode, setToolSubMode] = useState<ToolSubMode>('pack');
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>('structure');
  const [showIndexMeta, setShowIndexMeta] = useState(false);

  // Progressive disclosure inside lists
  const [expandedModule, setExpandedModule] = useState<string>('');
  const [symbolFilter, setSymbolFilter] = useState('');
  const [showAllSymbols, setShowAllSymbols] = useState(false);
  const [showAllCallers, setShowAllCallers] = useState(false);
  const [showAllImports, setShowAllImports] = useState(false);

  useEffect(() => {
    setSymbolFilter('');
    setShowAllSymbols(false);
    setShowAllCallers(false);
    setShowAllImports(false);
  }, [selectedFilePath]);

  const filteredModules = useMemo(() => {
    const mods = cgOverview?.modules ?? [];
    return mods.filter((m) => !searchLang || (m.languages && m.languages[searchLang] > 0));
  }, [cgOverview, searchLang]);

  const filteredHubs = useMemo(() => {
    const hubs = cgOverview?.top_hubs ?? [];
    return hubs.filter(
      (h) => (!searchLang || h.language === searchLang) && (!activeModule || h.module === activeModule)
    );
  }, [cgOverview, searchLang, activeModule]);

  const filteredSymbols = useMemo(() => {
    const syms = fileDetail?.symbols ?? [];
    const q = symbolFilter.trim().toLowerCase();
    if (!q) return syms;
    return syms.filter((s) => s.name.toLowerCase().includes(q) || s.kind.toLowerCase().includes(q));
  }, [fileDetail, symbolFilter]);

  const incomingEdges: CodeEdgeLink[] = useMemo(() => {
    if (!fileDetail) return [];
    if (fileDetail.incoming_details?.length) return fileDetail.incoming_details;
    return fileDetail.imported_by.map((fp) => ({
      path: fp,
      kinds: fileDetail.incoming_evidence?.[fp] ?? [],
      confidence: 0,
      tier: '',
    }));
  }, [fileDetail]);

  const outgoingEdges: CodeEdgeLink[] = useMemo(() => {
    if (!fileDetail) return [];
    if (fileDetail.outgoing_details?.length) return fileDetail.outgoing_details;
    return fileDetail.imports.map((fp) => ({
      path: fp,
      kinds: fileDetail.outgoing_evidence?.[fp] ?? [],
      confidence: 0,
      tier: '',
    }));
  }, [fileDetail]);

  const statusMeta = searchResult || cgOverview;
  const isSearching = searchQuery.trim().length > 0;
  const staleConstraintCount = (fileDetail?.constraints ?? []).filter((c) => c.stale).length;

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3 overflow-hidden">
      {/* Single-Line Calm Command Bar */}
      <div className="shrink-0 flex flex-wrap items-center gap-2.5 px-3.5 py-2 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)]">
        <div className="relative flex-1 min-w-[220px]">
          <Search className="w-4 h-4 text-[var(--text-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="搜索符号、路径或自然语言意图（如 redis scan / handleAuth）..."
            className="field-input w-full pl-9 pr-8 py-1.5 text-[13px] font-code"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => setSearchQuery('')}
              aria-label="清空搜索"
              className="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--text-muted)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          )}
        </div>

        {/* Compact Portal Language Filter */}
        {languageEntries.length > 0 && (
          <AetherSelect
            size="sm"
            ariaLabel="按语言筛选"
            value={searchLang}
            onChange={setSearchLang}
            menuMinWidth={168}
            options={[
              { value: '', label: '全部语言' },
              ...languageEntries.map(([lang, cnt]) => ({
                value: lang,
                label: lang,
                badge: String(cnt),
              })),
            ]}
          />
        )}

        {activeModule && (
          <button
            type="button"
            onClick={() => setActiveModule('')}
            className="px-2.5 py-1.5 rounded-xl bg-[var(--accent-soft)] text-[var(--accent-primary)] text-[12px] font-code flex items-center gap-1.5 cursor-pointer"
          >
            <span>{activeModule}</span>
            <X className="w-3 h-3" />
          </button>
        )}

        <div className="flex items-center gap-2 ml-auto shrink-0">
          {cgOverview && (
            <button
              type="button"
              onClick={() => setShowIndexMeta((v) => !v)}
              title="查看索引新鲜度与跳过详情"
              className={`px-2 py-1 rounded-lg text-[12px] font-mono-num flex items-center gap-1.5 transition-colors cursor-pointer ${
                statusMeta?.truncated
                  ? 'text-amber-400 hover:bg-amber-500/10'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
              }`}
            >
              {statusMeta?.truncated ? <AlertTriangle className="w-3.5 h-3.5" /> : <Info className="w-3.5 h-3.5 opacity-70" />}
              <span>
                {cgOverview.indexed_files} 文件 · {cgOverview.total_symbols} 符号
              </span>
            </button>
          )}
          <button
            type="button"
            disabled={cgIndexing}
            onClick={(e) => onReindex(e.shiftKey)}
            title="增量更新 AST 索引（按住 Shift 点击可全量重建）"
            className="btn-press px-3 py-1.5 rounded-xl border border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-primary)] text-[12.5px] font-medium flex items-center gap-1.5 cursor-pointer disabled:opacity-60"
          >
            <Sparkles className={`w-3.5 h-3.5 ${cgIndexing ? 'animate-spin' : ''}`} />
            {cgIndexing ? '索引中...' : '增量索引'}
          </button>
        </div>
      </div>

      {/* Collapsible Index Diagnostics (Hidden by default unless user clicks status or limit reached) */}
      {showIndexMeta && statusMeta?.checked_at && (
        <div className="shrink-0 px-4 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-base)]/50 flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] font-mono-num text-[var(--text-sub)]">
          <span>检查于 {new Date(statusMeta.checked_at).toLocaleString()}</span>
          {statusMeta.revision && <span>基线 {statusMeta.revision.slice(0, 8)}</span>}
          {statusMeta.truncated && (
            <span className="text-amber-400">已达单仓上限（前 {cgOverview?.file_limit ?? 5000} 文件）</span>
          )}
          {Object.entries(statusMeta.skipped ?? {}).map(([k, count]) => (
            <span key={k} className="text-[var(--text-muted)]">
              {skipLabels[k] ?? k} {count}
            </span>
          ))}
        </div>
      )}

      {/* Main Split Stage: 7/12 Wide Explorer & Global Tools | 5/12 Focused File Inspector */}
      <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-3.5 overflow-hidden">
        {/* LEFT PANE */}
        <GlassCard className="lg:col-span-7 flex flex-col min-h-0 overflow-hidden">
          {isSearching ? (
            /* Clean Search Results List */
            <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
              <div className="shrink-0 px-4 py-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-[13px]">
                  <span className="font-semibold text-[var(--text-main)]">检索结果</span>
                  <span className="font-mono-num text-[12px] text-[var(--text-muted)]">
                    {searching ? '检索中...' : `${searchResult?.total_hits ?? 0} 条命中`}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    setSearchQuery('');
                    setLeftMode('tools');
                    setToolSubMode('pack');
                  }}
                  className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                >
                  打包此上下文 →
                </button>
              </div>

              {searchResult?.suggested_keywords && searchResult.suggested_keywords.length > 0 && (
                <div className="shrink-0 px-4 py-2 border-b border-[var(--border-subtle)]/70 flex items-center gap-2 flex-wrap text-[12px]">
                  <span className="text-[var(--text-muted)]">关联词</span>
                  {searchResult.suggested_keywords.map((kw) => (
                    <button
                      key={kw}
                      type="button"
                      onClick={() => setSearchQuery(kw)}
                      className="font-code text-[12px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] transition-colors cursor-pointer"
                    >
                      {kw}
                    </button>
                  ))}
                </div>
              )}

              <div className="flex-1 min-h-0 overflow-y-auto divide-y divide-[var(--border-subtle)]/65">
                {searchError ? (
                  <div role="alert" className="p-5 text-[13px] text-rose-400">
                    {searchError}
                  </div>
                ) : !searching && (searchResult?.hits.length ?? 0) === 0 ? (
                  <div className="py-16 text-center text-[13px] text-[var(--text-muted)]">
                    未找到与「{searchQuery}」匹配的符号或代码片段
                  </div>
                ) : (
                  (searchResult?.hits ?? []).map((hit, idx) => {
                    const mk = matchKindText(hit.match_type);
                    const active = selectedFilePath === hit.path;
                    return (
                      <button
                        key={`${hit.path}:${hit.line}:${idx}`}
                        type="button"
                        onClick={() => onSelectFile(hit.path)}
                        className={`w-full text-left px-4 py-3 transition-colors cursor-pointer space-y-1 ${
                          active ? 'bg-[var(--accent-soft)]/45' : 'hover:bg-[var(--bg-hover)]/70'
                        }`}
                      >
                        <div className="flex items-baseline justify-between gap-3">
                          <div className="min-w-0 flex items-baseline gap-2">
                            <span className={`text-[12px] font-medium shrink-0 ${mk.cls}`}>{mk.text}</span>
                            {hit.symbol && (
                              <span className="font-code text-[13px] font-semibold text-[var(--text-main)] truncate">
                                {hit.symbol}
                              </span>
                            )}
                            <span className="font-code text-[12px] text-[var(--text-muted)] truncate">
                              {hit.path}:{hit.line}
                              {hit.end_line && hit.end_line > hit.line ? `–${hit.end_line}` : ''}
                            </span>
                          </div>
                          <span className="font-mono-num text-[12px] text-[var(--text-muted)] shrink-0">
                            {hit.confidence ? `${Math.round(hit.confidence * 100)}%` : hit.language}
                          </span>
                        </div>

                        {hit.why_matched && hit.why_matched.length > 0 && (
                          <div className="text-[12px] text-[var(--text-muted)] truncate">
                            {hit.why_matched.map(formatWhyReason).join(' · ')}
                          </div>
                        )}

                        {hit.snippet && (
                          <div className="font-code text-[12px] text-[var(--text-sub)] bg-[var(--bg-base)]/50 rounded-md px-2.5 py-1.5 truncate">
                            {hit.snippet}
                          </div>
                        )}
                      </button>
                    );
                  })
                )}
              </div>
            </div>
          ) : (
            /* Default Wide Stage with 4 Clean Modes */
            <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
              <div className="shrink-0 px-4 py-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2 flex-wrap">
                <SegmentedTabs
                  value={leftMode}
                  onChange={setLeftMode}
                  items={[
                    { id: 'modules', label: `架构总览 (${filteredModules.length})` },
                    { id: 'hubs', label: '核心枢纽' },
                    { id: 'tools', label: '路径与打包' },
                    { id: 'table', label: '库表联动' },
                  ]}
                />
                {cgOverview && leftMode === 'modules' && (
                  <span className="text-[12px] font-mono-num text-[var(--text-muted)] hidden sm:inline">
                    {cgOverview.total_lines.toLocaleString()} 行代码 · {cgOverview.total_edges} 条依赖
                  </span>
                )}
              </div>

              <div className="flex-1 min-h-0 overflow-y-auto">
                {cgLoading && !cgOverview ? (
                  <div className="p-4 space-y-2.5">
                    <div className="h-12 rounded-xl shimmer-skeleton" />
                    <div className="h-12 rounded-xl shimmer-skeleton" />
                    <div className="h-12 rounded-xl shimmer-skeleton" />
                  </div>
                ) : !cgOverview || cgOverview.indexed_files === 0 ? (
                  <div className="py-16 text-center space-y-3">
                    <Network className="w-8 h-8 mx-auto text-[var(--text-muted)] opacity-50" />
                    <div className="text-[13.5px] text-[var(--text-sub)]">尚未建立代码图谱索引</div>
                    <button
                      type="button"
                      onClick={() => onReindex(true)}
                      className="btn-press cta-primary px-4 py-2 rounded-xl text-[13px] cursor-pointer"
                    >
                      立即解析多语言 AST 图谱
                    </button>
                  </div>
                ) : leftMode === 'modules' ? (
                  /* Clean 1px Divided Expandable Module List (Zero Card-in-Card) */
                  <div className="divide-y divide-[var(--border-subtle)]/65">
                    {filteredModules.map((mod) => {
                      const isExpanded = expandedModule === mod.name;
                      const isFiltered = activeModule === mod.name;
                      return (
                        <div key={mod.name} className={isFiltered ? 'bg-[var(--accent-soft)]/25' : ''}>
                          <button
                            type="button"
                            onClick={() => setExpandedModule(isExpanded ? '' : mod.name)}
                            className="w-full px-4 py-3 text-left hover:bg-[var(--bg-hover)]/65 transition-colors flex items-center justify-between gap-3 cursor-pointer"
                          >
                            <div className="min-w-0 flex items-center gap-2">
                              {isExpanded ? (
                                <ChevronDown className="w-3.5 h-3.5 text-[var(--accent-primary)] shrink-0" />
                              ) : (
                                <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                              )}
                              <span className="font-code text-[13px] font-medium text-[var(--text-main)] truncate">
                                {mod.name}
                              </span>
                            </div>
                            <div className="shrink-0 flex items-center gap-4 text-[12px] font-mono-num text-[var(--text-muted)]">
                              <span>
                                {mod.files} 文件 · {mod.symbols} 符号
                              </span>
                              <span className="hidden sm:inline w-28 text-right">
                                依赖 {mod.depends_on.length} · 被引 {mod.used_by.length}
                              </span>
                            </div>
                          </button>

                          {isExpanded && (
                            <div className="px-4 pb-3.5 pt-1 pl-9 space-y-2.5 bg-[var(--bg-base)]/30">
                              <div className="flex flex-wrap items-center justify-between gap-2 text-[12px]">
                                <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[var(--text-sub)] font-code">
                                  {mod.depends_on.length > 0 && (
                                    <span>依赖：{mod.depends_on.slice(0, 5).join('、')}</span>
                                  )}
                                  {mod.used_by.length > 0 && (
                                    <span className="text-indigo-400">
                                      被引用：{mod.used_by.slice(0, 5).join('、')}
                                    </span>
                                  )}
                                </div>
                                <button
                                  type="button"
                                  onClick={() => setActiveModule(isFiltered ? '' : mod.name)}
                                  className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer shrink-0"
                                >
                                  {isFiltered ? '取消限定' : '限定检索此模块'}
                                </button>
                              </div>

                              {mod.top_files.length > 0 && (
                                <div className="divide-y divide-[var(--border-subtle)]/50 rounded-lg border border-[var(--border-subtle)]/70 overflow-hidden bg-[var(--bg-surface)]">
                                  {mod.top_files.slice(0, 6).map((fp) => {
                                    const active = selectedFilePath === fp;
                                    return (
                                      <button
                                        key={fp}
                                        type="button"
                                        onClick={() => onSelectFile(fp)}
                                        className={`w-full px-3 py-2 text-left font-code text-[12.5px] transition-colors flex items-center justify-between gap-2 cursor-pointer ${
                                          active
                                            ? 'bg-[var(--accent-soft)]/50 text-[var(--accent-primary)] font-medium'
                                            : 'text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]'
                                        }`}
                                      >
                                        <span className="truncate">{fp}</span>
                                        <span className="text-[12px] text-[var(--text-muted)] shrink-0">查看 →</span>
                                      </button>
                                    );
                                  })}
                                </div>
                              )}
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                ) : leftMode === 'hubs' ? (
                  /* Clean Tabular Core Hubs List */
                  <div className="divide-y divide-[var(--border-subtle)]/65">
                    <div className="px-4 py-2 text-[12px] text-[var(--text-muted)] flex items-center justify-between bg-[var(--bg-base)]/30">
                      <span>核心结构枢纽（按中心度排序）</span>
                      <span className="font-mono-num">符号 · 被引用 / 依赖</span>
                    </div>
                    {filteredHubs.slice(0, 25).map((hub) => {
                      const active = selectedFilePath === hub.path;
                      return (
                        <button
                          key={hub.path}
                          type="button"
                          onClick={() => onSelectFile(hub.path)}
                          className={`w-full px-4 py-2.5 text-left flex items-center justify-between gap-3 transition-colors cursor-pointer ${
                            active ? 'bg-[var(--accent-soft)]/45' : 'hover:bg-[var(--bg-hover)]/70'
                          }`}
                        >
                          <div className="min-w-0">
                            <div className="font-code text-[13px] text-[var(--text-main)] truncate">{hub.path}</div>
                            <div className="text-[12px] text-[var(--text-muted)] font-code">
                              {hub.module} · {hub.language}
                            </div>
                          </div>
                          <div className="shrink-0 flex items-center gap-4 text-[12px] font-mono-num text-[var(--text-sub)]">
                            <span>{hub.symbol_count} 符号</span>
                            <span className="w-20 text-right text-[var(--text-muted)]">
                              ←{hub.in_degree} / →{hub.out_degree}
                            </span>
                          </div>
                        </button>
                      );
                    })}
                  </div>
                ) : leftMode === 'tools' ? (
                  /* Spacious Trace Path & Token-Budget Context Pack */
                  <div className="p-4 space-y-4">
                    <div className="flex items-center justify-between gap-2">
                      <SegmentedTabs
                        value={toolSubMode}
                        onChange={setToolSubMode}
                        items={[
                          { id: 'pack', label: 'Token 预算上下文包' },
                          { id: 'trace', label: '依赖 / 调用链追踪' },
                        ]}
                      />
                    </div>
                    <CodeIntelligenceWorkbench
                      workspaceId={workspaceId}
                      mode={toolSubMode}
                      selectedFilePath={selectedFilePath}
                      fileDetail={fileDetail}
                      initialQuery={searchQuery}
                      onSelectFile={onSelectFile}
                      onConstraintChanged={() => {
                        if (selectedFilePath) onSelectFile(selectedFilePath);
                      }}
                    />
                  </div>
                ) : (
                  /* Spacious Database Table <-> Code Linkage */
                  <div className="p-4">
                    <CodeIntelligenceWorkbench
                      workspaceId={workspaceId}
                      mode="table"
                      selectedFilePath={selectedFilePath}
                      fileDetail={fileDetail}
                      initialQuery={searchQuery}
                      onSelectFile={onSelectFile}
                      onConstraintChanged={() => {
                        if (selectedFilePath) onSelectFile(selectedFilePath);
                      }}
                    />
                  </div>
                )}
              </div>
            </div>
          )}
        </GlassCard>

        {/* RIGHT PANE: Focused Single-File Inspector (Only 2 Tabs: 文件结构 | 改前体检) */}
        <GlassCard className="lg:col-span-5 flex flex-col min-h-0 overflow-hidden">
          <div className="shrink-0 px-4 py-3 border-b border-[var(--border-subtle)] space-y-2">
            <div className="flex items-center justify-between gap-2">
              <div className="min-w-0 flex items-center gap-2">
                <Code2 className="w-4 h-4 text-[var(--accent-primary)] shrink-0" />
                <span className="text-[13.5px] font-semibold font-code truncate" title={fileDetail?.path}>
                  {fileDetail ? fileDetail.path : '选择文件查看结构与影响'}
                </span>
              </div>
              {fileDetail && (
                <button
                  type="button"
                  onClick={() => onOpenFileHistory(fileDetail.path)}
                  className="shrink-0 text-[12px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] flex items-center gap-1 transition-colors cursor-pointer"
                >
                  <History className="w-3.5 h-3.5" />
                  历史
                </button>
              )}
            </div>

            {fileDetail && (
              <div className="flex items-center justify-between gap-2 flex-wrap">
                {/* Pure typographic metadata (no pill clutter) */}
                <span className="text-[12px] font-mono-num text-[var(--text-muted)]">
                  {fileDetail.language} · {fileDetail.lines} 行 · {fileDetail.symbols.length} 符号 · 被引{' '}
                  {fileDetail.imported_by.length}
                </span>
                <SegmentedTabs
                  value={inspectorTab}
                  onChange={setInspectorTab}
                  items={[
                    { id: 'structure', label: '文件结构' },
                    { id: 'impact', label: '改前体检' },
                  ]}
                />
              </div>
            )}
          </div>

          <div className="flex-1 min-h-0 overflow-y-auto p-4 space-y-5">
            {loadingFileDetail ? (
              <div className="space-y-3">
                <div className="h-10 rounded-lg shimmer-skeleton" />
                <div className="h-24 rounded-lg shimmer-skeleton" />
                <div className="h-24 rounded-lg shimmer-skeleton" />
              </div>
            ) : !fileDetail ? (
              <div className="h-full flex flex-col items-center justify-center text-center text-[13px] text-[var(--text-muted)] py-12">
                <FileCode2 className="w-7 h-7 opacity-40 mb-2" />
                在左侧展开模块、选择枢纽或检索代码，在此查看符号与改前风险
              </div>
            ) : inspectorTab === 'impact' ? (
              <CodeIntelligenceWorkbench
                workspaceId={workspaceId}
                mode="impact"
                selectedFilePath={selectedFilePath}
                fileDetail={fileDetail}
                initialQuery={searchQuery}
                onSelectFile={onSelectFile}
                onConstraintChanged={() => onSelectFile(fileDetail.path)}
              />
            ) : (
              <>
                {staleConstraintCount > 0 && (
                  <div className="px-3 py-2 rounded-lg bg-amber-500/10 border border-amber-500/30 text-[12px] text-amber-400 flex items-center gap-1.5">
                    <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
                    当前文件有 {staleConstraintCount} 条红线约束已漂移，修改前请先复核
                  </div>
                )}

                {/* AST Symbols: Top 8 by default, borderless 1px rows */}
                <section className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <h3 className="text-[13px] font-semibold text-[var(--text-main)]">
                      符号结构 <span className="font-mono-num font-normal text-[var(--text-muted)]">({fileDetail.symbols.length})</span>
                    </h3>
                    {fileDetail.symbols.length > 8 && (
                      <input
                        value={symbolFilter}
                        onChange={(e) => setSymbolFilter(e.target.value)}
                        placeholder="过滤符号..."
                        className="w-32 px-2 py-0.5 rounded-md bg-[var(--bg-base)]/60 border border-[var(--border-subtle)] text-[12px] font-code text-[var(--text-main)] outline-none focus:border-[var(--accent-border)]"
                      />
                    )}
                  </div>

                  {filteredSymbols.length === 0 ? (
                    <div className="text-[12.5px] text-[var(--text-muted)]">无匹配符号</div>
                  ) : (
                    <>
                      <div className="divide-y divide-[var(--border-subtle)]/55 border-y border-[var(--border-subtle)]/70">
                        {(showAllSymbols ? filteredSymbols : filteredSymbols.slice(0, 8)).map((sym, idx) => (
                          <div key={`${sym.name}-${sym.line}-${idx}`} className="py-2 space-y-0.5">
                            <div className="flex items-baseline justify-between gap-2">
                              <div className="min-w-0 flex items-baseline gap-2">
                                <span className="font-code text-[12px] text-[var(--text-muted)] shrink-0">
                                  {sym.kind}
                                </span>
                                <span className="font-code text-[13px] font-medium text-[var(--text-main)] truncate">
                                  {sym.name}
                                </span>
                              </div>
                              <span className="font-mono-num text-[12px] text-[var(--text-muted)] shrink-0">
                                L{sym.line}
                                {sym.end_line > sym.line ? `–${sym.end_line}` : ''}
                              </span>
                            </div>
                            {sym.signature && sym.signature !== sym.name && (
                              <div className="font-code text-[12px] text-[var(--text-muted)] truncate" title={sym.signature}>
                                {sym.signature}
                              </div>
                            )}
                          </div>
                        ))}
                      </div>
                      {filteredSymbols.length > 8 && (
                        <button
                          type="button"
                          onClick={() => setShowAllSymbols((v) => !v)}
                          className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                        >
                          {showAllSymbols ? '收起符号列表' : `展开全部 ${filteredSymbols.length} 个符号`}
                        </button>
                      )}
                    </>
                  )}
                </section>

                {/* Upstream Callers: Aligned single-column list (replaces jagged pills) */}
                <section className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <h3 className="text-[13px] font-semibold text-[var(--text-main)]">
                      被引用 <span className="font-mono-num font-normal text-[var(--text-muted)]">({incomingEdges.length})</span>
                    </h3>
                    {incomingEdges.length > 0 && (
                      <button
                        type="button"
                        onClick={() => setInspectorTab('impact')}
                        className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                      >
                        深度体检 →
                      </button>
                    )}
                  </div>
                  {incomingEdges.length === 0 ? (
                    <div className="text-[12.5px] text-[var(--text-muted)]">暂无其他文件直接引用</div>
                  ) : (
                    <>
                      <div className="divide-y divide-[var(--border-subtle)]/55 border-y border-[var(--border-subtle)]/70">
                        {(showAllCallers ? incomingEdges : incomingEdges.slice(0, 6)).map((edge) => (
                          <button
                            key={edge.path}
                            type="button"
                            onClick={() => onSelectFile(edge.path)}
                            className="w-full py-2 text-left hover:bg-[var(--bg-hover)]/60 transition-colors flex items-baseline justify-between gap-3 cursor-pointer"
                          >
                            <span className="font-code text-[12.5px] text-[var(--text-main)] truncate">
                              {edge.path}
                            </span>
                            <span className="font-mono-num text-[12px] text-[var(--text-muted)] shrink-0">
                              {formatEvidence(edge.kinds)}
                              {edge.confidence ? ` ${Math.round(edge.confidence * 100)}%` : ''}
                            </span>
                          </button>
                        ))}
                      </div>
                      {incomingEdges.length > 6 && (
                        <button
                          type="button"
                          onClick={() => setShowAllCallers((v) => !v)}
                          className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                        >
                          {showAllCallers ? '收起' : `查看其余 ${incomingEdges.length - 6} 个引用`}
                        </button>
                      )}
                    </>
                  )}
                </section>

                {/* Outgoing Dependencies: Aligned single-column list */}
                <section className="space-y-2">
                  <h3 className="text-[13px] font-semibold text-[var(--text-main)]">
                    依赖文件 <span className="font-mono-num font-normal text-[var(--text-muted)]">({outgoingEdges.length})</span>
                  </h3>
                  {outgoingEdges.length === 0 ? (
                    <div className="text-[12.5px] text-[var(--text-muted)]">无仓库内文件依赖</div>
                  ) : (
                    <>
                      <div className="divide-y divide-[var(--border-subtle)]/55 border-y border-[var(--border-subtle)]/70">
                        {(showAllImports ? outgoingEdges : outgoingEdges.slice(0, 6)).map((edge) => (
                          <button
                            key={edge.path}
                            type="button"
                            onClick={() => onSelectFile(edge.path)}
                            className="w-full py-2 text-left hover:bg-[var(--bg-hover)]/60 transition-colors flex items-baseline justify-between gap-3 cursor-pointer"
                          >
                            <span className="font-code text-[12.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] truncate">
                              {edge.path}
                            </span>
                            <span className="font-mono-num text-[12px] text-[var(--text-muted)] shrink-0">
                              {formatEvidence(edge.kinds)}
                              {edge.confidence ? ` ${Math.round(edge.confidence * 100)}%` : ''}
                            </span>
                          </button>
                        ))}
                      </div>
                      {outgoingEdges.length > 6 && (
                        <button
                          type="button"
                          onClick={() => setShowAllImports((v) => !v)}
                          className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                        >
                          {showAllImports ? '收起' : `查看其余 ${outgoingEdges.length - 6} 个依赖`}
                        </button>
                      )}
                    </>
                  )}
                </section>

                {/* Redline Constraints */}
                <ConstraintListPanel
                  workspaceId={workspaceId}
                  target={fileDetail.path}
                  targetType="file"
                  constraints={fileDetail.constraints ?? []}
                  onChanged={() => onSelectFile(fileDetail.path)}
                />
              </>
            )}
          </div>
        </GlassCard>
      </div>
    </div>
  );
}
