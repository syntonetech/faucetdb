# Faucet v0.1.15-syntone.6.3 Windows amd64 候选版

此包用于管理员审核和隔离预发。正式目标为外部 Nginx:80 → 现有 IIS:80 多站点域名路由 → ARR/URL Rewrite → Faucet Windows 服务（127.0.0.1:8081）。不得将候选服务端口开放给网络，也不得将外部 Nginx 配成直连 Faucet。

先核对 ZIP SHA256、checksums.txt 和 `faucet.exe version --json`，阅读 `WINDOWS-DEPLOYMENT.md`。WinSW 不随包分发。ARR 站点模板与只读 IIS 预检脚本仅供审核，未经真实 Windows Server IIS ARR SSE 与多站点回归，不可应用于生产。

- Schema Resource 参数支持 limit、offset、schema、include_columns；默认和参数访问依据读取内容统一执行 Schema 权限。
- SQL Server 单对象主键元数据按 Schema 和对象身份查询。
- 旧 HttpPlatformHandler 托管文件不属于 Windows 服务部署；无需保留旧 HttpPlatformHandler web.config 或 Start.bat。
