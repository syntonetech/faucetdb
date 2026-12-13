# Faucet v0.1.15-syntone.6.2 内网升级与回退

本包仅供管理员审核。基线为 v0.1.15-syntone.6.1，Commit 140ae4b100b9c545e4827cffbd4fe7a64462369c。未授权部署或公网测试。

## 升级前

1. 取可信渠道交付的 ZIP 摘要并用 Get-FileHash -Algorithm SHA256 比对。解压至独立暂存目录，逐项复核 checksums.txt。运行暂存目录中的 faucet.exe version --json，对照发行报告、SBOM 和完整 Commit。
2. 先在隔离 SQL Server、PostgreSQL、IIS 和代理链复测。确认授权范围、数据类型、取消及长流。管理员批准维护窗口后记录当前进程路径、PID、启动时刻和文件实算 SHA256。
3. 排空请求，停止应用池并确认旧进程退出。备份已核验的旧 EXE、实际 YAML、整个 SQLite Data、Start.bat、web.config，记录唯一备份目录和摘要。

## 切换与验证

只替换 Web 目录下的 faucet.exe。保留原配置、Data、密钥、角色及反代规则。没有 YAML 新键或数据库迁移。复算目标文件 SHA256 后启动，核对进程路径和管理员 GET /api/v1/system/info 中的 version、commit、build_id、started_at。健康探针仍只作存活判断。

使用不同测试身份复查十个 MCP 工具、短名和限定名、越权拒绝、部分授权日志与脱敏。检查旧协议 GET 首包及 30 秒心跳，持续超过五分钟并验证断线和 DELETE。按 2026-07-28 协议核对 GET/DELETE 405。比对应用、IIS、Nginx 和客户端时间线。保留访问边界，禁止直接开放管理、健康、REST 或文档接口。

## 回退到 .6.1

启动失败、摘要不符、权限或精度异常、SSE 或审计回归时停止放量，排空、停池、确认进程退出。恢复本次备份的 .6.1 EXE，复算文件哈希后重启并复核旧版本、健康、身份与读路径。Data 和配置保持原位，若受损则单独评估一致性恢复，避免覆盖新密钥或撤销记录。回退后使用短名称并继续跟踪旧版长流超时。
