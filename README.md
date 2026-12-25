<div align="center">

<img src="./docs/assets/logo.svg" width="80" height="80" alt="Devgent Box" />

<h1>Devgent Box</h1>

<p><strong>给 AI Agent 一套可控、可验证的本地研发工具。</strong><br/>
连接代码、数据库、搜索引擎、SSH、Docker、本地服务和内部工具。凭据留在网关，能力按需暴露，结果经过策略、脱敏和压缩后再交给 Agent。</p>

<p>
  <a href="https://github.com/BuggerWang/devgent-box/releases"><img src="https://img.shields.io/github/v/release/BuggerWang/devgent-box?style=flat-square&logo=github&logoColor=white&labelColor=1e232a&color=10b981" alt="Release" /></a>
  <a href="https://github.com/BuggerWang/devgent-box/stargazers"><img src="https://img.shields.io/github/stars/BuggerWang/devgent-box?style=flat-square&logo=github&logoColor=white&labelColor=1e232a&color=f59e0b" alt="Stars" /></a>
  <img src="https://img.shields.io/badge/MCP-Streamable%20HTTP-6366f1?style=flat-square&labelColor=1e232a" alt="MCP Streamable HTTP" />
  <img src="https://img.shields.io/badge/Go%20%2B%20React-single%20binary-0284c7?style=flat-square&logo=go&logoColor=white&labelColor=1e232a" alt="Go + React single binary" />
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&labelColor=1e232a" alt="MIT License" /></a>
</p>

<p>
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="#核心能力"><strong>核心能力</strong></a> ·
  <a href="#对象模型"><strong>对象模型</strong></a> ·
  <a href="#安全边界"><strong>安全边界</strong></a> ·
  <a href="#项目架构"><strong>项目架构</strong></a> ·
  <a href="./README.en.md"><strong>English</strong></a>
</p>

<br />

<img src="./docs/assets/demo.gif" alt="Devgent Box 控制台演示" width="100%" />

</div>

---

## Devgent Box 是什么

Devgent Box 是一个**本地优先的 Agent 软件工程控制平面**。

它把代码、数据库、搜索引擎、服务器、本地服务、内部工具、记忆和验证能力组织成一套可组合的工程资源体系，再通过统一网关向多个 Agent 提供按需、受控、可审计的操作能力。

Devgent Box 的目标是让 Agent 能够在真实的软件工程环境中完成完整工作闭环：

- 按需浏览代码、理解符号关系、分析影响范围
- 查询数据库、Redis、Elasticsearch、OpenSearch 和 Solr
- 通过 SSH、Docker、SFTP 和 PTY 检查服务器
- 启动本地服务、读取日志、运行测试和执行验证
- 使用内部 HTTP、CLI 或上游 MCP 工具
- 保存工程事实、验证证据、记忆和跨 Agent 交接信息
- 在不复制密钥的情况下访问受保护的开发资源

它运行在本机，默认监听 `127.0.0.1:7420/mcp`。数据库密码、SSH 私钥、API 请求头和环境变量保存在本地密库中，凭据由网关在执行时注入，返回结果经过权限、脱敏和输出处理后再交给 Agent。

## 为什么需要它

AI Agent 的工程能力经常被切碎在不同客户端、不同 MCP 服务和不同脚本中。代码、数据库、服务器和本地服务之间缺少统一的连接方式，导致：

- 每个客户端重复配置数据库、SSH 和内部工具
- Schema、日志和查询结果占满上下文
- Agent 在开发库和生产库之间切换时容易误操作
- 换一个 Agent 后，排查过程、验证结果和下一步全部丢失
- 代码、环境、数据源和本地服务之间缺少统一的工程视图

Devgent Box 把这些能力放在一个本地控制面中。Agent 可以发现能力，按需调用能力，得到经过策略和结果管线处理的工程信息。

```text
Claude Code / Codex / Cursor / Antigravity / 其他 Agent
                         │
                         │ MCP Streamable HTTP
                         ▼
                 ┌─────────────────────┐
                 │    Devgent Box      │
                 │  Capability Kernel  │
                 └──────────┬──────────┘
                            │
       ┌────────────────────┼────────────────────┐
       ▼                    ▼                    ▼
  代码与工作区          环境与运行时          独立资产池
  CodeGraph / Git       服务 / 日志 / 验证       DB / Redis / ES / SSH
                            │
                            ▼
                  任务、会话、记忆与审计
```

## 核心能力

### 1. 统一的本地能力网关

Devgent Box 将数据库、检索引擎、服务器、代码分析、本地服务和内部工具统一为 Agent 可发现的能力。

- MCP Streamable HTTP，默认监听 `127.0.0.1:7420/mcp`
- 支持 Claude Code、Codex、Cursor、Antigravity、Windsurf、Pi、Gemini CLI 等客户端
- 支持动态 Skill 同步、客户端配置注入和上游 MCP 复用
- 通过 `compact`、`adaptive`、`router`、`full` 调整暴露范围
- MCP 请求经过暴露策略、权限判断、结果脱敏与审计处理

