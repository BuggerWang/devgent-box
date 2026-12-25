import { TopbarButton, TopbarSlot, UnderlineTabs } from '../components/WorkbenchChrome';
import { useI18n } from '../lib/i18n';
import { useEffect, useMemo, useState } from 'react';
import {
  Blocks,
  CheckCircle2,
  Code2,
  Globe,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  Terminal,
  Trash2,
  Wrench,
  XCircle,
} from 'lucide-react';
import {
  api,
  type CustomTool,
  type CustomToolParam,
  type PlaygroundResult,
  type PlaygroundTool,
  type UpstreamMCP,
  type Workspace,
} from '../lib/api';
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
  NumericInput,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  useToast,
} from '../components/Primitives';
import { AnimatedNumber, MorphCopyIcon, SlidingPill } from '../components/MotionCraft';

export type ExtSubTab = 'mcps' | 'tools' | 'playground';
type SubTab = ExtSubTab;

function parseKVLines(text: string, sep: '=' | ':'): Record<string, string> {
  const out: Record<string, string> = {};
  for (const raw of text.split('\n')) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const idx = line.indexOf(sep);
    if (idx <= 0) continue;
    const k = line.slice(0, idx).trim();
    const v = line.slice(idx + 1).trim();
    if (k) out[k] = v;
  }
  return out;
}

function fmtBytes(b: number): string {
  if (b < 1024) return `${b} B`;
  return `${(b / 1024).toFixed(1)} KB`;
}

const EMPTY_MCP_FORM = {
  id: '',
  alias: '',
  transport: 'stdio' as 'stdio' | 'http',
  command: 'npx',
  argsText: '',
  url: '',
  headersText: '',
  envText: '',
  work_dir: '',
  expose_mode: 'direct' as 'direct' | 'lazy',
  enabled: true,
  timeout_ms: 15000,
  note: '',
  header_keys: [] as string[],
  env_keys: [] as string[],
};

const EMPTY_TOOL_FORM = {
  id: '',
  name: '',
  title: '',
  description: '',
  kind: 'http' as 'http' | 'cli',
  enabled: true,
  readonly: true,
  timeout_ms: 15000,
  http_method: 'GET',
  http_url: '',
  http_headers_text: '',
  http_body_template: '',
  cli_command: '',
  cli_work_dir: '',
  cli_env_text: '',
  params: [] as CustomToolParam[],
  note: '',
  http_header_keys: [] as string[],
  cli_env_keys: [] as string[],
};

const TOOL_STARTERS: { label: string; patch: Partial<typeof EMPTY_TOOL_FORM> }[] = [
  {
    label: '内网 REST GET',
    patch: {
      name: 'api_lookup',
      title: '内网接口查询',
      description: '查询内网 REST 接口（只读）',
      kind: 'http',
      http_method: 'GET',
      http_url: 'https://internal.corp/api/v1/items/{{id}}',
      params: [{ name: 'id', type: 'string', description: '资源 ID', required: true }],
    },
  },
  {
    label: 'JSON POST 检索',
    patch: {
      name: 'ticket_search',
      title: '工单 / 需求检索',
      description: '按关键词查询内部工单或需求列表',
      kind: 'http',
      http_method: 'POST',
      http_url: 'https://internal.corp/api/tickets/search',
      http_body_template: '{"keyword":"{{keyword}}","limit":20}',
      params: [{ name: 'keyword', type: 'string', description: '搜索关键词', required: true }],
    },
  },
  {
    label: '本地只读脚本',
    patch: {
      name: 'local_check',
      title: '本地环境检查脚本',
      description: '在项目目录执行自定义只读诊断命令',
      kind: 'cli',
      cli_command: 'git log -n {{limit}} --oneline',
      params: [{ name: 'limit', type: 'integer', description: '返回条数', required: false, default: '10' }],
    },
  },
];

