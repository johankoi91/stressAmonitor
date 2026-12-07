# stressAmonitor

stressAmonitor 用于在目标 RTC 环境中发起音视频压测，观察连接、媒体收发和机器负载。多机压测从 `console/` 开始。只想验证一条音视频链路时，可以用 `sample_send/` 在 Linux 上发布音视频，再用 `rtc-demo/` 的浏览器客户端加入同一频道试听、观看。

## 按任务选择模块

| 想做什么 | 使用哪个模块 | 从哪里开始 |
| --- | --- | --- |
| 分配多台机器的频道和 UID，批量入频道、发音频、监控资源并导出报告 | `console/` 分布式压测控制台 | [部署说明](console/docs/deployment.md) · [操作手册](console/README.md) |
| 在一台 Linux 机器上用固定素材发流，快速验证接入参数、频道和订阅 | `sample_send/` 原生 RTC 工具，包含 Linux amd64 可执行文件、运行库、WAV 和 180p H.264 样本 | [单机发流命令和 Docker 用法](sample_send/README.md) |
| 用真实浏览器通话、订阅压测音视频，或单独测试 RTM 消息 | `rtc-demo/` Web 示例服务，提供 RTC/RTM 页面和 RTC Token 接口 | [Demo 启动与示例入口](rtc-demo/README.md) |

## 第一次运行多机压测

1. **部署中心和执行节点。** 在 Linux amd64 机器上部署一个 center。它提供 Web 页面、任务 API，也可承担本机配额。其余执行机以 Agent 身份启动，每台使用唯一的节点 ID，主动连接中心的 `ws://<中心地址>:8801/ws/agent`。浏览器打开 `http://<中心地址>:8801`，在「执行机器 → 节点管理」确认参与节点在线。镜像标签使用本次发布包中的实际值。[部署步骤与环境变量](console/docs/deployment.md)
2. **配置环境和负载。** 在「场景配置 → 基础配置」填写 App ID、Local AP 和证书域名。在「上传音频素材」准备发流文件，在「机器与配额」设置运行时长、起始频道、各节点的频道范围、UID 基值、发收人数和进程容量。核对总 PCU 等于频道数乘以每频道人数，同频道内的 UID 须唯一。
3. **选择报告目标并启动。** 在「压测报告」选择要记录资源曲线的在线机器，保存配置，再到「任务总览 → 开始压测」启动。首次可用 1 个频道、1 个发流 UID 和 1 个接收 UID，确认入频道和音频接收后再增加负载。
4. **观察运行结果。** 「worker分配情况」可展开查看每个进程承担的频道和 UID。「Local/RemoteStats」可按频道、本地 UID 和远端 UID 采集音频回调。「执行机器 → 资源监控」显示主机 CPU、内存和网络流量。结束后在「压测报告」导出可离线打开的 HTML。[监控与报告](console/README.md#监控与报告)
5. **按需验证会议业务。** RTC 任务将频道和成员清单交给内置会议模块。需要验证业务入会时，先配置目标会议服务，再在「会议入会」手动开始，逐成员查看业务请求和结果。[会议流程](console/README.md#会议入会)

## 遇到问题时查哪里

| 现场现象 | 可核对的证据 |
| --- | --- |
| Agent 没出现在节点列表 | 核对节点 ID 和 `CENTER_URL`，从 Agent 所在机器访问中心 `/healthz`，确认能连通配置的端口。 |
| 部分连接入频道失败 | 打开「任务总览 → 任务诊断」，按节点、频道和 UID 查看 SDK 方法或回调原名、返回值或原因码。批量异常可按原因码展开。复制诊断摘要或导出 JSON，并用任务号对照 center 容器日志。 |
| UID 已连接，但听不到声音 | 在接收端的「Local/RemoteStats」选择对应发流 UID，核对发言窗口内的音轨码率和接收字节。要确认实际听感，用浏览器 Demo 加入同一环境、同一频道并订阅。 |
| 会议页面显示成员失败 | 在「会议入会」查看该成员失败的具体请求、HTTP 状态和业务码。RTC 入频道回调与会议业务回执分别记录。 |

## 开发与代码导航

- **控制台前端**使用 React 和 TypeScript。页面路由、任务总览、场景配置、执行机器、报告和会议入口均在 [console/frontend/src](console/frontend/src/)。
- **控制台后端**使用 Go。`control` 负责中心调度，`scenario` 生成分配计划，`agent` 与 `wire` 处理节点连接和消息，`worker` 管理压测进程，`monitor` 采集监控数据，`meeting` 执行会议业务。[后端模块](console/backend/internal/) · [中心与 SDK Worker 启动入口](console/backend/cmd/)
- **SDK 和素材**方面，Linux Go SDK Worker 实际使用的绑定由后端 `go.mod` 指向 `third_party/agora-go`。控制台内置 Opus 音频放在 `console/res/`。[SDK 依赖配置](console/backend/go.mod) · [音频素材](console/res/)
- **部署和本地开发**使用 Compose 模板、Dockerfile 和 Makefile。要在本机查看后台，准备 Go 1.24 或兼容版本、Node.js 和 npm，从仓库根目录运行下列命令，再访问 `http://127.0.0.1:8801`。本地数据写入 `console/.local/`。实际运行 Linux SDK 压测请按上面的容器部署流程准备执行节点。[构建入口](console/Makefile) · [Compose 配置](console/deploy/compose.yaml)

  ```sh
  make -C console build
  make -C console serve
  ```

浏览器 Demo 独立启动，默认使用 HTTPS 8800 端口。本机调试可在 `rtc-demo/` 下执行 `TLS_ENABLED=false go run -mod=vendor .`，打开 `http://localhost:8800/`。生成 RTC Token 需要 Python 3，真实通话需配置目标环境的接入参数。[Demo 使用说明](rtc-demo/README.md)
