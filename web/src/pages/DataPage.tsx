import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  Clock,
  Copy,
  Database,
  Layers,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  Table2,
} from 'lucide-react';
import { api, type ColumnInfo, type DatabaseConfig, type DatabaseListResult, type EphemeralStatus, type SchemaListResult, type SSHHost } from '../lib/api';
import {
  AetherSelect,
  AetherSwitch,
  CenterModal,
  ChoicePills,
  CollapsibleSection,
  ConfirmAction,
  FormField,
  FormSection,
  GlassCard,
  PaginationBar,
  PrimaryButton,
  SearchableCombobox,
  SegmentedTabs,
  SparkAreaChart,
  useToast,
} from '../components/Primitives';
import { RecordDetailModal } from '../components/RecordDetailModal';
import { DatabaseTargetPicker } from '../components/ResourcePickers';
import { AssetSwitcherBar, type AssetSwitcherItem, type AssetSwitcherTag } from '../components/AssetSwitcherBar';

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
  tunnel_host_id: '',
  proxy_url: '',
  readonly: true,
  masked_columns: 'phone, id_card, password',
  note: '',
};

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
  sqlInput: string;
  queryRes: any;
  explainText: string;
  scanPattern: string;
  scanRes: { cursor: number; keys: any[] } | null;
}

const dbViewCache = new Map<string, DBViewCache>();
let lastActiveDbId = '';
const DB_METRICS_STALE_MS = 12_000;
const DB_LIVE_POLL_MS = 12_000;

function getOrCreateDBCache(cfg: DatabaseConfig): DBViewCache {
  let c = dbViewCache.get(cfg.id);
  if (!c) {
    const initDB = cfg.kind === 'postgres' ? cfg.db_name || 'postgres' : cfg.db_name || '';
    const initSchema = cfg.default_schema || (cfg.kind === 'postgres' ? 'public' : cfg.kind === 'sqlite' ? 'main' : cfg.db_name || '');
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
      sqlInput: 'SELECT 1 AS ok',
      queryRes: null,
      explainText: '',
      scanPattern: '*',
      scanRes: null,
    };
    dbViewCache.set(cfg.id, c);
  }
  return c;
}

