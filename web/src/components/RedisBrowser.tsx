import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  Copy,
  Folder,
  FolderOpen,
  KeyRound,
  List,
  RefreshCw,
  Search,
  TreePine,
  X,
} from 'lucide-react';
import { api } from '../lib/api';
import { AetherSelect, GlassCard, useToast } from './Primitives';

export interface RedisKeyEntry {
  key: string;
  type: string;
  ttl_sec: number;
  size: number;
  value?: string;
}

export interface RedisKeyDetail {
  key: string;
  type: string;
  ttl_sec: number;
  size: number;
  value?: string;
  items?: string[];
  fields?: { field: string; value: string }[];
  zset_items?: { member: string; score: number }[];
  masked?: boolean;
  truncated?: boolean;
}

interface RedisBrowserCache {
  dbIndex: number;
  pattern: string;
  cursor: number;
  totalKeys: number;
  keys: RedisKeyEntry[];
  loaded: boolean;
  selectedKey: string;
  detail: RedisKeyDetail | null;
}

const redisBrowserCache = new Map<string, RedisBrowserCache>();

function getOrCreateCache(dbId: string, defaultDB: number): RedisBrowserCache {
  let c = redisBrowserCache.get(dbId);
  if (!c) {
    c = {
      dbIndex: defaultDB,
      pattern: '*',
      cursor: 0,
      totalKeys: 0,
      keys: [],
      loaded: false,
      selectedKey: '',
      detail: null,
    };
    redisBrowserCache.set(dbId, c);
  }
  return c;
}

function fmtTTL(sec: number): string {
  if (sec < 0) return '永不过期';
  if (sec < 60) return `${sec}s`;
  if (sec < 3600) return `${Math.floor(sec / 60)}m ${sec % 60}s`;
  if (sec < 86400) return `${Math.floor(sec / 3600)}h ${Math.floor((sec % 3600) / 60)}m`;
  return `${Math.floor(sec / 86400)}d ${Math.floor((sec % 86400) / 3600)}h`;
}

function typeBadgeClass(tp: string): string {
  switch (tp.toUpperCase()) {
    case 'STRING':
      return 'bg-sky-500/12 text-sky-400';
    case 'HASH':
      return 'bg-violet-500/12 text-violet-400';
    case 'LIST':
      return 'bg-emerald-500/12 text-emerald-400';
    case 'SET':
      return 'bg-amber-500/12 text-amber-400';
    case 'ZSET':
      return 'bg-rose-500/12 text-rose-400';
    default:
      return 'bg-[var(--bg-elevated)] text-[var(--text-muted)]';
  }
}

function shortType(tp: string): string {
  const u = tp.toUpperCase();
  if (u === 'STRING') return 'STR';
  return u;
}

interface TreeNode {
  name: string;
  fullPath: string;
  children: Map<string, TreeNode>;
  entry?: RedisKeyEntry;
  count: number;
}

function buildKeyTree(entries: RedisKeyEntry[]): TreeNode {
  const root: TreeNode = { name: '', fullPath: '', children: new Map(), count: 0 };
  for (const ent of entries) {
    const parts = ent.key.split(':');
    if (parts.length <= 1) {
      root.children.set(`__leaf__${ent.key}`, {
        name: ent.key,
        fullPath: ent.key,
        children: new Map(),
        entry: ent,
        count: 1,
      });
      root.count++;
      continue;
    }
    let cur = root;
    cur.count++;
    for (let i = 0; i < parts.length - 1; i++) {
      const seg = parts[i] || '(empty)';
      const folderKey = `dir:${seg}`;
      let next = cur.children.get(folderKey);
      if (!next) {
        next = {
          name: seg,
          fullPath: parts.slice(0, i + 1).join(':'),
          children: new Map(),
          count: 0,
        };
        cur.children.set(folderKey, next);
      }
      next.count++;
      cur = next;
    }
    cur.children.set(`__leaf__${ent.key}`, {
      name: parts[parts.length - 1] || ent.key,
      fullPath: ent.key,
      children: new Map(),
      entry: ent,
      count: 1,
    });
  }
  return root;
}