export function ExtensionsPage({
  workspaces,
  activeWorkspace,
  initialSubTab,
}: {
  workspaces: Workspace[];
  activeWorkspace: Workspace | null;
  initialSubTab?: ExtSubTab;
}) {
  const { tx } = useI18n();
  const toast = useToast();
  const [subTab, setSubTab] = useState<SubTab>(initialSubTab ?? 'mcps');

  useEffect(() => {
    if (initialSubTab) setSubTab(initialSubTab);
  }, [initialSubTab]);

  // Upstream MCPs
  const [mcps, setMcps] = useState<UpstreamMCP[]>([]);
  const [syncingId, setSyncingId] = useState('');
  const [mcpDrawerOpen, setMcpDrawerOpen] = useState(false);
  const [mcpForm, setMcpForm] = useState(EMPTY_MCP_FORM);
  const [savingMcp, setSavingMcp] = useState(false);

  // Custom Tools
  const [customTools, setCustomTools] = useState<CustomTool[]>([]);
  const [toolDrawerOpen, setToolDrawerOpen] = useState(false);
  const [toolModalTab, setToolModalTab] = useState<'basic' | 'params' | 'security'>('basic');
  const [toolForm, setToolForm] = useState(EMPTY_TOOL_FORM);
  const [savingTool, setSavingTool] = useState(false);

  // Playground
  const [pgTools, setPgTools] = useState<PlaygroundTool[]>([]);
  const [pgSourceFilter, setPgSourceFilter] = useState<'all' | 'builtin' | 'upstream' | 'custom'>('all');
  const [pgQuery, setPgQuery] = useState('');
  const [pgSelectedName, setPgSelectedName] = useState('');
  const [pgWsId, setPgWsId] = useState(activeWorkspace?.id ?? '');
  const [pgInputMode, setPgInputMode] = useState<'form' | 'json'>('form');
  const [pgFormVals, setPgFormVals] = useState<Record<string, any>>({});
  const [pgJsonText, setPgJsonText] = useState('{}');
  const [pgRunning, setPgRunning] = useState(false);
  const [pgResult, setPgResult] = useState<PlaygroundResult | null>(null);
  const [pgViewMode, setPgViewMode] = useState<'wire' | 'json'>('wire');
  const [copiedPgOut, setCopiedPgOut] = useState(false);

  useEffect(() => {
    if (activeWorkspace?.id && !pgWsId) {
      setPgWsId(activeWorkspace.id);
    }
  }, [activeWorkspace?.id]);

  const loadAll = async () => {
    try {
      const [m, ct, pg] = await Promise.all([
        api.listUpstreamMCPs(),
        api.listCustomTools(),
        api.listPlaygroundTools(),
      ]);
      setMcps(m);
      setCustomTools(ct);
      setPgTools(pg);
      if (pg.length > 0 && !pgSelectedName) {
        setPgSelectedName(pg[0].name);
      }
    } catch (e: any) {
      toast(e?.message || '加载扩展数据失败', 'err');
    }
  };

  useEffect(() => {
    loadAll();
  }, []);

  const selectedPgTool = useMemo(
    () => pgTools.find((t) => t.name === pgSelectedName) ?? pgTools[0] ?? null,
    [pgTools, pgSelectedName]
  );

  // Reset form values when switching tool in Playground
  useEffect(() => {
    if (!selectedPgTool) return;
    const props = (selectedPgTool.inputSchema?.properties ?? {}) as Record<string, any>;
    const init: Record<string, any> = {};
    const ws = workspaces.find((w) => w.id === pgWsId) ?? activeWorkspace;
    for (const [k, def] of Object.entries(props)) {
      if (k === 'cwd' && ws?.path) {
        init[k] = ws.path;
      } else if (def?.type === 'boolean') {
        init[k] = false;
      } else {
        init[k] = '';
      }
    }
    setPgFormVals(init);
    setPgJsonText(JSON.stringify(cleanArgs(init, props), null, 2));
    setPgResult(null);
  }, [selectedPgTool?.name]);

  const cleanArgs = (raw: Record<string, any>, props: Record<string, any>) => {
    const out: Record<string, any> = {};
    for (const [k, v] of Object.entries(raw)) {
      if (v === '' || v === undefined || v === null) continue;
      const typ = props?.[k]?.type;
      if (typ === 'integer') {
        const n = parseInt(String(v), 10);
        if (!Number.isNaN(n)) out[k] = n;
      } else if (typ === 'number') {
        const n = Number(v);
        if (!Number.isNaN(n)) out[k] = n;
      } else if (typ === 'object' && typeof v === 'string') {
        try {
          out[k] = JSON.parse(v);
        } catch {
          out[k] = v;
        }
      } else {
        out[k] = v;
      }
    }
    return out;
  };

  const jumpToPlayground = (toolName: string) => {
    setPgSelectedName(toolName);
    setSubTab('playground');
  };

  // --- Upstream MCP Handlers ---
  const openCreateMCP = () => {
    setMcpForm(EMPTY_MCP_FORM);
    setMcpDrawerOpen(true);
  };

  const openEditMCP = (m: UpstreamMCP) => {
    setMcpForm({
      id: m.id,
      alias: m.alias,
      transport: m.transport,
      command: m.command,
      argsText: (m.args ?? []).join(' '),
      url: m.url,
      headersText: '',
      envText: '',
      work_dir: m.work_dir || '',
      expose_mode: m.expose_mode || 'direct',
      enabled: m.enabled,
      timeout_ms: m.timeout_ms || 15000,
      note: m.note || '',
      header_keys: m.header_keys ?? [],
      env_keys: m.env_keys ?? [],
    });
    setMcpDrawerOpen(true);
  };

  const handleSaveMCP = async () => {
    if (!mcpForm.alias.trim()) {
      toast('请填写别名', 'err');
      return;
    }
    setSavingMcp(true);
    try {
      const args = mcpForm.argsText
        .split(/\s+/)
        .map((s) => s.trim())
        .filter(Boolean);
      const headers = parseKVLines(mcpForm.headersText, ':');
      const env = parseKVLines(mcpForm.envText, '=');
      if (mcpForm.id) {
        await api.updateUpstreamMCP(mcpForm.id, {
          alias: mcpForm.alias.trim(),
          transport: mcpForm.transport,
          command: mcpForm.command.trim(),
          args,
          url: mcpForm.url.trim(),
          headers: Object.keys(headers).length > 0 ? headers : undefined,
          env: Object.keys(env).length > 0 ? env : undefined,
          work_dir: mcpForm.work_dir.trim(),
          expose_mode: mcpForm.expose_mode,
          enabled: mcpForm.enabled,
          timeout_ms: Number(mcpForm.timeout_ms) || 15000,
          note: mcpForm.note.trim(),
        });
        toast('外部 MCP 已更新');
      } else {
        const created = await api.createUpstreamMCP({
          alias: mcpForm.alias.trim(),
          transport: mcpForm.transport,
          command: mcpForm.command.trim(),
          args,
          url: mcpForm.url.trim(),
          headers,
          env,
          work_dir: mcpForm.work_dir.trim(),
          expose_mode: mcpForm.expose_mode,
          enabled: mcpForm.enabled,
          timeout_ms: Number(mcpForm.timeout_ms) || 15000,
          note: mcpForm.note.trim(),
        });
        toast('外部 MCP 已添加，正在同步工具列表...');
        setMcpDrawerOpen(false);
        await loadAll();
        handleSyncMCP(created.id);
        return;
      }
      setMcpDrawerOpen(false);
      await loadAll();
    } catch (e: any) {
      toast(e?.message || '保存失败', 'err');
    } finally {
      setSavingMcp(false);
    }
  };

  const handleSyncMCP = async (id: string) => {
    setSyncingId(id);
    try {
      const updated = await api.syncUpstreamMCP(id);
      toast(`已同步 ${updated.cached_tools?.length ?? 0} 个外部工具`);
      await loadAll();
    } catch (e: any) {
      toast(e?.message || '同步工具失败', 'err');
    } finally {
      setSyncingId('');
    }
  };

  const toggleMcpEnabled = async (m: UpstreamMCP, enabled: boolean) => {
    try {
      await api.updateUpstreamMCP(m.id, { ...m, enabled });
      await loadAll();
    } catch (e: any) {
      toast(e?.message || '更新状态失败', 'err');
    }
  };

  const toggleMcpToolDisabled = async (m: UpstreamMCP, toolName: string) => {
    const nextTools = (m.cached_tools ?? []).map((t) =>
      t.name === toolName ? { ...t, disabled: !t.disabled } : t
    );
    try {
      await api.updateUpstreamMCP(m.id, { ...m, cached_tools: nextTools });
      await loadAll();
    } catch (e: any) {
      toast(e?.message || '更新工具状态失败', 'err');
    }
  };

  // --- Custom Tool Handlers ---
  const openCreateTool = (starter?: Partial<typeof EMPTY_TOOL_FORM>) => {
    setToolForm({ ...EMPTY_TOOL_FORM, ...(starter ?? {}) });
    setToolModalTab('basic');
    setToolDrawerOpen(true);
  };

  const openEditTool = (ct: CustomTool) => {
    setToolForm({
      id: ct.id,
      name: ct.name,
      title: ct.title,
      description: ct.description,
      kind: ct.kind,
      enabled: ct.enabled,
      readonly: ct.readonly,
      timeout_ms: ct.timeout_ms || 15000,
      http_method: ct.http_method || 'GET',
      http_url: ct.http_url || '',
      http_headers_text: '',
      http_body_template: ct.http_body_template || '',
      cli_command: ct.cli_command || '',
      cli_work_dir: ct.cli_work_dir || '',
      cli_env_text: '',
      params: ct.params ?? [],
      note: ct.note || '',
      http_header_keys: ct.http_header_keys ?? [],
      cli_env_keys: ct.cli_env_keys ?? [],
    });
    setToolModalTab('basic');
    setToolDrawerOpen(true);
  };

  const handleSaveTool = async () => {
    if (!toolForm.name.trim()) {
      toast('请填写工具名（英文标识符，如 zentao_get_task）', 'err');
      return;
    }
    setSavingTool(true);
    try {
      const httpHeaders = parseKVLines(toolForm.http_headers_text, ':');
      const cliEnv = parseKVLines(toolForm.cli_env_text, '=');
      const payload: Partial<CustomTool> = {
        name: toolForm.name.trim(),
        title: toolForm.title.trim(),
        description: toolForm.description.trim(),
        kind: toolForm.kind,
        enabled: toolForm.enabled,
        readonly: toolForm.readonly,
        timeout_ms: Number(toolForm.timeout_ms) || 15000,
        http_method: toolForm.http_method,
        http_url: toolForm.http_url.trim(),
        http_headers: Object.keys(httpHeaders).length > 0 ? httpHeaders : undefined,
        http_body_template: toolForm.http_body_template,
        cli_command: toolForm.cli_command.trim(),
        cli_work_dir: toolForm.cli_work_dir.trim(),
        cli_env: Object.keys(cliEnv).length > 0 ? cliEnv : undefined,
        params: toolForm.params.filter((p) => p.name.trim()),
        note: toolForm.note.trim(),
      };
      if (toolForm.id) {
        await api.updateCustomTool(toolForm.id, payload);
        toast('自定义工具已更新');
      } else {
        await api.createCustomTool(payload);
        toast('自定义工具已创建，Agent 实时可见');
      }
      setToolDrawerOpen(false);
      await loadAll();
    } catch (e: any) {
      toast(e?.message || '保存失败', 'err');
    } finally {
      setSavingTool(false);
    }
  };

  const toggleCustomToolEnabled = async (ct: CustomTool, enabled: boolean) => {
    try {
      await api.updateCustomTool(ct.id, { ...ct, enabled });
      await loadAll();
    } catch (e: any) {
      toast(e?.message || '更新失败', 'err');
    }
  };

  // --- Playground Handlers ---
  const filteredPgTools = useMemo(() => {
    const q = pgQuery.trim().toLowerCase();
    return pgTools.filter((t) => {
      if (pgSourceFilter !== 'all' && t.source !== pgSourceFilter) return false;
      if (!q) return true;
      return (
        t.name.toLowerCase().includes(q) ||
        t.description.toLowerCase().includes(q) ||
        t.source_label.toLowerCase().includes(q)
      );
    });
  }, [pgTools, pgSourceFilter, pgQuery]);

  const handleRunPlayground = async () => {
    if (!selectedPgTool || pgRunning) return;
    let args: Record<string, any> = {};
    if (pgInputMode === 'json') {
      try {
        args = JSON.parse(pgJsonText || '{}');
      } catch (e: any) {
        toast(`JSON 参数格式错误: ${e.message}`, 'err');
        return;
      }
    } else {
      const props = (selectedPgTool.inputSchema?.properties ?? {}) as Record<string, any>;
      args = cleanArgs(pgFormVals, props);
    }

    setPgRunning(true);
    try {
      const res = await api.invokePlayground(selectedPgTool.name, args, pgWsId);
      setPgResult(res);
    } catch (e: any) {
      toast(e?.message || '调用失败', 'err');
    } finally {
      setPgRunning(false);
    }
  };

  const pgProps = (selectedPgTool?.inputSchema?.properties ?? {}) as Record<string, any>;
  const pgRequired: string[] = Array.isArray(selectedPgTool?.inputSchema?.required)
    ? selectedPgTool!.inputSchema.required
    : [];

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden">
      <TopbarSlot
        context={
          <UnderlineTabs
            value={subTab}
            onChange={setSubTab}
            items={[
              { id: 'mcps', label: tx('外部 MCP', 'Upstream MCPs'), badge: mcps.length, icon: <Blocks className="w-3.5 h-3.5" /> },
              { id: 'tools', label: tx('自定义工具', 'Custom Tools'), badge: customTools.length, icon: <Wrench className="w-3.5 h-3.5" /> },
              { id: 'playground', label: tx('调试台', 'Playground'), badge: pgTools.length, icon: <Play className="w-3.5 h-3.5" /> },
            ]}
          />
        }
        actions={
          <>
            {subTab === 'mcps' && (
              <TopbarButton primary onClick={openCreateMCP}>
                <Plus className="w-3.5 h-3.5" /> {tx('添加外部 MCP', 'Add MCP')}
              </TopbarButton>
            )}
            {subTab === 'tools' && (
              <TopbarButton primary onClick={() => openCreateTool()}>
                <Plus className="w-3.5 h-3.5" /> {tx('新建工具', 'New Tool')}
              </TopbarButton>
            )}
            {subTab === 'playground' && (
              <TopbarButton onClick={loadAll}>
                <RefreshCw className="w-3.5 h-3.5" /> {tx('刷新工具', 'Refresh')}
              </TopbarButton>
            )}
          </>
        }
      />

      {/* TAB 1: UPSTREAM MCP AGGREGATOR */}
      {subTab === 'mcps' && (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-3.5">
          {mcps.length === 0 ? (
            <GlassCard className="p-12 text-center space-y-3">
              <Blocks className="w-8 h-8 mx-auto text-[var(--text-muted)] opacity-50" />
              <div className="text-[15px] font-semibold">尚未接入外部 MCP Server</div>
              <div className="pt-1">
                <PrimaryButton onClick={openCreateMCP}>
                  <Plus className="w-4 h-4" /> 添加外部 MCP
                </PrimaryButton>
              </div>
            </GlassCard>
          ) : (
            mcps.map((m) => {
              const activeCount = (m.cached_tools ?? []).filter((t) => !t.disabled).length;
              return (
                <GlassCard spotlight key={m.id} className="p-5 space-y-3.5">
                  <div className="flex items-start justify-between gap-3 flex-wrap">
                    <div className="space-y-1 min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="text-[15px] font-semibold">{m.alias}</span>
                        <span className="px-2 py-0.5 rounded-md text-[11px] font-mono-num uppercase bg-sky-500/12 text-sky-400">
                          {m.transport}
                        </span>
                        <span
                          className={`px-2 py-0.5 rounded-md text-[11px] font-medium ${
                            m.expose_mode === 'lazy'
                              ? 'bg-emerald-500/12 text-emerald-500'
                              : 'bg-indigo-500/12 text-indigo-400'
                          }`}
                        >
                          {m.expose_mode === 'lazy' ? '按需懒加载 · 省 Token' : '直出工具列表'}
                        </span>
                        {m.env_keys?.length > 0 && (
                          <span className="px-2 py-0.5 rounded-md text-[11.5px] font-mono-num bg-amber-500/12 text-amber-500">
                            密库 Env ×{m.env_keys.length}
                          </span>
                        )}
                        {m.header_keys?.length > 0 && (
                          <span className="px-2 py-0.5 rounded-md text-[11.5px] font-mono-num bg-amber-500/12 text-amber-500">
                            密库 Header ×{m.header_keys.length}
                          </span>
                        )}
                      </div>
                      <div className="text-[12.5px] font-code text-[var(--text-sub)] break-all">
                        {m.transport === 'http'
                          ? m.url
                          : `${m.command} ${(m.args ?? []).join(' ')}`.trim()}
                      </div>
                      {m.note && <div className="text-[12.5px] text-[var(--text-muted)]">{m.note}</div>}
                    </div>

                    <div className="flex items-center gap-2 shrink-0">
                      <SecondaryButton onClick={() => handleSyncMCP(m.id)} disabled={syncingId === m.id}>
                        <RefreshCw className={`w-3.5 h-3.5 ${syncingId === m.id ? 'animate-spin' : ''}`} />
                        {syncingId === m.id ? '同步中' : '同步工具'}
                      </SecondaryButton>
                      <button
                        type="button"
                        onClick={() => openEditMCP(m)}
                        className="p-2 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] cursor-pointer transition"
                        title="编辑"
                      >
                        <Pencil className="w-3.5 h-3.5" />
                      </button>
                      <ConfirmAction
                        onConfirm={async () => {
                          await api.deleteUpstreamMCP(m.id);
                          toast('已删除外部 MCP');
                          await loadAll();
                        }}
                      />
                      <AetherSwitch checked={m.enabled} onChange={(v) => toggleMcpEnabled(m, v)} />
                    </div>
                  </div>

                  {/* Cached Tools Strip (per-tool enable toggle + 1-click playground jump) */}
                  <div className="pt-3 border-t border-[var(--border-subtle)]/70 space-y-2">
                    <div className="flex items-center justify-between text-[12px] text-[var(--text-muted)]">
                      <span>
                        已缓存工具：{activeCount}/{m.cached_tools?.length ?? 0}
                      </span>
                      {m.last_synced_at && (
                        <span className="font-mono-num">
                          同步于 {m.last_synced_at.slice(0, 16).replace('T', ' ')}
                        </span>
                      )}
                    </div>
                    {(m.cached_tools?.length ?? 0) === 0 ? (
                      <div className="text-[12.5px] text-[var(--text-muted)] py-1">
                        尚未拉取工具列表，点击右上角「同步工具」完成发现
                      </div>
                    ) : (
                      <div className="flex flex-wrap gap-1.5">
                        {m.cached_tools.map((t) => (
                          <div
                            key={t.name}
                            className={`inline-flex items-center rounded-lg border text-[12px] transition ${
                              t.disabled
                                ? 'border-[var(--border-subtle)]/60 bg-[var(--bg-elevated)]/30 text-[var(--text-muted)] line-through opacity-60'
                                : 'border-[var(--border-subtle)] bg-[var(--bg-elevated)]/70 text-[var(--text-main)]'
                            }`}
                          >
                            <button
                              type="button"
                              onClick={() => toggleMcpToolDisabled(m, t.name)}
                              title={t.description || '点击启用/禁用此工具'}
                              className="px-2.5 py-1 font-code cursor-pointer hover:text-[var(--accent-primary)] transition"
                            >
                              {t.name}
                            </button>
                            {!t.disabled && m.enabled && (
                              <button
                                type="button"
                                onClick={() =>
                                  jumpToPlayground(
                                    `ext_${m.alias.replace(/[^a-zA-Z0-9_-]+/g, '_').replace(/^[_-]+|[_-]+$/g, '')}__${t.name.replace(/[^a-zA-Z0-9_-]+/g, '_').replace(/^[_-]+|[_-]+$/g, '')}`.slice(0, 64)
                                  )
                                }
                                title="在调试台试调"
                                className="px-1.5 py-1 border-l border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--accent-primary)] cursor-pointer"
                              >
                                <Play className="w-3 h-3" />
                              </button>
                            )}
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                </GlassCard>
              );
            })
          )}
        </div>
      )}

      {/* TAB 2: NO-CODE DECLARATIVE HTTP / CLI TOOLS */}
      {subTab === 'tools' && (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-3.5">
          {/* Quick Starters */}
          <GlassCard className="px-4 py-3 flex items-center justify-between gap-3 flex-wrap">
            <div className="text-[13.5px] font-medium text-[var(--text-sub)]">快速模板</div>
            <div className="flex items-center gap-2 flex-wrap">
              {TOOL_STARTERS.map((st) => (
                <SecondaryButton key={st.label} onClick={() => openCreateTool(st.patch)}>
                  <Plus className="w-3.5 h-3.5" /> {st.label}
                </SecondaryButton>
              ))}
            </div>
          </GlassCard>

          {customTools.length === 0 ? (
            <GlassCard className="p-12 text-center space-y-3">
              <Wrench className="w-8 h-8 mx-auto text-[var(--text-muted)] opacity-50" />
              <div className="text-[15px] font-semibold">尚未创建自定义工具</div>
            </GlassCard>
          ) : (
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
              {customTools.map((ct) => (
                <GlassCard spotlight key={ct.id} className="p-5 flex flex-col justify-between gap-3">
                  <div className="space-y-2">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="font-code text-[14px] font-semibold text-[var(--text-main)]">
                            {ct.name}
                          </span>
                          <span
                            className={`px-2 py-0.5 rounded-md text-[11px] font-mono-num uppercase ${
                              ct.kind === 'cli'
                                ? 'bg-emerald-500/12 text-emerald-500'
                                : 'bg-sky-500/12 text-sky-400'
                            }`}
                          >
                            {ct.kind === 'cli' ? 'CLI' : `HTTP ${ct.http_method}`}
                          </span>
                          {ct.readonly && (
                            <span className="px-1.5 py-0.5 rounded-md text-[11.5px] bg-[var(--bg-elevated)] text-[var(--text-muted)]">
                              只读
                            </span>
                          )}
                        </div>
                        {ct.title && <div className="text-[13px] font-medium mt-0.5">{ct.title}</div>}
                      </div>
                      <AetherSwitch checked={ct.enabled} onChange={(v) => toggleCustomToolEnabled(ct, v)} />
                    </div>

                    {ct.description && (
                      <div className="text-[12.5px] text-[var(--text-sub)]">{ct.description}</div>
                    )}

                    <div className="px-3 py-2 rounded-xl bg-[var(--bg-elevated)]/55 border border-[var(--border-subtle)]/70 font-code text-[12px] text-[var(--text-sub)] truncate">
                      {ct.kind === 'cli' ? ct.cli_command : `${ct.http_method} ${ct.http_url}`}
                    </div>

                    {(ct.params?.length ?? 0) > 0 && (
                      <div className="flex flex-wrap gap-1.5">
                        {ct.params.map((p) => (
                          <span
                            key={p.name}
                            className="px-2 py-0.5 rounded-md bg-[var(--accent-soft)] text-[var(--accent-primary)] font-code text-[11.5px]"
                          >
                            {p.name}
                            {p.required ? '*' : ''}: {p.type}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>

                  <div className="pt-2.5 border-t border-[var(--border-subtle)]/70 flex items-center justify-between gap-2">
                    <div className="text-[11.5px] text-[var(--text-muted)]">
                      {ct.http_header_keys?.length > 0 && `密库 Header ×${ct.http_header_keys.length}`}
                      {ct.cli_env_keys?.length > 0 && `密库 Env ×${ct.cli_env_keys.length}`}
                    </div>
                    <div className="flex items-center gap-1.5">
                      <SecondaryButton onClick={() => jumpToPlayground(ct.name)} className="px-2.5 py-1 text-[12px]">
                        <Play className="w-3 h-3" /> 试调
                      </SecondaryButton>
                      <button
                        type="button"
                        onClick={() => openEditTool(ct)}
                        className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
                        title="编辑"
                      >
                        <Pencil className="w-3.5 h-3.5" />
                      </button>
                      <ConfirmAction
                        onConfirm={async () => {
                          await api.deleteCustomTool(ct.id);
                          toast('已删除自定义工具');
                          await loadAll();
                        }}
                      />
                    </div>
                  </div>
                </GlassCard>
              ))}
            </div>
          )}
        </div>
      )}

      {/* TAB 3: INTERACTIVE MCP TOOL PLAYGROUND */}
      {subTab === 'playground' && (
        <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-4 overflow-hidden">
          {/* Left: Filterable Tool Directory */}
          <GlassCard className="lg:col-span-4 h-full min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
            <div className="shrink-0 space-y-2.5">
              <div className="relative">
                <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  value={pgQuery}
                  onChange={(e) => setPgQuery(e.target.value)}
                  placeholder="搜索工具名或描述..."
                  className="field-input w-full pl-8 text-[13px]"
                />
              </div>
              <div className="flex items-center gap-1 flex-wrap p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)]">
                {(
                  [
                    { id: 'all', label: '全部' },
                    { id: 'builtin', label: '内置' },
                    { id: 'upstream', label: '外部 MCP' },
                    { id: 'custom', label: '自定义' },
                  ] as const
                ).map((f) => (
                  <button
                    key={f.id}
                    type="button"
                    onClick={() => setPgSourceFilter(f.id)}
                    className={`relative px-2.5 py-1 rounded-md text-[12px] font-medium transition-colors cursor-pointer ${
                      pgSourceFilter === f.id
                        ? 'text-[var(--accent-primary)]'
                        : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                    }`}
                  >
                    {pgSourceFilter === f.id && (
                      <SlidingPill layoutId="pg-source-pill" className="bg-[var(--bg-surface-solid)] shadow-xs" />
                    )}
                    <span className="relative z-10">{f.label}</span>
                  </button>
                ))}
              </div>
            </div>

            <div className="flex-1 min-h-0 overflow-y-auto space-y-1.5 pr-0.5">
              {filteredPgTools.map((t) => {
                const active = selectedPgTool?.name === t.name;
                return (
                  <button
                    key={t.name}
                    type="button"
                    onClick={() => setPgSelectedName(t.name)}
                    className={`w-full p-3 rounded-xl border text-left transition cursor-pointer ${
                      active
                        ? 'border-[var(--accent-primary)] bg-[var(--accent-soft)]'
                        : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)]/30'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-code text-[13px] font-medium text-[var(--text-main)] truncate">
                        {t.name}
                      </span>
                      <span
                        className={`text-[10.5px] px-1.5 py-0.5 rounded shrink-0 ${
                          t.source === 'custom'
                            ? 'bg-emerald-500/12 text-emerald-500'
                            : t.source === 'upstream'
                            ? 'bg-violet-500/12 text-violet-400'
                            : 'bg-[var(--bg-elevated)] text-[var(--text-muted)]'
                        }`}
                      >
                        {t.source_label}
                      </span>
                    </div>
                    <div className="text-[12px] text-[var(--text-muted)] line-clamp-1 mt-1">
                      {t.description || '—'}
                    </div>
                  </button>
                );
              })}
            </div>
          </GlassCard>

          {/* Right: Live Execution & Token Telemetry */}
          <GlassCard className="lg:col-span-8 h-full min-h-0 p-5 flex flex-col gap-3.5 overflow-hidden">
            {!selectedPgTool ? (
              <div className="h-full flex items-center justify-center text-[13.5px] text-[var(--text-muted)]">
                从左侧选择一个工具开始试调
              </div>
            ) : (
              <>
                <div className="shrink-0 flex items-start justify-between gap-3 flex-wrap pb-3 border-b border-[var(--border-subtle)]">
                  <div className="min-w-0 space-y-1">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="font-code text-[15px] font-semibold">{selectedPgTool.name}</span>
                      <span className="text-[11px] px-2 py-0.5 rounded-md bg-[var(--bg-elevated)] text-[var(--text-sub)]">
                        {selectedPgTool.source_label}
                      </span>
                    </div>
                    <div className="text-[12.5px] text-[var(--text-sub)]">{selectedPgTool.description}</div>
                  </div>

                  <div className="flex items-center gap-2 shrink-0 flex-wrap">
                    {workspaces.length > 0 && (
                      <div className="w-40">
                        <AetherSelect
                          value={pgWsId}
                          onChange={setPgWsId}
                          options={workspaces.map((w) => ({ value: w.id, label: w.name }))}
                        />
                      </div>
                    )}
                    <div className="inline-flex items-center p-0.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-subtle)] text-[12px]">
                      <button
                        type="button"
                        onClick={() => {
                          if (pgInputMode !== 'form') {
                            try {
                              const parsed = JSON.parse(pgJsonText || '{}');
                              setPgFormVals((prev) => ({ ...prev, ...parsed }));
                            } catch {}
                            setPgInputMode('form');
                          }
                        }}
                        className={`relative px-2.5 py-1.5 rounded-lg font-medium transition-colors cursor-pointer ${
                          pgInputMode === 'form' ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                        }`}
                      >
                        {pgInputMode === 'form' && (
                          <SlidingPill layoutId="pg-input-mode-pill" className="bg-[var(--bg-surface-solid)] shadow-xs !rounded-lg" />
                        )}
                        <span className="relative z-10">表单</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          if (pgInputMode !== 'json') {
                            setPgJsonText(JSON.stringify(cleanArgs(pgFormVals, pgProps), null, 2));
                            setPgInputMode('json');
                          }
                        }}
                        className={`relative px-2.5 py-1.5 rounded-lg font-medium inline-flex items-center gap-1 transition-colors cursor-pointer ${
                          pgInputMode === 'json' ? 'text-[var(--text-main)]' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                        }`}
                      >
                        {pgInputMode === 'json' && (
                          <SlidingPill layoutId="pg-input-mode-pill" className="bg-[var(--bg-surface-solid)] shadow-xs !rounded-lg" />
                        )}
                        <Code2 className="relative z-10 w-3.5 h-3.5" />
                        <span className="relative z-10">JSON</span>
                      </button>
                    </div>
                    <PrimaryButton onClick={handleRunPlayground} disabled={pgRunning}>
                      {pgRunning ? (
                        <Loader2 className="w-4 h-4 animate-spin" />
                      ) : (
                        <Play className="w-4 h-4" />
                      )}
                      {pgRunning ? '运行中' : '运行'}
                    </PrimaryButton>
                  </div>
                </div>

                {/* Arguments Input */}
                <div className="shrink-0 max-h-[210px] overflow-y-auto pr-0.5">
                  {pgInputMode === 'json' ? (
                    <textarea
                      rows={5}
                      value={pgJsonText}
                      onChange={(e) => setPgJsonText(e.target.value)}
                      onKeyDown={(e) => {
                        if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                          e.preventDefault();
                          handleRunPlayground();
                        }
                      }}
                      className="field-input w-full font-code text-[13px] resize-y"
                    />
                  ) : Object.keys(pgProps).length === 0 ? (
                    <div className="text-[12.5px] text-[var(--text-muted)] py-1">此工具无需参数，点击「运行」即可调用</div>
                  ) : (
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                      {Object.entries(pgProps).map(([k, def]) => {
                        const isReq = pgRequired.includes(k);
                        const typ = def?.type || 'string';
                        return (
                          <div key={k} className="space-y-1">
                            <label className="flex items-center justify-between text-[12px] text-[var(--text-sub)]">
                              <span className="font-code font-medium">
                                {k}
                                {isReq && <span className="text-rose-400 ml-0.5">*</span>}
                              </span>
                              <span className="text-[11px] font-mono-num text-[var(--text-muted)]">{typ}</span>
                            </label>
                            {typ === 'boolean' ? (
                              <div className="px-3 py-1.5 rounded-xl border border-[var(--border-subtle)] flex items-center justify-between">
                                <span className="text-[12px] text-[var(--text-muted)] truncate pr-2">
                                  {def?.description || k}
                                </span>
                                <AetherSwitch
                                  checked={Boolean(pgFormVals[k])}
                                  onChange={(v) => setPgFormVals((p) => ({ ...p, [k]: v }))}
                                />
                              </div>
                            ) : (
                              <input
                                value={pgFormVals[k] ?? ''}
                                onChange={(e) => setPgFormVals((p) => ({ ...p, [k]: e.target.value }))}
                                onKeyDown={(e) => {
                                  if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                                    e.preventDefault();
                                    handleRunPlayground();
                                  }
                                }}
                                placeholder={def?.description || k}
                                className="field-input w-full font-code text-[12.5px]"
                              />
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>

                {/* Telemetry Strip + Response Viewer */}
                <div className="flex-1 min-h-0 flex flex-col gap-2 overflow-hidden">
                  {pgResult && (
                    <div className="shrink-0 px-3.5 py-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/60 flex items-center justify-between gap-3 flex-wrap text-[12.5px]">
                      <div className="flex items-center gap-3 flex-wrap">
                        <span
                          className={`inline-flex items-center gap-1 font-medium ${
                            pgResult.ok ? 'text-emerald-500' : 'text-rose-400'
                          }`}
                        >
                          {pgResult.ok ? (
                            <CheckCircle2 className="w-3.5 h-3.5" />
                          ) : (
                            <XCircle className="w-3.5 h-3.5" />
                          )}
                          {pgResult.ok ? 'ALLOW' : 'ERROR'}
                        </span>
                        <span className="font-mono-num text-[var(--text-sub)]">
                          <AnimatedNumber value={pgResult.latency_ms} />ms
                        </span>
                        <span className="font-mono-num text-[var(--text-sub)]">{fmtBytes(pgResult.response_bytes)}</span>
                        <span className="px-2 py-0.5 rounded-md bg-[var(--accent-soft)] text-[var(--accent-primary)] font-mono-num font-medium">
                          ≈ <AnimatedNumber value={pgResult.est_tokens} /> tokens
                        </span>
                        {(pgResult.saved_tokens ?? 0) > 0 && (
                          <span className="px-2 py-0.5 rounded-md bg-emerald-500/12 text-emerald-500 font-mono-num font-medium">
                            已省 ≈ <AnimatedNumber value={pgResult.saved_tokens ?? 0} /> tok
                          </span>
                        )}
                        {pgResult.wire_format === 'toon/v1' && (
                          <span className="px-2 py-0.5 rounded-md bg-sky-500/12 text-sky-500 font-code text-[11.5px] font-medium">
                            TOON{pgResult.rev ? ` · ${pgResult.rev}` : ''}
                          </span>
                        )}
                        {pgResult.wire_format === 'unchanged' && (
                          <span className="px-2 py-0.5 rounded-md bg-violet-500/12 text-violet-400 font-code text-[11.5px] font-medium">
                            304 短路{pgResult.rev ? ` · ${pgResult.rev}` : ''}
                          </span>
                        )}
                        {pgResult.chunk_id && (
                          <button
                            type="button"
                            onClick={() => {
                              const cid = pgResult.chunk_id!;
                              setPgSelectedName('result_slice');
                              setTimeout(() => {
                                setPgFormVals({ chunk_id: cid, grep: '', offset: '0', limit: '80' });
                                setPgJsonText(JSON.stringify({ chunk_id: cid, offset: 0, limit: 80 }, null, 2));
                              }, 0);
                            }}
                            className="px-2 py-0.5 rounded-md border border-[var(--accent-primary)]/40 text-[var(--accent-primary)] hover:bg-[var(--accent-soft)] text-[11.5px] font-medium cursor-pointer transition"
                          >
                            切片查看 →
                          </button>
                        )}
                        {pgResult.privacy_summary && (
                          <span className="text-[var(--text-muted)] truncate max-w-[320px]">
                            {pgResult.privacy_summary}
                          </span>
                        )}
                      </div>
                      <div className="flex items-center gap-2">
                        {pgResult.ok && pgResult.wire_text && (
                          <div className="inline-flex items-center rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] p-0.5 text-[11.5px]">
                            <button
                              type="button"
                              onClick={() => setPgViewMode('wire')}
                              className={`relative px-2 py-0.5 rounded-md transition-colors cursor-pointer ${
                                pgViewMode === 'wire'
                                  ? 'text-[var(--accent-primary)] font-medium'
                                  : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                              }`}
                            >
                              {pgViewMode === 'wire' && (
                                <SlidingPill layoutId="pg-view-mode-pill" className="bg-[var(--accent-soft)]" />
                              )}
                              <span className="relative z-10">Agent 实收</span>
                            </button>
                            <button
                              type="button"
                              onClick={() => setPgViewMode('json')}
                              className={`relative px-2 py-0.5 rounded-md transition-colors cursor-pointer ${
                                pgViewMode === 'json'
                                  ? 'text-[var(--accent-primary)] font-medium'
                                  : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                              }`}
                            >
                              {pgViewMode === 'json' && (
                                <SlidingPill layoutId="pg-view-mode-pill" className="bg-[var(--accent-soft)]" />
                              )}
                              <span className="relative z-10">原始 JSON</span>
                            </button>
                          </div>
                        )}
                        <button
                          type="button"
                          onClick={() => {
                            const txt = pgResult.ok
                              ? pgViewMode === 'wire' && pgResult.wire_text
                                ? pgResult.wire_text
                                : JSON.stringify(pgResult.data, null, 2)
                              : pgResult.error || '';
                            navigator.clipboard?.writeText(txt);
                            setCopiedPgOut(true);
                            setTimeout(() => setCopiedPgOut(false), 1500);
                            toast('已复制响应内容');
                          }}
                          className="text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center gap-1 cursor-pointer"
                        >
                          <MorphCopyIcon copied={copiedPgOut} className="w-3.5 h-3.5" />
                          {copiedPgOut ? '已复制' : '复制'}
                        </button>
                      </div>
                    </div>
                  )}

                  <pre
                    className="flex-1 min-h-0 rounded-xl p-4 font-code text-[12.5px] leading-6 overflow-auto whitespace-pre-wrap break-all"
                    style={{ background: 'var(--terminal-bg)', color: '#cbd5e1' }}
                  >
                    {!pgResult
                      ? '等待执行...'
                      : pgResult.ok
                      ? pgViewMode === 'wire' && pgResult.wire_text
                        ? pgResult.wire_text
                        : JSON.stringify(pgResult.data, null, 2)
                      : `Error: ${pgResult.error}${
                          pgResult.data ? `\n\n${JSON.stringify(pgResult.data, null, 2)}` : ''
                        }`}
                  </pre>
                </div>
              </>
            )}
          </GlassCard>
        </div>
      )}

      {/* Centered Modal: Add / Edit Upstream MCP */}
      <CenterModal
        open={mcpDrawerOpen}
        title={mcpForm.id ? `编辑外部 MCP · ${mcpForm.alias}` : '添加外部 MCP Server'}
        size="lg"
        onClose={() => setMcpDrawerOpen(false)}
        footer={
          <div className="flex justify-end gap-2.5">
            <SecondaryButton onClick={() => setMcpDrawerOpen(false)}>取消</SecondaryButton>
            <PrimaryButton onClick={handleSaveMCP} disabled={savingMcp}>
              {savingMcp ? '保存中...' : '保存配置'}
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-4">
          <ChoicePills
            value={mcpForm.transport}
            onChange={(v) => setMcpForm({ ...mcpForm, transport: v as 'stdio' | 'http' })}
            options={[
              { value: 'stdio', label: 'Stdio 本地进程', badge: 'NPX / UVX' },
              { value: 'http', label: 'Streamable HTTP / SSE', badge: 'REMOTE' },
            ]}
          />

          <FormSection title="基础连接">
            <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
              <FormField label="别名" required className="sm:col-span-4">
                <input
                  value={mcpForm.alias}
                  onChange={(e) => setMcpForm({ ...mcpForm, alias: e.target.value })}
                  className="field-input w-full font-code"
                />
              </FormField>
              {mcpForm.transport === 'http' ? (
                <FormField label="Endpoint URL" required className="sm:col-span-8">
                  <input
                    value={mcpForm.url}
                    onChange={(e) => setMcpForm({ ...mcpForm, url: e.target.value })}
                    placeholder="https://mcp.example.com/mcp"
                    className="field-input w-full font-code"
                  />
                </FormField>
              ) : (
                <>
                  <FormField label="启动命令" required className="sm:col-span-3">
                    <input
                      value={mcpForm.command}
                      onChange={(e) => setMcpForm({ ...mcpForm, command: e.target.value })}
                      className="field-input w-full font-code"
                    />
                  </FormField>
                  <FormField label="命令参数" hint="空格分隔" className="sm:col-span-5">
                    <input
                      value={mcpForm.argsText}
                      onChange={(e) => setMcpForm({ ...mcpForm, argsText: e.target.value })}
                      className="field-input w-full font-code"
                    />
                  </FormField>
                </>
              )}
            </div>

            {mcpForm.transport === 'http' ? (
              <FormField
                label="密库请求头"
                hint={mcpForm.header_keys.length > 0 ? `已存: ${mcpForm.header_keys.join(', ')}` : '每行 Key: Value'}
              >
                <textarea
                  rows={2}
                  value={mcpForm.headersText}
                  onChange={(e) => setMcpForm({ ...mcpForm, headersText: e.target.value })}
                  placeholder={mcpForm.id ? '留空保持原有密库请求头不变' : 'Authorization: Bearer xxx'}
                  className="field-input w-full font-code text-[12.5px]"
                />
              </FormField>
            ) : (
              <FormField
                label="密库环境变量"
                hint={mcpForm.env_keys.length > 0 ? `已存: ${mcpForm.env_keys.join(', ')}` : '每行 KEY=VALUE'}
              >
                <textarea
                  rows={2}
                  value={mcpForm.envText}
                  onChange={(e) => setMcpForm({ ...mcpForm, envText: e.target.value })}
                  placeholder={mcpForm.id ? '留空保持原有密库变量不变' : 'GITHUB_PERSONAL_ACCESS_TOKEN=ghp_...'}
                  className="field-input w-full font-code text-[12.5px]"
                />
              </FormField>
            )}
          </FormSection>

          <CollapsibleSection
            title="暴露策略、超时与工作目录"
            hasValue={Boolean(mcpForm.work_dir || mcpForm.note || mcpForm.expose_mode === 'lazy' || mcpForm.timeout_ms !== 15000)}
            summary={`${mcpForm.expose_mode === 'lazy' ? '懒加载' : '直出'} · ${mcpForm.timeout_ms}ms`}
          >
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField label="暴露策略">
                <AetherSelect
                  value={mcpForm.expose_mode}
                  onChange={(v) => setMcpForm({ ...mcpForm, expose_mode: v as 'direct' | 'lazy' })}
                  options={[
                    { value: 'direct', label: '直出工具列表（推荐）' },
                    { value: 'lazy', label: '按需懒加载（0 初始 Token）' },
                  ]}
                />
              </FormField>
              <FormField label="调用超时" hint="毫秒">
                <NumericInput
                  value={mcpForm.timeout_ms}
                  onChange={(timeout_ms) => setMcpForm({ ...mcpForm, timeout_ms })}
                  fallback={15000}
                  max={300000}
                  maxLength={6}
                  className="field-input w-full font-mono-num"
                />
              </FormField>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              {mcpForm.transport === 'stdio' && (
                <FormField label="工作目录">
                  <input
                    value={mcpForm.work_dir}
                    onChange={(e) => setMcpForm({ ...mcpForm, work_dir: e.target.value })}
                    className="field-input w-full font-code"
                  />
                </FormField>
              )}
              <FormField label="备注" className={mcpForm.transport === 'stdio' ? '' : 'sm:col-span-2'}>
                <input
                  value={mcpForm.note}
                  onChange={(e) => setMcpForm({ ...mcpForm, note: e.target.value })}
                  className="field-input w-full"
                />
              </FormField>
            </div>
          </CollapsibleSection>
        </div>
      </CenterModal>

      {/* Centered Modal (3-Tab): Add / Edit Custom Declarative HTTP / CLI Tool */}
      <CenterModal
        open={toolDrawerOpen}
        title={toolForm.id ? `编辑自定义工具 · ${toolForm.name}` : '新建自定义工具'}
        size="xl"
        onClose={() => setToolDrawerOpen(false)}
        footer={
          <div className="flex items-center justify-between gap-2">
            <div className="text-[12px] text-[var(--text-muted)]">
              已定义 <span className="font-mono-num text-[var(--text-main)]">{toolForm.params.length}</span> 个参数 · {toolForm.readonly ? '只读策略' : '允许写入'}
            </div>
            <div className="flex justify-end gap-2.5">
              <SecondaryButton onClick={() => setToolDrawerOpen(false)}>取消</SecondaryButton>
              <PrimaryButton onClick={handleSaveTool} disabled={savingTool}>
                {savingTool ? '保存中...' : '保存工具'}
              </PrimaryButton>
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <SegmentedTabs
              value={toolModalTab}
              onChange={setToolModalTab}
              items={[
                { id: 'basic', label: '1. 基础与调用' },
                { id: 'params', label: `2. 参数 Schema (${toolForm.params.length})` },
                { id: 'security', label: '3. 密库与安全' },
              ]}
            />
            <ChoicePills
              value={toolForm.kind}
              onChange={(v) => setToolForm({ ...toolForm, kind: v as 'http' | 'cli' })}
              options={[
                { value: 'http', label: 'HTTP 接口' },
                { value: 'cli', label: '本地 CLI' },
              ]}
              className="w-52"
            />
          </div>

          {toolModalTab === 'basic' && (
            <div className="space-y-4">
              <FormSection title="工具标识">
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                  <FormField label="MCP 工具名" hint="英文蛇形标识" required>
                    <input
                      value={toolForm.name}
                      onChange={(e) => setToolForm({ ...toolForm, name: e.target.value })}
                      className="field-input w-full font-code"
                    />
                  </FormField>
                  <FormField label="中文名称">
                    <input
                      value={toolForm.title}
                      onChange={(e) => setToolForm({ ...toolForm, title: e.target.value })}
                      className="field-input w-full"
                    />
                  </FormField>
                </div>
                <FormField label="工具描述（供 Agent 识别触发）" required>
                  <input
                    value={toolForm.description}
                    onChange={(e) => setToolForm({ ...toolForm, description: e.target.value })}
                    className="field-input w-full"
                  />
                </FormField>
              </FormSection>

              <FormSection title={toolForm.kind === 'http' ? 'HTTP 请求模板' : 'CLI 执行模板'}>
                {toolForm.kind === 'http' ? (
                  <>
                    <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
                      <FormField label="方法" className="sm:col-span-3">
                        <AetherSelect
                          value={toolForm.http_method}
                          onChange={(v) => setToolForm({ ...toolForm, http_method: v })}
                          options={[
                            { value: 'GET', label: 'GET' },
                            { value: 'POST', label: 'POST' },
                            { value: 'HEAD', label: 'HEAD' },
                          ]}
                        />
                      </FormField>
                      <FormField label="URL 模板" hint="支持 {{param}}" required className="sm:col-span-9">
                        <input
                          value={toolForm.http_url}
                          onChange={(e) => setToolForm({ ...toolForm, http_url: e.target.value })}
                          placeholder="https://internal.corp/api/task/{{id}}"
                          className="field-input w-full font-code"
                        />
                      </FormField>
                    </div>
                    {toolForm.http_method === 'POST' && (
                      <FormField label="JSON Body 模板" hint="支持 {{param}}">
                        <textarea
                          rows={3}
                          value={toolForm.http_body_template}
                          onChange={(e) => setToolForm({ ...toolForm, http_body_template: e.target.value })}
                          placeholder='{"keyword":"{{keyword}}"}'
                          className="field-input w-full font-code text-[12.5px]"
                        />
                      </FormField>
                    )}
                  </>
                ) : (
                  <>
                    <FormField label="命令模板" hint="支持 {{param}} 安全转义或 $DGB_ARG_PARAM" required>
                      <input
                        value={toolForm.cli_command}
                        onChange={(e) => setToolForm({ ...toolForm, cli_command: e.target.value })}
                        placeholder="python3 ~/.devgent-box/tools/zentao_fetch.py --target {{target}}"
                        className="field-input w-full font-code"
                      />
                    </FormField>
                    <FormField label="工作目录" hint="留空跟随当前代码库">
                      <input
                        value={toolForm.cli_work_dir}
                        onChange={(e) => setToolForm({ ...toolForm, cli_work_dir: e.target.value })}
                        className="field-input w-full font-code"
                      />
                    </FormField>
                  </>
                )}
              </FormSection>
            </div>
          )}

          {toolModalTab === 'params' && (
            <FormSection
              title="输入参数定义"
              hint={undefined}
              action={
                <button
                  type="button"
                  onClick={() =>
                    setToolForm((f) => ({
                      ...f,
                      params: [...f.params, { name: '', type: 'string', description: '', required: true }],
                    }))
                  }
                  className="inline-flex items-center gap-1 text-[12.5px] font-medium text-[var(--accent-cyan)] hover:underline cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" /> 添加参数
                </button>
              }
            >
              {toolForm.params.length === 0 ? (
                <div className="py-8 text-center text-[13px] text-[var(--text-muted)]">
                  暂未定义参数，点击右上角「添加参数」声明输入字段
                </div>
              ) : (
                <div className="space-y-2.5">
                  {toolForm.params.map((p, idx) => (
                    <div key={idx} className="p-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]/65 space-y-2.5">
                      <div className="grid grid-cols-12 gap-2.5 items-center">
                        <input
                          value={p.name}
                          onChange={(e) =>
                            setToolForm((f) => ({
                              ...f,
                              params: f.params.map((it, i) => (i === idx ? { ...it, name: e.target.value } : it)),
                            }))
                          }
                          placeholder="参数名"
                          className="field-input col-span-4 py-1.5 text-[12.5px] font-code"
                        />
                        <div className="col-span-4">
                          <AetherSelect
                            value={p.type}
                            onChange={(v) =>
                              setToolForm((f) => ({
                                ...f,
                                params: f.params.map((it, i) =>
                                  i === idx ? { ...it, type: v as CustomToolParam['type'] } : it
                                ),
                              }))
                            }
                            options={[
                              { value: 'string', label: 'string' },
                              { value: 'integer', label: 'integer' },
                              { value: 'number', label: 'number' },
                              { value: 'boolean', label: 'boolean' },
                            ]}
                          />
                        </div>
                        <div className="col-span-3 flex items-center gap-1.5 justify-end">
                          <span className="text-[11.5px] text-[var(--text-muted)]">必填</span>
                          <AetherSwitch
                            checked={p.required}
                            onChange={(v) =>
                              setToolForm((f) => ({
                                ...f,
                                params: f.params.map((it, i) => (i === idx ? { ...it, required: v } : it)),
                              }))
                            }
                          />
                        </div>
                        <button
                          type="button"
                          onClick={() =>
                            setToolForm((f) => ({ ...f, params: f.params.filter((_, i) => i !== idx) }))
                          }
                          className="col-span-1 p-1 text-[var(--text-muted)] hover:text-rose-400 cursor-pointer flex justify-center"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                      <div className="grid grid-cols-3 gap-2.5">
                        <input
                          value={p.description}
                          onChange={(e) =>
                            setToolForm((f) => ({
                              ...f,
                              params: f.params.map((it, i) => (i === idx ? { ...it, description: e.target.value } : it)),
                            }))
                          }
                          placeholder="参数说明"
                          className="field-input col-span-2 py-1.5 text-[12.5px]"
                        />
                        <input
                          value={p.default ?? ''}
                          onChange={(e) =>
                            setToolForm((f) => ({
                              ...f,
                              params: f.params.map((it, i) => (i === idx ? { ...it, default: e.target.value } : it)),
                            }))
                          }
                          placeholder="默认值"
                          className="field-input py-1.5 text-[12.5px] font-code"
                        />
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </FormSection>
          )}

          {toolModalTab === 'security' && (
            <div className="space-y-4">
              <FormSection title="密库凭据">
                {toolForm.kind === 'http' ? (
                  <FormField
                    label="加密请求头"
                    hint={toolForm.http_header_keys.length > 0 ? `已存: ${toolForm.http_header_keys.join(', ')}` : '每行 Key: Value'}
                  >
                    <textarea
                      rows={3}
                      value={toolForm.http_headers_text}
                      onChange={(e) => setToolForm({ ...toolForm, http_headers_text: e.target.value })}
                      placeholder={toolForm.id ? '留空保持原有请求头不变' : 'Authorization: Bearer ...'}
                      className="field-input w-full font-code text-[12.5px]"
                    />
                  </FormField>
                ) : (
                  <FormField
                    label="加密环境变量"
                    hint={toolForm.cli_env_keys.length > 0 ? `已存: ${toolForm.cli_env_keys.join(', ')}` : '每行 KEY=VALUE'}
                  >
                    <textarea
                      rows={3}
                      value={toolForm.cli_env_text}
                      onChange={(e) => setToolForm({ ...toolForm, cli_env_text: e.target.value })}
                      placeholder={toolForm.id ? '留空保持原有环境变量不变' : 'ZENTAO_USER=...\nZENTAO_PASS=...'}
                      className="field-input w-full font-code text-[12.5px]"
                    />
                  </FormField>
                )}
              </FormSection>

              <FormSection title="运行边界与权限">
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5 items-center">
                  <FormField label="执行超时" hint="毫秒">
                    <NumericInput
                      value={toolForm.timeout_ms}
                      onChange={(timeout_ms) => setToolForm({ ...toolForm, timeout_ms })}
                      fallback={15000}
                      max={300000}
                      maxLength={6}
                      className="field-input w-full font-mono-num"
                    />
                  </FormField>
                  <div className="px-3.5 py-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)]/60 flex items-center justify-between gap-3">
                    <div>
                      <div className="text-[12.5px] font-medium">只读策略</div>
                      <div className="text-[11.5px] text-[var(--text-muted)]">开启后拦截 HTTP 写方法</div>
                    </div>
                    <AetherSwitch checked={toolForm.readonly} onChange={(v) => setToolForm({ ...toolForm, readonly: v })} />
                  </div>
                </div>
              </FormSection>
            </div>
          )}
        </div>
      </CenterModal>
    </div>
  );
}
