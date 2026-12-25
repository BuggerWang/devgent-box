import { useLayoutEffect, useEffect, useMemo, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Activity,
  ChevronDown,
  ChevronRight,
  Clock,
  Copy,
  Database,
  FolderOpen,
  Layers,
  Loader2,
  Lock,
  LockOpen,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Table2,
  X,
} from 'lucide-react';
import { api, type CodeTableImpactResult, type ColumnInfo, type DatabaseConfig, type DatabaseListResult, type EphemeralStatus, type SchemaListResult, type SSHHost } from '../lib/api';
import { LRUCache } from '../lib/lru';
import { readStorage, readStorageString, writeStorage, writeStorageString } from '../lib/persist';
import {
  AetherSelect,
  AetherSwitch,
  CenterModal,
  CollapsibleSection,
  ConfirmAction,
  FormField,
  FormSection,
  GlassCard,
  HoldConfirmButton,
  NumericInput,
  PaginationBar,
  PrimaryButton,
  SecondaryButton,
  SearchableCombobox,
  SegmentedTabs,
  SparkAreaChart,
  useToast,
} from '../components/Primitives';
import { RecordDetailModal } from '../components/RecordDetailModal';
import { DatabaseTargetPicker } from '../components/ResourcePickers';
import type { AssetSwitcherItem, AssetSwitcherTag } from '../components/AssetSwitcherBar';
import { ContextPickerPill, TopbarButton, TopbarSlot, UnderlineTabs } from '../components/WorkbenchChrome';
import { useI18n } from '../lib/i18n';
import { RedisBrowser } from '../components/RedisBrowser';
import { AnimatedNumber, MorphCopyIcon, SlidingPill } from '../components/MotionCraft';
import { FolderPickerModal } from '../components/FolderPickerModal';
import { QuickSSHModal } from '../components/QuickSSHModal';


function inferSqlColumnBadge(
  colName: string,
  rows: any[][],
  colIdx: number,
  schemaMap: Map<string, ColumnInfo>,
): { tag: string; cls: string; isPK: boolean } {
  const sc = schemaMap.get(colName);
  const rawType = (sc?.type || '').toLowerCase();
  const isPK = Boolean(sc?.primary_key);

  const classifyByType = (t: string): { tag: string; cls: string } | null => {
    if (!t) return null;
    if (t.includes('json')) return { tag: '{}', cls: 'text-violet-500 bg-violet-500/10' };
    if (t.includes('bool')) return { tag: 'T/F', cls: 'text-amber-500 bg-amber-500/10' };
    if (t.includes('uuid')) return { tag: 'UUID', cls: 'text-indigo-500 bg-indigo-500/10' };
    if (t.includes('time') || t.includes('date')) return { tag: 'TIME', cls: 'text-emerald-500 bg-emerald-500/10' };
    if (/(int|numeric|decimal|float|double|real|serial|number)/.test(t)) {
      return { tag: '123', cls: 'text-sky-500 bg-sky-500/10' };
    }
    if (/(char|text|clob|string|citext)/.test(t)) {
      return { tag: 'Abc', cls: 'text-[var(--text-muted)] bg-[var(--bg-subtle)]' };
    }
    return null;
  };

  const fromSchema = classifyByType(rawType);
  if (fromSchema) return { ...fromSchema, isPK };

  for (let i = 0; i < Math.min(rows.length, 16); i++) {
    const v = rows[i]?.[colIdx];
    if (v === null || v === undefined || v === '') continue;
    if (typeof v === 'boolean') return { tag: 'T/F', cls: 'text-amber-500 bg-amber-500/10', isPK };
    if (typeof v === 'number') return { tag: '123', cls: 'text-sky-500 bg-sky-500/10', isPK };
    if (typeof v === 'object') return { tag: '{}', cls: 'text-violet-500 bg-violet-500/10', isPK };
    const s = String(v).trim();
    if (/^\d{4}-\d{2}-\d{2}([T\s]\d{2}:\d{2})?/.test(s)) {
      return { tag: 'TIME', cls: 'text-emerald-500 bg-emerald-500/10', isPK };
    }
    if ((s.startsWith('{') && s.endsWith('}')) || (s.startsWith('[') && s.endsWith(']'))) {
      return { tag: '{}', cls: 'text-violet-500 bg-violet-500/10', isPK };
    }
    if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(s)) {
      return { tag: 'UUID', cls: 'text-indigo-500 bg-indigo-500/10', isPK };
    }
    return { tag: 'Abc', cls: 'text-[var(--text-muted)] bg-[var(--bg-subtle)]', isPK };
  }

  if (colName === 'id' || colName.endsWith('_id')) {
    return { tag: 'ID', cls: 'text-indigo-500 bg-indigo-500/10', isPK };
  }
  if (colName.endsWith('_at') || colName.includes('time') || colName.includes('date')) {
    return { tag: 'TIME', cls: 'text-emerald-500 bg-emerald-500/10', isPK };
  }
  return { tag: 'Abc', cls: 'text-[var(--text-muted)] bg-[var(--bg-subtle)]', isPK };
}

const EMPTY_DB_FORM = {
  id: '',
  alias: '',
  kind: 'postgres' as DatabaseConfig['kind'],
  host: '127.0.0.1',
  port: 5432,
  db_name: '',
  default_schema: '',
  allowed_schemas: '',
  username: '',
  password: '',
  clear_password: false,
  has_secret: false,
  tunnel_host_id: '',
  proxy_url: '',
  readonly: true,
  masked_columns: 'phone, id_card, password',
  note: '',
};

interface TablePreviewCacheEntry {
  sql: string;
  queryRes: any;
  columns: ColumnInfo[];
  snapshot: { sql: string; target: string; time: string };
  cachedAt: number;
}

interface DBViewCache {
  metrics: any;
  metricsAt: number;
  activeDatabase: string;
  activeSchema: string;
  dbCatalogInfo: DatabaseListResult | null;
  schemaInfo: SchemaListResult | null;
  tables: { schema: string; name: string; rows: number }[];
  tablesFromCache: boolean;
  metaLoaded: boolean;
  selectedTable: string;
  columns: ColumnInfo[];
  drafts: Map<string, string>;
  tablePreviews: LRUCache<string, TablePreviewCacheEntry>;
  snapshot?: { sql: string; target: string; time: string };
  queryError?: string;
  queryRes: any;
  explainText: string;
}

function tablePreviewKey(dbName: string, schemaName: string, tableName: string) {
  return `${dbName}::${schemaName}::${tableName}`;
}

function draftKey(cache: DBViewCache) {
  return JSON.stringify([cache.activeDatabase, cache.activeSchema]);
}

const STORAGE_DB_ACTIVE = 'dgb:db:activeId';
const STORAGE_DB_TABS = 'dgb:db:openTabs';
const STORAGE_DB_PINNED = 'dgb:db:pinnedIds';
const STORAGE_DB_CTX_PREFIX = 'dgb:db:ctx:';

interface PersistedDBContext {
  activeDatabase?: string;
  activeSchema?: string;
  sqlDraft?: string;
}

function saveDBContext(dbId: string, ctx: PersistedDBContext) {
  if (!dbId) return;
  writeStorage(STORAGE_DB_CTX_PREFIX + dbId, ctx);
}

const dbViewCache = new Map<string, DBViewCache>();
let lastActiveDbId = readStorageString(STORAGE_DB_ACTIVE, '');
let recentOpenDbIds: string[] = readStorage<string[]>(STORAGE_DB_TABS, []);
const DB_METRICS_STALE_MS = 12_000;
const DB_LIVE_POLL_MS = 12_000;

const isTwoLevelCatalog = (kind: DatabaseConfig['kind']) => kind === 'postgres' || kind === 'mssql';

function defaultPortForKind(kind: DatabaseConfig['kind']): number {
  switch (kind) {
    case 'postgres':
      return 5432;
    case 'mysql':
      return 3306;
    case 'clickhouse':
      return 9000;
    case 'mssql':
      return 1433;
    case 'oracle':
      return 1521;
    case 'mongodb':
      return 27017;
    case 'redis':
      return 6379;
    case 'sqlite':
      return 0;
  }
}

function shortBadgeForKind(kind: DatabaseConfig['kind']): string {
  switch (kind) {
    case 'postgres':
      return 'PG';
    case 'mysql':
      return 'MYSQL';
    case 'clickhouse':
      return 'CH';
    case 'mssql':
      return 'MSSQL';
    case 'oracle':
      return 'ORA';
    case 'mongodb':
      return 'MONGO';
    case 'redis':
      return 'REDIS';
    case 'sqlite':
      return 'SQLITE';
  }
}

function defaultCatalogForCfg(cfg: DatabaseConfig): string {
  if (cfg.db_name) return cfg.db_name;
  switch (cfg.kind) {
    case 'postgres':
      return 'postgres';
    case 'mssql':
      return 'master';
    case 'clickhouse':
      return 'default';
    case 'oracle':
      return 'ORCL';
    case 'mongodb':
      return 'test';
    default:
      return '';
  }
}

function defaultSchemaForCfg(cfg: DatabaseConfig): string {
  if (cfg.kind === 'mongodb') {
    return cfg.db_name || 'test';
  }
  if (cfg.default_schema) return cfg.default_schema;
  switch (cfg.kind) {
    case 'postgres':
      return 'public';
    case 'mssql':
      return 'dbo';
    case 'sqlite':
      return 'main';
    case 'clickhouse':
      return cfg.db_name || 'default';
    case 'oracle':
      return (cfg.username || '').toUpperCase();
    default:
      return cfg.db_name || '';
  }
}

function defaultQueryForKind(kind: DatabaseConfig['kind']): string {
  if (kind === 'mongodb') {
    return '{\n  "collection": "",\n  "filter": {},\n  "limit": 20\n}';
  }
  if (kind === 'oracle') {
    return 'SELECT 1 AS ok FROM DUAL';
  }
  return 'SELECT 1 AS ok';
}

function parseDatabaseURI(raw: string, fallbackKind: DatabaseConfig['kind']) {
  const u = new URL(raw.trim());
  const proto = u.protocol.replace(':', '').toLowerCase();
  let kind: DatabaseConfig['kind'] = fallbackKind;
  if (proto.startsWith('postgres')) kind = 'postgres';
  else if (proto.startsWith('mysql')) kind = 'mysql';
  else if (proto === 'clickhouse' || ((proto === 'http' || proto === 'https') && fallbackKind === 'clickhouse')) kind = 'clickhouse';
  else if (proto === 'sqlserver' || proto === 'mssql') kind = 'mssql';
  else if (proto === 'oracle') kind = 'oracle';
  else if (proto === 'mongodb' || proto === 'mongodb+srv') kind = 'mongodb';
  else if (proto === 'redis' || proto === 'rediss') kind = 'redis';

  const defPort = (proto === 'http' || proto === 'https') && kind === 'clickhouse'
    ? (proto === 'https' ? 8443 : 8123)
    : defaultPortForKind(kind);

  let dbName = decodeURIComponent(u.pathname.replace(/^\/+/, ''));
  if (!dbName && kind === 'mssql') {
    dbName = u.searchParams.get('database') || u.searchParams.get('Database') || '';
  }
  const authSource = kind === 'mongodb' ? (u.searchParams.get('authSource') || '') : '';
  return {
    kind,
    host: u.hostname,
    port: u.port ? Number(u.port) : defPort,
    db_name: dbName,
    default_schema: authSource,
    username: decodeURIComponent(u.username || ''),
    password: decodeURIComponent(u.password || ''),
  };
}

function getOrCreateDBCache(cfg: DatabaseConfig): DBViewCache {
  let c = dbViewCache.get(cfg.id);
  if (!c) {
    const saved = readStorage<PersistedDBContext | null>(STORAGE_DB_CTX_PREFIX + cfg.id, null);
    const initDB = saved?.activeDatabase || (isTwoLevelCatalog(cfg.kind) ? defaultCatalogForCfg(cfg) : cfg.db_name || '');
    const initSchema = saved?.activeSchema || defaultSchemaForCfg(cfg);
    const drafts = new Map<string, string>();
    if (saved?.sqlDraft) {
      drafts.set(JSON.stringify([initDB, initSchema]), saved.sqlDraft);
    }
    c = {
      metrics: null,
      metricsAt: 0,
      activeDatabase: initDB,
      activeSchema: initSchema,
      dbCatalogInfo: null,
      schemaInfo: null,
      tables: [],
      tablesFromCache: false,
      metaLoaded: false,
      selectedTable: '',
      columns: [],
      drafts,
      tablePreviews: new LRUCache<string, TablePreviewCacheEntry>(60),
      queryRes: null,
      explainText: '',
    };
    dbViewCache.set(cfg.id, c);
  }
  return c;
}

