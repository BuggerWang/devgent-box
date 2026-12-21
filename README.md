<div align="center">

<img src="./docs/assets/logo.svg" width="80" height="80" alt="Devgent Box" />

<h1>Devgent Box</h1>

<p><strong>AI 编程时代的一体化本地研发控制平面。</strong><br/>
单个零依赖二进制，统一 <strong>代码图谱 · 多环境与只读保护 · 跨 Agent 任务交接 · 主流数据库 / 检索 / SSH</strong> 与 <strong>无损优先省 Token 引擎</strong>——让 Claude Code、Cursor、Antigravity、Codex 跑得更快、更省、更准。</p>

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
      <td align="center"><strong>常驻 Schema 省 ~89%</strong><br/><sub>按需裁剪 + 领域聚合</sub></td>
      <td align="center"><strong>响应载荷省 60%–99%</strong><br/><sub>304 短路 + TOON v4 + 分片</sub></td>
      <td align="center"><strong>5,000 文件搜索 ~7ms</strong><br/><sub>纯 Go Tree-sitter + SHA-256 增量</sub></td>
      <td align="center"><strong>单文件 · 零依赖</strong><br/><sub>100% 本地回环 + AES-256 密库</sub></td>
    </tr>
  </tbody>
</table>

<p>
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="#核心能力"><strong>核心能力</strong></a> ·
  <a href="#实测基准"><strong>实测基准</strong></a> ·
  <a href="#核心界面"><strong>核心界面</strong></a> ·
  <a href="#安全与隐私"><strong>安全与隐私</strong></a> ·
  <a href="./README.en.md"><strong>English</strong></a>
</p>

<br />

<img src="./docs/assets/demo.gif" alt="Devgent Box 控制台实景演示 — 实时流转、Token 热力图、数据库脱敏、代码图谱与多客户端接入" width="100%" />

</div>

---

## 为什么需要 Devgent Box？

当日常开发同时使用 **Claude Code、Cursor、Antigravity、Codex、Windsurf、Pi** 等多个 AI 编程助手时，传统“每个工具配一个散装 MCP”很快会遇到几个典型瓶颈：

| 真实痛点 | 传统散装 MCP / 命令行 | **Devgent Box 解决方案** |
| :--- | :--- | :--- |
| **Token 白烧、响应慢** | 连多个库装多份 `postgres-mcp` + SSH + ES，每轮白耗 25K+ Schema Token；大查询一次吐 200KB JSON 撑爆上下文 | **无损优先压缩管线**（`304 ETag 短路` → `TOON v4 无损编码` → `result_slice 精准分片`）+ 多档 MCP 暴露裁剪 |
| **瞎 grep 改代码** | 全库全文扫描返回几百行无关片段，改核心文件不知道影响哪些上游调用方和测试 | **纯 Go Tree-sitter 代码图谱**：SHA-256 跨分支增量索引、多跳影响分析、库表↔代码反查、`code_context_pack` 预算上下文包 |
| **切环境易连错库** | 密码和连接串明文散落各 IDE 配置；AI 容易在 dev/prod 间混库甚至误写生产 | **全局多环境与只读保护**：多仓库 + 数据源 + 服务 + 变量编排为环境，支持一键生产只读锁、派生分支环境与端口隔离 |
| **换 Agent / 开新会话就失忆** | 换个客户端或上下文满载重开窗口，之前的根因排查、步骤进度、验证结论全部丢失 | **统一任务与交接记录（`task_hub`）**：任务绑定环境与目标文件，支持运行验证命令并将结论自动沉淀为交接时间线 |

```text
Claude Code ┐                                           ┌──► 代码图谱（纯 Go Tree-sitter · SHA-256 增量 · 源码/MD 预览）
Cursor      │                                           ├──► 全局多环境（多仓 · 只读锁 · 分支隔离 · 服务日志与 verify）
Antigravity ├──► Devgent Box (127.0.0.1:7420/mcp) ──────┼──► 统一任务中心（步骤进度 · 跨 Agent 交接时间线 · 文件直达）
Codex       │     • 三段式压缩：304 → TOON v4 → 分片    ├──► 主流数据库（PG/MySQL/CK/MSSQL/Oracle/Mongo/SQLite/Redis 等）
Pi / 其他   ┘     • 领域聚合裁剪 + 动态 SKILL.md 同步    ├──► 全文检索（Elasticsearch / OpenSearch / Apache Solr）
                  • Argon2id + AES-256-GCM 本地密库     └──► SSH 跳板 / Docker / SFTP / Web PTY & 自定义/上游 MCP 池
```

---

## 核心能力

