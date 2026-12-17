<div align="center">

<img src="./docs/assets/logo.svg" width="80" height="80" alt="Devgent Box" />

<h1>Devgent Box</h1>

<p><strong>面向 AI 编程助手的本地研发工具底座。</strong><br/>
将代码图谱、数据库、全文检索、SSH/Docker 与项目记忆收拢为一个本地加密 MCP 网关——统一工程上下文，极致省 Token。</p>

<p>
  <a href="https://github.com/BuggerWang/devgent-box/releases"><img src="https://img.shields.io/github/v/release/BuggerWang/devgent-box?style=flat-square&logo=github&logoColor=white&labelColor=1e232a&color=10b981" alt="Release" /></a>
  <a href="https://github.com/BuggerWang/devgent-box/stargazers"><img src="https://img.shields.io/github/stars/BuggerWang/devgent-box?style=flat-square&logo=github&logoColor=white&labelColor=1e232a&color=f59e0b" alt="Stars" /></a>
  <a href="#快速开始"><img src="https://img.shields.io/badge/Platform-macOS%20%C2%B7%20Linux%20%C2%B7%20Windows-2563eb?style=flat-square&labelColor=1e232a" alt="macOS · Linux · Windows" /></a>
  <img src="https://img.shields.io/badge/MCP-Streamable%20HTTP-6366f1?style=flat-square&labelColor=1e232a" alt="MCP Streamable HTTP" />
  <img src="https://img.shields.io/badge/Go%20%2B%20React-%E5%8D%95%E6%96%87%E4%BB%B6-0284c7?style=flat-square&logo=go&logoColor=white&labelColor=1e232a" alt="Go + React 单文件" />
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&labelColor=1e232a" alt="MIT License" /></a>
</p>

<table>
  <tbody>
    <tr>
      <td align="center"><a href="#快速开始"><strong>快速开始</strong></a></td>
      <td align="center"><a href="#实测基准"><strong>实测基准</strong></a></td>
      <td align="center"><a href="#核心界面"><strong>核心界面</strong></a></td>
      <td align="center"><a href="#安全与隐私"><strong>安全与隐私</strong></a></td>
      <td align="center"><a href="./README.en.md"><strong>English</strong></a></td>
    </tr>
  </tbody>
</table>

<br />

<img src="./docs/assets/demo.gif" alt="Devgent Box 控制台实景演示 — Token 热力图、数据库脱敏、代码图谱与多客户端总控台" width="100%" />

</div>

---

## 为什么做 Devgent Box？

当你同时用 **Claude Code、Cursor、Antigravity、Codex、Windsurf、Pi** 写代码时，传统散装 MCP 很快就会失控：连 4 个数据库开 4 份 `postgres-mcp`，再加上 SSH、ES、内网脚本——每轮对话白烧数万 Schema Token，密码明文散落在各个编辑器配置里，换一个 Agent 就丢掉全部项目上下文与计划进度。

**Devgent Box 把你常用的本地研发基建收拢成一层标准加密 MCP 控制平面**——不装系统根证书、不做流量劫持、不改 IDE 二进制，零运行时依赖，下载即用。

```text
Claude Code ┐
Cursor      │                                       ┌──► Tree-sitter 多语言代码图谱 + FTS5 + Git/SVN
Antigravity ├──► Devgent Box (127.0.0.1:7420/mcp) ──┼──► PG / MySQL / ClickHouse / MSSQL / Oracle / MongoDB / SQLite / Redis
Codex       │     • 领域聚合裁剪 + 智能折叠切片       ├──► Elasticsearch / Apache Solr 全文检索
Pi / 其他   ┘     • AES-256-GCM 本地密库             ├──► SSH 指标 / Docker 日志 / 沙箱 SFTP
                  • 12 周 Token 热力图与审计账本     └──► 声明式 HTTP/CLI 工具（如禅道/Jira）& 上游 MCP 池
```

---

## 快速开始

<table>
<tr>
<td width="50%" valign="top">

### 直接下载单文件二进制（推荐）

无需安装 Go、Node.js 或 Python，从 [Releases](../../releases/latest) 下载对应 **Linux / macOS / Windows** 产物即可运行：

```bash
chmod +x devgent-box-*
./devgent-box-* serve
```

浏览器打开 **`http://127.0.0.1:7420`** → **接入** → 点击对应客户端的 **一键接入**。

</td>
<td width="50%" valign="top">

### 从源码编译

需要 Go 1.24+ 与 pnpm 9+：

```bash
git clone https://github.com/BuggerWang/devgent-box.git
cd devgent-box
make build
./bin/devgent-box serve
```

四平台一键跨编译：`./scripts/build-release.sh`

</td>
</tr>
</table>

---

## 支持的生态矩阵

