export interface UpstreamToolSpec {
  name: string;
  description: string;
  inputSchema?: Record<string, any>;
  disabled?: boolean;
}

export interface UpstreamMCP {
  id: string;
  alias: string;
  transport: 'stdio' | 'http';
  command: string;
  args: string[];
  url: string;
  headers?: Record<string, string>;
  header_keys: string[];
  env?: Record<string, string>;
  env_keys: string[];
  work_dir: string;
  expose_mode: 'direct' | 'lazy';
  enabled: boolean;
  timeout_ms: number;
  cached_tools: UpstreamToolSpec[];
  last_synced_at: string;
  note: string;
  created_at: string;
}

export interface CustomToolParam {
  name: string;
  type: 'string' | 'integer' | 'number' | 'boolean';
  description: string;
  required: boolean;
  default?: string;
}

export interface CustomTool {
  id: string;
  name: string;
  title: string;
  description: string;
  kind: 'http' | 'cli';
  enabled: boolean;
  readonly: boolean;
  timeout_ms: number;
  http_method: string;
  http_url: string;
  http_headers?: Record<string, string>;
  http_header_keys: string[];
  http_body_template: string;
  cli_command: string;
  cli_work_dir: string;
  cli_env?: Record<string, string>;
  cli_env_keys: string[];
  params: CustomToolParam[];
  note: string;
  created_at: string;
}

export interface PlaygroundTool {
  name: string;
  source: 'builtin' | 'custom' | 'upstream';
  source_label: string;
  description: string;
  inputSchema: Record<string, any>;
  expose_mode?: string;
}

export interface PlaygroundResult {
  ok: boolean;
  tool: string;
  target: string;
  latency_ms: number;
  response_bytes: number;
  est_tokens: number;
  saved_tokens?: number;
  chunk_id?: string;
  privacy_summary: string;
  wire_text?: string;
  wire_format?: string;
  rev?: string;
  data?: any;
  error?: string;
}

export interface ProjectHandoff {
  id: string;
  workspace_id: string;
  branch: string;
  title: string;
  status: 'open' | 'resolved';
  summary: string;
  author_agent: string;
  updated_at: string;
  created_at: string;
}

export interface CodeSymbol {
  id?: string;
  name: string;
  kind: string;
  line: number;
  end_line: number;
  signature: string;
}

export interface CodeFileSummary {
  path: string;
  module: string;
  language: string;
  lines: number;
  symbol_count: number;
  in_degree: number;
  out_degree: number;
  rank: number;
}

export interface CodeModuleNode {
  name: string;
  files: number;
  lines: number;
  symbols: number;
  languages: Record<string, number>;
  top_files: string[];
  depends_on: string[];
  used_by: string[];
  centrality: number;
}

export interface CodeModuleEdge {
  from: string;
  to: string;
  weight: number;
}

export interface CodeFileEdge {
  from: string;
  to: string;
  kind: string;
}

export interface CodeFileCatalog {
  workspace_id: string;
  total_files: number;
  total_edges: number;
  files: CodeFileSummary[];
  edges: CodeFileEdge[];
}

interface IndexStatus {
  checked_at?: string;
  revision?: string;
  skipped?: Record<string, number>;
  truncated: boolean;
}

export interface CodeGraphOverview extends IndexStatus {
  workspace_id: string;
  indexed_files: number;
  total_symbols: number;
  total_edges: number;
  total_lines: number;
  languages: Record<string, number>;
  indexed_at: string;
  duration_ms?: number;
  reparsed_files?: number;
  file_limit: number;
  limit_reached: boolean;
  top_hubs: CodeFileSummary[];
  modules: CodeModuleNode[];
  module_edges: CodeModuleEdge[];
}

export interface CodeEdgeLink {
  path: string;
  kinds: string[];
  confidence: number;
  tier: 'confirmed' | 'high' | 'inferred' | string;
}

export interface CodeConstraintItem {
  id: string;
  workspace_id: string;
  target: string;
  target_type: 'file' | 'module' | 'table' | string;
  summary?: string;
  constraints: string;
  api_contract?: string;
  base_rev?: string;
  base_mtime_ns?: number;
  updated_at: string;
  author?: string;
  stale: boolean;
  stale_reason?: string;
}

export interface CodeSearchHit {
  end_line?: number;
  path: string;
  module: string;
  language: string;
  match_type: 'symbol' | 'content' | 'path' | string;
  symbol?: string;
  symbol_id?: string;
  kind?: string;
  line: number;
  line_range?: string;
  snippet: string;
  score: number;
  confidence?: number;
  why_matched?: string[];
}

export interface CodeSearchResult extends IndexStatus {
  query: string;
  total_hits: number;
  indexed_at: string;
  hits: CodeSearchHit[];
  suggested_keywords?: string[];
}

export interface CodeFileContent {
  path: string;
  abs_path: string;
  language: string;
  content: string;
  line_count: number;
  size_bytes: number;
  truncated: boolean;
  is_binary: boolean;
}

export interface CodeFileDetail {
  incoming_evidence?: Record<string, string[]>;
  outgoing_evidence?: Record<string, string[]>;
  incoming_details?: CodeEdgeLink[];
  outgoing_details?: CodeEdgeLink[];
  constraints?: CodeConstraintItem[];
  path: string;
  module: string;
  language: string;
  lines: number;
  rank: number;
  symbols: CodeSymbol[];
  imports: string[];
  imported_by: string[];
  raw_imports?: string[];
}

export interface CodeTraceHop {
  from: string;
  to: string;
  kinds: string[];
  confidence: number;
  tier: string;
}

export interface CodeTracePathItem {
  length: number;
  min_confidence: number;
  nodes: string[];
  hops: CodeTraceHop[];
}

export interface CodeTraceResult {
  source: string;
  target: string;
  resolved_source?: string;
  resolved_target?: string;
  direction: 'forward' | 'reverse' | 'none' | string;
  max_depth: number;
  paths: CodeTracePathItem[];
}

export interface CodeImpactNode {
  path: string;
  module: string;
  language: string;
  hop: number;
  confidence: number;
  tier: string;
  kinds?: string[];
  via?: string;
  rank: number;
  is_test?: boolean;
}

export interface CodeCoChangeImpact {
  path: string;
  count: number;
  confidence: number;
  static_edge: boolean;
}

export interface CodeImpactResult {
  target: string;
  resolved_path: string;
  module: string;
  language: string;
  rank: number;
  max_depth: number;
  risk_score: number;
  risk_level: 'low' | 'medium' | 'high' | 'critical' | string;
  risk_factors: string[];
  direct_callers: number;
  indirect_callers: number;
  impacted_files: CodeImpactNode[];
  dependencies: CodeEdgeLink[];
  affected_modules: string[];
  related_tests: string[];
  cochanged_files?: CodeCoChangeImpact[];
  recent_commits?: number;
  recent_reverts?: number;
  constraints?: CodeConstraintItem[];
}

export interface CodeTableRef {
  path: string;
  module: string;
  language: string;
  role: 'sql_query' | 'model' | 'migration' | 'test' | 'reference' | string;
  line: number;
  line_range: string;
  symbol?: string;
  snippet: string;
  score: number;
  reasons?: string[];
}

export interface CodeTableImpactResult {
  table: string;
  normalized: string;
  total_matches: number;
  references: CodeTableRef[];
  related_tests?: string[];
  constraints?: CodeConstraintItem[];
}

export interface CodeContextPackEntry {
  path: string;
  module: string;
  language: string;
  rank: number;
  score: number;
  why_included: string[];
  line_ranges?: string[];
  key_symbols?: CodeSymbol[];
  snippets?: { line_range: string; symbol?: string; code: string }[];
  constraints?: CodeConstraintItem[];
}

export interface CodeContextPackResult extends IndexStatus {
  query: string;
  mode: 'lightweight' | 'snippets' | string;
  token_budget: number;
  estimated_tokens: number;
  truncated_by_budget?: boolean;
  stale_constraints?: number;
  entries: CodeContextPackEntry[];
  paths?: CodeTracePathItem[];
  related_tests?: string[];
  cochanged_files?: CodeCoChangeImpact[];
  matched_rules?: { scope_glob: string; content: string }[];
  suggested_keywords?: string[];
}

export interface DiffLine {
  kind: 'ctx' | 'add' | 'del';
  old_line?: number;
  new_line?: number;
  text: string;
}

export interface DiffHunk {
  header: string;
  old_start: number;
  new_start: number;
  lines: DiffLine[];
}

export interface DiffFile {
  old_path: string;
  new_path: string;
  status: 'added' | 'modified' | 'deleted' | 'renamed';
  additions: number;
  deletions: number;
  binary?: boolean;
  untracked?: boolean;
  hunks: DiffHunk[];
}

export interface StructuredDiff {
  title?: string;
  hash?: string;
  author?: string;
  date?: string;
  total_files: number;
  total_added: number;
  total_deleted: number;
  truncated?: boolean;
  files: DiffFile[];
}

export interface BranchCompareResult {
  base: string;
  head: string;
  commits: SCMCommit[];
  diff: StructuredDiff;
}

export interface PlanStep {
  id: string;
  title: string;
  status: 'pending' | 'in_progress' | 'done' | 'skipped';
  note?: string;
}

export interface ProjectPlan {
  id: string;
  workspace_id: string;
  title: string;
  branch: string;
  status: 'draft' | 'approved' | 'in_progress' | 'completed';
  goal: string;
  design_md: string;
  target_files: string[];
  steps: PlanStep[];
  acceptance_md: string;
  author: string;
  updated_at: string;
  created_at: string;
}

export interface MCPExposureSummary {
  mode: 'adaptive' | 'compact' | 'router' | 'full';
  exposed_count: number;
  total_available: number;
  pruned_count: number;
  est_schema_tokens: number;
  full_schema_tokens: number;
  saved_schema_tokens: number;
  active_domains: string[];
  exposed_tools: string[];
}

