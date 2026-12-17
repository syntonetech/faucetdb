# Windows 服务候选部署和回退

仅在管理员审核并通过隔离 ARR 门禁后使用。目标拓扑必须保持外部 Nginx 到现有 IIS 的 80 端口、多站点域名绑定不变，再由 IIS ARR/URL Rewrite 定向至 Faucet loopback Windows 服务。候选包不携带 WinSW；从 WinSW 官方 v2.15.0 下载 `WinSW.NET462.exe`，SHA256 固定为 `ebe20e08107b2bb0b27125d22aee432018b1a55f33fb2f4d9acc678328d0515b`，并核对官方发行清单。MIT 许可证。服务测试只在 Windows 11 隔离实验做过，目标 Windows Server/服务账号/补丁需再验。

## 服务管理

使用 PowerShell 7.2+ 管理员终端；目标目录应为管理员控制的新建本地目录，服务名唯一。服务脚本校验 WinSW 和 EXE 哈希，安装时生成服务配置、限制 ACL、注册自动启动；脚本参数必须含明确服务名、绝对目标目录、端口、配置及 SHA256。产品固定 loopback。正式身份应为专用低权限账号并经审核；LocalService 仅是实验身份，不默认 LocalSystem。

```powershell
$svc = '经批准的唯一服务名'
$target = 'C:\Faucet63\Service'
$common = @{ServiceName=$svc; Target=$target}
.\Faucet-Service.ps1 @common -Action Install -WinSW .\WinSW.NET462.exe -Exe .\faucet.exe -ExeSHA256 '来自已核验发行清单的64位SHA256' -Config .\faucet.yaml -Port 8081
.\Faucet-Service.ps1 @common -Action Start
.\Faucet-Service.ps1 @common -Action Status
.\Faucet-Service.ps1 @common -Action Stop
.\Faucet-Service.ps1 @common -Action Restart
.\Faucet-Service.ps1 @common -Action Upgrade -Exe .\next\faucet.exe -ExeSHA256 '新版本可信SHA256'
.\Faucet-Service.ps1 @common -Action Rollback -ExeSHA256 'previous.exe可信SHA256'
.\Faucet-Service.ps1 @common -Action Uninstall
```

安装、升级、回退示例不可照抄目录、身份或摘要。安装先注册服务；单独启动。Data 与 Logs 对服务账号授予最小所需权限。迁移 SQLite 前先停止并确认所有写入者退出，备份 Data 全目录及 sidecar、配置、ACL、密钥来源和哈希；绝不让旧 IIS 实例与服务同时写同一个 Data。日志按大小轮转，运维须监控总目录空间。

## IIS ARR 目标规则（未验证，不可直接用于生产）

`IIS-ARR-SITE-CONFIG.template` 是严格匹配 Faucet 主机名并固定指向 `http://127.0.0.1:8081` 的**站点级示例**。`Test-FaucetARRPrereq.ps1` 只读检查明确站点、服务、端口和模块，不会安装模块、启用服务器级代理、修改站点或配置。ARR 官方反向代理要求服务器级开启代理；这可能影响其他网站，因此部署前先检查全局设置并对其它 IIS 网站做回归。主机名、Host 传递、可信转发头、Authorization、Origin、Session/协议头、TLS 终止及取消行为须在 IIS 克隆实际验证。未匹配 Host 不得被重写到 Faucet；需由现有站点绑定/默认站点策略失败关闭。禁止全局 catch-all 及开放代理。

本候选没有生产 ARR 验收证据。必须先在隔离 Windows Server 多站点副本中使用独立 Go SSE 和 Faucet，完成 90 秒、10 分钟、30 分钟、并行 POST、DELETE、断开释放和全部 IIS 网站回归；不通过则不迁移。所有外部仍只访问现有 Nginx/IIS 80 端口；Faucet 不加防火墙规则。

## 迁移审批与回退

迁移前由 IIS 管理员确认现有 IIS 是否执行 Windows/匿名认证、URL/IP ACL、Request Filtering、限流、压缩、审计、管理路径保护和 TLS/重定向。先备份全局 IIS 配置、目标站点 web.config/bindings/ACL、外部 Nginx、应用池身份及当前 .6.2 文件，核实可恢复。站点 ARR 模板需经审查后才放入 Faucet 站点，保持其他站点及 binding 不变。外部 Nginx 仍只转到既有 IIS:80。

获批维护窗口先排空并停止旧 HttpPlatformHandler 应用池，核实旧 PID 退出；备份后安装/启动 Windows 服务，检查回环监听、端口无冲突、`/healthz`、管理员版本、EXE SHA、Data 路径和服务身份。添加站点规则后，经本机 IIS 与完整外部 Nginx 域名各自验证管理页面隔离、REST、Resource、MCP POST/GET/DELETE、多个授权身份、Host/Origin/代理头和 SSE；同时回归全部 IIS 网站和未知域名。不得因为测试失败扩大数据库/应用权限或临时开放公网端口。

故障时先撤流、移除目标站点规则、停服务并确认子进程与 SQLite 写锁释放，按管理员批准顺序恢复旧 .6.2 HttpPlatformHandler 文件/配置和目标站点路由。ARR 安装与服务器级启用的回退只能使用预先验证的全局 IIS 备份，由 IIS 管理员执行，再回归所有网站。恢复前核查迁移期间的密钥/角色/路由变更，不能回滚覆盖安全撤权。当前 ARR 门禁未满足，以上切换和回退流程尚未在 Windows Server/IIS 副本演练。