### 2. 代码图谱与工作区上下文

代码图谱帮助 Agent 先理解代码，再决定修改范围。

- 纯 Go Tree-sitter 多语言解析
- SHA-256 增量索引，切换分支时只重解析变化文件
- 符号搜索、调用链、模块关系和多跳影响分析
- 数据库表与代码引用反查
- `code_context_pack` 按查询和 Token 预算返回精准上下文
- 三栏源码工作台、Markdown 预览、符号大纲和依赖拓扑
- Git / SVN 变更、共变文件和风险信息

### 3. 独立资产池与可组合环境

资产可以单独使用，也可以组合进环境。没有任何操作要求必须先创建一个完整项目。

- 数据库、Redis、ES、Solr、SSH、Docker、SFTP 和自定义工具均可独立调用
- 环境可以组合多个工作区、资产、本地服务、运行时和加密变量
- `env_context` 提供环境切换和会话级路由
- 支持分支环境、端口偏移、缓存前缀和动态变量引用
- 支持环境级只读锁，冻结数据库、SSH 和服务写操作

### 4. 本地服务、日志与验证闭环

Devgent Box 可以把本地研发动作连接起来。

- 启动、停止和重启本地服务
- DAG 方式启动存在依赖关系的服务
- 读取实时日志、检查端口和查看服务状态
- 执行健康检查、测试命令和 `verify` 验证
- 将运行结果、失败原因和验证证据写入任务或交接记录

### 5. 数据、检索和运维能力

内置连接器覆盖日常研发中常见的基础设施：

- PostgreSQL、MySQL、ClickHouse、SQL Server、Oracle、MongoDB、SQLite、Redis
- Elasticsearch、OpenSearch、Apache Solr
- SSH 多级跳板、`~/.ssh/config` 导入、Docker 日志、WebSocket PTY
- 沙箱 SFTP、路径访问控制和服务器诊断
- 声明式 HTTP / CLI 工具和上游 STDIO / HTTP MCP 池

### 6. 低 Token 的结果管线

Agent 不需要每次都接收完整 Schema 或完整结果。

- `compact` 暴露模式按领域聚合工具
- `304` 指纹短路避免重复传输未变化状态
- TOON v4 无损结构编码
- 超大结果自动折叠，并通过 `result_slice` 精准回查
- Schema、查询结果、日志和审计载荷都可以按预算处理

### 7. 跨 Agent 的任务、记忆和交接

任务在 Devgent Box 中定义为一份**工程工作记录和验证证据**，可以与现有项目管理系统并行使用。

- 保存目标、步骤、当前结论、阻塞点和下一步
- 关联会话、工具调用、文件变更、命令输出和验证结果
- 从代码影响分析或上下文打包直接创建任务
- 记录跨 Claude Code、Codex、Cursor 等客户端的交接时间线
- 通过 `memory` 搜索长期工程记忆和历史排查结论

## 对象模型

这些对象彼此独立，通过引用组合起来。

| 对象 | 负责什么 | 是否必须绑定其他对象 |
| :--- | :--- | :---: |
| **Asset 资产** | 数据库、Redis、ES、SSH、Docker、搜索引擎或自定义工具 | 否 |
| **Workspace 工作区** | 代码目录、仓库、分支、代码图谱和变更 | 否 |
| **Environment 环境** | 组合工作区、资产、服务、运行时和变量 | 否 |
| **Task 任务** | 目标、步骤、工程事实、验证证据和交接记录 | 否 |
| **Session 会话** | 某个 Agent Harness 的对话和运行上下文 | 否 |

这种关系允许你在没有代码项目的情况下排查数据库或服务器，也允许一个环境挂载多个工作区和多个独立资产。

## 快速开始

### 方式一，预编译二进制（快速启动）

