import { ContextPickerPill, TopbarButton, TopbarSlot, UnderlineTabs } from '../components/WorkbenchChrome';
import { useI18n } from '../lib/i18n';
import { AnimatedNumber, SlidingPill } from '../components/MotionCraft';
import { useEffect, useMemo, useState } from 'react';
import {
  CheckCircle2,
  Edit3,
  FileJson,
  Layers,
  Loader2,
  Play,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Table2,
  XCircle,
} from 'lucide-react';
import {
  api,
  type SearchEngine,
  type SearchIndexInfo,
  type SearchMappingResult,
  type SearchQueryResult,
  type SearchTestResult,
  type SSHHost,
} from '../lib/api';
import { LRUCache } from '../lib/lru';
import { readStorage, readStorageString, writeStorage, writeStorageString } from '../lib/persist';
import { type AssetSwitcherItem, type AssetSwitcherTag } from '../components/AssetSwitcherBar';
import {
  AetherSelect,
  AetherSwitch,
  CenterModal,
  CollapsibleSection,
  ConfirmAction,
  FormField,
  FormSection,
  GlassCard,
  PaginationBar,
  PrimaryButton,
  SecondaryButton,
  useToast,
} from '../components/Primitives';
import { RecordDetailModal } from '../components/RecordDetailModal';
import { SearchIndexPicker } from '../components/ResourcePickers';
import { QuickSSHModal } from '../components/QuickSSHModal';

interface EngineForm {
  id: string;
  alias: string;
  kind: 'elasticsearch' | 'solr';
  endpoint: string;
  auth_type: 'none' | 'basic' | 'apikey' | 'bearer';
  username: string;
  secret: string;
  tls_skip_verify: boolean;
  tunnel_host_id: string;
  proxy_url: string;
  default_index: string;
  allowed_indices: string;
  masked_fields: string;
  timeout_ms: number;
  max_rows: number;
  note: string;
}

const emptyForm = (): EngineForm => ({
  id: '',
  alias: '',
  kind: 'elasticsearch',
  endpoint: 'http://127.0.0.1:9200',
  auth_type: 'none',
  username: '',
  secret: '',
  tls_skip_verify: false,
  tunnel_host_id: '',
  proxy_url: '',
  default_index: '',
  allowed_indices: '',
  masked_fields: 'phone,mobile,id_card,email',
  timeout_ms: 5000,
  max_rows: 30,
  note: '',
});

const searchPreviewCache = new LRUCache<string, { result: SearchQueryResult; page: number; size: number; cachedAt: number }>(60);

