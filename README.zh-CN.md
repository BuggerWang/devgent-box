<div align="center">

<img src="./docs/assets/logo.svg" width="88" height="88" alt="Devgent Box Logo" />

# Devgent Box

### 面向 AI 编程助手的本地研发工具底座 — 统一工程上下文，极致省 Token

**零依赖单文件 AI 研发工具箱与本地 MCP 网关**，一站式整合 **Tree-sitter 代码图谱**、**PostgreSQL / MySQL / SQLite / Redis**、**Elasticsearch / Solr**、**SSH / Docker**、**项目规划与交接**、**声明式自定义工具**与 **AES-256-GCM 本地密库**，通过标准 Streamable HTTP MCP 协议安全暴露给任意 AI 编程客户端。

[![License: MIT](https://img.shields.io/badge/License-MIT-10b981?style=flat-square)](./LICENSE)
[![Platform](https://img.shields.io/badge/Platform-Linux%20%7C%20macOS%20%7C%20Windows-3b82f6?style=flat-square)](#-60-秒极速上手)
[![Zero-CGO](https://img.shields.io/badge/Go-Zero--CGO%20单文件二进制-00ADD8?style=flat-square)](#-项目架构)
[![MCP](https://img.shields.io/badge/Protocol-MCP%20Streamable%20HTTP-8b5cf6?style=flat-square)](#-四种-mcp-暴露模式)

[English](./README.md) · **简体中文**

[60 秒上手](#-60-秒极速上手) · [Token 实测对比](#-实测-token-对比基准) · [核心能力](#-核心能力) · [安全与隐私](#-安全与隐私承诺) · [项目架构](#-项目架构)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/hero-dark.webp" />
  <source media="(prefers-color-scheme: light)" srcset="./docs/assets/hero-light.webp" />
  <img src="./docs/assets/hero-dark.webp" alt="Devgent Box 控制台 — 12 周 Token 热力图与工具观测" width="100%" />
</picture>

</div>

---

## 你是不是也遇到过这些问题？

当你同时使用 **Claude Code、Cursor、Antigravity、Codex、Windsurf、Pi** 等多个 AI 编程助手时：

- **工具 Schema 税爆炸**：每连一个库开一个 `postgres-mcp`，再加上 SSH、ES、IDE 等 MCP，还没开始提问，每轮对话就已经白烧 **25,000–50,000 Token**。
- **大查询瞬间撑爆上下文**：一条 `SELECT * LIMIT 300` 直接吐出 **200 KB+** 冗余行对象 JSON，稀释模型注意力还拖慢响应。
- **凭据散落各处**：数据库密码、API Key、SSH 私钥被迫以明文复制进各个客户端的 `mcp.json` 和 `.env` 文件。
- **切换工具就“失忆”**：从 Cursor 切到 Claude Code，项目绑定库、执行中的 Plan 步骤、编码规范全得重新说一遍。

**Devgent Box 用一个本地加密网关替代十几个零散 MCP**——无需安装根 CA 证书、不做 HTTPS 流量劫持、不改 IDE 二进制，零运行时依赖，开箱即用。

```text
Claude Code ┐
Cursor      │                                       ┌──► Tree-sitter 多语言代码图谱 + FTS5 + Git/SVN
Antigravity ├──► Devgent Box (127.0.0.1:7420/mcp) ──┼──► PostgreSQL / MySQL / SQLite / Redis（可控读写开关）
Codex       │     • 领域聚合裁剪 + 智能折叠切片       ├──► Elasticsearch / Apache Solr 全文检索
Pi / 其他   ┘     • AES-256-GCM 本地密库             ├──► SSH 指标 / Docker 日志 / 沙箱 SFTP
                  • 12 周 Token 热力图与审计账本     └──► 声明式 HTTP/CLI 工具（如禅道/Jira）& 上游 MCP 池
```

---

## 控制台实景演示

<div align="center">
  <img src="./docs/assets/demo.gif" alt="Devgent Box 控制台功能演示" width="96%" />
</div>

---

## 实测 Token 对比基准

在同一 PostgreSQL 数据库与 2,530 文件真实代码仓库上，与多份独立专用 MCP 横向对照实测：

| 对比场景 | 传统零散 MCP 方案 | **Devgent Box** | 实测收益 |
| :--- | :--- | :--- | :---: |
| **工具 Schema 常驻成本**（DB + ES + SSH + Git + 代码 + 自定义） | 4× `postgres-mcp`（`25,608 tok`）+ `ssh`（`2,920 tok`）等 | `compact` 领域聚合模式仅 **11 工具 / `2,846 tok`** | **常驻 Schema 省 ~89%** |
| **大表查询（`SELECT * LIMIT 300`）** | `postgres-mcp` 吐出 `201.5 KB` 展开行对象 | 列式紧凑 `69.2 KB` → **自动折叠 `1.2 KB` 采样** + `result_slice` 列投影 | **省 ~90%–99% 载荷** |
| **全库符号定位（2,530 文件查类定义）** | `grep -rn` 返回 637 行 / `81.6 KB` | `code_search`（Tree-sitter + FTS5）返回 8 条排序结果 / **`1.15 KB`** | **压缩 ~70 倍** |
| **项目上下文摸底** | 5–8 次终端命令 + 向用户询问库别名 | 单次 `project_context(cwd)`（**`1.5 KB`**）全部拿齐 | **1 次抵 6+ 次调用** |

---

## 核心能力

### 1. 本机多客户端总控台 & 第三方 MCP 一键收纳
自动检测 **11+ 种本机 AI 编程客户端**（Antigravity、Claude Code、Cursor、Codex、Windsurf、Gemini CLI、Pi、VS Code 等），一键写入带权限范围的 MCP 配置，并自动生成包含你已配库别名和自定义工具触发词的 **中英双语动态 `SKILL.md`**。

- **4 种暴露模式自由切换**：`领域聚合 (compact · 推荐)`、`智能裁剪 (adaptive)`、`极简路由 (router · 5 工具)`、`全量直出 (full)`。
- **客户端资产总控台**：可逐个查看每个客户端里已装的所有 MCP 服务器与 Skills、可视化开关启停，更支持将第三方 MCP **「一键收纳进网关」**——凭据直接在后端加密迁入密库，统一享受连接池复用、Schema 裁剪与 Token 热力图审计。

<div align="center">
  <img src="./docs/assets/agent-access.webp" alt="Agent 接入与 4 种 MCP 暴露模式" width="96%" />
  <br /><br />
  <img src="./docs/assets/client-inventory.webp" alt="客户端 MCP 与 Skills 资产总控台与一键收纳" width="96%" />
</div>

### 2. 纯 Go Tree-sitter 代码图谱 & 跨 IDE 规则单一事实源同步
基于零 CGO Tree-sitter 实现多语言 AST 解析与 FTS5 符号索引，独立拆分至 `codegraph.db` WAL 库，支持 PageRank 核心枢纽排序、调用链影响面分析与分栏 Git Diff。

- **跨 IDE 规则同步**：在项目内维护一份编码规范，通过 `<!-- devgent-box:start/end -->` 标记局部同步到 `AGENTS.md`、`CLAUDE.md`、`.cursor/rules/devgent-box.mdc` 和 `.windsurfrules`，**绝不覆盖你手写的其他内容**。
- **跨 Agent 计划与交接**：内置 `project_plan` 步骤跟踪（右下角悬浮 **Live Activity HUD** 实时展示进度）与按分支隔离的 `project_handoff` 交接便签。

<div align="center">
  <img src="./docs/assets/codegraph.webp" alt="Tree-sitter 代码图谱与 AST 符号结构" width="96%" />
  <br /><br />
  <img src="./docs/assets/rules-sync.webp" alt="跨 IDE 项目规则单一事实源同步" width="96%" />
</div>

### 3. 数据库、Redis、ES/Solr、SSH 运维与「默认只读 + 按库可控写入」
- **统一写入开关（不写死环境）**：每个数据源默认**只读保护**（服务端强制 `5s statement_timeout`、自动 `LIMIT`、敏感列脱敏）；在数据源居中配置弹窗中打开 **`允许 Agent 写入数据`** 即可解锁 `db_execute`，内置单语句写护栏（拦截无 `WHERE` 的 `UPDATE`/`DELETE`、`DROP DATABASE`、`TRUNCATE`），并通过 MCP 原生 `annotations`（`destructiveHint: true`）触发客户端写前确认。
- **智能表格折叠 + `result_slice` 列投影**：大结果自动折叠为 `列名 + 前 5 行采样`，AI 可通过 `result_slice(chunk_id, grep=..., columns="id,path", limit=20)` 精准分页与列投影。
- **SSH / Docker 零探针运维**：支持 `~/.ssh/config` 一键导入、多级跳板机隧道、实时主机指标（CPU/内存/磁盘/端口）、Docker 容器日志、Web PTY 终端与敏感凭据拦截沙箱 SFTP。

<div align="center">
  <img src="./docs/assets/databases.webp" alt="数据库表结构浏览、SQL 实时查询与敏感列脱敏" width="96%" />
  <br /><br />
  <img src="./docs/assets/db-config-modal.webp" alt="居中数据库配置弹窗：连接串一键解析与可控写入开关" width="96%" />
  <br /><br />
  <img src="./docs/assets/servers.webp" alt="居中 SSH 服务器配置弹窗：私钥/跳板机/文件沙箱" width="96%" />
</div>

### 4. 声明式自定义工具、上游 MCP 进程池与演练场
30 秒把公司内网 HTTP 接口或本地脚本（如禅道、Jira、发布脚本）封装成直出 MCP 工具，敏感请求头与环境变量加密存在密库中、**绝不暴露给模型**；内置交互式 **Playground 演练场** 与 **上游 MCP 持久化连接/进程池**（5 分钟空闲自动回收）。

<div align="center">
  <img src="./docs/assets/extensions.webp" alt="声明式自定义 HTTP/CLI 工具与演练场" width="96%" />
</div>

### 5. 12 周 Token 热力图、脱敏载荷预览与 SQLite 分层清理
- **三视图观测台**：12 周日历热力图、工具 × 时间矩阵、Agent × 工具矩阵与可排序 Token 账单，自动穿透解包聚合工具的真实子动作。
- **排错与长期部署兼顾**：每次调用自动记录脱敏入参（≤1 KB）与返回头预览（≤2 KB）方便排错；内置自动滚动压缩与 **一键清理历史载荷并 `VACUUM` 回收磁盘**——只清历史大字段，永久保留统计元数据与热力图。

---

## 60 秒极速上手

### 方式一：直接下载单文件二进制（推荐）

前往 [GitHub Releases](../../releases/latest) 下载对应平台产物，**无需安装 Go、Node.js 或 Python**：

```bash
# Linux / macOS
chmod +x devgent-box-*
./devgent-box-* serve

# 可选：首次启动时直接注册一个本地项目目录
./devgent-box-* serve --repo /path/to/your/project
```

浏览器打开 **`http://127.0.0.1:7420`**，进入 **接入** 页，点击对应 AI 客户端的 **一键接入** 即可开始使用。

### 方式二：源码编译

需要 Go 1.24+ 与 pnpm 9+：

```bash
git clone https://github.com/BuggerWang/devgent-box.git
cd devgent-box

# 编译内嵌 Web UI + 零 CGO 单文件二进制
make build

# 启动网关与 Web 控制台
./bin/devgent-box serve
```

一键打包四平台发布产物（`linux/amd64`、`darwin/arm64`、`darwin/amd64`、`windows/amd64`）：

```bash
./scripts/build-release.sh
```

---

## 四种 MCP 暴露模式

| 模式 | 暴露工具数 | 适用场景 |
| :--- | :---: | :--- |
| **`领域聚合 (compact · 推荐)`** | ~10–12 个（`db`/`search`/`ops`/`repo` + 代码图谱/计划 + 全部自定义工具） | 兼顾主动发现与极低 Schema Token 消耗 |
| **`智能裁剪 (adaptive)`** | 按已配置资产自动隐藏未用域 | 偏好平铺原子工具 Schema 的客户端 |
| **`极简路由 (router)`** | 恒定 5 工具（`hub_search_tools` / `hub_call_tool`） | 上下文预算极度紧张的小窗口模型 |
| **`全量直出 (full)`** | 全部工具 | 调试或特殊客户端场景 |

---

## 安全与隐私承诺

- **纯本地回环运行**：默认仅监听 `127.0.0.1:7420`，零遥测上报、无云端依赖、不安装系统根证书。
- **AES-256-GCM + Argon2id 密库**：数据库密码、SSH 私钥、API 鉴权头与 `.env` 密钥全部加密落盘，运行期只在网关内存解密，永不回传给模型。
- **多层纵深护栏**：
  - SQL：默认只读 + 服务端超时 + 自动 `LIMIT` + 敏感列脱敏 + 写入静态语法护栏。
  - SSH：默认只读命令白名单（拦截 `;`、`&&`、`||`、`>`、`$(...)`）、SFTP 符号链接逃逸校验与敏感凭据文件黑名单（`.env`、`id_rsa`、`.pem`、`/etc/shadow`）。
  - MCP 原生注解：`readOnlyHint` / `destructiveHint` 随数据库写入开关与令牌权限动态变化。

---

## 项目架构

```text
cmd/loreline-hub/         单文件 CLI 入口（serve / run / doctor / version）
internal/
  vault/                  Argon2id + AES-256-GCM 本地凭据密库
  store/                  纯 Go SQLite（modernc.org/sqlite，WAL 模式）与分层审计压缩
  policy/                 SQL / Redis / SSH / 路径安全护栏与令牌 Scope
  agentlink/              11+ 本机客户端检测、配置注入、Skill 同步与资产总控台
  engine/codegraph/       纯 Go Tree-sitter 多语言 AST + FTS5 + PageRank（codegraph.db）
  engine/scm/             Git & SVN 演进、结构化 Diff、共变与回滚雷达
  engine/envvault/        .env 解析、环境对比、脱敏 Schema 与内存注入运行器
  connectors/db/          PG / MySQL / SQLite / Redis 驱动 + SSH 隧道 + L1/L2 元数据缓存
  connectors/search/      Elasticsearch & Apache Solr 只读连接器
  connectors/ssh/         SSH 多级跳板、实时监控指标、Docker 与沙箱 SFTP
  connectors/ext/         声明式 HTTP/CLI 工具执行器 & 上游 MCP 持久化连接池
  mcp/                    Streamable HTTP MCP 网关、领域聚合、折叠切片与 Prompts
  api/                    REST API、SSE 实时流、WebSocket PTY 与内嵌 SPA
web/                      内嵌 React 19 + TypeScript + Tailwind CSS v4 控制台
```

---

## 开源协议

本项目基于 **MIT License** 开源，详见 [LICENSE](./LICENSE)。
