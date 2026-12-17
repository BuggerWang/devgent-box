---
name: devgent-box
description: Use the Devgent Box MCP gateway accurately and token-efficiently for project context, multi-language CodeGraph search, token-budgeted context packs, impact & path analysis, feature plans, DB/Redis/ES/Solr operations, SSH/Docker/SFTP diagnostics, shared Runbooks, and custom/external tools.
---

# Devgent Box Agent Playbook

Always pick the **shortest verified tool chain** below. Never guess aliases, schemas, or credentials—Devgent Box auto-routes defaults when `cwd` is passed.

## 1. Intent -> Shortest Tool Chain

| Intent | Exact Tool Chain | Avoid (Wastes Tokens / Fails) |
| :--- | :--- | :--- |
| **Start on a repo** | `project_context(cwd)` (once) | Guessing DB alias, branch, runbooks, or asking user for config |
| **Pack task context (1 call)** | `code_context_pack(cwd, query, token_budget=4000)` (lightweight line ranges by default; `include_snippets=true` only when code excerpts needed) | Blind full-repo grep or reading 10+ files sequentially |
| **Find symbol / trace / blast radius** | `code_search(cwd, query)` -> `code_graph(cwd, action="impact", path)` or `code_graph(cwd, action="trace_path", source, target)` | Editing high-centrality files without checking multi-hop callers, Git co-changes, and related tests |
| **DB table <-> code impact** | `db(action="describe", cwd, table)` (auto-attaches `code_impact`) or `code_graph(cwd, action="table_impact", table)` | Altering SQL tables/queries without checking repository references |
| **Save redline invariants** | `code_graph(cwd, action="save_constraint", target, target_type="file|module|table", constraints)` | Leaving non-obvious invariants undocumented (auto-marked `stale` when files drift) |
| **Execute a feature plan** | `project_context(cwd)` -> `project_plan(action="get", id)` -> tick each step via `project_plan(action="update_step", id, step_id, status="done")` | Coding without reading `active_plans` or forgetting to sync step status |
| **Query / write SQL** | `db(action="schema", search="...")` -> `db(action="describe", table)` -> `db(action="query", sql)` (or `db(action="execute", statements=[...])` for atomic DML batches on writable DBs after user confirmation) | Running blind `SELECT *` without `LIMIT`, or unconfirmed writes |
| **Inspect Redis** | `db(action="redis_scan", cwd, pattern="prefix:*")` (or `redis_scan`) | Never run `KEYS *` or unbounded scans |
| **Search ES / Solr** | `search(action="indices", cwd)` -> `search(action="mapping", index)` -> `search(action="query", index, query)` | Guessing index/field names without checking mapping |
| **Remote server / Docker / SFTP** | `ops(action="metrics|docker_ps|docker_logs|list_dir|read_file|download")` (`upload|write_file` on writable hosts) | Jumping straight to ad-hoc `ssh_exec` or pasting large files into chat |
| **Debug local dev crash** | `ops(action="service_logs", cwd, service)` (or `project_service_logs`) | Asking user to copy-paste terminal logs |
| **Inspect `.env` setup** | `env_schema(cwd)` | Reading `.env` files directly or asking user for secret values |
| **Save cross-Agent context** | `project_handoff(cwd, action="save", title, summary)` (and `resolve` when done) | Leaving undocumented root causes across Agent switches |
| **Router / Lazy mode active** | `hub_search_tools(query)` (or `ext_search_tools`) -> `hub_call_tool(tool, arguments)` | Guessing unexposed tool names without searching schemas first |

## 2. Public Resources vs Project Workspace

- **Project Workspace (auto-matched by `cwd`)**: Pass `cwd` (repo root or any subdirectory) to `project_context(cwd)`. When matched (`scope: "project"`), all project-scoped tools (`code_context_pack`, `code_search`, `code_graph`, `project_plan`, `project_runbooks`, `project_handoff`, `repo`, `env_schema`) and default DB/Search/SSH bindings activate automatically—you can omit `alias`/`schema`/`host`.
- **Global Shared Pool (always available)**: Databases, Redis, ES/Solr, SSH/Docker/SFTP, custom tools, and external MCPs work from **any** directory—even when `cwd` is not registered (`scope: "global_only"`). Simply pass an explicit `alias` from `global_resources`.

## 3. Token Budget & Stability Rules

1. **Folded payloads (`folded: true`)**: Large outputs (>8 KB) are automatically cached with a `chunk_id`. Always call `result_slice(chunk_id, grep="...", offset=..., limit=...)` to extract exact lines—never re-run the same heavy query.
2. **Omit defaults when `cwd` is set**: Passing `cwd` automatically resolves the workspace's bound default SQL DB/schema, Redis, ES/Solr cluster, SSH host, and Docker container.
3. **Respect read-only & sandbox boundaries**: ES/Solr queries are strictly read-only, SQL/SSH writes require explicit asset write toggles + user confirmation, SSH/SFTP paths stay inside `allowedRoots`, and secrets are scrubbed automatically. If a call returns a policy denial, stop and inform the user instead of retrying with workarounds.
4. **Verify stale constraints**: When `code_context_pack` or `code_graph` reports `stale: true` on a redline constraint, verify the updated source file and refresh the constraint via `code_graph(action="save_constraint")`.
5. **Persist discoveries**: After deep onboarding on an unfamiliar repo, call `project_save_analysis(cwd, summary, architecture, services, runbooks)` so every connected Agent reuses your analysis.
