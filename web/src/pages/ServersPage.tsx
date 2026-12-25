import { useLayoutEffect, useEffect, useMemo, useRef, useState } from 'react';
import { motion } from 'motion/react';
import {
  Activity,
  ArrowUp,
  BookOpen,
  Box,
  ChevronDown,
  ChevronRight,
  Clock,
  Copy,
  Cpu,
  Download,
  ExternalLink,
  FileText,
  Folder,
  FolderOpen,
  HardDrive,
  Maximize2,
  Minimize2,
  Network,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Server,
  Terminal,
  Terminal as TerminalIcon,
  X,
} from 'lucide-react';
import {
  api,
  type DockerContainer,
  type EphemeralStatus,
  type HostMetricPoint,
  type ImportedSSHHost,
  type RemoteFileEntry,
  type SSHHost,
} from '../lib/api';
import { readStorage, readStorageString, writeStorage, writeStorageString } from '../lib/persist';
import {
  AetherSelect,
  AetherSwitch,
  CenterModal,
  ChoicePills,
  CollapsibleSection,
  ConfirmAction,
  EASE_OUT_EXPO,
  FormField,
  FormSection,
  GlassCard,
  NumericInput,
  PrimaryButton,
  RingGauge,
  SegmentedTabs,
  SparkAreaChart,
  useToast,
} from '../components/Primitives';
import { WebTerminal, type WebTerminalStatus } from '../components/WebTerminal';
import { FolderPickerModal } from '../components/FolderPickerModal';
import { RecordDetailModal } from '../components/RecordDetailModal';
import { RemoteDirPicker } from '../components/ResourcePickers';
import type { AssetSwitcherItem, AssetSwitcherTag } from '../components/AssetSwitcherBar';
import { ContextPickerPill, TopbarButton, TopbarSlot, UnderlineTabs } from '../components/WorkbenchChrome';
import { useI18n } from '../lib/i18n';
import { AnimatedNumber, SlidingPill, SpotlightSurface } from '../components/MotionCraft';

const EMPTY_SSH_FORM = {
  id: '',
  alias: '',
  host: '',
  port: 22,
  username: 'root',
  auth_type: 'key' as 'key' | 'password' | 'agent',
  secret: '',
  passphrase: '',
  key_path: '~/.ssh/id_ed25519',
  jump_host_id: '',
  proxy_url: '',
  web_url: '',
  fingerprint: '',
  read_only: true,
  allowed_roots: '/var/log, /srv',
  note: '',
};

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

interface ServerViewCache {
  metrics: { current: HostMetricPoint; history: HostMetricPoint[] } | null;
  metricsAt: number;
  containers: DockerContainer[];
  containersAt: number;
  logContainer: string;
  dockerLog: string;
  sftpPath: string;
  sftpEntries: RemoteFileEntry[];
  sftpAt: number;
  config?: string;
  filePreview: { path: string; content: string; truncated?: boolean } | null;
}

const STORAGE_SSH_ACTIVE = 'dgb:ssh:activeId';
const STORAGE_SSH_PINNED = 'dgb:ssh:pinnedIds';
const serverViewCache = new Map<string, ServerViewCache>();
let lastActiveServerId = readStorageString(STORAGE_SSH_ACTIVE, '');
const SERVER_METRICS_STALE_MS = 12_000;
const SERVER_DOCKER_STALE_MS = 20_000;
const SERVER_LIVE_POLL_MS = 10_000;

function getOrCreateServerCache(hostId: string, defaultRoot: string): ServerViewCache {
  let c = serverViewCache.get(hostId);
  if (!c) {
    c = {
      metrics: null,
      metricsAt: 0,
      containers: [],
      containersAt: 0,
      logContainer: '',
      dockerLog: '',
      sftpPath: defaultRoot || '/',
      sftpEntries: [],
      sftpAt: 0,
      filePreview: null,
    };
    serverViewCache.set(hostId, c);
  }
  return c;
}

interface TermSession {
  id: string;
  hostId: string;
  alias: string;
  subtitle: string;
  seq: number;
  status: WebTerminalStatus;
}

