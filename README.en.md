<div align="center">

<img src="./docs/assets/logo.svg" width="80" height="80" alt="Devgent Box" />

<h1>Devgent Box</h1>

<p><strong>An all-in-one local engineering control plane for the AI coding era.</strong><br/>
One zero-dependency static binary unifying <strong>CodeGraph · Multi-Environments &amp; Read-Only Locks · Cross-Agent Tasks &amp; Handoffs · Mainstream Databases / Search / SSH</strong> and a <strong>Lossless-First Token Engine</strong>—making Claude Code, Cursor, Antigravity, and Codex faster, leaner, and more accurate.</p>

<p>
  <a href="https://github.com/BuggerWang/devgent-box/releases"><img src="https://img.shields.io/github/v/release/BuggerWang/devgent-box?style=flat-square&logo=github&logoColor=white&labelColor=1e232a&color=10b981" alt="Release" /></a>
  <a href="https://github.com/BuggerWang/devgent-box/stargazers"><img src="https://img.shields.io/github/stars/BuggerWang/devgent-box?style=flat-square&logo=github&logoColor=white&labelColor=1e232a&color=f59e0b" alt="Stars" /></a>
  <a href="#quick-start"><img src="https://img.shields.io/badge/Platform-macOS%20%C2%B7%20Linux%20%C2%B7%20Windows-2563eb?style=flat-square&labelColor=1e232a" alt="macOS · Linux · Windows" /></a>
  <img src="https://img.shields.io/badge/MCP-Streamable%20HTTP-6366f1?style=flat-square&labelColor=1e232a" alt="MCP Streamable HTTP" />
  <img src="https://img.shields.io/badge/Go%20%2B%20React-Single%20Binary-0284c7?style=flat-square&logo=go&logoColor=white&labelColor=1e232a" alt="Go + React Single Binary" />
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&labelColor=1e232a" alt="MIT License" /></a>
</p>

<table>
  <tbody>
    <tr>
      <td align="center"><strong>~89% Less Schema Tokens</strong><br/><sub>Adaptive Pruning + Domain Aggregation</sub></td>
      <td align="center"><strong>60%–99% Smaller Payloads</strong><br/><sub>304 Short-Circuit + TOON v4 + Slicing</sub></td>
      <td align="center"><strong>~7ms Search on 5K Files</strong><br/><sub>Pure-Go Tree-sitter + SHA-256 Incremental</sub></td>
      <td align="center"><strong>Single Static Binary</strong><br/><sub>100% Local Loopback + AES-256 Vault</sub></td>
    </tr>
  </tbody>
</table>

<p>
  <a href="#quick-start"><strong>Quick Start</strong></a> ·
  <a href="#core-capabilities"><strong>Core Capabilities</strong></a> ·
  <a href="#benchmarks"><strong>Benchmarks</strong></a> ·
  <a href="#interface-preview"><strong>Interface</strong></a> ·
  <a href="#security--privacy"><strong>Security</strong></a> ·
  <a href="./README.md"><strong>简体中文</strong></a>
</p>

<br />

<img src="./docs/assets/demo.gif" alt="Devgent Box Live Console — Optical Flow, Token Heatmap, Database Masking, CodeGraph & Multi-Client Control" width="100%" />

</div>

---

## Why Devgent Box?

When you work across **Claude Code, Cursor, Antigravity, Codex, Windsurf, and Pi**, wiring separate standalone MCP servers for every database, SSH box, search cluster, and internal tool breaks down fast:

| Pain Point | Ad-Hoc MCPs & Raw CLI | **Devgent Box** |
| :--- | :--- | :--- |
| **Token Bloat & Slow Turns** | Multiple `postgres-mcp` + SSH + ES instances burn 25K+ schema tokens every turn; large SQL dumps 200KB JSON into context | **Lossless-First Wire Pipeline** (`304 ETag` → `TOON v4` → `result_slice`) + adaptive MCP exposure pruning |
| **Blind Full-Repo Grepping** | Text grep dumps hundreds of noisy lines; editing high-centrality files misses upstream callers & tests | **Pure-Go Tree-sitter CodeGraph**: SHA-256 cross-branch incremental indexing, multi-hop impact, DB table↔code reverse lookup, budgeted `code_context_pack` |
| **Environment Drift & Prod Risk** | Plaintext credentials scattered across IDE configs; agents mix up dev/prod connections | **Global Environments & Read-Only Locks**: bundle repos, datastores, services & vars into switchable environments with one-click read-only freeze and port-isolated branch envs |
| **Context Amnesia Across Agents** | Switching agents or starting a fresh session wipes root-cause findings, task progress, and verification proof | **Unified Task & Handoff Hub (`task_hub`)**: binds tasks to environments & target files, runs environment `verify` checks, and persists structured handoff timelines |

