# Faucet v0.1.15-syntone.6.6-rc1（Windows x64）

这是供隔离环境审核和安装测试使用的 SyntoneTech Windows x64 候选版，尚非正式发行版。本轮授权不包含生产部署。

Faucet 通过 REST 和 MCP 暴露 SQL 数据源。管理界面已嵌入 `faucet.exe`，目标机器无需安装 Node.js。压缩包附带 `Start.bat`、`web.config` 和 `nginx-faucet.conf` 示例，使用前请核对路径和安全配置。

压缩包包含程序、配置示例、知识 Schema 与管理说明、第三方许可证、变更记录、校验和、构建记录及 CycloneDX SBOM。安装前请使用旁边的 `.sha256` 文件校验。

隔离环境验收请参阅 `WINDOWS-DEPLOYMENT.md`；备份及回退步骤见 `UPGRADE-AND-ROLLBACK.md`。此候选版不会安装 IIS、HttpPlatformHandler、Nginx 或 Windows 服务。

