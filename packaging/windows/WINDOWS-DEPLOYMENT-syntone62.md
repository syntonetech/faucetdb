# Windows Server 2022 IIS/Nginx 部署与验收

适用于 Faucet v0.1.15-syntone.6.2。本文只提供操作步骤，不代表已经连接或修改生产环境。所有 PowerShell 命令均为可单独复制执行的一行，兼容 Windows PowerShell 5.1。

## 现场参数

| 项目 | 值 |
|---|---|
| Windows | Windows Server 2022 |
| IIS 站点 / 应用程序池 | `Faucet` |
| IIS 地址 / 端口 | `10.0.70.221:80` |
| IIS Host | `faucet.di.syntone.cc` |
| 公网 MCP | `https://faucet.di.syntone.cc/mcp` |
| Faucet 地址 | `127.0.0.1:%HTTP_PLATFORM_PORT%` |
| 配置 | `D:\Faucet\Config\faucet.yaml` |
| Web / Data / Logs / Backup | `D:\Faucet\Web`、`D:\Faucet\Data`、`D:\Faucet\Logs`、`D:\Faucet\Backup` |

## 首次安装

1. 在 `D:\Faucet\Web` 放置 EXE、Start.bat 和 web.config；创建 Config、Data、Logs、Backup 目录。
2. 将模板复制到 Config；首次部署才复制一份作为实际配置。升级时不要执行第二条覆盖现有 YAML。

```powershell
New-Item -ItemType Directory -Force -Path D:\Faucet\Web,D:\Faucet\Config,D:\Faucet\Data,D:\Faucet\Logs,D:\Faucet\Backup
Copy-Item -LiteralPath D:\Staging\faucet.yaml.example -Destination D:\Faucet\Config\faucet.yaml.example
Copy-Item -LiteralPath D:\Faucet\Config\faucet.yaml.example -Destination D:\Faucet\Config\faucet.yaml
```

3. 首次配置至少保留 loopback 监听和严格 MCP 主机配置。公网 MCP 使用下方 Host 值；Origin 是否需要配置取决于实际客户端发送的请求头。

```yaml
server:
  host: 127.0.0.1
  port: 8080
mcp:
  allowed_hosts:
    - faucet.di.syntone.cc
  max_body_size: 1048576
  allowed_origins: []
cors:
  allowed_origins: []
```

4. IIS 的 `Start.bat` 必须保留 `--host 127.0.0.1 --port %HTTP_PLATFORM_PORT%` 及 `< NUL`。Nginx 到 IIS 应继续发送 `Host: faucet.di.syntone.cc`；不要把所有 Host 放开。公网只代理精确 `/mcp`，其他路径继续走当前管理端 allowIP ACL。
5. 应用程序池身份只获得 Web 读取/执行权限，以及 Config、Data、Logs 的必要修改权限；Backup 限制给运维管理员。

## 从 .5 升级到 .6

1. 把 ZIP 放到受控暂存目录，检查 ZIP SHA256 并与发行方提供的 `.sha256` 文件比对。
2. 停止应用程序池，确认指向该安装目录的 Faucet 进程全部退出。进程未退出时不要备份或覆盖文件。
3. 进程退出后，备份完整 SQLite Data 目录、实际配置和旧 Start.bat；同时备份当前 EXE、web.config 以供回退。
4. 解压至暂存目录。更新 `D:\Faucet\Web\faucet.exe`、`Start.bat`、`web.config`、`D:\Faucet\Config\faucet.yaml.example`。不要把示例模板复制到 `faucet.yaml`。
5. 本次 .5 至 .6 不新增 YAML 键。升级时保留实际 faucet.yaml 的所有现有字段和值，不要把示例模板覆盖到实际配置。
6. 确认配置文件仍有效，启动应用程序池并逐项完成现场验收。不要在验收完成前放开公网访问。

准备唯一备份目录并复制数据、配置和启动脚本（一行命令会整体执行；若目标路径已存在，请更换其中的时间后缀）：

```powershell
$b='D:\Faucet\Backup\pre-v6-'+(Get-Date -Format yyyyMMddHHmmss); New-Item -ItemType Directory -Path $b; Copy-Item -LiteralPath D:\Faucet\Data -Destination (Join-Path $b 'Data') -Recurse; Copy-Item -LiteralPath D:\Faucet\Config\faucet.yaml -Destination (Join-Path $b 'faucet.yaml'); Copy-Item -LiteralPath D:\Faucet\Web\Start.bat -Destination (Join-Path $b 'Start.bat'); Copy-Item -LiteralPath D:\Faucet\Web\faucet.exe -Destination (Join-Path $b 'faucet.exe'); Copy-Item -LiteralPath D:\Faucet\Web\web.config -Destination (Join-Path $b 'web.config')
```

## PowerShell 5.1 升级命令

以下每条都是独立的一行命令；目录和文件名需按实际暂存目录调整。

