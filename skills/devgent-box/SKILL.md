---
name: devgent-box
description: Use the Devgent Box MCP gateway accurately and token-efficiently for project context, multi-environment routing & verification, cross-Agent tasks & handoffs, multi-language CodeGraph search, token-budgeted context packs, impact & path analysis, DB/Redis/ES/Solr operations, SSH/Docker/SFTP diagnostics, and custom/external tools.
---

# Devgent Box Agent Playbook

Always pick the **shortest verified tool chain** below. Never guess aliases, schemas, or credentials—Devgent Box auto-routes defaults when `cwd` or session environment is bound.

## 1. Intent -> Shortest Tool Chain

| Intent | Exact Tool Chain | Avoid (Wastes Tokens / Fails) |
| :--- | :--- | :--- |
| **Bootstrap a repo (1 call)** | `project_context(cwd)` (once) | Guessing env, DB alias, branch, active tasks, or asking user for config |
| **Switch env / bind task / healthcheck** | `env_context(action="use", env\|task_id)` · `env_context(action="get\|list\|check\|branch")` | Passing raw host/schema repeatedly or modifying the wrong environment |
| **Pack code context (1 call)** | `code_context_pack(cwd, query, token_budget=4000)` (line ranges by default; `include_snippets=true` only when code excerpts needed) | Blind full-repo grep or reading 10+ files sequentially |
| **Symbol / blast radius / call path** | `code_search(cwd, query)` -> `code_graph(cwd, action="impact", path)` or `code_graph(cwd, action="trace_path", source, target)` | Editing high-centrality files without checking callers, Git co-changes, and tests |
| **DB table <-> code impact** | `db(action="describe", cwd, table)` (auto-attaches `code_impact`) or `code_graph(cwd, action="table_impact", table)` | Altering SQL tables/queries without checking repository references |
| **Save file/module constraints** | `code_graph(cwd, action="save_constraint", target, target_type="file\|module\|table", constraints)` | Leaving non-obvious invariants undocumented |
| **Local service logs & verify loop** | `env_service(action="status\|logs\|start\|restart\|stop\|verify", service, grep)` | Asking user to copy-paste terminal logs or skipping configured `verify_cmd` |
| **Track task & cross-Agent handoff** | `task_hub(action="list\|get\|save\|step\|handoff", task_id, ...)` | Losing progress, root causes, or changed files across sessions or Agent switches |
| **Query / write SQL** | `db(action="schema", search="...")` -> `db(action="describe", table)` -> `db(action="query", sql)` (`execute` on writable, unlocked envs only) | Running blind `SELECT *` without `LIMIT`, or bypassing read-only locks |
| **Inspect Redis** | `db(action="redis_scan", cwd, pattern="prefix:*")` | Never run `KEYS *` or unbounded scans |
| **Search ES / Solr** | `search(action="indices", cwd)` -> `search(action="mapping", index)` -> `search(action="query", index, query)` | Guessing index/field names without checking mapping |
| **Remote server / Docker / SFTP** | `ops(action="metrics\|docker_ps\|docker_logs\|list_dir\|read_file\|download")` (`upload\|write_file` on writable hosts) | Jumping straight to ad-hoc `ssh_exec` or pasting large files into chat |
| **Inspect `.env` setup** | `env_schema(cwd)` · `env_compare(cwd)` | Reading `.env` files directly or asking user for secret values |
| **Router / Lazy mode active** | `hub_search_tools(query)` (or `ext_search_tools`) -> `hub_call_tool(tool, arguments)` | Guessing unexposed tool names without searching schemas first |

## 2. Session Environment Routing vs Global Pool

- **Session Environment (`cwd` + `env_context`)**: Call `project_context(cwd)` once to inspect `active_environment` and `active_tasks`. Call `env_context(action="use", env="...")` or `env_context(action="use", task_id="...")` to pin the session environment—subsequent `db`, `search`, `ops`, and `env_service` calls auto-route defaults and obey `read_only_locked` automatically.
- **Global Shared Pool**: Databases, Redis, ES/Solr, SSH/Docker/SFTP, custom tools, and external MCPs work from **any** directory by passing an explicit `alias` from `global_resources`.

## 3. Token Budget & Stability Rules

1. **Three-stage lossless wire pipeline**: Devgent Box applies session ETag `304` short-circuit (`if_none_match`), lossless `TOON` encoding, and post-TOON `folded: true` slicing (`chunk_id`). When folded, call `result_slice(chunk_id, grep="...", offset=..., limit=...)`—never re-run the heavy query.
2. **Close the loop on tasks**: After editing code, run `env_service(action="verify")` when available, update steps via `task_hub(action="step")`, and record a concise checkpoint via `task_hub(action="handoff", verify_status="passed|failed")` before ending or switching Agents.
3. **Respect read-only & sandbox boundaries**: ES/Solr queries are strictly read-only; environments with `read_only_locked: true` block all writes across DB, SSH, and services; SSH/SFTP stays inside `allowedRoots`; secrets are scrubbed automatically. If a call returns a policy denial, stop and inform the user.
4. **Verify stale constraints**: When `code_context_pack` or `code_graph` reports `stale: true`, verify the updated file and refresh via `code_graph(action="save_constraint")`.
