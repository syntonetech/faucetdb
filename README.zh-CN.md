# Faucet

[English](README.md) | **简体中文**

Faucet 可将 SQL 数据库转换为 REST API 和 [MCP](https://modelcontextprotocol.io/) 服务。它提供管理界面、基于角色的访问控制（RBAC）、API 密钥，以及用于提供数据库业务上下文的业务知识目录。

本仓库是 SyntoneTech 维护的 [faucetdb/faucet](https://github.com/faucetdb/faucet) 分支。Go Module Path、`faucet` CLI 命令、REST 路径以及 MCP 工具和资源标识保持与上游兼容。本项目的代码和发行版在此仓库单独维护。

> **发行状态：** SyntoneTech 最近一次正式发行版本为 `v0.1.15-syntone.6.4`。`v0.1.15-syntone.6.5` 仍是开发候选版本，只有维护者批准并正式发布后才算正式版本。可在[发行页面](https://github.com/syntonetech/faucetdb/releases)查看已有制品；已发布的 `.6.4` 二进制包面向 Windows x64。

## 功能

- **SQL 转 REST：** 以 JSON API 暴露数据库对象，支持筛选、排序、分页、批量写入及每个数据源的 OpenAPI 文档。
- **MCP 服务：** 通过 Streamable HTTP 或本机标准输入输出提供架构发现、表查询、授权写入、可选原生 SQL 和按权限过滤的业务知识。
- **RBAC 与 API 密钥：** 按角色授予数据源、对象和操作权限。API 密钥继承所属角色权限；管理员使用独立会话。
- **业务知识：** 管理数据源知识、表与视图知识、字段知识、业务关联关系及业务规则与查询经验。支持审核、搜索、导入和导出，JSON Schema 与 API 编码保持稳定。
- **数据源治理：** 配置只读访问、连接池、超时、CORS、MCP 来源/主机策略，以及可选的架构契约。
- **中英文管理界面：** 可选择 English 或简体中文，也可跟随浏览器语言。
- **单一 Go 服务：** 构建前端后，管理界面会嵌入 Go 服务二进制文件。

## 支持的数据库

PostgreSQL、MySQL、MariaDB（通过 MySQL 连接器）、Microsoft SQL Server、Oracle、Snowflake 和 SQLite。不同数据库支持的驱动功能和架构发现能力可能不同。

## 使用 Docker Compose 快速启动

仓库根目录的 `docker-compose.yml` 会从当前源码构建镜像，并启动本地 PostgreSQL 演示数据库。此配置用于本地试用；生产部署前请更改示例凭据和配置。

```sh
git clone https://github.com/syntonetech/faucetdb.git
cd faucetdb
docker compose up --build -d
```

打开 [http://localhost:8080](http://localhost:8080)，创建首个管理员，然后在管理界面添加演示 PostgreSQL 数据源：主机填 `postgres`、端口 `5432`、数据库 `demo`、用户名和密码均为 `faucet`。这些值仅用于本机演示。Compose 文件也会在本机发布 PostgreSQL 端口，供其他本地工具连接。使用 `docker compose down` 停止服务；只有确实要删除演示数据库和 Faucet 数据卷时才添加 `-v`。

目前 SyntoneTech 没有预构建的 Docker、npm 或 Homebrew 安装包。Docker Compose 会从源码构建。请勿使用上游发行包代替此分支。

## 安装发行版二进制文件

仅从 [SyntoneTech GitHub Releases 页面](https://github.com/syntonetech/faucetdb/releases)下载。最近一次正式发行版 `.6.4` 提供 Windows x64 制品。运行可执行文件前请核对 SHA-256 校验文件。其他平台可从源码构建；目前发行页面没有列出其他平台的分支制品。

在 Windows 上解压发行 ZIP，先阅读其中的 `WINDOWS-DEPLOYMENT.md`，然后运行 `faucet.exe serve`。本机试用时打开 `http://localhost:8080`。请保护数据目录，不要将管理界面直接暴露给不可信网络。

## 从源码构建

要求：Go 1.27.4 或更高版本，以及带 npm 的 Node.js。先构建 UI，Go 二进制才会嵌入前端资源。

```sh
git clone https://github.com/syntonetech/faucetdb.git
cd faucetdb
cd ui
npm ci
npm run build
cd ..
go build -o faucet ./cmd/faucet
./faucet serve
```

在 Windows PowerShell 中执行 `go build -o faucet.exe ./cmd/faucet`，然后运行 `./faucet.exe serve`。服务默认监听端口 `8080`。运行 `faucet serve --help` 查看主机、端口、前台运行和数据目录选项。`--data-dir` 用于指定 Faucet SQLite 配置数据库目录，默认位于当前用户的 `.faucet` 目录。

## 首次设置与数据源配置

尚无管理员时，访问本机 UI 创建管理员。也可以运行 `faucet admin create`。通过 UI 或 CLI 添加数据库。数据库凭据存放在受保护的 Faucet 配置存储中；服务器级设置可放在配置文件或环境变量中，参见[`packaging/windows/faucet.yaml.example`](packaging/windows/faucet.yaml.example)。

管理界面用于维护数据源、角色、API 密钥、架构、业务知识和 MCP 配置。可在 Settings 中切换界面语言。

## REST API

服务 API 使用 `X-API-Key` 进行身份验证。密钥所属角色必须允许访问对应数据源、对象和操作。读取请求示例：

```sh
curl -H 'X-API-Key: YOUR_API_KEY' \
  'http://localhost:8080/api/v1/my_database/_table/Customers?limit=25'
```

综合 OpenAPI 文档位于 `/openapi.json`；每个已配置数据源的文档位于 `/api/v1/{service}/_doc`。数据表操作路径为 `/api/v1/{service}/_table/{table}`。可在 UI 的 API Explorer 中查看可用端点和请求示例。

### 筛选语法

筛选条件使用带参数绑定的类 SQL 表达式，支持比较运算符、`AND`/`OR`、`IN`、`LIKE`、`IS NULL`、`BETWEEN` 和 `CONTAINS`（子串搜索）。示例：

```text
status = 'active' AND age >= 21
name IN ('Lee', 'Wang')
email IS NOT NULL
```

筛选值会作为绑定参数发送。数据表和字段名称会按数据库架构及调用者角色权限进行校验。

## MCP 客户端

`faucet serve` 会在 REST API 同一端口的 `/mcp` 提供 Streamable HTTP MCP 端点。MCP 配置页面会显示端点 URL 和客户端配置示例。客户端通过 `X-API-Key` 请求头认证；请为其使用权限范围恰当的角色密钥。

HTTP 客户端配置示例：

```json
{
  "servers": {
    "faucet": {
      "type": "http",
      "url": "https://your-host.example/mcp",
      "headers": { "X-API-Key": "YOUR_API_KEY" }
    }
  }
}
```

可启动本机进程的 MCP 客户端可使用 `"command": "faucet"` 和 `"args": ["mcp"]`；参见[`examples/mcp-stdio-config.json`](examples/mcp-stdio-config.json)。**标准输入输出模式具有本机管理员权限，并绕过 API 密钥角色限制。**仅在确有此权限需求的机器上使用。Faucet 尚不支持 ChatGPT OAuth 连接器；MCP 配置页说明了当前可用的 Custom GPT 和开发者 API 方式。

## 业务知识

业务知识与 Faucet SQLite 配置数据一同保存，可在“业务知识”页面管理。支持审核状态、搜索与筛选、关联对象和字段、JSON 导入导出及架构漂移检查。MCP 知识搜索与读取会校验 `_knowledge` 和关联架构权限。SQL 和查询语句仅作为文档内容，知识工具不会执行这些内容。

知识 JSON Schema 和示例位于[`internal/knowledge`](internal/knowledge)。内部类型编码和 JSON/API 契约保持稳定；用户界面标签已本地化。

## 数据源治理

Faucet 将数据源配置保存在 Faucet 中，与目标数据库分离。每个数据源可设置只读模式、连接池和操作超时。管理 API 还支持架构契约锁定和漂移检查。MCP 请求具有请求体大小、来源、主机、响应大小和授权检查。当前可用控制项可在 Settings、Data Sources、Roles 和 Schema 页面查看。

## 配置与数据

Faucet SQLite 配置数据库保存管理员、角色、API 密钥、数据源定义、业务知识和相关设置。升级或更换二进制文件前，先备份整个数据目录。YAML 和 `FAUCET_*` 环境变量用于配置服务端选项；用 `--config` 和 `--data-dir` 指定配置文件与数据目录路径。

首次运行时可通过 UI 创建管理员。自动化部署可使用 `faucet admin create`，并妥善保管凭据。远程访问应在可信反向代理后启用 TLS；仅允许 Faucet 服务账户访问数据目录，并避免向无相关需求的角色开放原生 SQL。

## 升级与回退

1. 停止 Faucet，备份整个数据目录，包括 SQLite 数据库及其旁路文件。
2. 核对新二进制文件的 SHA-256 值并阅读发行说明。
3. 替换二进制文件并启动 Faucet，等待配置数据库迁移完成。
4. 检查管理界面、数据库连接、角色、API 密钥和 MCP 客户端访问。

回退时，停止新进程，并同时恢复旧二进制文件及升级前对应的数据目录备份。不要让旧版本二进制使用已由新版本迁移过的数据库。

## 构建与发行

CI 执行 Go 测试、race 检查、vet、lint、UI 类型检查和前端构建。Windows x64 候选包由 `packaging/windows` 下的版本化 PowerShell 脚本单独构建，制品目录包含 SHA-256 文件、CycloneDX SBOM 和构建记录。只有授权维护者可以创建正式 Tag 并通过本仓库 GitHub 工作流发布。此分支不会向上游 npm、Docker 或 Homebrew 渠道发布。

## 安全与隐私

- API 密钥应使用满足需要的最小角色权限。管理员会话与应用凭据分开管理。
- 角色规则中保存的行级筛选值目前不会执行；不得依靠它隔离数据行或作为数据安全控制。
- 不要在 issue、示例或提交到 Git 的配置中放入真实凭据、数据库连接串或业务数据。
- MCP 标准输入输出模式使用管理员权限。远程 MCP 和 REST 访问应使用 API 密钥和 TLS。
- SyntoneTech 发行构建不会启用 PostHog 遥测。源码仍保留可选的上游遥测代码路径，详见[`TELEMETRY.md`](TELEMETRY.md)。
- 漏洞请按[`SECURITY.md`](SECURITY.md)中的流程私下报告。

## 许可证与上游来源

Faucet 按 MIT 许可证分发，详见[`LICENSE`](LICENSE)、[第三方许可证清单](THIRD-PARTY-LICENSES.csv)以及[`licenses/`](licenses/)下的原始许可文本。本分支基于上游 [faucetdb/faucet](https://github.com/faucetdb/faucet) 项目开发，并保留适用的上游版权和许可证声明。