### 1. 无损优先省 Token 引擎（面向 AI 极致提速降本）
- **请求前裁剪**：支持 `compact`（领域聚合，默认推荐）/ `adaptive`（资产感知裁剪）/ `router`（极简路由）/ `full` 多档模式，并自动向本机客户端推送最新动态 `SKILL.md` 与 MCP 握手指令。
- **传输中三段管线**（[wire_pipeline.go](./internal/mcp/wire_pipeline.go)）：
  1. **Stage 1 · 会话级 `304` 短路**：支持 `if_none_match` 指纹比对，未变状态直接返回 `UNCHANGED rev=xxx`，省下近 100% 重复载荷。
  2. **Stage 2 · TOON v4 无损结构编码**：中等体积 JSON 先做无损结构压缩，不丢字段、不强制二次回查。
  3. **Stage 3 · 后 TOON 阈值精准切片**：压缩后仍超 12 KB 才折叠为头尾采样 + `chunk_id`，Agent 通过 `result_slice` 按关键字、列投影或行区间精准回查。

### 2. 纯 Go 代码图谱 & 三栏源码工作台
- **SHA-256 跨分支增量索引**：基于内容哈希比对，切 Git 分支仅重解析变更文件，大仓库毫秒级更新。
- **给 AI 用**：`code_context_pack(cwd, query, token_budget)` 一次打包精准行号区间；`code_graph` 提供多跳影响面（融合 Git 历史共变与关联测试）、跨模块调用链追踪、数据库表↔代码引用反查、文件约束过期检测。
- **给人用**：三栏 IDE 工作台（左高对比折叠目录树 · 中多语言双色语法高亮源码预览 / GFM Markdown 渲染 / 模块依赖拓扑图 · 右 AST 符号大纲点击平滑跳转行号 + 一键本地 VS Code 打开）。

### 3. 全局多环境与闭环验证（`env_context` / `env_service`）
- **跨仓库全栈编排**：将多个前后端代码库、数据库、Redis、ES/Solr、SSH 服务器、本地服务、语言运行时（自动扫描本机 Go/Node/Python/Java/Rust/Conda）与加密变量组编排为统一环境。
- **会话级自动路由**：Agent 调用 `env_context(action="use", env|task_id)` 绑定环境后，后续 `db` / `search` / `ops` / `env_service` 全部免传 alias/schema 自动路由。
- **防误操作与闭环验证**：支持一键**环境只读保护**（全链路冻结写入）、一键**创建分支环境**（自动偏移本地端口与缓存前缀）、动态占位符 `${{primary-db.url}}` 以及 `env_service(action="verify|logs")` 本地服务启停、日志检索与测试冒烟验证。

### 4. 跨 Agent 任务与交接中心（`task_hub`）
- **三元无缝联动**：在代码图谱影响分析/上下文打包中一键**创建任务**并带入核心文件；在任务详情与交接记录中点击任意文件**直达高亮源码预览**；一键运行绑定环境的验证命令并将结果**写入交接记录**。
- **换 Agent 零冷启动**：`project_context(cwd)` 单次返回活跃环境、进行中任务（含下一步骤 `next_step`）与默认绑定资产，Claude Code 做到一半切 Codex 立刻无缝接力。

### 5. 统一数据、检索、运维与扩展资产池
- **主流数据库全覆盖（纯 Go 零依赖驱动）**：内置支持 PostgreSQL、MySQL、ClickHouse、SQL Server、Oracle、MongoDB、SQLite、Redis 等主流数据库（支持连接串自动解析、SSH 跳板隧道、L1/L2 Schema 缓存、自动敏感列脱敏与批量事务写入）。
- **全文检索与服务器**：Elasticsearch / OpenSearch / Apache Solr 只读检索；SSH 多级跳板、`~/.ssh/config` 导入、Docker 日志、WebSocket PTY 终端与路径沙箱 SFTP。
- **自定义工具 & 上游 MCP 复用池**：零代码声明式封装内网 HTTP/CLI 工具（如禅道、Jira），并支持将第三方 STDIO/HTTP MCP 收纳进网关复用进程与 Token 热力图审计。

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

Windows 静默无黑框构建：`make build-win`

</td>
</tr>
</table>

---

## 实测基准

在同一 PostgreSQL 数据库与 2,530 文件真实 Python/TypeScript 仓库上，与独立专用 MCP 横向对照实测：

| 测试场景 | 传统散装 MCP / 命令行 | **Devgent Box** | 实测收益 |
| :--- | :--- | :--- | :---: |
| **工具 Schema 常驻成本** | 4× `postgres-mcp`（`25,608 tok`）+ `ssh`（`2,920 tok`）等 | `compact` 领域聚合模式仅 **11–13 工具 / `~2.8K–3.7K tok`** | **常驻 Schema 省 ~85%–89%** |
| **300 行 SQL 查询** | `postgres-mcp` 吐出 `201.5 KB` 行对象 | TOON 无损压缩 / 自动折叠 `1.2 KB` 采样 + `result_slice` 切片 | **载荷省 ~60%–99%** |
| **全库符号定位（`ChatRecord`）** | `grep -rn` 返回 637 行 / `81.6 KB` | `code_search` / `code_context_pack`（5,000 文件单路 P95 **`~7.0 ms`**）返回排序行号区间 / **`1.15 KB`** | **压缩 ~70 倍** |
| **项目与环境摸底** | 5–8 次终端命令 + 人工补充配置 | 单次 `project_context(cwd)` 拿齐环境、任务与默认绑定 | **1 次抵 6+ 次调用** |