```text
Claude Code ┐                                           ┌──► CodeGraph (Pure-Go Tree-sitter · SHA-256 Incremental · Code/MD Preview)
Cursor      │                                           ├──► Global Environments (Multi-Repo · Read-Only Lock · Branch Isolation · Verify)
Antigravity ├──► Devgent Box (127.0.0.1:7420/mcp) ──────┼──► Unified Task Hub (Steps · Cross-Agent Handoffs · Click-to-Preview Files)
Codex       │     • Wire Pipeline: 304 → TOON v4 → Slice ├──► Mainstream Databases (PG/MySQL/CK/MSSQL/Oracle/Mongo/SQLite/Redis...)
Pi / Others ┘     • Domain Aggregation + Dynamic Skills ├──► Full-Text Search (Elasticsearch / OpenSearch / Apache Solr)
                  • Argon2id + AES-256-GCM Local Vault  └──► SSH Bastions / Docker / SFTP / Web PTY & Custom/Upstream MCP Pool
```

---

## Core Capabilities

### 1. Lossless-First Token Engine
- **Upfront Schema Pruning**: Switch seamlessly between `compact` (recommended domain aggregation), `adaptive` (asset-aware pruning), `router` (ultra-lean routing), and `full`, with automatic dynamic `SKILL.md` synchronization to local clients.
- **Outbound Wire Pipeline** ([wire_pipeline.go](./internal/mcp/wire_pipeline.go)):
  1. **Stage 1 · Session `304` Short-Circuit**: `if_none_match` fingerprint check returns `UNCHANGED rev=xxx` when state has not changed (~100% savings).
  2. **Stage 2 · TOON v4 Lossless Encoding**: Structurally compresses medium JSON payloads with zero field loss and no extra round-trip.
  3. **Stage 3 · Post-TOON Precision Slicing**: Only payloads still exceeding 12 KB after TOON fold into head+tail samples with a `chunk_id` for exact column/line retrieval via `result_slice`.

### 2. Pure-Go CodeGraph & 3-Pane IDE Studio
- **SHA-256 Cross-Branch Incremental Indexing**: Switching Git branches re-parses only files whose content hash changed.
- **Built for AI Agents**: `code_context_pack(cwd, query, token_budget)` packs ranked line ranges in one call; `code_graph` provides multi-hop impact (blending AST callers, Git co-changes, and tests), call-path tracing, DB table↔code linkage, and constraint drift checks.
- **Built for Humans**: 3-pane workspace with compact directory explorer, **multi-language syntax-highlighted code preview & GFM Markdown renderer**, clickable AST symbol outline with smooth line jump, module architecture graph, and one-click local VS Code launch.

### 3. Global Environments & Closed-Loop Verification (`env_context` / `env_service`)
- **Full-Stack Environment Blueprints**: Group multiple repositories, databases, Redis, ES/Solr, SSH hosts, local services, host runtimes (auto-scanned Go/Node/Python/Java/Rust/Conda), and encrypted `.env` groups.
- **Session Auto-Routing**: Once an agent runs `env_context(action="use", env|task_id)`, all subsequent `db`, `search`, `ops`, and `env_service` calls auto-route defaults and obey environment read-only locks.
- **Branch Isolation & Verification**: Fork branch environments with automatic port/prefix offsets, reference dynamic placeholders (`${{primary-db.url}}`), tail local service logs, and execute `env_service(action="verify")` smoke checks.

### 4. Cross-Agent Tasks & Handoff Timeline (`task_hub`)
- **Seamless Human Workflow**: Create a task directly from CodeGraph Impact or Context Pack with affected files pre-populated; click any task or checkpoint file to open it straight in the syntax-highlighted code viewer; run environment verification from the task header and append pass/fail proof as a checkpoint.
- **Zero Cold-Start Agent Handoffs**: `project_context(cwd)` bootstraps `active_environment`, `active_tasks` (including `next_step`), and bound defaults in a single call.

### 5. Unified Data, Search, Ops & Extension Pool
- **Mainstream Databases (Pure-Go Drivers)**: Built-in support for PostgreSQL, MySQL, ClickHouse, SQL Server, Oracle, MongoDB, SQLite, Redis, and more—with connection-string parsing, SSH tunnels, L1/L2 schema caching, automatic sensitive-column masking, and transactional `statements[]` execution.
- **Search & Remote Ops**: Read-only Elasticsearch / OpenSearch / Apache Solr queries; multi-hop SSH with `~/.ssh/config` import, Docker logs, WebSocket PTY terminal, and sandboxed SFTP.
- **Custom Tools & Upstream MCP Pool**: Declaratively wrap internal HTTP/CLI endpoints (e.g., Jira/ZenTao) with vault-encrypted headers—zero glue code—or absorb third-party STDIO/HTTP MCPs into a persistent process pool with full token observability.

---

## Quick Start

<table>
<tr>
<td width="50%" valign="top">

### Prebuilt Single Binary (Recommended)