function tryFormatJSON(raw: string): { isJSON: boolean; formatted: string } {
  const s = raw.trim();
  if (!s || (s[0] !== '{' && s[0] !== '[')) return { isJSON: false, formatted: raw };
  try {
    return { isJSON: true, formatted: JSON.stringify(JSON.parse(s), null, 2) };
  } catch {
    return { isJSON: false, formatted: raw };
  }
}

export function RedisBrowser({
  dbId,
  defaultDBIndex = 0,
  dbKeyCounts,
}: {
  dbId: string;
  defaultDBIndex?: number;
  dbKeyCounts?: Record<string, number>;
}) {
  const toast = useToast();
  const initial = getOrCreateCache(dbId, defaultDBIndex);

  const [dbIndex, setDbIndex] = useState<number>(initial.dbIndex);
  const [pattern, setPattern] = useState<string>(initial.pattern);
  const [cursor, setCursor] = useState<number>(initial.cursor);
  const [totalKeys, setTotalKeys] = useState<number>(initial.totalKeys);
  const [keys, setKeys] = useState<RedisKeyEntry[]>(initial.keys);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  const [viewMode, setViewMode] = useState<'tree' | 'flat'>('tree');
  const [expandedDirs, setExpandedDirs] = useState<Record<string, boolean>>({});
  const [selectedKey, setSelectedKey] = useState<string>(initial.selectedKey);
  const [detail, setDetail] = useState<RedisKeyDetail | null>(initial.detail);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailErr, setDetailErr] = useState('');
  const [prettyJSON, setPrettyJSON] = useState(true);
  const [subFilter, setSubFilter] = useState('');

  const scans = useRef(0);
  const details = useRef(0);
  const dbIdRef = useRef(dbId);
  dbIdRef.current = dbId;

  // Restore cache on Redis instance switch and auto-load first batch if uncached
  useEffect(() => {
    const c = getOrCreateCache(dbId, defaultDBIndex);
    setLoading(false);
    setLoadingMore(false);
    setDetailLoading(false);
    setDbIndex(c.dbIndex);
    setPattern(c.pattern);
    setCursor(c.cursor);
    setTotalKeys(c.totalKeys);
    setKeys(c.keys);
    setSelectedKey(c.selectedKey);
    setDetail(c.detail);
    setErrMsg('');
    setDetailErr('');
    if (!c.loaded) {
      doScan(c.pattern, 0, c.dbIndex, false);
    }
    return () => {
      scans.current++;
      details.current++;
    };
  }, [dbId]);

  const doScan = async (pat: string, nextCursor: number, targetDB: number, append: boolean) => {
    const targetId = dbId;
    const seq = ++scans.current;
    const current = () => dbIdRef.current === targetId && scans.current === seq;
    const effPat = pat.trim() || '*';
    if (append) setLoadingMore(true);
    else setLoading(true);
    setErrMsg('');
    try {
      const res = await api.redisScan(targetId, effPat, nextCursor, targetDB, 60);
      if (!current()) return;
      const c = getOrCreateCache(targetId, defaultDBIndex);
      let merged: RedisKeyEntry[];
      if (append) {
        const seen = new Set(c.keys.map((k) => k.key));
        merged = [...c.keys, ...(res.keys ?? []).filter((k) => !seen.has(k.key))];
      } else {
        merged = res.keys ?? [];
      }
      c.dbIndex = res.db_index ?? targetDB;
      c.pattern = effPat;
      c.cursor = res.cursor;
      c.totalKeys = res.total_keys ?? merged.length;
      c.keys = merged;
      c.loaded = true;
      setDbIndex(c.dbIndex);
      setCursor(c.cursor);
      setTotalKeys(c.totalKeys);
      setKeys(merged);
      if (!append && merged.length > 0) {
        selectKey(merged.find((k) => k.key === c.selectedKey)?.key ?? merged[0].key, c.dbIndex);
      } else if (!append && merged.length === 0) {
        details.current++;
        setDetailLoading(false);
        c.selectedKey = '';
        c.detail = null;
        setSelectedKey('');
        setDetail(null);
      }
    } catch (e: any) {
      if (current()) setErrMsg(e.message);
    } finally {
      if (current()) {
        setLoading(false);
        setLoadingMore(false);
      }
    }
  };

  const selectKey = async (keyName: string, targetDB = dbIndex) => {
    const targetId = dbId;
    const seq = ++details.current;
    const current = () => dbIdRef.current === targetId && details.current === seq;
    setDetail(null);
    setSelectedKey(keyName);
    setDetailErr('');
    setSubFilter('');
    setDetailLoading(true);
    const c = getOrCreateCache(targetId, defaultDBIndex);
    c.detail = null;
    c.selectedKey = keyName;
    try {
      const d = await api.redisGetKey(targetId, keyName, targetDB);
      if (!current()) return;
      c.detail = d;
      setDetail(d);
    } catch (e: any) {
      if (current()) setDetailErr(e.message);
    } finally {
      if (current()) setDetailLoading(false);
    }
  };

  const handleDBChange = (nextVal: string) => {
    const nextDB = Number(nextVal);
    const c = getOrCreateCache(dbId, defaultDBIndex);
    details.current++;
    c.keys = [];
    c.cursor = 0;
    c.totalKeys = 0;
    c.loaded = false;
    setKeys([]);
    setCursor(0);
    setTotalKeys(0);
    setDetailErr('');
    setDetailLoading(false);
    c.dbIndex = nextDB;
    c.selectedKey = '';
    c.detail = null;
    setDbIndex(nextDB);
    setSelectedKey('');
    setDetail(null);
    doScan(pattern, 0, nextDB, false);
  };

  const dbOptions = useMemo(() => {
    return Array.from({ length: 16 }, (_, i) => {
      const cnt = dbKeyCounts?.[String(i)];
      return {
        value: String(i),
        label: cnt !== undefined ? `DB ${i} (${cnt.toLocaleString()})` : `DB ${i}`,
      };
    });
  }, [dbKeyCounts]);

  const treeRoot = useMemo(() => buildKeyTree(keys), [keys]);

  const toggleDir = (path: string) => {
    setExpandedDirs((prev) => ({ ...prev, [path]: !prev[path] }));
  };

  const renderTreeNodes = (node: TreeNode, depth = 0): React.ReactNode => {
    const list = Array.from(node.children.values()).sort((a, b) => {
      const aDir = !a.entry;
      const bDir = !b.entry;
      if (aDir !== bDir) return aDir ? -1 : 1;
      return a.name.localeCompare(b.name);
    });

    return list.map((child) => {
      if (!child.entry) {
        const isOpen = expandedDirs[child.fullPath] ?? depth === 0;
        return (
          <div key={child.fullPath}>
            <button
              type="button"
              onClick={() => toggleDir(child.fullPath)}
              style={{ paddingLeft: `${depth * 14 + 8}px` }}
              className="w-full py-1.5 pr-2 rounded-lg text-left flex items-center justify-between gap-2 hover:bg-[var(--bg-hover)] text-[var(--text-sub)] hover:text-[var(--text-main)] transition cursor-pointer"
            >
              <span className="flex items-center gap-1.5 min-w-0">
                {isOpen ? (
                  <ChevronDown className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                ) : (
                  <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />
                )}
                {isOpen ? (
                  <FolderOpen className="w-3.5 h-3.5 text-amber-400 shrink-0" />
                ) : (
                  <Folder className="w-3.5 h-3.5 text-amber-400/80 shrink-0" />
                )}
                <span className="text-[12.5px] font-mono-num font-medium truncate">{child.name}</span>
              </span>
              <span className="text-[11px] font-mono-num text-[var(--text-muted)] shrink-0">{child.count}</span>
            </button>
            {isOpen && renderTreeNodes(child, depth + 1)}
          </div>
        );
      }

      const ent = child.entry;
      const active = selectedKey === ent.key;
      return (
        <button
          key={ent.key}
          type="button"
          onClick={() => selectKey(ent.key)}
          style={{ paddingLeft: `${depth * 14 + 12}px` }}
          title={ent.key}
          className={`w-full py-1.5 pr-2 rounded-lg text-left flex items-center justify-between gap-2 transition cursor-pointer ${
            active
              ? 'bg-rose-500/12 text-[var(--text-main)] font-semibold'
              : 'text-[var(--text-sub)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-main)]'
          }`}
        >
          <span className="flex items-center gap-1.5 min-w-0">
            <span className={`px-1.5 py-0.2 rounded text-[10px] font-mono-num shrink-0 ${typeBadgeClass(ent.type)}`}>
              {shortType(ent.type)}
            </span>
            <span className="text-[12.5px] font-mono-num truncate">{child.name}</span>
          </span>
          <span className="text-[11px] font-mono-num text-[var(--text-muted)] shrink-0">
            {ent.ttl_sec < 0 ? '∞' : fmtTTL(ent.ttl_sec)}
          </span>
        </button>
      );
    });
  };

  const jsonView = useMemo(
    () => (detail?.type === 'STRING' && detail.value ? tryFormatJSON(detail.value) : { isJSON: false, formatted: detail?.value ?? '' }),
    [detail?.type, detail?.value]
  );

  const filteredFields = useMemo(() => {
    const list = detail?.fields ?? [];
    const q = subFilter.trim().toLowerCase();
    if (!q) return list;
    return list.filter((f) => f.field.toLowerCase().includes(q) || f.value.toLowerCase().includes(q));
  }, [detail?.fields, subFilter]);

  const filteredItems = useMemo(() => {
    const list = detail?.items ?? [];
    const q = subFilter.trim().toLowerCase();
    if (!q) return list;
    return list.filter((it) => it.toLowerCase().includes(q));
  }, [detail?.items, subFilter]);

  const filteredZSet = useMemo(() => {
    const list = detail?.zset_items ?? [];
    const q = subFilter.trim().toLowerCase();
    if (!q) return list;
    return list.filter((it) => it.member.toLowerCase().includes(q) || String(it.score).includes(q));
  }, [detail?.zset_items, subFilter]);

  return (
    <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-4 overflow-hidden">
      {/* Left Pane: DB Picker + Pattern Search + Key Tree/List + Load More */}
      <GlassCard className="lg:col-span-4 h-full min-h-0 p-3.5 flex flex-col gap-3 overflow-hidden !bg-[var(--bg-tree)]">
        <div className="flex items-center gap-2 shrink-0">
          <div className="w-32 shrink-0">
            <AetherSelect value={String(dbIndex)} onChange={handleDBChange} options={dbOptions} />
          </div>
          <div className="relative flex-1 min-w-0">
            <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              value={pattern}
              onChange={(e) => setPattern(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') doScan(pattern, 0, dbIndex, false);
              }}
              placeholder="前缀如 user:* 或 *"
              className="field-input py-1.5 pl-8 pr-7 text-[12.5px] font-mono-num"
            />
            {pattern && pattern !== '*' && (
              <button
                type="button"
                onClick={() => {
                  setPattern('*');
                  doScan('*', 0, dbIndex, false);
                }}
                className="absolute right-2 top-1/2 -translate-y-1/2 text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            )}
          </div>
          <button
            type="button"
            onClick={() => doScan(pattern, 0, dbIndex, false)}
            disabled={loading}
            className="btn-press px-3 py-1.5 rounded-xl bg-rose-500/15 border border-rose-500/35 text-rose-400 text-[12.5px] font-medium shrink-0 cursor-pointer disabled:opacity-50"
          >
            {loading ? '...' : '扫描'}
          </button>
        </div>

        <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)] shrink-0">
          <span className="font-mono-num">
            已加载 {keys.length} / 共 {totalKeys.toLocaleString()}
          </span>
          <div className="inline-flex items-center rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/60 p-0.5">
            <button
              type="button"
              onClick={() => setViewMode('tree')}
              className={`px-2 py-0.5 rounded-md text-[11.5px] flex items-center gap-1 cursor-pointer transition ${
                viewMode === 'tree' ? 'bg-[var(--bg-surface-solid)] text-[var(--text-main)] shadow-xs' : 'text-[var(--text-muted)]'
              }`}
              title="按冒号分组树形视图"
            >
              <TreePine className="w-3 h-3" /> 树形
            </button>
            <button
              type="button"
              onClick={() => setViewMode('flat')}
              className={`px-2 py-0.5 rounded-md text-[11.5px] flex items-center gap-1 cursor-pointer transition ${
                viewMode === 'flat' ? 'bg-[var(--bg-surface-solid)] text-[var(--text-main)] shadow-xs' : 'text-[var(--text-muted)]'
              }`}
              title="平铺列表视图"
            >
              <List className="w-3 h-3" /> 列表
            </button>
          </div>
        </div>

        {errMsg && (
          <div className="px-3 py-2 rounded-xl border border-rose-500/35 bg-rose-500/10 text-rose-400 text-[12px] font-mono-num shrink-0">
            {errMsg}
          </div>
        )}

        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-0.5">
          {loading && keys.length === 0 ? (
            <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">扫描中...</div>
          ) : keys.length === 0 ? (
            <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">当前条件下暂无匹配 Key</div>
          ) : viewMode === 'tree' ? (
            renderTreeNodes(treeRoot)
          ) : (
            keys.map((k) => {
              const active = selectedKey === k.key;
              return (
                <button
                  key={k.key}
                  type="button"
                  onClick={() => selectKey(k.key)}
                  title={k.key}
                  className={`w-full px-2.5 py-2 rounded-lg text-left flex items-center justify-between gap-2 transition cursor-pointer ${
                    active
                      ? 'bg-rose-500/12 text-[var(--text-main)] font-semibold'
                      : 'text-[var(--text-sub)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-main)]'
                  }`}
                >
                  <span className="flex items-center gap-2 min-w-0">
                    <span className={`px-1.5 py-0.2 rounded text-[10px] font-mono-num shrink-0 ${typeBadgeClass(k.type)}`}>
                      {shortType(k.type)}
                    </span>
                    <span className="text-[12.5px] font-mono-num truncate">{k.key}</span>
                  </span>
                  <span className="text-[11px] font-mono-num text-[var(--text-muted)] shrink-0">
                    {k.ttl_sec < 0 ? '∞' : fmtTTL(k.ttl_sec)}
                  </span>
                </button>
              );
            })
          )}
        </div>

        {cursor > 0 && (
          <button
            type="button"
            disabled={loadingMore}
            onClick={() => doScan(getOrCreateCache(dbId, defaultDBIndex).pattern, cursor, dbIndex, true)}
            className="btn-press w-full py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] font-mono-num text-[var(--text-sub)] hover:text-[var(--text-main)] shrink-0 cursor-pointer disabled:opacity-50"
          >
            {loadingMore ? '加载中...' : '加载更多 Key'}
          </button>
        )}
      </GlassCard>

      {/* Right Pane: Structured Value Inspector */}
      <GlassCard className="lg:col-span-8 h-full min-h-0 p-5 flex flex-col gap-3.5 overflow-hidden">
        {!selectedKey ? (
          <div className="flex-1 flex flex-col items-center justify-center text-[var(--text-muted)] gap-2">
            <KeyRound className="w-7 h-7 opacity-40" />
            <div className="text-[13.5px]">选择左侧 Key 查看详情</div>
          </div>
        ) : (
          <>
            {/* Key Header */}
            <div className="flex items-center justify-between gap-3 flex-wrap pb-3 border-b border-[var(--border-subtle)] shrink-0">
              <div className="flex items-center gap-2 min-w-0 flex-1">
                {detail && (
                  <span className={`px-2 py-0.5 rounded-md text-[11.5px] font-mono-num font-semibold shrink-0 ${typeBadgeClass(detail.type)}`}>
                    {detail.type}
                  </span>
                )}
                <span className="font-mono-num text-[14px] font-semibold truncate" title={selectedKey}>
                  {selectedKey}
                </span>
                <button
                  type="button"
                  onClick={() => {
                    navigator.clipboard.writeText(selectedKey).catch(() => {});
                    toast('已复制 Key');
                  }}
                  className="p-1 rounded-lg hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer shrink-0"
                  title="复制 Key"
                >
                  <Copy className="w-3.5 h-3.5" />
                </button>
              </div>
              <div className="flex items-center gap-2 shrink-0 text-[12px] font-mono-num">
                {detail && (
                  <>
                    <span className="px-2 py-1 rounded-lg bg-[var(--bg-elevated)] text-amber-400">
                      TTL: {fmtTTL(detail.ttl_sec)}
                    </span>
                    <span className="px-2 py-1 rounded-lg bg-[var(--bg-elevated)] text-[var(--text-sub)]">
                      {detail.type === 'STRING' ? `${detail.size} B` : `${detail.size} 项`}
                    </span>
                  </>
                )}
                <button
                  type="button"
                  onClick={() => selectKey(selectedKey)}
                  disabled={detailLoading}
                  className="btn-press p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
                  title="刷新该 Key"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${detailLoading ? 'animate-spin' : ''}`} />
                </button>
              </div>
            </div>

            {detailErr && (
              <div className="px-3.5 py-2.5 rounded-xl border border-rose-500/35 bg-rose-500/10 text-rose-400 text-[12.5px] font-mono-num shrink-0">
                {detailErr}
              </div>
            )}

            {detailLoading && !detail ? (
              <div className="flex-1 flex items-center justify-center text-[13px] text-[var(--text-muted)]">加载中...</div>
            ) : detail ? (
              <div className="flex-1 min-h-0 flex flex-col gap-3 overflow-hidden">
                {/* STRING */}
                {detail.type === 'STRING' && (
                  <>
                    <div className="flex items-center justify-between gap-2 shrink-0">
                      <div className="flex items-center gap-2">
                        {jsonView.isJSON && (
                          <button
                            type="button"
                            onClick={() => setPrettyJSON((v) => !v)}
                            className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] text-[12px] text-[var(--text-sub)] hover:border-[var(--border-bright)] cursor-pointer"
                          >
                            {prettyJSON ? 'JSON 已格式化' : '原始文本'}
                          </button>
                        )}
                        {detail.truncated && (
                          <span className="text-[11.5px] text-amber-400 font-mono-num">已按 64KB 截断预览</span>
                        )}
                      </div>
                      <button
                        type="button"
                        onClick={() => {
                          navigator.clipboard.writeText(prettyJSON && jsonView.isJSON ? jsonView.formatted : detail.value || '').catch(() => {});
                          toast('已复制值');
                        }}
                        className="btn-press px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] flex items-center gap-1 cursor-pointer"
                      >
                        <Copy className="w-3.5 h-3.5" /> 复制值
                      </button>
                    </div>
                    <pre className="flex-1 min-h-0 overflow-auto p-4 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/55 font-code text-[13px] leading-relaxed whitespace-pre-wrap break-all text-[var(--text-main)]">
                      {prettyJSON && jsonView.isJSON ? jsonView.formatted : detail.value || ''}
                    </pre>
                  </>
                )}

                {/* HASH */}
                {detail.type === 'HASH' && (
                  <>
                    <div className="flex items-center justify-between gap-2 shrink-0">
                      <input
                        value={subFilter}
                        onChange={(e) => setSubFilter(e.target.value)}
                        placeholder="筛选 Field 或 Value..."
                        className="field-input py-1.5 px-3 w-64 text-[12.5px] font-mono-num"
                      />
                      {detail.truncated && (
                        <span className="text-[11.5px] text-amber-400 font-mono-num">仅展示前 200 项</span>
                      )}
                    </div>
                    <div className="flex-1 min-h-0 overflow-auto rounded-xl border border-[var(--border-subtle)]">
                      <table className="data-grid-table w-full text-left border-collapse font-mono-num text-[12.5px]">
                        <thead className="bg-[var(--bg-surface-solid)] text-[var(--text-muted)] sticky top-0">
                          <tr>
                            <th className="py-2 px-3 border-b border-[var(--border-subtle)] w-1/3">Field</th>
                            <th className="py-2 px-3 border-b border-[var(--border-subtle)]">Value</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border-subtle)]">
                          {filteredFields.map((f) => (
                            <tr key={f.field} className="hover:bg-[var(--bg-hover)]/60">
                              <td className="py-2 px-3 font-medium text-[var(--accent-cyan)] align-top break-all">{f.field}</td>
                              <td className="py-2 px-3 break-all whitespace-pre-wrap">{f.value}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </>
                )}

                {/* LIST / SET */}
                {(detail.type === 'LIST' || detail.type === 'SET') && (
                  <>
                    <div className="flex items-center justify-between gap-2 shrink-0">
                      <input
                        value={subFilter}
                        onChange={(e) => setSubFilter(e.target.value)}
                        placeholder="筛选元素..."
                        className="field-input py-1.5 px-3 w-64 text-[12.5px] font-mono-num"
                      />
                      {detail.truncated && (
                        <span className="text-[11.5px] text-amber-400 font-mono-num">仅展示前 200 项</span>
                      )}
                    </div>
                    <div className="flex-1 min-h-0 overflow-auto rounded-xl border border-[var(--border-subtle)]">
                      <table className="data-grid-table w-full text-left border-collapse font-mono-num text-[12.5px]">
                        <thead className="bg-[var(--bg-surface-solid)] text-[var(--text-muted)] sticky top-0">
                          <tr>
                            <th className="py-2 px-3 border-b border-[var(--border-subtle)] w-16 text-right">#</th>
                            <th className="py-2 px-3 border-b border-[var(--border-subtle)]">Value</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border-subtle)]">
                          {filteredItems.map((it, idx) => (
                            <tr key={idx} className="hover:bg-[var(--bg-hover)]/60">
                              <td className="py-2 px-3 text-right text-[var(--text-muted)] align-top">{idx}</td>
                              <td className="py-2 px-3 break-all whitespace-pre-wrap">{it}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </>
                )}

                {/* ZSET */}
                {detail.type === 'ZSET' && (
                  <>
                    <div className="flex items-center justify-between gap-2 shrink-0">
                      <input
                        value={subFilter}
                        onChange={(e) => setSubFilter(e.target.value)}
                        placeholder="筛选 Member 或 Score..."
                        className="field-input py-1.5 px-3 w-64 text-[12.5px] font-mono-num"
                      />
                      {detail.truncated && (
                        <span className="text-[11.5px] text-amber-400 font-mono-num">仅展示前 200 项</span>
                      )}
                    </div>
                    <div className="flex-1 min-h-0 overflow-auto rounded-xl border border-[var(--border-subtle)]">
                      <table className="data-grid-table w-full text-left border-collapse font-mono-num text-[12.5px]">
                        <thead className="bg-[var(--bg-surface-solid)] text-[var(--text-muted)] sticky top-0">
                          <tr>
                            <th className="py-2 px-3 border-b border-[var(--border-subtle)]">Member</th>
                            <th className="py-2 px-3 border-b border-[var(--border-subtle)] w-32 text-right">Score</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-[var(--border-subtle)]">
                          {filteredZSet.map((it, idx) => (
                            <tr key={idx} className="hover:bg-[var(--bg-hover)]/60">
                              <td className="py-2 px-3 break-all">{it.member}</td>
                              <td className="py-2 px-3 text-right text-rose-400">{it.score}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </>
                )}
              </div>
            ) : null}
          </>
        )}
      </GlassCard>
    </div>
  );
}
