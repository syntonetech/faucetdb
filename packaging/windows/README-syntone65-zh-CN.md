# Faucet v0.1.15-syntone.6.5-rc2（Windows x64）

这是 SyntoneTech 维护的 Faucet 分支候选版本，供审核和生产升级准备使用，尚未正式发布。未经管理员批准不得部署生产实例。

Faucet 可将 SQL 数据库连接为 REST API 和 MCP 服务。管理界面已嵌入 `faucet.exe`，服务端不需要 Node.js。本压缩包面向项目现有的 IIS HttpPlatformHandler 启动方式，不会安装 IIS、Nginx 或 Windows 服务。

## 压缩包内容

- `faucet.exe`：包含嵌入式管理界面的 Windows x64 服务端。
- `Start.bat`、`web.config`、`nginx-faucet.conf`：部署示例，使用前请先审核。
- `faucet.yaml.example`：服务配置示例。数据源通过管理界面/API 管理，不从此 YAML 示例加载。
- `README.md`、`README.zh-CN.md`、`WINDOWS-DEPLOYMENT.md`、`CHANGELOG.md`、`SECURITY.md`、`NOTICE`、`LICENSE`。
- `KNOWLEDGE-ADMINISTRATION.md` 和业务知识 JSON Schema/示例。
- `Production-Upgrade/`：只读预检、完整备份与 SHA-256、升级后验收、完整回退脚本和生产操作手册。现场管理员必须核实每个路径后再执行。
- `sbom-runtime.cdx.json`、`sbom-build-dev.cdx.json`、`build-record.json`、`git-commit.txt`、`checksums.txt` 和 `THIRD-PARTY-LICENSES.csv`。
- `THIRD-PARTY-NOTICES.md` 以及 `licenses/` 下的 runtime 依赖原始许可证文件。
- EXE 和 ZIP 文件旁附有 `.sha256` 校验文件。

## 候选版本变更

- 同步固定 upstream `main` 提交中有关数据源暂停、恢复和重连的生命周期修复；提交见 `CHANGELOG.md`。
- 管理员可永久删除已撤销的 API Key。仍处于启用状态的 Key（包括仅已过期但未撤销的 Key）必须先撤销；删除后的 Key 会继续认证失败。
- 管理员可永久删除已停用且没有任何 API Key 记录关联的角色。不会因删除角色而删除密钥；永久删除会写入不含密钥材料的审计记录。
- 业务知识管理显示有意义的中英文类别和子类型，底层 A–E 编码及 API/JSON 契约保持兼容。
- MCP 工具及参数说明提供中英文版本，并补齐管理界面中的国际化文案。
- 已保存的 SuposMain `ReadALL` 角色不会在升级中自动修改；升级后需由管理员单独为 SuposMain 添加 `_knowledge` GET 和 `_knowledge/*` GET。权限不包含知识写入，也不适用于其他数据源。

## 候选校验与生产准备

1. 根据 `.sha256` 文件校验下载的 ZIP 和 EXE。核对 `checksums.txt`，并确认 `git-commit.txt` 与 `faucet.exe version --json` 输出一致。
2. 阅读 `SECURITY.md`、`WINDOWS-DEPLOYMENT.md` 和 `Production-Upgrade/PRODUCTION-UPGRADE.md`，核对固定版本、Commit、SHA-256、配置路径和回退来源。
3. 包内生产脚本供管理员在获批维护窗口现场执行。制作候选包期间不会连接生产、部署或停止服务。

默认管理员监听用于本机初始化。允许远程访问前，应在前置位置部署经过认证的反向代理。请限制数据目录和配置目录的文件系统访问权限。

## 兼容和回退

启动时会在现有业务知识 v9 schema 之后应用增量 SQLite v10 迁移。v10 会创建永久删除审计表，不存储密钥材料。使用候选版打开任何现有数据库前，请完整备份 SQLite 数据目录。

如需回退，请按 `Production-Upgrade/PRODUCTION-UPGRADE.md` 关闭入口并停止 Faucet，再从升级前备份恢复 `.6.4` 程序、Config、完整 Data 目录及 IIS/Nginx/启动文件。仅恢复旧 EXE 而保留升级后的 Data 不属于完整回退。

## 来源

这是 [faucetdb/faucet](https://github.com/faucetdb/faucet) 的 SyntoneTech 维护分支。原始 MIT 许可和版权声明均予保留。Go Module 路径以及对外 CLI、REST 和 MCP 标识保持兼容。
