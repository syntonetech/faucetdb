# Windows IIS HttpPlatformHandler 升级和回退（.6.4 候选）

本说明仅供管理员审核。没有执行生产部署。本版保持现有 IIS HttpPlatformHandler 与上游边界及 `Start.bat` 启动行为。随包 `web.config` 与 Nginx 示例在管理知识导入路径允许最多 32 MiB；MCP 请求体限制仍为 1 MiB。IIS/HttpPlatformHandler/Nginx 实际部署链尚未完整实测。

## 升级前检查

1. 核对 ZIP/EXE SHA256、包内 `checksums.txt` 和 `git-commit.txt`；运行候选 EXE `version --json` 确认版本/提交。
2. 确认实际 `--data-dir`、YAML 路径、IIS 程序池和 NTFS ACL。备份当前 EXE、实际 YAML、`Start.bat`、`web.config` 和**整个** `Data` 目录；保证 SQLite WAL/SHM 备份一致。
3. 维护窗口停止 Faucet 应用程序池，确认对应进程退出后才备份和替换。

## 升级

部署只需替换 Web 目录的 `faucet.exe`，保留原配置、启动脚本、IIS 配置及 SQLite 数据路径。UI 已内嵌。启动 .6.4 时自动应用 SQLite v6/v7/v8/v9 迁移；v9 在一个事务中增加独立业务知识表与索引，不改写旧迁移；五个已有数据源的四个池列不做批量更新。v8 为数据源和 API Key 添加空的说明字段，v9 不写入业务知识记录。YAML 示例不参与数据源设置，不需要覆盖或复制到真实 YAML。

启动后检查 `/healthz`、`/readyz`、管理员版本信息；在数据源页面重新打开五个数据源，核对池参数为 10/2/300/60，并检查 timeout 配置显示。完成隔离环境 API Key、角色、MCP 工具和驱动取消验收后，才由管理员决定生产开放。

以下操作示例需替换 `$web` 和 `$backup` 为实际已审核绝对路径。不要将临时目录直接复制进生产；升级命令需要管理员维护窗口：

```powershell
$web = 'C:\Faucet\Web'
$backup = 'C:\Faucet\Backup\pre-6.4-YYYYMMDDHHMMSS'
Import-Module WebAdministration
Stop-WebAppPool -Name Faucet
$p = @(Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" | Where-Object { $_.CommandLine -like '*C:\Faucet\Web\faucet.exe*' })
if ($p.Count) { throw 'Faucet 仍在运行；不要备份或替换文件。' }
New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath 'C:\Faucet\Data' -Destination (Join-Path $backup 'Data') -Recurse
Copy-Item -LiteralPath 'C:\Faucet\Config\faucet.yaml' -Destination (Join-Path $backup 'faucet.yaml')
Copy-Item -LiteralPath (Join-Path $web 'faucet.exe') -Destination (Join-Path $backup 'faucet.exe')
Copy-Item -LiteralPath (Join-Path $web 'Start.bat') -Destination (Join-Path $backup 'Start.bat')
Copy-Item -LiteralPath (Join-Path $web 'web.config') -Destination (Join-Path $backup 'web.config')
Copy-Item -LiteralPath 'C:\Staging\faucet.exe' -Destination (Join-Path $web 'faucet.exe') -Force
Get-FileHash -LiteralPath (Join-Path $web 'faucet.exe') -Algorithm SHA256
& (Join-Path $web 'faucet.exe') version --json
Start-WebAppPool -Name Faucet
```

## 回退至 .6.3

v6/v7/v8/v9 迁移为 SQLite 增加配置及独立业务知识结构。基线 .6.3 使用 `SELECT *` 扫描旧的配置表结构，不能读取新增列。停止进程后先将预升级备份中的完整 `Data` 恢复，再恢复 .6.3 EXE；不要只更换 EXE。若 .6.4 上已发生知识、Key/角色/服务等配置写入，恢复备份会撤销这些变更，须在回退窗口冻结管理写入或单独处理。

知识维护 API、Admin 审核流程和 Agent 批量导入示例见包内 `KNOWLEDGE-ADMINISTRATION.md`；交换格式见包内 `Faucet-Business-Knowledge-1.0.0.schema.json` 与 `.example.json`。

```powershell
Import-Module WebAdministration
Stop-WebAppPool -Name Faucet
$p = @(Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" | Where-Object { $_.CommandLine -like '*C:\Faucet\Web\faucet.exe*' })
if ($p.Count) { throw 'Faucet 仍在运行；不要恢复 Data。' }
Rename-Item -LiteralPath 'C:\Faucet\Data' -NewName ('Data-failed-6.4-' + (Get-Date -Format yyyyMMddHHmmss))
Copy-Item -LiteralPath 'C:\Faucet\Backup\pre-6.4-YYYYMMDDHHMMSS\Data' -Destination 'C:\Faucet\Data' -Recurse
Copy-Item -LiteralPath 'C:\Faucet\Backup\pre-6.4-YYYYMMDDHHMMSS\faucet.yaml' -Destination 'C:\Faucet\Config\faucet.yaml' -Force
Copy-Item -LiteralPath 'C:\Faucet\Backup\pre-6.4-YYYYMMDDHHMMSS\faucet.exe' -Destination 'C:\Faucet\Web\faucet.exe' -Force
Copy-Item -LiteralPath 'C:\Faucet\Backup\pre-6.4-YYYYMMDDHHMMSS\Start.bat' -Destination 'C:\Faucet\Web\Start.bat' -Force
Copy-Item -LiteralPath 'C:\Faucet\Backup\pre-6.4-YYYYMMDDHHMMSS\web.config' -Destination 'C:\Faucet\Web\web.config' -Force
Start-WebAppPool -Name Faucet
```

执行恢复后核对 Data ACL、旧版本、服务就绪、Key/RBAC 和管理界面。先在隔离部署副本演练完整备份/恢复流程。