export function DataPage({ workspaceId }: { workspaceId: string }) {
  const toast = useToast();
  const [dbs, setDbs] = useState<DatabaseConfig[]>([]);
  const [hosts, setHosts] = useState<SSHHost[]>([]);
  const [activeId, setActiveId] = useState<string>(lastActiveDbId);
  const [sqlTab, setSqlTab] = useState<'monitor' | 'query' | 'note'>('query');
  const [redisTab, setRedisTab] = useState<'monitor' | 'scan' | 'note'>('monitor');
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
  const [explainText, setExplainText] = useState('');
  const [queryErr, setQueryErr] = useState('');

  const [scanPattern, setScanPattern] = useState('*');
  const [scanRes, setScanRes] = useState<{ cursor: number; keys: any[] } | null>(null);
  const [scanPage, setScanPage] = useState(1);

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

  const active = dbs.find((d) => d.id === activeId) ?? dbs[0];
  activeIdRef.current = active?.id ?? '';

  const switcherItems = useMemo<AssetSwitcherItem[]>(
    () =>
      dbs.map((d) => {
        const isRedis = d.kind === 'redis';
        const shortKind = d.kind === 'postgres' ? 'PG' : d.kind.toUpperCase();
        const tags: AssetSwitcherTag[] = [];
        if (!isRedis && !d.readonly) tags.push({ label: '可写', tone: 'amber' });
        if (d.tunnel_host_id) tags.push({ label: '跳板', tone: 'indigo' });
        if (d.proxy_url) tags.push({ label: '代理', tone: 'amber' });
        return {
          id: d.id,
          label: d.alias,
          subtitle: d.kind === 'sqlite' ? d.db_name : `${d.host}:${d.port}${d.db_name ? `/${d.db_name}` : ''}`,
          badge: shortKind,
          dotClass: isRedis ? 'bg-rose-400' : 'bg-sky-400',
          activeClass: isRedis ? 'border-rose-500/45 bg-rose-500/10' : 'border-sky-500/45 bg-sky-500/10',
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

  useEffect(() => {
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
    setSqlInput(cached.sqlInput);
    setQueryRes(cached.queryRes);
    setExplainText(cached.explainText);
    setQueryErr('');
    setScanPattern(cached.scanPattern);
    setScanRes(cached.scanRes);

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
  }, [active?.id]);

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
    if (cfg.kind !== 'postgres') return;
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
    setSchemaLoading(true);
    try {
      const dbArg = cfg.kind === 'postgres' ? targetDB : '';
      const res = await api.dbSchemas(targetId, search, 60, refresh, dbArg);
      const c = getOrCreateDBCache(cfg);
      if (search === '') {
        c.schemaInfo = res;
      }
      if (activeIdRef.current === targetId) {
        setSchemaInfo(res);
        if (refresh && cfg.kind !== 'postgres') {
          toast(`已同步 ${res.total_schemas.toLocaleString()} 个数据库`);
        }
        if (res.default_schema && (!c.activeSchema || (res.schemas.length > 0 && !res.schemas.includes(c.activeSchema)))) {
          c.activeSchema = res.default_schema;
          setActiveSchema(res.default_schema);
        }
      }
      return res;
    } catch {
      return null;
    } finally {
      if (activeIdRef.current === targetId) setSchemaLoading(false);
    }
  };

  const loadTablesForSchema = async (cfg: DatabaseConfig, schema: string, refresh = false, targetDB = activeDatabase) => {
    if (cfg.kind === 'redis') return;
    const targetId = cfg.id;
    try {
      const dbArg = cfg.kind === 'postgres' ? targetDB : '';
      const res = await api.dbTables(targetId, schema, refresh, dbArg);
      const c = getOrCreateDBCache(cfg);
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
        }
      }
    } catch {
      if (activeIdRef.current === targetId) setTables([]);
    }
  };

  const loadInitialSQLMeta = async (cfg: DatabaseConfig, targetDB: string, preferredSchema: string) => {
    if (cfg.kind === 'redis') return;
    if (cfg.kind === 'postgres') {
      loadDBCatalogs(cfg, '', false);
    }
    const sRes = await loadSchemas(cfg, '', false, targetDB);
    const effSchema =
      preferredSchema ||
      sRes?.default_schema ||
      cfg.default_schema ||
      (cfg.kind === 'postgres' ? 'public' : cfg.kind === 'sqlite' ? 'main' : cfg.db_name || '');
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
      const dbArg = cfg.kind === 'postgres' ? targetDB : '';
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
    c.activeDatabase = nextDB;
    c.selectedTable = '';
    c.columns = [];
    c.tables = [];
    c.queryRes = null;
    c.explainText = '';
    setActiveDatabase(nextDB);
    setSelectedTable('');
    setColumns([]);
    setTables([]);
    setQueryRes(null);
    setExplainText('');
    setQueryErr('');
    const sRes = await loadSchemas(active, '', false, nextDB);
    const nextSchema = sRes?.default_schema || 'public';
    c.activeSchema = nextSchema;
    if (activeIdRef.current === active.id) setActiveSchema(nextSchema);
    await loadTablesForSchema(active, nextSchema, false, nextDB);
  };

  const handleSelectSchema = (nextSchema: string) => {
    if (!active) return;
    const c = getOrCreateDBCache(active);
    c.activeSchema = nextSchema;
    c.selectedTable = '';
    c.columns = [];
    c.queryRes = null;
    c.explainText = '';
    setActiveSchema(nextSchema);
    setSelectedTable('');
    setColumns([]);
    setQueryRes(null);
    setExplainText('');
    setQueryErr('');
    loadTablesForSchema(active, nextSchema, false, activeDatabase);
  };

  const inspectTable = async (tableName: string) => {
    if (!active) return;
    const targetId = active.id;
    const nextSQL = `SELECT * FROM ${tableName} LIMIT 50`;
    const c = getOrCreateDBCache(active);
    c.selectedTable = tableName;
    c.sqlInput = nextSQL;
    setSelectedTable(tableName);
    setColsExpanded(true);
    setSqlInput(nextSQL);
    try {
      const dbArg = active.kind === 'postgres' ? activeDatabase : '';
      const cols = await api.dbDescribeTable(targetId, tableName, activeSchema, dbArg);
      c.columns = cols;
      if (activeIdRef.current === targetId) setColumns(cols);
    } catch (e: any) {
      if (activeIdRef.current === targetId) toast(e.message, 'err');
    }
  };

  const runSQL = async () => {
    if (!active) return;
    const targetId = active.id;
    const c = getOrCreateDBCache(active);
    c.sqlInput = sqlInput;
    setQueryErr('');
    setExplainText('');
    try {
      const dbArg = active.kind === 'postgres' ? activeDatabase : '';
      const res = await api.dbQuery(targetId, sqlInput, activeSchema, dbArg);
      c.queryRes = res;
      c.explainText = '';
      if (activeIdRef.current === targetId) {
        setQueryRes(res);
        setSqlPage(1);
        setSqlRowFilter('');
      }
    } catch (e: any) {
      if (activeIdRef.current === targetId) setQueryErr(e.message);
    }
  };

  const runExplain = async () => {
    if (!active) return;
    const targetId = active.id;
    const c = getOrCreateDBCache(active);
    c.sqlInput = sqlInput;
    setQueryErr('');
    setQueryRes(null);
    try {
      const dbArg = active.kind === 'postgres' ? activeDatabase : '';
      const res = await api.dbExplain(targetId, sqlInput, activeSchema, dbArg);
      c.explainText = res.plan;
      c.queryRes = null;
      if (activeIdRef.current === targetId) setExplainText(res.plan);
    } catch (e: any) {
      if (activeIdRef.current === targetId) setQueryErr(e.message);
    }
  };

  const runScan = async (cursor = 0) => {
    if (!active) return;
    const targetId = active.id;
    const c = getOrCreateDBCache(active);
    c.scanPattern = scanPattern;
    setMetricErr('');
    try {
      const res = await api.redisScan(targetId, scanPattern || '*', cursor);
      c.scanRes = res;
      if (activeIdRef.current === targetId) {
        setScanRes(res);
        setScanPage((p) => (cursor === 0 ? 1 : p + 1));
      }
    } catch (e: any) {
      if (activeIdRef.current === targetId) setMetricErr(e.message);
    }
  };

  const copyResultJSON = async () => {
    if (!queryRes) return;
    const rows = queryRes.rows.map((r: any[]) => Object.fromEntries(queryRes.columns.map((c: string, i: number) => [c, r[i]])));
    await navigator.clipboard.writeText(JSON.stringify(rows, null, 2)).catch(() => {});
    toast(`已复制 ${rows.length} 条 JSON 结果`);
  };

  const openCreate = () => {
    setForm({ ...EMPTY_DB_FORM });
    setTestMsg('');
    setDrawerOpen(true);
  };

  const openEdit = (d: DatabaseConfig) => {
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
          {/* Compact Full-Width Top Data Source Strip */}
          <div className="shrink-0 glass-card rounded-2xl p-3 space-y-2.5">
            <AssetSwitcherBar
              items={switcherItems}
              activeId={active?.id ?? ''}
              onSelect={setActiveId}
              onAdd={openCreate}
              addLabel="添加"
              searchPlaceholder="搜索库名、类型、地址或备注..."
            />

            {active && (
              <div className="pt-2.5 border-t border-[var(--border-subtle)] flex items-center justify-between flex-wrap gap-3">
                {active.kind === 'redis' ? (
                  <SegmentedTabs
                    tone="rose"
                    value={redisTab}
                    onChange={setRedisTab}
                    items={[
                      { id: 'monitor', label: '运行监控' },
                      { id: 'scan', label: 'SCAN 浏览' },
                      { id: 'note', label: '口径与脱敏' },
                    ]}
                  />
                ) : (
                  <SegmentedTabs
                    value={sqlTab}
                    onChange={setSqlTab}
                    items={[
                      { id: 'query', label: '表结构与查询' },
                      { id: 'monitor', label: '运行监控' },
                      { id: 'note', label: '口径与脱敏' },
                    ]}
                  />
                )}

                <div className="flex items-center gap-2 flex-wrap">
                  <span className="hidden md:inline text-[12px] font-mono-num text-[var(--text-muted)] mr-1">
                    {active.kind === 'sqlite' ? active.db_name : `${active.host}:${active.port}`}
                  </span>
                  {active.kind !== 'redis' && (
                    <button
                      type="button"
                      onClick={() => openEdit(active)}
                      title="点击在编辑抽屉中切换只读 / 允许写入开关"
                      className={`btn-press px-2.5 py-1.5 rounded-xl border text-[12px] font-medium cursor-pointer ${
                        active.readonly
                          ? 'border-[var(--border-subtle)] text-[var(--text-sub)] hover:border-[var(--border-bright)]'
                          : 'border-amber-500/45 bg-amber-500/12 text-amber-500'
                      }`}
                    >
                      {active.readonly ? '只读' : '可写'}
                    </button>
                  )}
                  <button
                    onClick={() => setEphOpen(true)}
                    className={`btn-press px-2.5 py-1.5 rounded-xl border text-[12.5px] font-mono-num flex items-center gap-1.5 cursor-pointer ${
                      ephStatus.active
                        ? 'border-amber-500/45 bg-amber-500/12 text-amber-400'
                        : 'border-[var(--border-subtle)] text-[var(--text-sub)] hover:border-[var(--border-bright)]'
                    }`}
                  >
                    <Clock className="w-3.5 h-3.5" />
                    {ephStatus.active ? `临时凭据 ${Math.ceil(ephStatus.remaining_sec / 60)}m` : '临时凭据'}
                  </button>
                  <button
                    onClick={() => fetchMetrics(active, activeDatabase, true, false, false)}
                    className="btn-press px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] font-mono-num text-[var(--accent-cyan)] flex items-center gap-1.5 cursor-pointer"
                  >
                    <RefreshCw className="w-3.5 h-3.5" /> 采集
                  </button>
                  <button
                    onClick={() => openEdit(active)}
                    className="btn-press px-2.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1 cursor-pointer"
                  >
                    <Pencil className="w-3.5 h-3.5" /> 编辑
                  </button>
                  <ConfirmAction
                    onConfirm={async () => {
                      await api.deleteDatabase(active.id);
                      reload();
                      toast(`已删除 ${active.alias}`);
                    }}
                  />
                </div>
              </div>
            )}
          </div>

          {metricErr && <div className="p-3.5 rounded-xl border border-rose-500/35 bg-rose-500/10 text-[13px] font-mono-num text-rose-400">{metricErr}</div>}

          {active && (
            active.kind === 'redis' ? (
              <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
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
                  <GlassCard className="p-5 space-y-4">
                    <div className="flex gap-2.5">
                      <input
                        value={scanPattern}
                        onChange={(e) => setScanPattern(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && runScan(0)}
                        placeholder="输入 Key 匹配前缀，例如 session:* 或 order:*"
                        className="field-input font-mono-num"
                      />
                      <button onClick={() => runScan(0)} className="btn-press px-5 py-2 rounded-xl border border-[var(--border-bright)] bg-rose-500/15 text-[14px] font-medium text-rose-400 shrink-0 cursor-pointer">
                        SCAN
                      </button>
                      {scanRes && scanPage > 1 && (
                        <button onClick={() => runScan(0)} className="btn-press px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[13px] font-mono-num text-[var(--text-sub)] shrink-0 cursor-pointer">
                          回到第 1 页
                        </button>
                      )}
                      {scanRes && scanRes.cursor > 0 && (
                        <button onClick={() => runScan(scanRes.cursor)} className="btn-press px-4 py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[13px] font-mono-num text-[var(--text-sub)] shrink-0 cursor-pointer">
                          第 {scanPage} 页 · 下一页 →
                        </button>
                      )}
                    </div>
                    {scanRes ? (
                      <div className="divide-y divide-[var(--border-subtle)] font-mono-num text-[13.5px] max-h-[540px] overflow-y-auto">
                        {scanRes.keys.map((k, idx) => (
                          <div
                            key={k.key}
                            onClick={() =>
                              setDetailModal({
                                title: `Redis Key 详情 · ${k.key}`,
                                subtitle: active?.alias,
                                records: scanRes.keys,
                                index: idx,
                              })
                            }
                            title="点击查看完整 Key 与 Value 详情"
                            className="py-3 px-2.5 flex items-center justify-between gap-4 hover:bg-rose-500/10 rounded-lg cursor-pointer transition-colors"
                          >
                            <div className="min-w-0">
                              <div className="truncate font-semibold">{k.key}</div>
                              {k.value && <div className="text-[12.5px] text-[var(--text-muted)] truncate mt-0.5">{k.value}</div>}
                            </div>
                            <div className="flex items-center gap-3 shrink-0 text-[12px]">
                              <span className="px-2 py-0.5 rounded bg-sky-500/12 text-[var(--accent-cyan)]">{k.type}</span>
                              <span className="text-amber-400">TTL {k.ttl_sec}s</span>
                            </div>
                          </div>
                        ))}
                      </div>
                    ) : (
                      <div className="py-12 text-center text-[13.5px] text-[var(--text-muted)]">输入前缀后点击 SCAN</div>
                    )}
                  </GlassCard>
                )}

                {redisTab === 'note' && (
                  <GlassCard className="p-6 space-y-4">
                    <div className="flex items-center justify-between">
                      <span className="text-[15px] font-semibold">Key 口径与脱敏</span>
                      <button
                        onClick={async () => {
                          await api.updateDatabaseNote(active.id, noteDraft, maskedDraft.split(',').map((s) => s.trim()).filter(Boolean));
                          reload();
                          toast('已保存');
                        }}
                        className="btn-press px-4 py-1.5 rounded-xl border border-[var(--border-bright)] text-[13px] text-[var(--accent-cyan)] cursor-pointer"
                      >
                        保存
                      </button>
                    </div>
                    <input value={maskedDraft} onChange={(e) => setMaskedDraft(e.target.value)} placeholder="脱敏前缀: session:, token:" className="field-input font-mono-num" />
                    <textarea rows={4} value={noteDraft} onChange={(e) => setNoteDraft(e.target.value)} placeholder="Key 前缀业务说明" className="field-input font-mono-num text-[13.5px]" />
                  </GlassCard>
                )}
              </div>
            ) : (
              <>
                {/* SQL TAB 1: PRO FULL-WIDTH SCHEMA + SQL + RESULT WORKBENCH */}
                {sqlTab === 'query' && (
                  <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-4 overflow-hidden">
                    {/* Left Compact Database / Schema & Table Explorer (3 cols, viewport-locked) */}
                    <GlassCard className="lg:col-span-3 h-full min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
                      {active.kind === 'postgres' ? (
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
                                Schema: <strong className="text-[var(--text-sub)]">{activeSchema || 'public'}</strong>
                              </span>
                            </div>
                          )}
                        </div>
                      ) : (
                        <div className="space-y-2 shrink-0">
                          <div className="flex items-center justify-between text-[12.5px] font-semibold text-[var(--text-sub)]">
                            <span className="flex items-center gap-1.5">
                              <Database className="w-3.5 h-3.5 text-sky-400" /> 数据库
                            </span>
                            <span className="font-mono-num text-[11.5px] text-[var(--text-muted)]">
                              {tables.length} 表 {tablesFromCache ? '· 缓存' : ''}
                            </span>
                          </div>
                          <SearchableCombobox
                            value={activeSchema}
                            options={schemaInfo?.schemas ?? (activeSchema ? [activeSchema] : [])}
                            totalCount={schemaInfo?.total_schemas ?? 0}
                            matchedCount={schemaInfo?.matched_count ?? 0}
                            fromCache={schemaInfo?.from_cache}
                            loading={schemaLoading}
                            placeholder="切换数据库"
                            searchPlaceholder="搜索库名..."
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
                            placeholder="过滤表名..."
                            className="field-input py-1.5 pl-8 text-[12.5px] font-mono-num"
                          />
                        </div>
                        <button
                          onClick={() => active && loadTablesForSchema(active, activeSchema, true)}
                          title="刷新当前 Schema 表列表"
                          className="p-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-muted)] hover:text-[var(--accent-cyan)] cursor-pointer"
                        >
                          <RefreshCw className="w-3.5 h-3.5" />
                        </button>
                      </div>

                      <div className="flex-1 overflow-y-auto space-y-1 pr-0.5 text-[14px]">
                        {filteredTables.length === 0 ? (
                          <div className="py-10 text-center text-[var(--text-muted)]">暂无表或未连接</div>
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
                                    ? 'bg-sky-500/14 text-[var(--accent-cyan)] font-semibold'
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

                    {/* Right Wide SQL Editor, Columns & Full Result Table (9 cols) */}
                    <div className="lg:col-span-9 h-full min-h-0 flex flex-col gap-3 min-w-0 overflow-hidden">
                      {selectedTable && columns.length > 0 && (
                        <GlassCard className="shrink-0 overflow-hidden">
                          <button
                            type="button"
                            onClick={() => setColsExpanded((v) => !v)}
                            className="w-full px-5 py-3 flex items-center justify-between text-[13px] font-mono-num bg-[var(--bg-elevated)]/55 hover:bg-[var(--bg-hover)] cursor-pointer transition"
                          >
                            <span className="flex items-center gap-2 font-semibold text-[var(--text-main)]">
                              {colsExpanded ? <ChevronDown className="w-4 h-4 text-sky-400" /> : <ChevronRight className="w-4 h-4 text-[var(--text-muted)]" />}
                              {activeSchema ? `${activeSchema}.` : ''}{selectedTable}
                              <span className="text-[11.5px] font-normal text-[var(--text-muted)]">({columns.length} 字段)</span>
                            </span>
                            <span className="text-[11.5px] text-[var(--text-muted)]">{colsExpanded ? '收起结构' : '展开结构'}</span>
                          </button>
                          {colsExpanded && (
                            <div className="px-5 py-3 border-t border-[var(--border-subtle)] overflow-x-auto max-h-[210px]">
                              <table className="w-full text-left border-collapse font-mono-num text-[12.5px]">
                                <thead className="text-[var(--text-muted)]">
                                  <tr>
                                    <th className="py-1.5 pr-4">字段</th>
                                    <th className="py-1.5 pr-4">类型</th>
                                    <th className="py-1.5 pr-4">约束</th>
                                    <th className="py-1.5">注释</th>
                                  </tr>
                                </thead>
                                <tbody className="divide-y divide-[var(--border-subtle)]/60">
                                  {columns.map((c) => (
                                    <tr key={c.name} className="hover:bg-[var(--bg-hover)]">
                                      <td className="py-1.5 pr-4 text-[var(--accent-cyan)] font-medium">{c.name}</td>
                                      <td className="py-1.5 pr-4 text-[var(--text-sub)]">{c.type}</td>
                                      <td className="py-1.5 pr-4">
                                        {c.primary_key && <span className="px-1.5 py-0.2 rounded bg-amber-500/15 text-amber-400 mr-1">PK</span>}
                                        <span className="text-[var(--text-muted)]">{c.nullable ? 'NULL' : 'NOT NULL'}</span>
                                      </td>
                                      <td className="py-1.5 font-sans text-[var(--text-muted)]">{c.comment || '—'}</td>
                                    </tr>
                                  ))}
                                </tbody>
                              </table>
                            </div>
                          )}
                        </GlassCard>
                      )}

                      <GlassCard className="flex-1 min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
                        <div className="shrink-0 flex items-center justify-between flex-wrap gap-2">
                          <div className="flex items-center gap-2 text-[12.5px] font-mono-num">
                            <span className="px-2 py-0.5 rounded bg-emerald-500/12 text-emerald-400">READ ONLY</span>
                            {active.kind === 'postgres' && activeDatabase && (
                              <span className="px-2 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent-primary)]">db: {activeDatabase}</span>
                            )}
                            {activeSchema && (
                              <span className="px-2 py-0.5 rounded bg-sky-500/12 text-sky-400">schema: {activeSchema}</span>
                            )}
                            <span className="text-[var(--text-muted)] hidden sm:inline">⌘Enter</span>
                          </div>
                          <div className="flex items-center gap-2">
                            <button
                              onClick={runExplain}
                              className="btn-press px-3.5 py-1.5 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[13px] font-mono-num text-[var(--text-sub)] cursor-pointer"
                            >
                              EXPLAIN
                            </button>
                            <PrimaryButton onClick={runSQL} className="px-4 py-1.5 text-[13px]">
                              <Play className="w-3.5 h-3.5" /> 执行 SQL
                            </PrimaryButton>
                          </div>
                        </div>

                        <textarea
                          rows={3}
                          value={sqlInput}
                          onChange={(e) => setSqlInput(e.target.value)}
                          onKeyDown={(e) => {
                            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                              e.preventDefault();
                              runSQL();
                            }
                          }}
                          placeholder="输入只读 SQL..."
                          className="field-input font-code text-[14px] leading-6 resize-y"
                        />

                        {queryErr && <div className="p-3 rounded-xl bg-rose-500/10 border border-rose-500/30 text-[13px] font-mono-num text-rose-400">{queryErr}</div>}

                        {explainText && (
                          <pre className="p-4 rounded-xl font-mono-num text-[12.5px] leading-6 overflow-x-auto" style={{ background: 'var(--terminal-bg)', color: '#94a3b8' }}>
                            {explainText}
                          </pre>
                        )}

                        {queryRes && (() => {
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
                            <div className="flex-1 min-h-0 flex flex-col gap-2.5 pt-1 overflow-hidden">
                              <div className="shrink-0 flex items-center justify-between flex-wrap gap-2 text-[12.5px] font-mono-num text-[var(--text-muted)]">
                                <div className="flex items-center gap-2 flex-wrap">
                                  {queryRes.database && active.kind === 'postgres' && (
                                    <span className="px-2 py-0.5 rounded bg-[var(--accent-soft)] text-[var(--accent-primary)]">db: {queryRes.database}</span>
                                  )}
                                  {queryRes.schema && (
                                    <span className="px-2 py-0.5 rounded bg-sky-500/12 text-sky-400">schema: {queryRes.schema}</span>
                                  )}
                                  <span>
                                    {queryRes.row_count} rows · {queryRes.duration_ms}ms
                                    {queryRes.masked_cols?.length ? ` · 脱敏(${queryRes.masked_cols.join(',')})` : ''}
                                  </span>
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
                                    onClick={copyResultJSON}
                                    className="px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] flex items-center gap-1 cursor-pointer"
                                  >
                                    <Copy className="w-3.5 h-3.5" /> 复制 JSON
                                  </button>
                                </div>
                              </div>
                              <div className="flex-1 min-h-0 overflow-auto rounded-xl border border-[var(--border-subtle)]">
                                <table className="w-full text-left border-collapse font-mono-num text-[14px]">
                                  <thead className="bg-[var(--bg-surface-solid)] text-[var(--text-muted)] sticky top-0 z-10">
                                    <tr>
                                      <th className="py-2.5 px-3 border-b border-[var(--border-subtle)] w-12 text-right">#</th>
                                      {queryRes.columns.map((c: string) => (
                                        <th key={c} className="py-2.5 px-3.5 border-b border-[var(--border-subtle)] whitespace-nowrap">
                                          {c}
                                        </th>
                                      ))}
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
                                          <td className="py-2.5 px-3 text-[var(--text-muted)] text-right select-none">{pageStart + idx + 1}</td>
                                          {row.map((cell, ci) => (
                                            <td key={ci} className="py-2.5 px-3.5 max-w-[320px] truncate">
                                              {cell === null || cell === undefined ? (
                                                <span className="text-[var(--text-muted)] italic">NULL</span>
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
                      <div className="flex items-center justify-between"><span className="text-[14.5px] font-semibold">QPS 增量采样</span><span className="text-[12px] font-mono-num text-emerald-400">READ ONLY</span></div>
                      <SparkAreaChart values={(metrics?.history ?? []).map((p: any) => p.qps)} color="#38bdf8" idSuffix="sql" />
                    </GlassCard>
                    {(metrics?.slow_queries?.length ?? 0) > 0 && (
                      <GlassCard className="p-5 space-y-3">
                        <div className="text-[14.5px] font-semibold">当前活跃 / 慢查询 ({metrics.slow_queries.length})</div>
                        <div className="overflow-x-auto">
                          <table className="w-full text-left border-collapse font-mono-num text-[12.5px]">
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
                {sqlTab === 'note' && (
                  <div className="flex-1 min-h-0 overflow-y-auto pr-1">
                    <GlassCard className="p-6 space-y-4">
                    <div className="flex items-center justify-between">
                      <span className="text-[15px] font-semibold">口径与脱敏</span>
                      <button
                        onClick={async () => {
                          await api.updateDatabaseNote(active.id, noteDraft, maskedDraft.split(',').map((s) => s.trim()).filter(Boolean));
                          reload();
                          toast('已保存');
                        }}
                        className="btn-press px-4 py-1.5 rounded-xl border border-[var(--border-bright)] text-[13px] text-[var(--accent-cyan)] cursor-pointer"
                      >
                        保存
                      </button>
                    </div>
                    <input value={maskedDraft} onChange={(e) => setMaskedDraft(e.target.value)} placeholder="脱敏字段: phone, id_card" className="field-input font-mono-num" />
                      <textarea rows={5} value={noteDraft} onChange={(e) => setNoteDraft(e.target.value)} placeholder="查询口径说明" className="field-input font-mono-num text-[13.5px]" />
                    </GlassCard>
                  </div>
                )}
              </>
            )
          )}
        </>
      )}

      {/* Create / Edit DB Drawer */}
      <CenterModal
        open={drawerOpen}
        title={form.id ? `编辑数据源 · ${form.alias}` : '添加数据源'}
        subtitle={undefined}
        size="lg"
        onClose={() => setDrawerOpen(false)}
        footer={
          <div className="space-y-2.5">
            {testMsg && <div className={`text-[12.5px] font-mono-num ${testMsg.startsWith('✓') ? 'text-emerald-400' : 'text-rose-400'}`}>{testMsg}</div>}
            <div className="flex items-center justify-between">
              <button
                type="button"
                onClick={handleTestUnsaved}
                className="btn-press px-4 py-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[13.5px] text-[var(--text-sub)] cursor-pointer"
              >
                测试连接
              </button>
              <div className="flex gap-2.5">
                <button
                  type="button"
                  onClick={() => setDrawerOpen(false)}
                  className="px-4 py-2 rounded-xl text-[13.5px] text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                >
                  取消
                </button>
                <PrimaryButton onClick={handleSave}>保存配置</PrimaryButton>
              </div>
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          <ChoicePills
            value={form.kind}
            onChange={(val) => {
              const k = val as DatabaseConfig['kind'];
              const defPort = k === 'redis' ? 6379 : k === 'mysql' ? 3306 : k === 'sqlite' ? 0 : 5432;
              setForm({ ...form, kind: k, port: defPort });
            }}
            options={[
              { value: 'postgres', label: 'PostgreSQL', badge: 'SQL' },
              { value: 'mysql', label: 'MySQL', badge: 'SQL' },
              { value: 'redis', label: 'Redis', badge: 'KV' },
              { value: 'sqlite', label: 'SQLite', badge: 'FILE' },
            ]}
          />

          <FormSection
            title="连接信息"
            action={
              !form.id && form.kind !== 'sqlite' ? (
                <button
                  type="button"
                  onClick={() => {
                    const raw = window.prompt('粘贴连接串（支持 postgres:// / mysql:// / redis://）');
                    if (!raw) return;
                    try {
                      const u = new URL(raw.trim());
                      const proto = u.protocol.replace(':', '').toLowerCase();
                      const kind: DatabaseConfig['kind'] =
                        proto.startsWith('postgres') ? 'postgres' : proto.startsWith('mysql') ? 'mysql' : proto.startsWith('redis') ? 'redis' : form.kind;
                      const defPort = kind === 'redis' ? 6379 : kind === 'mysql' ? 3306 : 5432;
                      const dbName = decodeURIComponent(u.pathname.replace(/^\/+/, ''));
                      setForm((prev) => ({
                        ...prev,
                        kind,
                        host: u.hostname || prev.host,
                        port: u.port ? Number(u.port) : defPort,
                        db_name: dbName || prev.db_name,
                        username: decodeURIComponent(u.username || '') || prev.username,
                        password: decodeURIComponent(u.password || '') || prev.password,
                        alias: prev.alias || `${kind}-${dbName || u.hostname}`,
                      }));
                      toast('已自动解析连接串', 'ok');
                    } catch {
                      toast('连接串格式无法解析', 'err');
                    }
                  }}
                  className="text-[12px] text-[var(--accent-cyan)] hover:underline cursor-pointer"
                >
                  粘贴连接串自动填充
                </button>
              ) : undefined
            }
          >
            {form.kind === 'sqlite' ? (
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
                <FormField label="别名" required>
                  <input value={form.alias} onChange={(e) => setForm({ ...form, alias: e.target.value })} placeholder="local-sqlite" className="field-input font-mono-num" />
                </FormField>
                <FormField label="文件路径" required className="sm:col-span-2">
                  <input value={form.db_name} onChange={(e) => setForm({ ...form, db_name: e.target.value })} placeholder="/path/to/app.db" className="field-input font-mono-num" />
                </FormField>
              </div>
            ) : (
              <>
                <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
                  <FormField label="别名" required className="sm:col-span-4">
                    <input value={form.alias} onChange={(e) => setForm({ ...form, alias: e.target.value })} placeholder="dev-pg" className="field-input font-mono-num" />
                  </FormField>
                  <FormField label="主机地址" required className="sm:col-span-6">
                    <input value={form.host} onChange={(e) => setForm({ ...form, host: e.target.value })} placeholder="127.0.0.1" className="field-input font-mono-num" />
                  </FormField>
                  <FormField label="端口" required className="sm:col-span-2">
                    <input type="number" value={form.port} onChange={(e) => setForm({ ...form, port: Number(e.target.value) })} className="field-input font-mono-num" />
                  </FormField>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3.5">
                  <FormField label={form.kind === 'redis' ? 'DB 索引' : '数据库名'}>
                    {form.kind === 'redis' ? (
                      <input value={form.db_name} onChange={(e) => setForm({ ...form, db_name: e.target.value })} placeholder="0" className="field-input font-mono-num" />
                    ) : (
                      <DatabaseTargetPicker
                        dbId={form.id || undefined}
                        dbKind={form.kind}
                        mode="catalog"
                        value={form.db_name}
                        onChange={(v) => setForm({ ...form, db_name: v })}
                        placeholder="postgres"
                      />
                    )}
                  </FormField>
                  <FormField label="用户名">
                    <input value={form.username} onChange={(e) => setForm({ ...form, username: e.target.value })} placeholder="postgres" className="field-input font-mono-num" />
                  </FormField>
                  <FormField label="密码" hint={form.id ? '留空不变' : undefined}>
                    <input type="password" value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} placeholder="••••••••" className="field-input font-mono-num" />
                  </FormField>
                </div>
              </>
            )}
          </FormSection>

          {form.kind !== 'redis' && (
            <div className="px-4 py-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40 flex items-center justify-between gap-4">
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
                <FormField label="SSH 跳板隧道">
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
                <FormField label="默认 Schema" hint="可选">
                  <DatabaseTargetPicker
                    dbId={form.id || undefined}
                    dbKind={form.kind}
                    mode="schema"
                    value={form.default_schema}
                    onChange={(v) => setForm({ ...form, default_schema: v })}
                    placeholder={form.kind === 'postgres' ? 'public' : 'tenant_default'}
                  />
                </FormField>
                <FormField label="Schema 白名单" hint="支持通配符">
                  <DatabaseTargetPicker
                    dbId={form.id || undefined}
                    dbKind={form.kind}
                    mode="schema"
                    multiple
                    value={form.allowed_schemas}
                    onChange={(v) => setForm({ ...form, allowed_schemas: v })}
                    placeholder="tenant_*, public"
                  />
                </FormField>
              </div>
            )}

            <FormField label="脱敏字段" hint="逗号分隔">
              <input value={form.masked_columns} onChange={(e) => setForm({ ...form, masked_columns: e.target.value })} placeholder="password, phone, id_card" className="field-input font-mono-num" />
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
            <input type="password" value={ephSecret} onChange={(e) => setEphSecret(e.target.value)} placeholder="粘贴临时密码或 Token" className="field-input font-mono-num" />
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
    </div>
  );
}
