<div align="center">

<img src="./docs/assets/logo.svg" width="80" height="80" alt="Devgent Box" />

<h1>Devgent Box</h1>

<p><strong>The local tool infrastructure for AI coding agents.</strong><br/>
Unify CodeGraph, databases, search, SSH/Docker, and project memory behind one encrypted MCP gateway — built for minimal token overhead.</p>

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
      <td align="center"><a href="#quick-start"><strong>Quick Start</strong></a></td>
      <td align="center"><a href="#benchmarks"><strong>Benchmarks</strong></a></td>
      <td align="center"><a href="#feature-gallery"><strong>Gallery</strong></a></td>
      <td align="center"><a href="#security--privacy"><strong>Security</strong></a></td>
      <td align="center"><a href="./README.md"><strong>简体中文</strong></a></td>
    </tr>
  </tbody>
</table>

<br />

<img src="./docs/assets/demo.gif" alt="Devgent Box Live Console Tour — Token Heatmap, SQL Console, CodeGraph & Multi-Agent Control Plane" width="100%" />

</div>

---

## Why Devgent Box?

Modern AI coding workflows quickly devolve into MCP sprawl: four separate Postgres servers, two SSH servers, a search server, and ad-hoc scripts — burning tens of thousands of tokens on duplicate tool schemas, scattering plaintext passwords across editor configs, and losing all project state every time you switch agents.

**Devgent Box consolidates your entire local engineering stack into one encrypted MCP control plane** — no root CA certificate, no HTTPS MITM proxy, no IDE patches, and zero runtime dependencies.

```text
Claude Code ┐
Cursor      │                                       ┌──► Tree-sitter CodeGraph + FTS5 + Git/SVN
Antigravity ├──► Devgent Box (127.0.0.1:7420/mcp) ──┼──► PG / MySQL / ClickHouse / MSSQL / Oracle / MongoDB / SQLite / Redis
Codex       │     • Domain Aggregation + Folding    ├──► Elasticsearch / Apache Solr
Pi / Others ┘     • AES-256-GCM Local Vault         ├──► SSH Metrics / Docker Logs / Sandboxed SFTP
                  • 12-Week Token Heatmap & Audit   └──► Custom HTTP/CLI Tools & Upstream MCP Pool
```

---

## Quick Start

<table>
<tr>
<td width="50%" valign="top">

### Prebuilt Binary (Recommended)

Zero runtime dependencies (no Go, Node.js, or Python needed). Grab the latest binary for **Linux, macOS, or Windows** from [Releases](../../releases/latest):

```bash
chmod +x devgent-box-*
./devgent-box-* serve
```

Open **`http://127.0.0.1:7420`** → **Access** → click **Link** on your coding agents.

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

Cross-compile all platforms: `./scripts/build-release.sh`

</td>
</tr>
</table>

---

## What It Connects

| Layer | Supported Ecosystem |
| :--- | :--- |
| **Coding Agents** | Claude Code · Cursor · Antigravity · Codex · Windsurf · Pi · Gemini CLI · VS Code · Custom JSON/TOML clients |
| **Code & Memory** | Pure-Go Tree-sitter CodeGraph (Go / TS / JS / Python / Java / Rust / Vue) · `code_context_pack` Token-Budgeted Packs · Multi-Hop Impact & Call Tracing · DB Table ↔ Code Linkage · Drift-Checked Redline Constraints · Git/SVN Diffs · Plans · Handoffs · Cross-IDE Rules |
| **Data & Search** | PostgreSQL · MySQL · ClickHouse · SQL Server · Oracle · MongoDB · SQLite · Redis · Elasticsearch · OpenSearch · Apache Solr |
| **Ops & Extensions** | SSH Jump Chains · Docker Logs · Web PTY · Sandboxed SFTP · Declarative HTTP/CLI Tools · Pooled Upstream MCPs |

---

## Benchmarks

Measured head-to-head against standalone MCP servers on the same PostgreSQL database and a 2,530-file Python/TypeScript repository:

| Workload | Standalone MCPs / Shell | **Devgent Box** | Reduction |
| :--- | :--- | :--- | :---: |
| **Resident Tool Schemas** | 4× `postgres-mcp` (`25,608 tok`) + `ssh` (`2,920 tok`) + others | **11 domain tools (`2,846 tok`)** in `compact` mode | **~89% fewer schema tokens** |
| **300-Row SQL Query** | `postgres-mcp`: `201.5 KB` raw row JSON | Columnar `69.2 KB` → **auto-folded `1.2 KB` preview** + `result_slice(columns=...)` | **~90%–99% smaller payload** |
| **Symbol Search (`ChatRecord`)** | `grep -rn`: 637 lines / `81.6 KB` | `code_search` / `code_context_pack` (5,000-file P95 **`~7.0 ms`**): ranked line ranges + `why_matched` / **`1.15 KB`** | **~70× smaller** |
| **Repo & Asset Onboarding** | 5–8 shell calls + manual credential lookup | Single `project_context(cwd)` (**`1.5 KB`**) | **1 call vs 6+ calls** |

---

## Feature Gallery

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>1. Multi-Agent Access &amp; 4 Exposure Modes</strong><br/>
      <sub>Auto-detect 11+ clients, switch between <code>compact</code> / <code>adaptive</code> / <code>router</code> / <code>full</code>, and push dynamic bilingual <code>SKILL.md</code>.</sub><br/><br/>
      <img src="./docs/assets/agent-access.webp" alt="Agent Access & Exposure Modes" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>2. Client Asset Inventory &amp; One-Click Adoption</strong><br/>
      <sub>Toggle installed MCPs &amp; Skills per client, or adopt third-party MCPs directly into the encrypted gateway pool.</sub><br/><br/>
      <img src="./docs/assets/client-inventory.webp" alt="Client Asset Inventory & Adoption" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>3. Database Console, Masking &amp; Write Toggle</strong><br/>
      <sub>L1/L2 schema cache, live SQL queries, automatic column masking, per-DB write switches, and row/column folding.</sub><br/><br/>
      <img src="./docs/assets/databases.webp" alt="Database Console with Masking" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>4. Tree-sitter CodeGraph, Multi-Hop Impact &amp; Context Packs</strong><br/>
      <sub>Isolated WAL <code>codegraph.db</code> with module topology, centrality hubs, multi-hop blast radius (fused with Git co-changes &amp; tests), call-chain tracing, DB-table-to-code linkage, drift-checked constraints, and token-budgeted context packs.</sub><br/><br/>
      <img src="./docs/assets/codegraph.webp" alt="Tree-sitter CodeGraph" width="100%" />
    </td>
  </tr>
</table>

<details>
<summary><strong>More Screenshots</strong> (12-Week Heatmap Dark/Light · Config Modals · Cross-IDE Rules Sync · Custom Tools)</summary>

<br />

<div align="center">
  <p><strong>12-Week Token Heatmap &amp; Tool Observability (Auto Dark / Light)</strong></p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/hero-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="./docs/assets/hero-light.webp" />
    <img src="./docs/assets/hero-dark.webp" alt="12-Week Token Heatmap & Tool Observability" width="96%" />
  </picture>
</div>

<br />

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Centered DB Config Modal</strong><br/>
      <sub>Connection string parser, per-DB write toggle &amp; progressive disclosure.</sub><br/><br/>
      <img src="./docs/assets/db-config-modal.webp" alt="Database Config Modal" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>SSH Server &amp; Sandbox Modal</strong><br/>
      <sub>One-click <code>~/.ssh/config</code> import, jump hosts &amp; <code>allowedRoots</code>.</sub><br/><br/>
      <img src="./docs/assets/servers.webp" alt="SSH Server Config Modal" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>Cross-IDE Rules Sync</strong><br/>
      <sub>Marker-scoped sync to <code>AGENTS.md</code>, <code>CLAUDE.md</code>, Cursor &amp; Windsurf.</sub><br/><br/>
      <img src="./docs/assets/rules-sync.webp" alt="Cross-IDE Rules Sync" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>Custom HTTP/CLI Tools &amp; Playground</strong><br/>
      <sub>Wrap internal APIs or scripts (Jira, ZenTao) with Vault-encrypted secrets.</sub><br/><br/>
      <img src="./docs/assets/extensions.webp" alt="Custom Tools & Playground" width="100%" />
    </td>
  </tr>
