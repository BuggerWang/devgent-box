import { RadioStrategyStrip, TopbarButton, TopbarSlot, UnderlineTabs } from '../components/WorkbenchChrome';
import { useI18n } from '../lib/i18n';
import { useRef, useEffect, useMemo, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import {
  Activity,
  ArrowRightLeft,
  ArrowUpRight,
  Bot,
  CheckCircle2,
  ChevronDown,
  Copy,
  KeyRound,
  Layers,
  Link2,
  Plus,
  RefreshCw,
  Sparkles,
  Terminal,
  Unlink,
} from 'lucide-react';
import {
  api,
  type AgentClientStatus,
  type AgentRuntimeSummary,
  type AuditLog,
  type ClientInventory,
  type MCPExposureSummary,
  type TokenRecord,
  type TokenScopes,
} from '../lib/api';
import {
  AetherSelect,
  AetherSwitch,
  AppTooltip,
  CenterModal,
  ConfirmAction,
  EASE_OUT_EXPO,
  GlassCard,
  PaginationBar,
  PayloadPreviewBlock,
  PrimaryButton,
  SecondaryButton,
  SegmentedTabs,
  SlideDrawer,
  useToast,
} from '../components/Primitives';
import { AnimatedNumber, SpotlightSurface } from '../components/MotionCraft';

export type AccessSubTab = 'clients' | 'tokens' | 'audit';

function fmtTok(n: number): string {
  if (n >= 1000000) return `${(n / 1000000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}K`;
  return `${n}`;
}

function matchRuntimeAgent(client: AgentClientStatus, agents: AgentRuntimeSummary[]): AgentRuntimeSummary | undefined {
  const keys = [client.id, client.name]
    .map((s) => s.toLowerCase().replace(/[^a-z0-9]/g, ''))
    .filter(Boolean);
  return agents.find((ag) => {
    const cName = (ag.client_name || '').toLowerCase().replace(/[^a-z0-9]/g, '');
    const tName = (ag.token_name || '').toLowerCase().replace(/[^a-z0-9]/g, '');
    return keys.some((k) => (cName && (cName.includes(k) || k.includes(cName))) || (tName && tName.includes(k)));
  });
}

export function AccessPage({
  workspaceId,
  initialSubTab,
  onNavigate,
}: {
  workspaceId: string;
  initialSubTab?: AccessSubTab;
  onNavigate?: (target: string) => void;
}) {
  const { tx } = useI18n();
  const toast = useToast();
  const [subTab, setSubTab] = useState<AccessSubTab>(initialSubTab ?? 'clients');
  const [diagOpen, setDiagOpen] = useState(false);
  const [gateway, setGateway] = useState('检查中…');
  const [credential, setCredential] = useState('');
  const [auth, setAuth] = useState('');
  const checkId = useRef(0);
  const [tokens, setTokens] = useState<TokenRecord[]>([]);
  const [audits, setAudits] = useState<AuditLog[]>([]);
  const [clients, setClients] = useState<AgentClientStatus[]>([]);
  const [runtimeAgents, setRuntimeAgents] = useState<AgentRuntimeSummary[]>([]);
  const [exposure, setExposure] = useState<MCPExposureSummary | null>(null);
  const [savingExposure, setSavingExposure] = useState(false);
  const [syncingSkills, setSyncingSkills] = useState(false);
  const [showExposedTools, setShowExposedTools] = useState(false);
  const [skillContent, setSkillContent] = useState('');
  const [freshToken, setFreshToken] = useState('');
  const [syncSkill, setSyncSkill] = useState(true);
  const [linkingId, setLinkingId] = useState('');
  const [linkingAll, setLinkingAll] = useState(false);
  const [lastAdopted, setLastAdopted] = useState('');

  useEffect(() => {
    if (initialSubTab) setSubTab(initialSubTab);
  }, [initialSubTab]);

  // Local Client Asset Inventory Modal (MCP Servers + Skills + One-Click Gateway Adoption)
  const [invOpen, setInvOpen] = useState(false);
  const [invLoading, setInvLoading] = useState(false);
  const [invData, setInvData] = useState<ClientInventory | null>(null);
  const [invTab, setInvTab] = useState<'mcps' | 'skills'>('mcps');
  const [adoptingName, setAdoptingName] = useState('');

  const openClientInventory = async (c: AgentClientStatus) => {
    setInvData(null);
    setInvOpen(true);
    setInvLoading(true);
    setInvTab('mcps');
    try {
      const data = await api.inspectClientInventory(c.id);
      setInvData(data);
    } catch (e: any) {
      toast(e?.message || '读取客户端资产失败', 'err');
      setInvOpen(false);
    } finally {
      setInvLoading(false);
    }
  };
  const [showUninstalled, setShowUninstalled] = useState(false);
  const [showRevokedTokens, setShowRevokedTokens] = useState(false);
  const [customModalOpen, setCustomModalOpen] = useState(false);
  const [customForm, setCustomForm] = useState({
    name: '',
    format: 'json' as 'json' | 'toml',
    config_path: '',
    root_key: 'mcpServers',
    url_field: 'url',
    type_value: 'http',
    skill_path: '',
    enabled_flag: false,
  });
  const [auditFilter, setAuditFilter] = useState('');
  const [auditStatus, setAuditStatus] = useState<'all' | 'allow' | 'deny'>('all');
  const [auditPage, setAuditPage] = useState(1);
  const [auditPageSize, setAuditPageSize] = useState(15);
  const [selectedAudit, setSelectedAudit] = useState<AuditLog | null>(null);

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [name, setName] = useState('claude-dev-readonly');
  const [scopes, setScopes] = useState<TokenScopes>({
    repo_read: true,
    db_aliases: ['*'],
    db_readonly: true,
    redis_aliases: ['*'],
    ssh_aliases: ['*'],
    ssh_readonly: true,
    docker_read: true,
    env_schema: true,
  });

  const checkGateway = async (token = '') => {
    const seq = ++checkId.current;
    setGateway('检查中…');
    setAuth('');
    try {
      const health = await fetch('/api/health', { cache: 'no-store', redirect: 'error' });
      if (!health.ok || (await health.json()).status !== 'ok') throw new Error();
      if (seq !== checkId.current) return;
      setGateway('可达');
      if (!token) return;
      setCredential('');
      setAuth('正在验证…');
      const response = await fetch('/mcp', {
        method: 'POST', redirect: 'error',
        headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token },
        body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'ping' }),
      });
      const passed = response.ok && (await response.json()).result != null;
      if (seq !== checkId.current) return;
      if (response.status === 401) setAuth('凭据无效或已吊销，请重新接入');
      else setAuth(passed ? '凭据有效' : 'MCP 验证失败，请重试');
    } catch {
      if (seq !== checkId.current) return;
      setGateway((state) => state === '检查中…' ? '无法连接' : state);
      if (token) setAuth('无法验证凭据');
    }
  };

  const recentSuccess = audits.find((item) => item.status === 'allow' && item.client_name && item.client_name.toLowerCase() !== 'playground');
  const load = async () => {
    const [t, a, sk, cl, rt, exp] = await Promise.all([
      api.listTokens(workspaceId),
      api.listAudits(workspaceId, 80),
      api.getSkill(),
      api.agentClients(),
      api.agentRuntime(workspaceId),
      api.getMCPExposure().catch(() => null),
    ]);
    setTokens(t);
    setAudits(a);
    setSkillContent(sk.content);
    setClients(cl);
    setRuntimeAgents(rt);
    if (exp) setExposure(exp);
  };

  const switchExposureMode = async (mode: 'adaptive' | 'compact' | 'router' | 'full') => {
    if (savingExposure || exposure?.mode === mode) return;
    setSavingExposure(true);
    try {
      const res = await api.updateMCPExposure(mode, syncSkill);
      setExposure(res.exposure);
      const sk = await api.getSkill().catch(() => null);
      if (sk) setSkillContent(sk.content);
      const syncedCount = res.synced_skills?.length ?? 0;
      const modeName =
        mode === 'adaptive' ? '智能裁剪' : mode === 'compact' ? '领域聚合' : mode === 'router' ? '极简路由' : '全量直出';
      toast(`已切换为「${modeName}」` + (syncedCount > 0 ? `，并同步 ${syncedCount} 个客户端 Skill` : ''));
    } catch (e: any) {
      toast(e.message || '切换失败', 'err');
    } finally {
      setSavingExposure(false);
    }
  };

  const handleSyncAllSkills = async () => {
    setSyncingSkills(true);
    try {
      const res = await api.syncAllSkills();
      setClients(res.clients);
      setSkillContent(res.content);
      toast(res.synced.length > 0 ? `已将最新动态 Skill 同步至 ${res.synced.length} 个客户端` : '暂无支持 Skill 的已接入客户端');
    } catch (e: any) {
      toast(e.message || '同步失败', 'err');
    } finally {
      setSyncingSkills(false);
    }
  };

  useEffect(() => {
    setFreshToken('');
    setCredential('');
    checkGateway();
    load().catch(() => toast('读取接入信息失败，请刷新', 'err'));
    const es = new EventSource('/api/events');
    const refreshRuntime = () => {
      api.agentRuntime(workspaceId).then(setRuntimeAgents).catch(() => {});
    };
    es.addEventListener('agent_connected', refreshRuntime);
    es.addEventListener('audit', refreshRuntime);
    return () => {
      checkId.current++;
      es.close();
    };
  }, [workspaceId]);

  const sortedClients = useMemo(() => {
    return [...clients].sort((a, b) => Number(b.linked) - Number(a.linked) || Number(b.detected) - Number(a.detected));
  }, [clients]);

  const mcpJSON = JSON.stringify(
    {
      mcpServers: {
        'devgent-box': {
          type: 'http',
          url: `${window.location.origin}/mcp`,
          headers: {
            Authorization: `Bearer ${freshToken || '<YOUR_SCOPED_TOKEN>'}`,
          },
        },
      },
    },
    null,
    2
  );

  const copy = async (txt: string, msg: string) => {
    try {
      await navigator.clipboard.writeText(txt);
      toast(msg);
    } catch {
      toast('复制失败，请检查剪贴板权限', 'err');
    }
  };

  const issueToken = async () => {
    if (!name.trim()) return;
    const res = await api.createToken(workspaceId, name.trim(), scopes);
    setFreshToken(res.raw_token);
    setDrawerOpen(false);
    load();
    toast('Token 已签发并填入配置');
  };

  const handleLink = async (client: AgentClientStatus) => {
    setLinkingId(client.id);
    try {
      const res = await api.linkAgentClient({
        client_id: client.id,
        workspace_id: workspaceId,
        raw_token: freshToken || undefined,
        sync_skill: syncSkill,
      });
      setClients((prev) => prev.map((c) => (c.id === client.id ? res.client : c)));
      if (res.issued_token) {
        api.listTokens(workspaceId).then(setTokens).catch(() => {});
      }
      toast(`已配置 ${client.name}${syncSkill ? ' 并同步 SKILL.md' : ''}`);
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setLinkingId('');
    }
  };

  const handleUnlink = async (client: AgentClientStatus) => {
    setLinkingId(client.id);
    try {
      const res = await api.unlinkAgentClient({ client_id: client.id, remove_skill: false });
      setClients((prev) => prev.map((c) => (c.id === client.id ? res.client : c)));
      toast(`已断开 ${client.name}`);
    } catch (e: any) {
      toast(e.message, 'err');
    } finally {
      setLinkingId('');
    }
  };

  const linkedCount = clients.filter((c) => c.linked).length;
  const activeTokenCount = tokens.filter((t) => !t.revoked).length;
  const onlineAgentCount = runtimeAgents.filter((a) => a.online).length;

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden">
      <TopbarSlot
        context={
          <UnderlineTabs
            value={subTab}
            onChange={setSubTab}
            items={[
              { id: 'clients', label: tx('客户端与策略', 'Clients & Strategy'), badge: linkedCount || undefined, icon: <Link2 className="w-3.5 h-3.5" /> },
              { id: 'tokens', label: tx('访问令牌', 'Access Tokens'), badge: activeTokenCount || undefined, icon: <KeyRound className="w-3.5 h-3.5" /> },
              { id: 'audit', label: tx('审计日志', 'Audit Log'), badge: audits.length || undefined, icon: <Activity className="w-3.5 h-3.5" /> },
            ]}
          />
        }
        actions={
          <>
            {onlineAgentCount > 0 && (
              <span className="hidden sm:inline-flex items-center gap-1.5 h-[30px] px-2.5 rounded-lg border border-emerald-500/30 bg-emerald-500/8 text-[11.5px] font-mono-num text-emerald-400">
                <span className="w-1.5 h-1.5 rounded-full bg-emerald-400" />
                {onlineAgentCount} {tx('Agent 在线', 'Online')}
              </span>
            )}
            <AppTooltip content={tx('测试本机网关连通性与 Token 鉴权', 'Test local gateway connectivity and auth')} side="bottom">
              <TopbarButton
                onClick={() => {
                  checkGateway();
                  setDiagOpen(true);
                }}
              >
                <span className={`w-2 h-2 rounded-full ${gateway.includes('可达') ? 'bg-emerald-500' : 'bg-amber-400'}`} />
                <span>{tx('连接诊断', 'Diagnostics')}</span>
              </TopbarButton>
            </AppTooltip>
          </>
        }
      />

      {/* TAB 1: Clients & Exposure Strategy */}
      {subTab === 'clients' && (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
          {/* Compact MCP Exposure Strategy Strip (Zero Nested Card Cages) */}
          {exposure && (
            <GlassCard spotlight className="telemetry-deck p-4 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2.5 flex-wrap">
                  <Sparkles className="w-4 h-4 text-[var(--accent-primary)]" />
                  <span className="text-[14.5px] font-semibold">{tx('MCP 暴露策略', 'MCP Exposure Strategy')}</span>
                  {exposure.saved_schema_tokens > 0 && exposure.full_schema_tokens > 0 && (
                    <span className="text-[11.5px] font-mono-num px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-500 font-medium">
                      {tx('省', 'Saved')} <AnimatedNumber value={Math.round((exposure.saved_schema_tokens / exposure.full_schema_tokens) * 100)} />% Schema Token
                    </span>
                  )}
                </div>

                <RadioStrategyStrip
                  value={exposure.mode}
                  onChange={(m) => switchExposureMode(m)}
                  items={[
                    { id: 'adaptive', label: '智能裁剪' },
                    { id: 'compact', label: '领域聚合' },
                    { id: 'router', label: '极简路由' },
                    { id: 'full', label: '全量直出' },
                  ]}
                />
              </div>

              {/* EvilCharts-style Live Schema Token Compression Gauge */}
              {exposure.full_schema_tokens > 0 && (() => {
                const usedPct = Math.max(
                  4,
                  Math.min(100, Math.round((exposure.est_schema_tokens / exposure.full_schema_tokens) * 100))
                );
                const savedPct = Math.max(0, 100 - usedPct);
                return (
                  <div className="flex items-center gap-3">
                    <div className="relative flex-1 h-2 rounded-full bg-emerald-500/12 border border-[var(--border-subtle)]/70 overflow-hidden">
                      <div
                        className="absolute inset-0 opacity-65"
                        style={{
                          backgroundImage:
                            'repeating-linear-gradient(45deg, rgba(16,185,129,0.22) 0, rgba(16,185,129,0.22) 4px, transparent 4px, transparent 8px)',
                        }}
                      />
                      <motion.div
                        animate={{ width: `${usedPct}%` }}
                        transition={{ duration: 0.38, ease: EASE_OUT_EXPO }}
                        className="relative h-full rounded-full bg-[var(--accent-primary)]"
                      />
                    </div>
                    <div className="shrink-0 flex items-center gap-2 text-[11px] font-mono-num text-[var(--text-muted)]">
                      <span>常驻 {usedPct}%</span>
                      {savedPct > 0 && <span className="text-emerald-500 font-medium">已省 {savedPct}%</span>}
                    </div>
                  </div>
                );
              })()}

              <div className="pt-2.5 border-t border-[var(--border-subtle)] flex items-center justify-between gap-4 flex-wrap text-[12.5px]">
                <div className="flex items-center gap-5 flex-wrap font-mono-num text-[var(--text-sub)]">
                  <span>
                    暴露工具 <strong className="text-[var(--text-main)]"><AnimatedNumber value={exposure.exposed_count} /></strong>/{exposure.total_available}
                    {exposure.pruned_count > 0 && (
                      <span className="text-[var(--text-muted)] ml-1">（隐藏 <AnimatedNumber value={exposure.pruned_count} />）</span>
                    )}
                  </span>
                  <span>
                    常驻预估{' '}
                    <strong className="text-[var(--accent-primary)]">
                      ~<AnimatedNumber value={exposure.est_schema_tokens} format={fmtTok} /> tok
                    </strong>
                    {exposure.saved_schema_tokens > 0 && (
                      <span className="text-emerald-500 ml-1">
                        省 ~<AnimatedNumber value={exposure.saved_schema_tokens} format={fmtTok} />
                      </span>
                    )}
                  </span>
                  <span className="hidden md:inline-flex items-center gap-1.5 font-sans">
                    <span className="text-[var(--text-muted)]">已激活：</span>
                    {exposure.active_domains.slice(0, 6).map((d) => (
                      <span key={d} className="text-[11px] px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-sub)]">
                        {d}
                      </span>
                    ))}
                    {exposure.active_domains.length > 6 && (
                      <span className="text-[11px] text-[var(--text-muted)]">+{exposure.active_domains.length - 6}</span>
                    )}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setShowExposedTools((v) => !v)}
                  className="text-[12px] text-[var(--accent-primary)] hover:underline cursor-pointer shrink-0"
                >
                  {showExposedTools ? '收起工具清单' : `查看已暴露 (${exposure.exposed_tools.length})`}
                </button>
              </div>

              <AnimatePresence initial={false}>
                {showExposedTools && (
                  <motion.div
                    initial={{ height: 0, opacity: 0 }}
                    animate={{ height: 'auto', opacity: 1 }}
                    exit={{ height: 0, opacity: 0 }}
                    transition={{ duration: 0.18, ease: EASE_OUT_EXPO }}
                    className="overflow-hidden"
                  >
                    <div className="flex flex-wrap gap-1.5 pt-2.5 border-t border-[var(--border-subtle)]/70">
                      {exposure.exposed_tools.map((name) => (
                        <span
                          key={name}
                          className="font-code text-[11.5px] px-2 py-0.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--text-sub)]"
                        >
                          {name}
                        </span>
                      ))}
                    </div>
                  </motion.div>
                )}
              </AnimatePresence>
            </GlassCard>
          )}

          {/* Multi-Agent Auto-Discovery & Surgical Linker (with Fused Runtime Telemetry) */}
          <GlassCard className="p-5 space-y-4">
            {(() => {
              const detectedClients = sortedClients.filter((c) => c.detected || c.linked || c.source === 'custom' || c.source === 'discovered');
              const uninstalledClients = sortedClients.filter((c) => !c.detected && !c.linked && c.source !== 'custom' && c.source !== 'discovered');
              const unlinkedDetectedCount = detectedClients.filter((c) => c.detected && !c.linked).length;
              const matchedRuntimeKeys = new Set<string>();

              const renderClientCard = (c: AgentClientStatus) => {
                const busy = linkingId === c.id;
                const rt = matchRuntimeAgent(c, runtimeAgents);
                if (rt) matchedRuntimeKeys.add(`${rt.client_name}-${rt.token_name}`);

                return (
                  <SpotlightSurface
                    key={c.id}
                    className={`p-4 rounded-xl border flex flex-col justify-between gap-3 transition-colors ${
                      c.linked
                        ? 'border-[var(--accent-border)] bg-[var(--accent-soft)]/70'
                        : 'border-[var(--border-subtle)] bg-[var(--bg-base)]/75 hover:border-[var(--border-bright)]'
                    }`}
                  >
                    <div className="space-y-2">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[15px] font-semibold truncate text-[var(--text-main)] flex items-center gap-1.5">
                          {rt?.online && <span className="w-2 h-2 rounded-full bg-emerald-400 shrink-0" />}
                          <span className="truncate">{c.name}</span>
                        </span>
                        <div className="flex items-center gap-1.5 shrink-0">
                          {c.source === 'custom' && (
                            <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-violet-500/12 text-violet-400 font-medium">自定义</span>
                          )}
                          <span className="text-[11px] uppercase text-[var(--text-muted)] font-code">
                            {c.format}
                          </span>
                        </div>
                      </div>
                      <div className="text-[12px] font-code text-[var(--text-muted)] truncate" title={c.config_path}>
                        {c.config_path}
                      </div>
                      <div className="flex items-center justify-between gap-2 text-[12.5px]">
                        {c.linked ? (
                          <span className="inline-flex items-center gap-1.5 text-emerald-400 font-medium">
                            <CheckCircle2 className="w-3.5 h-3.5" /> 已接入
                          </span>
                        ) : c.detected ? (
                          <span className="text-[var(--text-sub)]">已检测</span>
                        ) : (
                          <span className="text-[var(--text-muted)]">未安装</span>
                        )}
                        <div className="flex items-center gap-1.5">
                          {rt && (
                            <span className="text-[11.5px] font-mono-num text-[var(--text-sub)]" title={`近 7 天调用 ${rt.calls} 次 · 载荷 ${fmtTok(rt.est_tokens)} tok`}>
                              {rt.calls} 次 · {fmtTok(rt.est_tokens)}
                            </span>
                          )}
                          {c.skill_installed && (
                            <span className="text-[11px] px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-sub)]">Skill</span>
                          )}
                        </div>
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      {c.linked ? (
                        <>
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => handleLink(c)}
                            className="btn-press flex-1 py-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] text-[13px] font-medium text-[var(--text-main)] cursor-pointer disabled:opacity-50"
                          >
                            更新配置
                          </button>
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => handleUnlink(c)}
                            className="btn-press px-2.5 py-1.5 rounded-lg border border-rose-500/35 bg-[var(--bg-surface-solid)] text-rose-400 hover:bg-rose-500/10 text-[13px] flex items-center gap-1 cursor-pointer disabled:opacity-50"
                            title="断开接入"
                          >
                            <Unlink className="w-3.5 h-3.5" />
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => handleLink(c)}
                          className="btn-press flex-1 py-1.5 rounded-lg border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] hover:bg-[var(--bg-elevated)] text-[var(--text-main)] text-[13px] font-medium flex items-center justify-center gap-1.5 transition-colors cursor-pointer disabled:opacity-50"
                        >
                          <Link2 className="w-3.5 h-3.5 text-[var(--text-sub)]" />
                          {busy ? '写入中...' : '一键接入'}
                        </button>
                      )}
                      {c.detected && (
                        <button
                          type="button"
                          onClick={() => openClientInventory(c)}
                          className="btn-press px-2.5 py-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[var(--text-sub)] hover:text-[var(--text-main)] text-[12px] flex items-center gap-1 cursor-pointer"
                          title="管理该客户端的 MCP 与 Skills 资产"
                          aria-label="管理 MCP 与 Skills"
                        >
                          <Layers className="w-3.5 h-3.5" />
                          <span className="whitespace-nowrap">资产</span>
                        </button>
                      )}
                      {c.source === 'custom' && (
                        <ConfirmAction
                          onConfirm={async () => {
                            await api.deleteCustomAgent(c.id);
                            toast('已删除自定义客户端');
                            await load();
                          }}
                        />
                      )}
                    </div>
                  </SpotlightSurface>
                );
              };

              const renderedDetected = detectedClients.map(renderClientCard);
              const unmatchedRuntime = runtimeAgents.filter((ag) => !matchedRuntimeKeys.has(`${ag.client_name}-${ag.token_name}`));

              return (
                <>
                  <div className="flex items-center justify-between flex-wrap gap-3">
                    <div className="flex items-center gap-2.5 flex-wrap">
                      <Terminal className="w-4 h-4 text-[var(--accent-primary)]" />
                      <span className="text-[15px] font-semibold">本机客户端 ({detectedClients.length})</span>
                      <button
                        type="button"
                        onClick={async () => {
                          await load();
                          toast('已刷新本机客户端');
                        }}
                        className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] flex items-center gap-1 cursor-pointer transition-colors"
                      >
                        <RefreshCw className="w-3 h-3" /> 刷新
                      </button>
                    </div>
                    <div className="flex items-center gap-2.5 flex-wrap">
                      <div className="flex items-center gap-2 text-[12.5px] text-[var(--text-sub)]">
                        <span>同步 Skill</span>
                        <AetherSwitch size="sm" checked={syncSkill} onChange={setSyncSkill} />
                      </div>
                      <SecondaryButton
                        disabled={syncingSkills}
                        onClick={handleSyncAllSkills}
                        className="py-1.5 px-3 text-[12.5px]"
                      >
                        <Sparkles className={`w-3.5 h-3.5 ${syncingSkills ? 'animate-spin' : ''}`} />
                        {syncingSkills ? '同步中...' : '刷新全部 Skill'}
                      </SecondaryButton>
                      {unlinkedDetectedCount > 0 && (
                        <PrimaryButton
                          disabled={linkingAll}
                          onClick={async () => {
                            setLinkingAll(true);
                            try {
                              const res = await api.linkAllDetectedAgents({ workspace_id: workspaceId, sync_skill: syncSkill });
                              toast(`已接入 ${res.linked.length} 个客户端`);
                              await load();
                            } catch (e: any) {
                              toast(e.message, 'err');
                            } finally {
                              setLinkingAll(false);
                            }
                          }}
                          className="py-1.5 px-3.5 text-[13px]"
                        >
                          <Link2 className="w-3.5 h-3.5" />
                          {linkingAll ? '接入中...' : `全部接入 (${unlinkedDetectedCount})`}
                        </PrimaryButton>
                      )}
                      <SecondaryButton onClick={() => setCustomModalOpen(true)} className="py-1.5 px-3 text-[12.5px]">
                        <Plus className="w-3.5 h-3.5" /> 自定义
                      </SecondaryButton>
                    </div>
                  </div>

                  {detectedClients.length === 0 ? (
                    <div className="py-8 text-center text-[13px] text-[var(--text-muted)]">
                      未检测到本机客户端
                    </div>
                  ) : (
                    <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-3.5">
                      {renderedDetected}
                    </div>
                  )}

                  {unmatchedRuntime.length > 0 && (
                    <div className="pt-3 border-t border-[var(--border-subtle)] flex items-center gap-2 flex-wrap text-[12px]">
                      <span className="text-[var(--text-muted)] flex items-center gap-1.5">
                        <Bot className="w-3.5 h-3.5" /> 其他活跃客户端：
                      </span>
                      {unmatchedRuntime.map((ag) => (
                        <span
                          key={`${ag.client_name}-${ag.token_name}`}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/50 font-mono-num text-[var(--text-sub)]"
                        >
                          <span className={`w-1.5 h-1.5 rounded-full ${ag.online ? 'bg-emerald-400' : 'bg-zinc-400'}`} />
                          <span className="text-[var(--text-main)] font-medium">{ag.client_name}</span>
                          <span>{ag.calls} 次 · {fmtTok(ag.est_tokens)}</span>
                        </span>
                      ))}
                    </div>
                  )}

                  {uninstalledClients.length > 0 && (
                    <div className="pt-2 border-t border-[var(--border-subtle)] space-y-3">
                      <button
                        type="button"
                        onClick={() => setShowUninstalled((v) => !v)}
                        className="flex items-center gap-2 text-[12.5px] text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer transition-colors"
                      >
                        <ChevronDown className={`w-4 h-4 transition-transform ${showUninstalled ? 'rotate-180' : ''}`} />
                        {showUninstalled ? '收起' : '更多'}支持客户端 ({uninstalledClients.length})
                      </button>
                      {showUninstalled && (
                        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-3.5">
                          {uninstalledClients.map(renderClientCard)}
                        </div>
                      )}
                    </div>
                  )}
                </>
              );
            })()}
          </GlassCard>
        </div>
      )}

      {/* TAB 2: Scoped Tokens & Manual JSON Config */}
      {subTab === 'tokens' && (
        <div className="flex-1 min-h-0 overflow-y-auto pr-1">
          <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
            <GlassCard className="lg:col-span-6 p-6 space-y-4">
              <div className="flex items-center justify-between">
                <div>
                  <span className="text-[15.5px] font-semibold">Scoped Tokens</span>
                  <div className="text-[12px] text-[var(--text-muted)] mt-1">Agent 写入受资源权限限制，控制台 SQL 编辑器只读。</div>
                </div>
                <PrimaryButton onClick={() => setDrawerOpen(true)} className="px-3.5 py-1.5 text-[13px]">
                  <Plus className="w-4 h-4" /> 签发
                </PrimaryButton>
              </div>

              {freshToken && (
                <div className="p-3.5 rounded-xl border border-emerald-500/40 bg-emerald-500/8 space-y-1">
                  <div className="text-[12.5px] font-semibold text-emerald-400">Token 明文（仅显示一次）</div>
                  <div className="font-mono-num text-[13px] break-all select-all">{freshToken}</div>
                </div>
              )}

              {(() => {
                const activeTokens = tokens.filter((t) => !t.revoked);
                const revokedTokens = tokens.filter((t) => t.revoked);
                const renderTokenCard = (t: TokenRecord) => (
                  <div
                    key={t.id}
                    className={`p-4 rounded-xl border space-y-2 ${
                      t.revoked ? 'border-[var(--border-subtle)] opacity-55' : 'border-[var(--border-bright)]/55 bg-[var(--bg-elevated)]/45'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="min-w-0">
                        <span className="text-[14px] font-semibold font-mono-num">{t.name}</span>
                        <span className="ml-2 text-[12px] font-mono-num text-[var(--text-muted)]">{t.token_prefix}</span>
                      </div>
                      {t.revoked ? (
                        <div className="flex items-center gap-2 shrink-0">
                          <span className="text-[12px] font-mono-num text-[var(--text-muted)]">已吊销</span>
                          <button
                            type="button"
                            onClick={async () => {
                              await api.deleteToken(t.id);
                              load();
                              toast(`已删除 ${t.name}`);
                            }}
                            className="text-[12px] text-rose-400 hover:underline cursor-pointer"
                          >
                            删除
                          </button>
                        </div>
                      ) : (
                        <ConfirmAction
                          iconOnly={false}
                          label="吊销"
                          className="text-[12.5px] font-mono-num text-rose-400"
                          onConfirm={async () => {
                            await api.revokeToken(t.id);
                            load();
                            toast(`已吊销 ${t.name}`);
                          }}
                        />
                      )}
                    </div>
                    <div className="flex flex-wrap gap-1.5 text-[12px] font-mono-num">
                      {t.scopes.repo_read && <span className="px-2 py-0.5 rounded bg-indigo-500/12 text-indigo-400">SCM</span>}
                      {t.scopes.db_aliases?.length > 0 && <span className="px-2 py-0.5 rounded bg-sky-500/12 text-sky-400">DB</span>}
                      {t.scopes.redis_aliases?.length > 0 && <span className="px-2 py-0.5 rounded bg-rose-500/12 text-rose-400">Redis</span>}
                      {t.scopes.ssh_aliases?.length > 0 && <span className="px-2 py-0.5 rounded bg-emerald-500/12 text-emerald-400">SSH{t.scopes.docker_read ? '+Docker' : ''}</span>}
                      {t.scopes.env_schema && <span className="px-2 py-0.5 rounded bg-amber-500/12 text-amber-400">.env</span>}
                    </div>
                  </div>
                );

                return (
                  <div className="space-y-2.5">
                    {activeTokens.length === 0 ? (
                      <div className="py-6 text-center text-[13px] text-[var(--text-muted)]">暂无活跃令牌</div>
                    ) : (
                      activeTokens.map(renderTokenCard)
                    )}
                    {revokedTokens.length > 0 && (
                      <div className="pt-2 border-t border-[var(--border-subtle)] space-y-2.5">
                        <button
                          type="button"
                          onClick={() => setShowRevokedTokens((v) => !v)}
                          className="flex items-center gap-1.5 text-[12px] text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer transition-colors"
                        >
                          <ChevronDown className={`w-3.5 h-3.5 transition-transform ${showRevokedTokens ? 'rotate-180' : ''}`} />
                          {showRevokedTokens ? '收起' : '查看'}已吊销令牌 ({revokedTokens.length})
                        </button>
                        {showRevokedTokens && revokedTokens.map(renderTokenCard)}
                      </div>
                    )}
                  </div>
                );
              })()}
            </GlassCard>

            <GlassCard className="lg:col-span-6 p-6 flex flex-col justify-between space-y-4">
              <div className="space-y-3">
                <div className="flex items-center justify-between">
                  <span className="text-[15.5px] font-semibold">手动配置</span>
                  <span className="text-[12px] font-mono-num text-[var(--accent-cyan)]">Streamable HTTP</span>
                </div>
                <pre className="rounded-xl p-4 text-[13px] font-code leading-relaxed overflow-x-auto" style={{ background: 'var(--terminal-bg)', color: '#cbd5e1' }}>
                  <code>{mcpJSON}</code>
                </pre>
              </div>
              <div className="flex gap-3">
                <PrimaryButton onClick={() => copy(mcpJSON, '已复制 MCP 配置')} className="flex-1 py-2.5">
                  <Copy className="w-4 h-4" /> 复制 MCP JSON
                </PrimaryButton>
                <button
                  type="button"
                  onClick={() => copy(skillContent, '已复制 SKILL.md')}
                  className="btn-press flex-1 py-2.5 rounded-xl text-[14px] font-medium border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] hover:text-[var(--text-main)] flex items-center justify-center gap-2 transition-colors cursor-pointer"
                >
                  <Copy className="w-4 h-4" /> 复制 Skill
                </button>
              </div>
            </GlassCard>
          </div>
        </div>
      )}

      {/* TAB 3: Full Searchable Audit Ledger */}
      {subTab === 'audit' && (
        <div className="flex-1 min-h-0 flex flex-col overflow-hidden">
          <GlassCard className="flex-1 min-h-0 p-5 flex flex-col gap-3 overflow-hidden">
            {(() => {
              const filteredAudits = audits.filter((a) => {
                if (auditStatus !== 'all' && a.status !== auditStatus) return false;
                const q = auditFilter.trim().toLowerCase();
                if (!q) return true;
                return (
                  (a.client_name || '').toLowerCase().includes(q) ||
                  a.tool_name.toLowerCase().includes(q) ||
                  a.target.toLowerCase().includes(q) ||
                  a.token_name.toLowerCase().includes(q) ||
                  a.privacy_summary.toLowerCase().includes(q)
                );
              });
              const totalAuditPages = Math.max(1, Math.ceil(filteredAudits.length / auditPageSize));
              const safeAuditPage = Math.min(auditPage, totalAuditPages);
              const pagedAudits = filteredAudits.slice(
                (safeAuditPage - 1) * auditPageSize,
                safeAuditPage * auditPageSize
              );
              return (
                <>
                  <div className="shrink-0 flex items-center justify-between flex-wrap gap-3">
                    <div className="flex items-center gap-2.5">
                      <Activity className="w-4 h-4 text-[var(--accent-primary)]" />
                      <span className="text-[15px] font-semibold">调用审计日志</span>
                      <span className="text-[12.5px] font-mono-num text-[var(--text-muted)]">{filteredAudits.length} 条</span>
                    </div>
                    <div className="flex items-center gap-2 flex-wrap">
                      <SegmentedTabs
                        value={auditStatus}
                        onChange={(st) => {
                          setAuditStatus(st);
                          setAuditPage(1);
                        }}
                        items={[
                          { id: 'all', label: '全部' },
                          { id: 'allow', label: '放行' },
                          { id: 'deny', label: '拦截' },
                        ]}
                      />
                      <input
                        value={auditFilter}
                        onChange={(e) => {
                          setAuditFilter(e.target.value);
                          setAuditPage(1);
                        }}
                        placeholder="筛选 Agent / 工具 / 目标..."
                        className="field-input py-1.5 px-3 w-56 text-[12.5px] font-mono-num"
                      />
                    </div>
                  </div>
                  <div className="flex-1 min-h-0 overflow-auto rounded-xl border border-[var(--border-subtle)]">
                    <table className="data-grid-lite w-full text-left border-collapse font-mono-num text-[13px]">
                      <thead className="bg-[var(--bg-elevated)] text-[var(--text-muted)] sticky top-0 z-10">
                        <tr>
                          <th className="py-3 px-4 border-b border-[var(--border-subtle)]">时间</th>
                          <th className="py-3 px-4 border-b border-[var(--border-subtle)]">Agent / Token</th>
                          <th className="py-3 px-4 border-b border-[var(--border-subtle)]">工具 / 目标</th>
                          <th className="py-3 px-4 border-b border-[var(--border-subtle)]">摘要</th>
                          <th className="py-3 px-4 border-b border-[var(--border-subtle)]">状态 / 载荷</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--border-subtle)]">
                        {pagedAudits.length === 0 ? (
                          <tr>
                            <td colSpan={5} className="py-10 text-center text-[var(--text-muted)]">
                              暂无匹配审计记录
                            </td>
                          </tr>
                        ) : (
                          (() => {
                            const maxLat = Math.max(40, ...pagedAudits.map((x) => x.latency_ms || 0));
                            return pagedAudits.map((a) => {
                              const latPct = Math.min(100, Math.max(5, Math.round(((a.latency_ms || 1) / maxLat) * 100)));
                              const barColor =
                                a.status !== 'allow'
                                  ? 'bg-rose-500'
                                  : a.latency_ms > 500
                                    ? 'bg-amber-500'
                                    : a.latency_ms > 120
                                      ? 'bg-sky-500'
                                      : 'bg-emerald-500';
                              const savedTok = (a as any).saved_tokens ?? 0;
                              return (
                                <tr key={a.id} onClick={() => setSelectedAudit(a)} className="hover:bg-[var(--bg-hover)] cursor-pointer transition-colors">
                                  <td className="py-2 px-4 text-[var(--text-muted)] whitespace-nowrap">{a.ts.replace('T', ' ').slice(0, 19)}</td>
                                  <td className="py-2 px-4 whitespace-nowrap">
                                    {a.client_name ? (
                                      <span className="text-sky-500 font-medium mr-1.5">{a.client_name}</span>
                                    ) : null}
                                    <span className="text-[var(--text-muted)]">{a.token_name}</span>
                                  </td>
                                  <td className="py-2 px-4 font-code text-[var(--accent-cyan)] whitespace-nowrap">{a.tool_name}{a.target ? ` · ${a.target}` : ''}</td>
                                  <td className="py-2 px-4 text-[var(--text-sub)] max-w-[360px] truncate">{a.privacy_summary}</td>
                                  <td className="py-2 px-4 whitespace-nowrap min-w-[185px]">
                                    <div className="flex items-center justify-between gap-2 text-[12px]">
                                      <span className={a.status === 'allow' ? 'text-emerald-500 font-medium' : 'text-rose-500 font-medium'}>
                                        {a.status.toUpperCase()} · {a.latency_ms}ms
                                      </span>
                                      <span className="text-[var(--text-muted)] inline-flex items-center gap-1">
                                        {a.est_tokens ? `≈${fmtTok(a.est_tokens)}` : ''}
                                        {savedTok > 0 && (
                                          <span className="px-1 py-0.5 rounded text-[11.5px] leading-none bg-emerald-500/12 text-emerald-500 font-medium">
                                            省{fmtTok(savedTok)}
                                          </span>
                                        )}
                                      </span>
                                    </div>
                                    <div className="mt-1 h-[3px] w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                                      <div className={`h-full rounded-full ${barColor}`} style={{ width: `${latPct}%` }} />
                                    </div>
                                  </td>
                                </tr>
                              );
                            });
                          })()
                        )}
                      </tbody>
                    </table>
                  </div>
                  {filteredAudits.length > 0 && (
                    <div className="shrink-0">
                      <PaginationBar
                        page={safeAuditPage}
                        pageSize={auditPageSize}
                        total={filteredAudits.length}
                        pageSizeOptions={[15, 30, 50]}
                        onPageChange={setAuditPage}
                        onPageSizeChange={(sz) => {
                          setAuditPageSize(sz);
                          setAuditPage(1);
                        }}
                      />
                    </div>
                  )}
                </>
              );
            })()}
          </GlassCard>
        </div>
      )}

      {/* On-Demand Connection & Auth Diagnostics Modal */}
      <CenterModal
        open={diagOpen}
        title="MCP 连接诊断"
        subtitle={`${window.location.origin}/mcp`}
        size="md"
        onClose={() => setDiagOpen(false)}
        footer={
          <div className="flex items-center justify-between">
            <SecondaryButton
              onClick={() => {
                checkGateway();
                load().catch(() => toast('刷新失败', 'err'));
              }}
            >
              <RefreshCw className="w-3.5 h-3.5" /> 重新探测
            </SecondaryButton>
            <SecondaryButton onClick={() => setDiagOpen(false)}>关闭</SecondaryButton>
          </div>
        }
      >
        <div className="space-y-4">
          <div className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/45 space-y-2 text-[13px]">
            <div className="flex items-center justify-between">
              <span className="text-[var(--text-muted)]">网关健康探测</span>
              <span
                role="status"
                className={`font-mono-num flex items-center gap-1.5 ${
                  gateway.includes('可达') ? 'text-emerald-400' : 'text-amber-400'
                }`}
              >
                <span className={`w-1.5 h-1.5 rounded-full ${gateway.includes('可达') ? 'bg-emerald-400' : 'bg-amber-400'}`} />
                {gateway}
              </span>
            </div>
            <div className="flex items-center justify-between">
              <span className="text-[var(--text-muted)]">已接入客户端</span>
              <span className="font-mono-num text-[var(--text-main)]">{linkedCount} 个</span>
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-[var(--text-muted)] shrink-0">最近成功调用</span>
              {recentSuccess ? (
                <span className="font-code text-[12px] text-[var(--accent-primary)] truncate">
                  {recentSuccess.client_name} → {recentSuccess.tool_name}
                </span>
              ) : (
                <span className="text-[12px] text-[var(--text-muted)]">暂无记录</span>
              )}
            </div>
          </div>

          <form
            className="space-y-2.5"
            onSubmit={(event) => {
              event.preventDefault();
              checkGateway(credential.trim() || freshToken);
            }}
          >
            <label className="block text-[12.5px] font-medium text-[var(--text-sub)]">手工验证 Token 鉴权（排障用）</label>
            <div className="flex items-center gap-2">
              <input
                className="field-input flex-1 py-2 text-[12.5px] font-code"
                type="password"
                autoComplete="off"
                aria-label="待验证的 MCP Token"
                placeholder={freshToken ? '默认验证刚签发的 Token' : 'dgb_tok_...'}
                value={credential}
                onChange={(event) => {
                  setCredential(event.target.value);
                  setAuth('');
                }}
              />
              <PrimaryButton
                type="submit"
                disabled={!(credential.trim() || freshToken) || auth === '正在验证…'}
                className="px-3.5 py-2 text-[12.5px] shrink-0"
              >
                验证
              </PrimaryButton>
            </div>
            {auth && (
              <div
                role="status"
                className={`text-[12.5px] font-mono-num ${
                  auth.includes('有效') ? 'text-emerald-400' : auth.includes('失败') || auth.includes('无效') || auth.includes('无法') ? 'text-rose-400' : 'text-[var(--text-muted)]'
                }`}
              >
                {auth}
              </div>
            )}
          </form>
        </div>
      </CenterModal>

      <SlideDrawer
        open={Boolean(selectedAudit)}
        title={selectedAudit ? `审计详情 · ${selectedAudit.tool_name}` : '审计详情'}
        onClose={() => setSelectedAudit(null)}
      >
        {selectedAudit && (
          <div className="space-y-3.5 font-mono-num text-[13px]">
            <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">时间</span><span>{selectedAudit.ts.replace('T', ' ').slice(0, 19)}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">发起 Agent</span><span className="text-sky-400">{selectedAudit.client_name || '—'}{selectedAudit.client_version ? ` v${selectedAudit.client_version}` : ''}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">Token</span><span>{selectedAudit.token_name}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">工具</span><span className="text-[var(--accent-cyan)]">{selectedAudit.tool_name}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">目标</span><span>{selectedAudit.target || '—'}</span></div>
              <div className="flex justify-between gap-2"><span className="text-[var(--text-muted)]">状态</span><span className={selectedAudit.status === 'allow' ? 'text-emerald-400' : 'text-rose-400'}>{selectedAudit.status.toUpperCase()} · {selectedAudit.latency_ms}ms</span></div>
            </div>
            {(selectedAudit.decision_steps?.length ?? 0) > 0 && (
              <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-2">
                <div className="text-[11.5px] text-[var(--text-muted)]">网关决策轨迹</div>
                {selectedAudit.decision_steps!.map((st, idx) => (
                  <div key={idx} className="text-[12.5px] leading-relaxed">{idx + 1}. {st}</div>
                ))}
              </div>
            )}
            <div className="p-3.5 rounded-xl bg-[var(--bg-elevated)]/65 border border-[var(--border-subtle)] space-y-1.5">
              <div className="text-[11.5px] text-[var(--text-muted)]">隐私摘要</div>
              <div className="break-all leading-relaxed">{selectedAudit.privacy_summary || '—'}</div>
            </div>
            {(selectedAudit.args_preview || selectedAudit.response_preview) && (
              <>
                <PayloadPreviewBlock title="入参预览" content={selectedAudit.args_preview} maxHeight="max-h-40" />
                <PayloadPreviewBlock title="返回结果预览" content={selectedAudit.response_preview} maxHeight="max-h-60" />
              </>
            )}
          </div>
        )}
      </SlideDrawer>

      <CenterModal
        open={drawerOpen}
        title="签发 Scoped Token"
        size="md"
        onClose={() => setDrawerOpen(false)}
        footer={
          <div className="flex justify-end gap-3">
            <button onClick={() => setDrawerOpen(false)} className="px-4 py-2 rounded-xl text-[14px] text-[var(--text-muted)] cursor-pointer">取消</button>
            <PrimaryButton onClick={issueToken}>签发</PrimaryButton>
          </div>
        }
      >
        <div className="space-y-4">
          <div>
            <label className="block text-[13px] text-[var(--text-sub)] mb-1.5">Token 名称</label>
            <input value={name} onChange={(e) => setName(e.target.value)} className="field-input font-mono-num" />
          </div>
          <div className="space-y-2 text-[13.5px]">
            <div className="flex items-center justify-between p-3 rounded-xl border border-[var(--border-subtle)]"><span>代码历史与风险雷达</span><AetherSwitch checked={scopes.repo_read} onChange={(v) => setScopes({ ...scopes, repo_read: v })} /></div>
            <div className="flex items-center justify-between p-3 rounded-xl border border-[var(--border-subtle)]"><span>数据库只读查询 / 多租户 Schema / ES & Solr</span><AetherSwitch checked={scopes.db_aliases.length > 0} onChange={(v) => setScopes({ ...scopes, db_aliases: v ? ['*'] : [] })} /></div>
            <div className="flex items-center justify-between p-3 rounded-xl border border-[var(--border-subtle)]"><span>Redis 安全 SCAN</span><AetherSwitch checked={scopes.redis_aliases.length > 0} onChange={(v) => setScopes({ ...scopes, redis_aliases: v ? ['*'] : [] })} /></div>
            <div className="flex items-center justify-between p-3 rounded-xl border border-[var(--border-subtle)]"><span>SSH 只读排查 / 监控 / 后台任务</span><AetherSwitch checked={scopes.ssh_aliases.length > 0} onChange={(v) => setScopes({ ...scopes, ssh_aliases: v ? ['*'] : [] })} /></div>
            <div className="flex items-center justify-between p-3 rounded-xl border border-[var(--border-subtle)]"><span>Docker 容器与脱敏日志</span><AetherSwitch checked={scopes.docker_read} onChange={(v) => setScopes({ ...scopes, docker_read: v })} /></div>
            <div className="flex items-center justify-between p-3 rounded-xl border border-[var(--border-subtle)]"><span>.env 键名 Schema</span><AetherSwitch checked={scopes.env_schema} onChange={(v) => setScopes({ ...scopes, env_schema: v })} /></div>
          </div>
        </div>
      </CenterModal>

      {/* Add Custom Local Agent Client Centered Modal */}
      <CenterModal
        open={customModalOpen}
        title="添加自定义客户端"
        size="md"
        onClose={() => setCustomModalOpen(false)}
        footer={
          <div className="flex justify-end gap-2.5">
            <SecondaryButton onClick={() => setCustomModalOpen(false)}>取消</SecondaryButton>
            <PrimaryButton
              onClick={async () => {
                if (!customForm.name.trim() || !customForm.config_path.trim()) {
                  toast('请填写客户端名称与配置文件路径', 'err');
                  return;
                }
                try {
                  await api.upsertCustomAgent(customForm);
                  toast(`已添加客户端：${customForm.name}`);
                  setCustomModalOpen(false);
                  setCustomForm({
                    name: '',
                    format: 'json',
                    config_path: '',
                    root_key: 'mcpServers',
                    url_field: 'url',
                    type_value: 'http',
                    skill_path: '',
                    enabled_flag: false,
                  });
                  await load();
                } catch (e: any) {
                  toast(e.message, 'err');
                }
              }}
            >
              保存
            </PrimaryButton>
          </div>
        }
      >
        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-[13.5px] font-medium text-[var(--text-sub)] mb-1.5">客户端名称</label>
              <input
                value={customForm.name}
                onChange={(e) => setCustomForm({ ...customForm, name: e.target.value })}
                className="field-input"
              />
            </div>
            <div>
              <label className="block text-[13.5px] font-medium text-[var(--text-sub)] mb-1.5">配置格式</label>
              <AetherSelect
                value={customForm.format}
                onChange={(v) => setCustomForm({ ...customForm, format: v as 'json' | 'toml' })}
                options={[
                  { value: 'json', label: 'JSON' },
                  { value: 'toml', label: 'TOML' },
                ]}
              />
            </div>
          </div>

          <div>
            <label className="block text-[13.5px] font-medium text-[var(--text-sub)] mb-1.5">配置文件路径</label>
            <input
              value={customForm.config_path}
              onChange={(e) => setCustomForm({ ...customForm, config_path: e.target.value })}
              placeholder="~/.my-agent/mcp.json"
              className="field-input font-code"
            />
          </div>

          {customForm.format === 'json' && (
            <div className="grid grid-cols-3 gap-2.5">
              <div>
                <label className="block text-[13px] font-medium text-[var(--text-sub)] mb-1.5">根节点键名</label>
                <input
                  value={customForm.root_key}
                  onChange={(e) => setCustomForm({ ...customForm, root_key: e.target.value })}
                  placeholder="mcpServers"
                  className="field-input font-code text-[14px]"
                />
              </div>
              <div>
                <label className="block text-[13px] font-medium text-[var(--text-sub)] mb-1.5">URL 字段</label>
                <AetherSelect
                  value={customForm.url_field}
                  onChange={(v) => setCustomForm({ ...customForm, url_field: v })}
                  options={[
                    { value: 'url', label: 'url' },
                    { value: 'serverUrl', label: 'serverUrl' },
                    { value: 'httpUrl', label: 'httpUrl' },
                  ]}
                />
              </div>
              <div>
                <label className="block text-[13px] font-medium text-[var(--text-sub)] mb-1.5">type 值</label>
                <input
                  value={customForm.type_value}
                  onChange={(e) => setCustomForm({ ...customForm, type_value: e.target.value })}
                  className="field-input font-code text-[14px]"
                />
              </div>
            </div>
          )}

          <div>
            <label className="block text-[13.5px] font-medium text-[var(--text-sub)] mb-1.5">SKILL.md 路径</label>
            <input
              value={customForm.skill_path}
              onChange={(e) => setCustomForm({ ...customForm, skill_path: e.target.value })}
              placeholder="~/.agent/skills/devgent-box/SKILL.md"
              className="field-input font-code text-[14px]"
            />
          </div>

          {customForm.format === 'json' && (
            <div className="flex items-center justify-between px-3.5 py-2.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40">
              <div className="text-[14px] font-medium">附加 enabled: true</div>
              <AetherSwitch checked={customForm.enabled_flag} onChange={(v) => setCustomForm({ ...customForm, enabled_flag: v })} />
            </div>
          )}
        </div>
      </CenterModal>

      {/* Local Client Asset Inventory Modal (MCP Servers & Skills + One-Click Gateway Adoption) */}
      <CenterModal
        open={invOpen}
        title={invData ? `客户端资产总控台 · ${invData.client_name}` : '客户端资产总控台'}
        subtitle={invData?.config_path}
        size="xl"
        onClose={() => setInvOpen(false)}
        footer={
          <div className="flex items-center justify-between gap-3">
            {lastAdopted && onNavigate ? (
              <button
                type="button"
                onClick={() => {
                  setInvOpen(false);
                  onNavigate('extensions:mcps');
                }}
                className="text-[12.5px] text-[var(--accent-primary)] hover:underline flex items-center gap-1 cursor-pointer"
              >
                <span>查看已收纳的「{lastAdopted}」</span>
                <ArrowUpRight className="w-3.5 h-3.5" />
              </button>
            ) : (
              <span />
            )}
            <SecondaryButton onClick={() => setInvOpen(false)}>关闭</SecondaryButton>
          </div>
        }
      >
        {invLoading || !invData ? (
          <div className="py-12 text-center text-[13px] text-[var(--text-muted)]">正在扫描客户端本地配置...</div>
        ) : (
          <div className="space-y-4">
            <div className="flex items-center justify-between gap-3 flex-wrap">
              <SegmentedTabs
                value={invTab}
                onChange={setInvTab}
                items={[
                  { id: 'mcps', label: `MCP 服务器 (${invData.mcp_servers.length})` },
                  { id: 'skills', label: `已装 Skills (${invData.skills.length})` },
                ]}
              />
              {invData.format !== 'json' && invTab === 'mcps' && (
                <span className="text-[12px] text-amber-400">当前仅支持 JSON 格式客户端的 MCP 细粒度开关与收纳</span>
              )}
            </div>

            {invTab === 'mcps' ? (
              invData.mcp_servers.length === 0 ? (
                <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">
                  该客户端配置文件中暂无已登记的 MCP 服务器
                </div>
              ) : (
                <div className="space-y-2.5">
                  {invData.mcp_servers.map((srv) => {
                    const targetPreview =
                      srv.transport === 'http'
                        ? srv.url
                        : [srv.command, ...(srv.args ?? [])].filter(Boolean).join(' ');
                    return (
                      <div
                        key={srv.name}
                        className={`p-3.5 rounded-xl border flex flex-wrap items-center justify-between gap-3 transition ${
                          srv.disabled
                            ? 'border-[var(--border-subtle)] bg-[var(--bg-elevated)]/25 opacity-65'
                            : 'border-[var(--border-subtle)] bg-[var(--bg-elevated)]/45'
                        }`}
                      >
                        <div className="min-w-0 flex-1 space-y-1">
                          <div className="flex items-center gap-2 flex-wrap">
                            <span className="font-code text-[13.5px] font-semibold text-[var(--text-main)]">
                              {srv.name}
                            </span>
                            <span className="text-[10.5px] font-mono-num uppercase px-1.5 py-0.5 rounded bg-[var(--pill-bg)] text-[var(--text-sub)]">
                              {srv.transport}
                            </span>
                            {srv.is_devgent && (
                              <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-500 font-medium">
                                本网关
                              </span>
                            )}
                            {srv.already_in_gateway && !srv.is_devgent && (
                              <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-sky-500/15 text-sky-400 font-medium">
                                已收纳进网关
                              </span>
                            )}
                            {srv.disabled && (
                              <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-rose-500/12 text-rose-400">
                                已停用
                              </span>
                            )}
                          </div>
                          <div className="font-code text-[11.5px] text-[var(--text-muted)] truncate" title={targetPreview}>
                            {targetPreview || '—'}
                          </div>
                          {((srv.env_keys?.length ?? 0) > 0 || (srv.header_keys?.length ?? 0) > 0) && (
                            <div className="text-[11.5px] font-code text-[var(--text-muted)]">
                              凭据键: {[...(srv.env_keys ?? []), ...(srv.header_keys ?? [])].join(', ')}
                            </div>
                          )}
                        </div>

                        <div className="flex items-center gap-3 shrink-0">
                          {!srv.is_devgent && !srv.already_in_gateway && (
                            <button
                              type="button"
                              disabled={adoptingName === srv.name}
                              onClick={async () => {
                                setAdoptingName(srv.name);
                                try {
                                  await api.adoptClientMCP(invData.client_id, srv.name, true, 'direct');
                                  setLastAdopted(srv.name);
                                  toast(`已将「${srv.name}」收纳进网关并停用客户端直连`, 'ok');
                                  const refreshed = await api.inspectClientInventory(invData.client_id);
                                  setInvData(refreshed);
                                } catch (e: any) {
                                  toast(e?.message || '收纳失败', 'err');
                                } finally {
                                  setAdoptingName('');
                                }
                              }}
                              className="btn-press px-2.5 py-1.5 rounded-lg border border-sky-500/35 bg-sky-500/10 text-[var(--accent-cyan)] hover:bg-sky-500/18 text-[12px] font-medium flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
                              title="加密迁移到 Devgent Box 上游池并停用客户端直连配置"
                            >
                              <ArrowRightLeft className="w-3.5 h-3.5" />
                              {adoptingName === srv.name ? '收纳中...' : '一键收纳进网关'}
                            </button>
                          )}
                          <div className="flex items-center gap-1.5">
                            <span className="text-[11.5px] text-[var(--text-muted)]">{srv.disabled ? '停用' : '启用'}</span>
                            <AetherSwitch
                              checked={!srv.disabled}
                              onChange={async (enabled) => {
                                try {
                                  await api.toggleClientMCP(invData.client_id, srv.name, enabled);
                                  const refreshed = await api.inspectClientInventory(invData.client_id);
                                  setInvData(refreshed);
                                  toast(`${srv.name} 已${enabled ? '启用' : '停用'}`, 'ok');
                                } catch (e: any) {
                                  toast(e?.message || '切换失败', 'err');
                                }
                              }}
                            />
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )
            ) : invData.skills.length === 0 ? (
              <div className="py-10 text-center text-[13px] text-[var(--text-muted)]">
                未在 {invData.skill_dir || 'Skills 目录'} 中发现已安装的 Skill
              </div>
            ) : (
              <div className="space-y-2">
                {invData.skills.map((sk) => (
                  <div
                    key={sk.path}
                    className="p-3.5 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-elevated)]/40 space-y-1"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2 min-w-0">
                        <span className="font-code text-[13px] font-semibold text-[var(--text-main)] truncate">
                          {sk.name}
                        </span>
                        {sk.is_devgent && (
                          <span className="text-[11.5px] px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-500 font-medium shrink-0">
                            Devgent 动态 Skill
                          </span>
                        )}
                      </div>
                      <span className="font-code text-[11px] text-[var(--text-muted)] truncate max-w-[300px]" title={sk.path}>
                        {sk.path}
                      </span>
                    </div>
                    {sk.description && (
                      <div className="text-[12px] text-[var(--text-sub)] leading-relaxed">{sk.description}</div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </CenterModal>
    </div>
  );
}