No Go, Node.js, or Python runtime required. Download the binary for **Linux / macOS / Windows** from [Releases](../../releases/latest):

```bash
chmod +x devgent-box-*
./devgent-box-* serve
```

Open **`http://127.0.0.1:7420`** → **Access** → click **One-Click Connect** for your AI client.

</td>
<td width="50%" valign="top">

### Build from Source

Requires Go 1.24+ and pnpm 9+:

```bash
git clone https://github.com/BuggerWang/devgent-box.git
cd devgent-box
make build
./bin/devgent-box serve
```

Silent Windows GUI-subsystem build: `make build-win`

</td>
</tr>
</table>

---

## Benchmarks

Measured against standalone MCP servers on the same PostgreSQL instance and a 2,530-file Python/TypeScript repository:

| Scenario | Standalone MCPs / CLI | **Devgent Box** | Savings |
| :--- | :--- | :--- | :---: |
| **Always-On Schema Overhead** | 4× `postgres-mcp` (`25,608 tok`) + `ssh` (`2,920 tok`) | `compact` mode: **11–13 tools / `~2.8K–3.7K tok`** | **~85%–89% fewer schema tokens** |
| **300-Row SQL Query** | `postgres-mcp` returns `201.5 KB` row objects | TOON lossless / `1.2 KB` folded sample + `result_slice` | **~60%–99% payload reduction** |
| **Repo-Wide Symbol Lookup** | `grep -rn` returns 637 lines / `81.6 KB` | `code_search` / `code_context_pack` (5K-file P95 **`~7.0 ms`**): **`1.15 KB`** | **~70× smaller** |
| **Repo & Env Bootstrap** | 5–8 shell commands + manual prompts | Single `project_context(cwd)` call | **1 call vs 6+ calls** |

---

## Interface Preview

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>1. Multi-Client Connect &amp; Flexible Exposure Modes</strong><br/>
      <sub>Auto-detects major local AI clients, switches <code>compact</code> / <code>adaptive</code> / <code>router</code> / <code>full</code>, and syncs dynamic <code>SKILL.md</code>.</sub><br/><br/>
      <img src="./docs/assets/agent-access.webp" alt="Agent Access & Exposure Modes" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>2. Client Inventory &amp; Upstream MCP Absorption</strong><br/>
      <sub>Toggle installed MCPs &amp; Skills across clients, or absorb third-party MCPs into the pooled gateway.</sub><br/><br/>
      <img src="./docs/assets/client-inventory.webp" alt="Client Inventory" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>3. Database Console, Masking &amp; Guarded Writes</strong><br/>
      <sub>L1/L2 schema cache, live SQL query, automatic column masking, per-DB write toggle, and result slicing.</sub><br/><br/>
      <img src="./docs/assets/databases.webp" alt="Database Console" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>4. Tree-sitter CodeGraph, Code Preview &amp; Context Pack</strong><br/>
      <sub>Dedicated WAL <code>codegraph.db</code> with 3-pane syntax-highlighted preview, Markdown rendering, symbol jump, impact analysis &amp; context packing.</sub><br/><br/>
      <img src="./docs/assets/codegraph.webp" alt="Tree-sitter CodeGraph" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>5. Global Environments &amp; Read-Only Locks</strong><br/>
      <sub>Orchestrate multi-repo workspaces, datastores, local services &amp; encrypted vars with one-click read-only freeze and branch isolation.</sub><br/><br/>
      <img src="./docs/assets/environments.webp" alt="Global Environments" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>6. Cross-Agent Tasks &amp; Handoff Timeline</strong><br/>
      <sub>Bind tasks to environments &amp; target files with click-to-preview code jumps and structured checkpoints across Claude Code, Cursor &amp; Codex.</sub><br/><br/>
      <img src="./docs/assets/tasks.webp" alt="Cross-Agent Tasks & Handoff Timeline" width="100%" />
    </td>
  </tr>
</table>

---

## Security & Privacy

- **100% Local Loopback · Zero Telemetry**: Binds `127.0.0.1:7420` by default—no cloud relay, no telemetry, no system root CA.
- **Argon2id + AES-256-GCM Vault**: Database passwords, SSH keys, custom API headers, and `.env` secrets are encrypted at rest and never exposed to LLMs.
- **Orthogonal Policy Engine & Read-Only Locks**: Environment-level read-only locks freeze writes across all mounted datastores, SSH hosts, and services; SQL guardrails enforce timeouts, `LIMIT`, sensitive-column masking, and destructive-statement blocking; SSH/SFTP enforces command whitelists, `allowedRoots` sandboxing, and symlink escape protection.

---

## Feedback & License

Devgent Box is under active development. Issues, feature requests, and PRs are always welcome via [GitHub Issues](https://github.com/BuggerWang/devgent-box/issues).

MIT License — see [LICENSE](./LICENSE).
