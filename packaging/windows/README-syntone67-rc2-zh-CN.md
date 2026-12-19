# Faucet v0.1.15-syntone.6.7-rc2（Windows x64）

此候选版仅供隔离环境审核和安装测试，尚非正式发行版，也未获准部署到生产环境。

本候选版完善角色权限目录释义、权限比较、底层规则管理及权限预览。详情见 `CHANGELOG.md`。Faucet 通过 REST 和 MCP 暴露 SQL 数据源，管理界面已嵌入 `faucet.exe`，目标机器无需 Node.js。压缩包包含配置示例、业务知识 Schema 与示例、第三方许可证、校验和、构建记录，以及运行时和构建/开发依赖的 CycloneDX SBOM。

测试前请核对旁边的 `.sha256` 文件及 `checksums.txt` 中的全部条目，并使用复制的配置和隔离的数据目录。请先阅读 `WINDOWS-DEPLOYMENT.md` 和 `UPGRADE-AND-ROLLBACK.md`。此候选版不会安装 IIS、HttpPlatformHandler、Nginx 或 Windows 服务。