export interface CalendarHeatCell {
  date: string;
  weekday: number;
  calls: number;
  tokens: number;
  saved_tokens: number;
  errors: number;
  avg_latency_ms: number;
}

export interface MatrixCell {
  calls: number;
  tokens: number;
  avg_latency_ms: number;
  errors: number;
}

export interface MatrixRow {
  key: string;
  label: string;
  source?: string;
  source_label?: string;
  total_calls: number;
  total_tokens: number;
  cells: MatrixCell[];
}

export interface HeatmapMatrix {
  columns: string[];
  rows: MatrixRow[];
}

export interface ToolBillingRow {
  tool_name: string;
  source: 'builtin' | 'upstream' | 'custom' | string;
  source_label: string;
  category: string;
  calls: number;
  allow_calls: number;
  deny_calls: number;
  error_calls: number;
  error_rate: number;
  tokens: number;
  avg_tokens: number;
  saved_tokens: number;
  token_share_pct: number;
  bytes: number;
  avg_latency_ms: number;
  p95_latency_ms: number;
}

export interface SourceUsageStat {
  source: string;
  label: string;
  calls: number;
  tokens: number;
  saved_tokens: number;
  share_pct: number;
  avg_latency_ms: number;
  tool_count: number;
}

export interface ObservabilityInsight {
  level: 'info' | 'warn' | 'tip' | string;
  title: string;
  detail: string;
  tool?: string;
}

export interface ToolObservabilityReport {
  range: '24h' | '7d' | '30d' | '90d' | string;
  summary: {
    total_calls: number;
    allow_calls: number;
    deny_calls: number;
    error_calls: number;
    allow_rate: number;
    total_tokens: number;
    total_saved_tokens: number;
    avg_latency_ms: number;
    p95_latency_ms: number;
    unique_tools: number;
    unique_agents: number;
  };
  calendar_84d: CalendarHeatCell[];
  matrix_time: HeatmapMatrix;
  matrix_agent: HeatmapMatrix;
  tools: ToolBillingRow[];
  sources: SourceUsageStat[];
  insights: ObservabilityInsight[];
}

export interface Workspace {
  id: string;
  name: string;
  path: string;
  vcs_kind: string;
  codegraph_mode: 'builtin' | 'external';
  codegraph_runtime: string;
  created_at: string;
}

export interface AuditLog {
  id: number;
  ts: string;
  token_name: string;
  client_name?: string;
  client_version?: string;
  workspace_id: string;
  tool_name: string;
  target: string;
  status: 'allow' | 'deny' | 'error';
  latency_ms: number;
  response_bytes?: number;
  est_tokens?: number;
  saved_tokens?: number;
  privacy_summary: string;
  decision_steps?: string[];
  args_preview?: string;
  response_preview?: string;
}

export interface OverviewData {
  audit_stats: { total_today: number; denied: number; avg_latency_ms: number };
  recent_logs: AuditLog[];
  counts: {
    sql: number;
    redis: number;
    search?: number;
    ssh: number;
    workspaces?: number;
    env_vars: number;
    active_tokens: number;
  };
  vault_mode: string;
}

export interface AnalyticsBucket {
  label: string;
  allow: number;
  deny: number;
  error: number;
  total: number;
}

export interface ToolUsageStat {
  tool_name: string;
  category: 'code' | 'data' | 'server' | 'env' | 'other';
  count: number;
  deny_count: number;
  avg_latency_ms: number;
}

export interface TargetUsageStat {
  target: string;
  category: 'code' | 'data' | 'server' | 'env' | 'other';
  count: number;
}

export interface TokenUsageStat {
  token_name: string;
  count: number;
  deny_count: number;
  avg_latency_ms: number;
}

export interface ToolFootprintStat {
  tool_name: string;
  category: 'code' | 'data' | 'server' | 'env' | 'other';
  calls: number;
  bytes: number;
  est_tokens: number;
  avg_latency_ms: number;
}

export interface AgentRuntimeSummary {
  client_name: string;
  client_version?: string;
  token_name: string;
  calls: number;
  deny_calls: number;
  est_tokens: number;
  last_tool: string;
  last_target: string;
  last_seen_at: string;
  online: boolean;
}

export interface AuditAnalytics {
  range: string;
  total_calls: number;
  allow_calls: number;
  deny_calls: number;
  error_calls: number;
  avg_latency_ms: number;
  p95_latency_ms: number;
  masked_hits: number;
  total_bytes: number;
  total_est_tokens: number;
  total_saved_tokens?: number;
  buckets: AnalyticsBucket[];
  top_tools: ToolUsageStat[];
  top_targets: TargetUsageStat[];
  by_token: TokenUsageStat[];
  tool_footprint: ToolFootprintStat[];
}

export interface AnalyticsResponse {
  analytics: AuditAnalytics;
  cache_stats: { hits: number; misses: number };
}

export interface AgentClientStatus {
  id: string;
  name: string;
  format: 'json' | 'toml';
  source?: 'builtin' | 'discovered' | 'custom';
  detected: boolean;
  linked: boolean;
  skill_installed: boolean;
  config_path: string;
  skill_path: string;
  linked_url?: string;
}

export interface DatabaseListResult {
  databases: string[];
  total_databases: number;
  matched_count: number;
  truncated: boolean;
  default_database: string;
  cached_at: string;
  from_cache: boolean;
}

export interface SchemaListResult {
  database?: string;
  schemas: string[];
  total_schemas: number;
  matched_count: number;
  truncated: boolean;
  default_schema: string;
  cached_at: string;
  from_cache: boolean;
}

export interface TableListResult {
  schema: string;
  tables: { schema: string; name: string; rows: number }[];
  cached_at: string;
  from_cache: boolean;
}

export interface SCMCommit {
  hash: string;
  short_hash: string;
  author: string;
  date: string;
  message: string;
  is_revert: boolean;
  files: string[];
}

export interface BranchInfo {
  name: string;
  current: boolean;
  hash: string;
  upstream?: string;
  is_remote: boolean;
}

export interface BranchListResult {
  vcs_kind: string;
  current: string;
  head: string;
  dirty_files: number;
  branches: BranchInfo[];
}

export interface SCMDashboard {
  vcs_kind: string;
  branch: string;
  head: string;
  dirty_files: number;
  total_commits: number;
  commits_sampled: number;
  total_known: boolean;
  weekly: { label: string; count: number; has_revert: boolean }[];
  contributors: { author: string; count: number }[];
  commits: SCMCommit[];
  cochanges: { file_a: string; file_b: string; count: number; confidence: number; score: number }[];
  risks: { path: string; kind: 'revert' | 'churn'; count: number; last_message: string }[];
}

export interface WorkspaceBinding {
  id: string;
  workspace_id: string;
  resource_type: 'database' | 'ssh' | 'search';
  resource_id: string;
  is_default: boolean;
  default_schema: string;
  key_prefix: string;
  log_paths: string[];
  containers: string[];
  note: string;
  created_at: string;
  alias?: string;
  kind?: string;
  host?: string;
  port?: number;
}

export interface CodeRule {
  id: string;
  workspace_id: string;
  scope_glob: string;
  content: string;
  created_at: string;
}

export interface DatabaseConfig {
  id: string;
  workspace_id: string;
  alias: string;
  kind: 'postgres' | 'mysql' | 'clickhouse' | 'mssql' | 'oracle' | 'mongodb' | 'sqlite' | 'redis';
  host: string;
  port: number;
  db_name: string;
  default_schema: string;
  allowed_schemas: string[];
  username: string;
  password?: string;
  clear_password?: boolean;
  has_secret: boolean;
  tunnel_host_id: string;
  proxy_url: string;
  readonly: boolean;
  timeout_ms: number;
  max_rows: number;
  masked_columns: string[];
  note: string;
  created_at: string;
}

export interface ColumnInfo {
  name: string;
  type: string;
  nullable: boolean;
  primary_key: boolean;
  default_val?: string;
  comment?: string;
}

export interface SSHHost {
  id: string;
  workspace_id: string;
  alias: string;
  host: string;
  port: number;
  username: string;
  auth_type: 'key' | 'password' | 'agent';
  secret?: string;
  passphrase?: string;
  has_secret: boolean;
  has_passphrase: boolean;
  key_path: string;
  jump_host_id: string;
  proxy_url: string;
  web_url: string;
  fingerprint: string;
  read_only: boolean;
  allowed_roots: string[];
  cmd_policy_mode: string;
  cmd_patterns: string[];
  note: string;
  created_at: string;
}

export interface EphemeralStatus {
  active: boolean;
  expires_at?: string;
  remaining_sec: number;
}

export interface ImportedSSHHost {
  alias: string;
  host: string;
  port: number;
  username: string;
  key_path: string;
  proxy_jump: string;
}

export interface DiskMount {
  mount: string;
  fs: string;
  used_gb: number;
  total_gb: number;
  avail_gb: number;
  percent: number;
}

export interface ProcessEntry {
  pid: number;
  user: string;
  cpu: number;
  mem: number;
  rss_mb: number;
  command: string;
}

export interface ListeningPort {
  proto: string;
  address: string;
  port: string;
  process: string;
}

export interface HostMetricPoint {
  ts: string;
  hostname?: string;
  os_name?: string;
  kernel?: string;
  arch?: string;
  cpu_model?: string;
  ip_addrs?: string;
  cpu_percent: number;
  cpu_user?: number;
  cpu_sys?: number;
  cpu_iowait?: number;
  mem_percent: number;
  mem_used_gb: number;
  mem_total_gb: number;
  mem_cached_gb?: number;
  swap_used_gb?: number;
  swap_total_gb?: number;
  swap_percent?: number;
  disk_percent: number;
  disk_used_gb: number;
  disk_total_gb: number;
  disks?: DiskMount[];
  net_rx_kbps?: number;
  net_tx_kbps?: number;
  tcp_established?: number;
  tcp_time_wait?: number;
  proc_total?: number;
  top_procs?: ProcessEntry[];
  ports?: ListeningPort[];
  load_avg: string;
  uptime: string;
  cores: number;
}