```powershell
Get-FileHash -LiteralPath D:\Staging\faucet_v0.1.15-syntone.6.2_windows_amd64.zip -Algorithm SHA256
Get-Content -LiteralPath D:\Staging\faucet_v0.1.15-syntone.6.2_windows_amd64.zip.sha256
Import-Module WebAdministration; Stop-WebAppPool -Name Faucet; $p=@(Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" | Where-Object { $_.CommandLine -like '*D:\Faucet\Web\faucet.exe*' }); if ($p.Count -gt 0) { throw 'Faucet process remains; do not back up or replace files.' }
Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" | Where-Object { $_.CommandLine -like '*D:\Faucet\Web\faucet.exe*' } | Select-Object ProcessId,CommandLine
Expand-Archive -LiteralPath D:\Staging\faucet_v0.1.15-syntone.6.2_windows_amd64.zip -DestinationPath D:\Staging\faucet-v6 -Force
Copy-Item -LiteralPath D:\Staging\faucet-v6\faucet.exe -Destination D:\Faucet\Web\faucet.exe -Force
Copy-Item -LiteralPath D:\Staging\faucet-v6\Start.bat -Destination D:\Faucet\Web\Start.bat -Force
Copy-Item -LiteralPath D:\Staging\faucet-v6\web.config -Destination D:\Faucet\Web\web.config -Force
Copy-Item -LiteralPath D:\Staging\faucet-v6\faucet.yaml.example -Destination D:\Faucet\Config\faucet.yaml.example -Force
& D:\Faucet\Web\faucet.exe version --json
Import-Module WebAdministration; Start-WebAppPool -Name Faucet
```

进程检查命令应无输出；若仍有该目录的 Faucet 进程，先调查并停止它，再进行备份或替换。ZIP 提供的 `checksums.txt` 还需对 EXE、SBOM、Start.bat、web.config、Nginx 样例和配置模板逐项验证。

## 回退到 .5

若 .6 现场验收失败，先停止应用程序池并确认进程退出，再从同一备份目录恢复 EXE、Start.bat、web.config 和实际配置。SQLite Data 只在升级过程中已经发生数据格式迁移且确认需要回退时，才从一致性备份整体恢复；本版本不迁移或重置 SQLite。恢复完成后再启动应用程序池并重新验证 .5。

```powershell
Import-Module WebAdministration; Stop-WebAppPool -Name Faucet; $p=@(Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" | Where-Object { $_.CommandLine -like '*D:\Faucet\Web\faucet.exe*' }); if ($p.Count -gt 0) { throw 'Faucet process remains; do not back up or replace files.' }
Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" | Where-Object { $_.CommandLine -like '*D:\Faucet\Web\faucet.exe*' } | Select-Object ProcessId,CommandLine
Copy-Item -LiteralPath (Join-Path ((Get-ChildItem D:\Faucet\Backup -Directory -Filter 'pre-v6-*' | Sort-Object LastWriteTime -Descending | Select-Object -First 1).FullName) 'faucet.exe') -Destination D:\Faucet\Web\faucet.exe -Force
Copy-Item -LiteralPath (Join-Path ((Get-ChildItem D:\Faucet\Backup -Directory -Filter 'pre-v6-*' | Sort-Object LastWriteTime -Descending | Select-Object -First 1).FullName) 'Start.bat') -Destination D:\Faucet\Web\Start.bat -Force
Copy-Item -LiteralPath (Join-Path ((Get-ChildItem D:\Faucet\Backup -Directory -Filter 'pre-v6-*' | Sort-Object LastWriteTime -Descending | Select-Object -First 1).FullName) 'web.config') -Destination D:\Faucet\Web\web.config -Force
Copy-Item -LiteralPath (Join-Path ((Get-ChildItem D:\Faucet\Backup -Directory -Filter 'pre-v6-*' | Sort-Object LastWriteTime -Descending | Select-Object -First 1).FullName) 'faucet.yaml') -Destination D:\Faucet\Config\faucet.yaml -Force
Import-Module WebAdministration; Start-WebAppPool -Name Faucet
```

## 现场验收清单

- [ ] SHA256 与发行包 `.sha256` 一致，EXE 版本 JSON 中版本和 Commit 与报告一致。
- [ ] IIS Host 绑定仍为 `faucet.di.syntone.cc`，应用程序池 `Faucet` 正常启动。
- [ ] 进程只监听 HttpPlatformHandler 动态端口及 `127.0.0.1`；回收、重启和系统启动后均可恢复。
- [ ] Nginx 到 IIS 的上游为 `10.0.70.221:80`，并转发准确 `Host: faucet.di.syntone.cc`。
- [ ] 公网只有 `/mcp` 路径按预期公开；管理 UI、REST、OpenAPI、health/setup 等仍受原 allowIP ACL 约束。
- [ ] 无 Origin 的 Codex HTTP MCP 客户端通过 API Key 完成 initialize、tools/list、资源读取和只读 SQL 查询。
- [ ] 非白名单 Host、非白名单/格式错误/多值 Origin、缺失/撤销/过期 API Key 均被拒绝；管理员 JWT 不能用于公网 MCP。
- [ ] 角色权限和数据源范围即时生效，日志记录操作审计字段且不含密钥、DSN、SQL 参数或敏感结果。
- [ ] SQL Server、PostgreSQL 使用隔离测试库完成读取及经授权的写入回归。
- [ ] SQLite、JWT Secret、管理员、API Key、角色及数据源在重启和回收后保持不变。
- [ ] IIS/Nginx/TLS、防火墙与公网网络路径完成真实现场验收并留存证据；未完成前不批准公网开放。

