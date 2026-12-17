import { useEffect, useMemo, useState } from 'react';
import {
  ArrowUp,
  Box,
  Check,
  ChevronRight,
  Database,
  Folder,
  FolderOpen,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import { api, type DockerContainer, type RemoteFileEntry, type SearchIndexInfo } from '../lib/api';

function parseCSV(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
}

function toggleCSV(raw: string, item: string): string {
  const list = parseCSV(raw);
  const exists = list.includes(item);
  const next = exists ? list.filter((x) => x !== item) : [...list, item];
  return next.join(', ');
}

function SelectedChips({
  items,
  onRemove,
}: {
  items: string[];
  onRemove: (item: string) => void;
}) {
  if (items.length === 0) return null;
  return (
    <div className="flex flex-wrap gap-1.5 mt-1.5">
      {items.map((item) => (
        <span
          key={item}
          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-lg bg-[var(--accent-soft)] text-[var(--accent-primary)] font-code text-[12px]"
        >
          <span className="max-w-[240px] truncate">{item}</span>
          <button
            type="button"
            onClick={() => onRemove(item)}
            className="hover:opacity-75 cursor-pointer"
            title="移除"
          >
            <X className="w-3 h-3" />
          </button>
        </span>
      ))}
    </div>
  );
}

/**
 * Remote SSH/SFTP Directory Picker (supports multi-path selection + manual edit).
 */
export function RemoteDirPicker({
  serverId,
  value,
  onChange,
  allowedRoots = [],
  placeholder = '/var/log/order, /srv/app/logs',
}: {
  serverId?: string;
  value: string;
  onChange: (val: string) => void;
  allowedRoots?: string[];
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [curPath, setCurPath] = useState('');
  const [entries, setEntries] = useState<RemoteFileEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState('');
  const [filter, setFilter] = useState('');

  const selected = useMemo(() => parseCSV(value), [value]);

  const quickRoots = useMemo(() => {
    const uniq = new Set<string>();
    for (const r of allowedRoots) {
      if (r.trim()) uniq.add(r.trim());
    }
    for (const def of ['/var/log', '/srv', '/opt', '/home', '/etc', '/']) {
      uniq.add(def);
    }
    return Array.from(uniq).slice(0, 8);
  }, [allowedRoots]);

  const loadDir = async (dir: string) => {
    if (!serverId) return;
    setLoading(true);
    setErr('');
    try {
      const res = await api.serverSFTP(serverId, dir, true);
      setCurPath(res.path || dir || '/');
      setEntries(res.entries ?? []);
      setFilter('');
    } catch (e: any) {
      setErr(e?.message || '读取远程目录失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    setOpen(false);
    setEntries([]);
    setErr('');
    setCurPath('');
  }, [serverId]);

  const handleToggleOpen = () => {
    if (!open && serverId) {
      const start = selected[0] || allowedRoots[0] || '/var/log';
      setOpen(true);
      loadDir(start);
    } else {
      setOpen(false);
    }
  };

  const parentDir = () => {
    if (!curPath || curPath === '/') return '/';
    const idx = curPath.lastIndexOf('/');
    return idx <= 0 ? '/' : curPath.slice(0, idx);
  };

  const filteredEntries = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter((e) => e.name.toLowerCase().includes(q));
  }, [entries, filter]);

  return (
    <div>
      <div className="flex items-center gap-2">
        <input
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          className="field-input flex-1 font-code text-[13px]"
        />
        {serverId && (
          <button
            type="button"
            onClick={handleToggleOpen}
            className={`px-3 py-2 rounded-xl border text-[12.5px] font-medium flex items-center gap-1.5 shrink-0 transition cursor-pointer ${
              open
                ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
            }`}
          >
            <FolderOpen className="w-3.5 h-3.5" />
            {open ? '收起' : '浏览目录'}
          </button>
        )}
      </div>

      <SelectedChips items={selected} onRemove={(it) => onChange(toggleCSV(value, it))} />

      {open && serverId && (
        <div className="mt-2 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden">
          <div className="px-2.5 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/50 space-y-2">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 min-w-0">
                <button
                  type="button"
                  onClick={() => loadDir(parentDir())}
                  disabled={loading || curPath === '/'}
                  title="返回上级目录"
                  className="p-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] disabled:opacity-40 cursor-pointer shrink-0"
                >
                  <ArrowUp className="w-3.5 h-3.5" />
                </button>
                <span className="font-code text-[12px] text-[var(--text-main)] truncate" title={curPath}>
                  {curPath || '/'}
                </span>
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                {curPath && (
                  <button
                    type="button"
                    onClick={() => onChange(toggleCSV(value, curPath))}
                    className={`px-2 py-1 rounded-lg text-[11.5px] font-medium flex items-center gap-1 cursor-pointer transition ${
                      selected.includes(curPath)
                        ? 'bg-emerald-500/15 text-emerald-500 border border-emerald-500/35'
                        : 'bg-[var(--accent-soft)] text-[var(--accent-primary)] border border-[var(--accent-primary)]/30 hover:brightness-105'
                    }`}
                  >
                    {selected.includes(curPath) ? <Check className="w-3 h-3" /> : <Plus className="w-3 h-3" />}
                    {selected.includes(curPath) ? '已选当前' : '选当前目录'}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => loadDir(curPath || '/')}
                  title="刷新"
                  className="p-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
                </button>
              </div>
            </div>

            <div className="flex items-center gap-1.5 flex-wrap">
              {quickRoots.map((r) => (
                <button
                  key={r}
                  type="button"
                  onClick={() => loadDir(r)}
                  className={`px-2 py-0.5 rounded-md font-code text-[11px] border transition cursor-pointer ${
                    curPath === r
                      ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                      : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-muted)] hover:text-[var(--text-main)]'
                  }`}
                >
                  {r}
                </button>
              ))}
            </div>

            {entries.length > 6 && (
              <div className="relative">
                <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                  placeholder="过滤当前子目录..."
                  className="field-input w-full pl-8 pr-2.5 py-1 text-[12px]"
                />
              </div>
            )}
          </div>

          <div className="max-h-[190px] overflow-y-auto p-1.5">
            {loading ? (
              <div className="py-6 flex items-center justify-center gap-2 text-[12.5px] text-[var(--text-muted)]">
                <Loader2 className="w-3.5 h-3.5 animate-spin" /> 正在连接 SSH 读取目录...
              </div>
            ) : err ? (
              <div className="p-3 text-[12px] text-rose-400 space-y-2">
                <div className="break-all">{err}</div>
                {curPath !== '/' && (
                  <button
                    type="button"
                    onClick={() => loadDir('/')}
                    className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                  >
                    尝试跳转到根目录 /
                  </button>
                )}
              </div>
            ) : filteredEntries.length === 0 ? (
              <div className="py-5 text-center text-[12px] text-[var(--text-muted)]">无子目录</div>
            ) : (
              <div className="space-y-0.5">
                {filteredEntries.map((ent) => {
                  const isSel = selected.includes(ent.path);
                  return (
                    <div
                      key={ent.path}
                      className="flex items-center justify-between gap-2 px-2 py-1.5 rounded-lg hover:bg-[var(--bg-hover)] transition group"
                    >
                      <button
                        type="button"
                        onClick={() => loadDir(ent.path)}
                        className="flex items-center gap-2 min-w-0 flex-1 text-left cursor-pointer"
                        title={`进入 ${ent.path}`}
                      >
                        <Folder className="w-3.5 h-3.5 text-amber-400 shrink-0" />
                        <span className="font-code text-[12.5px] text-[var(--text-main)] truncate">{ent.name}</span>
                        <ChevronRight className="w-3 h-3 text-[var(--text-muted)] opacity-0 group-hover:opacity-100 transition shrink-0" />
                      </button>
                      <button
                        type="button"
                        onClick={() => onChange(toggleCSV(value, ent.path))}
                        className={`px-2 py-0.5 rounded-md text-[11px] font-medium shrink-0 cursor-pointer transition ${
                          isSel
                            ? 'bg-emerald-500/15 text-emerald-500'
                            : 'border border-[var(--border-subtle)] text-[var(--text-sub)] hover:border-[var(--accent-primary)] hover:text-[var(--accent-primary)]'
                        }`}
                      >
                        {isSel ? '已选' : '+ 选择'}
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/**
 * Remote Docker Container Picker (powered by /api/servers/{id}/docker).
 */
export function RemoteContainerPicker({
  serverId,
  value,
  onChange,
  placeholder = 'order-api, order-worker',
}: {
  serverId?: string;
  value: string;
  onChange: (val: string) => void;
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [containers, setContainers] = useState<DockerContainer[]>([]);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState('');
  const [filter, setFilter] = useState('');

  const selected = useMemo(() => parseCSV(value), [value]);

  const loadContainers = async () => {
    if (!serverId) return;
    setLoading(true);
    setErr('');
    try {
      const list = await api.serverDocker(serverId);
      setContainers(list ?? []);
    } catch (e: any) {
      setErr(e?.message || '查询 Docker 容器失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    setOpen(false);
    setContainers([]);
    setErr('');
  }, [serverId]);

  const handleToggle = () => {
    if (!open && serverId) {
      setOpen(true);
      if (containers.length === 0) loadContainers();
    } else {
      setOpen(false);
    }
  };

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return containers;
    return containers.filter(
      (c) => c.names.toLowerCase().includes(q) || c.image.toLowerCase().includes(q)
    );
  }, [containers, filter]);

  return (
    <div>
      <div className="flex items-center gap-2">
        <input
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          className="field-input flex-1 font-code text-[13px]"
        />
        {serverId && (
          <button
            type="button"
            onClick={handleToggle}
            className={`px-3 py-2 rounded-xl border text-[12.5px] font-medium flex items-center gap-1.5 shrink-0 transition cursor-pointer ${
              open
                ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
            }`}
          >
            <Box className="w-3.5 h-3.5" />
            {open ? '收起' : '查询容器'}
          </button>
        )}
      </div>

      <SelectedChips items={selected} onRemove={(it) => onChange(toggleCSV(value, it))} />

      {open && serverId && (
        <div className="mt-2 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden">
          <div className="px-2.5 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/50 flex items-center gap-2">
            <div className="relative flex-1">
              <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                placeholder="过滤容器名或镜像..."
                className="field-input w-full pl-8 pr-2.5 py-1 text-[12px]"
              />
            </div>
            <button
              type="button"
              onClick={loadContainers}
              title="刷新容器列表"
              className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>

          <div className="max-h-[180px] overflow-y-auto p-1.5">
            {loading ? (
              <div className="py-5 flex items-center justify-center gap-2 text-[12.5px] text-[var(--text-muted)]">
                <Loader2 className="w-3.5 h-3.5 animate-spin" /> 正在查询远程 Docker 容器...
              </div>
            ) : err ? (
              <div className="p-3 text-[12px] text-rose-400 break-all">{err}</div>
            ) : filtered.length === 0 ? (
              <div className="py-5 text-center text-[12px] text-[var(--text-muted)]">未发现 Docker 容器</div>
            ) : (
              <div className="space-y-0.5">
                {filtered.map((c) => {
                  const isSel = selected.includes(c.names);
                  return (
                    <button
                      key={c.id}
                      type="button"
                      onClick={() => onChange(toggleCSV(value, c.names))}
                      className={`w-full px-2.5 py-1.5 rounded-lg text-left flex items-center justify-between gap-2 transition cursor-pointer ${
                        isSel ? 'bg-[var(--accent-soft)]' : 'hover:bg-[var(--bg-hover)]'
                      }`}
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5">
                          <span
                            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                              c.state === 'running' ? 'bg-emerald-400' : 'bg-amber-400'
                            }`}
                          />
                          <span className="font-code text-[12.5px] font-medium truncate">{c.names}</span>
                        </div>
                        <div className="text-[11px] font-code text-[var(--text-muted)] truncate pl-3">
                          {c.image}
                        </div>
                      </div>
                      <span
                        className={`text-[11px] px-1.5 py-0.5 rounded shrink-0 ${
                          isSel ? 'text-[var(--accent-primary)] font-medium' : 'text-[var(--text-muted)]'
                        }`}
                      >
                        {isSel ? '已选' : '+'}
                      </span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/**
 * Live Database Catalog / Schema Picker (powered by L1 SQLite cached /databases & /schemas APIs).
 */
export function DatabaseTargetPicker({
  dbId,
  dbKind,
  mode = 'schema',
  multiple = false,
  value,
  onChange,
  placeholder,
}: {
  dbId?: string;
  dbKind?: string;
  mode?: 'schema' | 'catalog' | 'both';
  multiple?: boolean;
  value: string;
  onChange: (val: string) => void;
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState<'schema' | 'catalog'>(mode === 'catalog' ? 'catalog' : 'schema');
  const [items, setItems] = useState<string[]>([]);
  const [total, setTotal] = useState(0);
  const [search, setSearch] = useState('');
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState('');

  const selected = useMemo(() => (multiple ? parseCSV(value) : value.trim() ? [value.trim()] : []), [value, multiple]);
  const showDualTab = mode === 'both' && (dbKind === 'postgres' || dbKind === 'mssql');

  const loadItems = async (q = search, activeTab = tab, refresh = false) => {
    if (!dbId) return;
    setLoading(true);
    setErr('');
    try {
      if (activeTab === 'catalog') {
        const res = await api.dbCatalogs(dbId, q, 60, refresh);
        setItems(res.databases ?? []);
        setTotal(res.total_databases ?? res.databases?.length ?? 0);
      } else {
        const res = await api.dbSchemas(dbId, q, 60, refresh);
        setItems(res.schemas ?? []);
        setTotal(res.total_schemas ?? res.schemas?.length ?? 0);
      }
    } catch (e: any) {
      setErr(e?.message || '查询失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    setOpen(false);
    setItems([]);
    setSearch('');
    setErr('');
    setTab(mode === 'catalog' ? 'catalog' : 'schema');
  }, [dbId, mode]);

  useEffect(() => {
    if (!open || !dbId) return;
    const t = setTimeout(() => loadItems(search, tab, false), 180);
    return () => clearTimeout(t);
  }, [search, tab, open]);

  const handleSelect = (name: string) => {
    if (multiple) {
      onChange(toggleCSV(value, name));
    } else {
      onChange(name);
      setOpen(false);
    }
  };

  return (
    <div>
      <div className="flex items-center gap-2">
        <input
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          className="field-input flex-1 font-code text-[13px]"
        />
        {dbId && dbKind !== 'sqlite' && dbKind !== 'redis' && (
          <button
            type="button"
            onClick={() => setOpen((v) => !v)}
            className={`px-3 py-2 rounded-xl border text-[12.5px] font-medium flex items-center gap-1.5 shrink-0 transition cursor-pointer ${
              open
                ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
            }`}
          >
            <Database className="w-3.5 h-3.5" />
            {open ? '收起' : '查询选择'}
          </button>
        )}
      </div>

      {multiple && <SelectedChips items={selected} onRemove={(it) => onChange(toggleCSV(value, it))} />}

      {open && dbId && (
        <div className="mt-2 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden">
          <div className="px-2.5 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/50 space-y-2">
            <div className="flex items-center gap-2">
              {showDualTab && (
                <div className="flex items-center rounded-lg border border-[var(--border-subtle)] p-0.5 shrink-0 text-[11.5px]">
                  <button
                    type="button"
                    onClick={() => setTab('schema')}
                    className={`px-2 py-0.5 rounded-md cursor-pointer transition ${
                      tab === 'schema'
                        ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)] font-medium'
                        : 'text-[var(--text-muted)]'
                    }`}
                  >
                    Schema
                  </button>
                  <button
                    type="button"
                    onClick={() => setTab('catalog')}
                    className={`px-2 py-0.5 rounded-md cursor-pointer transition ${
                      tab === 'catalog'
                        ? 'bg-[var(--accent-soft)] text-[var(--accent-primary)] font-medium'
                        : 'text-[var(--text-muted)]'
                    }`}
                  >
                    数据库
                  </button>
                </div>
              )}
              <div className="relative flex-1">
                <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder={`搜索${tab === 'catalog' ? '数据库' : ' Schema'}（共 ${total}）...`}
                  className="field-input w-full pl-8 pr-2.5 py-1 text-[12px]"
                />
              </div>
              <button
                type="button"
                onClick={() => loadItems(search, tab, true)}
                title="强制刷新缓存"
                className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer shrink-0"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              </button>
            </div>
          </div>

          <div className="max-h-[175px] overflow-y-auto p-1.5">
            {loading ? (
              <div className="py-5 flex items-center justify-center gap-2 text-[12.5px] text-[var(--text-muted)]">
                <Loader2 className="w-3.5 h-3.5 animate-spin" /> 查询中...
              </div>
            ) : err ? (
              <div className="p-3 text-[12px] text-rose-400 break-all">{err}</div>
            ) : items.length === 0 ? (
              <div className="py-5 text-center text-[12px] text-[var(--text-muted)]">无匹配项</div>
            ) : (
              <div className="flex flex-wrap gap-1.5 p-1">
                {items.map((name) => {
                  const isSel = selected.includes(name);
                  return (
                    <button
                      key={name}
                      type="button"
                      onClick={() => handleSelect(name)}
                      className={`px-2.5 py-1 rounded-lg border font-code text-[12px] flex items-center gap-1 transition cursor-pointer ${
                        isSel
                          ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)] font-medium'
                          : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-main)]'
                      }`}
                    >
                      {isSel && <Check className="w-3 h-3" />}
                      <span>{name}</span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/**
 * Redis Key Prefix Scanner Picker (powered by /api/databases/{id}/redis/scan).
 */
export function RedisPrefixPicker({
  dbId,
  value,
  onChange,
  placeholder = '例如：order:*',
}: {
  dbId?: string;
  value: string;
  onChange: (val: string) => void;
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [prefixes, setPrefixes] = useState<{ prefix: string; count: number }[]>([]);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState('');

  const scanPrefixes = async () => {
    if (!dbId) return;
    setLoading(true);
    setErr('');
    try {
      const res = await api.redisScan(dbId, '*', 0);
      const counts = new Map<string, number>();
      for (const k of res.keys ?? []) {
        const key = k.key || '';
        const sepIdx = key.indexOf(':') >= 0 ? key.indexOf(':') : key.indexOf('/');
        const pref = sepIdx > 0 ? key.slice(0, sepIdx + 1) + '*' : key;
        if (pref) counts.set(pref, (counts.get(pref) ?? 0) + 1);
      }
      const sorted = Array.from(counts.entries())
        .map(([prefix, count]) => ({ prefix, count }))
        .sort((a, b) => b.count - a.count)
        .slice(0, 30);
      setPrefixes(sorted);
    } catch (e: any) {
      setErr(e?.message || '扫描 Redis Key 失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    setOpen(false);
    setPrefixes([]);
    setErr('');
  }, [dbId]);

  const handleToggle = () => {
    if (!open && dbId) {
      setOpen(true);
      if (prefixes.length === 0) scanPrefixes();
    } else {
      setOpen(false);
    }
  };

  return (
    <div>
      <div className="flex items-center gap-2">
        <input
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          className="field-input flex-1 font-code text-[13px]"
        />
        {dbId && (
          <button
            type="button"
            onClick={handleToggle}
            className={`px-3 py-2 rounded-xl border text-[12.5px] font-medium flex items-center gap-1.5 shrink-0 transition cursor-pointer ${
              open
                ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
            }`}
          >
            <Search className="w-3.5 h-3.5" />
            {open ? '收起' : '扫描前缀'}
          </button>
        )}
      </div>

      {open && dbId && (
        <div className="mt-2 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] p-2">
          {loading ? (
            <div className="py-4 flex items-center justify-center gap-2 text-[12.5px] text-[var(--text-muted)]">
              <Loader2 className="w-3.5 h-3.5 animate-spin" /> 正在安全 SCAN 采样...
            </div>
          ) : err ? (
            <div className="p-2 text-[12px] text-rose-400 break-all">{err}</div>
          ) : prefixes.length === 0 ? (
            <div className="py-4 text-center text-[12px] text-[var(--text-muted)]">未采样到 Key</div>
          ) : (
            <div className="flex flex-wrap gap-1.5 max-h-[150px] overflow-y-auto">
              {prefixes.map((p) => (
                <button
                  key={p.prefix}
                  type="button"
                  onClick={() => {
                    onChange(p.prefix);
                    setOpen(false);
                  }}
                  className={`px-2.5 py-1 rounded-lg border font-code text-[12px] flex items-center gap-1.5 cursor-pointer transition ${
                    value === p.prefix
                      ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                      : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-main)]'
                  }`}
                >
                  <span>{p.prefix}</span>
                  <span className="text-[11px] text-[var(--text-muted)]">×{p.count}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * Live Elasticsearch / Solr Index & Core Picker (powered by /api/search-engines/{id}/indices).
 */
export function SearchIndexPicker({
  engineId,
  multiple = false,
  value,
  onChange,
  placeholder = '例如：books_index 或 articles_core',
}: {
  engineId?: string;
  multiple?: boolean;
  value: string;
  onChange: (val: string) => void;
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [indices, setIndices] = useState<SearchIndexInfo[]>([]);
  const [filter, setFilter] = useState('');
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState('');

  const selected = useMemo(() => (multiple ? parseCSV(value) : value.trim() ? [value.trim()] : []), [value, multiple]);

  const loadIndices = async () => {
    if (!engineId) return;
    setLoading(true);
    setErr('');
    try {
      const list = await api.searchListIndices(engineId);
      setIndices(list ?? []);
    } catch (e: any) {
      setErr(e?.message || '查询索引列表失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    setOpen(false);
    setIndices([]);
    setFilter('');
    setErr('');
  }, [engineId]);

  const handleToggle = () => {
    if (!open && engineId) {
      setOpen(true);
      if (indices.length === 0) loadIndices();
    } else {
      setOpen(false);
    }
  };

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return indices;
    return indices.filter((i) => i.name.toLowerCase().includes(q));
  }, [indices, filter]);

  const handleSelect = (name: string) => {
    if (multiple) {
      onChange(toggleCSV(value, name));
    } else {
      onChange(name);
      setOpen(false);
    }
  };

  return (
    <div>
      <div className="flex items-center gap-2">
        <input
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          className="field-input flex-1 font-code text-[13px]"
        />
        {engineId && (
          <button
            type="button"
            onClick={handleToggle}
            className={`px-3 py-2 rounded-xl border text-[12.5px] font-medium flex items-center gap-1.5 shrink-0 transition cursor-pointer ${
              open
                ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
            }`}
          >
            <Search className="w-3.5 h-3.5" />
            {open ? '收起' : '查询索引'}
          </button>
        )}
      </div>

      {multiple && <SelectedChips items={selected} onRemove={(it) => onChange(toggleCSV(value, it))} />}

      {open && engineId && (
        <div className="mt-2 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden">
          <div className="px-2.5 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/50 flex items-center gap-2">
            <div className="relative flex-1">
              <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                placeholder="过滤索引 / Core 名称..."
                className="field-input w-full pl-8 pr-2.5 py-1 text-[12px]"
              />
            </div>
            <button
              type="button"
              onClick={loadIndices}
              title="刷新"
              className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
          <div className="max-h-[180px] overflow-y-auto p-1.5">
            {loading ? (
              <div className="py-5 flex items-center justify-center gap-2 text-[12.5px] text-[var(--text-muted)]">
                <Loader2 className="w-3.5 h-3.5 animate-spin" /> 正在查询集群索引...
              </div>
            ) : err ? (
              <div className="p-3 text-[12px] text-rose-400 break-all">{err}</div>
            ) : filtered.length === 0 ? (
              <div className="py-5 text-center text-[12px] text-[var(--text-muted)]">无匹配索引</div>
            ) : (
              <div className="space-y-0.5">
                {filtered.map((idx) => {
                  const isSel = selected.includes(idx.name);
                  return (
                    <button
                      key={idx.name}
                      type="button"
                      onClick={() => handleSelect(idx.name)}
                      className={`w-full px-2.5 py-1.5 rounded-lg text-left flex items-center justify-between gap-2 transition cursor-pointer ${
                        isSel ? 'bg-[var(--accent-soft)]' : 'hover:bg-[var(--bg-hover)]'
                      }`}
                    >
                      <div className="flex items-center gap-2 min-w-0">
                        {idx.health && (
                          <span
                            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                              idx.health === 'green'
                                ? 'bg-emerald-400'
                                : idx.health === 'yellow'
                                ? 'bg-amber-400'
                                : 'bg-rose-400'
                            }`}
                          />
                        )}
                        <span className="font-code text-[12.5px] truncate">{idx.name}</span>
                      </div>
                      <span className="font-mono-num text-[11px] text-[var(--text-muted)] shrink-0">
                        {idx.docs_count.toLocaleString()} docs
                      </span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/**
 * Local Project Subdirectory Picker (powered by /api/fs/list, outputs path relative to rootPath).
 */
export function LocalSubdirPicker({
  rootPath,
  value,
  onChange,
  placeholder = '例如：web 或 backend',
}: {
  rootPath?: string;
  value: string;
  onChange: (val: string) => void;
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [curAbs, setCurAbs] = useState('');
  const [dirs, setDirs] = useState<{ name: string; path: string }[]>([]);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState('');

  const normalizedRoot = (rootPath || '').replace(/[\\/]+$/, '');

  const toRelative = (abs: string) => {
    const cleanAbs = abs.replace(/[\\/]+$/, '');
    if (!normalizedRoot || cleanAbs === normalizedRoot) return '';
    if (cleanAbs.startsWith(normalizedRoot + '/') || cleanAbs.startsWith(normalizedRoot + '\\')) {
      return cleanAbs.slice(normalizedRoot.length + 1).replace(/\\/g, '/');
    }
    return cleanAbs;
  };

  const loadLocal = async (dir: string) => {
    setLoading(true);
    setErr('');
    try {
      const res = await api.fsList(dir, false);
      setCurAbs(res.current);
      setDirs(res.dirs ?? []);
    } catch (e: any) {
      setErr(e?.message || '读取目录失败');
    } finally {
      setLoading(false);
    }
  };

  const handleToggle = () => {
    if (!open && normalizedRoot) {
      setOpen(true);
      const start = value.trim() ? `${normalizedRoot}/${value.trim()}` : normalizedRoot;
      loadLocal(start).catch(() => loadLocal(normalizedRoot));
    } else {
      setOpen(false);
    }
  };

  const curRel = toRelative(curAbs);
  const canGoUp = Boolean(curAbs && normalizedRoot && curAbs.replace(/[\\/]+$/, '') !== normalizedRoot);

  const goParent = () => {
    if (!canGoUp) return;
    const clean = curAbs.replace(/[\\/]+$/, '');
    const sep = Math.max(clean.lastIndexOf('/'), clean.lastIndexOf('\\'));
    const parent = sep > 0 ? clean.slice(0, sep) : normalizedRoot;
    loadLocal(parent.length >= normalizedRoot.length ? parent : normalizedRoot);
  };

  return (
    <div>
      <div className="flex items-center gap-2">
        <input
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          className="field-input flex-1 font-code text-[13px]"
        />
        {normalizedRoot && (
          <button
            type="button"
            onClick={handleToggle}
            className={`px-3 py-2 rounded-xl border text-[12.5px] font-medium flex items-center gap-1.5 shrink-0 transition cursor-pointer ${
              open
                ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)] text-[var(--accent-primary)]'
                : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)] text-[var(--text-sub)] hover:text-[var(--text-main)]'
            }`}
          >
            <FolderOpen className="w-3.5 h-3.5" />
            {open ? '收起' : '浏览'}
          </button>
        )}
      </div>

      {open && normalizedRoot && (
        <div className="mt-2 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] overflow-hidden">
          <div className="px-2.5 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/50 flex items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 min-w-0">
              <button
                type="button"
                onClick={goParent}
                disabled={!canGoUp || loading}
                className="p-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] disabled:opacity-40 cursor-pointer"
              >
                <ArrowUp className="w-3.5 h-3.5" />
              </button>
              <span className="font-code text-[12px] text-[var(--text-main)] truncate">
                ./{curRel}
              </span>
            </div>
            <button
              type="button"
              onClick={() => {
                onChange(curRel);
                setOpen(false);
              }}
              className="px-2 py-0.5 rounded-lg bg-[var(--accent-soft)] text-[var(--accent-primary)] text-[11.5px] font-medium cursor-pointer shrink-0"
            >
              选此目录
            </button>
          </div>
          <div className="max-h-[160px] overflow-y-auto p-1.5">
            {loading ? (
              <div className="py-4 flex items-center justify-center gap-2 text-[12px] text-[var(--text-muted)]">
                <Loader2 className="w-3.5 h-3.5 animate-spin" /> 读取中...
              </div>
            ) : err ? (
              <div className="p-2 text-[12px] text-rose-400">{err}</div>
            ) : dirs.length === 0 ? (
              <div className="py-4 text-center text-[12px] text-[var(--text-muted)]">无子目录</div>
            ) : (
              <div className="space-y-0.5">
                {dirs.map((d) => {
                  const rel = toRelative(d.path);
                  return (
                    <div
                      key={d.path}
                      className="flex items-center justify-between gap-2 px-2 py-1.5 rounded-lg hover:bg-[var(--bg-hover)] transition"
                    >
                      <button
                        type="button"
                        onClick={() => loadLocal(d.path)}
                        className="flex items-center gap-2 min-w-0 flex-1 text-left cursor-pointer"
                      >
                        <Folder className="w-3.5 h-3.5 text-amber-400 shrink-0" />
                        <span className="font-code text-[12.5px] truncate">{d.name}</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          onChange(rel);
                          setOpen(false);
                        }}
                        className="px-2 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--accent-primary)] text-[11px] text-[var(--text-sub)] hover:text-[var(--accent-primary)] cursor-pointer shrink-0"
                      >
                        选择
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