---

## 支持的生态矩阵

| 层次 | 已内置覆盖 |
| :--- | :--- |
| **AI 编程客户端** | Claude Code · Cursor · Antigravity · Codex · Windsurf · Pi · Gemini CLI · VS Code · 自定义 JSON/TOML 客户端 |
| **代码与任务** | 纯 Go Tree-sitter 代码图谱（Go / TS / JS / Python / Java / Rust / Vue 等）· 多语言源码高亮 & Markdown 渲染 · `code_context_pack` · 多跳影响分析 · 库表↔代码联动 · Git/SVN 分栏 Diff · 统一任务与跨 Agent 交接（`task_hub`）· 跨 IDE 规则同步 |
| **环境与工具链** | 多仓全局环境 · 一键只读保护 · 分支环境端口隔离 · 宿主机多语言工具链扫描 · 本地服务启停/日志/`verify` · 动态占位符与加密 `.env` 变量组 |
| **数据与检索引擎** | PostgreSQL · MySQL · ClickHouse · SQL Server · Oracle · MongoDB · SQLite · Redis · Elasticsearch · OpenSearch · Apache Solr |
| **运维与扩展网关** | SSH 多级跳板 · Docker 日志 · Web PTY 终端 · 沙箱 SFTP · 声明式 HTTP/CLI 工具 · 上游 MCP 持久化连接池 · `/v1/models` 动态模型拉取与切换 |

---

## 核心界面

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>1. 多客户端一键接入与按需暴露模式</strong><br/>
      <sub>自动检测主流本地 AI 客户端，自由切换 <code>compact</code> / <code>adaptive</code> / <code>router</code> / <code>full</code>，并自动同步动态 <code>SKILL.md</code>。</sub><br/><br/>
      <img src="./docs/assets/agent-access.webp" alt="Agent 接入与暴露模式" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>2. 客户端资产总控台与第三方 MCP 一键收纳</strong><br/>
      <sub>统一开关各客户端已装 MCP 与 Skills，或一键迁入网关复用池与热力图审计。</sub><br/><br/>
      <img src="./docs/assets/client-inventory.webp" alt="客户端资产总控台" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>3. 数据库控制台、敏感列脱敏与可控写入</strong><br/>
      <sub>L1/L2 表结构缓存、实时 SQL 查询、敏感列脱敏、按库写入开关与表格行列折叠切片。</sub><br/><br/>
      <img src="./docs/assets/databases.webp" alt="数据库控制台与自动脱敏" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>4. Tree-sitter 代码图谱、多语言源码预览与上下文打包</strong><br/>
      <sub>独立 WAL 库 <code>codegraph.db</code>，提供三栏源码/Markdown 预览、符号行号跳转、模块拓扑、多跳影响分析与 Token 预算上下文包。</sub><br/><br/>
      <img src="./docs/assets/codegraph.webp" alt="Tree-sitter 代码图谱与源码预览" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>5. 全局多环境编排与一键只读保护</strong><br/>
      <sub>统一编排多仓库、数据源、本地服务与加密变量，支持一键只读锁、分支端口隔离与闭环 <code>verify</code>。</sub><br/><br/>
      <img src="./docs/assets/environments.webp" alt="全局多环境与只读保护" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>6. 跨 Agent 任务中心与交接时间线</strong><br/>
      <sub>任务绑定运行环境与目标文件，点击文件直达源码高亮预览，支持 Claude Code / Cursor / Codex 无缝接力。</sub><br/><br/>
      <img src="./docs/assets/tasks.webp" alt="跨 Agent 任务中心与交接时间线" width="100%" />
    </td>
  </tr>
</table>

<details>
<summary><strong>展开更多界面</strong>（Token 热力图 · 数据库配置弹窗 · SSH 沙箱 · 跨 IDE 规则同步 · 自定义工具）</summary>

<br />