export interface DockerContainer {
  id: string;
  names: string;
  image: string;
  status: string;
  state: string;
  ports: string;
}

export interface RemoteFileEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  mode: string;
  mod_time: string;
}

export interface EnvVar {
  id: string;
  workspace_id: string;
  env_name: string;
  var_key: string;
  is_secret: boolean;
  value: string;
  has_value: boolean;
  note: string;
  updated_at: string;
}

export interface EnvDiffEntry {
  key: string;
  in_a: boolean;
  in_b: boolean;
  is_secret: boolean;
  status: 'both' | 'missing_in_a' | 'missing_in_b';
  note: string;
}

export interface TokenScopes {
  repo_read: boolean;
  db_aliases: string[];
  db_readonly: boolean;
  redis_aliases: string[];
  ssh_aliases: string[];
  ssh_readonly: boolean;
  docker_read: boolean;
  env_schema: boolean;
}

export interface TokenRecord {
  id: string;
  name: string;
  token_prefix: string;
  workspace_id: string;
  scopes: TokenScopes;
  revoked: boolean;
  last_used_at: string;
  created_at: string;
}

export interface FSDirEntry {
  name: string;
  path: string;
  is_repo: boolean;
  vcs_kind?: string;
}

export interface FSFileEntry {
  name: string;
  path: string;
  size: number;
}

export interface FSListResponse {
  current: string;
  parent: string;
  quick_roots: { label: string; path: string }[];
  dirs: FSDirEntry[];
  files?: FSFileEntry[];
}

export interface SearchEngine {
  id: string;
  alias: string;
  kind: 'elasticsearch' | 'solr';
  endpoint: string;
  auth_type: 'none' | 'basic' | 'apikey' | 'bearer';
  username: string;
  secret?: string;
  has_secret: boolean;
  tls_skip_verify: boolean;
  tunnel_host_id: string;
  proxy_url: string;
  default_index: string;
  allowed_indices: string[];
  masked_fields: string[];
  timeout_ms: number;
  max_rows: number;
  note: string;
  created_at: string;
}

export interface SearchTestResult {
  ok: boolean;
  latency_ms: number;
  version?: string;
  cluster_name?: string;
  health?: string;
  index_count?: number;
  error?: string;
}

export interface SearchIndexInfo {
  name: string;
  health?: string;
  status?: string;
  docs_count: number;
  size_bytes: number;
  store_size?: string;
  shards?: string;
}

export interface SearchFieldInfo {
  name: string;
  type: string;
  indexed: boolean;
  stored: boolean;
  multi_valued?: boolean;
  analyzer?: string;
}

export interface SearchMappingResult {
  index: string;
  fields: SearchFieldInfo[];
}

export interface SearchQueryResult {
  engine: string;
  index: string;
  total: number;
  from: number;
  size: number;
  returned: number;
  duration_ms: number;
  masked_fields: string[];
  hits: Record<string, any>[];
}

export interface ProjectProfile {
  root_path: string;
  languages: string[];
  frameworks: string[];
  package_managers: string[];
  key_files: string[];
  scripts: { name: string; command: string; work_dir?: string; port?: number; source: string }[];
  exposed_ports: number[];
  compose_services: { name: string; image?: string; ports?: string[] }[];
  env_example_keys: string[];
  summary: string;
  ai_summary?: string;
  ai_architecture?: string;
  ai_source?: string;
  ai_updated_at?: string;
}

export interface AISettings {
  base_url: string;
  model: string;
  models?: string[];
  api_key?: string;
  has_api_key: boolean;
}

export interface ProjectRunbook {
  id: string;
  workspace_id: string;
  title: string;
  category: 'build' | 'debug' | 'database' | 'guardrail' | 'architecture' | 'general';
  content: string;
  pinned: boolean;
  updated_at: string;
}

export interface ServiceRuntime {
  service_id: string;
  workspace_id: string;
  name: string;
  status: 'stopped' | 'running' | 'exited';
  pid: number;
  exit_code: number;
  started_at?: string;
  stopped_at?: string;
  env_slug?: string;
  toolchains?: string[];
  env_injected: number;
  log_lines: number;
  error_count?: number;
  ready?: boolean;
  ready_detail?: string;
}

export interface ProjectService {
  id: string;
  workspace_id: string;
  name: string;
  command: string;
  work_dir: string;
  env_name: string;
  port: number;
  depends_on?: string[];
  ready_probe?: string;
  auto_restart?: boolean;
  note: string;
  created_at: string;
  runtime: ServiceRuntime;
}

export interface ServiceLogLine {
  ts: string;
  stream: 'stdout' | 'stderr' | 'system';
  level?: 'debug' | 'info' | 'warn' | 'error';
  trace_id?: string;
  text: string;
}

export interface ServiceErrorCluster {
  signature: string;
  count: number;
  last_ts: string;
  trace_id?: string;
  context: string[];
}

export interface ServiceErrorReport {
  service_id: string;
  total_log_lines: number;
  error_lines: number;
  clusters: ServiceErrorCluster[];
}

export interface StackStartStep {
  wave: number;
  service_id: string;
  service_name: string;
  runtime: ServiceRuntime;
  ready: boolean;
  ready_detail?: string;
  error?: string;
  duration_ms: number;
}

export interface StackStartReport {
  ok: boolean;
  wave_count: number;
  steps: StackStartStep[];
  duration_ms: number;
}

export interface ListeningPortInfo {
  port: number;
  protocol: string;
  address: string;
  pid: number;
  process: string;
  is_self?: boolean;
  service_name?: string;
  conflict?: boolean;
}

export interface BundleImportReport {
  services_upserted: number;
  env_vars_upserted: number;
  rules_upserted: number;
  missing_secrets: string[];
  environment_slug?: string;
}

async function req<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data?.error || `HTTP ${res.status}`);
  }
  return data as T;
}

