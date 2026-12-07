# 构建与部署入口

中心与 Agent 共用发布镜像 `rtc-stress-console:1.0-20261201-clean-defaults`。完整离线发布目录为 `console/dist/releases/1.0-20261201-clean-defaults/`。

- [部署说明](../docs/deployment.md)：离线导入、角色配置、启动、数据与升级。
- [功能使用说明](../docs/usage.md)：场景、素材、配额、任务、会议与监控。
- [压测机制与方案](../docs/stress-plan.html)：可直接离线打开的 HTML。

## 源码构建

在 console 目录执行，需要 Go、Node.js、Docker、curl、unzip 和 SHA256 工具：

    make image IMAGE_TAG=1.0

构建会生成中心、会议 CLI、SDK Worker 与前端，并打包默认配置、res 中的三份 Opus 及内嵌 Netdata。

| 文件 | 用途 |
| --- | --- |
| Dockerfile | 构建完整运行镜像 |
| Dockerfile.worker | 编译 Linux SDK Worker |
| Dockerfile.update | 在完整基础镜像上同时更新主程序、SDK Worker、会议 CLI、前端与默认配置 |
| fetch-agora-sdk.sh / fetch-netdata.sh | 获取并校验固定版本依赖 |
| compose.yaml / .env.center.example / .env.agent.example | 按 center 或 agent 角色部署 |
| defaults | 新数据目录的场景、会议与素材默认配置 |