| 层次 | 已内置覆盖 |
| :--- | :--- |
| **AI 编程客户端** | Claude Code · Cursor · Antigravity · Codex · Windsurf · Pi · Gemini CLI · VS Code · 自定义 JSON/TOML 客户端 |
| **代码与项目记忆** | 纯 Go Tree-sitter 代码图谱（Go / TS / JS / Python / Java / Rust / Vue）· `code_context_pack` 预算上下文包 · 多跳影响面与调用链追踪 · 库表↔代码联动 · 红线约束漂移检测 · Git/SVN 分栏 Diff · 执行计划 · 跨 Agent 交接 · 跨 IDE 规则同步 |
| **数据与检索引擎** | PostgreSQL · MySQL · ClickHouse · SQL Server · Oracle · MongoDB · SQLite · Redis · Elasticsearch · OpenSearch · Apache Solr |
| **运维与扩展网关** | SSH 多级跳板 · Docker 日志 · Web PTY 终端 · 沙箱 SFTP · 声明式 HTTP/CLI 工具 · 上游 MCP 进程/会话复用池 |

---

## 实测基准

在同一 PostgreSQL 数据库与 2,530 文件真实 Python/TypeScript 仓库上，与独立专用 MCP 横向对照实测：

| 测试场景 | 传统散装 MCP / 命令行 | **Devgent Box** | 实测收益 |
| :--- | :--- | :--- | :---: |
| **工具 Schema 常驻成本** | 4× `postgres-mcp`（`25,608 tok`）+ `ssh`（`2,920 tok`）等 | `compact` 领域聚合模式仅 **11 工具 / `2,846 tok`** | **常驻 Schema 省 ~89%** |
| **300 行 SQL 查询** | `postgres-mcp` 吐出 `201.5 KB` 行对象 | 列式 `69.2 KB` → **自动折叠 `1.2 KB` 采样** + `result_slice` 列投影 | **载荷省 ~90%–99%** |
| **全库符号定位（`ChatRecord`）** | `grep -rn` 返回 637 行 / `81.6 KB` | `code_search` / `code_context_pack`（5,000 文件单路 P95 **`~7.0 ms`**）返回排序行号区间与命中解释 / **`1.15 KB`** | **压缩 ~70 倍** |
| **项目上下文摸底** | 5–8 次终端命令 + 人工补充配置 | 单次 `project_context(cwd)`（**`1.5 KB`**）全部拿齐 | **1 次抵 6+ 次调用** |

---

## 核心界面

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>1. 多客户端一键接入与 4 种暴露模式</strong><br/>
      <sub>自动检测 11+ 客户端，自由切换 <code>compact</code> / <code>adaptive</code> / <code>router</code> / <code>full</code>，并自动推送中英双语动态 <code>SKILL.md</code>。</sub><br/><br/>
      <img src="./docs/assets/agent-access.webp" alt="Agent 接入与暴露模式" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>2. 客户端资产总控台与第三方 MCP 一键收纳</strong><br/>
      <sub>统一开关各客户端已装 MCP 与 Skills，或一键将第三方 MCP 加密迁入网关复用池与热力图审计。</sub><br/><br/>
      <img src="./docs/assets/client-inventory.webp" alt="客户端资产总控台" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>3. 数据库控制台、敏感列脱敏与可控写入</strong><br/>
      <sub>L1/L2 表结构缓存、实时 SQL 查询、自动敏感列脱敏、按库写入开关与表格行列折叠切片。</sub><br/><br/>
      <img src="./docs/assets/databases.webp" alt="数据库控制台与自动脱敏" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>4. Tree-sitter 代码图谱、多跳影响面与上下文打包</strong><br/>
      <sub>独立 WAL 库 <code>codegraph.db</code>，提供模块拓扑、结构中心度、多跳爆炸半径（融合 Git 历史共变与测试）、调用链追踪、库表↔代码反查、红线约束漂移检测与 Token 预算上下文包。</sub><br/><br/>
      <img src="./docs/assets/codegraph.webp" alt="Tree-sitter 代码图谱" width="100%" />
    </td>
  </tr>
</table>

<details>
<summary><strong>展开更多高清界面</strong>（12 周深浅自适应热力图 · 居中配置弹窗 · 跨 IDE 规则同步 · 自定义工具）</summary>

<br />

<div align="center">
  <p><strong>12 周 Token 热力图与工具观测（随 GitHub 深/浅色主题自动切换）</strong></p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/hero-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="./docs/assets/hero-light.webp" />
    <img src="./docs/assets/hero-dark.webp" alt="12 周 Token 热力图与工具观测" width="96%" />
  </picture>
</div>

