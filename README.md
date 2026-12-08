<div align="center">

<img src="./docs/assets/logo.svg" width="88" height="88" alt="Devgent Box Logo" />

# Devgent Box

### The Local Tool Infrastructure for AI Coding Agents — Built for Minimal Token Overhead

**Single-binary local engineering control plane & MCP gateway** unifying **Tree-sitter CodeGraph**, **PostgreSQL / MySQL / SQLite / Redis**, **Elasticsearch / Solr**, **SSH / Docker**, **Project Plans & Handoffs**, **Custom HTTP/CLI Tools**, and an **AES-256-GCM Local Vault** behind one token-lean Streamable HTTP MCP gateway.

[![License: MIT](https://img.shields.io/badge/License-MIT-10b981?style=flat-square)](./LICENSE)
[![Platform](https://img.shields.io/badge/Platform-Linux%20%7C%20macOS%20%7C%20Windows-3b82f6?style=flat-square)](#-quick-start)
[![Zero-CGO](https://img.shields.io/badge/Go-Zero--CGO%20Single%20Binary-00ADD8?style=flat-square)](#-architecture)
[![MCP](https://img.shields.io/badge/Protocol-MCP%20Streamable%20HTTP-8b5cf6?style=flat-square)](#-mcp-exposure-modes)

**English** · [简体中文](./README.zh-CN.md)

[Quick Start](#-quick-start) · [Token Benchmarks](#-real-world-token-benchmarks) · [Core Features](#-core-features) · [Security](#-security--privacy) · [Architecture](#-architecture)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/hero-dark.webp" />
  <source media="(prefers-color-scheme: light)" srcset="./docs/assets/hero-light.webp" />
  <img src="./docs/assets/hero-dark.webp" alt="Devgent Box Console — 12-Week Token Heatmap & Tool Observability" width="100%" />
</picture>

</div>

---

## Why Devgent Box?

When you connect **Claude Code, Cursor, Antigravity, Codex, Windsurf, or Pi** to separate MCP servers for every database, search cluster, SSH box, and internal tool:

- **Schema tax explodes**: 4 Postgres MCPs + 2 SSH MCPs + IDE MCPs easily burn **25,000–50,000 tokens** on every single turn before you even ask a question.
- **Oversized results blow up context**: A single `SELECT * LIMIT 300` dumps **200 KB+** of redundant row JSON into the prompt.
- **Credentials scatter everywhere**: Database passwords, API tokens, and SSH keys end up duplicated in plaintext across `~/.claude.json`, `~/.cursor/mcp.json`, and project `.env` files.
- **Context breaks across Agents**: Switching from Cursor to Claude Code loses your active plan, database defaults, and coding rules.

**Devgent Box replaces a dozen noisy MCP servers with one local encrypted gateway** — no root CA certificate, no MITM proxy, no IDE binary patches, and zero runtime dependencies.

```text
Claude Code ┐
Cursor      │                                       ┌──► Tree-sitter CodeGraph + FTS5 + Git/SVN
Antigravity ├──► Devgent Box (127.0.0.1:7420/mcp) ──┼──► PostgreSQL / MySQL / SQLite / Redis (Read/Write Toggle)
Codex       │     • Domain Aggregation + Folding    ├──► Elasticsearch / Apache Solr
Pi / Others ┘     • AES-256-GCM Local Vault         ├──► SSH Metrics / Docker Logs / Sandboxed SFTP
                  • 12-Week Token Heatmap & Audit   └──► Custom HTTP/CLI Tools & Upstream MCP Pool
```

---

## Live Console Tour

<div align="center">
  <img src="./docs/assets/demo.gif" alt="Devgent Box Interactive Console Tour" width="96%" />
</div>

---

## Real-World Token Benchmarks

Measured head-to-head against standalone dedicated MCP servers on the same PostgreSQL database and a 2,530-file Python/TS repository:

| Scenario | Traditional Setup | **Devgent Box** | Token / Size Savings |
| :--- | :--- | :--- | :---: |
| **Resident Tool Schemas** (DB + ES + SSH + Git + Code + Custom) | 4× `postgres-mcp` (`25,608 tok`) + `ssh` (`2,920 tok`) + others | **11 domain tools (`2,846 tok`)** in `compact` mode | **~89% less schema tax** |
| **SQL Query (`SELECT * LIMIT 300`)** | `postgres-mcp`: `201.5 KB` raw row objects | Columnar compact `69.2 KB` → **auto-folded `1.2 KB` preview** + `result_slice(columns=...)` | **~90%–99% saved** |
| **Symbol Lookup (`ChatRecord` in 2,530 files)** | `grep -rn`: 637 lines / `81.6 KB` | `code_search` (Tree-sitter + FTS5): 8 ranked hits / **`1.15 KB`** | **~70× smaller** |
| **Repo & Asset Discovery** | 5–8 shell commands + asking user for DB/SSH aliases | Single `project_context(cwd)` call (**`1.5 KB`**) | **1 call vs 6+ calls** |

---

## Core Features

### 1. Multi-Agent Control Plane & One-Click MCP Adoption
Auto-detects **11+ local coding agents** (Claude Code, Antigravity, Cursor, Codex, Windsurf, Gemini CLI, Pi, VS Code, etc.), injects scoped Streamable HTTP MCP configs, and syncs a **dynamic bilingual `SKILL.md`** populated with your active DB/ES/SSH aliases and custom tool triggers.

- **4 Exposure Modes**: `compact` (Domain Aggregator — recommended), `adaptive` (asset-pruned atomic tools), `router` (5-tool ultra-lean mode), and `full`.
- **Client Asset Inventory**: Inspect every MCP server and Skill installed inside each local client, toggle them on/off, or **one-click adopt third-party MCPs** into Devgent Box's persistent connection pool & Vault.

<div align="center">
  <img src="./docs/assets/agent-access.webp" alt="Agent Access & MCP Exposure Modes" width="96%" />
  <br /><br />
  <img src="./docs/assets/client-inventory.webp" alt="Client MCP & Skills Asset Inventory with One-Click Gateway Adoption" width="96%" />
</div>

### 2. Pure-Go Tree-sitter CodeGraph & Cross-IDE Rules Sync
Zero-CGO multi-language AST indexing (Go, TypeScript/JS, Python, Java, Rust, Vue, etc.) stored in an isolated WAL SQLite database (`codegraph.db`) with PageRank hub ranking, caller blast-radius lookup, and structured Split/Unified Git diffs.

- **Unified Cross-IDE Rules Sync**: Maintain project coding rules once and non-destructively sync to `AGENTS.md`, `CLAUDE.md`, `.cursor/rules/devgent-box.mdc`, and `.windsurfrules` via `<!-- devgent-box:start/end -->` markers — never overwriting hand-written sections.
- **Cross-Agent Plans & Handoffs**: Structured `project_plan` step tracking (surfaced in the floating **Live Activity HUD**) and branch-scoped `project_handoff` scratchpads.

<div align="center">
  <img src="./docs/assets/codegraph.webp" alt="Tree-sitter CodeGraph Module Topology & AST Symbols" width="96%" />
  <br /><br />
  <img src="./docs/assets/rules-sync.webp" alt="Unified Cross-IDE Project Rules Sync" width="96%" />
</div>

### 3. Databases, Redis, Elasticsearch/Solr, SSH & Safe Write Controls
- **Uniform Read/Write Toggle**: Every database defaults to **strictly read-only** (`SET LOCAL statement_timeout`, auto `LIMIT`, sensitive column masking). Enable **`Allow Writes`** per database whenever needed to unlock `db_execute` — guarded by single-statement validation (blocking `DROP DATABASE`, `TRUNCATE`, and `UPDATE`/`DELETE` without `WHERE`) plus native MCP `annotations` (`destructiveHint: true`) so clients confirm before executing writes.
- **Smart Payload Folding + `result_slice`**: Oversized tables fold into a lean `columns + 5 sample rows` preview; Agents inspect exact rows with `result_slice(chunk_id, grep=..., columns="id,path", offset=0, limit=20)` under a strict byte budget.
- **SSH / Docker Operations**: Multi-hop jump-host dialing, `~/.ssh/config` one-click import, live zero-agent CPU/Memory/Disk/Port metrics, Docker container logs, Web PTY terminal, and sandboxed SFTP with sensitive-file blocklists.

<div align="center">
  <img src="./docs/assets/databases.webp" alt="Database SQL Console with Live Tables, Query Results & Column Masking" width="96%" />
  <br /><br />
  <img src="./docs/assets/db-config-modal.webp" alt="Centered Database Config Modal with Connection String Parser & Write Toggle" width="96%" />
  <br /><br />
  <img src="./docs/assets/servers.webp" alt="SSH Server Configuration Modal with Jump Host & File Sandbox" width="96%" />
</div>

### 4. Declarative Custom Tools, Upstream MCP Pool & Playground
Wrap internal REST APIs or local scripts (Jira, ZenTao, CI triggers, internal admin queries) into native MCP tools in 30 seconds — with Vault-encrypted headers/env vars that are **never exposed to the LLM**, plus an interactive **Tool Playground** and persistent **Stdio / HTTP Upstream MCP Connection Pool** (with 5-minute idle TTL reclamation).

<div align="center">
  <img src="./docs/assets/extensions.webp" alt="Declarative Custom HTTP/CLI Tools & Playground" width="96%" />
</div>

### 5. 12-Week Token Heatmap, Payload Previews & Tiered SQLite Retention
- **3-View Observability**: 12-week calendar heatmap, Tool × Time matrix, Agent × Tool matrix, and sortable Token billing table with proxy unwrapping (`hub_call_tool` / `db` / `ops` / `repo` all attributed to real sub-actions).
- **Redacted Previews + Tiered Compaction**: Stores redacted argument previews (`≤1 KB`) and response head previews (`≤2 KB`) for instant debugging, with automatic rolling compaction and one-click **`Clear Payloads & VACUUM`** (preserves 100% of historical metadata & heatmaps while returning disk space via `VACUUM` + `wal_checkpoint(TRUNCATE)`).

---

## Quick Start

### Option 1: Download Prebuilt Single Binary (Recommended)

Download the latest binary for your platform from [GitHub Releases](../../releases/latest) — **no Go, Node.js, or Python runtime required**:

```bash
# Linux / macOS
chmod +x devgent-box-*
./devgent-box-* serve

# Optional: register a repository on first launch
./devgent-box-* serve --repo /path/to/your/project
```

Open **`http://127.0.0.1:7420`** in your browser, go to **Access (接入)**, and click **Link (一键接入)** on your coding agents.

### Option 2: Build from Source

Requires Go 1.24+ and pnpm 9+:

```bash
git clone https://github.com/BuggerWang/devgent-box.git
cd devgent-box

# Build embedded Web UI + single zero-CGO binary
make build

# Start gateway & Web console
./bin/devgent-box serve
```

Cross-compile all 4 platforms (`linux/amd64`, `darwin/arm64`, `darwin/amd64`, `windows/amd64`):

```bash
./scripts/build-release.sh
```

---

## MCP Exposure Modes

| Mode | Exposed Tools | Best For |
| :--- | :---: | :--- |
| **`compact` (Recommended)** | ~10–12 (`db`, `search`, `ops`, `repo` + CodeGraph/Plan + all custom tools) | Best balance of proactive discovery & minimal schema tokens |
| **`adaptive`** | Asset-pruned atomic tools | Clients that prefer flat atomic tool schemas |
| **`router`** | Constant 5 tools (`hub_search_tools` / `hub_call_tool`) | Extreme token austerity on small-context models |
| **`full`** | All tools | Debugging or custom MCP clients |

---

## Security & Privacy

- **Local-First & Loopback-Only**: Listens on `127.0.0.1:7420` by default; no telemetry, no cloud sync, no root CA certificate.
- **AES-256-GCM + Argon2id Vault**: Database passwords, SSH private keys, API headers, and `.env` secrets are encrypted at rest and never returned to Agents.
- **Defense-in-Depth Guardrails**:
  - SQL: Default read-only + server-side `statement_timeout` + auto `LIMIT` + sensitive column masking + write SQL static AST/regex guardrails.
  - SSH: Read-only allowlisted diagnostics by default (`;`, `&&`, `||`, `>`, `$(...)` blocked), SFTP symlink escape checks, and sensitive file blocklist (`.env`, `id_rsa`, `.pem`, `/etc/shadow`).
  - MCP Native Annotations: Dynamic `readOnlyHint` / `destructiveHint` aligned with actual database write switches and token scopes.

---

## Architecture

```text
cmd/loreline-hub/         Single-binary CLI entrypoint (serve / run / doctor / version)
internal/
  vault/                  Argon2id + AES-256-GCM local credential vault
  store/                  Pure-Go SQLite (modernc.org/sqlite, WAL mode) & tiered audit compaction
  policy/                 Static SQL / Redis / SSH / path safety guardrails & token scopes
  agentlink/              11+ local client detector, config patcher, Skill sync & asset inventory
  engine/codegraph/       Pure-Go Tree-sitter multi-language AST + FTS5 + PageRank (codegraph.db)
  engine/scm/             Git & SVN history, structured diffs, co-change & revert analysis
  engine/envvault/        .env parser, diff, AI-safe schema & in-memory runner
  connectors/db/          PG / MySQL / SQLite / Redis drivers + SSH tunnel + L1/L2 metadata cache
  connectors/search/      Elasticsearch & Apache Solr read-only connectors
  connectors/ssh/         SSH jump-chain dialer, live metrics, Docker & sandboxed SFTP
  connectors/ext/         Declarative HTTP/CLI tool runner & pooled Stdio/HTTP upstream MCP client
  mcp/                    Streamable HTTP MCP server, domain aggregators, folding & prompts
  api/                    REST API, SSE event stream, WebSocket PTY & embedded SPA
web/                      Embedded React 19 + TypeScript + Tailwind CSS v4 console
```

---

## License

Distributed under the **MIT License**. See [LICENSE](./LICENSE) for details.