export function SearchPage() {
  const { tx } = useI18n();
  const toast = useToast();
  const [engines, setEngines] = useState<SearchEngine[]>([]);
  const [servers, setServers] = useState<SSHHost[]>([]);
  const [selectedId, setSelectedId] = useState(() => readStorageString('dgb:search:activeId', ''));
  const [pinnedEngineIds, setPinnedEngineIds] = useState<string[]>(() => readStorage<string[]>('dgb:search:pinnedIds', []));
  const [subTab, setSubTab] = useState<'query' | 'mapping'>('query');

  const togglePinEngine = (id: string) => {
    setPinnedEngineIds((prev) => {
      const next = prev.includes(id) ? prev.filter((x) => x !== id) : [id, ...prev];
      writeStorage('dgb:search:pinnedIds', next);
      return next;
    });
  };

  const [indices, setIndices] = useState<SearchIndexInfo[]>([]);
  const [indexFilter, setIndexFilter] = useState('');
  const [selectedIndex, setSelectedIndex] = useState('');
  const [loadingIndices, setLoadingIndices] = useState(false);

  const [mapping, setMapping] = useState<SearchMappingResult | null>(null);
  const [fieldFilter, setFieldFilter] = useState('');
  const [loadingMapping, setLoadingMapping] = useState(false);

  // Query workbench state
  const [queryText, setQueryText] = useState('');
  const [solrFilter, setSolrFilter] = useState('');
  const [fieldsCsv, setFieldsCsv] = useState('');
  const [sortExpr, setSortExpr] = useState('');
  const [page, setPage] = useState(1);
  const [sizeVal, setSizeVal] = useState(20);
  const [queryResult, setQueryResult] = useState<SearchQueryResult | null>(null);
  const [resultFromCache, setResultFromCache] = useState(false);
  const [detailIdx, setDetailIdx] = useState<number | null>(null);
  const [viewMode, setViewMode] = useState<'table' | 'json'>('table');
  const [running, setRunning] = useState(false);

  // Drawer form state
  const [showDrawer, setShowDrawer] = useState(false);
  const [form, setForm] = useState<EngineForm>(emptyForm());
  const [testRes, setTestRes] = useState<SearchTestResult | null>(null);
  const [testing, setTesting] = useState(false);
  const [saving, setSaving] = useState(false);
  const [quickSSHOpen, setQuickSSHOpen] = useState(false);

  const selected = useMemo(() => engines.find((e) => e.id === selectedId) ?? engines[0] ?? null, [engines, selectedId]);

  const loadEngines = async () => {
    try {
      const [list, sshList] = await Promise.all([api.listSearchEngines(), api.listAllServers()]);
      setEngines(list);
      setServers(sshList);
      if (list.length > 0 && (!selectedId || !list.some((x) => x.id === selectedId))) {
        setSelectedId(list[0].id);
      }
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  useEffect(() => {
    loadEngines();
  }, []);

  const loadIndices = async (eng: SearchEngine) => {
    setLoadingIndices(true);
    setIndices([]);
    setMapping(null);
    setQueryResult(null);
    try {
      const list = await api.searchListIndices(eng.id);
      setIndices(list);
      const preferred =
        eng.default_index && list.some((i) => i.name === eng.default_index)
          ? eng.default_index
          : list[0]?.name || eng.default_index || '';
      setSelectedIndex(preferred);
      setQueryText(eng.kind === 'solr' ? '*:*' : '{\n  "query": { "match_all": {} }\n}');
    } catch (e: any) {
      toast(`加载索引列表失败: ${e.message}`, 'err');
      if (eng.default_index) setSelectedIndex(eng.default_index);
    } finally {
      setLoadingIndices(false);
    }
  };

  useEffect(() => {
    if (selected) {
      writeStorageString('dgb:search:activeId', selected.id);
      loadIndices(selected);
    }
  }, [selected?.id]);

  const loadMapping = async (engId: string, idx: string) => {
    if (!engId || !idx) return;
    setLoadingMapping(true);
    try {
      const mp = await api.searchGetMapping(engId, idx);
      setMapping(mp);
    } catch (e: any) {
      toast(`读取字段结构失败: ${e.message}`, 'err');
    } finally {
      setLoadingMapping(false);
    }
  };

  useEffect(() => {
    if (selected && selectedIndex && subTab === 'mapping') {
      loadMapping(selected.id, selectedIndex);
    }
  }, [selected?.id, selectedIndex, subTab]);

  const runQuery = async (targetPage = 1, targetSize = sizeVal, targetIndex = selectedIndex) => {
    if (!selected || !targetIndex) {
      toast('请先选择目标索引 / Core', 'err');
      return;
    }
    const safePage = Math.max(1, targetPage);
    setRunning(true);
    try {
      const res = await api.searchQuery(selected.id, {
        index: targetIndex,
        query: queryText,
        filter: selected.kind === 'solr' ? solrFilter : undefined,
        fields: fieldsCsv || undefined,
        sort: selected.kind === 'solr' ? sortExpr || undefined : undefined,
        from: (safePage - 1) * targetSize,
        size: targetSize,
      });
      setPage(safePage);
      setSizeVal(targetSize);
      setDetailIdx(null);
      setQueryResult(res);
      setResultFromCache(false);
      if (safePage === 1) {
        searchPreviewCache.set(`${selected.id}::${targetIndex}`, {
          result: res,
          page: safePage,
          size: targetSize,
          cachedAt: Date.now(),
        });
      }
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setRunning(false);
    }
  };

  const openCreate = () => {
    setForm(emptyForm());
    setTestRes(null);
    setShowDrawer(true);
  };

  const openEdit = (eng: SearchEngine) => {
    setForm({
      id: eng.id,
      alias: eng.alias,
      kind: eng.kind,
      endpoint: eng.endpoint,
      auth_type: eng.auth_type,
      username: eng.username,
      secret: '',
      tls_skip_verify: eng.tls_skip_verify,
      tunnel_host_id: eng.tunnel_host_id,
      proxy_url: eng.proxy_url,
      default_index: eng.default_index,
      allowed_indices: (eng.allowed_indices ?? []).join(', '),
      masked_fields: (eng.masked_fields ?? []).join(', '),
      timeout_ms: eng.timeout_ms || 5000,
      max_rows: eng.max_rows || 30,
      note: eng.note || '',
    });
    setTestRes(null);
    setShowDrawer(true);
  };

  const buildPayload = (): Partial<SearchEngine> => ({
    id: form.id || undefined,
    alias: form.alias.trim(),
    kind: form.kind,
    endpoint: form.endpoint.trim(),
    auth_type: form.auth_type,
    username: form.username.trim(),
    secret: form.secret,
    tls_skip_verify: form.tls_skip_verify,
    tunnel_host_id: form.tunnel_host_id,
    proxy_url: form.proxy_url.trim(),
    default_index: form.default_index.trim(),
    allowed_indices: form.allowed_indices.split(',').map((s) => s.trim()).filter(Boolean),
    masked_fields: form.masked_fields.split(',').map((s) => s.trim()).filter(Boolean),
    timeout_ms: Number(form.timeout_ms) || 5000,
    max_rows: Number(form.max_rows) || 30,
    note: form.note.trim(),
  });

  const handleTest = async () => {
    setTesting(true);
    setTestRes(null);
    try {
      const r = await api.testUnsavedSearchEngine(buildPayload());
      setTestRes(r);
    } catch (e: any) {
      setTestRes({ ok: false, latency_ms: 0, error: e.message });
    } finally {
      setTesting(false);
    }
  };

  const handleSave = async () => {
    if (!form.alias.trim() || !form.endpoint.trim()) {
      toast('请填写别名和集群地址', 'err');
      return;
    }
    setSaving(true);
    try {
      const payload = buildPayload();
      const saved = form.id
        ? await api.updateSearchEngine(form.id, payload)
        : await api.createSearchEngine(payload);
      toast(form.id ? '检索集群已更新' : '检索集群已加入公共池');
      setShowDrawer(false);
      await loadEngines();
      setSelectedId(saved.id);
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setSaving(false);
    }
  };

  const filteredIndices = useMemo(() => {
    const q = indexFilter.trim().toLowerCase();
    if (!q) return indices;
    return indices.filter((i) => i.name.toLowerCase().includes(q));
  }, [indices, indexFilter]);

  const filteredFields = useMemo(() => {
    const fields = mapping?.fields ?? [];
    const q = fieldFilter.trim().toLowerCase();
    if (!q) return fields;
    return fields.filter((f) => f.name.toLowerCase().includes(q) || f.type.toLowerCase().includes(q));
  }, [mapping, fieldFilter]);

  const tableCols = useMemo(() => {
    if (!queryResult?.hits?.length) return [];
    const keys = new Set<string>();
    for (const h of queryResult.hits.slice(0, 10)) {
      Object.keys(h).forEach((k) => keys.add(k));
    }
    return Array.from(keys).slice(0, 12);
  }, [queryResult]);

  const switcherItems = useMemo<AssetSwitcherItem[]>(
    () =>
      engines.map((eng) => {
        const isSolr = eng.kind === 'solr';
        const tags: AssetSwitcherTag[] = [];
        if (eng.tunnel_host_id) tags.push({ label: '跳板', tone: 'indigo' });
        if (eng.proxy_url) tags.push({ label: '代理', tone: 'amber' });
        return {
          id: eng.id,
          label: eng.alias,
          subtitle: eng.endpoint,
          badge: isSolr ? 'SOLR' : 'ES',
          dotClass: isSolr ? 'bg-amber-400' : 'bg-violet-400',
          activeClass: 'border-violet-500/45 bg-violet-500/12',
          tags,
          note: eng.note,
        };
      }),
    [engines]
  );

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden">
      <TopbarSlot
        context={
          switcherItems.length > 0 ? (
            <>
              <ContextPickerPill
                items={switcherItems}
                activeId={selected?.id ?? ''}
                onSelect={setSelectedId}
                onAdd={openCreate}
                addLabel={tx('新增检索集群', 'Add Search Cluster')}
                searchPlaceholder={tx('搜索检索集群名称、地址或备注...', 'Filter clusters by alias, host, or note...')}
                pinnedIds={pinnedEngineIds}
                onTogglePin={togglePinEngine}
              />
              {selected && (
                <UnderlineTabs
                  value={subTab}
                  onChange={setSubTab}
                  items={[
                    { id: 'query', label: tx('检索工作台', 'Query Studio'), icon: <Search className="w-3.5 h-3.5" /> },
                    { id: 'mapping', label: tx('字段结构', 'Mapping'), icon: <Layers className="w-3.5 h-3.5" /> },
                  ]}
                />
              )}
            </>
          ) : null
        }
        actions={
          <>
            {selected && (
              <>
                <TopbarButton onClick={() => loadIndices(selected)} title={tx('刷新索引列表', 'Refresh indices')}>
                  <RefreshCw className={`w-3.5 h-3.5 ${loadingIndices ? 'animate-spin' : ''}`} />
                </TopbarButton>
                <TopbarButton onClick={() => openEdit(selected)} title={tx('编辑集群配置', 'Edit cluster')}>
                  <Edit3 className="w-3.5 h-3.5" />
                </TopbarButton>
                <ConfirmAction
                  className="h-[30px] w-[30px] inline-flex items-center justify-center border border-[var(--border-subtle)] hover:border-rose-500/40 bg-[var(--bg-surface-solid)]/85"
                  onConfirm={async () => {
                    await api.deleteSearchEngine(selected.id);
                    toast(tx('已删除检索集群', 'Search cluster deleted'));
                    await loadEngines();
                  }}
                />
              </>
            )}
            <TopbarButton primary onClick={openCreate} title={tx('新增检索集群', 'Add search cluster')}>
              <Plus className="w-3.5 h-3.5" />
              <span>{tx('新增集群', 'Add Cluster')}</span>
            </TopbarButton>
          </>
        }
      />

      {!selected ? (
        <GlassCard className="p-12 text-center space-y-4">
          <div className="w-12 h-12 rounded-2xl bg-violet-500/12 border border-violet-500/25 flex items-center justify-center mx-auto text-violet-400">
            <Search className="w-6 h-6" />
          </div>
          <div>
            <div className="text-[16px] font-semibold">暂无检索集群</div>
          </div>
          <PrimaryButton onClick={openCreate}>
            <Plus className="w-4 h-4" /> 新增集群
          </PrimaryButton>
        </GlassCard>
      ) : (
        <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-4 overflow-hidden">
          {/* Left: Indices / Cores Browser (Exact flex-1 height locked to viewport bottom) */}
          <GlassCard className="lg:col-span-3 p-4 flex flex-col h-full min-h-0 overflow-hidden">
            <div className="flex items-center justify-between mb-3 shrink-0">
              <div className="text-[13px] font-semibold flex items-center gap-1.5">
                <Layers className="w-4 h-4 text-violet-400" />
                {selected.kind === 'solr' ? 'Cores / Collections' : '索引目录'}
                <span className="text-[11.5px] font-mono-num text-[var(--text-muted)]">({indices.length})</span>
              </div>
              <span className="text-[11.5px] font-mono-num text-emerald-400 flex items-center gap-1">
                <ShieldCheck className="w-3.5 h-3.5" /> 只读
              </span>
            </div>

            <div className="flex items-center gap-2 px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] mb-3 shrink-0">
              <Search className="w-3.5 h-3.5 text-[var(--text-muted)]" />
              <input
                value={indexFilter}
                onChange={(e) => setIndexFilter(e.target.value)}
                placeholder="筛选索引或 Core..."
                className="flex-1 bg-transparent text-[13px] outline-none placeholder:text-[var(--text-muted)]"
              />
            </div>

            <div className="flex-1 overflow-y-auto divide-y divide-[var(--border-subtle)]/55 pr-1 min-h-0">
              {loadingIndices ? (
                <div className="py-8 text-center text-[12.5px] text-[var(--text-muted)]">加载中...</div>
              ) : filteredIndices.length === 0 ? (
                <div className="py-8 text-center text-[12.5px] text-[var(--text-muted)]">
                  未发现索引，可在右侧手动输入索引名查询
                </div>
              ) : (
                filteredIndices.map((idx) => {
                  const active = selectedIndex === idx.name;
                  return (
                    <button
                      key={idx.name}
                      type="button"
                      onClick={() => {
                        setSelectedIndex(idx.name);
                        setDetailIdx(null);
                        if (subTab === 'query') {
                          const cached = searchPreviewCache.get(`${selected.id}::${idx.name}`);
                          if (cached) {
                            setPage(cached.page);
                            setSizeVal(cached.size);
                            setQueryResult(cached.result);
                            setResultFromCache(true);
                          } else {
                            setPage(1);
                            runQuery(1, sizeVal, idx.name);
                          }
                        } else if (queryResult && queryResult.index !== idx.name) {
                          setQueryResult(null);
                          setResultFromCache(false);
                        }
                      }}
                      onDoubleClick={() => {
                        setSelectedIndex(idx.name);
                        setSubTab('query');
                        runQuery(1, sizeVal, idx.name);
                      }}
                      title="单击预览（已查索引走缓存秒开），双击强制刷新"
                      className={`w-full text-left px-2.5 py-2 transition-colors cursor-pointer ${
                        active
                          ? 'bg-violet-500/12 text-[var(--text-main)]'
                          : 'hover:bg-[var(--bg-hover)] text-[var(--text-sub)]'
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[13px] font-mono-num font-medium truncate">{idx.name}</span>
                        {idx.health && (
                          <span
                            className={`w-2 h-2 rounded-full shrink-0 ${
                              idx.health === 'green' ? 'bg-emerald-400' : idx.health === 'yellow' ? 'bg-amber-400' : 'bg-rose-400'
                            }`}
                          />
                        )}
                      </div>
                      <div className="text-[12px] font-mono-num text-[var(--text-muted)] mt-0.5 flex items-center justify-between">
                        <span>{idx.docs_count.toLocaleString()} docs</span>
                        <span>{idx.store_size || '—'}</span>
                      </div>
                    </button>
                  );
                })
              )}
            </div>
          </GlassCard>

          {/* Right: Query & Mapping Workbench (Exact flex-1 height with pinned pagination footer) */}
          <GlassCard className="lg:col-span-9 p-4 flex flex-col gap-3 h-full min-h-0 overflow-hidden">
            <div className="flex items-center justify-between gap-3 flex-wrap shrink-0">
              <div className="flex items-center gap-2.5">
                <span className="text-[12px] font-medium text-[var(--text-muted)]">目标索引</span>
                <input
                  value={selectedIndex}
                  onChange={(e) => setSelectedIndex(e.target.value)}
                  placeholder={selected.kind === 'solr' ? '输入 Core / Collection' : '输入索引名或通配符'}
                  className="px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] w-56 outline-none focus:border-violet-400"
                />
              </div>

              {subTab === 'query' && (
                <div className="flex items-center gap-2">
                  <div className="inline-flex items-center p-0.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-subtle)] text-[12px]">
                    <button
                      type="button"
                      onClick={() => setViewMode('table')}
                      className={`relative px-2.5 py-1 rounded-lg font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer ${
                        viewMode === 'table' ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                      }`}
                    >
                      {viewMode === 'table' && (
                        <SlidingPill layoutId="search-view-mode-pill" className="bg-[var(--bg-surface-solid)] shadow-xs !rounded-lg" />
                      )}
                      <Table2 className="relative z-10 w-3.5 h-3.5" />
                      <span className="relative z-10">表格</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => setViewMode('json')}
                      className={`relative px-2.5 py-1 rounded-lg font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer ${
                        viewMode === 'json' ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                      }`}
                    >
                      {viewMode === 'json' && (
                        <SlidingPill layoutId="search-view-mode-pill" className="bg-[var(--bg-surface-solid)] shadow-xs !rounded-lg" />
                      )}
                      <FileJson className="relative z-10 w-3.5 h-3.5" />
                      <span className="relative z-10">JSON</span>
                    </button>
                  </div>
                  <PrimaryButton disabled={running} onClick={() => runQuery(1, sizeVal)} className="min-w-[88px] justify-center">
                    {running ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Play className="w-3.5 h-3.5" />}
                    {running ? '查询中' : '查询'}
                  </PrimaryButton>
                </div>
              )}
            </div>

            {subTab === 'query' ? (
              <div className="flex-1 flex flex-col gap-2.5 min-h-0 overflow-hidden">
                {selected.kind === 'solr' ? (
                  <div className="grid grid-cols-1 md:grid-cols-12 gap-2.5 shrink-0">
                    <div className="md:col-span-5">
                      <label className="block text-[11.5px] text-[var(--text-muted)] mb-1">查询条件 (q · Enter 执行)</label>
                      <input
                        value={queryText}
                        onChange={(e) => setQueryText(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && runQuery(1, sizeVal)}
                        placeholder="*:*"
                        className="w-full px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none focus:border-violet-400"
                      />
                    </div>
                    <div className="md:col-span-3">
                      <label className="block text-[11.5px] text-[var(--text-muted)] mb-1">过滤条件 (fq)</label>
                      <input
                        value={solrFilter}
                        onChange={(e) => setSolrFilter(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && runQuery(1, sizeVal)}
                        placeholder="status:1"
                        className="w-full px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none focus:border-violet-400"
                      />
                    </div>
                    <div className="md:col-span-2">
                      <label className="block text-[11.5px] text-[var(--text-muted)] mb-1">字段 (fl)</label>
                      <input
                        value={fieldsCsv}
                        onChange={(e) => setFieldsCsv(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && runQuery(1, sizeVal)}
                        placeholder="id,title"
                        className="w-full px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none focus:border-violet-400"
                      />
                    </div>
                    <div className="md:col-span-2">
                      <label className="block text-[11.5px] text-[var(--text-muted)] mb-1">排序 (sort)</label>
                      <input
                        value={sortExpr}
                        onChange={(e) => setSortExpr(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && runQuery(1, sizeVal)}
                        placeholder="id desc"
                        className="w-full px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[13px] outline-none focus:border-violet-400"
                      />
                    </div>
                  </div>
                ) : (
                  <div className="space-y-1.5 shrink-0">
                    <div className="flex items-center justify-between gap-2 text-[12px] text-[var(--text-muted)] flex-wrap">
                      <span>JSON DSL / 关键词 · <kbd className="px-1 py-0.5 rounded bg-[var(--bg-elevated)] font-mono-num text-[11px]">⌘Enter</kbd></span>
                      <input
                        value={fieldsCsv}
                        onChange={(e) => setFieldsCsv(e.target.value)}
                        placeholder="_source 字段（逗号分隔）"
                        className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--input-bg)] font-mono-num text-[12px] w-52 outline-none"
                      />
                    </div>
                    <textarea
                      rows={3}
                      value={queryText}
                      onChange={(e) => setQueryText(e.target.value)}
                      onKeyDown={(e) => {
                        if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                          e.preventDefault();
                          runQuery(1, sizeVal);
                        }
                      }}
                      className="w-full px-3 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] font-code text-[13.5px] leading-relaxed outline-none focus:border-violet-400 resize-y"
                    />
                  </div>
                )}

                {/* Result Header */}
                {queryResult && (
                  <div className="flex items-center justify-between gap-3 px-3 py-1.5 rounded-xl bg-[var(--bg-elevated)]/60 border border-[var(--border-subtle)] text-[12px] font-mono-num shrink-0">
                    <div className="flex items-center gap-3 flex-wrap">
                      <span>
                        命中 <strong className="text-[var(--text-main)]"><AnimatedNumber value={queryResult.total} /></strong>
                      </span>
                      <span>
                        本页 <strong><AnimatedNumber value={queryResult.returned} /></strong>
                      </span>
                      <span>
                        <strong><AnimatedNumber value={queryResult.duration_ms} />ms</strong>
                      </span>
                      {resultFromCache && (
                        <span className="px-1.5 py-0.5 rounded-md bg-[var(--bg-surface-solid)] border border-[var(--border-subtle)] text-[11px] font-sans text-[var(--text-sub)]">
                          缓存
                        </span>
                      )}
                      <button
                        type="button"
                        disabled={running}
                        onClick={() => runQuery(page, sizeVal, selectedIndex)}
                        title="重新查询最新数据"
                        className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[11.5px] font-sans text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer disabled:opacity-50"
                      >
                        <RefreshCw className={`w-3 h-3 ${running ? 'animate-spin text-[var(--accent-primary)]' : ''}`} />
                        刷新
                      </button>
                    </div>
                    {queryResult.masked_fields.length > 0 && (
                      <span className="text-amber-400">已脱敏: {queryResult.masked_fields.join(', ')}</span>
                    )}
                  </div>
                )}

                {/* Result Body (Independent vertical & horizontal scroll) */}
                <div className="relative flex-1 border border-[var(--border-subtle)] rounded-xl overflow-auto min-h-0">
                  {running && (
                    <div
                      aria-hidden="true"
                      className="pointer-events-none sticky top-0 left-0 right-0 h-[2px] z-20 -mb-[2px] bg-[var(--accent-primary)]/20 overflow-hidden"
                    >
                      <div className="h-full w-1/3 bg-[var(--accent-primary)] animate-pulse" />
                    </div>
                  )}
                  {!queryResult ? (
                    <div className="h-full flex items-center justify-center text-[13px] text-[var(--text-muted)] p-8">
                      点击左侧索引或「查询」预览数据
                    </div>
                  ) : viewMode === 'json' || tableCols.length === 0 ? (
                    <pre className="p-4 text-[12.5px] font-mono-num leading-relaxed whitespace-pre-wrap break-all">
                      {JSON.stringify(queryResult.hits, null, 2)}
                    </pre>
                  ) : (
                    <table className="data-grid-table w-full text-left border-collapse text-[13.5px] font-mono-num">
                      <thead className="sticky top-0 z-10 bg-[var(--bg-surface-solid)] border-b border-[var(--border-subtle)]">
                        <tr>
                          <th className="grid-idx-col px-3 py-2 font-medium text-[var(--text-muted)] w-12 text-right">#</th>
                          {tableCols.map((col) => (
                            <th key={col} className="px-3 py-2 font-medium text-[var(--text-muted)] whitespace-nowrap">
                              {col}
                            </th>
                          ))}
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--border-subtle)]/60">
                        {queryResult.hits.map((row, idx) => (
                          <tr
                            key={idx}
                            onClick={() => setDetailIdx(idx)}
                            title="点击查看完整文档详情"
                            className="hover:bg-violet-500/10 cursor-pointer transition-colors"
                          >
                            <td className="grid-idx-col px-3 py-2 text-[var(--text-muted)] text-right select-none">
                              {(page - 1) * sizeVal + idx + 1}
                            </td>
                            {tableCols.map((col) => {
                              const v = row[col];
                              return (
                                <td key={col} className="px-3 py-2 max-w-[260px] truncate text-[var(--text-sub)]">
                                  {v === undefined || v === null ? (
                                    <span className="inline-block px-1.5 py-0.5 rounded text-[10.5px] leading-none font-code italic text-[var(--text-muted)]/80 bg-[var(--bg-subtle)]/85 select-none">
                                      NULL
                                    </span>
                                  ) : v === '' ? (
                                    <span className="text-[11px] font-code text-[var(--text-muted)]/50 select-none" title="空字符串 ('')">
                                      ""
                                    </span>
                                  ) : typeof v === 'object' ? (
                                    JSON.stringify(v)
                                  ) : (
                                    String(v)
                                  )}
                                </td>
                              );
                            })}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </div>

                {/* Pinned Server-Side Pagination Bar */}
                {queryResult && queryResult.total > 0 && (
                  <PaginationBar
                    page={page}
                    pageSize={sizeVal}
                    total={queryResult.total}
                    maxWindow={10000}
                    pageSizeOptions={[20, 50, 100]}
                    loading={running}
                    onPageChange={(next) => runQuery(next, sizeVal)}
                    onPageSizeChange={(sz) => runQuery(1, sz)}
                  />
                )}
              </div>
            ) : (
              /* Mapping / Schema Tab */
              <div className="flex-1 flex flex-col gap-3 min-h-0">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--input-bg)] flex-1 max-w-sm">
                    <Search className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                    <input
                      value={fieldFilter}
                      onChange={(e) => setFieldFilter(e.target.value)}
                      placeholder="搜索字段名或类型..."
                      className="flex-1 bg-transparent text-[13px] outline-none"
                    />
                  </div>
                  <SecondaryButton onClick={() => loadMapping(selected.id, selectedIndex)}>
                    <RefreshCw className={`w-3.5 h-3.5 ${loadingMapping ? 'animate-spin' : ''}`} /> 刷新结构
                  </SecondaryButton>
                </div>

                <div className="flex-1 border border-[var(--border-subtle)] rounded-xl overflow-auto">
                  {loadingMapping ? (
                    <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">正在加载 Mapping / Schema...</div>
                  ) : filteredFields.length === 0 ? (
                    <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">暂无字段信息</div>
                  ) : (
                    <table className="data-grid-table w-full text-left border-collapse text-[13px] font-mono-num">
                      <thead className="sticky top-0 bg-[var(--bg-surface-solid)] border-b border-[var(--border-subtle)]">
                        <tr>
                          <th className="px-4 py-2.5 text-[var(--text-muted)] font-medium">字段名</th>
                          <th className="px-4 py-2.5 text-[var(--text-muted)] font-medium">类型</th>
                          <th className="px-4 py-2.5 text-[var(--text-muted)] font-medium">分词器</th>
                          <th className="px-4 py-2.5 text-[var(--text-muted)] font-medium">索引 / 存储</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--border-subtle)]/60">
                        {filteredFields.map((f) => (
                          <tr key={f.name} className="hover:bg-[var(--bg-hover)]">
                            <td className="px-4 py-2 font-medium text-[var(--text-main)]">{f.name}</td>
                            <td className="px-4 py-2">
                              <span className="px-2 py-0.5 rounded bg-violet-500/12 text-violet-400 text-[11.5px]">{f.type}</span>
                            </td>
                            <td className="px-4 py-2 text-[var(--text-muted)]">{f.analyzer || '—'}</td>
                            <td className="px-4 py-2 text-[12px] text-[var(--text-sub)]">
                              {f.indexed ? 'indexed' : 'no-index'} · {f.stored ? 'stored' : 'doc-values'}
                              {f.multi_valued ? ' · multi' : ''}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </div>
              </div>
            )}
          </GlassCard>
        </div>
      )}

      <RecordDetailModal
        open={detailIdx !== null && Boolean(queryResult?.hits?.length)}
        title={`文档详情 · ${queryResult?.index || selectedIndex}`}
        subtitle={selected ? `${selected.alias} (${selected.kind.toUpperCase()})` : undefined}
        records={queryResult?.hits ?? []}
        index={detailIdx ?? 0}
        maskedFields={queryResult?.masked_fields ?? []}
        onChangeIndex={setDetailIdx}
        onClose={() => setDetailIdx(null)}
      />

      {/* Add / Edit Search Engine Centered Modal */}
      <CenterModal
        open={showDrawer}
        title={form.id ? `编辑检索集群 · ${form.alias}` : '新增检索集群'}
        subtitle={undefined}
        size="lg"
        onClose={() => setShowDrawer(false)}
        footer={
          <div className="flex items-center justify-between gap-2">
            <SecondaryButton onClick={handleTest}>
              {testing ? '测试中...' : '测试连接'}
            </SecondaryButton>
            <div className="flex items-center gap-2">
              <SecondaryButton onClick={() => setShowDrawer(false)}>取消</SecondaryButton>
              <PrimaryButton disabled={saving} onClick={handleSave}>
                {saving ? '保存中...' : '保存配置'}
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          {testRes && (
            <div
              className={`p-3 rounded-xl border text-[13px] flex items-start gap-2.5 ${
                testRes.ok
                  ? 'border-emerald-500/35 bg-emerald-500/10 text-emerald-400'
                  : 'border-rose-500/35 bg-rose-500/10 text-rose-400'
              }`}
            >
              {testRes.ok ? <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5" /> : <XCircle className="w-4 h-4 shrink-0 mt-0.5" />}
              <div className="min-w-0">
                {testRes.ok ? (
                  <div>
                    连接成功 · {testRes.version} ({testRes.latency_ms}ms) · 发现 {testRes.index_count ?? 0} 个索引/Core
                  </div>
                ) : (
                  <div className="break-all">{testRes.error}</div>
                )}
              </div>
            </div>
          )}

          <FormSection>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField label="集群别名" required>
                <input
                  value={form.alias}
                  onChange={(e) => setForm({ ...form, alias: e.target.value })}
                  className="field-input font-mono-num"
                />
              </FormField>
              <FormField label="引擎类型" required>
                <AetherSelect
                  value={form.kind}
                  onChange={(v) =>
                    setForm((f) => ({
                      ...f,
                      kind: v as 'elasticsearch' | 'solr',
                      endpoint:
                        f.id || (f.endpoint && f.endpoint !== 'http://127.0.0.1:9200' && f.endpoint !== 'http://127.0.0.1:8983/solr')
                          ? f.endpoint
                          : v === 'solr'
                          ? 'http://127.0.0.1:8983/solr'
                          : 'http://127.0.0.1:9200',
                    }))
                  }
                  options={[
                    { value: 'elasticsearch', label: 'Elasticsearch / OpenSearch', badge: 'ES' },
                    { value: 'solr', label: 'Apache Solr', badge: 'SOLR' },
                  ]}
                />
              </FormField>
            </div>

            <FormField label="Endpoint 地址" required>
              <input
                value={form.endpoint}
                onChange={(e) => setForm({ ...form, endpoint: e.target.value })}
                placeholder={form.kind === 'solr' ? 'http://10.0.0.12:8983/solr' : 'https://10.0.0.12:9200'}
                className="field-input font-mono-num"
              />
            </FormField>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField label="鉴权方式">
                <AetherSelect
                  value={form.auth_type}
                  onChange={(v) => setForm({ ...form, auth_type: v as EngineForm['auth_type'] })}
                  options={[
                    { value: 'none', label: '无鉴权' },
                    { value: 'basic', label: 'Basic 账号密码' },
                    { value: 'apikey', label: 'ES API Key' },
                    { value: 'bearer', label: 'Bearer Token' },
                  ]}
                />
              </FormField>
              <FormField label="默认索引 / Core" hint="留空自动列出">
                <SearchIndexPicker
                  engineId={form.id || undefined}
                  value={form.default_index}
                  onChange={(v) => setForm({ ...form, default_index: v })}
                />
              </FormField>
            </div>

            {form.auth_type !== 'none' && (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                {form.auth_type === 'basic' && (
                  <FormField label="用户名">
                    <input
                      value={form.username}
                      onChange={(e) => setForm({ ...form, username: e.target.value })}
                      className="field-input font-mono-num"
                    />
                  </FormField>
                )}
                <FormField
                  label={form.auth_type === 'basic' ? '密码' : '密钥 / Token'}
                  hint={form.id ? '留空不变' : undefined}
                  className={form.auth_type === 'basic' ? '' : 'sm:col-span-2'}
                >
                  <input
                    name="dgb-search-pass"
                    type="password"
                    autoComplete="new-password"
                    value={form.secret}
                    onChange={(e) => setForm({ ...form, secret: e.target.value })}
                    className="field-input font-mono-num"
                  />
                </FormField>
              </div>
            )}
          </FormSection>

          <CollapsibleSection
            title="高级网络、索引白名单与脱敏"
            hasValue={Boolean(form.tls_skip_verify || form.tunnel_host_id || form.proxy_url || form.allowed_indices || form.masked_fields || form.note)}
            summary={
              [
                form.tls_skip_verify ? '跳过 TLS' : '',
                form.tunnel_host_id ? 'SSH 隧道' : '',
                form.allowed_indices ? '白名单' : '',
                form.note ? '含备注' : '',
              ]
                .filter(Boolean)
                .join(' · ') || '默认安全配置'
            }
          >
            <div className="flex items-center justify-between px-3.5 py-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]/60">
              <div>
                <div className="text-[12.5px] font-medium">跳过自签名 TLS 证书校验</div>
                <div className="text-[11.5px] text-[var(--text-muted)]">仅建议在内网自签 HTTPS 测试集群开启</div>
              </div>
              <AetherSwitch checked={form.tls_skip_verify} onChange={(v) => setForm({ ...form, tls_skip_verify: v })} />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField
                label="SSH 跳板隧道"
                hint={
                  <button
                    type="button"
                    onClick={() => setQuickSSHOpen(true)}
                    className="inline-flex items-center gap-0.5 text-[11.5px] font-medium text-[var(--accent-primary)] hover:underline cursor-pointer"
                  >
                    <Plus className="w-3 h-3" /> 新建跳板机
                  </button>
                }
              >
                <AetherSelect
                  value={form.tunnel_host_id}
                  onChange={(v) => setForm({ ...form, tunnel_host_id: v })}
                  options={[
                    { value: '', label: '直连' },
                    ...servers.map((h) => ({ value: h.id, label: h.alias, description: h.host })),
                  ]}
                />
              </FormField>
              <FormField label="代理地址" hint="可选">
                <input
                  value={form.proxy_url}
                  onChange={(e) => setForm({ ...form, proxy_url: e.target.value })}
                  placeholder="socks5://127.0.0.1:1080"
                  className="field-input font-mono-num"
                />
              </FormField>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField label="索引白名单" hint="通配符 · 留空不限">
                <SearchIndexPicker
                  engineId={form.id || undefined}
                  multiple
                  value={form.allowed_indices}
                  onChange={(v) => setForm({ ...form, allowed_indices: v })}
                  placeholder="books_*, articles_*"
                />
              </FormField>
              <FormField label="脱敏字段" hint="逗号分隔">
                <input
                  value={form.masked_fields}
                  onChange={(e) => setForm({ ...form, masked_fields: e.target.value })}
                  className="field-input font-mono-num"
                />
              </FormField>
            </div>

            <FormField label="检索口径备注" hint="同步给 Agent">
              <textarea
                rows={2}
                value={form.note}
                onChange={(e) => setForm({ ...form, note: e.target.value })}
                className="field-input text-[13px]"
              />
            </FormField>
          </CollapsibleSection>
        </div>
      </CenterModal>

      <QuickSSHModal
        open={quickSSHOpen}
        onClose={() => setQuickSSHOpen(false)}
        onCreated={(created) => {
          setServers((prev) => (prev.some((s) => s.id === created.id) ? prev : [...prev, created]));
          setForm((prev) => ({ ...prev, tunnel_host_id: created.id }));
        }}
      />
    </div>
  );
}