预编译二进制适合在 Linux / Windows 上快速体验，可从 [Releases](https://github.com/BuggerWang/devgent-box/releases/latest) 下载当前平台的产物：

- **Linux**：赋予执行权限后启动
- **Windows**：下载 `devgent-box-windows-amd64.exe` 后可直接双击启动（默认最小化到系统托盘并自动打开控制台），或在终端运行 `serve`
- **macOS**：由于预编译产物未做 Apple 公证签名，**更推荐采用下方「方式二：源码脚本构建」**；若需临时体验预编译二进制，先执行 `xattr -dr com.apple.quarantine ./devgent-box-darwin-*` 解除隔离

```bash
# Linux 快速启动
chmod +x devgent-box-linux-amd64
./devgent-box-linux-amd64 serve
```

启动后打开 `http://127.0.0.1:7420`，在 **接入** 页面连接你的 Agent 客户端。

### 方式二，从源码脚本构建（macOS 推荐）

需要 Go 1.27+ 和 pnpm 9+。macOS 本地编译可避免 Gatekeeper 签名拦截，同时便于跟随最新更新：

```bash
git clone https://github.com/BuggerWang/devgent-box.git
cd devgent-box
make build
./bin/devgent-box serve
```

常用命令：

```bash
make test                 # 运行后端测试
make dev-api              # 启动后端开发服务
make dev-web              # 启动前端开发服务
./bin/devgent-box doctor  # 检查本地运行环境
./bin/devgent-box status  # 查看服务状态
```

### 连接 Agent

Devgent Box 提供客户端配置和 Skill 同步。也可以通过 CLI 显式连接：

```bash
./bin/devgent-box link codex
./bin/devgent-box link claude-code
./bin/devgent-box link cursor
```

具体客户端的连接状态、暴露模式和权限可以在控制台的 **接入** 页面查看。

## 安全边界

Devgent Box 默认把安全边界落在本地网关和执行策略中。

- 默认只监听 `127.0.0.1`
- 数据库密码、SSH 私钥、API 请求头和环境变量使用 Argon2id + AES-256-GCM 加密保存
- Agent 只获得被授予的工具和资源范围
- 数据库默认只读，可单独开启写入权限
- SQL 写入支持危险语句拦截、超时、自动 `LIMIT` 和敏感列脱敏
- SSH / SFTP 支持命令白名单、路径沙箱和符号链逃逸检查
- 环境只读锁可以冻结一组资产和服务的写操作
- 审计记录保存脱敏后的请求摘要和返回预览
- 默认不依赖云端服务，不安装系统根证书，不要求把密钥复制到 Agent 配置中

## 性能设计

Devgent Box 优先减少重复上下文和无关结果。仓库当前记录的本地测量结果如下，具体数值会随硬件、仓库规模和数据分布变化。

| 场景 | 当前实现 | 本地参考结果 |
| :--- | :--- | :---: |
| 常驻工具 Schema | 领域聚合与按需暴露 | 约减少 85%–89% Schema Token |
| 重复状态查询 | `304` 指纹短路 | 未变化状态接近零载荷 |
| 大型结构化结果 | TOON v4 + 精准切片 | 查询载荷约减少 60%–99% |
| 5,000 文件符号搜索 | Tree-sitter + 增量索引 | P95 约 7 ms |

## 控制台预览

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Agent 接入与能力暴露</strong><br/>
      <sub>统一管理客户端、MCP、Skills 和暴露模式。</sub><br/><br/>
      <img src="./docs/assets/agent-access.webp" alt="Agent 接入与能力暴露" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>数据库与数据资产</strong><br/>
      <sub>连接配置、Schema、查询、脱敏和可控写入。</sub><br/><br/>
      <img src="./docs/assets/databases.webp" alt="数据库与数据资产" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>CodeGraph 工作台</strong><br/>
      <sub>代码索引、符号导航、影响分析和上下文打包。</sub><br/><br/>
      <img src="./docs/assets/codegraph.webp" alt="CodeGraph 工作台" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>环境与服务</strong><br/>
      <sub>组合资产和工作区，管理服务生命周期并执行验证。</sub><br/><br/>
      <img src="./docs/assets/environments.webp" alt="环境与服务" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>任务与交接</strong><br/>
      <sub>沉淀工程事实、验证证据和跨 Agent 交接记录。</sub><br/><br/>
      <img src="./docs/assets/tasks.webp" alt="任务与交接" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>客户端资产与工具池</strong><br/>
      <sub>收纳已有 MCP、Skills 和内部工具，统一查看使用情况。</sub><br/><br/>
      <img src="./docs/assets/client-inventory.webp" alt="客户端资产与工具池" width="100%" />
    </td>
  </tr>
</table>

## 项目架构

```text
cmd/devgent-box/          CLI 入口，负责 serve / run / link / doctor / status
internal/api/             REST API、SSE、WebSocket PTY 和控制台服务
internal/mcp/             Streamable HTTP MCP、工具路由、结果管线和会话路由
internal/kernel/          能力模块注册、暴露控制与生命周期管理
internal/policy/          Scope、只读锁、SQL / SSH / 路径安全策略
internal/vault/           Argon2id + AES-256-GCM 本地密库
internal/store/           SQLite WAL、工作区、环境、任务、记忆和审计
internal/engine/codegraph/代码图谱、增量索引、FTS5 和影响分析
internal/engine/runner/   本地服务进程、日志流、端口和验证执行
internal/connectors/      数据库、搜索、SSH、Docker 和扩展工具连接器
web/                      React + TypeScript 控制台，并嵌入最终二进制
```

## 项目状态

Devgent Box 正在持续迭代，欢迎提交 [Issue](https://github.com/BuggerWang/devgent-box/issues) 或 Pull Request。

## 社区与友链

本项目认可并支持 [LINUX DO](https://linux.do/) 社区开源分享精神，欢迎前往社区交流与反馈。

## 开源协议

MIT License，详见 [LICENSE](./LICENSE)。
