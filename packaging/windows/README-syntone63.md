# Faucet v0.1.15-syntone.6.3 Windows amd64 候选版

正式迁移须管理员审核。核验 ZIP 的外部摘要及 checksums.txt，核对 faucet.exe version --json。首次部署请阅读 WINDOWS-DEPLOYMENT.md。保留 .6.2 数据格式与现有 IIS 启动文件，未引入新工具。

- Schema Resource 支持 limit、offset、schema 和 include_columns。默认及参数页均按结构读取权限执行。
- SQL Server 单对象主键元数据按已配置 Schema 与对象定位。
- 可选 WinSW + Nginx 直代，WinSW 不随包分发。二进制来自官方发行且校验 SHA256。原 IIS 路径下的流式转发问题不能仅靠替换 Faucet EXE 消除。
