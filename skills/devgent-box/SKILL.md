---
name: devgent-box
description: Use the Devgent Box MCP gateway accurately and token-efficiently for project context, multi-language CodeGraph search, feature plans, DB/Redis/ES/Solr read-only queries, SSH/Docker diagnostics, shared Runbooks, and custom/external tools.
---

# Devgent Box Agent Playbook

Always pick the **shortest verified tool chain** below. Never guess aliases, schemas, or credentials—Devgent Box auto-routes defaults when `cwd` is passed.

## 1. Intent -> Shortest Tool Chain

| Intent | Exact Tool Chain | Avoid (Wastes Tokens / Fails) |
| :--- | :--- | :--- |
| **Start on a repo** | `project_context(cwd)` (once) | Guessing DB alias, branch, runbooks, or asking user for config |
| **Find code / symbol / blast radius** | `code_search(cwd, query)` -> `code_graph(cwd, path)` | Blind full-repo grep or reading 10+ files sequentially |
| **Execute a feature plan** | `project_context(cwd)` -> `project_plan(action="get", id)` -> tick each step via `project_plan(action="update_step", id, step_id, status="done")` | Coding without reading `active_plans` or forgetting to sync step status |
| **Query SQL (incl. multi-tenant)** | `db_schema(alias, search="...")` -> `db_switch(alias, database)` -> `db_describe_table` -> `db_query` | Running blind `SELECT *` without `LIMIT`, or dumping all schemas |
| **Inspect Redis** | `redis_scan(cwd, pattern="prefix:*")` | Never run `KEYS *` or unbounded scans |
| **Search ES / Solr** | `search_list_indices(cwd)` -> `search_mapping` -> `search_query` | Guessing index/field names without checking mapping |
| **Debug local dev crash** | `project_service_logs(cwd, service)` | Asking user to copy-paste terminal logs |
| **Debug remote server / Docker** | `ssh_metrics(cwd)` / `docker_ps(cwd)` -> `docker_logs(cwd, container)` or `ssh_read_file` | Jumping straight to ad-hoc `ssh_exec` commands |
| **Inspect `.env` setup** | `env_schema(cwd)` | Reading `.env` files directly or asking user for secret values |
| **Save cross-Agent context** | `project_handoff(cwd, action="save", title, summary)` (and `resolve` when done) | Leaving undocumented root causes across Agent switches |
| **Router / Lazy mode active** | `hub_search_tools(query)` (or `ext_search_tools`) -> `hub_call_tool(tool, arguments)` | Guessing unexposed tool names without searching schemas first |

## 2. Public Resources vs Project Workspace

- **Project Workspace (auto-matched by `cwd`)**: Pass `cwd` (repo root or any subdirectory) to `project_context(cwd)`. When matched (`scope: "project"`), all project-scoped tools (`code_search`, `code_graph`, `project_plan`, `project_runbooks`, `project_handoff`, `repo_*`, `project_service_logs`, `env_schema`) and default DB/Search/SSH bindings activate automatically—you can omit `alias`/`schema`/`host`.
- **Global Shared Pool (always available)**: Databases, Redis, ES/Solr, SSH/Docker, custom tools, and external MCPs work from **any** directory—even when `cwd` is not registered (`scope: "global_only"`). Simply pass an explicit `alias` from `global_resources`.

## 3. Token Budget & Stability Rules

1. **Folded payloads (`folded: true`)**: Large outputs (>8 KB) are automatically cached with a `chunk_id`. Always call `result_slice(chunk_id, grep="...", offset=..., limit=...)` to extract exact lines—never re-run the same heavy query.
2. **Omit defaults when `cwd` is set**: Passing `cwd` automatically resolves the workspace's bound default SQL DB/schema, Redis, ES/Solr cluster, SSH host, and Docker container.
3. **Respect read-only & sandbox boundaries**: SQL/ES/Solr queries are strictly read-only, SSH reads stay inside `allowedRoots`, and secrets are scrubbed automatically. If a call returns a policy denial, stop and inform the user instead of retrying with workarounds.
4. **Confirm mutations**: Before executing destructive shell commands or modifying production state, present the exact plan and wait for explicit user approval.
5. **Persist discoveries**: After deep onboarding on an unfamiliar repo, call `project_save_analysis(cwd, summary, architecture, services, runbooks)` so every connected Agent reuses your analysis.
