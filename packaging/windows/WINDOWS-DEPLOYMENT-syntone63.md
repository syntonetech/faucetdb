# Windows 候选部署、升级与回退

仅限管理员审核后执行。沿用 IIS 时停池、确认退出、冷备 Web、Config、Data 与 ACL，实算旧包和新包哈希，只替换 EXE，启池并复核原路由。失败时停池恢复原 EXE。SSE 转发仍需独立解决。

## 独立服务

从 [WinSW 官方 v2.15.0](https://github.com/winsw/winsw/releases/tag/v2.15.0) 取得 WinSW.NET462.exe，核对官方 SHA256 和脚本固定摘要。WinSW 使用 MIT 许可，另行下载并审核。该文件依赖 .NET Framework 4.6.2+，仅用于目标 OS 仍支持且已更新的 Framework（实验为 4.8.1）。截至 2026-12，本版自包含 x64 所用 .NET 8 已到支持期末，不选用。不得仅依赖文件名或不受信任的本地摘要。目标机核对操作系统和安全基线，使用管理员 PowerShell 7.2+。脚本安装要求全新本地目录，父目录须由管理员控制，不能位于用户可改写的位置。不要在运行目录中执行安装脚本。模板由脚本在新目录生成，程序和 YAML 仅供服务读取。LocalService 为共享低权限账号；有多租户隔离要求时采用经安全审核的专用账号和 ACL，勿直接套用共享身份。核实登录权、网络身份、NTFS、AppLocker 及日志配额。

示例变量请由管理员填写。可信哈希来自独立核验的发行清单。以下动作按需单独执行。

```powershell
$instance = @{ServiceName=$approvedName; Target=$newAbsoluteDirectory}
.\Faucet-Service.ps1 @instance -Action Install -WinSW $verifiedWrapper -Exe $newExe -ExeSHA256 $trustedHash -Config $reviewedYaml -Port $loopbackPort
.\Faucet-Service.ps1 @instance -Action Start
.\Faucet-Service.ps1 @instance -Action Status
.\Faucet-Service.ps1 @instance -Action Restart
.\Faucet-Service.ps1 @instance -Action Stop
.\Faucet-Service.ps1 @instance -Action Upgrade -Exe $nextExe -ExeSHA256 $nextTrustedHash
.\Faucet-Service.ps1 @instance -Action Rollback -ExeSHA256 $oldTrustedHash
.\Faucet-Service.ps1 @instance -Action Uninstall
```

安装只注册，启动类型为自动，维护中须防重启抢占。升级和回退均启动服务，保留一代 previous.exe；升级起不来会尝试恢复。卸载保留目录和数据。启停前验证文件、服务路径和身份，不跨目录复制 instance.json。命令行显式前台运行，固定本机回环端口；Data 内 SQLite 及辅助文件必须可写。仅在停止全部写入进程后迁入完整一致备份，保留受限 ACL。禁止多实例并写，禁止复制生产数据至实验机。

## 接入与切换

先核对 IIS 有效身份验证、IP 限制、证书、请求筛选、管理路径及审计。安全控制无等价替代时勿切换。nginx-location.conf 仅是已授权站点的示例，保留 TLS、原访问范围、限流和非 MCP 路径控制。YAML 明确允许外部 Host 及实际需要的 Origin。仅从可信代理重建来源信息。若跨服务器，默认回环模板不能直接使用。采用隔离内网专用地址、仅允许代理源、双向认证加密隧道或验证证书的 TLS 上游，不向公网开放应用端口。

先在独立 Data 验证，维护窗口排空，停旧站点，核实退出、冷备、迁入、校验版本和 SQLite 所有者，再切反代。验收 healthz、管理员版本、MCP 初始化、并发 POST、旧 GET 心跳、DELETE、405、REST、Resource、角色隔离、审计与日志轮转。记录 PID、端口、EXE SHA256。失败时撤流、停服务并确认无子进程，恢复旧路由、原 IIS 配置及 .6.2 文件，核对数据一致性及期间权限变更再恢复原站点。不得直接以旧角色快照覆盖新撤权。先保留故障证据，确认回退后再卸载服务。