<div align="center">
  <p><strong>Token 热力图与工具观测（随 GitHub 深/浅色主题自动切换）</strong></p>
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
      <strong>数据库配置弹窗</strong><br/>
      <sub>支持主流数据库、连接串自动解析与可控写入开关。</sub><br/><br/>
      <img src="./docs/assets/db-config-modal.webp" alt="数据库配置弹窗" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>SSH 服务器与沙箱配置</strong><br/>
      <sub>一键导入 <code>~/.ssh/config</code>、多级跳板机与 <code>allowedRoots</code> 路径沙箱。</sub><br/><br/>
      <img src="./docs/assets/servers.webp" alt="SSH 服务器配置弹窗" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>跨 IDE 项目规则同步</strong><br/>
      <sub>标记块局部同步 <code>AGENTS.md</code>、<code>CLAUDE.md</code>、Cursor 与 Windsurf，绝不覆盖手写规则。</sub><br/><br/>
      <img src="./docs/assets/rules-sync.webp" alt="跨 IDE 规则同步" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>声明式自定义工具与演练场</strong><br/>
      <sub>零代码封装内网 HTTP/CLI（如禅道、Jira），凭据加密存于密库永不暴露给模型。</sub><br/><br/>
      <img src="./docs/assets/extensions.webp" alt="自定义工具与演练场" width="100%" />
    </td>
  </tr>
</table>

</details>

---

## 安全与隐私

- **纯本地回环运行 · 零遥测**：默认仅监听 `127.0.0.1:7420`，无云端中转、零上报、不安装系统根证书。
- **Argon2id + AES-256-GCM 密库**：数据库密码、SSH 私钥、API 请求头与 `.env` 密钥全部加密落盘，绝不回传给模型。
- **正交权限策略与环境只读保护**：
  - **环境只读锁**：一键冻结指定环境下的全部数据库、SSH 与本地服务写操作。
  - **SQL**：默认只读、服务端超时、自动 `LIMIT`、敏感列脱敏；开启写入后支持单条 SQL 与 `statements[]` 批量事务，逐条拦截 `DROP DATABASE`、`TRUNCATE`、无 `WHERE` 的 `UPDATE`/`DELETE`。
  - **SSH / SFTP**：默认只读命令白名单（拦截 `;`、`&&`、`||`、`>`、`$(...)`）、符号链逃逸校验与敏感凭据黑名单（`.env`、`id_rsa`、`.pem`、`/etc/shadow`）。
  - **审计压缩**：记录脱敏入参与返回预览，支持一键清理历史载荷并 `VACUUM` 回收磁盘，永久保留统计元数据与热力图。

---

## 项目架构

<details>
<summary><strong>展开目录结构</strong>（纯 Go 零 CGO 后端 + 内嵌 React 19 控制台）</summary>

```text
cmd/devgent-box/          单文件 CLI 入口（serve / run / doctor / version）
internal/
  vault/                  Argon2id + AES-256-GCM 本地密库与临时凭据
  store/                  纯 Go SQLite（WAL 模式）、多环境 v2、任务/交接与审计压缩
  policy/                 正交权限策略格、SQL/Redis/SSH/路径安全校验与令牌 Scope
  procutil/               跨平台进程组树级联终止（Unix/Windows）
  agentlink/              主流本地 AI 客户端自动检测、配置注入、Skill 同步与资产总控台
  engine/codegraph/       纯 Go Tree-sitter 多语言 AST + SHA-256 增量索引 + FTS5 + PageRank
  engine/scm/             Git & SVN 演进、结构化 Diff、共变与风险分析
  engine/toolchain/       宿主机多语言运行时自动扫描（Go/Node/Python/Java/Rust/Conda 等）
  engine/envvault/        .env 解析、环境对比、动态引用与内存注入运行器
  engine/runner/          本地服务进程编排、实时日志流与验证执行器
  connectors/db/          纯 Go 主流数据库驱动（PG/MySQL/CK/MSSQL/Oracle/Mongo/SQLite/Redis 等）+ SSH 隧道 + L1/L2 缓存
  connectors/search/      Elasticsearch / OpenSearch / Apache Solr 只读连接器
  connectors/ssh/         SSH 多级跳板、实时监控指标、Docker 与沙箱 SFTP
  connectors/ext/         声明式 HTTP/CLI 工具执行器 & 上游 MCP 持久化连接池
  mcp/                    Streamable HTTP MCP 网关、无损优先 TOON 压缩管线、领域聚合与会话路由
  api/                    REST API、SSE 实时流、WebSocket PTY 与内嵌 SPA
web/                      内嵌 React 19 + TypeScript + Tailwind CSS v4 控制台
```

</details>

---

## 持续迭代与反馈

Devgent Box 正处于活跃迭代阶段，核心能力已可在日常研发中稳定使用。欢迎通过 [GitHub Issue](https://github.com/BuggerWang/devgent-box/issues) 或 Pull Request 提交反馈、新连接器需求或交互建议。如果这个项目帮到了你的日常 AI 开发，也欢迎点一个 Star 支持。

---

## 开源协议

MIT License — 详见 [LICENSE](./LICENSE)。