export function DataPage({ workspaceId }: { workspaceId: string }) {
  const { tx } = useI18n();
  const toast = useToast();
  const [dbs, setDbs] = useState<DatabaseConfig[]>([]);
  const [hosts, setHosts] = useState<SSHHost[]>([]);
  const [activeId, setActiveId] = useState<string>(lastActiveDbId);
  const [sqlTab, setSqlTab] = useState<'monitor' | 'query'>('query');
  const [redisTab, setRedisTab] = useState<'monitor' | 'scan'>('scan');
  const [noteModalOpen, setNoteModalOpen] = useState(false);
  const [resultPane, setResultPane] = useState<'rows' | 'schema' | 'explain' | 'code'>('rows');
  const [tableCodeRefs, setTableCodeRefs] = useState<CodeTableImpactResult | null>(null);
  const [loadingTableRefs, setLoadingTableRefs] = useState(false);
  const activeIdRef = useRef(activeId);
  const metricsInFlightRef = useRef(false);

  const [metrics, setMetrics] = useState<any>(null);
  const [metricErr, setMetricErr] = useState('');
  const [dbCatalogInfo, setDbCatalogInfo] = useState<DatabaseListResult | null>(null);
  const [dbCatalogLoading, setDbCatalogLoading] = useState(false);
  const [activeDatabase, setActiveDatabase] = useState('');
  const [schemaInfo, setSchemaInfo] = useState<SchemaListResult | null>(null);
  const [schemaLoading, setSchemaLoading] = useState(false);
  const [activeSchema, setActiveSchema] = useState('');
  const [tables, setTables] = useState<{ schema: string; name: string; rows: number }[]>([]);
  const [tableFilter, setTableFilter] = useState('');
  const [tablesFromCache, setTablesFromCache] = useState(false);
  const [selectedTable, setSelectedTable] = useState('');
  const [columns, setColumns] = useState<ColumnInfo[]>([]);
  const [colsExpanded, setColsExpanded] = useState(true);
  const [sqlInput, setSqlInput] = useState('SELECT 1 AS ok');
  const [queryRes, setQueryRes] = useState<any>(null);
  const [sqlPage, setSqlPage] = useState(1);
  const [sqlPageSize, setSqlPageSize] = useState(20);
  const [sqlRowFilter, setSqlRowFilter] = useState('');
  const [copiedResultJson, setCopiedResultJson] = useState(false);
  const [resultFromCache, setResultFromCache] = useState(false);
  const [explainText, setExplainText] = useState('');
  const request = useRef({ sql: 0, schema: 0, tables: 0, columns: 0 });
  const [running, setRunning] = useState(false);
  const [snapshot, setSnapshot] = useState<DBViewCache['snapshot']>();
  const [queryErr, setQueryErr] = useState('');

  const [detailModal, setDetailModal] = useState<{
    title: string;
    subtitle?: string;
    records: Record<string, any>[];
    index: number;
    maskedFields?: string[];
  } | null>(null);

  const [noteDraft, setNoteDraft] = useState('');
  const [maskedDraft, setMaskedDraft] = useState('');

  // Ephemeral credential state
  const [ephStatus, setEphStatus] = useState<EphemeralStatus>({ active: false, remaining_sec: 0 });
  const [ephOpen, setEphOpen] = useState(false);
  const [ephSecret, setEphSecret] = useState('');
  const [ephTTL, setEphTTL] = useState('240');

  // Create / Edit Drawer
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [form, setForm] = useState({ ...EMPTY_DB_FORM });
  const [testMsg, setTestMsg] = useState('');
  const [uriOpen, setUriOpen] = useState(false);
  const [uriDraft, setUriDraft] = useState('');
  const [uriErr, setUriErr] = useState('');
  const [sqlitePickerOpen, setSqlitePickerOpen] = useState(false);
  const [quickSSHOpen, setQuickSSHOpen] = useState(false);
  const [openDbIds, setOpenDbIds] = useState<string[]>(() => [...recentOpenDbIds]);
  const [pinnedDbIds, setPinnedDbIds] = useState<string[]>(() => readStorage<string[]>(STORAGE_DB_PINNED, []));

  const togglePinDb = (id: string) => {
    setPinnedDbIds((prev) => {
      const next = prev.includes(id) ? prev.filter((x) => x !== id) : [id, ...prev];
      writeStorage(STORAGE_DB_PINNED, next);
      return next;
    });
  };

  const active = dbs.find((d) => d.id === activeId) ?? dbs[0];
  activeIdRef.current = active?.id ?? '';

  // Keep recently opened databases as quick-switch tabs (max 8, persisted in localStorage across refresh)
  useEffect(() => {
    if (!active) return;
    writeStorageString(STORAGE_DB_ACTIVE, active.id);
    setOpenDbIds((prev) => {
      const validIds = new Set(dbs.map((d) => d.id));
      let next = prev.filter((id) => validIds.has(id));
      if (!next.includes(active.id)) {
        next = [...next, active.id];
        if (next.length > 8) {
          const dropIdx = next.findIndex((id) => id !== active.id);
          if (dropIdx >= 0) next.splice(dropIdx, 1);
        }
      }
      recentOpenDbIds = next;
      writeStorage(STORAGE_DB_TABS, next);
      return next;
    });
  }, [active?.id, dbs]);

  const openDbTabs = useMemo(
    () => openDbIds.map((id) => dbs.find((d) => d.id === id)).filter((d): d is DatabaseConfig => Boolean(d)),
    [openDbIds, dbs]
  );

  const closeDbTab = (id: string) => {
    if (openDbIds.length <= 1) return;
    const next = openDbIds.filter((x) => x !== id);
    recentOpenDbIds = next;
    writeStorage(STORAGE_DB_TABS, next);
    setOpenDbIds(next);
    if (active?.id === id && next.length > 0) {
      setActiveId(next[next.length - 1]);
    }
  };

  const switcherItems = useMemo<AssetSwitcherItem[]>(
    () =>
      dbs.map((d) => {
        const isRedis = d.kind === 'redis';
        const isMongo = d.kind === 'mongodb';
        const isClickHouse = d.kind === 'clickhouse';
        const shortKind = shortBadgeForKind(d.kind);
        const tags: AssetSwitcherTag[] = [];
        if (!isRedis && !d.readonly) tags.push({ label: '可写', tone: 'amber' });
        if (d.tunnel_host_id) tags.push({ label: '跳板', tone: 'indigo' });
        if (d.proxy_url) tags.push({ label: '代理', tone: 'amber' });
        return {
          id: d.id,
          label: d.alias,
          subtitle: d.kind === 'sqlite' ? d.db_name : `${d.host}:${d.port}${d.db_name ? `/${d.db_name}` : ''}`,
          badge: shortKind,
          dotClass: isRedis ? 'bg-rose-400' : isMongo ? 'bg-emerald-400' : isClickHouse ? 'bg-amber-400' : 'bg-sky-400',
          activeClass: isRedis
            ? 'border-rose-500/45 bg-rose-500/10'
            : isMongo
            ? 'border-emerald-500/45 bg-emerald-500/10'
            : isClickHouse
            ? 'border-amber-500/45 bg-amber-500/10'
            : 'border-sky-500/45 bg-sky-500/10',
          tags,
          note: d.note,
        };
      }),
    [dbs]
  );

  const filteredTables = useMemo(() => {
    const q = tableFilter.trim().toLowerCase();
    if (!q) return tables;
    return tables.filter((t) => t.name.toLowerCase().includes(q));
  }, [tables, tableFilter]);

  const reload = async () => {
    const [dList, hList] = await Promise.all([api.listDatabases(workspaceId), api.listServers(workspaceId)]);
    setDbs(dList);
    setHosts(hList);
    if (dList.length > 0 && !dList.some((x) => x.id === activeIdRef.current)) {
      const nextId = dList.some((x) => x.id === lastActiveDbId) ? lastActiveDbId : dList[0].id;
      setActiveId(nextId);
      lastActiveDbId = nextId;
    }
  };

  useEffect(() => {
    reload();
  }, [workspaceId]);

  const restoreEditor = (cache: DBViewCache, kind: DatabaseConfig['kind'] = active?.kind ?? 'postgres') => {
    request.current.sql++;
    request.current.columns++;
    setRunning(false);
    setSqlInput(cache.drafts.get(draftKey(cache)) ?? defaultQueryForKind(kind));
    setQueryRes(cache.queryRes);
    setExplainText(cache.explainText);
    setSnapshot(cache.snapshot);
    setQueryErr(cache.queryError ?? '');
    setSqlPage(1);
    setSqlRowFilter('');
  };

  const editSQL = (sql: string) => {
    if (!active) return;
    const cache = getOrCreateDBCache(active);
    cache.drafts.set(draftKey(cache), sql);
    setSqlInput(sql);
    saveDBContext(active.id, {
      activeDatabase: cache.activeDatabase,
      activeSchema: cache.activeSchema,
      sqlDraft: sql,
    });
  };

  useLayoutEffect(() => {
    if (!active) return;
    lastActiveDbId = active.id;
    const cached = getOrCreateDBCache(active);
    setNoteDraft(active.note || '');
    setMaskedDraft((active.masked_columns || []).join(', '));
    setMetrics(cached.metrics);
    setMetricErr('');
    setDbCatalogInfo(cached.dbCatalogInfo);
    setSchemaInfo(cached.schemaInfo);
    setActiveDatabase(cached.activeDatabase);
    setActiveSchema(cached.activeSchema);
    setTables(cached.tables);
    setTablesFromCache(cached.tablesFromCache);
    setTableFilter('');
    setSelectedTable(cached.selectedTable);
    setColumns(cached.columns);
    restoreEditor(cached, active.kind);
    setSchemaLoading(false);
    const targetId = active.id;
    api
      .getEphemeral(targetId)
      .then((st) => {
        if (activeIdRef.current === targetId) setEphStatus(st);
      })
      .catch(() => {});

    const now = Date.now();
    // Parallel SWR: load metrics + SQL metadata concurrently without blocking or wiping cached view
    if (!cached.metrics || now - cached.metricsAt > DB_METRICS_STALE_MS) {
      fetchMetrics(active, cached.activeDatabase, false, Boolean(cached.metrics), false);
    }
    if (active.kind !== 'redis' && !cached.metaLoaded) {
      loadInitialSQLMeta(active, cached.activeDatabase, cached.activeSchema);
    }
    return () => {
      request.current.sql++;
      request.current.schema++;
      request.current.tables++;
      request.current.columns++;
    };
  }, [active]);

  // Gentle live polling while Monitor tab is open and visible
  const isMonitorVisible = active ? (active.kind === 'redis' ? redisTab === 'monitor' : sqlTab === 'monitor') : false;
  useEffect(() => {
    if (!active || !isMonitorVisible) return;
    const timer = window.setInterval(() => {
      if (document.hidden || metricsInFlightRef.current) return;
      const c = getOrCreateDBCache(active);
      fetchMetrics(active, c.activeDatabase, true, true, false);
    }, DB_LIVE_POLL_MS);
    return () => window.clearInterval(timer);
  }, [active?.id, isMonitorVisible]);

  const loadDBCatalogs = async (cfg: DatabaseConfig, search = '', refresh = false) => {
    if (!isTwoLevelCatalog(cfg.kind)) return;
    const targetId = cfg.id;
    setDbCatalogLoading(true);
    try {
      const res = await api.dbCatalogs(targetId, search, 80, refresh);
      if (search === '') {
        getOrCreateDBCache(cfg).dbCatalogInfo = res;
      }
      if (activeIdRef.current === targetId) {
        setDbCatalogInfo(res);
      }
      if (refresh) {
        toast(`已同步 ${res.total_databases.toLocaleString()} 个数据库`);
      }
    } catch {
      // ignore if DB offline
    } finally {
      if (activeIdRef.current === targetId) setDbCatalogLoading(false);
    }
  };

  const loadSchemas = async (cfg: DatabaseConfig, search = '', refresh = false, targetDB = activeDatabase) => {
    if (cfg.kind === 'redis') return;
    const targetId = cfg.id;
    const seq = ++request.current.schema;
    setSchemaLoading(true);
    try {
      const dbArg = isTwoLevelCatalog(cfg.kind) ? targetDB : '';
      const res = await api.dbSchemas(targetId, search, 60, refresh, dbArg);
      const c = getOrCreateDBCache(cfg);
      if (seq !== request.current.schema || c.activeDatabase !== targetDB) return null;
      if (search === '') {
        c.schemaInfo = res;
      }
      if (activeIdRef.current === targetId) {
        setSchemaInfo(res);
        if (refresh && !isTwoLevelCatalog(cfg.kind)) {
          toast(`已同步 ${res.total_schemas.toLocaleString()} 个${cfg.kind === 'oracle' ? ' Schema' : '数据库'}`);
        }
        if (!search && res.default_schema && !c.activeSchema) {
          c.activeSchema = res.default_schema;
          setActiveSchema(res.default_schema);
          restoreEditor(c, cfg.kind);
        }
      }
      return res;
    } catch {
      return null;
    } finally {
      if (seq === request.current.schema) setSchemaLoading(false);
    }
  };

  const loadTablesForSchema = async (cfg: DatabaseConfig, schema: string, refresh = false, targetDB = activeDatabase) => {
    if (cfg.kind === 'redis') return;
    const targetId = cfg.id;
    const seq = ++request.current.tables;
    try {
      const dbArg = isTwoLevelCatalog(cfg.kind) ? targetDB : '';
      const res = await api.dbTables(targetId, schema, refresh, dbArg);
      const c = getOrCreateDBCache(cfg);
      if (seq !== request.current.tables || c.activeDatabase !== targetDB || c.activeSchema !== schema) return;
      c.tables = res.tables ?? [];
      c.tablesFromCache = res.from_cache;
      c.metaLoaded = true;
      if (res.schema && !schema) {
        c.activeSchema = res.schema;
      }
      if (activeIdRef.current === targetId) {
        setTables(c.tables);
        setTablesFromCache(res.from_cache);
        if (res.schema && !schema) {
          setActiveSchema(res.schema);
          restoreEditor(c, cfg.kind);
        }
      }
    } catch {
      if (seq === request.current.tables) setTables([]);
    }
  };

  const loadInitialSQLMeta = async (cfg: DatabaseConfig, targetDB: string, preferredSchema: string) => {
    if (cfg.kind === 'redis') return;
    if (isTwoLevelCatalog(cfg.kind)) {
      loadDBCatalogs(cfg, '', false);
    }
    const pending = loadSchemas(cfg, '', false, targetDB);
    const seq = request.current.schema;
    const sRes = await pending;
    if (seq !== request.current.schema) return;
    const effSchema = preferredSchema || sRes?.default_schema || defaultSchemaForCfg(cfg);
    const c = getOrCreateDBCache(cfg);
    c.activeSchema = effSchema;
    if (activeIdRef.current === cfg.id) setActiveSchema(effSchema);
    await loadTablesForSchema(cfg, effSchema, false, targetDB);
  };

  const fetchMetrics = async (
    cfg: DatabaseConfig,
    targetDB = activeDatabase,
    refresh = false,
    silent = false,
    alsoReloadMeta = true
  ) => {
    const targetId = cfg.id;
    if (!silent) setMetricErr('');
    metricsInFlightRef.current = true;
    try {
      const dbArg = isTwoLevelCatalog(cfg.kind) ? targetDB : '';
      const m = await api.dbMetrics(targetId, dbArg, refresh);
      const c = getOrCreateDBCache(cfg);
      c.metrics = m;
      c.metricsAt = Date.now();
      if (activeIdRef.current === targetId) {
        setMetrics(m);
        setMetricErr('');
      }
      if (alsoReloadMeta && cfg.kind !== 'redis') {
        loadInitialSQLMeta(cfg, targetDB, c.activeSchema);
      }
    } catch (e: any) {
      if (activeIdRef.current === targetId && !silent) {
        setMetricErr(e.message);
      }
    } finally {
      metricsInFlightRef.current = false;
    }
  };

  const handleSelectDatabase = async (nextDB: string) => {
    if (!active) return;
    const c = getOrCreateDBCache(active);
    request.current.tables++;
    c.activeDatabase = nextDB;
    c.activeSchema = '';
    c.schemaInfo = null;
    c.metaLoaded = false;
    setSchemaInfo(null);
    setActiveSchema('');
    c.selectedTable = '';
    c.columns = [];
    c.tables = [];
    c.queryRes = null;
    c.explainText = '';
    setActiveDatabase(nextDB);
    setSelectedTable('');
    setColumns([]);
    setTables([]);
    c.snapshot = undefined;
    c.queryError = '';
    restoreEditor(c, active.kind);
    const pending = loadSchemas(active, '', false, nextDB);
    const seq = request.current.schema;
    const sRes = await pending;
    if (seq !== request.current.schema) return;
    const nextSchema = sRes?.default_schema || (active.kind === 'mssql' ? 'dbo' : 'public');
    c.activeSchema = nextSchema;
    setActiveSchema(nextSchema);
    saveDBContext(active.id, {
      activeDatabase: nextDB,
      activeSchema: nextSchema,
      sqlDraft: c.drafts.get(draftKey(c)) ?? '',
    });
    restoreEditor(c, active.kind);
    await loadTablesForSchema(active, nextSchema, false, nextDB);
  };

  const handleSelectSchema = (nextSchema: string) => {
    if (!active) return;
    const c = getOrCreateDBCache(active);
    request.current.schema++;
    setSchemaLoading(false);
    c.activeSchema = nextSchema;
    saveDBContext(active.id, {
      activeDatabase: c.activeDatabase,
      activeSchema: nextSchema,
      sqlDraft: c.drafts.get(draftKey(c)) ?? '',
    });
    c.tables = [];
    c.metaLoaded = false;
    setTables([]);
    c.selectedTable = '';
    c.columns = [];
    c.queryRes = null;
    c.explainText = '';
    setActiveSchema(nextSchema);
    setSelectedTable('');
    setColumns([]);
    c.snapshot = undefined;
    c.queryError = '';
    restoreEditor(c);
    loadTablesForSchema(active, nextSchema, false, activeDatabase);
  };

  const buildSampleQuery = (kind: DatabaseConfig['kind'], tableName: string, schemaName: string): string => {
    if (kind === 'mongodb') {
      return JSON.stringify({ collection: tableName, filter: {}, limit: 20 }, null, 2);
    }
    if (kind === 'mssql') {
      const qTable = `[${tableName.replace(/\]/g, ']]')}]`;
      const prefix = schemaName ? `[${schemaName.replace(/\]/g, ']]')}].` : '';
      return `SELECT TOP (20) * FROM ${prefix}${qTable}`;
    }
    if (kind === 'oracle') {
      const qTable = `"${tableName.replace(/"/g, '""')}"`;
      return `SELECT * FROM ${qTable} WHERE ROWNUM <= 20`;
    }
    const quote = kind === 'mysql' || kind === 'clickhouse' ? String.fromCharCode(96) : '"';
    const table = quote + tableName.split(quote).join(quote + quote) + quote;
    return 'SELECT * FROM ' + table + ' LIMIT 20';
  };

  const inspectTable = async (tableName: string, forceRefresh = false) => {
    if (!active) return;
    const targetId = active.id;
    const c = getOrCreateDBCache(active);
    const dbArg = isTwoLevelCatalog(active.kind) ? activeDatabase : '';
    const pKey = tablePreviewKey(dbArg, activeSchema, tableName);
    const cached = c.tablePreviews.get(pKey);

    c.selectedTable = tableName;
    setSelectedTable(tableName);
    setTableCodeRefs(null);

    // Cache hit: 0ms instant switch with zero network requests unless user explicitly refreshes
    if (!forceRefresh && cached) {
      request.current.sql++;
      request.current.columns++;
      setRunning(false);
      setQueryErr('');
      c.columns = cached.columns;
      c.queryRes = cached.queryRes;
      c.snapshot = cached.snapshot;
      setColumns(cached.columns);
      setQueryRes(cached.queryRes);
      setSnapshot(cached.snapshot);
      setResultFromCache(true);
      setResultPane('rows');
      setSqlPage(1);
      setSqlRowFilter('');
      editSQL(cached.sql);
      return;
    }

    const seq = ++request.current.columns;
    const sampleSQL = buildSampleQuery(active.kind, tableName, activeSchema);
    editSQL(sampleSQL);
    setResultFromCache(false);
    setResultPane('rows');

    const hasCachedCols = !forceRefresh && Boolean(cached?.columns?.length);
    if (hasCachedCols && cached) {
      c.columns = cached.columns;
      setColumns(cached.columns);
    } else {
      c.columns = [];
      setColumns([]);
    }

    // Run top-20 preview query (caches result automatically) & fetch schema if not cached
    void execute(false, sampleSQL, tableName);
    if (!hasCachedCols) {
      try {
        const cols = await api.dbDescribeTable(targetId, tableName, activeSchema, dbArg);
        if (seq !== request.current.columns) return;
        c.columns = cols;
        if (activeIdRef.current === targetId) setColumns(cols);
        const existing = c.tablePreviews.get(pKey);
        if (existing) {
          c.tablePreviews.set(pKey, { ...existing, columns: cols });
        }
      } catch (e: any) {
        if (seq === request.current.columns) toast(e.message, 'err');
      }
    }
  };

  useEffect(() => {
    if (resultPane !== 'code' || !workspaceId || !selectedTable) return;
    let alive = true;
    setLoadingTableRefs(true);
    api
      .codeGraphTableImpact(workspaceId, selectedTable, 15)
      .then((res) => {
        if (alive) setTableCodeRefs(res);
      })
      .catch(() => {
        if (alive) setTableCodeRefs(null);
      })
      .finally(() => {
        if (alive) setLoadingTableRefs(false);
      });
    return () => {
      alive = false;
    };
  }, [resultPane, workspaceId, selectedTable]);

  const generateSQL = () => {
    if (!active || !selectedTable) return;
    editSQL(buildSampleQuery(active.kind, selectedTable, activeSchema));
  };

  const execute = async (explain: boolean, sqlOverride?: string, cacheForTable?: string) => {
    if (!active || (isTwoLevelCatalog(active.kind) && !activeSchema)) return;
    const sqlToRun = sqlOverride ?? sqlInput;
    const seq = ++request.current.sql;
    const c = getOrCreateDBCache(active);
    const target = [active.alias, activeDatabase, activeSchema].filter(Boolean).join(' / ');
    const dbArg = isTwoLevelCatalog(active.kind) ? activeDatabase : '';
    setRunning(true);
    setQueryErr('');
    try {
      const plan = explain ? await api.dbExplain(active.id, sqlToRun, activeSchema, dbArg) : null;
      const result = explain ? null : await api.dbQuery(active.id, sqlToRun, activeSchema, dbArg);
      if (seq !== request.current.sql) return;
      c.queryRes = result;
      c.explainText = plan?.plan ?? '';
      const snap = { sql: sqlToRun, target, time: new Date().toLocaleTimeString() };
      c.snapshot = snap;
      c.queryError = '';
      setSnapshot(snap);
      setQueryRes(result);
      setExplainText(c.explainText);
      setResultFromCache(false);
      setResultPane(explain ? 'explain' : 'rows');
      setSqlPage(1);
      setSqlRowFilter('');
      const targetTbl = cacheForTable || (sqlOverride === undefined ? selectedTable : '');
      if (!explain && result && targetTbl) {
        const pKey = tablePreviewKey(dbArg, activeSchema, targetTbl);
        const prev = c.tablePreviews.get(pKey);
        c.tablePreviews.set(pKey, {
          sql: sqlToRun,
          queryRes: result,
          columns: c.selectedTable === targetTbl && c.columns.length > 0 ? c.columns : prev?.columns ?? [],
          snapshot: snap,
          cachedAt: Date.now(),
        });
      }
    } catch (e: any) {
      if (seq !== request.current.sql) return;
      c.queryError = e.message;
      setQueryErr(e.message);
    } finally {
      if (seq === request.current.sql) setRunning(false);
    }
  };

  const copyResultJSON = async () => {
    if (!queryRes) return;
    const rows = queryRes.rows.map((r: any[]) => Object.fromEntries(queryRes.columns.map((c: string, i: number) => [c, r[i]])));
    try {
      await navigator.clipboard.writeText(JSON.stringify(rows, null, 2));
      setCopiedResultJson(true);
      setTimeout(() => setCopiedResultJson(false), 1500);
    } catch {
      toast('复制失败，请检查剪贴板权限', 'err');
      return;
    }
    toast(`已复制 ${rows.length} 条 JSON 结果`);
  };

  const openCreate = () => {
    setForm({ ...EMPTY_DB_FORM });
    setTestMsg('');
    setUriOpen(false);
    setUriDraft('');
    setUriErr('');
    setDrawerOpen(true);
  };

  const openEdit = (d: DatabaseConfig) => {
    setUriOpen(false);
    setUriDraft('');
    setUriErr('');
    setForm({
      id: d.id,
      alias: d.alias,
      kind: d.kind,
      host: d.host,
      port: d.port,
      db_name: d.db_name,
      default_schema: d.default_schema || '',
      allowed_schemas: (d.allowed_schemas || []).join(', '),
      username: d.username,
      password: '',
      clear_password: false,
      has_secret: Boolean(d.has_secret),
      tunnel_host_id: d.tunnel_host_id || '',
      proxy_url: d.proxy_url || '',
      readonly: d.readonly,
      masked_columns: (d.masked_columns || []).join(', '),
      note: d.note || '',
    });
    setTestMsg('');
    setDrawerOpen(true);
  };

  const handleTestUnsaved = async () => {
    setTestMsg('测试中...');
    try {
      const res = await api.testUnsavedDatabase({
        ...form,
        allowed_schemas: form.allowed_schemas.split(',').map((s) => s.trim()).filter(Boolean),
        masked_columns: form.masked_columns.split(',').map((s) => s.trim()).filter(Boolean),
      });
      setTestMsg(res.ok ? `✓ ${res.version || form.kind} (${res.latency_ms}ms)` : `✗ ${res.error}`);
    } catch (e: any) {
      setTestMsg(`✗ ${e.message}`);
    }
  };

  const handleSave = async () => {
    if (!form.alias.trim()) {
      toast('请填写逻辑别名', 'err');
      return;
    }
    const payload = {
      ...form,
      allowed_schemas: form.allowed_schemas.split(',').map((s) => s.trim()).filter(Boolean),
      masked_columns: form.masked_columns.split(',').map((s) => s.trim()).filter(Boolean),
    };
    try {
      if (form.id) {
        await api.updateDatabase(form.id, payload);
        dbViewCache.delete(form.id);
        toast('配置已更新');
      } else {
        const created = await api.createDatabase(workspaceId, payload);
        setActiveId(created.id);
        toast('数据源已加密保存');
      }
      setDrawerOpen(false);
      await reload();
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const saveEphemeral = async () => {
    if (!active || !ephSecret.trim()) return;
    const st = await api.setEphemeral(active.id, ephSecret.trim(), Number(ephTTL));
    setEphStatus(st);
    setEphSecret('');
    setEphOpen(false);
    toast('临时凭据已生效（仅存内存）');
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden stagger-in">
      {dbs.length === 0 ? (
        <div className="flex-1 min-h-0 overflow-y-auto">
          <div className="max-w-lg mx-auto py-12">
          <GlassCard className="p-10 text-center space-y-5">
            <div className="w-14 h-14 mx-auto rounded-2xl border border-[var(--border-bright)] bg-sky-500/10 flex items-center justify-center text-[var(--accent-cyan)]">
              <Database className="w-7 h-7" />
            </div>
            <div className="text-[17px] font-semibold">暂无数据源</div>
            <PrimaryButton onClick={openCreate} className="px-5 py-2.5">
              <Plus className="w-4 h-4" />
              添加数据源
            </PrimaryButton>
          </GlassCard>
        </div>
        </div>
      ) : (
        <>
          <TopbarSlot
            context={
              active ? (
                active.kind === 'redis' ? (
                  <UnderlineTabs
                    value={redisTab}
                    onChange={setRedisTab}
                    items={[
                      { id: 'scan', label: tx('Key 浏览', 'Key Browser'), icon: <Search className="w-3.5 h-3.5" /> },
                      { id: 'monitor', label: tx('运行监控', 'Monitor'), icon: <Activity className="w-3.5 h-3.5" /> },
                    ]}
                  />
                ) : (
                  <UnderlineTabs
                    value={sqlTab}
                    onChange={setSqlTab}
                    items={[
                      {
                        id: 'query',
                        label: active.kind === 'mongodb' ? tx('集合与查询', 'Collections & Query') : tx('表结构与查询', 'Schema & Query'),
                        icon: <Table2 className="w-3.5 h-3.5" />,
                      },
                      { id: 'monitor', label: tx('运行监控', 'Monitor'), icon: <Activity className="w-3.5 h-3.5" /> },
                    ]}
                  />
                )
              ) : null
            }
            actions={
              active ? (
                <>
                  {active.kind !== 'redis' &&
                    (active.readonly ? (
                      <HoldConfirmButton
                        tone="amber"
                        holdMs={1200}
                        icon={<Lock className="w-3 h-3" />}
                        label={tx('只读', 'Read-Only')}
                        holdLabel={tx('解锁中', 'Unlock')}
                        className="w-[76px] justify-center"
                        title={tx('当前只读保护 · 长按 1.2 秒解锁 Agent 写入权限', 'Read-only · Hold 1.2s to enable Agent writes')}
                        onConfirm={async () => {
                          try {
                            await api.updateDatabase(active.id, {
                              ...active,
                              password: '',
                              clear_password: false,
                              readonly: false,
                            } as any);
                            dbViewCache.delete(active.id);
                            await reload();
                            toast(`已解锁 ${active.alias} 写入权限（点击可一键锁回只读）`, 'info');
                          } catch (e: any) {
                            toast(e.message || '切换失败', 'err');
                          }
                        }}
                      />
                    ) : (
                      <button
                        type="button"
                        onClick={async () => {
                          try {
                            await api.updateDatabase(active.id, {
                              ...active,
                              password: '',
                              clear_password: false,
                              readonly: true,
                            } as any);
                            dbViewCache.delete(active.id);
                            await reload();
                            toast(`已恢复 ${active.alias} 只读保护`);
                          } catch (e: any) {
                            toast(e.message || '切换失败', 'err');
                          }
                        }}
                        title={tx('当前允许 Agent 写入 · 点击立即锁回只读保护', 'Writes enabled · Click to lock back to read-only')}
                        className="btn-press h-[30px] w-[76px] justify-center px-2 rounded-lg border border-amber-500/45 bg-amber-500/12 hover:bg-amber-500/20 text-amber-500 text-[12px] font-medium inline-flex items-center gap-1 cursor-pointer"
                      >
                        <LockOpen className="w-3 h-3" />
                        {tx('可写', 'RW')}
                      </button>
                    ))}
                  <TopbarButton
                    onClick={() => setNoteModalOpen(true)}
                    title={tx('配置脱敏字段与查询业务口径', 'Configure masked columns and query notes')}
                    className={maskedDraft.trim().length > 0 || noteDraft.trim().length > 0 ? 'border-emerald-500/35 text-emerald-400' : ''}
                  >
                    <ShieldCheck className="w-3.5 h-3.5" />
                    <span className="hidden xl:inline">{tx('脱敏与注释', 'Mask & Notes')}</span>
                  </TopbarButton>
                  <TopbarButton
                    onClick={() => setEphOpen(true)}
                    className={ephStatus.active ? 'border-amber-500/45 bg-amber-500/12 text-amber-400' : ''}
                    title={tx('配置临时访问凭据', 'Configure ephemeral credentials')}
                  >
                    <Clock className="w-3.5 h-3.5" />
                    <span className="hidden xl:inline">
                      {ephStatus.active ? `${Math.ceil(ephStatus.remaining_sec / 60)}m` : tx('临时凭据', 'Ephemeral')}
                    </span>
                  </TopbarButton>
                  {((active.kind === 'redis' && redisTab === 'monitor') || (active.kind !== 'redis' && sqlTab === 'monitor')) && (
                    <TopbarButton
                      onClick={() => fetchMetrics(active, activeDatabase, true, false, false)}
                      title={tx('立即采集最新监控指标', 'Refresh live metrics')}
                    >
                      <RefreshCw className="w-3.5 h-3.5 text-[var(--accent-cyan)]" />
                      <span className="hidden 2xl:inline">{tx('采集', 'Probe')}</span>
                    </TopbarButton>
                  )}
                  <TopbarButton onClick={() => openEdit(active)} title={tx('编辑数据源连接配置', 'Edit data source')}>
                    <Pencil className="w-3.5 h-3.5" />
                  </TopbarButton>
                  <ConfirmAction
                    className="h-[30px] w-[30px] inline-flex items-center justify-center border border-[var(--border-subtle)] hover:border-rose-500/40 bg-[var(--bg-surface-solid)]/85"
                    onConfirm={async () => {
                      await api.deleteDatabase(active.id);
                      reload();
                      toast(tx(`已删除 ${active.alias}`, `Deleted ${active.alias}`));
                    }}
                  />
                  <TopbarButton primary onClick={openCreate} title={tx('添加数据源', 'Add data source')}>
                    <Plus className="w-3.5 h-3.5" />
                    <span>{tx('新增', 'Add')}</span>
                  </TopbarButton>
                </>
              ) : (
                <TopbarButton primary onClick={openCreate} title={tx('添加数据源', 'Add data source')}>
                  <Plus className="w-3.5 h-3.5" />
                  <span>{tx('新增数据源', 'Add Source')}</span>
                </TopbarButton>
              )
            }
          />

          {metricErr && <div className="p-3.5 rounded-xl border border-rose-500/35 bg-rose-500/10 text-[13px] font-mono-num text-rose-400">{metricErr}</div>}

          {dbs.length > 0 && openDbTabs.length > 0 && (
            <div className="shrink-0 flex items-center justify-between gap-3 border-b border-[var(--border-subtle)]/75 pb-2">
              <div className="flex items-center gap-1 min-w-0 flex-1 overflow-x-auto no-scrollbar">
                {openDbTabs.map((d) => {
                  const isAct = active?.id === d.id;
                  const dotCls =
                    d.kind === 'redis'
                      ? 'bg-rose-400'
                      : d.kind === 'mongodb'
                        ? 'bg-emerald-400'
                        : d.kind === 'clickhouse'
                          ? 'bg-amber-400'
                          : 'bg-sky-400';
                  return (
                    <div
                      key={d.id}
                      onClick={() => setActiveId(d.id)}
                      onAuxClick={(e) => {
                        if (e.button === 1 && openDbTabs.length > 1) {
                          e.preventDefault();
                          closeDbTab(d.id);
                        }
                      }}
                      title={d.kind === 'sqlite' ? d.db_name : `${d.host}:${d.port}`}
                      className={`group relative flex items-center gap-1.5 h-[28px] pl-2.5 ${openDbTabs.length > 1 ? 'pr-1.5' : 'pr-2.5'} rounded-lg text-[12.5px] cursor-pointer transition-colors shrink-0 select-none ${
                        isAct ? 'text-[var(--text-main)] font-medium' : 'text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]/60'
                      }`}
                    >
                      {isAct && (
                        <SlidingPill
                          layoutId="db-session-tab"
                          className="rounded-lg bg-[var(--bg-surface-solid)] border border-[var(--border-bright)] shadow-[0_1px_2px_rgba(0,0,0,0.05)]"
                        />
                      )}
                      <span className={`relative z-10 w-1.5 h-1.5 rounded-full shrink-0 ${dotCls}`} />
                      <span className="relative z-10 truncate max-w-[140px]">{d.alias}</span>
                      <span className="relative z-10 text-[10px] font-code px-1 py-0.2 rounded bg-[var(--bg-subtle)] text-[var(--text-muted)]">
                        {shortBadgeForKind(d.kind)}
                      </span>
                      {openDbTabs.length > 1 && (
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            closeDbTab(d.id);
                          }}
                          title="关闭标签（中键也可关闭，不删除数据源）"
                          className="relative z-10 p-0.5 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-[var(--text-main)] opacity-50 group-hover:opacity-100 transition cursor-pointer"
                        >
                          <X className="w-3 h-3" />
                        </button>
                      )}
                    </div>
                  );
                })}

                {/* Clear, discoverable trailing '+ 切换' trigger right after last tab (TablePlus / Warp style) */}
                <ContextPickerPill
                  items={switcherItems}
                  activeId={active?.id ?? ''}
                  onSelect={setActiveId}
                  onAdd={openCreate}
                  addLabel="添加数据源"
                  searchPlaceholder="搜索或打开数据源..."
                  pinnedIds={pinnedDbIds}
                  onTogglePin={togglePinDb}
                  filterOptions={[
                    { id: 'all', label: '全部' },
                    { id: 'sql', label: 'SQL' },
                    { id: 'kv', label: 'KV/Doc' },
                  ]}
                  getItemFilterGroup={(it) => (it.badge === 'REDIS' || it.badge === 'MONGO' ? 'kv' : 'sql')}
                  customTrigger={({ open, toggle, triggerRef }) => (
                    <button
                      ref={triggerRef}
                      type="button"
                      onClick={toggle}
                      title="打开或切换其他数据源"
                      className={`h-[28px] px-2 rounded-lg border text-[12px] font-medium inline-flex items-center gap-1 transition cursor-pointer shrink-0 ${
                        open
                          ? 'bg-[var(--bg-surface-solid)] border-[var(--accent-primary)]/50 text-[var(--text-main)]'
                          : 'border-dashed border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-muted)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)]/60'
                      }`}
                    >
                      <Plus className="w-3.5 h-3.5" />
                      <span>打开</span>
                    </button>
                  )}
                />
              </div>

              {active && (
                <div className="hidden md:flex items-center gap-2 text-[11.5px] font-mono-num text-[var(--text-muted)] shrink-0">
                  <span className="truncate max-w-[260px]">
                    {active.kind === 'sqlite' ? active.db_name : `${active.host}:${active.port}`}
                  </span>
                  {active.tunnel_host_id && (
                    <span className="px-1.5 py-0.5 rounded bg-indigo-500/12 text-indigo-400 text-[10.5px] font-medium">
                      经 {hosts.find((h) => h.id === active.tunnel_host_id)?.alias || 'SSH 隧道'}
                    </span>
                  )}
                </div>
              )}
            </div>
          )}

          {active && (
            active.kind === 'redis' ? (
              <div className={`flex-1 min-h-0 flex flex-col ${redisTab === 'scan' ? 'overflow-hidden' : 'overflow-y-auto pr-1 space-y-4'}`}>
                {redisTab === 'monitor' && (
                  <div className="space-y-4">
                    <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
                      <GlassCard className="p-5"><div className="text-[12.5px] text-[var(--text-muted)]">已用内存</div><div className="mt-1.5 text-[24px] font-semibold font-mono-num text-rose-400">{metrics?.current?.used_memory_mb ?? '—'} <span className="text-[13px] text-[var(--text-muted)]">MB</span></div></GlassCard>
                      <GlassCard className="p-5"><div className="text-[12.5px] text-[var(--text-muted)]">命中率</div><div className="mt-1.5 text-[24px] font-semibold font-mono-num text-emerald-400">{metrics?.current?.hit_ratio ?? '—'}%</div></GlassCard>
                      <GlassCard onClick={() => setRedisTab('scan')} className="p-5 cursor-pointer"><div className="text-[12.5px] text-[var(--text-muted)]">Keys · 点击浏览 →</div><div className="mt-1.5 text-[24px] font-semibold font-mono-num">{metrics?.current?.total_keys ?? '—'}</div></GlassCard>
                      <GlassCard className="p-5"><div className="text-[12.5px] text-[var(--text-muted)]">Ops/s</div><div className="mt-1.5 text-[24px] font-semibold font-mono-num text-[var(--accent-cyan)]">{metrics?.current?.ops_per_sec ?? '—'}</div></GlassCard>
                    </div>
                    <GlassCard className="p-6 space-y-3">
                      <div className="flex items-center justify-between"><span className="text-[14.5px] font-semibold">Ops/s 趋势</span><span className="text-[12px] font-mono-num text-rose-400">NO KEYS *</span></div>
                      <SparkAreaChart values={(metrics?.history ?? []).map((p: any) => p.ops_per_sec)} color="#f43f5e" idSuffix="redis" />
                    </GlassCard>
                  </div>
                )}

                {redisTab === 'scan' && (
                  <div className="flex-1 min-h-0 flex flex-col gap-2.5 overflow-hidden">
                    {metrics?.current && (
                      <div className="shrink-0 px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] flex items-center justify-between gap-3 flex-wrap text-[12px] font-mono-num">
                        <div className="flex items-center gap-4 flex-wrap text-[var(--text-sub)]">
                          <span>
                            内存 <strong className="text-rose-400">{metrics.current.used_memory_mb ?? '—'} MB</strong>
                          </span>
                          <span>
                            命中率 <strong className="text-emerald-400">{metrics.current.hit_ratio ?? '—'}%</strong>
                          </span>
                          <span>
                            Keys <strong className="text-[var(--text-main)]">{metrics.current.total_keys ?? '—'}</strong>
                          </span>
                          <span>
                            Ops/s <strong className="text-[var(--accent-cyan)]">{metrics.current.ops_per_sec ?? '—'}</strong>
                          </span>
                        </div>
                        <button
                          type="button"
                          onClick={() => setRedisTab('monitor')}
                          className="text-[12px] text-[var(--text-muted)] hover:text-[var(--text-main)] transition-colors cursor-pointer"
                        >
                          查看趋势 →
                        </button>
                      </div>
                    )}
                    <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
                      <RedisBrowser
                        dbId={active.id}
                        defaultDBIndex={Number(active.db_name) || 0}
                        dbKeyCounts={metrics?.current?.db_key_counts}
                      />
                    </div>
                  </div>
                )}


              </div>
            ) : (
              <>
                {/* SQL TAB 1: PRO FULL-WIDTH SCHEMA + SQL + RESULT WORKBENCH */}
                {sqlTab === 'query' && (
                  <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-4 overflow-hidden">
                    {/* Left Compact Database / Schema & Table Explorer (3 cols, viewport-locked) */}
                    <GlassCard className="lg:col-span-3 h-full min-h-0 p-3.5 flex flex-col gap-3 overflow-hidden !bg-[var(--bg-tree)]">
                      {isTwoLevelCatalog(active.kind) ? (
                        <div className="space-y-2.5 shrink-0">
                          <div className="space-y-1.5">
                            <div className="flex items-center justify-between text-[12.5px] font-semibold text-[var(--text-sub)]">
                              <span className="flex items-center gap-1.5">
                                <Database className="w-3.5 h-3.5 text-sky-400" /> 数据库
                              </span>
                              <span className="font-mono-num text-[11.5px] text-[var(--text-muted)]">
                                {tables.length} 表 {tablesFromCache ? '· 缓存' : ''}
                              </span>
                            </div>
                            <SearchableCombobox
                              value={activeDatabase}
                              options={dbCatalogInfo?.databases ?? (activeDatabase ? [activeDatabase] : [])}
                              totalCount={dbCatalogInfo?.total_databases ?? 0}
                              matchedCount={dbCatalogInfo?.matched_count ?? 0}
                              fromCache={dbCatalogInfo?.from_cache}
                              loading={dbCatalogLoading}
                              placeholder="切换数据库"
                              searchPlaceholder="搜索库名..."
                              onSelect={handleSelectDatabase}
                              onSearch={(q) => active && loadDBCatalogs(active, q, false)}
                              onRefresh={() => {
                                if (!active) return;
                                loadDBCatalogs(active, '', true);
                                loadSchemas(active, '', true, activeDatabase);
                                loadTablesForSchema(active, activeSchema, true, activeDatabase);
                              }}
                            />
                          </div>

                          {(schemaInfo?.total_schemas ?? 0) > 1 ? (
                            <div className="space-y-1">
                              <div className="flex items-center justify-between text-[11.5px] text-[var(--text-muted)]">
                                <span className="flex items-center gap-1">
                                  <Layers className="w-3 h-3" /> Schema
                                </span>
                                <span className="font-mono-num">{schemaInfo?.total_schemas}</span>
                              </div>
                              <SearchableCombobox
                                value={activeSchema}
                                options={schemaInfo?.schemas ?? (activeSchema ? [activeSchema] : [])}
                                totalCount={schemaInfo?.total_schemas ?? 0}
                                matchedCount={schemaInfo?.matched_count ?? 0}
                                fromCache={schemaInfo?.from_cache}
                                loading={schemaLoading}
                                placeholder="选择 Schema"
                                searchPlaceholder="搜索 Schema..."
                                onSelect={handleSelectSchema}
                                onSearch={(q) => active && loadSchemas(active, q, false, activeDatabase)}
                              />
                            </div>
                          ) : (
                            <div className="flex items-center justify-between px-2.5 py-1 rounded-lg bg-[var(--bg-elevated)]/70 border border-[var(--border-subtle)] text-[11.5px] font-mono-num text-[var(--text-muted)]">
                              <span className="flex items-center gap-1.5">
                                <Layers className="w-3 h-3 text-sky-400" />
                                Schema: <strong className="text-[var(--text-sub)]">{activeSchema || (active.kind === 'mssql' ? 'dbo' : 'public')}</strong>
                              </span>
                            </div>
                          )}
                        </div>
                      ) : (
                        <div className="space-y-2 shrink-0">
                          <div className="flex items-center justify-between text-[12.5px] font-semibold text-[var(--text-sub)]">
                            <span className="flex items-center gap-1.5">
                              <Database className="w-3.5 h-3.5 text-sky-400" /> {active.kind === 'oracle' ? 'Schema' : '数据库'}
                            </span>
                            <span className="font-mono-num text-[11.5px] text-[var(--text-muted)]">
                              {tables.length} {active.kind === 'mongodb' ? '集合' : '表'} {tablesFromCache ? '· 缓存' : ''}
                            </span>
                          </div>
                          <SearchableCombobox
                            value={activeSchema}
                            options={schemaInfo?.schemas ?? (activeSchema ? [activeSchema] : [])}
                            totalCount={schemaInfo?.total_schemas ?? 0}
                            matchedCount={schemaInfo?.matched_count ?? 0}
                            fromCache={schemaInfo?.from_cache}
                            loading={schemaLoading}
                            placeholder={active.kind === 'oracle' ? '切换 Schema' : '切换数据库'}
                            searchPlaceholder={active.kind === 'oracle' ? '搜索 Schema...' : '搜索库名...'}
                            onSelect={handleSelectSchema}
                            onSearch={(q) => active && loadSchemas(active, q, false)}
                            onRefresh={() => {
                              if (!active) return;
                              loadSchemas(active, '', true);
                              loadTablesForSchema(active, activeSchema, true);
                            }}
                          />
                        </div>
                      )}

                      <div className="flex items-center gap-1.5">
                        <div className="relative flex-1">
                          <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
                          <input
                            value={tableFilter}
                            onChange={(e) => setTableFilter(e.target.value)}
                            placeholder={active.kind === 'mongodb' ? '过滤集合名...' : '过滤表名...'}
                            className="field-input py-1.5 pl-8 text-[12.5px] font-mono-num"
                          />
                        </div>
                        <button
                          onClick={() => active && loadTablesForSchema(active, activeSchema, true)}
                          title={active.kind === 'mongodb' ? '刷新当前库集合列表' : '刷新当前 Schema 表列表'}
                          className="p-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-muted)] hover:text-[var(--accent-cyan)] cursor-pointer"
                        >
                          <RefreshCw className="w-3.5 h-3.5" />
                        </button>
                      </div>

                      <div className="flex-1 overflow-y-auto space-y-1 pr-0.5 text-[14px]">
                        {filteredTables.length === 0 ? (
                          <div className="py-10 text-center text-[var(--text-muted)]">
                            {active.kind === 'mongodb' ? '暂无集合或未连接' : '暂无表或未连接'}
                          </div>
                        ) : (
                          filteredTables.map((t) => {
                            const sel = selectedTable === t.name;
                            return (
                              <button
                                key={t.schema + t.name}
                                type="button"
                                onClick={() => inspectTable(t.name)}
                                className={`w-full text-left px-2.5 py-2 rounded-lg flex items-center justify-between gap-2 transition cursor-pointer ${
                                  sel
                                    ? 'bg-[var(--bg-surface-solid)] text-[var(--text-main)] font-medium shadow-[0_1px_2px_rgba(0,0,0,0.06)] ring-1 ring-[var(--accent-border)]'
                                    : 'text-[var(--text-sub)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-main)]'
                                }`}
                              >
                                <span className="flex items-center gap-2 min-w-0">
                                  <Table2 className="w-3.5 h-3.5 shrink-0 opacity-75" />
                                  <span className="truncate">{t.name}</span>
                                </span>
                                {t.rows > 0 && (
                                  <span className="text-[11px] text-[var(--text-muted)] shrink-0">
                                    {t.rows >= 1000 ? `${(t.rows / 1000).toFixed(1)}k` : t.rows}
                                  </span>
                                )}
                              </button>
                            );
                          })
                        )}
                      </div>
                    </GlassCard>

                    {/* Right Wide SQL Editor & 4-in-1 Output Workbench (9 cols) */}
                    <div className="lg:col-span-9 h-full min-h-0 flex flex-col gap-3 min-w-0 overflow-hidden">
                      <GlassCard className="flex-1 min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
                        <div className="shrink-0 flex items-center justify-between flex-wrap gap-2">
                          <div className="flex items-center gap-2.5 text-[12px] font-mono-num text-[var(--text-muted)]">
                            <span className="text-emerald-400 font-medium">控制台只读</span>
                            {!active.readonly && <span className="text-amber-400">· 允许 Agent 写入</span>}
                            {(activeDatabase || activeSchema) && (
                              <span>
                                · {[isTwoLevelCatalog(active.kind) ? activeDatabase : '', activeSchema].filter(Boolean).join(' / ')}
                              </span>
                            )}
                            <span className="hidden sm:inline">· {/Mac|iPhone|iPad/.test(navigator.platform) ? '⌘Enter' : 'Ctrl Enter'}</span>
                          </div>
                          <div className="flex items-center gap-2">
                            {selectedTable && (
                              <button
                                type="button"
                                className="text-[12.5px] text-[var(--accent-primary)] hover:underline cursor-pointer"
                                onClick={generateSQL}
                              >
                                {active.kind === 'mongodb' ? '生成查询' : '生成 SELECT'}
                              </button>
                            )}
                            <button
                              type="button"
                              onClick={() => execute(true)}
                              className="btn-press px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] font-mono-num text-[var(--text-sub)] cursor-pointer"
                            >
                              EXPLAIN
                            </button>
                            <PrimaryButton
                              disabled={running}
                              onClick={() => execute(false)}
                              className="px-4 py-1.5 text-[12.5px] min-w-[104px] justify-center"
                            >
                              {running ? (
                                <>
                                  <Loader2 className="w-3.5 h-3.5 animate-spin" /> 执行中
                                </>
                              ) : (
                                <>
                                  <Play className="w-3.5 h-3.5" /> {active.kind === 'mongodb' ? '执行查询' : '执行 SQL'}
                                </>
                              )}
                            </PrimaryButton>
                          </div>
                        </div>

                        <textarea
                          rows={3}
                          value={sqlInput}
                          aria-label={active.kind === 'mongodb' ? '只读 MongoDB 查询' : '只读 SQL'}
                          onChange={(e) => editSQL(e.target.value)}
                          onKeyDown={(e) => {
                            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                              e.preventDefault();
                              execute(false);
                            }
                          }}
                          placeholder={
                            active.kind === 'mongodb'
                              ? '输入只读 MongoDB JSON，如 {"collection":"users","filter":{},"limit":20} 或 users.find({})'
                              : '输入只读 SQL...'
                          }
                          className="field-input font-code text-[13.5px] leading-6 resize-y shrink-0"
                        />

                        {queryErr && (
                          <div className="p-3 rounded-xl bg-rose-500/10 border border-rose-500/30 text-[12.5px] font-mono-num text-rose-400 shrink-0">
                            {queryErr}
                          </div>
                        )}

                        {/* Unified 4-in-1 Output Switcher */}
                        <div className="shrink-0 pt-1 border-t border-[var(--border-subtle)] flex items-center justify-between gap-2 flex-wrap">
                          <SegmentedTabs
                            value={resultPane}
                            onChange={setResultPane}
                            items={[
                              { id: 'rows', label: `查询结果${queryRes ? ` (${queryRes.row_count})` : ''}` },
                              { id: 'schema', label: `${active.kind === 'mongodb' ? '字段采样' : '表结构'}${selectedTable ? ` · ${selectedTable}` : ''}` },
                              { id: 'explain', label: '执行计划' },
                              ...(workspaceId && selectedTable ? [{ id: 'code' as const, label: '代码引用' }] : []),
                            ]}
                          />
                          {snapshot && resultPane === 'rows' && (
                            <details className="text-[12px] font-mono-num text-[var(--text-muted)]">
                              <summary className="cursor-pointer hover:text-[var(--text-main)]">
                                {queryErr || running || sqlInput !== snapshot.sql ? '上次成功结果' : '快照'} · {snapshot.time}
                              </summary>
                              <pre className="mt-1 p-2 rounded-lg bg-[var(--bg-base)] border border-[var(--border-subtle)] max-h-24 overflow-auto text-[11.5px]">
                                {snapshot.sql}
                              </pre>
                            </details>
                          )}
                        </div>

                        {resultPane === 'schema' && (
                          <div className="flex-1 min-h-0 overflow-auto rounded-xl border border-[var(--border-subtle)]">
                            {!selectedTable || columns.length === 0 ? (
                              <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">
                                在左侧点击任意数据表查看字段结构与注释
                              </div>
                            ) : (
                              <table className="data-grid-table w-full text-left border-collapse font-mono-num text-[13px]">
                                <thead className="bg-[var(--bg-surface-solid)] text-[var(--text-muted)] sticky top-0 z-10">
                                  <tr>
                                    <th className="py-2.5 px-4 border-b border-[var(--border-subtle)]">字段</th>
                                    <th className="py-2.5 px-4 border-b border-[var(--border-subtle)]">类型</th>
                                    <th className="py-2.5 px-4 border-b border-[var(--border-subtle)]">约束</th>
                                    <th className="py-2.5 px-4 border-b border-[var(--border-subtle)]">注释</th>
                                  </tr>
                                </thead>
                                <tbody className="divide-y divide-[var(--border-subtle)]/70">
                                  {columns.map((c) => (
                                    <tr key={c.name} className="hover:bg-[var(--bg-hover)]">
                                      <td className="py-2 px-4 text-[var(--accent-cyan)] font-medium">{c.name}</td>
                                      <td className="py-2 px-4 text-[var(--text-sub)]">{c.type}</td>
                                      <td className="py-2 px-4">
                                        {c.primary_key && <span className="text-amber-400 font-semibold mr-2">PK</span>}
                                        <span className="text-[var(--text-muted)]">{c.nullable ? 'NULL' : 'NOT NULL'}</span>
                                      </td>
                                      <td className="py-2 px-4 font-sans text-[var(--text-muted)]">{c.comment || '—'}</td>
                                    </tr>
                                  ))}
                                </tbody>
                              </table>
                            )}
                          </div>
                        )}

                        {resultPane === 'explain' && (
                          <div className="flex-1 min-h-0 overflow-auto">
                            {explainText ? (
                              <pre
                                className="p-4 rounded-xl font-mono-num text-[12.5px] leading-6 overflow-x-auto"
                                style={{ background: 'var(--terminal-bg)', color: '#94a3b8' }}
                              >
                                {explainText}
                              </pre>
                            ) : (
                              <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">
                                点击上方「EXPLAIN」查看当前 SQL 的查询执行计划
                              </div>
                            )}
                          </div>
                        )}

                        {resultPane === 'code' && (
                          <div className="flex-1 min-h-0 overflow-auto rounded-xl border border-[var(--border-subtle)]">
                            {loadingTableRefs ? (
                              <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">
                                正在从当前项目代码图谱检索表 {selectedTable} 的引用...
                              </div>
                            ) : !tableCodeRefs || tableCodeRefs.references.length === 0 ? (
                              <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">
                                当前工作区代码索引中未发现对表 <span className="font-code">{selectedTable}</span> 的引用
                              </div>
                            ) : (
                              <div className="divide-y divide-[var(--border-subtle)]/70">
                                {tableCodeRefs.references.map((ref, idx) => (
                                  <div key={`${ref.path}:${ref.line}:${idx}`} className="px-4 py-2.5 space-y-1">
                                    <div className="flex items-baseline justify-between gap-3">
                                      <span className="font-code text-[13px] text-[var(--text-main)] truncate">
                                        {ref.path}:{ref.line_range}
                                      </span>
                                      <span className="text-[12px] text-[var(--accent-primary)] shrink-0">{ref.role}</span>
                                    </div>
                                    {ref.snippet && (
                                      <div className="font-code text-[12px] text-[var(--text-muted)] truncate">{ref.snippet}</div>
                                    )}
                                  </div>
                                ))}
                              </div>
                            )}
                          </div>
                        )}

                        {resultPane === 'rows' && !queryRes && !running && (
                          <div className="flex-1 min-h-0 flex items-center justify-center text-[13px] text-[var(--text-muted)]">
                            选择左侧表或输入 SQL 执行
                          </div>
                        )}

                        {resultPane === 'rows' && queryRes && (() => {
                          const allRows: any[][] = queryRes.rows ?? [];
                          const q = sqlRowFilter.trim().toLowerCase();
                          const filteredRows = q
                            ? allRows.filter((r) => r.some((cell) => String(cell ?? '').toLowerCase().includes(q)))
                            : allRows;
                          const totalPages = Math.max(1, Math.ceil(filteredRows.length / sqlPageSize));
                          const safePage = Math.min(sqlPage, totalPages);
                          const pageStart = (safePage - 1) * sqlPageSize;
                          const pageRows = filteredRows.slice(pageStart, pageStart + sqlPageSize);
                          const mappedFiltered = filteredRows.map((r) => {
                            const obj: Record<string, any> = {};
                            queryRes.columns.forEach((col: string, ci: number) => {
                              obj[col] = r[ci];
                            });
                            return obj;
                          });

                          return (
                            <div className="flex-1 min-h-0 flex flex-col gap-2.5 overflow-hidden">
                              <div className="shrink-0 flex items-center justify-between flex-wrap gap-2 text-[12px] font-mono-num text-[var(--text-muted)]">
                                <div className="flex items-center gap-2 flex-wrap">
                                  <span>
                                    <AnimatedNumber value={queryRes.row_count} /> rows · <AnimatedNumber value={queryRes.columns.length} /> cols ·{' '}
                                    <AnimatedNumber value={queryRes.duration_ms} />ms
                                    {queryRes.masked_cols?.length ? ` · 脱敏(${queryRes.masked_cols.join(',')})` : ''}
                                  </span>
                                  {resultFromCache && (
                                    <span className="px-1.5 py-0.5 rounded-md bg-[var(--bg-elevated)] border border-[var(--border-subtle)] text-[11px] font-sans text-[var(--text-sub)]">
                                      缓存
                                    </span>
                                  )}
                                  {selectedTable && (
                                    <button
                                      type="button"
                                      disabled={running}
                                      onClick={() => inspectTable(selectedTable, true)}
                                      title="重新向数据库拉取最新数据"
                                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[11.5px] font-sans text-[var(--text-sub)] hover:text-[var(--text-main)] transition-colors cursor-pointer disabled:opacity-50"
                                    >
                                      <RefreshCw className={`w-3 h-3 ${running ? 'animate-spin text-[var(--accent-primary)]' : ''}`} />
                                      刷新
                                    </button>
                                  )}
                                </div>
                                <div className="flex items-center gap-2">
                                  <input
                                    value={sqlRowFilter}
                                    onChange={(e) => {
                                      setSqlRowFilter(e.target.value);
                                      setSqlPage(1);
                                    }}
                                    placeholder="过滤当前结果..."
                                    className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--input-bg)] text-[12px] w-40 outline-none focus:border-[var(--accent-cyan)]"
                                  />
                                  <button
                                    type="button"
                                    onClick={copyResultJSON}
                                    className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] flex items-center gap-1 cursor-pointer"
                                  >
                                    <MorphCopyIcon copied={copiedResultJson} className="w-3.5 h-3.5" />
                                    {copiedResultJson ? '已复制' : '复制 JSON'}
                                  </button>
                                </div>
                              </div>
                              <div className="relative flex-1 min-h-0 overflow-auto rounded-xl border border-[var(--border-subtle)]">
                                {running && (
                                  <div
                                    aria-hidden="true"
                                    className="pointer-events-none sticky top-0 left-0 right-0 h-[2px] z-20 -mb-[2px] bg-[var(--accent-primary)]/20 overflow-hidden"
                                  >
                                    <div className="h-full w-1/3 bg-[var(--accent-primary)] animate-pulse" />
                                  </div>
                                )}
                                <table className={`data-grid-table w-full text-left border-collapse font-mono-num text-[13.5px] transition-opacity duration-150 ${running ? 'opacity-60' : 'opacity-100'}`}>
                                  <thead className="bg-[var(--bg-surface-solid)] text-[var(--text-muted)] sticky top-0 z-10">
                                    <tr>
                                      <th className="grid-idx-col py-2 px-3 border-b border-[var(--border-subtle)] w-12 text-right">#</th>
                                      {(() => {
                                        const schemaMap = new Map<string, ColumnInfo>(columns.map((col) => [col.name, col]));
                                        const maskedSet = new Set<string>(queryRes.masked_cols ?? []);
                                        return queryRes.columns.map((c: string, cIdx: number) => {
                                          const badge = inferSqlColumnBadge(c, allRows, cIdx, schemaMap);
                                          const isMasked = maskedSet.has(c);
                                          return (
                                            <th key={c} className="py-2 px-3.5 border-b border-[var(--border-subtle)] whitespace-nowrap">
                                              <div className="inline-flex items-center gap-1.5">
                                                <span className="text-[var(--text-main)] font-semibold">{c}</span>
                                                {badge.isPK && (
                                                  <span className="px-1 py-0.5 rounded text-[9.5px] leading-none font-code font-semibold bg-amber-500/15 text-amber-500">
                                                    PK
                                                  </span>
                                                )}
                                                <span className={`px-1 py-0.5 rounded text-[9.5px] leading-none font-code font-medium ${badge.cls}`}>
                                                  {badge.tag}
                                                </span>
                                                {isMasked && (
                                                  <span className="px-1 py-0.5 rounded text-[11.5px] leading-none font-sans bg-emerald-500/12 text-emerald-500">
                                                    脱敏
                                                  </span>
                                                )}
                                              </div>
                                            </th>
                                          );
                                        });
                                      })()}
                                    </tr>
                                  </thead>
                                  <tbody className="divide-y divide-[var(--border-subtle)]">
                                    {pageRows.length === 0 ? (
                                      <tr>
                                        <td colSpan={queryRes.columns.length + 1} className="py-8 text-center text-[var(--text-muted)]">
                                          无匹配行
                                        </td>
                                      </tr>
                                    ) : (
                                      pageRows.map((row: any[], idx: number) => (
                                        <tr
                                          key={pageStart + idx}
                                          onClick={() =>
                                            setDetailModal({
                                              title: `记录详情 · ${selectedTable || active?.alias || 'SQL'}`,
                                              subtitle: queryRes.schema ? `${active?.alias} · schema: ${queryRes.schema}` : active?.alias,
                                              records: mappedFiltered,
                                              index: pageStart + idx,
                                              maskedFields: queryRes.masked_cols ?? [],
                                            })
                                          }
                                          title="点击查看完整行数据详情"
                                          className="hover:bg-sky-500/10 cursor-pointer transition-colors"
                                        >
                                          <td className="grid-idx-col py-2 px-3 text-[var(--text-muted)] text-right select-none">{pageStart + idx + 1}</td>
                                          {row.map((cell, ci) => (
                                            <td key={ci} className="py-2 px-3.5 max-w-[320px] truncate">
                                              {cell === null || cell === undefined ? (
                                                <span className="inline-block px-1.5 py-0.5 rounded text-[10.5px] leading-none font-code italic text-[var(--text-muted)]/80 bg-[var(--bg-subtle)]/85 select-none">
                                                  NULL
                                                </span>
                                              ) : cell === '' ? (
                                                <span className="text-[11px] font-code text-[var(--text-muted)]/50 select-none" title="空字符串 ('')">
                                                  ""
                                                </span>
                                              ) : (
                                                String(cell)
                                              )}
                                            </td>
                                          ))}
                                        </tr>
                                      ))
                                    )}
                                  </tbody>
                                </table>
                              </div>
                              {filteredRows.length > 0 && (
                                <PaginationBar
                                  page={safePage}
                                  pageSize={sqlPageSize}
                                  total={filteredRows.length}
                                  pageSizeOptions={[20, 50, 100]}
                                  onPageChange={setSqlPage}
                                  onPageSizeChange={(sz) => {
                                    setSqlPageSize(sz);
                                    setSqlPage(1);
                                  }}
                                />
                              )}
                            </div>
                          );
                        })()}
                      </GlassCard>
                    </div>
                  </div>
                )}

                {/* SQL TAB 2: MONITOR + SLOW QUERIES */}
                {sqlTab === 'monitor' && (
                  <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
                    <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
                      <GlassCard className="p-5"><div className="text-[12.5px] text-[var(--text-muted)]">活跃连接</div><div className="mt-1.5 text-[24px] font-semibold font-mono-num">{metrics?.current?.active_conns ?? '—'}<span className="text-[13px] text-[var(--text-muted)]">/{metrics?.current?.max_conns ?? '—'}</span></div></GlassCard>
                      <GlassCard className="p-5"><div className="text-[12.5px] text-[var(--text-muted)]">缓存命中</div><div className="mt-1.5 text-[24px] font-semibold font-mono-num text-emerald-400">{metrics?.current?.cache_hit_ratio ?? '—'}%</div></GlassCard>
                      <GlassCard className="p-5"><div className="text-[12.5px] text-[var(--text-muted)]">实时 QPS</div><div className="mt-1.5 text-[24px] font-semibold font-mono-num text-[var(--accent-cyan)]">{metrics?.current?.qps ?? '—'}</div></GlassCard>
                      <GlassCard onClick={() => setSqlTab('query')} className="p-5 cursor-pointer"><div className="text-[12.5px] text-[var(--text-muted)]">体积 · 进入查询 →</div><div className="mt-1.5 text-[24px] font-semibold font-mono-num">{metrics?.current?.size_mb ?? '—'} <span className="text-[13px] text-[var(--text-muted)]">MB</span></div></GlassCard>
                    </div>
                    <GlassCard className="p-6 space-y-3">
                      <div className="flex items-center justify-between"><span className="text-[14.5px] font-semibold">QPS 增量采样</span><span className="text-[12px] font-mono-num text-emerald-400">控制台只读</span>
                            {!active.readonly && <span>允许 Agent 写入</span>}</div>
                      <SparkAreaChart values={(metrics?.history ?? []).map((p: any) => p.qps)} color="#38bdf8" idSuffix="sql" />
                    </GlassCard>
                    {(metrics?.slow_queries?.length ?? 0) > 0 && (
                      <GlassCard className="p-5 space-y-3">
                        <div className="text-[14.5px] font-semibold">当前活跃 / 慢查询 ({metrics.slow_queries.length})</div>
                        <div className="overflow-x-auto">
                          <table className="data-grid-lite w-full text-left border-collapse font-mono-num text-[12.5px]">
                            <thead className="text-[var(--text-muted)] border-b border-[var(--border-subtle)]">
                              <tr>
                                <th className="py-2 pr-3">PID</th>
                                <th className="py-2 pr-3">状态</th>
                                <th className="py-2 pr-3">耗时</th>
                                <th className="py-2">SQL</th>
                              </tr>
                            </thead>
                            <tbody className="divide-y divide-[var(--border-subtle)]/60">
                              {metrics.slow_queries.map((sq: any, idx: number) => (
                                <tr
                                  key={sq.pid}
                                  onClick={() =>
                                    setDetailModal({
                                      title: `活跃 / 慢查询详情 · PID ${sq.pid}`,
                                      subtitle: active?.alias,
                                      records: metrics.slow_queries,
                                      index: idx,
                                    })
                                  }
                                  title="点击查看完整 SQL"
                                  className="hover:bg-sky-500/10 cursor-pointer transition-colors"
                                >
                                  <td className="py-2 pr-3 text-[var(--text-muted)]">{sq.pid}</td>
                                  <td className="py-2 pr-3 text-amber-400">{sq.state}</td>
                                  <td className="py-2 pr-3 text-rose-400">{sq.duration_ms}ms</td>
                                  <td className="py-2 text-[var(--text-sub)] truncate max-w-[600px]">{sq.query}</td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      </GlassCard>
                    )}
                  </div>
                )}

                {/* SQL TAB 3: NOTES & MASKING */}

              </>
            )
          )}
        </>
      )}

      {/* Masking & Business Semantics Drawer */}
      <CenterModal
        open={noteModalOpen && !!active}
        title={active?.kind === 'redis' ? `Key 脱敏与业务口径 · ${active?.alias ?? ''}` : `字段脱敏与查询口径 · ${active?.alias ?? ''}`}
        size="md"
        onClose={() => setNoteModalOpen(false)}
        footer={
          <div className="flex items-center justify-end gap-2">
            <SecondaryButton onClick={() => setNoteModalOpen(false)}>取消</SecondaryButton>
            <PrimaryButton
              onClick={async () => {
                if (!active) return;
                await api.updateDatabaseNote(
                  active.id,
                  noteDraft,
                  maskedDraft.split(',').map((s) => s.trim()).filter(Boolean)
                );
                await reload();
                setNoteModalOpen(false);
                toast('已保存脱敏与注释配置');
              }}
            >
              保存配置
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-3.5">
          <div className="space-y-1.5">
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)]">
              {active?.kind === 'redis' ? '脱敏 Key 前缀（逗号分隔）' : '自动脱敏列名（逗号分隔）'}
            </label>
            <input
              value={maskedDraft}
              onChange={(e) => setMaskedDraft(e.target.value)}
              className="field-input font-mono-num"
            />
          </div>
          <div className="space-y-1.5">
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)]">
              {active?.kind === 'redis' ? 'Key 命名规范与说明' : '表业务口径与查询说明'}
            </label>
            <textarea
              rows={5}
              value={noteDraft}
              onChange={(e) => setNoteDraft(e.target.value)}
              className="field-input font-mono-num text-[13px]"
            />
          </div>
        </div>
      </CenterModal>

      {/* Create / Edit DB Drawer */}
      <CenterModal
        open={drawerOpen}
        title={form.id ? `编辑数据源 · ${form.alias}` : '添加数据源'}
        subtitle={undefined}
        size="lg"
        onClose={() => setDrawerOpen(false)}
        footer={
          <div className="space-y-2.5">
            {testMsg && (
              <div
                className={`px-3 py-2 rounded-lg border text-[12px] font-mono-num leading-relaxed ${
                  testMsg.startsWith('✓')
                    ? 'border-emerald-500/35 bg-emerald-500/10 text-emerald-500'
                    : testMsg === '测试中...'
                      ? 'border-[var(--border-subtle)] bg-[var(--bg-subtle)] text-[var(--text-sub)]'
                      : 'border-rose-500/35 bg-rose-500/10 text-rose-500'
                }`}
              >
                {testMsg}
              </div>
            )}
            <div className="flex items-center justify-between">
              <SecondaryButton onClick={handleTestUnsaved}>测试连接</SecondaryButton>
              <div className="flex gap-2">
                <SecondaryButton onClick={() => setDrawerOpen(false)}>取消</SecondaryButton>
                <PrimaryButton onClick={handleSave}>保存配置</PrimaryButton>
              </div>
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          <FormSection
            action={
              !form.id && form.kind !== 'sqlite' ? (
                <button
                  type="button"
                  onClick={() => {
                    setUriOpen((v) => !v);
                    setUriErr('');
                  }}
                  className="text-[12px] font-medium text-[var(--accent-primary)] hover:underline cursor-pointer"
                >
                  {uriOpen ? '收起解析' : '粘贴连接串导入'}
                </button>
              ) : undefined
            }
          >
            <AnimatePresence initial={false}>
              {uriOpen && !form.id && form.kind !== 'sqlite' && (
                <motion.div
                  initial={{ height: 0, opacity: 0 }}
                  animate={{ height: 'auto', opacity: 1 }}
                  exit={{ height: 0, opacity: 0 }}
                  transition={{ duration: 0.18, ease: [0.16, 1, 0.3, 1] }}
                  className="overflow-hidden"
                >
                  <div className="mb-3 p-3 rounded-xl border border-[var(--accent-border)] bg-[var(--accent-soft)]/50 space-y-2">
                    <div className="flex items-center gap-2">
                      <input
                        autoFocus
                        value={uriDraft}
                        onChange={(e) => {
                          setUriDraft(e.target.value);
                          if (uriErr) setUriErr('');
                        }}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            try {
                              const parsed = parseDatabaseURI(uriDraft, form.kind);
                              setForm((prev) => ({
                                ...prev,
                                kind: parsed.kind,
                                host: parsed.host || prev.host,
                                port: parsed.port || prev.port,
                                db_name: parsed.db_name || prev.db_name,
                                default_schema: parsed.default_schema || prev.default_schema,
                                username: parsed.username || prev.username,
                                password: parsed.password || prev.password,
                                alias: prev.alias || `${shortBadgeForKind(parsed.kind).toLowerCase()}-${parsed.db_name || parsed.host}`,
                              }));
                              setUriOpen(false);
                              setUriDraft('');
                              setUriErr('');
                              toast('已自动解析连接串', 'ok');
                            } catch {
                              setUriErr('格式无法识别，请输入含协议头的标准 URI（如 postgres://user:pass@host:5432/db）');
                            }
                          }
                        }}
                        placeholder="粘贴 postgres:// · mysql:// · clickhouse:// · sqlserver:// · oracle:// · mongodb:// · redis://"
                        className="field-input flex-1 py-1.5 text-[12.5px] font-code"
                      />
                      <button
                        type="button"
                        onClick={() => {
                          try {
                            const parsed = parseDatabaseURI(uriDraft, form.kind);
                            setForm((prev) => ({
                              ...prev,
                              kind: parsed.kind,
                              host: parsed.host || prev.host,
                              port: parsed.port || prev.port,
                              db_name: parsed.db_name || prev.db_name,
                              default_schema: parsed.default_schema || prev.default_schema,
                              username: parsed.username || prev.username,
                              password: parsed.password || prev.password,
                              alias: prev.alias || `${shortBadgeForKind(parsed.kind).toLowerCase()}-${parsed.db_name || parsed.host}`,
                            }));
                            setUriOpen(false);
                            setUriDraft('');
                            setUriErr('');
                            toast('已自动解析连接串', 'ok');
                          } catch {
                            setUriErr('格式无法识别，请输入含协议头的标准 URI（如 postgres://user:pass@host:5432/db）');
                          }
                        }}
                        className="btn-press cta-primary px-3 py-1.5 rounded-lg text-[12.5px] shrink-0 cursor-pointer"
                      >
                        解析填充
                      </button>
                    </div>
                    {uriErr && <div className="text-[11.5px] text-rose-400">{uriErr}</div>}
                  </div>
                </motion.div>
              )}
            </AnimatePresence>
            {/* Row 1 (50 / 50): Alias & Engine Type */}
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField label="别名" required>
                <input
                  value={form.alias}
                  onChange={(e) => setForm({ ...form, alias: e.target.value })}
                  className="field-input font-mono-num"
                />
              </FormField>
              <FormField label="数据库类型" required>
                <AetherSelect
                  value={form.kind}
                  onChange={(val) => {
                    const k = val as DatabaseConfig['kind'];
                    setForm({ ...form, kind: k, port: defaultPortForKind(k) });
                  }}
                  options={[
                    { value: 'postgres', label: 'PostgreSQL', badge: 'SQL' },
                    { value: 'mysql', label: 'MySQL', badge: 'SQL' },
                    { value: 'clickhouse', label: 'ClickHouse', badge: 'OLAP' },
                    { value: 'mssql', label: 'SQL Server', badge: 'SQL' },
                    { value: 'oracle', label: 'Oracle', badge: 'SQL' },
                    { value: 'mongodb', label: 'MongoDB', badge: 'DOC' },
                    { value: 'redis', label: 'Redis', badge: 'KV' },
                    { value: 'sqlite', label: 'SQLite', badge: 'FILE' },
                  ]}
                />
              </FormField>
            </div>

            {form.kind === 'sqlite' ? (
              <FormField label="数据库文件路径" required>
                <div className="relative flex items-center">
                  <input
                    value={form.db_name}
                    onChange={(e) => setForm({ ...form, db_name: e.target.value })}
                    placeholder="/path/to/app.db"
                    className="field-input font-code pr-[72px]"
                  />
                  <button
                    type="button"
                    onClick={() => setSqlitePickerOpen(true)}
                    title="浏览选择本机 SQLite 文件"
                    className="absolute right-1.5 h-[26px] px-2 rounded-md text-[11.5px] font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] inline-flex items-center gap-1 cursor-pointer transition"
                  >
                    <FolderOpen className="w-3 h-3" />
                    浏览
                  </button>
                </div>
              </FormField>
            ) : (
              <>
                {/* Row 2 (75 / 25): Network Endpoint (Host + Port) */}
                <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
                  <FormField label="主机地址" required className="sm:col-span-9">
                    <input value={form.host} onChange={(e) => setForm({ ...form, host: e.target.value })} placeholder="127.0.0.1" className="field-input font-mono-num" />
                  </FormField>
                  <FormField label="端口" required hint={form.kind === 'clickhouse' ? '9000/8123' : undefined} className="sm:col-span-3">
                    <NumericInput
                      value={form.port}
                      onChange={(port) => setForm({ ...form, port })}
                      fallback={defaultPortForKind(form.kind)}
                      max={65535}
                      maxLength={5}
                    />
                  </FormField>
                </div>

                {/* Row 3 (50 / 50): Credentials — aligned with Row 1 */}
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                  <FormField label="用户名">
                    <input
                      name="dgb-db-user"
                      autoComplete="off"
                      value={form.username}
                      onChange={(e) => setForm({ ...form, username: e.target.value })}
                      className="field-input font-mono-num"
                    />
                  </FormField>
                  <FormField
                    label="密码"
                    hint={
                      form.id && form.has_secret && !form.password ? (
                        <span className="inline-flex items-center gap-1.5">
                          <span className={form.clear_password ? 'text-amber-500' : ''}>
                            {form.clear_password ? '保存时清空' : '留空不变'}
                          </span>
                          <button
                            type="button"
                            onClick={() => setForm({ ...form, clear_password: !form.clear_password })}
                            className="text-[var(--accent-primary)] hover:underline cursor-pointer"
                          >
                            {form.clear_password ? '撤销' : '清空'}
                          </button>
                        </span>
                      ) : undefined
                    }
                  >
                    <input
                      name="dgb-db-pass"
                      type="password"
                      autoComplete="new-password"
                      value={form.password}
                      onChange={(e) => setForm({ ...form, password: e.target.value, clear_password: false })}
                      placeholder={form.clear_password ? '保存时将清空密码' : undefined}
                      className="field-input font-mono-num"
                    />
                  </FormField>
                </div>

                {/* Row 4 (Full width): Target Database / Index with seamless inline picker */}
                <FormField label={form.kind === 'redis' ? 'DB 索引' : form.kind === 'oracle' ? '服务名 / SID' : '数据库名'}>
                  {form.kind === 'redis' ? (
                    <input value={form.db_name} onChange={(e) => setForm({ ...form, db_name: e.target.value })} placeholder="0" className="field-input font-mono-num" />
                  ) : (
                    <DatabaseTargetPicker
                      dbId={form.id || undefined}
                      dbKind={form.kind}
                      mode="catalog"
                      value={form.db_name}
                      onChange={(v) => setForm({ ...form, db_name: v })}
                    />
                  )}
                </FormField>
              </>
            )}
          </FormSection>

          {form.kind !== 'redis' && (
            <div className="border-t border-[var(--border-subtle)]/80 pt-3.5 flex items-center justify-between gap-4">
              <div className="text-[13px] font-medium text-[var(--text-main)]">允许 Agent 写入数据</div>
              <AetherSwitch
                checked={!form.readonly}
                onChange={(allowWrite) => setForm({ ...form, readonly: !allowWrite })}
              />
            </div>
          )}

          <CollapsibleSection
            title="高级网络、Schema 与脱敏"
            hasValue={Boolean(form.tunnel_host_id || form.proxy_url || form.default_schema || form.allowed_schemas || form.masked_columns)}
            summary={
              [
                form.tunnel_host_id ? 'SSH 隧道' : '',
                form.proxy_url ? '代理' : '',
                form.default_schema ? `schema:${form.default_schema}` : '',
                form.allowed_schemas ? '白名单' : '',
              ]
                .filter(Boolean)
                .join(' · ') || '直连 · 默认放行'
            }
          >
            {form.kind !== 'sqlite' && (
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
                    onChange={(val) => setForm({ ...form, tunnel_host_id: val })}
                    options={[
                      { value: '', label: '直连' },
                      ...hosts.map((h) => ({ value: h.id, label: `经 ${h.alias}`, badge: 'SSH', description: `${h.host}:${h.port}` })),
                    ]}
                  />
                </FormField>
                <FormField label="VPN / 代理出口" hint="可选">
                  <input value={form.proxy_url} onChange={(e) => setForm({ ...form, proxy_url: e.target.value })} placeholder="socks5://127.0.0.1:1080" className="field-input font-mono-num" />
                </FormField>
              </div>
            )}

            {form.kind !== 'redis' && (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <FormField label={form.kind === 'mongodb' ? '认证库 (authSource)' : '默认 Schema'}>
                  {form.kind === 'mongodb' ? (
                    <input
                      value={form.default_schema}
                      onChange={(e) => setForm({ ...form, default_schema: e.target.value })}
                      className="field-input font-mono-num"
                    />
                  ) : (
                    <DatabaseTargetPicker
                      dbId={form.id || undefined}
                      dbKind={form.kind}
                      mode="schema"
                      value={form.default_schema}
                      onChange={(v) => setForm({ ...form, default_schema: v })}
                    />
                  )}
                </FormField>
                <FormField label={form.kind === 'mongodb' ? '允许访问库白名单' : 'Schema 白名单'} hint="支持通配符">
                  <DatabaseTargetPicker
                    dbId={form.id || undefined}
                    dbKind={form.kind}
                    mode="schema"
                    multiple
                    value={form.allowed_schemas}
                    onChange={(v) => setForm({ ...form, allowed_schemas: v })}
                    placeholder={form.kind === 'mongodb' ? 'app_*' : 'tenant_*'}
                  />
                </FormField>
              </div>
            )}

            <FormField label="脱敏字段" hint="逗号分隔">
              <input value={form.masked_columns} onChange={(e) => setForm({ ...form, masked_columns: e.target.value })} className="field-input font-mono-num" />
            </FormField>
          </CollapsibleSection>
        </div>
      </CenterModal>

      <RecordDetailModal
        open={Boolean(detailModal)}
        title={detailModal?.title ?? '数据详情'}
        subtitle={detailModal?.subtitle}
        records={detailModal?.records ?? []}
        index={detailModal?.index ?? 0}
        maskedFields={detailModal?.maskedFields}
        onChangeIndex={(next) => setDetailModal((m) => (m ? { ...m, index: next } : null))}
        onClose={() => setDetailModal(null)}
      />

      {/* Ephemeral Credential Centered Modal */}
      <CenterModal
        open={ephOpen}
        title="临时凭据（仅存内存）"
        subtitle="不落盘，到期自动销毁"
        size="sm"
        onClose={() => setEphOpen(false)}
        footer={
          <div className="flex items-center justify-between">
            {ephStatus.active ? (
              <button
                onClick={async () => {
                  if (!active) return;
                  await api.deleteEphemeral(active.id);
                  setEphStatus({ active: false, remaining_sec: 0 });
                  setEphOpen(false);
                  toast('临时凭据已清除');
                }}
                className="text-[13.5px] text-rose-400 hover:underline cursor-pointer"
              >
                立即清除
              </button>
            ) : <span />}
            <PrimaryButton onClick={saveEphemeral}>应用</PrimaryButton>
          </div>
        }
      >
        <div className="space-y-4">
          <div>
            <label className="block text-[13px] text-[var(--text-sub)] mb-1.5">堡垒机 / 数据库短期令牌</label>
            <input name="dgb-db-eph" type="password" autoComplete="new-password" value={ephSecret} onChange={(e) => setEphSecret(e.target.value)} className="field-input font-mono-num" />
          </div>
          <div>
            <label className="block text-[13px] text-[var(--text-sub)] mb-1.5">自动过期时间</label>
            <AetherSelect
              value={ephTTL}
              onChange={setEphTTL}
              options={[
                { value: '60', label: '1 小时' },
                { value: '240', label: '4 小时' },
                { value: '480', label: '8 小时' },
              ]}
            />
          </div>
        </div>
      </CenterModal>

      <FolderPickerModal
        open={sqlitePickerOpen}
        mode="file"
        fileHint="sqlite"
        initialPath={form.db_name || ''}
        onClose={() => setSqlitePickerOpen(false)}
        onSelect={(p) => setForm((prev) => ({ ...prev, db_name: p }))}
      />

      <QuickSSHModal
        open={quickSSHOpen}
        onClose={() => setQuickSSHOpen(false)}
        onCreated={(created) => {
          setHosts((prev) => (prev.some((h) => h.id === created.id) ? prev : [...prev, created]));
          setForm((prev) => ({ ...prev, tunnel_host_id: created.id }));
        }}
      />
    </div>
  );
}
