# Faucet v0.1.15-syntone.6.4 Windows amd64 候选包

`faucet.exe` 内嵌管理界面；服务端不需要 Node.js。包面向现有 IIS HttpPlatformHandler 架构，不包含 Nginx/IIS 改造或 Windows Service 安装脚本。

## 包含内容

- `faucet.exe`：Windows amd64 程序及嵌入式 UI。
- `Start.bat`、`web.config`：沿用现有 IIS HttpPlatformHandler 启动方式。
- `faucet.yaml.example`：沿用当前无凭证配置样例。本版不从 YAML 加载数据源池/查询超时设置。
- `README.md`、`WINDOWS-DEPLOYMENT.md`、`CHANGELOG.md`、`SECURITY.md`、`NOTICE`、`LICENSE`。
- `sbom.json`、`git-commit.txt`、`checksums.txt`。

## 本版功能

管理员可对数据源配置最大连接 10、最大空闲连接 2、生命周期 300 秒、空闲回收 60 秒；数据库连接 timeout（支持驱动）、默认查询 30 秒、最大查询 120 秒。配置在管理界面高级配置中，默认折叠；池和超时配置均可通过管理员 API 创建/读取/部分更新。

管理员还可编辑 API Key 的显示名称和说明，不需要重新生成密钥；密钥身份、角色权限、有效期和撤销状态保持不变。数据源、角色和 API Key 均支持业务说明，管理界面中英文提示并可显示或清除中文说明。

本版升级会自动执行 SQLite v6/v7/v8 增量迁移。升级前备份 `Data`。回退 `.6.3` 需恢复预升级 Data 备份后换回旧 EXE，不能只换 EXE。见 `WINDOWS-DEPLOYMENT.md`。

候选包尚未安装到生产环境；数据库驱动取消和目标 IIS 环境需隔离验收。此包不代表公网开放批准。
