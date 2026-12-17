# Faucet v0.1.15-syntone.6.2 Windows amd64

本发行包为企业 Fork 候选版本。`faucet.exe` 内嵌 Web UI，服务器不需要 Node.js。
运行 `faucet.exe version --json` 可核对版本、构建 Commit 和 Go 版本。

## ZIP 内容

- `faucet.exe`：Windows amd64 单文件程序及嵌入 UI。
- `Start.bat`、`web.config`：IIS HttpPlatformHandler 启动配置；保留 `stdin=NUL` 和动态 `HTTP_PLATFORM_PORT`。
- `faucet.yaml.example`：完整、无密钥的 YAML 配置模板；安装后复制到 `C:\Faucet\Config`。
- `nginx-location.conf`：Nginx 样例；使用现有审核过的管理端 IP ACL。
- `WINDOWS-DEPLOYMENT.md`：现场升级、回退及验收步骤。
- `LICENSE`、`NOTICE`、`sbom.json`、`checksums.txt`：许可、组件清单和包内 SHA256。

## 升级

从 .6.1 升级时只替换 EXE。不得覆盖现有配置、角色、密钥和 SQLite Data。详见 WINDOWS-DEPLOYMENT.md。模板仅供对照。本包未经生产或公网验收。

SQL Server 与 PostgreSQL 可用短名或配置 Schema 下的 schema.table，分别引用两段，沿用短名权限。禁止跨库、其他 Schema、带引号或含实际点号的名称。审计用 authorization_summary 判断批量授权，authorization_result 保持原判定口径。管理员通过现有 /api/v1/system/info 查看构建身份，文件 SHA256 需单独实算。