export const api = {
  overview: (wsId: string) => req<OverviewData>(`/api/overview?workspace_id=${encodeURIComponent(wsId)}`),
  analytics: (wsId: string, range: '24h' | '7d' | '30d' = '24h') =>
    req<AnalyticsResponse>(`/api/analytics?workspace_id=${encodeURIComponent(wsId)}&range=${range}`),
  listWorkspaces: () => req<Workspace[]>('/api/workspaces'),
  createWorkspace: (body: { name: string; path: string }) => req<Workspace>('/api/workspaces', { method: 'POST', body: JSON.stringify(body) }),
  deleteWorkspace: (wsId: string) => req(`/api/workspaces/${wsId}`, { method: 'DELETE' }),
  updateCodeGraph: (wsId: string, body: { codegraph_mode: string; codegraph_runtime: string }) =>
    req(`/api/workspaces/${wsId}/codegraph`, { method: 'PATCH', body: JSON.stringify(body) }),
  listBindings: (wsId: string) => req<WorkspaceBinding[]>(`/api/workspaces/${wsId}/bindings`),
  upsertBinding: (wsId: string, body: Partial<WorkspaceBinding>) =>
    req<WorkspaceBinding>(`/api/workspaces/${wsId}/bindings`, { method: 'POST', body: JSON.stringify(body) }),
  deleteBinding: (id: string) => req(`/api/bindings/${id}`, { method: 'DELETE' }),

  scmDashboard: (wsId: string) => req<SCMDashboard>(`/api/workspaces/${wsId}/scm`),
  scmDiff: (wsId: string, hash: string) => req<{ hash: string; diff: string }>(`/api/workspaces/${wsId}/scm/diff?hash=${encodeURIComponent(hash)}`),
  scmBranches: (wsId: string) => req<BranchListResult>(`/api/workspaces/${wsId}/scm/branches`),
  scmCheckout: (wsId: string, branch: string) =>
    req<BranchListResult>(`/api/workspaces/${wsId}/scm/checkout`, { method: 'POST', body: JSON.stringify({ branch }) }),
  listRules: (wsId: string) => req<CodeRule[]>(`/api/workspaces/${wsId}/rules`),
  createRule: (wsId: string, body: { scope_glob: string; content: string }) =>
    req<CodeRule>(`/api/workspaces/${wsId}/rules`, { method: 'POST', body: JSON.stringify(body) }),
  deleteRule: (id: string) => req(`/api/rules/${id}`, { method: 'DELETE' }),

  listAllDatabases: () => req<DatabaseConfig[]>('/api/databases'),
  createGlobalDatabase: (body: Partial<DatabaseConfig>) =>
    req<DatabaseConfig>('/api/databases', { method: 'POST', body: JSON.stringify(body) }),
  listDatabases: (wsId: string) => req<DatabaseConfig[]>(wsId ? `/api/workspaces/${wsId}/databases` : '/api/databases'),
  createDatabase: (_wsId: string, body: Partial<DatabaseConfig>) =>
    req<DatabaseConfig>('/api/databases', { method: 'POST', body: JSON.stringify(body) }),
  updateDatabase: (id: string, body: Partial<DatabaseConfig>) =>
    req<DatabaseConfig>(`/api/databases/${id}`, { method: 'PUT', body: JSON.stringify(body) }),
  testUnsavedDatabase: (body: Partial<DatabaseConfig>) =>
    req<{ ok: boolean; latency_ms: number; version?: string; error?: string }>('/api/databases/test', { method: 'POST', body: JSON.stringify(body) }),
  dbMetrics: (id: string, database = '', refresh = false) => {
    const qs = new URLSearchParams();
    if (database) qs.set('database', database);
    if (refresh) qs.set('refresh', '1');
    const q = qs.toString();
    return req<any>(`/api/databases/${id}/metrics${q ? `?${q}` : ''}`);
  },
  dbCatalogs: (id: string, search = '', limit = 80, refresh = false) =>
    req<DatabaseListResult>(
      `/api/databases/${id}/databases?search=${encodeURIComponent(search)}&limit=${limit}${refresh ? '&refresh=1' : ''}`
    ),
  dbSchemas: (id: string, search = '', limit = 60, refresh = false, database = '') =>
    req<SchemaListResult>(
      `/api/databases/${id}/schemas?search=${encodeURIComponent(search)}&limit=${limit}${database ? `&database=${encodeURIComponent(database)}` : ''}${refresh ? '&refresh=1' : ''}`
    ),
  dbTables: (id: string, schema = '', refresh = false, database = '') =>
    req<TableListResult>(
      `/api/databases/${id}/tables?schema=${encodeURIComponent(schema)}${database ? `&database=${encodeURIComponent(database)}` : ''}${refresh ? '&refresh=1' : ''}`
    ),
  dbDescribeTable: (id: string, table: string, schema = '', database = '') =>
    req<ColumnInfo[]>(
      `/api/databases/${id}/tables/${encodeURIComponent(table)}?schema=${encodeURIComponent(schema)}${database ? `&database=${encodeURIComponent(database)}` : ''}`
    ),
  dbQuery: (id: string, sql: string, schema = '', database = '') =>
    req<{
      database?: string;
      schema?: string;
      columns: string[];
      rows: any[][];
      row_count: number;
      duration_ms: number;
      masked_cols: string[];
      executed_sql: string;
    }>(`/api/databases/${id}/query`, { method: 'POST', body: JSON.stringify({ sql, database, schema }) }),
  dbExplain: (id: string, sql: string, schema = '', database = '') =>
    req<{ plan: string }>(`/api/databases/${id}/explain`, { method: 'POST', body: JSON.stringify({ sql, database, schema }) }),
  redisScan: (id: string, pattern: string, cursor = 0, dbIndex?: number, count = 60) => {
    const qs = new URLSearchParams({ pattern, cursor: String(cursor), count: String(count), preview: 'false' });
    if (dbIndex !== undefined) qs.set('db', String(dbIndex));
    return req<{
      cursor: number;
      db_index: number;
      total_keys: number;
      keys: { key: string; type: string; ttl_sec: number; size: number; value?: string }[];
    }>(`/api/databases/${id}/redis/scan?${qs.toString()}`);
  },
  redisGetKey: (id: string, key: string, dbIndex?: number) => {
    const qs = new URLSearchParams({ key });
    if (dbIndex !== undefined) qs.set('db', String(dbIndex));
    return req<{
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
    }>(`/api/databases/${id}/redis/key?${qs.toString()}`);
  },
  updateDatabaseNote: (id: string, note: string, masked_columns?: string[]) =>
    req(`/api/databases/${id}/note`, { method: 'PATCH', body: JSON.stringify({ note, masked_columns }) }),
  deleteDatabase: (id: string) => req(`/api/databases/${id}`, { method: 'DELETE' }),

  listAllServers: () => req<SSHHost[]>('/api/servers'),
  createGlobalServer: (body: Partial<SSHHost>) =>
    req<SSHHost>('/api/servers', { method: 'POST', body: JSON.stringify(body) }),
  listServers: (wsId: string) => req<SSHHost[]>(wsId ? `/api/workspaces/${wsId}/servers` : '/api/servers'),
  createServer: (_wsId: string, body: Partial<SSHHost>) =>
    req<SSHHost>('/api/servers', { method: 'POST', body: JSON.stringify(body) }),
  updateServer: (id: string, body: Partial<SSHHost>) =>
    req<SSHHost>(`/api/servers/${id}`, { method: 'PUT', body: JSON.stringify(body) }),
  importSSHConfig: () => req<ImportedSSHHost[]>('/api/servers/import-ssh-config'),
  testUnsavedServer: (body: Partial<SSHHost>) =>
    req<{ ok: boolean; latency_ms: number; fingerprint?: string; has_docker?: boolean; error?: string }>('/api/servers/test', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  serverMetrics: (id: string, refresh = false) =>
    req<{ current: HostMetricPoint; history: HostMetricPoint[] }>(
      `/api/servers/${id}/metrics${refresh ? '?refresh=1' : ''}`
    ),
  serverDocker: (id: string) => req<DockerContainer[]>(`/api/servers/${id}/docker`),
  serverDockerLogs: (id: string, container: string, tail = 100) =>
    req<{ logs: string }>(`/api/servers/${id}/docker/${encodeURIComponent(container)}/logs?tail=${tail}`),
  serverSFTP: (id: string, dir: string, dirsOnly = false) =>
    req<{ path: string; entries: RemoteFileEntry[] }>(
      `/api/servers/${id}/sftp?path=${encodeURIComponent(dir)}${dirsOnly ? '&dirs_only=1' : ''}`
    ),
  serverSFTPRead: (id: string, remotePath: string) =>
    req<{ path: string; truncated: boolean; content: string }>(`/api/servers/${id}/sftp/read?path=${encodeURIComponent(remotePath)}`),
  updateServerMeta: (id: string, body: { fingerprint?: string; note?: string; allowed_roots?: string[] }) =>
    req(`/api/servers/${id}/meta`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteServer: (id: string) => req(`/api/servers/${id}`, { method: 'DELETE' }),

  getEphemeral: (id: string) => req<EphemeralStatus>(`/api/ephemeral/${id}`),
  setEphemeral: (id: string, secret: string, ttl_minutes: number) =>
    req<EphemeralStatus>(`/api/ephemeral/${id}`, { method: 'POST', body: JSON.stringify({ secret, ttl_minutes }) }),
  deleteEphemeral: (id: string) => req(`/api/ephemeral/${id}`, { method: 'DELETE' }),

  listEnv: (wsId: string, env: string) => req<EnvVar[]>(`/api/workspaces/${wsId}/env?env=${encodeURIComponent(env)}`),
  upsertEnv: (wsId: string, body: Partial<EnvVar>) =>
    req<EnvVar>(`/api/workspaces/${wsId}/env`, { method: 'POST', body: JSON.stringify(body) }),
  importEnv: (wsId: string, env_name: string, content: string) =>
    req<{ imported: number }>(`/api/workspaces/${wsId}/env/import`, { method: 'POST', body: JSON.stringify({ env_name, content }) }),
  diffEnv: (wsId: string, a: string, b: string) =>
    req<EnvDiffEntry[]>(`/api/workspaces/${wsId}/env/diff?a=${encodeURIComponent(a)}&b=${encodeURIComponent(b)}`),
  exportEnvExample: (wsId: string, env: string) =>
    req<{ content: string }>(`/api/workspaces/${wsId}/env/example?env=${encodeURIComponent(env)}`),
  deleteEnv: (id: string) => req(`/api/env/${id}`, { method: 'DELETE' }),

  listTokens: (wsId: string) => req<TokenRecord[]>(`/api/workspaces/${wsId}/tokens`),
  createToken: (wsId: string, name: string, scopes: TokenScopes) =>
    req<{ record: TokenRecord; raw_token: string }>(`/api/workspaces/${wsId}/tokens`, {
      method: 'POST',
      body: JSON.stringify({ name, scopes }),
    }),
  revokeToken: (id: string) => req(`/api/tokens/${id}/revoke`, { method: 'POST' }),
  deleteToken: (id: string) => req(`/api/tokens/${id}`, { method: 'DELETE' }),
  agentClients: () => req<AgentClientStatus[]>('/api/agents/clients'),
  agentRuntime: (wsId: string) => req<AgentRuntimeSummary[]>(`/api/agents/runtime?workspace_id=${encodeURIComponent(wsId)}`),
  linkAgentClient: (body: { client_id: string; workspace_id: string; raw_token?: string; sync_skill?: boolean }) =>
    req<{ client: AgentClientStatus; issued_token?: TokenRecord }>('/api/agents/link', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  unlinkAgentClient: (body: { client_id: string; remove_skill?: boolean }) =>
    req<{ client: AgentClientStatus }>('/api/agents/unlink', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  linkAllDetectedAgents: (body: { workspace_id: string; sync_skill?: boolean }) =>
    req<{ linked: string[]; failed: string[]; clients: AgentClientStatus[] }>('/api/agents/link-all', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  upsertCustomAgent: (body: {
    id?: string;
    name: string;
    format: 'json' | 'toml';
    config_path: string;
    root_key?: string;
    url_field?: string;
    type_value?: string;
    skill_path?: string;
    enabled_flag?: boolean;
  }) => req('/api/agents/custom', { method: 'POST', body: JSON.stringify(body) }),
  deleteCustomAgent: (id: string) => req(`/api/agents/custom/${id}`, { method: 'DELETE' }),
  listAudits: (wsId: string, limit = 80, filters?: { tool?: string; client?: string; date?: string }) => {
    const qs = new URLSearchParams();
    if (wsId) qs.set('workspace_id', wsId);
    qs.set('limit', String(limit));
    if (filters?.tool) qs.set('tool', filters.tool);
    if (filters?.client) qs.set('client', filters.client);
    if (filters?.date) qs.set('date', filters.date);
    return req<AuditLog[]>(`/api/audits?${qs.toString()}`);
  },
  getSkill: () => req<{ filename: string; content: string }>('/api/skill'),

  // Local FS Directory & File Picker
  fsList: (path = '', hidden = false, includeFiles = false) =>
    req<FSListResponse>(
      `/api/fs/list?path=${encodeURIComponent(path)}${hidden ? '&hidden=1' : ''}${includeFiles ? '&include_files=1' : ''}`,
    ),
  fsPickDir: (start_path = '') =>
    req<{ supported: boolean; cancelled?: boolean; path?: string; reason?: string }>('/api/fs/pick-dir', {
      method: 'POST',
      body: JSON.stringify({ start_path }),
    }),
  fsPickFile: (start_path = '', title = '') =>
    req<{ supported: boolean; cancelled?: boolean; path?: string; reason?: string }>('/api/fs/pick-file', {
      method: 'POST',
      body: JSON.stringify({ start_path, title }),
    }),

  // Global Shared Search Engines (Elasticsearch / Solr)
  listSearchEngines: () => req<SearchEngine[]>('/api/search-engines'),
  createSearchEngine: (body: Partial<SearchEngine>) =>
    req<SearchEngine>('/api/search-engines', { method: 'POST', body: JSON.stringify(body) }),
  updateSearchEngine: (id: string, body: Partial<SearchEngine>) =>
    req<SearchEngine>(`/api/search-engines/${id}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteSearchEngine: (id: string) => req(`/api/search-engines/${id}`, { method: 'DELETE' }),
  testUnsavedSearchEngine: (body: Partial<SearchEngine>) =>
    req<SearchTestResult>('/api/search-engines/test', { method: 'POST', body: JSON.stringify(body) }),
  testSavedSearchEngine: (id: string) =>
    req<SearchTestResult>(`/api/search-engines/${id}/test`, { method: 'POST' }),
  searchListIndices: (id: string, q = '') =>
    req<SearchIndexInfo[]>(`/api/search-engines/${id}/indices?q=${encodeURIComponent(q)}`),
  searchGetMapping: (id: string, index: string) =>
    req<SearchMappingResult>(`/api/search-engines/${id}/mapping?index=${encodeURIComponent(index)}`),
  searchQuery: (
    id: string,
    body: { index: string; query: string; filter?: string; fields?: string; sort?: string; from?: number; size?: number }
  ) => req<SearchQueryResult>(`/api/search-engines/${id}/query`, { method: 'POST', body: JSON.stringify(body) }),

  // Project Auto-Profile, Optional AI Analysis, Shared Runbooks & Local Service Runner
  projectProfile: (wsId: string) => req<ProjectProfile>(`/api/workspaces/${wsId}/profile`),
  projectAIAnalyze: (wsId: string) =>
    req<{ analysis: any; added_services: number; added_runbooks: number }>(`/api/workspaces/${wsId}/ai-analyze`, {
      method: 'POST',
    }),
  getAISettings: () => req<AISettings>('/api/settings/ai'),
  saveAISettings: (body: { base_url: string; model: string; models?: string[]; api_key?: string }) =>
    req<AISettings>('/api/settings/ai', { method: 'PUT', body: JSON.stringify(body) }),
  fetchAIModels: (body: { base_url: string; api_key?: string }) =>
    req<{ models: string[]; count: number; cached?: boolean }>('/api/settings/ai/models', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  listRunbooks: (wsId: string) => req<ProjectRunbook[]>(`/api/workspaces/${wsId}/runbooks`),
  upsertRunbook: (wsId: string, body: Partial<ProjectRunbook>) =>
    req<ProjectRunbook>(`/api/workspaces/${wsId}/runbooks`, { method: 'POST', body: JSON.stringify(body) }),
  deleteRunbook: (id: string) => req(`/api/runbooks/${id}`, { method: 'DELETE' }),

  listServices: (wsId: string) => req<ProjectService[]>(`/api/workspaces/${wsId}/services`),
  upsertService: (wsId: string, body: Partial<ProjectService>) =>
    req<ProjectService>(`/api/workspaces/${wsId}/services`, { method: 'POST', body: JSON.stringify(body) }),
  deleteService: (id: string) => req(`/api/services/${id}`, { method: 'DELETE' }),
  startService: (id: string, envId?: string) => req<ServiceRuntime>(`/api/services/${id}/start${envId ? `?env_id=${encodeURIComponent(envId)}` : ''}`, { method: 'POST' }),
  stopService: (id: string) => req<ServiceRuntime>(`/api/services/${id}/stop`, { method: 'POST' }),
  startWorkspaceStack: (wsId: string, envId?: string, timeoutSec = 20) =>
    req<StackStartReport>(`/api/workspaces/${encodeURIComponent(wsId)}/services/start-all`, {
      method: 'POST',
      body: JSON.stringify({ env_id: envId || '', timeout_sec: timeoutSec }),
    }),
  stopWorkspaceStack: (wsId: string) =>
    req<{ stopped: number; runtimes: ServiceRuntime[] }>(`/api/workspaces/${encodeURIComponent(wsId)}/services/stop-all`, {
      method: 'POST',
    }),
  serviceLogs: (id: string, tail = 200, opts?: { mode?: 'tail' | 'errors'; level?: string; q?: string }) => {
    const qs = new URLSearchParams({ tail: String(tail) });
    if (opts?.mode) qs.set('mode', opts.mode);
    if (opts?.level) qs.set('level', opts.level);
    if (opts?.q) qs.set('q', opts.q);
    return req<{ runtime: ServiceRuntime; lines: ServiceLogLine[]; error_report?: ServiceErrorReport }>(
      `/api/services/${id}/logs?${qs.toString()}`
    );
  },
  listPorts: () => req<ListeningPortInfo[]>('/api/ports'),
  killPortPID: (pid: number) => req<{ ok: boolean; pid: number }>(`/api/ports/${pid}/kill`, { method: 'POST' }),
  exportBundle: (wsId: string, envSlug = '') =>
    req<Record<string, any>>(
      `/api/workspaces/${encodeURIComponent(wsId)}/bundle${envSlug ? `?env=${encodeURIComponent(envSlug)}` : ''}`
    ),
  importBundle: (wsId: string, rawJson: string) =>
    req<BundleImportReport>(`/api/workspaces/${encodeURIComponent(wsId)}/bundle/import`, {
      method: 'POST',
      body: JSON.stringify({ raw: rawJson }),
    }),

  // Phase 1 Extensions: Upstream MCPs, Custom HTTP/CLI Tools & Interactive Playground
  listUpstreamMCPs: () => req<UpstreamMCP[]>('/api/ext/mcps'),
  createUpstreamMCP: (body: Partial<UpstreamMCP>) =>
    req<UpstreamMCP>('/api/ext/mcps', { method: 'POST', body: JSON.stringify(body) }),
  updateUpstreamMCP: (id: string, body: Partial<UpstreamMCP> & { replace_headers?: boolean; replace_env?: boolean }) =>
    req<UpstreamMCP>(`/api/ext/mcps/${id}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteUpstreamMCP: (id: string) => req(`/api/ext/mcps/${id}`, { method: 'DELETE' }),
  syncUpstreamMCP: (id: string) => req<UpstreamMCP>(`/api/ext/mcps/${id}/sync`, { method: 'POST' }),

  listCustomTools: () => req<CustomTool[]>('/api/ext/tools'),
  createCustomTool: (body: Partial<CustomTool>) =>
    req<CustomTool>('/api/ext/tools', { method: 'POST', body: JSON.stringify(body) }),
  updateCustomTool: (id: string, body: Partial<CustomTool> & { replace_headers?: boolean; replace_env?: boolean }) =>
    req<CustomTool>(`/api/ext/tools/${id}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteCustomTool: (id: string) => req(`/api/ext/tools/${id}`, { method: 'DELETE' }),
  testCustomTool: (id: string, args: Record<string, any>, workspace_id = '') =>
    req<{ ok: boolean; error?: string; result?: any }>(`/api/ext/tools/${id}/test`, {
      method: 'POST',
      body: JSON.stringify({ args, workspace_id }),
    }),

  listPlaygroundTools: () => req<PlaygroundTool[]>('/api/playground/tools'),
  invokePlayground: (tool: string, args: Record<string, any>, workspace_id = '') =>
    req<PlaygroundResult>('/api/playground/invoke', {
      method: 'POST',
      body: JSON.stringify({ tool, args, workspace_id }),
    }),

  listHandoffs: (wsId: string, branch = '', includeResolved = true) =>
    req<ProjectHandoff[]>(
      `/api/workspaces/${wsId}/handoffs?branch=${encodeURIComponent(branch)}${includeResolved ? '&all=1' : ''}`
    ),
  upsertHandoff: (wsId: string, body: Partial<ProjectHandoff>) =>
    req<ProjectHandoff>(`/api/workspaces/${wsId}/handoffs`, { method: 'POST', body: JSON.stringify(body) }),
  deleteHandoff: (id: string) => req(`/api/handoffs/${id}`, { method: 'DELETE' }),

  // Pure-Go Tree-sitter CodeGraph & Local fast-context Search
  codeGraphIndex: (wsId: string, force = false) =>
    req<CodeGraphOverview>(`/api/workspaces/${wsId}/codegraph/index${force ? '?force=1' : ''}`, { method: 'POST' }),
  codeGraphOverview: (wsId: string, auto = true) =>
    req<CodeGraphOverview>(`/api/workspaces/${wsId}/codegraph/overview${auto ? '' : '?auto=0'}`),
  codeGraphFiles: (wsId: string, auto = true) =>
    req<CodeFileCatalog>(`/api/workspaces/${wsId}/codegraph/files${auto ? '' : '?auto=0'}`),
  codeGraphSearch: (wsId: string, q: string, lang = '', path = '', limit = 25) =>
    req<CodeSearchResult>(
      `/api/workspaces/${wsId}/codegraph/search?q=${encodeURIComponent(q)}&lang=${encodeURIComponent(lang)}&path=${encodeURIComponent(path)}&limit=${limit}`
    ),
  codeGraphFile: (wsId: string, path: string) =>
    req<CodeFileDetail>(`/api/workspaces/${wsId}/codegraph/file?path=${encodeURIComponent(path)}`),
  codeGraphFileContent: (wsId: string, path: string) =>
    req<CodeFileContent>(`/api/workspaces/${wsId}/codegraph/file-content?path=${encodeURIComponent(path)}`),
  codeGraphTrace: (wsId: string, source: string, target: string, depth = 5) =>
    req<CodeTraceResult>(
      `/api/workspaces/${wsId}/codegraph/trace?source=${encodeURIComponent(source)}&target=${encodeURIComponent(target)}&depth=${depth}`
    ),
  codeGraphImpact: (wsId: string, target: string, depth = 3) =>
    req<CodeImpactResult>(
      `/api/workspaces/${wsId}/codegraph/impact?target=${encodeURIComponent(target)}&depth=${depth}`
    ),
  codeGraphTableImpact: (wsId: string, table: string, limit = 20) =>
    req<CodeTableImpactResult>(
      `/api/workspaces/${wsId}/codegraph/table-impact?table=${encodeURIComponent(table)}&limit=${limit}`
    ),
  codeGraphContextPack: (
    wsId: string,
    body: {
      query: string;
      focus_files?: string[];
      token_budget?: number;
      include_snippets?: boolean;
      include_tests?: boolean;
      include_history?: boolean;
      max_files?: number;
    }
  ) =>
    req<CodeContextPackResult>(`/api/workspaces/${wsId}/codegraph/context-pack`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  codeGraphListConstraints: (wsId: string, target = '') =>
    req<CodeConstraintItem[]>(
      `/api/workspaces/${wsId}/codegraph/constraints${target ? `?target=${encodeURIComponent(target)}` : ''}`
    ),
  codeGraphSaveConstraint: (
    wsId: string,
    body: {
      id?: string;
      target: string;
      target_type?: 'file' | 'module' | 'table';
      summary?: string;
      constraints: string;
      api_contract?: string;
    }
  ) =>
    req<CodeConstraintItem>(`/api/workspaces/${wsId}/codegraph/constraints`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  codeGraphDeleteConstraint: (wsId: string, cid: string) =>
    req(`/api/workspaces/${wsId}/codegraph/constraints/${encodeURIComponent(cid)}`, { method: 'DELETE' }),

  // Structured Diff, Working Tree Diff, Branch Compare & File History
  scmStructuredDiff: (wsId: string, hash: string) =>
    req<StructuredDiff>(`/api/workspaces/${wsId}/scm/diff-structured?hash=${encodeURIComponent(hash)}`),
  scmWorkingDiff: (wsId: string) => req<StructuredDiff>(`/api/workspaces/${wsId}/scm/working-diff`),
  scmCompareBranches: (wsId: string, base: string, head: string) =>
    req<BranchCompareResult>(
      `/api/workspaces/${wsId}/scm/compare?base=${encodeURIComponent(base)}&head=${encodeURIComponent(head)}`
    ),
  scmFileHistory: (wsId: string, path: string, limit = 30) =>
    req<SCMCommit[]>(`/api/workspaces/${wsId}/scm/file-history?path=${encodeURIComponent(path)}&limit=${limit}`),

  // Feature Implementation Plans
  listPlans: (wsId: string, branch = '', status = '') =>
    req<ProjectPlan[]>(
      `/api/workspaces/${wsId}/plans?branch=${encodeURIComponent(branch)}&status=${encodeURIComponent(status)}`
    ),
  upsertPlan: (wsId: string, body: Partial<ProjectPlan>) =>
    req<ProjectPlan>(`/api/workspaces/${wsId}/plans`, { method: 'POST', body: JSON.stringify(body) }),
  updatePlanStep: (planId: string, stepId: string, status: PlanStep['status'], note = '') =>
    req<ProjectPlan>(`/api/plans/${planId}/steps/${encodeURIComponent(stepId)}`, {
      method: 'PATCH',
      body: JSON.stringify({ status, note }),
    }),
  deletePlan: (planId: string) => req(`/api/plans/${planId}`, { method: 'DELETE' }),
  generateAIPlan: (wsId: string, requirement: string, branch = '') =>
    req<ProjectPlan>(`/api/workspaces/${wsId}/plans/generate`, {
      method: 'POST',
      body: JSON.stringify({ requirement, branch }),
    }),

  // Microkernel Modules & Role Profiles
  getModules: () => req<ModulesSnapshot>('/api/modules'),
  updateModules: (body: {
    profile?: string;
    enabled?: ModuleID[];
    toggle?: { id: ModuleID; enabled: boolean };
    sync_skills?: boolean;
  }) =>
    req<ModulesSnapshot & { synced_skills?: string[] }>('/api/modules', {
      method: 'PUT',
      body: JSON.stringify(body),
    }),

  // Cross-Agent Memory & Session Dock
  memoryStats: () => req<MemoryStats>('/api/memory/stats'),
  memorySources: () => req<MemorySourceStatus[]>('/api/memory/sources'),
  memorySync: () => req<{ report: MemorySyncReport; stats: MemoryStats }>('/api/memory/sync', { method: 'POST' }),
  memoryImport: (body: { client?: string; title?: string; work_dir?: string; content: string }) =>
    req<{ session: MemorySession; turns: number; stats: MemoryStats }>('/api/memory/import', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  memorySessions: (params: { workspace_id?: string; client?: string; q?: string; starred?: boolean; limit?: number } = {}) => {
    const qs = new URLSearchParams();
    if (params.workspace_id) qs.set('workspace_id', params.workspace_id);
    if (params.client) qs.set('client', params.client);
    if (params.q) qs.set('q', params.q);
    if (params.starred) qs.set('starred', '1');
    if (params.limit) qs.set('limit', String(params.limit));
    const q = qs.toString();
    return req<MemorySession[]>(`/api/memory/sessions${q ? `?${q}` : ''}`);
  },
  memorySessionMessages: (sessionId: string, limit = 200, offset = 0, order: 'asc' | 'desc' = 'desc') =>
    req<{ session: MemorySession; messages: MemoryMessage[] }>(
      `/api/memory/sessions/${encodeURIComponent(sessionId)}/messages?limit=${limit}&offset=${offset}&order=${order}`
    ),
  memoryExportSession: (
    sessionId: string,
    payload: { target: 'codex' | 'claude_code'; work_dir?: string; max_turns?: number; max_tokens?: number }
  ) =>
    req<MemoryExportResult>(`/api/memory/sessions/${encodeURIComponent(sessionId)}/export`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  memoryToggleStar: (sessionId: string, starred: boolean) =>
    req<{ ok: boolean; starred: boolean }>(`/api/memory/sessions/${encodeURIComponent(sessionId)}/star`, {
      method: 'PATCH',
      body: JSON.stringify({ starred }),
    }),
  memorySearch: (q: string, workspace_id = '', client = '', limit = 25) => {
    const qs = new URLSearchParams({ q, limit: String(limit) });
    if (workspace_id) qs.set('workspace_id', workspace_id);
    if (client) qs.set('client', client);
    return req<MemorySearchHit[]>(`/api/memory/search?${qs.toString()}`);
  },
  memoryListEntries: (params: { workspace_id?: string; status?: string; kind?: string; q?: string } = {}) => {
    const qs = new URLSearchParams();
    if (params.workspace_id) qs.set('workspace_id', params.workspace_id);
    if (params.status) qs.set('status', params.status);
    if (params.kind) qs.set('kind', params.kind);
    if (params.q) qs.set('q', params.q);
    const q = qs.toString();
    return req<MemoryEntry[]>(`/api/memory/entries${q ? `?${q}` : ''}`);
  },
  memoryCreateEntry: (body: {
    workspace_id?: string;
    scope?: 'project' | 'global';
    kind?: 'decision' | 'fact' | 'rule' | 'open_question';
    status?: 'proposed' | 'confirmed' | 'to_verify';
    title: string;
    content: string;
    source_session?: string;
    source_msg_idx?: number;
    supersedes_id?: string;
  }) => req<MemoryEntry>('/api/memory/entries', { method: 'POST', body: JSON.stringify(body) }),
  memoryUpdateEntry: (id: string, body: Partial<MemoryEntry>) =>
    req<MemoryEntry>(`/api/memory/entries/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  memoryDeleteEntry: (id: string) =>
    req<{ ok: boolean }>(`/api/memory/entries/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  memoryHandoff: (body: { session_id: string; from_idx?: number; to_idx?: number; max_tokens?: number }) =>
    req<MemoryHandoffDraft>('/api/memory/handoff', { method: 'POST', body: JSON.stringify(body) }),
  memoryHandoffToTask: (body: { session_id: string; workspace_id?: string; title?: string; from_idx?: number; to_idx?: number }) =>
    req<{ task: ProjectPlan; draft: MemoryHandoffDraft }>('/api/memory/handoff/to-task', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  // MCP Exposure Strategy & Dynamic Skill Sync
  getMCPExposure: (kit = '') =>
    req<MCPExposureSummary>(`/api/mcp/exposure${kit ? `?kit=${encodeURIComponent(kit)}` : ''}`),
  updateMCPExposure: (mode: 'adaptive' | 'compact' | 'router' | 'full', sync_skills = true) =>
    req<{ exposure: MCPExposureSummary; synced_skills?: string[] }>('/api/mcp/exposure', {
      method: 'PUT',
      body: JSON.stringify({ mode, sync_skills }),
    }),
  syncAllSkills: () =>
    req<{ synced: string[]; failed: string[]; clients: AgentClientStatus[]; content: string }>('/api/agents/sync-skills', {
      method: 'POST',
    }),
  toolObservability: (wsId: string, range: '24h' | '7d' | '30d' | '90d' = '7d') =>
    req<ToolObservabilityReport>(
      `/api/analytics/tools?workspace_id=${encodeURIComponent(wsId)}&range=${encodeURIComponent(range)}`
    ),
  getAuditStorage: () => req<AuditStorageStats>('/api/audit/storage'),
  compactAuditPayloads: (older_than_days: number, vacuum = true) =>
    req<{ ok: boolean; cleared_rows: number; freed_bytes: number; storage: AuditStorageStats }>('/api/audit/compact', {
      method: 'POST',
      body: JSON.stringify({ older_than_days, vacuum }),
    }),
  getRulesSyncStatus: (wsId: string) => req<RulesSyncStatus>(`/api/workspaces/${wsId}/rules-sync`),
  syncWorkspaceRules: (wsId: string, targets: string[]) =>
    req<{ ok: boolean; synced: string[] }>(`/api/workspaces/${wsId}/rules-sync`, {
      method: 'POST',
      body: JSON.stringify({ targets }),
    }),
  inspectClientInventory: (clientId: string) =>
    req<ClientInventory>(`/api/agents/${encodeURIComponent(clientId)}/inventory`),
  toggleClientMCP: (clientId: string, server_name: string, enabled: boolean) =>
    req<{ ok: boolean }>(`/api/agents/${encodeURIComponent(clientId)}/mcp/toggle`, {
      method: 'POST',
      body: JSON.stringify({ server_name, enabled }),
    }),
  adoptClientMCP: (clientId: string, server_name: string, disable_in_client = true, expose_mode: 'direct' | 'lazy' = 'direct') =>
    req<{ ok: boolean; upstream: UpstreamMCP; disabled_in_client: boolean }>(`/api/agents/${encodeURIComponent(clientId)}/mcp/adopt`, {
      method: 'POST',
      body: JSON.stringify({ server_name, disable_in_client, expose_mode }),
    }),

  // Orthogonal Guardrail Policy Profiles, Multi-Language Toolchains & Polymorphic Environments
  listPolicyProfiles: () => req<PolicyProfile[]>('/api/policy-profiles'),
  createPolicyProfile: (body: Partial<PolicyProfile>) =>
    req<PolicyProfile>('/api/policy-profiles', { method: 'POST', body: JSON.stringify(body) }),
  updatePolicyProfile: (id: string, body: Partial<PolicyProfile>) =>
    req<PolicyProfile>(`/api/policy-profiles/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deletePolicyProfile: (id: string) =>
    req<{ deleted: boolean }>(`/api/policy-profiles/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listToolchains: () => req<ToolchainRecord[]>('/api/toolchains'),
  createToolchain: (body: Partial<ToolchainRecord>) =>
    req<ToolchainRecord>('/api/toolchains', { method: 'POST', body: JSON.stringify(body) }),
  updateToolchain: (id: string, body: Partial<ToolchainRecord>) =>
    req<ToolchainRecord>(`/api/toolchains/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteToolchain: (id: string) =>
    req<{ deleted: boolean }>(`/api/toolchains/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  scanToolchains: (workspace_id = '') =>
    req<{ scanned: number; toolchains: ToolchainRecord[] }>('/api/toolchains/scan', {
      method: 'POST',
      body: JSON.stringify({ workspace_id }),
    }),

  listEnvironments: (wsId: string) =>
    req<ResolvedEnvironment[]>(`/api/workspaces/${encodeURIComponent(wsId)}/environments`),
  createEnvironment: (wsId: string, body: Partial<ResolvedEnvironment>) =>
    req<ResolvedEnvironment>(`/api/workspaces/${encodeURIComponent(wsId)}/environments`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  updateEnvironment: (envId: string, body: Partial<ResolvedEnvironment>) =>
    req<ResolvedEnvironment>(`/api/environments/${encodeURIComponent(envId)}`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),
  deleteEnvironment: (envId: string) =>
    req<{ deleted: boolean }>(`/api/environments/${encodeURIComponent(envId)}`, { method: 'DELETE' }),
  activateEnvironment: (envId: string) =>
    req<ResolvedEnvironment>(`/api/environments/${encodeURIComponent(envId)}/activate`, { method: 'POST' }),
  cloneEnvironment: (envId: string, body: CloneEnvironmentParams) =>
    req<ResolvedEnvironment>(`/api/environments/${encodeURIComponent(envId)}/clone`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  compareEnvironments: (wsId: string, a: string, b: string) =>
    req<EnvironmentComparison>(
      `/api/workspaces/${encodeURIComponent(wsId)}/environments/compare?a=${encodeURIComponent(a)}&b=${encodeURIComponent(b)}`
    ),
  upsertEnvironmentMount: (envId: string, body: Partial<EnvironmentMount>) =>
    req<ResolvedEnvironment>(`/api/environments/${encodeURIComponent(envId)}/mounts`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  updateEnvironmentMount: (mountId: string, body: Partial<EnvironmentMount>) =>
    req<ResolvedEnvironment>(`/api/environment-mounts/${encodeURIComponent(mountId)}`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),
  deleteEnvironmentMount: (mountId: string) =>
    req<ResolvedEnvironment>(`/api/environment-mounts/${encodeURIComponent(mountId)}`, { method: 'DELETE' }),
  // --- First-Class Global Environments V2 ---
  listGlobalEnvironments: () => req<ResolvedEnvironment[]>('/api/environments'),
  createGlobalEnvironment: (body: {
    workspace_id?: string;
    repo_ids?: string[];
    slug: string;
    name: string;
    base_env_id?: string;
    policy_profile_id?: string;
    read_only_locked?: boolean;
    verify_cmd?: string;
    health_url?: string;
    activate?: boolean;
    note?: string;
  }) => req<ResolvedEnvironment>('/api/environments', { method: 'POST', body: JSON.stringify(body) }),
  checkEnvironmentHealth: (envId: string) =>
    req<EnvironmentHealthReport>(`/api/environments/${encodeURIComponent(envId)}/check`, { method: 'POST' }),
  setEnvironmentReadOnlyLock: (envId: string, locked: boolean) =>
    req<ResolvedEnvironment>(`/api/environments/${encodeURIComponent(envId)}/readonly-lock`, {
      method: 'POST',
      body: JSON.stringify({ locked }),
    }),
  createBranchEnvironment: (envId: string, body: BranchEnvironmentParams) =>
    req<ResolvedEnvironment>(`/api/environments/${encodeURIComponent(envId)}/branch`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  runEnvironmentVerify: (envId: string, command?: string) =>
    req<EnvironmentVerifyResult>(`/api/environments/${encodeURIComponent(envId)}/verify`, {
      method: 'POST',
      body: JSON.stringify({ command: command || '' }),
    }),
  getEnvironmentReferenceTokens: (envId: string) =>
    req<{ env_id: string; env_slug: string; tokens: EnvReferenceToken[] }>(
      `/api/environments/${encodeURIComponent(envId)}/reference-tokens`
    ),
  setMountAccessMode: (mountId: string, mode: string) =>
    req<ResolvedEnvironment>(`/api/environment-mounts/${encodeURIComponent(mountId)}/access`, {
      method: 'PATCH',
      body: JSON.stringify({ mode }),
    }),

  // --- Unified First-Class Tasks & Handoff Checkpoints ---
  listTasks: (params?: { workspace_id?: string; env_id?: string; status?: string }) => {
    const qs = new URLSearchParams();
    if (params?.workspace_id) qs.set('workspace_id', params.workspace_id);
    if (params?.env_id) qs.set('env_id', params.env_id);
    if (params?.status) qs.set('status', params.status);
    const q = qs.toString();
    return req<TaskRecord[]>(`/api/tasks${q ? `?${q}` : ''}`);
  },
  getTask: (id: string) => req<TaskRecord>(`/api/tasks/${encodeURIComponent(id)}`),
  createTask: (body: Partial<TaskRecord>) =>
    req<TaskRecord>('/api/tasks', { method: 'POST', body: JSON.stringify(body) }),
  updateTask: (id: string, body: Partial<TaskRecord>) =>
    req<TaskRecord>(`/api/tasks/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteTask: (id: string) =>
    req<{ deleted: boolean }>(`/api/tasks/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  patchTaskStep: (taskId: string, stepId: string, status: string, note = '') =>
    req<TaskRecord>(`/api/tasks/${encodeURIComponent(taskId)}/steps/${encodeURIComponent(stepId)}`, {
      method: 'PATCH',
      body: JSON.stringify({ status, note }),
    }),
  listCheckpoints: (params?: { plan_id?: string; workspace_id?: string; env_id?: string; include_resolved?: boolean }) => {
    const qs = new URLSearchParams();
    if (params?.plan_id) qs.set('plan_id', params.plan_id);
    if (params?.workspace_id) qs.set('workspace_id', params.workspace_id);
    if (params?.env_id) qs.set('env_id', params.env_id);
    if (params?.include_resolved === false) qs.set('include_resolved', '0');
    const q = qs.toString();
    return req<TaskCheckpoint[]>(`/api/tasks/checkpoints${q ? `?${q}` : ''}`);
  },
  appendCheckpoint: (body: Partial<TaskCheckpoint>) =>
    req<TaskCheckpoint>('/api/tasks/checkpoints', { method: 'POST', body: JSON.stringify(body) }),
  updateCheckpointStatus: (cid: string, status: 'open' | 'resolved') =>
    req<{ ok: boolean }>(`/api/tasks/checkpoints/${encodeURIComponent(cid)}`, {
      method: 'PATCH',
      body: JSON.stringify({ status }),
    }),
  deleteCheckpoint: (cid: string) =>
    req<{ deleted: boolean }>(`/api/tasks/checkpoints/${encodeURIComponent(cid)}`, { method: 'DELETE' }),
};

export interface ClientMCPServer {
  name: string;
  transport: 'stdio' | 'http';
  url?: string;
  command?: string;
  args?: string[];
  env_keys?: string[];
  header_keys?: string[];
  disabled: boolean;
  is_devgent: boolean;
  already_in_gateway: boolean;
}

export interface ClientSkillItem {
  name: string;
  path: string;
  description?: string;
  is_devgent: boolean;
}

export interface ClientInventory {
  client_id: string;
  client_name: string;
  format: string;
  config_path: string;
  skill_dir?: string;
  mcp_servers: ClientMCPServer[];
  skills: ClientSkillItem[];
}

export interface AuditStorageStats {
  total_rows: number;
  rows_with_payload: number;
  payload_bytes: number;
  db_bytes: number;
  oldest_ts?: string;
}

export interface IDERuleTargetStatus {
  id: string;
  label: string;
  rel_path: string;
  exists: boolean;
  managed_by_devgent: boolean;
  updated_at?: string;
}

export interface RulesSyncStatus {
  workspace_path: string;
  targets: IDERuleTargetStatus[];
  preview_markdown: string;
}

export type ActionGate = 'allow' | 'ask' | 'deny' | '';

export interface GuardrailSpec {
  data_mutate?: ActionGate;
  process_lifecycle?: ActionGate;
  host_exec?: ActionGate;
  fs_write?: ActionGate;
  traffic_replay?: ActionGate;
  query_timeout_ms?: number;
  max_rows?: number;
  force_ro_tx?: boolean;
  log_tail_only?: boolean;
  log_max_lines?: number;
}

export interface PolicyUIMeta {
  color: string;
  icon: string;
  banner: boolean;
  badge?: string;
}

export interface PolicyProfile {
  id: string;
  name: string;
  description: string;
  is_builtin: boolean;
  spec: GuardrailSpec;
  ui_meta: PolicyUIMeta;
  created_at: string;
}

export interface ToolchainRecord {
  id: string;
  alias: string;
  kind: 'conda' | 'venv' | 'jdk' | 'node' | 'go' | 'custom' | string;
  version: string;
  home_dir: string;
  bin_dir: string;
  extra_env: Record<string, string>;
  source: 'auto' | 'manual' | string;
  note: string;
  created_at: string;
}

export interface MountConfig {
  database_override?: string;
  schema_override?: string;
  redis_db_override?: number;
  key_prefix?: string;
  index_override?: string;
  work_dir?: string;
  log_paths?: string[];
  containers?: string[];
  port_override?: number;
  base_url?: string;
  branch_override?: string;
  verify_cmd?: string;
  health_url?: string;
}

export interface EnvironmentMount {
  id: string;
  env_id: string;
  slot_kind: 'code_repo' | 'datastore' | 'workload' | 'toolchain' | 'env_group';
  slot_key: string;
  target_type: 'workspace' | 'database' | 'redis' | 'search' | 'ssh' | 'local_service' | 'toolchain' | 'env_vault';
  target_id: string;
  is_default: boolean;
  config: MountConfig;
  policy_override: GuardrailSpec;
  enabled: boolean;
  note: string;
  created_at: string;
  inherited: boolean;
  inherited_from_env_id?: string;
  inherited_from_slug?: string;
  inherited_from_name?: string;
  overrides_parent: boolean;
  parent_env_slug?: string;
  target_alias?: string;
  target_kind?: string;
  target_endpoint?: string;
  target_writable: boolean;
  target_missing?: boolean;
  pool_locked?: boolean;
  access_mode?: string;
  effective_guardrail: GuardrailSpec;
  guardrail_summary?: string[];
}

export interface ResolvedEnvironment {
  id: string;
  workspace_id: string;
  slug: string;
  name: string;
  base_env_id: string;
  base_env_slug?: string;
  base_env_name?: string;
  inheritance_chain?: string[];
  policy_profile_id: string;
  policy_override: GuardrailSpec;
  policy_profile: PolicyProfile;
  effective_policy: GuardrailSpec;
  guardrail_summary: string[];
  is_active: boolean;
  sort_order: number;
  note: string;
  created_at: string;
  read_only_locked?: boolean;
  verify_cmd?: string;
  health_url?: string;
  is_branch?: boolean;
  mounts: EnvironmentMount[];
  own_mount_count: number;
  inherited_mount_count: number;
}

export interface CloneEnvironmentParams {
  slug: string;
  name: string;
  mode: 'snapshot' | 'inherit';
  policy_profile_id?: string;
  copy_env_vars: boolean;
  activate: boolean;
  note?: string;
}

export interface PolicyDiffItem {
  field: string;
  value_a: string;
  value_b: string;
}

export interface MountDiffItem {
  slot_kind: string;
  slot_key: string;
  status: 'identical' | 'changed' | 'only_in_a' | 'only_in_b';
  differences?: string[];
  mount_a?: EnvironmentMount;
  mount_b?: EnvironmentMount;
}

export interface EnvVarKeyDiff {
  key: string;
  status: 'both_set' | 'only_in_a' | 'only_in_b' | 'missing_value';
  in_a: boolean;
  in_b: boolean;
  secret_a?: boolean;
  secret_b?: boolean;
}

export interface EnvironmentSummaryLite {
  id: string;
  slug: string;
  name: string;
  base_env_slug?: string;
  policy_name: string;
  ui_meta: PolicyUIMeta;
  effective_policy: GuardrailSpec;
  mount_count: number;
}

export interface EnvironmentComparison {
  env_a: EnvironmentSummaryLite;
  env_b: EnvironmentSummaryLite;
  policy_diffs: PolicyDiffItem[];
  mount_diffs: MountDiffItem[];
  env_key_diffs: EnvVarKeyDiff[];
}


export interface MountHealthItem {
  mount_id: string;
  slot_kind: string;
  slot_key: string;
  target_type: string;
  target_alias: string;
  status: 'ok' | 'warn' | 'error';
  latency_ms: number;
  detail: string;
}

export interface EnvironmentHealthReport {
  env_id: string;
  env_slug: string;
  ready_count: number;
  total_count: number;
  checked_at: string;
  items: MountHealthItem[];
}

export interface BranchEnvironmentParams {
  slug: string;
  name: string;
  branch?: string;
  isolate_ports: boolean;
  isolate_prefix: boolean;
  copy_env_vars: boolean;
  activate: boolean;
  note?: string;
}

export interface EnvironmentVerifyResult {
  env_id: string;
  env_slug: string;
  ok: boolean;
  command?: string;
  exit_code?: number;
  output?: string;
  health_status?: number;
  health_error?: string;
  duration_ms: number;
}

export interface EnvReferenceToken {
  slot_key: string;
  target_alias: string;
  target_type: string;
  token: string;
  preview_value: string;
}

export interface TaskCheckpoint {
  id: string;
  plan_id: string;
  workspace_id: string;
  env_id: string;
  env_name?: string;
  env_slug?: string;
  branch: string;
  title: string;
  status: 'open' | 'resolved';
  summary: string;
  author_agent: string;
  files: string[];
  verify_status: '' | 'passed' | 'failed';
  updated_at: string;
  created_at: string;
}

export interface TaskRecord {
  id: string;
  workspace_id: string;
  repo_ids: string[];
  repo_names?: string[];
  env_id: string;
  env_name?: string;
  env_slug?: string;
  title: string;
  branch: string;
  status: 'draft' | 'approved' | 'in_progress' | 'completed';
  priority: 'low' | 'medium' | 'high';
  goal: string;
  design_md: string;
  target_files: string[];
  steps: PlanStep[];
  acceptance_md: string;
  author: string;
  handoff_count: number;
  handoffs?: TaskCheckpoint[];
  updated_at: string;
  created_at: string;
}

export type ModuleID = 'core' | 'memory' | 'code' | 'workflow' | 'runtime' | 'data' | 'ops';

export interface ModuleMeta {
  id: ModuleID;
  name: string;
  description: string;
  required?: boolean;
  requires?: ModuleID[];
  tabs: string[];
  mcp_domains: string[];
  enabled: boolean;
}

export interface ModuleProfile {
  id: string;
  name: string;
  tagline: string;
  description: string;
  modules: ModuleID[];
}

export interface ModulesSnapshot {
  profile: string;
  enabled: ModuleID[];
  disabled: ModuleID[];
  modules: ModuleMeta[];
  profiles: ModuleProfile[];
  configured: boolean;
  needs_onboarding: boolean;
  exposure?: MCPExposureSummary;
}

export interface MemorySyncReport {
  scanned_files: number;
  updated_files: number;
  skipped_files: number;
  failed_files?: number;
  errors?: string[];
  new_turns: number;
  by_client: Record<string, number>;
  duration_ms: number;
  last_synced_at: string;
  collector_count: number;
}

export interface MemoryExportResult {
  target: 'codex' | 'claude_code' | string;
  target_name: string;
  session_id: string;
  file_path: string;
  work_dir: string;
  exported_turns: number;
  total_turns: number;
  est_tokens: number;
  resume_command: string;
}

export interface MemorySourceStatus {
  id: string;
  name: string;
  driver: 'jsonl' | 'json' | 'sqlite' | 'markdown' | string;
  roots: string[];
  detected: boolean;
  files_found: number;
  session_count: number;
}

export interface MemoryStats {
  total_sessions: number;
  total_messages: number;
  confirmed_count: number;
  proposed_count: number;
  by_client: Record<string, number>;
  sources?: MemorySourceStatus[];
  last_sync?: MemorySyncReport;
}

export interface MemorySession {
  id: string;
  client: string;
  external_id: string;
  workspace_id: string;
  work_dir: string;
  title: string;
  msg_count: number;
  starred: boolean;
  preview?: string;
  updated_at: string;
}

export interface MemoryMessage {
  id: number;
  session_id: string;
  msg_index: number;
  role: 'user' | 'assistant' | string;
  content: string;
  ts: string;
}

export interface MemorySearchHit {
  session_id: string;
  session_title: string;
  client: string;
  workspace_id: string;
  work_dir: string;
  msg_index: number;
  role: string;
  snippet: string;
  ts: string;
  anchor: string;
}

export interface MemoryEntry {
  id: string;
  workspace_id: string;
  scope: 'project' | 'global';
  kind: 'decision' | 'fact' | 'rule' | 'open_question';
  status: 'proposed' | 'confirmed' | 'to_verify' | 'superseded';
  title: string;
  content: string;
  source_session: string;
  source_msg_idx: number;
  superseded_by: string;
  updated_at: string;
  created_at: string;
}

export interface MemoryHandoffDraft {
  session_id: string;
  session_title: string;
  client: string;
  workspace_id: string;
  work_dir: string;
  range: string;
  turn_count: number;
  memories?: MemoryEntry[];
  markdown: string;
  est_tokens: number;
}