<br />

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>居中数据库配置弹窗</strong><br/>
      <sub>支持粘贴连接串自动解析、可控写入开关与高级选项渐进式折叠。</sub><br/><br/>
      <img src="./docs/assets/db-config-modal.webp" alt="数据库配置弹窗" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>SSH 服务器与沙箱弹窗</strong><br/>
      <sub>一键导入 <code>~/.ssh/config</code>、多级跳板机与 <code>allowedRoots</code> 路径沙箱。</sub><br/><br/>
      <img src="./docs/assets/servers.webp" alt="SSH 服务器配置弹窗" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>跨 IDE 项目规则单一事实源同步</strong><br/>
      <sub>通过标记块局部同步 <code>AGENTS.md</code>、<code>CLAUDE.md</code>、Cursor 与 Windsurf，绝不覆盖手写规则。</sub><br/><br/>
      <img src="./docs/assets/rules-sync.webp" alt="跨 IDE 规则同步" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>声明式自定义工具与演练场</strong><br/>
      <sub>30 秒封装内网 HTTP/CLI（如禅道、Jira），凭据加密存于密库永不暴露给模型。</sub><br/><br/>
      <img src="./docs/assets/extensions.webp" alt="自定义工具与演练场" width="100%" />
    </td>
  </tr>
</table>

</details>

---

## 安全与隐私

- **纯本地回环运行 · 零遥测**：默认仅监听 `127.0.0.1:7420`，无云端中转、零上报、不安装系统根证书。
- **Argon2id + AES-256-GCM 密库**：数据库密码、SSH 私钥、API 请求头与 `.env` 密钥全部加密落盘，绝不回传给模型。
- **多层纵深护栏**：
  - **SQL**：默认只读、服务端强超时（`statement_timeout`）、自动 `LIMIT`、敏感列脱敏；开启写入后支持单条 SQL 与 `statements[]` 批量事务（PostgreSQL 和 SQLite 支持事务内 DDL，MySQL 多条仅支持事务表的 INSERT、UPDATE、DELETE、REPLACE，非事务表无法保证回滚。提交或回滚结果未知时先核对数据再重试），逐条强制安全校验（拦截 `DROP DATABASE`、`TRUNCATE`、无 `WHERE` 的 `UPDATE`/`DELETE`）并通过 MCP 原生 `annotations` 触发客户端写前确认。
  - **SSH**：默认只读命令白名单（拦截 `;`、`&&`、`||`、`>`、`$(...)`）、SFTP 符号链逃逸校验与敏感凭据黑名单（`.env`、`id_rsa`、`.pem`、`/etc/shadow`）。
  - **可观测审计与 SQLite 分层压缩**：记录脱敏入参（≤1 KB）与返回头预览（≤2 KB）方便排错，支持自动滚动压缩与一键清理历史载荷并 `VACUUM` + `wal_checkpoint(TRUNCATE)` 回收磁盘，永久保留统计元数据与热力图。

---

## 项目架构

<details>
<summary><strong>展开目录结构</strong>（纯 Go 零 CGO 后端 + 内嵌 React 19 控制台）</summary>

```text
cmd/devgent-box/          单文件 CLI 入口（serve / run / doctor / version）
internal/
  vault/                  Argon2id + AES-256-GCM 本地凭据密库
  store/                  纯 Go SQLite（WAL 模式）与分层审计压缩
  policy/                 SQL / Redis / SSH / 路径安全护栏与令牌 Scope
  agentlink/              11+ 本机客户端检测、配置注入、Skill 同步与资产总控台
  engine/codegraph/       纯 Go Tree-sitter 多语言 AST + FTS5 + PageRank（独立 codegraph.db）
  engine/scm/             Git & SVN 演进、结构化 Diff、共变与回滚雷达
  engine/envvault/        .env 解析、环境对比、脱敏 Schema 与内存注入运行器
  connectors/db/          PG / MySQL / SQLite / Redis 驱动 + SSH 隧道 + L1/L2 缓存
  connectors/search/      Elasticsearch & Apache Solr 只读连接器
  connectors/ssh/         SSH 多级跳板、实时监控指标、Docker 与沙箱 SFTP
  connectors/ext/         声明式 HTTP/CLI 工具执行器 & 上游 MCP 持久化连接池
  mcp/                    Streamable HTTP MCP 网关、领域聚合、折叠切片与 Prompts
  api/                    REST API、SSE 实时流、WebSocket PTY 与内嵌 SPA
web/                      内嵌 React 19 + TypeScript + Tailwind CSS v4 控制台
```

</details>

---

## 持续迭代与反馈

Devgent Box 目前仍处于活跃迭代阶段，核心能力已可在日常研发中稳定使用，同时也在持续打磨跨平台体验、更多客户端适配与细节优化。

在使用过程中遇到任何问题、Bug，或有新连接器、新客户端适配与交互改进想法，非常欢迎直接提 [GitHub Issue](https://github.com/BuggerWang/devgent-box/issues) 或提交 Pull Request，每一条反馈都会认真查看并推进。如果这个项目对你的日常开发有帮助，也欢迎点个 Star 支持一下。

---

## 开源协议

MIT License — 详见 [LICENSE](./LICENSE)。