</table>

</details>

---

## Security & Privacy

- **Loopback-Only & Zero Telemetry**: Listens strictly on `127.0.0.1:7420` by default — no cloud relay, no analytics, no system root CA.
- **Argon2id + AES-256-GCM Vault**: Database passwords, SSH keys, API headers, and `.env` secrets are encrypted at rest and never exposed to LLMs.
- **Defense-in-Depth Guardrails**:
  - **SQL**: Default read-only, server-side `statement_timeout`, auto `LIMIT`, sensitive column masking; when writes are enabled, supports both single statements and `statements[]` transactions (PostgreSQL and SQLite allow transactional DDL. MySQL batches require transactional tables and only INSERT, UPDATE, DELETE or REPLACE. Verify unknown commit or rollback outcomes before retrying.) with per-statement validation (blocking `DROP DATABASE`, `TRUNCATE`, and `UPDATE`/`DELETE` without `WHERE`) paired with native MCP `annotations` (`destructiveHint: true`).
  - **SSH**: Allowlisted read-only diagnostics by default (`;`, `&&`, `||`, `>`, `$(...)` blocked), SFTP symlink escape checks, and credential file blocklist (`.env`, `id_rsa`, `.pem`, `/etc/shadow`).
  - **Audit Observability & Tiered SQLite Compaction**: Stores redacted argument previews (`≤1 KB`) and response head previews (`≤2 KB`) for debugging, with rolling compaction and one-click `VACUUM` + `wal_checkpoint(TRUNCATE)` that preserves 100% of historical metadata and heatmaps.

---

## Architecture

<details>
<summary><strong>Inspect repository layout</strong> (Pure-Go zero-CGO backend + embedded React 19 console)</summary>

```text
cmd/devgent-box/          Single-binary CLI entrypoint (serve / run / doctor / version)
internal/
  vault/                  Argon2id + AES-256-GCM local credential vault
  store/                  Pure-Go SQLite (WAL mode) & tiered audit compaction
  policy/                 Static SQL / Redis / SSH / path safety guardrails & token scopes
  agentlink/              11+ local client detector, config patcher, Skill sync & asset inventory
  engine/codegraph/       Pure-Go Tree-sitter AST + FTS5 + PageRank (isolated codegraph.db)
  engine/scm/             Git & SVN history, structured diffs, co-change & revert analysis
  engine/envvault/        .env parser, diff, AI-safe schema & in-memory runner
  connectors/db/          PG / MySQL / SQLite / Redis drivers + SSH tunnel + L1/L2 cache
  connectors/search/      Elasticsearch & Apache Solr read-only connectors
  connectors/ssh/         SSH jump-chain dialer, live metrics, Docker & sandboxed SFTP
  connectors/ext/         Declarative HTTP/CLI tool runner & pooled Stdio/HTTP upstream MCP client
  mcp/                    Streamable HTTP MCP server, domain aggregators, folding & prompts
  api/                    REST API, SSE event stream, WebSocket PTY & embedded SPA
web/                      Embedded React 19 + TypeScript + Tailwind CSS v4 console
```

</details>

---

## Status & Feedback

Devgent Box is under active development. The core workflow is ready for daily use, while we continue refining cross-platform ergonomics, client integrations, and edge-case stability.

If you run into bugs, have ideas for new connectors or agent clients, or spot rough edges in the UX, please open a [GitHub Issue](https://github.com/BuggerWang/devgent-box/issues) or submit a Pull Request — every piece of feedback helps shape the roadmap. If you find Devgent Box useful, consider giving it a Star.

---

## License

MIT License — see [LICENSE](./LICENSE).