export function ServersPage({
  workspaceId,
  isActive = true,
  onActiveTerminalsChange,
}: {
  workspaceId: string;
  isActive?: boolean;
  onActiveTerminalsChange?: (count: number) => void;
}) {
  const { tx } = useI18n();
  const toast = useToast();
  const [hosts, setHosts] = useState<SSHHost[]>([]);
  const [activeId, setActiveId] = useState(lastActiveServerId);
  const [tab, setTab] = useState<'monitor' | 'docker' | 'pty' | 'sftp' | 'memo'>('monitor');
  const [termSessions, setTermSessions] = useState<TermSession[]>([]);
  const [activeTermId, setActiveTermId] = useState('');
  const [newTermMenuOpen, setNewTermMenuOpen] = useState(false);
  const newTermMenuRef = useRef<HTMLDivElement>(null);
  const [keyPickerOpen, setKeyPickerOpen] = useState(false);
  const [pinnedServerIds, setPinnedServerIds] = useState<string[]>(() => readStorage<string[]>(STORAGE_SSH_PINNED, []));

  const togglePinServer = (id: string) => {
    setPinnedServerIds((prev) => {
      const next = prev.includes(id) ? prev.filter((x) => x !== id) : [id, ...prev];
      writeStorage(STORAGE_SSH_PINNED, next);
      return next;
    });
  };
  const requests = useRef(new Map<string, symbol>());
  const beginRequest = (kind: string) => {
    const id = Symbol();
    requests.current.set(kind, id);
    return () => requests.current.get(kind) === id;
  };
  const [updated, setUpdated] = useState(0);
  const activeIdRef = useRef(activeId);
  const probingRef = useRef(false);

  // Detailed Probe state
  const [metrics, setMetrics] = useState<{ current: HostMetricPoint; history: HostMetricPoint[] } | null>(null);
  const [probing, setProbing] = useState(false);
  const [probeDetailTab, setProbeDetailTab] = useState<'procs' | 'disks' | 'ports'>('procs');
  const [procSort, setProcSort] = useState<'cpu' | 'mem'>('cpu');
  const [detailModal, setDetailModal] = useState<{
    title: string;
    subtitle?: string;
    records: Record<string, any>[];
    index: number;
  } | null>(null);
  const [errMsg, setErrMsg] = useState('');

  // Docker state
  const [containers, setContainers] = useState<DockerContainer[]>([]);
  const [logContainer, setLogContainer] = useState('');
  const [dockerLog, setDockerLog] = useState('');
  const [dockerFilter, setDockerFilter] = useState('');
  const [dockerTail, setDockerTail] = useState('150');

  // SFTP dual-pane state
  const [sftpPath, setSftpPath] = useState('/');
  const [sftpEntries, setSftpEntries] = useState<RemoteFileEntry[]>([]);
  const [sftpFilter, setSftpFilter] = useState('');
  const [sftpFullscreen, setSftpFullscreen] = useState(false);
  const [filePreview, setFilePreview] = useState<{ path: string; content: string; truncated?: boolean } | null>(null);

  const [noteDraft, setNoteDraft] = useState('');
  const [rootsDraft, setRootsDraft] = useState('');

  // Ephemeral bastion token
  const [ephStatus, setEphStatus] = useState<EphemeralStatus>({ active: false, remaining_sec: 0 });
  const [ephOpen, setEphOpen] = useState(false);
  const [ephSecret, setEphSecret] = useState('');
  const [ephTTL, setEphTTL] = useState('240');

  // Create / Edit Drawer
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [importedList, setImportedList] = useState<ImportedSSHHost[]>([]);
  const [form, setForm] = useState({ ...EMPTY_SSH_FORM });
  const [testMsg, setTestMsg] = useState('');

  const active = hosts.find((h) => h.id === activeId) ?? hosts[0];
  activeIdRef.current = active?.id ?? '';

  const switcherItems = useMemo<AssetSwitcherItem[]>(
    () =>
      hosts.map((h) => {
        const selected = active?.id === h.id;
        const tags: AssetSwitcherTag[] = [];
        if (h.read_only === false) tags.push({ label: '可写', tone: 'amber' });
        if (h.jump_host_id) tags.push({ label: '跳板', tone: 'indigo' });
        if (h.proxy_url) tags.push({ label: '代理', tone: 'amber' });
        return {
          id: h.id,
          label: h.alias,
          subtitle: `${h.username}@${h.host}${h.port && h.port !== 22 ? `:${h.port}` : ''}`,
          dotClass: selected ? 'bg-emerald-400' : 'bg-zinc-400/70',
          activeClass: 'border-emerald-500/45 bg-emerald-500/10',
          tags,
          note: h.note,
        };
      }),
    [hosts, active?.id]
  );

  const reload = async () => {
    const list = await api.listServers(workspaceId);
    setHosts(list);
    if (list.length > 0 && !list.some((x) => x.id === activeIdRef.current)) {
      const nextId = list.some((x) => x.id === lastActiveServerId) ? lastActiveServerId : list[0].id;
      setActiveId(nextId);
      lastActiveServerId = nextId;
    }
  };

  useEffect(() => {
    reload();
  }, [workspaceId]);

  // Refresh server list quietly whenever returning to Servers tab (e.g. after QuickSSHModal created a jump host elsewhere)
  const prevActiveRef = useRef(isActive);
  useEffect(() => {
    if (isActive && !prevActiveRef.current) {
      reload();
    }
    prevActiveRef.current = isActive;
  }, [isActive]);

  // Report live terminal count to parent sidebar badge
  useEffect(() => {
    const liveCount = termSessions.filter((s) => s.status !== 'closed').length;
    onActiveTerminalsChange?.(liveCount);
  }, [termSessions, onActiveTerminalsChange]);

  // Close "+ 连接其他主机" menu on outside click
  useEffect(() => {
    if (!newTermMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (newTermMenuRef.current && !newTermMenuRef.current.contains(e.target as Node)) {
        setNewTermMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', onDown);
    return () => document.removeEventListener('mousedown', onDown);
  }, [newTermMenuOpen]);

  const openTerminalForHost = (host: SSHHost, forceNew = false) => {
    if (!forceNew) {
      const existing = termSessions.find((s) => s.hostId === host.id);
      if (existing) {
        setActiveTermId(existing.id);
        return;
      }
    }
    const existingNums = termSessions.filter((s) => s.hostId === host.id).map((s) => s.seq);
    const nextSeq = existingNums.length === 0 ? 1 : Math.max(...existingNums) + 1;
    const id = `term_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`;
    const session: TermSession = {
      id,
      hostId: host.id,
      alias: host.alias,
      subtitle: `${host.username}@${host.host}:${host.port}`,
      seq: nextSeq,
      status: 'connecting',
    };
    setTermSessions((prev) => [...prev, session]);
    setActiveTermId(id);
  };

  const closeTerminalSession = (id: string) => {
    const idx = termSessions.findIndex((s) => s.id === id);
    if (idx < 0) return;
    const next = termSessions.filter((s) => s.id !== id);
    setTermSessions(next);
    if (activeTermId === id) {
      const fallback = next[Math.min(idx, next.length - 1)];
      setActiveTermId(fallback?.id ?? '');
      if (fallback && fallback.hostId !== activeIdRef.current) {
        setActiveId(fallback.hostId);
      }
    }
  };

  const updateTermStatus = (id: string, status: WebTerminalStatus) => {
    setTermSessions((prev) => prev.map((s) => (s.id === id && s.status !== status ? { ...s, status } : s)));
  };

  // Auto-open or switch terminal tab when user enters Terminal view or switches server while in Terminal view
  useEffect(() => {
    if (tab !== 'pty' || !active) return;
    const current = termSessions.find((s) => s.id === activeTermId);
    if (current && current.hostId === active.id) return;
    openTerminalForHost(active, false);
  }, [tab, active?.id]);

  useLayoutEffect(() => {
    if (!active) return;
    probingRef.current = false;
    setProbing(false);
    lastActiveServerId = active.id;
    writeStorageString(STORAGE_SSH_ACTIVE, active.id);
    const defaultRoot = active.allowed_roots?.[0] || '/';
    const config = JSON.stringify([active.host, active.port, active.username, active.auth_type, active.jump_host_id, active.allowed_roots, active.fingerprint, active.proxy_url, active.key_path]);
    if (serverViewCache.get(active.id)?.config !== config) serverViewCache.delete(active.id);
    const cached = getOrCreateServerCache(active.id, defaultRoot);
    cached.config = config;
    setNoteDraft(active.note || '');
    setRootsDraft((active.allowed_roots || []).join(', '));
    setMetrics(cached.metrics);
    setContainers(cached.containers);
    setLogContainer(cached.logContainer);
    setDockerLog(cached.dockerLog);
    setSftpPath(cached.sftpPath || defaultRoot);
    setSftpEntries(cached.sftpEntries);
    setFilePreview(cached.filePreview);
    setErrMsg('');
    const targetId = active.id;
    const current = beginRequest('credentials');
    api
      .getEphemeral(targetId)
      .then((st) => {
        if (current()) setEphStatus(st);
      })
      .catch(() => {});
    return () => requests.current.clear();
  }, [active]);

  useLayoutEffect(() => {
    if (!active) return;
    setErrMsg('');
    const cached = getOrCreateServerCache(active.id, active.allowed_roots?.[0] || '/');
    const now = Date.now();
    setUpdated(tab === 'monitor' ? cached.metricsAt : tab === 'docker' ? cached.containersAt : tab === 'sftp' ? cached.sftpAt : 0);
    if (tab === 'monitor' && (!cached.metrics || now - cached.metricsAt > SERVER_METRICS_STALE_MS)) {
      fetchMetrics(active, false, Boolean(cached.metrics));
    }
    if (tab === 'docker' && (cached.containersAt === 0 || now - cached.containersAt > SERVER_DOCKER_STALE_MS)) {
      fetchDocker(active);
    }
    if (tab === 'sftp' && now - cached.sftpAt > SERVER_DOCKER_STALE_MS) {
      fetchSFTP(active, cached.sftpPath || active.allowed_roots?.[0] || '/');
    }
    return () => {
      requests.current.clear();
      probingRef.current = false;
      setProbing(false);
    };
  }, [active, tab]);

  // Gentle live trend sampling for the active host while Monitor tab is visible
  useEffect(() => {
    if (!isActive || !active || tab !== 'monitor') return;
    const timer = window.setInterval(() => {
      if (document.hidden || probingRef.current) return;
      fetchMetrics(active, true, true);
    }, SERVER_LIVE_POLL_MS);
    return () => window.clearInterval(timer);
  }, [isActive, active, tab]);

  const fetchMetrics = async (h: SSHHost, refresh = false, silent = false) => {
    const targetId = h.id;
    const current = beginRequest('metrics');
    if (!silent) setErrMsg('');
    probingRef.current = true;
    setProbing(true);
    try {
      const data = await api.serverMetrics(targetId, refresh);
      if (!current()) return;
      const c = getOrCreateServerCache(targetId, h.allowed_roots?.[0] || '/');
      c.metrics = data;
      c.metricsAt = Date.now();
      setUpdated(c.metricsAt);
      if (current()) {
        setMetrics(data);
        setErrMsg('');
      }
    } catch (e: any) {
      if (current()) {
        setErrMsg(e.message);
      }
    } finally {
      if (current()) {
        probingRef.current = false;
        setProbing(false);
      }
    }
  };

  const fetchDocker = async (h: SSHHost) => {
    const targetId = h.id;
    const current = beginRequest('docker');
    setErrMsg('');
    try {
      const list = await api.serverDocker(targetId);
      if (!current()) return;
      const c = getOrCreateServerCache(targetId, h.allowed_roots?.[0] || '/');
      c.containers = list;
      c.containersAt = Date.now();
      setUpdated(c.containersAt);
      if (current()) {
        setContainers(list);
        const selected = list.find((item) => item.names === c.logContainer) ?? list[0];
        if (selected) {
          loadDockerLog(selected.names, Number(dockerTail), h);
        } else {
          requests.current.delete('log');
          setLogContainer(c.logContainer = '');
          setDockerLog(c.dockerLog = '');
        }
      }
    } catch (e: any) {
      if (current()) setErrMsg(e.message);
    }
  };

  const loadDockerLog = async (name: string, tailNum = Number(dockerTail), hostOverride?: SSHHost) => {
    const target = hostOverride ?? active;
    if (!target) return;
    const targetId = target.id;
    const current = beginRequest('log');
    const c = getOrCreateServerCache(targetId, target.allowed_roots?.[0] || '/');
    c.logContainer = name;
    c.dockerLog = '';
    if (current()) {
      setLogContainer(name);
      setDockerLog('加载日志中...');
    }
    try {
      const res = await api.serverDockerLogs(targetId, name, tailNum);
      if (!current()) return;
      c.dockerLog = res.logs || '(empty)';
      if (current()) setDockerLog(c.dockerLog);
    } catch (e: any) {
      if (current()) {
        setDockerLog('');
        setErrMsg(e.message);
      }
    }
  };

  const fetchSFTP = async (h: SSHHost, dir: string) => {
    const targetId = h.id;
    const current = beginRequest('sftp');
    requests.current.delete('file');
    const cached = getOrCreateServerCache(targetId, h.allowed_roots?.[0] || '/');
    cached.filePreview = null;
    setFilePreview(null);
    if (dir !== cached.sftpPath) setSftpEntries([]);
    setErrMsg('');
    try {
      const res = await api.serverSFTP(targetId, dir);
      if (!current()) return;
      const c = getOrCreateServerCache(targetId, h.allowed_roots?.[0] || '/');
      c.sftpPath = res.path;
      c.sftpEntries = res.entries;
      c.sftpAt = Date.now();
      setUpdated(c.sftpAt);
      if (current()) {
        setSftpPath(res.path);
        setSftpEntries(res.entries);
      }
    } catch (e: any) {
      if (current()) setErrMsg(e.message);
    }
  };

  const jumpToSFTPPath = (dir: string) => {
    if (!active) return;
    setTab('sftp');
    setSftpPath(dir);
    fetchSFTP(active, dir);
  };

  const previewRemoteFile = async (p: string) => {
    if (!active) return;
    const targetId = active.id;
    const current = beginRequest('file');
    setErrMsg('');
    setFilePreview(null);
    getOrCreateServerCache(targetId, active.allowed_roots?.[0] || '/').filePreview = null;
    try {
      const res = await api.serverSFTPRead(targetId, p);
      if (!current()) return;
      const fp = { path: res.path, content: res.content, truncated: res.truncated };
      getOrCreateServerCache(targetId, active.allowed_roots?.[0] || '/').filePreview = fp;
      if (current()) setFilePreview(fp);
    } catch (e: any) {
      if (current()) setErrMsg(e.message);
    }
  };

  const openCreate = () => {
    setForm({ ...EMPTY_SSH_FORM });
    setImportedList([]);
    setTestMsg('');
    setDrawerOpen(true);
  };

  const openEdit = (h: SSHHost) => {
    setForm({
      id: h.id,
      alias: h.alias,
      host: h.host,
      port: h.port,
      username: h.username,
      auth_type: h.auth_type,
      secret: '',
      passphrase: '',
      key_path: h.key_path || '',
      jump_host_id: h.jump_host_id || '',
      proxy_url: h.proxy_url || '',
      web_url: h.web_url || '',
      fingerprint: h.fingerprint || '',
      read_only: h.read_only ?? true,
      allowed_roots: (h.allowed_roots || []).join(', '),
      note: h.note || '',
    });
    setImportedList([]);
    setTestMsg('');
    setDrawerOpen(true);
  };

  const handleImportConfig = async () => {
    try {
      const items = await api.importSSHConfig();
      setImportedList(items);
      if (items.length === 0) toast('~/.ssh/config 未发现可导入主机', 'info');
    } catch (e: any) {
      toast(e.message, 'err');
    }
  };

  const handleTestUnsaved = async () => {
    setTestMsg('测试中...');
    try {
      const res = await api.testUnsavedServer({
        ...form,
        allowed_roots: form.allowed_roots.split(',').map((s) => s.trim()).filter(Boolean),
      });
      if (res.ok) {
        if (res.fingerprint) setForm((f) => ({ ...f, fingerprint: res.fingerprint! }));
        setTestMsg(`✓ ${res.latency_ms}ms${res.has_docker ? ' · Docker' : ''}`);
      } else {
        setTestMsg(`✗ ${res.error}`);
      }
    } catch (e: any) {
      setTestMsg(`✗ ${e.message}`);
    }
  };

  const handleSave = async () => {
    if (!form.alias.trim() || !form.host.trim() || !form.username.trim()) {
      toast('请填写别名、主机和用户名', 'err');
      return;
    }
    const payload = {
      ...form,
      allowed_roots: form.allowed_roots.split(',').map((s) => s.trim()).filter(Boolean),
    };
    try {
      if (form.id) {
        await api.updateServer(form.id, payload);
        serverViewCache.delete(form.id);
        toast('主机配置已更新');
      } else {
        const created = await api.createServer(workspaceId, payload);
        setActiveId(created.id);
        toast('主机已加密保存');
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
    toast('堡垒机临时令牌已生效（仅存内存）');
  };

  const cur = metrics?.current;

  const sortedProcs = useMemo(() => {
    const list = [...(cur?.top_procs ?? [])];
    list.sort((a, b) => (procSort === 'cpu' ? b.cpu - a.cpu : b.mem - a.mem));
    return list;
  }, [cur?.top_procs, procSort]);

  const filteredSftpEntries = useMemo(() => {
    const q = sftpFilter.trim().toLowerCase();
    const list = q ? sftpEntries.filter((e) => e.name.toLowerCase().includes(q)) : sftpEntries;
    return [...list].sort((a, b) => Number(b.is_dir) - Number(a.is_dir) || a.name.localeCompare(b.name));
  }, [sftpEntries, sftpFilter]);

  const filteredDockerLogs = useMemo(() => {
    if (!dockerFilter.trim()) return dockerLog;
    const q = dockerFilter.trim().toLowerCase();
    return dockerLog
      .split('\n')
      .filter((ln) => ln.toLowerCase().includes(q))
      .join('\n');
  }, [dockerLog, dockerFilter]);

  const pathBreadcrumbs = useMemo(() => {
    const clean = sftpPath.replace(/\/+/g, '/').replace(/\/$/, '') || '/';
    if (clean === '/') return [{ label: '/', full: '/' }];
    const parts = clean.split('/').filter(Boolean);
    return [
      { label: '/', full: '/' },
      ...parts.map((seg, i) => ({
        label: seg,
        full: '/' + parts.slice(0, i + 1).join('/'),
      })),
    ];
  }, [sftpPath]);

  const parentDir = () => {
    const clean = sftpPath.replace(/\/+/g, '/').replace(/\/$/, '');
    const idx = clean.lastIndexOf('/');
    return idx <= 0 ? '/' : clean.slice(0, idx);
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col gap-3.5 overflow-hidden stagger-in">
      {hosts.length === 0 ? (
        <div className="flex-1 min-h-0 overflow-y-auto">
          <div className="max-w-lg mx-auto py-12">
          <GlassCard className="p-10 text-center space-y-5">
            <div className="w-14 h-14 mx-auto rounded-2xl border border-[var(--border-bright)] bg-emerald-500/10 flex items-center justify-center text-emerald-400">
              <Server className="w-7 h-7" />
            </div>
            <div className="text-[17px] font-semibold">暂无服务器</div>
            <PrimaryButton onClick={openCreate} className="px-5 py-2.5">
              <Plus className="w-4 h-4" />
              添加服务器
            </PrimaryButton>
          </GlassCard>
        </div>
        </div>
      ) : (
        <>
          {isActive && (
            <TopbarSlot
              context={
                <>
                  <ContextPickerPill
                    items={switcherItems}
                    activeId={active?.id ?? ''}
                    onSelect={setActiveId}
                    onAdd={openCreate}
                    addLabel={tx('添加服务器', 'Add Server')}
                    searchPlaceholder={tx('搜索主机别名、IP、用户或备注...', 'Filter servers by alias, host, or user...')}
                    pinnedIds={pinnedServerIds}
                    onTogglePin={togglePinServer}
                  />
                  {active && (
                    <UnderlineTabs
                      value={tab}
                      onChange={setTab}
                      items={[
                        { id: 'monitor', label: tx('监控', 'Monitor'), icon: <Activity className="w-3.5 h-3.5" /> },
                        { id: 'docker', label: tx('容器', 'Docker'), icon: <Box className="w-3.5 h-3.5" /> },
                        {
                          id: 'pty',
                          label: tx('终端', 'Terminal'),
                          badge: termSessions.length > 0 ? termSessions.length : undefined,
                          icon: <Terminal className="w-3.5 h-3.5" />,
                        },
                        { id: 'sftp', label: tx('文件', 'Files'), icon: <FolderOpen className="w-3.5 h-3.5" /> },
                        { id: 'memo', label: tx('运维笔记', 'Notes'), icon: <BookOpen className="w-3.5 h-3.5" /> },
                      ]}
                    />
                  )}
                </>
              }
              actions={
                active ? (
                  <>
                    <button
                      type="button"
                      onClick={() => openEdit(active)}
                      title={`${active.username}@${active.host}${active.port && active.port !== 22 ? `:${active.port}` : ''} · ${tx('点击调整读写策略', 'Click to edit read/write policy')}`}
                      className={`h-[30px] w-[68px] justify-center inline-flex items-center rounded-lg border text-[12px] font-medium cursor-pointer transition ${
                        active.read_only === false
                          ? 'border-amber-500/40 bg-amber-500/12 text-amber-400'
                          : 'border-emerald-500/35 bg-emerald-500/10 text-emerald-400'
                      }`}
                    >
                      {active.read_only === false ? tx('可写', 'RW') : tx('只读', 'RO')}
                    </button>
                    {active.web_url && (
                      <a
                        href={active.web_url}
                        target="_blank"
                        rel="noreferrer"
                        title={tx('打开外部 Web 堡垒机', 'Open external bastion')}
                        className="btn-press h-[30px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--accent-cyan)] inline-flex items-center gap-1"
                      >
                        <ExternalLink className="w-3.5 h-3.5" />
                        <span className="hidden 2xl:inline">{tx('堡垒机', 'Bastion')}</span>
                      </a>
                    )}
                    <TopbarButton
                      onClick={() => setEphOpen(true)}
                      className={ephStatus.active ? 'border-amber-500/45 bg-amber-500/12 text-amber-400' : ''}
                      title={tx('临时运维授权令牌', 'Ephemeral ops credentials')}
                    >
                      <Clock className="w-3.5 h-3.5" />
                      <span className="hidden xl:inline">
                        {ephStatus.active ? `${Math.ceil(ephStatus.remaining_sec / 60)}m` : tx('临时令牌', 'Ephemeral')}
                      </span>
                    </TopbarButton>
                    {tab === 'monitor' && (
                      <TopbarButton onClick={() => fetchMetrics(active, true)} disabled={probing} title={tx('立即刷新探针指标', 'Refresh live metrics')}>
                        <RefreshCw className={`w-3.5 h-3.5 text-emerald-400 ${probing ? 'animate-spin' : ''}`} />
                      </TopbarButton>
                    )}
                    <TopbarButton onClick={() => openEdit(active)} title={tx('编辑服务器配置', 'Edit server')}>
                      <Pencil className="w-3.5 h-3.5" />
                    </TopbarButton>
                    <ConfirmAction
                      className="h-[30px] w-[30px] inline-flex items-center justify-center border border-[var(--border-subtle)] hover:border-rose-500/40 bg-[var(--bg-surface-solid)]/85"
                      onConfirm={async () => {
                        await api.deleteServer(active.id);
                        serverViewCache.delete(active.id);
                        setTermSessions((prev) => prev.filter((s) => s.hostId !== active.id));
                        reload();
                        toast(tx(`已删除 ${active.alias}`, `Deleted ${active.alias}`));
                      }}
                    />
                    <TopbarButton primary onClick={openCreate} title={tx('添加服务器', 'Add server')}>
                      <Plus className="w-3.5 h-3.5" />
                      <span>{tx('新增', 'Add')}</span>
                    </TopbarButton>
                  </>
                ) : (
                  <TopbarButton primary onClick={openCreate} title="添加服务器">
                    <Plus className="w-3.5 h-3.5" />
                    <span>添加服务器</span>
                  </TopbarButton>
                )
              }
            />
          )}

          {active && updated > 0 && <div className="text-xs text-[var(--text-sub)]">
            {tab === 'docker' ? '容器列表' : tab === 'sftp' ? '目录' : '监控'}更新于 {new Date(updated).toLocaleString()}
          </div>}
          {errMsg && <div role="alert" className="p-3.5 rounded-xl border border-rose-500/35 bg-rose-500/10 text-[13px] font-mono-num text-rose-400">{errMsg}</div>}

          {active && (
            <>
              {/* TAB 1: DETAILED ZERO-AGENT PROBE */}
              {tab === 'monitor' && (
                <div className="flex-1 min-h-0 overflow-y-auto pr-1 space-y-4">
                  {/* Host Hardware & OS Profile Bar */}
                  <GlassCard className="px-5 py-3.5 flex items-center justify-between flex-wrap gap-3">
                    <div className="flex items-center gap-x-5 gap-y-1.5 flex-wrap text-[12.5px] font-mono-num">
                      <span className="font-semibold text-[var(--text-main)] flex items-center gap-2">
                        <Activity className="w-4 h-4 text-emerald-400" />
                        {cur?.hostname || active.alias}
                      </span>
                      {cur?.os_name && <span className="text-[var(--text-sub)]">{cur.os_name}</span>}
                      {cur?.kernel && <span className="text-[var(--text-muted)]">Kernel {cur.kernel}</span>}
                      {cur?.arch && <span className="px-1.5 py-0.5 rounded bg-[var(--bg-elevated)] text-[var(--text-muted)]">{cur.arch}</span>}
                      {cur?.ip_addrs && <span className="text-sky-400">{cur.ip_addrs}</span>}
                      {cur?.uptime && <span className="text-[var(--text-muted)]">{cur.uptime}</span>}
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        onClick={() => setTab('pty')}
                        className="btn-press px-3 py-1 rounded-lg bg-[var(--bg-elevated)] border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] font-medium text-[var(--text-main)] flex items-center gap-1.5 cursor-pointer"
                      >
                        <TerminalIcon className="w-3.5 h-3.5 text-emerald-400" /> 打开终端
                      </button>
                      <button
                        onClick={() => jumpToSFTPPath('/')}
                        className="btn-press px-3 py-1 rounded-lg bg-[var(--bg-elevated)] border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] font-medium text-[var(--text-main)] flex items-center gap-1.5 cursor-pointer"
                      >
                        <Folder className="w-3.5 h-3.5 text-sky-400" /> 文件浏览
                      </button>
                    </div>
                  </GlassCard>

                  {/* 4 Clickable Drill-Down Telemetry Cards */}
                  <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-4">
                    <div
                      onClick={() => {
                        setProbeDetailTab('procs');
                        setProcSort('cpu');
                      }}
                      className="cursor-pointer group"
                    >
                      <RingGauge
                        label={`CPU · ${cur?.cores ?? '—'}C`}
                        value={cur?.cpu_percent ?? 0}
                        sub={`Load ${cur?.load_avg || '—'} · us ${cur?.cpu_user ?? 0}% sy ${cur?.cpu_sys ?? 0}% io ${cur?.cpu_iowait ?? 0}%`}
                        color="#38bdf8"
                      />
                    </div>

                    <div
                      onClick={() => {
                        setProbeDetailTab('procs');
                        setProcSort('mem');
                      }}
                      className="cursor-pointer group"
                    >
                      <RingGauge
                        label="内存与 Swap"
                        value={cur?.mem_percent ?? 0}
                        sub={
                          cur
                            ? `${cur.mem_used_gb}/${cur.mem_total_gb} GB · Cache ${cur.mem_cached_gb ?? 0}G${
                                (cur.swap_total_gb ?? 0) > 0 ? ` · Swap ${cur.swap_percent ?? 0}%` : ''
                              }`
                            : '—'
                        }
                        color="#6366f1"
                      />
                    </div>

                    <div onClick={() => setProbeDetailTab('disks')} className="cursor-pointer group">
                      <RingGauge
                        label={`磁盘 / · ${(cur?.disks?.length ?? 0) || 1} 分区`}
                        value={cur?.disk_percent ?? 0}
                        sub={cur ? `${cur.disk_used_gb}/${cur.disk_total_gb} GB · 点击查看挂载点` : '—'}
                        color="#22c55e"
                      />
                    </div>

                    <GlassCard
                      spotlight
                      onClick={() => setProbeDetailTab('ports')}
                      className="p-5 flex flex-col justify-between cursor-pointer group hover:border-[var(--border-bright)] transition-colors"
                    >
                      <div className="flex items-center justify-between">
                        <span className="text-[13px] font-medium text-[var(--text-sub)] flex items-center gap-1.5">
                          <Network className="w-4 h-4 text-amber-400" /> 网络与连接
                        </span>
                        <span className="text-[11.5px] font-mono-num text-[var(--text-muted)] group-hover:text-[var(--accent-cyan)] transition">
                          <AnimatedNumber value={cur?.ports?.length ?? 0} /> 监听端口 →
                        </span>
                      </div>
                      <div className="mt-3 grid grid-cols-2 gap-3 font-mono-num">
                        <div>
                          <div className="text-[11.5px] text-[var(--text-muted)]">入站 RX</div>
                          <div className="text-[18px] font-semibold text-emerald-400">
                            <AnimatedNumber value={cur?.net_rx_kbps ?? 0} />{' '}
                            <span className="text-[11px] text-[var(--text-muted)]">KB/s</span>
                          </div>
                        </div>
                        <div>
                          <div className="text-[11.5px] text-[var(--text-muted)]">出站 TX</div>
                          <div className="text-[18px] font-semibold text-sky-400">
                            <AnimatedNumber value={cur?.net_tx_kbps ?? 0} />{' '}
                            <span className="text-[11px] text-[var(--text-muted)]">KB/s</span>
                          </div>
                        </div>
                      </div>
                      <div className="mt-2 pt-2 border-t border-[var(--border-subtle)] flex items-center justify-between text-[12px] font-mono-num text-[var(--text-muted)]">
                        <span>TCP ESTAB <AnimatedNumber value={cur?.tcp_established ?? 0} /></span>
                        <span>TIME_WAIT <AnimatedNumber value={cur?.tcp_time_wait ?? 0} /></span>
                        <span>进程 <AnimatedNumber value={cur?.proc_total ?? 0} /></span>
                      </div>
                    </GlassCard>
                  </div>

                  {/* Full-Width Live Trend + Interactive Probe Details */}
                  <div className="grid grid-cols-1 xl:grid-cols-12 gap-4">
                    <GlassCard className="xl:col-span-5 p-5 space-y-3 flex flex-col justify-between">
                      <div className="space-y-3">
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-[14.5px] font-semibold">CPU & 内存采样趋势</span>
                          <div className="flex items-center gap-3 text-[12px] font-mono-num">
                            <span className="text-sky-400">● CPU</span>
                            <span className="text-indigo-400">● MEM</span>
                          </div>
                        </div>
                        <SparkAreaChart
                          values={(metrics?.history ?? []).map((p) => p.cpu_percent)}
                          secondary={(metrics?.history ?? []).map((p) => p.mem_percent)}
                          color="#38bdf8"
                          secondaryColor="#6366f1"
                          idSuffix="host"
                        />
                      </div>
                      {cur?.cpu_model && (
                        <div className="pt-3 border-t border-[var(--border-subtle)] text-[12px] font-mono-num text-[var(--text-muted)] flex items-center gap-2 truncate">
                          <Cpu className="w-3.5 h-3.5 shrink-0 text-sky-400" />
                          <span className="truncate">{cur.cpu_model}</span>
                        </div>
                      )}
                    </GlassCard>

                    <GlassCard className="xl:col-span-7 p-5 space-y-4">
                      <div className="flex items-center justify-between flex-wrap gap-2">
                        <SegmentedTabs
                          value={probeDetailTab}
                          onChange={setProbeDetailTab}
                          items={[
                            { id: 'procs', label: `Top 进程 (${cur?.top_procs?.length ?? 0})` },
                            { id: 'disks', label: `磁盘分区 (${cur?.disks?.length ?? 0})` },
                            { id: 'ports', label: `监听端口 (${cur?.ports?.length ?? 0})` },
                          ]}
                        />
                        {probeDetailTab === 'procs' && (
                          <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--border-subtle)] text-[12px] font-mono-num">
                            <button
                              type="button"
                              onClick={() => setProcSort('cpu')}
                              className={`relative px-2.5 py-1 rounded-md transition-colors cursor-pointer ${
                                procSort === 'cpu' ? 'text-sky-400 font-medium' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                              }`}
                            >
                              {procSort === 'cpu' && (
                                <SlidingPill layoutId="server-proc-sort-pill" className="bg-sky-500/14 border border-sky-500/30" />
                              )}
                              <span className="relative z-10">按 CPU</span>
                            </button>
                            <button
                              type="button"
                              onClick={() => setProcSort('mem')}
                              className={`relative px-2.5 py-1 rounded-md transition-colors cursor-pointer ${
                                procSort === 'mem' ? 'text-indigo-400 font-medium' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'
                              }`}
                            >
                              {procSort === 'mem' && (
                                <SlidingPill layoutId="server-proc-sort-pill" className="bg-indigo-500/14 border border-indigo-500/30" />
                              )}
                              <span className="relative z-10">按内存</span>
                            </button>
                          </div>
                        )}
                      </div>

                      {probeDetailTab === 'procs' && (
                        <div className="overflow-x-auto max-h-[260px]">
                          <table className="data-grid-lite w-full text-left border-collapse font-mono-num text-[12.5px]">
                            <thead className="text-[var(--text-muted)] border-b border-[var(--border-subtle)]">
                              <tr>
                                <th className="py-2 pr-3">PID</th>
                                <th className="py-2 pr-3">用户</th>
                                <th className="py-2 pr-3">进程</th>
                                <th className="py-2 pr-3 text-right">CPU%</th>
                                <th className="py-2 pr-3 text-right">MEM%</th>
                                <th className="py-2 text-right">RSS</th>
                              </tr>
                            </thead>
                            <tbody className="divide-y divide-[var(--border-subtle)]/60">
                              {sortedProcs.length === 0 ? (
                                <tr>
                                  <td colSpan={6} className="py-6 text-center text-[var(--text-muted)]">
                                    {probing ? '探针采集中...' : '暂无进程数据'}
                                  </td>
                                </tr>
                              ) : (
                                sortedProcs.map((p, idx) => (
                                  <tr
                                    key={p.pid}
                                    onClick={() =>
                                      setDetailModal({
                                        title: `进程详情 · PID ${p.pid}`,
                                        subtitle: active?.alias,
                                        records: sortedProcs,
                                        index: idx,
                                      })
                                    }
                                    title="点击查看完整进程详情"
                                    className="hover:bg-emerald-500/10 cursor-pointer transition-colors"
                                  >
                                    <td className="py-2 pr-3 text-[var(--text-muted)]">{p.pid}</td>
                                    <td className="py-2 pr-3 text-[var(--text-sub)]">{p.user}</td>
                                    <td className="py-2 pr-3 font-medium text-[var(--text-main)]">{p.command}</td>
                                    <td className={`py-2 pr-3 text-right ${p.cpu >= 50 ? 'text-rose-400 font-semibold' : 'text-sky-400'}`}>{p.cpu}%</td>
                                    <td className={`py-2 pr-3 text-right ${p.mem >= 30 ? 'text-amber-400 font-semibold' : 'text-indigo-400'}`}>{p.mem}%</td>
                                    <td className="py-2 text-right text-[var(--text-sub)]">{p.rss_mb} MB</td>
                                  </tr>
                                ))
                              )}
                            </tbody>
                          </table>
                        </div>
                      )}

                      {probeDetailTab === 'disks' && (
                        <div className="space-y-2.5 max-h-[260px] overflow-y-auto">
                          {(cur?.disks ?? []).length === 0 ? (
                            <div className="py-6 text-center text-[13px] text-[var(--text-muted)]">暂无磁盘挂载数据</div>
                          ) : (
                            (cur?.disks ?? []).map((d) => (
                              <div
                                key={d.mount}
                                onClick={() => jumpToSFTPPath(d.mount)}
                                title={`点击直接用 SFTP 打开 ${d.mount}`}
                                className="p-3 rounded-xl border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)]/40 cursor-pointer transition space-y-1.5 group"
                              >
                                <div className="flex items-center justify-between text-[12.5px] font-mono-num">
                                  <span className="flex items-center gap-2 font-semibold text-[var(--text-main)]">
                                    <HardDrive className="w-3.5 h-3.5 text-emerald-400" />
                                    {d.mount}
                                    <span className="text-[11.5px] font-normal text-[var(--text-muted)]">{d.fs}</span>
                                  </span>
                                  <span className="text-[var(--text-sub)] group-hover:text-[var(--accent-cyan)] transition">
                                    {d.used_gb} / {d.total_gb} GB ({d.percent}%) · 打开 SFTP →
                                  </span>
                                </div>
                                <div className="h-1.5 w-full rounded-full bg-[var(--bg-elevated)] overflow-hidden">
                                  <motion.div
                                    initial={{ scaleX: 0 }}
                                    animate={{ scaleX: 1 }}
                                    transition={{ duration: 0.42, ease: EASE_OUT_EXPO }}
                                    className={`h-full rounded-full origin-left ${d.percent >= 85 ? 'bg-rose-500' : d.percent >= 70 ? 'bg-amber-500' : 'bg-emerald-500'}`}
                                    style={{ width: `${Math.min(100, d.percent)}%` }}
                                  />
                                </div>
                              </div>
                            ))
                          )}
                        </div>
                      )}

                      {probeDetailTab === 'ports' && (
                        <div className="overflow-x-auto max-h-[260px]">
                          <table className="w-full text-left border-collapse font-mono-num text-[12.5px]">
                            <thead className="text-[var(--text-muted)] border-b border-[var(--border-subtle)]">
                              <tr>
                                <th className="py-2 pr-3">端口</th>
                                <th className="py-2 pr-3">监听地址</th>
                                <th className="py-2">进程</th>
                              </tr>
                            </thead>
                            <tbody className="divide-y divide-[var(--border-subtle)]/60">
                              {(cur?.ports ?? []).length === 0 ? (
                                <tr>
                                  <td colSpan={3} className="py-6 text-center text-[var(--text-muted)]">
                                    未采集到监听端口（可能需要 `ss` 权限）
                                  </td>
                                </tr>
                              ) : (
                                (cur?.ports ?? []).map((pt, i) => (
                                  <tr
                                    key={`${pt.address}:${pt.port}-${i}`}
                                    onClick={() =>
                                      setDetailModal({
                                        title: `监听端口详情 · :${pt.port}`,
                                        subtitle: active?.alias,
                                        records: cur?.ports ?? [],
                                        index: i,
                                      })
                                    }
                                    title="点击查看完整端口详情"
                                    className="hover:bg-emerald-500/10 cursor-pointer transition-colors"
                                  >
                                    <td className="py-2 pr-3">
                                      <span className="px-2 py-0.5 rounded bg-sky-500/12 text-sky-400 font-semibold">:{pt.port}</span>
                                    </td>
                                    <td className="py-2 pr-3 text-[var(--text-sub)]">{pt.address}</td>
                                    <td className="py-2 text-[var(--text-main)]">{pt.process || '—'}</td>
                                  </tr>
                                ))
                              )}
                            </tbody>
                          </table>
                        </div>
                      )}
                    </GlassCard>
                  </div>
                </div>
              )}

              {/* TAB 2: FULL-WIDTH DOCKER SPLIT WORKBENCH */}
              {tab === 'docker' && (
                <div className="flex-1 min-h-0 grid grid-cols-1 xl:grid-cols-12 gap-4 overflow-hidden">
                  <GlassCard className="xl:col-span-5 h-full min-h-0 p-4 flex flex-col gap-3 overflow-hidden">
                    <div className="flex items-center justify-between">
                      <span className="text-[14.5px] font-semibold">容器 ({containers.length})</span>
                      <button onClick={() => fetchDocker(active)} className="text-[12.5px] text-[var(--accent-cyan)] flex items-center gap-1 cursor-pointer">
                        <RefreshCw className="w-3.5 h-3.5" /> 刷新
                      </button>
                    </div>
                    <div className="flex-1 overflow-y-auto space-y-2 pr-0.5">
                      {containers.length === 0 ? (
                        <div className="py-12 text-center text-[13.5px] text-[var(--text-muted)]">无运行容器</div>
                      ) : (
                        containers.map((c) => {
                          const isSelected = logContainer === c.names;
                          const isRunning = c.state === 'running';
                          return (
                            <SpotlightSurface
                              key={c.id}
                              className={`rounded-xl border transition ${
                                isSelected
                                  ? 'border-emerald-500/45 bg-emerald-500/8'
                                  : 'border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-elevated)]/40'
                              }`}
                            >
                              <div
                                onClick={() => loadDockerLog(c.names)}
                                className="p-3.5 flex items-center justify-between gap-3 cursor-pointer"
                              >
                                <div className="min-w-0">
                                  <div className="font-mono-num text-[13.5px] font-semibold flex items-center gap-2 truncate">
                                    <span className="relative flex h-2 w-2 shrink-0">
                                      {isRunning && isSelected && (
                                        <span className="pulse-ring absolute inline-flex h-full w-full rounded-full bg-emerald-400" />
                                      )}
                                      <span className={`relative inline-flex rounded-full h-2 w-2 ${isRunning ? 'bg-emerald-400' : 'bg-amber-400'}`} />
                                    </span>
                                    <span className="truncate">{c.names}</span>
                                  </div>
                                  <div className="text-[12px] font-mono-num text-[var(--text-muted)] truncate mt-0.5">{c.image}</div>
                                  <div className="text-[12px] font-mono-num text-[var(--text-sub)] mt-0.5 truncate">{c.status}</div>
                                </div>
                                <span className="px-2 py-0.5 rounded-md text-[11.5px] font-mono-num bg-sky-500/12 text-sky-400 shrink-0">日志</span>
                              </div>
                            </SpotlightSurface>
                          );
                        })
                      )}
                    </div>
                  </GlassCard>

                  <GlassCard className="xl:col-span-7 h-full min-h-0 overflow-hidden flex flex-col">
                    <div className="px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/80 flex items-center justify-between gap-3 flex-wrap">
                      <div className="flex items-center gap-2 font-mono-num text-[13px] min-w-0">
                        <span className="font-semibold truncate">{logContainer || '选择左侧容器查看日志'}</span>
                        {logContainer && <span className="px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-400 text-[11.5px]">已脱敏</span>}
                      </div>
                      {logContainer && (
                        <div className="flex items-center gap-2">
                          <input
                            value={dockerFilter}
                            onChange={(e) => setDockerFilter(e.target.value)}
                            placeholder="过滤关键词..."
                            className="field-input py-1 px-2.5 w-36 text-[12px] font-mono-num"
                          />
                          <AetherSelect
                            className="w-28"
                            value={dockerTail}
                            onChange={(v) => {
                              setDockerTail(v);
                              loadDockerLog(logContainer, Number(v));
                            }}
                            options={[
                              { value: '100', label: '100 行' },
                              { value: '200', label: '200 行' },
                              { value: '500', label: '500 行' },
                            ]}
                          />
                          <button
                            onClick={() => loadDockerLog(logContainer)}
                            className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
                            title="刷新日志"
                          >
                            <RefreshCw className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      )}
                    </div>
                    <pre
                      className="p-4 flex-1 font-mono-num text-[12.5px] leading-6 overflow-auto whitespace-pre-wrap"
                      style={{ background: 'var(--terminal-bg)', color: '#cbd5e1' }}
                    >
                      {logContainer ? filteredDockerLogs || '(无匹配日志)' : '选择容器查看日志'}
                    </pre>
                  </GlassCard>
                </div>
              )}

              {/* TAB 3: PERSISTENT MULTI-SESSION WEB TERMINAL POOL (Never unmounts active SSH PTYs) */}
              {(termSessions.length > 0 || tab === 'pty') && (
                <div className={tab === 'pty' ? 'flex-1 min-h-0 flex flex-col gap-2.5 overflow-hidden' : 'hidden'}>
                  {/* Multi-Session Tab Bar — frameless Warp-style strip matching DataPage */}
                  <div className="shrink-0 flex items-center justify-between gap-2 border-b border-[var(--border-subtle)]/75 pb-2">
                    <div className="flex items-center gap-1 min-w-0 flex-1 overflow-x-auto no-scrollbar">
                      {termSessions.map((s) => {
                        const isSel = s.id === activeTermId;
                        const statusDot =
                          s.status === 'connected'
                            ? 'bg-emerald-400'
                            : s.status === 'connecting'
                              ? 'bg-amber-400 animate-pulse'
                              : 'bg-zinc-400';
                        return (
                          <div
                            key={s.id}
                            onClick={() => {
                              setActiveTermId(s.id);
                              if (s.hostId !== active?.id) setActiveId(s.hostId);
                            }}
                            title={s.subtitle}
                            className={`group relative flex items-center gap-1.5 h-[28px] pl-2.5 pr-1.5 rounded-lg text-[12.5px] cursor-pointer transition-colors shrink-0 ${
                              isSel ? 'text-[var(--text-main)] font-medium' : 'text-[var(--text-sub)] hover:text-[var(--text-main)]'
                            }`}
                          >
                            {isSel && (
                              <SlidingPill
                                layoutId="ssh-term-tab"
                                className="rounded-lg bg-[var(--bg-surface-solid)] border border-[var(--border-bright)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]"
                              />
                            )}
                            <span className={`relative z-10 w-1.5 h-1.5 rounded-full shrink-0 ${statusDot}`} />
                            <span className="relative z-10 truncate max-w-[140px]">
                              {s.alias}
                              {s.seq > 1 ? ` #${s.seq}` : ''}
                            </span>
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                closeTerminalSession(s.id);
                              }}
                              title="关闭此终端会话"
                              className="relative z-10 p-0.5 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] hover:text-rose-400 opacity-60 group-hover:opacity-100 transition cursor-pointer"
                            >
                              <X className="w-3 h-3" />
                            </button>
                          </div>
                        );
                      })}
                    </div>

                    <div className="flex items-center gap-1.5 shrink-0">
                      {active && (
                        <button
                          type="button"
                          onClick={() => openTerminalForHost(active, true)}
                          title={`在「${active.alias}」新建终端标签`}
                          className="btn-press h-[28px] px-2.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                        >
                          <Plus className="w-3.5 h-3.5" />
                          <span>新建终端</span>
                        </button>
                      )}
                      {hosts.length > 1 && (
                        <div className="relative" ref={newTermMenuRef}>
                          <button
                            type="button"
                            onClick={() => setNewTermMenuOpen((v) => !v)}
                            title="打开其他主机终端"
                            className="btn-press h-[28px] px-2 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] bg-[var(--bg-surface-solid)] text-[12px] text-[var(--text-sub)] hover:text-[var(--text-main)] inline-flex items-center gap-1 cursor-pointer"
                          >
                            <Server className="w-3.5 h-3.5 text-emerald-400" />
                            <ChevronDown className="w-3 h-3 text-[var(--text-muted)]" />
                          </button>
                          {newTermMenuOpen && (
                            <div className="absolute right-0 top-[34px] z-40 w-60 rounded-xl border border-[var(--border-bright)] bg-[var(--bg-surface-solid)] shadow-xl p-1.5 space-y-0.5">
                              <div className="px-2.5 py-1 text-[11px] font-medium text-[var(--text-muted)]">打开主机终端</div>
                              {hosts.map((h) => (
                                <button
                                  key={h.id}
                                  type="button"
                                  onClick={() => {
                                    setNewTermMenuOpen(false);
                                    setActiveId(h.id);
                                    openTerminalForHost(h, true);
                                  }}
                                  className="w-full px-2.5 py-1.5 rounded-lg hover:bg-[var(--bg-hover)] text-left flex items-center justify-between gap-2 transition cursor-pointer"
                                >
                                  <span className="text-[12.5px] font-medium text-[var(--text-main)] truncate">{h.alias}</span>
                                  <span className="text-[11px] font-mono-num text-[var(--text-muted)] shrink-0">{h.host}</span>
                                </button>
                              ))}
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  </div>

                  {/* Terminal Viewport — all open sessions stay mounted for instant zero-drop switching */}
                  <div className="flex-1 min-h-0 flex flex-col">
                    {termSessions.length === 0 ? (
                      <GlassCard className="flex-1 flex flex-col items-center justify-center gap-3 text-center p-8">
                        <Terminal className="w-8 h-8 text-[var(--text-muted)] opacity-50" />
                        <div className="text-[13.5px] text-[var(--text-sub)]">当前没有打开的终端会话</div>
                        {active && (
                          <PrimaryButton onClick={() => openTerminalForHost(active, true)}>
                            <Plus className="w-4 h-4" /> 连接 {active.alias}
                          </PrimaryButton>
                        )}
                      </GlassCard>
                    ) : (
                      termSessions.map((s) => (
                        <div
                          key={s.id}
                          className={s.id === activeTermId ? 'flex-1 min-h-0 flex flex-col' : 'hidden'}
                        >
                          <WebTerminal
                            hostId={s.hostId}
                            label={`${s.alias}${s.seq > 1 ? ` #${s.seq}` : ''} · ${s.subtitle}`}
                            visible={isActive && tab === 'pty' && s.id === activeTermId}
                            onStatusChange={(st) => updateTermStatus(s.id, st)}
                          />
                        </div>
                      ))
                    )}
                  </div>
                </div>
              )}

              {/* TAB 4: FULL-WIDTH DUAL-PANE SFTP WORKBENCH */}
              {tab === 'sftp' && (
                <div
                  className={
                    sftpFullscreen
                      ? 'fixed inset-0 z-50 bg-[var(--bg-base)] p-4 flex flex-col gap-3 overflow-hidden'
                      : 'flex-1 min-h-0 flex flex-col gap-3 overflow-hidden'
                  }
                >
                  {/* Breadcrumb & Quick Jump Toolbar */}
                  <GlassCard className="shrink-0 px-4 py-2.5 flex items-center justify-between flex-wrap gap-3">
                    <div className="flex items-center gap-1.5 flex-wrap font-mono-num text-[12.5px] min-w-0">
                      <button
                        onClick={() => fetchSFTP(active, parentDir())}
                        title="返回上级目录"
                        className="p-1.5 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[var(--text-sub)] cursor-pointer"
                      >
                        <ArrowUp className="w-3.5 h-3.5" />
                      </button>
                      {pathBreadcrumbs.map((b, idx) => (
                        <span key={b.full} className="flex items-center gap-1">
                          {idx > 0 && <ChevronRight className="w-3.5 h-3.5 text-[var(--text-muted)]" />}
                          <button
                            onClick={() => fetchSFTP(active, b.full)}
                            className="px-2 py-0.5 rounded-md hover:bg-[var(--bg-hover)] text-[var(--text-sub)] hover:text-[var(--accent-cyan)] cursor-pointer transition"
                          >
                            {b.label}
                          </button>
                        </span>
                      ))}
                    </div>

                    <div className="flex items-center gap-2 flex-wrap">
                      {['/', '/var/log', '/etc', '/srv'].map((qPath) => (
                        <button
                          key={qPath}
                          onClick={() => fetchSFTP(active, qPath)}
                          className="px-2 py-1 rounded-lg bg-[var(--bg-elevated)] border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[11.5px] font-mono-num text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                        >
                          {qPath}
                        </button>
                      ))}
                      <input
                        value={sftpPath}
                        onChange={(e) => setSftpPath(e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && fetchSFTP(active, sftpPath)}
                        className="field-input py-1 px-2.5 w-48 text-[12.5px] font-mono-num"
                      />
                      <button
                        onClick={() => fetchSFTP(active, sftpPath)}
                        className="btn-press px-3 py-1 rounded-lg border border-[var(--border-bright)] bg-sky-500/15 text-[12.5px] text-[var(--accent-cyan)] cursor-pointer"
                      >
                        跳转
                      </button>
                      <button
                        onClick={() => setSftpFullscreen((f) => !f)}
                        className="btn-press px-2.5 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12.5px] text-[var(--text-sub)] flex items-center gap-1 cursor-pointer"
                      >
                        {sftpFullscreen ? <Minimize2 className="w-3.5 h-3.5" /> : <Maximize2 className="w-3.5 h-3.5" />}
                        {sftpFullscreen ? '退出' : '全屏'}
                      </button>
                    </div>
                  </GlassCard>

                  {/* Dual Pane: Left Directory Table + Right Large File Preview */}
                  <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12 gap-4 overflow-hidden">
                    <GlassCard className="lg:col-span-5 h-full min-h-0 flex flex-col overflow-hidden">
                      <div className="px-4 py-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
                        <span className="text-[12.5px] font-mono-num text-[var(--text-muted)]">{filteredSftpEntries.length} 项</span>
                        <input
                          value={sftpFilter}
                          onChange={(e) => setSftpFilter(e.target.value)}
                          placeholder="筛选当前目录..."
                          className="field-input py-1 px-2.5 w-44 text-[12px] font-mono-num"
                        />
                      </div>
                      <div className="flex-1 overflow-y-auto divide-y divide-[var(--border-subtle)]/60 font-mono-num text-[13px] px-2 py-1">
                        {filteredSftpEntries.map((ent) => {
                          const selected = filePreview?.path === ent.path;
                          return (
                            <div
                              key={ent.path}
                              onClick={() => (ent.is_dir ? fetchSFTP(active, ent.path) : previewRemoteFile(ent.path))}
                              className={`py-2 px-2.5 flex items-center justify-between gap-3 rounded-lg cursor-pointer transition ${
                                selected ? 'bg-sky-500/12 text-[var(--text-main)]' : 'hover:bg-[var(--bg-hover)]'
                              }`}
                            >
                              <span className="flex items-center gap-2.5 min-w-0">
                                {ent.is_dir ? (
                                  <Folder className="w-4 h-4 text-sky-400 shrink-0" />
                                ) : (
                                  <FileText className="w-4 h-4 text-[var(--text-muted)] shrink-0" />
                                )}
                                <span className="truncate">{ent.name}</span>
                              </span>
                              <span className="text-[11.5px] text-[var(--text-muted)] shrink-0">
                                {ent.is_dir ? 'DIR' : formatBytes(ent.size)} · {ent.mod_time}
                              </span>
                            </div>
                          );
                        })}
                      </div>
                    </GlassCard>

                    <GlassCard className="lg:col-span-7 h-full min-h-0 flex flex-col overflow-hidden">
                      <div className="px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-elevated)]/70 flex items-center justify-between gap-3">
                        <span className="font-mono-num text-[13px] font-semibold truncate">
                          {filePreview ? filePreview.path : '文件预览'}
                        </span>
                        {filePreview && (
                          <div className="flex items-center gap-2 shrink-0">
                            {filePreview.truncated && (
                              <span className="text-[11.5px] font-mono-num px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-400">已截断</span>
                            )}
                            <button
                              onClick={async () => {
                                await navigator.clipboard.writeText(filePreview.content).catch(() => {});
                                toast('已复制文件内容');
                              }}
                              className="px-2 py-1 rounded-lg border border-[var(--border-subtle)] hover:border-[var(--border-bright)] text-[12px] text-[var(--text-sub)] flex items-center gap-1 cursor-pointer"
                            >
                              <Copy className="w-3.5 h-3.5" /> 复制
                            </button>
                          </div>
                        )}
                      </div>
                      <pre
                        className="p-4 flex-1 font-mono-num text-[12.5px] leading-6 overflow-auto whitespace-pre-wrap"
                        style={{ background: 'var(--terminal-bg)', color: '#cbd5e1' }}
                      >
                        {filePreview ? filePreview.content : '选择文件预览'}
                      </pre>
                    </GlassCard>
                  </div>
                </div>
              )}

              {/* TAB 5: OPS MEMORY & SANDBOX */}
              {tab === 'memo' && (
                <div className="flex-1 min-h-0 overflow-y-auto pr-1">
                  <GlassCard className="p-6 space-y-4">
                  <div className="flex items-center justify-between">
                    <span className="text-[15px] font-semibold">备注与白名单</span>
                    <button
                      onClick={async () => {
                        await api.updateServerMeta(active.id, {
                          note: noteDraft,
                          allowed_roots: rootsDraft.split(',').map((s) => s.trim()).filter(Boolean),
                        });
                        reload();
                        toast('已保存');
                      }}
                      className="btn-press px-4 py-1.5 rounded-xl border border-[var(--border-bright)] text-[13px] text-[var(--accent-cyan)] cursor-pointer"
                    >
                      保存
                    </button>
                  </div>
                  <RemoteDirPicker
                    serverId={active.id}
                    value={rootsDraft}
                    onChange={setRootsDraft}
                    allowedRoots={active.allowed_roots}
                    placeholder="/var/log, /srv"
                  />
                  <textarea rows={5} value={noteDraft} onChange={(e) => setNoteDraft(e.target.value)} placeholder="运维说明" className="field-input font-mono-num text-[13.5px]" />
                    {active.fingerprint && <div className="text-[12.5px] font-mono-num text-emerald-400">指纹: {active.fingerprint}</div>}
                  </GlassCard>
                </div>
              )}
            </>
          )}
        </>
      )}

      {/* Add / Edit SSH Server Centered Modal */}
      <CenterModal
        open={drawerOpen}
        title={form.id ? `编辑服务器 · ${form.alias}` : '添加 SSH 服务器'}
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
                测试连通
              </button>
              <div className="flex gap-2.5">
                <button
                  type="button"
                  onClick={() => setDrawerOpen(false)}
                  className="px-4 py-2 rounded-xl text-[13.5px] text-[var(--text-muted)] hover:text-[var(--text-main)] cursor-pointer"
                >
                  取消
                </button>
                <PrimaryButton onClick={handleSave}>保存服务器</PrimaryButton>
              </div>
            </div>
          </div>
        }
      >
        <div className="space-y-4">
          <FormSection
            title="主机连接"
            action={
              !form.id ? (
                <button
                  type="button"
                  onClick={handleImportConfig}
                  className="inline-flex items-center gap-1.5 text-[12px] text-[var(--accent-cyan)] hover:underline cursor-pointer"
                >
                  <Download className="w-3.5 h-3.5" />
                  导入 ~/.ssh/config
                </button>
              ) : undefined
            }
          >
            {importedList.length > 0 && (
              <div className="p-2 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-solid)] space-y-1 max-h-32 overflow-y-auto">
                {importedList.map((it) => (
                  <button
                    key={it.alias}
                    type="button"
                    onClick={() =>
                      setForm((f) => ({
                        ...f,
                        alias: it.alias,
                        host: it.host,
                        port: it.port,
                        username: it.username,
                        key_path: it.key_path || f.key_path,
                      }))
                    }
                    className="w-full text-left px-3 py-1.5 rounded-lg hover:bg-[var(--bg-hover)] text-[12.5px] font-mono-num flex justify-between cursor-pointer"
                  >
                    <span className="text-[var(--accent-cyan)]">{it.alias}</span>
                    <span className="text-[var(--text-muted)]">{it.username}@{it.host}:{it.port}</span>
                  </button>
                ))}
              </div>
            )}

            {/* Row 1 (50 / 50): Alias & Username */}
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField label="别名" required>
                <input value={form.alias} onChange={(e) => setForm({ ...form, alias: e.target.value })} className="field-input font-mono-num" />
              </FormField>
              <FormField label="用户名" required>
                <input value={form.username} onChange={(e) => setForm({ ...form, username: e.target.value })} className="field-input font-mono-num" />
              </FormField>
            </div>

            {/* Row 2 (75 / 25): Host & Port */}
            <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
              <FormField label="主机地址" required className="sm:col-span-9">
                <input value={form.host} onChange={(e) => setForm({ ...form, host: e.target.value })} placeholder="10.20.8.11" className="field-input font-mono-num" />
              </FormField>
              <FormField label="端口" required className="sm:col-span-3">
                <NumericInput
                  value={form.port}
                  onChange={(port) => setForm({ ...form, port })}
                  fallback={22}
                  max={65535}
                  maxLength={5}
                />
              </FormField>
            </div>

            {/* Row 3 (Full width): Auth Mode */}
            <FormField label="认证方式">
              <ChoicePills
                value={form.auth_type}
                onChange={(val) => setForm({ ...form, auth_type: val as 'key' | 'password' | 'agent' })}
                options={[
                  { value: 'key', label: 'SSH 私钥' },
                  { value: 'password', label: '密码 / 令牌' },
                  { value: 'agent', label: 'ssh-agent' },
                ]}
              />
            </FormField>

            {form.auth_type === 'password' && (
              <FormField label="登录密码" hint={form.id ? '留空不变' : undefined}>
                <input name="dgb-ssh-secret" type="password" autoComplete="new-password" value={form.secret} onChange={(e) => setForm({ ...form, secret: e.target.value })} className="field-input font-mono-num" />
              </FormField>
            )}

            {form.auth_type === 'key' && (
              <div className="space-y-3.5">
                <div className="grid grid-cols-1 sm:grid-cols-12 gap-3.5">
                  <FormField label="私钥路径" className="sm:col-span-8">
                    <div className="relative flex items-center">
                      <input value={form.key_path} onChange={(e) => setForm({ ...form, key_path: e.target.value })} placeholder="~/.ssh/id_ed25519" className="field-input font-code pr-[72px]" />
                      <button
                        type="button"
                        onClick={() => setKeyPickerOpen(true)}
                        title="浏览选择本机私钥文件"
                        className="absolute right-1.5 h-[26px] px-2 rounded-md text-[11.5px] font-medium text-[var(--text-sub)] hover:text-[var(--text-main)] hover:bg-[var(--bg-hover)] inline-flex items-center gap-1 cursor-pointer transition"
                      >
                        <FolderOpen className="w-3 h-3" />
                        浏览
                      </button>
                    </div>
                  </FormField>
                  <FormField label="私钥口令" className="sm:col-span-4">
                    <input name="dgb-ssh-passphrase" type="password" autoComplete="new-password" value={form.passphrase} onChange={(e) => setForm({ ...form, passphrase: e.target.value })} className="field-input font-mono-num" />
                  </FormField>
                </div>
                <FormField label="内联私钥内容" hint="可选 · 优先于路径">
                  <textarea rows={2} value={form.secret} onChange={(e) => setForm({ ...form, secret: e.target.value })} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" className="field-input font-code text-[12px]" />
                </FormField>
              </div>
            )}
          </FormSection>

          <div className="border-t border-[var(--border-subtle)]/80 pt-3.5 flex items-center justify-between gap-4">
            <div className="text-[13px] font-medium text-[var(--text-main)]">允许 Agent 写入与运维</div>
            <AetherSwitch
              checked={!form.read_only}
              onChange={(allowWrite) => setForm({ ...form, read_only: !allowWrite })}
            />
          </div>

          <CollapsibleSection
            title="跳板机、代理与文件沙箱"
            hasValue={Boolean(form.jump_host_id || form.proxy_url || form.web_url || form.allowed_roots)}
            summary={
              [
                form.jump_host_id ? '经跳板机' : '',
                form.proxy_url ? '代理' : '',
                form.web_url ? '堡垒机' : '',
                form.allowed_roots ? '沙箱目录' : '',
              ]
                .filter(Boolean)
                .join(' · ') || '直连 · 默认沙箱'
            }
          >
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField label="跳板机">
                <AetherSelect
                  value={form.jump_host_id}
                  onChange={(val) => setForm({ ...form, jump_host_id: val })}
                  options={[
                    { value: '', label: '直连' },
                    ...hosts.filter((h) => h.id !== form.id).map((h) => ({ value: h.id, label: `经 ${h.alias}`, description: `${h.host}:${h.port}` })),
                  ]}
                />
              </FormField>
              <FormField label="VPN / 代理出口" hint="可选">
                <input value={form.proxy_url} onChange={(e) => setForm({ ...form, proxy_url: e.target.value })} placeholder="socks5://127.0.0.1:1080" className="field-input font-mono-num" />
              </FormField>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <FormField label="Web 堡垒机地址" hint="快捷打开">
                <input value={form.web_url} onChange={(e) => setForm({ ...form, web_url: e.target.value })} placeholder="https://bastion.corp" className="field-input font-mono-num" />
              </FormField>
              <FormField label="文件沙箱根目录" hint="allowedRoots">
                <RemoteDirPicker
                  serverId={form.id || undefined}
                  value={form.allowed_roots}
                  onChange={(v) => setForm({ ...form, allowed_roots: v })}
                  placeholder="/var/log, /srv"
                />
              </FormField>
            </div>
          </CollapsibleSection>
        </div>
      </CenterModal>

      <RecordDetailModal
        open={Boolean(detailModal)}
        title={detailModal?.title ?? '详情'}
        subtitle={detailModal?.subtitle}
        records={detailModal?.records ?? []}
        index={detailModal?.index ?? 0}
        onChangeIndex={(next) => setDetailModal((m) => (m ? { ...m, index: next } : null))}
        onClose={() => setDetailModal(null)}
      />

      {/* Ephemeral Bastion Token Centered Modal */}
      <CenterModal
        open={ephOpen}
        title="堡垒机临时令牌（仅存内存）"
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
                  toast('临时令牌已清除');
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
            <label className="block text-[13px] text-[var(--text-sub)] mb-1.5">短期 Token / 一次性密码</label>
            <input type="password" value={ephSecret} onChange={(e) => setEphSecret(e.target.value)} className="field-input font-mono-num" />
          </div>
          <div>
            <label className="block text-[13px] text-[var(--text-sub)] mb-1.5">有效期</label>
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
        open={keyPickerOpen}
        mode="file"
        fileHint="ssh_key"
        initialPath={form.key_path || '~/.ssh'}
        onClose={() => setKeyPickerOpen(false)}
        onSelect={(p) => setForm((prev) => ({ ...prev, key_path: p }))}
      />
    </div>
  );
}
