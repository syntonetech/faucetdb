# Faucet v0.1.15-syntone.6.2 Windows amd64

本发行包为企业 Fork 候选版本。`faucet.exe` 内嵌 Web UI，服务器不需要 Node.js。
运行 `faucet.exe version --json` 可核对版本、构建 Commit 和 Go 版本。

## ZIP 内容

- `faucet.exe`：Windows amd64 单文件程序及嵌入 UI。
- `Start.bat`、`web.config`：IIS HttpPlatformHandler 启动配置；保留 `stdin=NUL` 和动态 `HTTP_PLATFORM_PORT`。
- `faucet.yaml.example`：完整、无密钥的 YAML 配置模板；安装后复制到 `D:\Faucet\Config`。
- `nginx-location.conf`：Nginx 样例；使用现有审核过的管理端 IP ACL。
- `WINDOWS-DEPLOYMENT.md`：现场升级、回退及验收步骤。
- `LICENSE`、`NOTICE`、`sbom.json`、`checksums.txt`：许可、组件清单和包内 SHA256。

## 目录与首次部署

```text
D:\Faucet\
  Web\      faucet.exe、Start.bat、web.config
  Config\   faucet.yaml、faucet.yaml.example
  Data\     SQLite 持久化配置库
  Logs\     IIS/HttpPlatformHandler 日志
  Backup\   升级及回退备份
```

1. 将 EXE、`Start.bat`、`web.config` 部署到 `D:\Faucet\Web`。
2. 将发行包内模板复制到 `D:\Faucet\Config\faucet.yaml.example`，首次安装再由运维创建实际配置：
   `Copy-Item D:\Faucet\Config\faucet.yaml.example D:\Faucet\Config\faucet.yaml`。
3. 创建专用 64 位应用程序池 `Faucet`，只为池身份授予 Web 目录读取/执行权限，为 Config、Data、Logs 授予必需的修改权限。
4. 应用程序池运行 `Start.bat`，脚本将监听绑定至 `127.0.0.1`，端口来自 `%HTTP_PLATFORM_PORT%`；不要绕过脚本直接启动 EXE。
5. 将 Nginx 样例纳入 `http {}`，保持 Nginx 到 IIS 的 `Host` 为站点域名。管理端继续使用现有 `allowIP` 限制；MCP 只公开精确 `/mcp` 路径。

## 公网 MCP Host 配置

本版本通过 mcp-go v1.7.0 的 `WithAllowedHosts` 实现 Host 白名单，保留 SDK DNS Rebinding/loopback 保护。对于当前现场域名，在 `D:\Faucet\Config\faucet.yaml` 的 `mcp` 节点添加：

```yaml
mcp:
  allowed_hosts:
    - faucet.di.syntone.cc
  max_body_size: 1048576
  allowed_origins: []
```

`allowed_hosts` 是确切主机名白名单；不带端口的条目按 SDK 规则匹配任意端口，不接受通配符、scheme 或 URL 路径。`allowed_origins` 是独立的浏览器来源白名单；原生 Codex MCP 不要求发送 Origin，可保持空序列。只有现场确认浏览器客户端必须发送 Origin 时，才添加其精确来源值。

环境变量为 `FAUCET_MCP_ALLOWED_HOSTS`，其字符串按空白字符分隔，例如 `faucet.di.syntone.cc other.example.com:8443`；YAML 推荐使用字符串序列。逗号不是分隔符。Host 不合法或字段类型错误时程序会在初始化数据目录前退出并给出配置错误。

## 升级和回退

升级只替换 Web 程序文件和 `Config\faucet.yaml.example`，不得覆盖实际 `Config\faucet.yaml` 或删除旧键。本次版本不新增 YAML 键，保留实际 YAML 原样，并保留 `Data` 中的 SQLite、已生成 JWT Secret、管理员、API Key、角色及数据源。应用程序池停止且确认 Faucet 进程退出后，先备份整个 Data 目录和 `Start.bat`。具体单行 PowerShell 5.1 命令及回退步骤见随包 Windows 部署手册。

现场尚未验收前，本包不构成公网开放批准。验收需覆盖 IIS 生命周期、Nginx/TLS/防火墙、有效 API Key MCP initialize 和工具调用、Origin 策略及 SQL Server/PostgreSQL 隔离实例。

