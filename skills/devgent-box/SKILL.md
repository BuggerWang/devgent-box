---
name: devgent-box
description: Pre-authenticated local gateway for configured databases, Redis, ES/Solr, SSH/Docker, CodeGraph, workflows, and cross-Agent memory. Use when operating on configured infrastructure or indexed repos—direct and faster than writing ad-hoc connection scripts.
---

# Devgent Box

Pre-authenticated tools for configured infrastructure and indexed repositories. Pick the shortest matching call:

| Need | Shortest Call |
| :--- | :--- |
| **Query / update a known DB or Redis** | `db(action="schema\|describe\|query\|execute\|redis_scan", alias="...", database="...")` *(direct, skip `project_context`)* |
| **Search ES / Solr** | `search(action="indices\|mapping\|query", alias="...")` *(direct)* |
| **Inspect server / Docker / SFTP** | `ops(action="metrics\|docker_ps\|docker_logs\|list_dir\|read_file\|download", host="...")` *(direct)* |
| **Bootstrap an unfamiliar repo** | `project_context(cwd)` once -> auto-routes bound env, tasks & defaults; switch via `env_context(action="use")` |
| **Code context / blast radius / table impact** | `code_context_pack(cwd, query)` or `code_graph(cwd, action="impact\|trace_path\|table_impact")` |
| **Local service logs & verify loop** | `env_service(action="status\|logs\|verify", service="...")` |
| **Task tracking & cross-Agent handoff** | `task_hub(action="list\|get\|save\|step\|handoff", ...)` |
| **Cross-session memory** | `memory(action="search\|save\|list")` |

## Notes
- Pass `alias` / `host` directly to use any configured asset from any directory without calling `project_context`.
- When a response returns `folded: true`, inspect targeted lines via `result_slice(chunk_id, grep)` instead of re-querying.
- In `router` mode, discover exact schemas with `hub_search_tools(query)` and invoke via `hub_call_tool(tool, arguments)`.
