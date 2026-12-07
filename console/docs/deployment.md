# 部署说明

本次发布使用 `rtc-stress-console:1.0-20261201-clean-defaults`，应用版本为 1.0.0。目标机器为 Linux amd64，需安装 Docker Engine 和 Docker Compose v2.23.1 或以上版本。

中心和 Agent 使用同一镜像。中心在一个容器、同一主后端进程中提供 RTC 与会议功能；各容器内置 Netdata。

## 1. 导入镜像

将完整发布目录 `1.0-20261201-clean-defaults/` 复制到每台目标机器（包括隐藏文件 `.env.center.example` 和 `.env.agent.example`）。在该目录执行以下命令。

    sha256sum -c SHA256SUMS
    docker load -i rtc-stress-console-1.0-20261201-clean-defaults-linux-amd64.tar.gz
    docker image inspect --format '{{.Os}}/{{.Architecture}} {{len .RootFS.Layers}} layers' rtc-stress-console:1.0-20261201-clean-defaults

导入后应显示 `Loaded image: rtc-stress-console:1.0-20261201-clean-defaults`，检查结果应为 `linux/amd64 104 layers`。压缩包包含全部镜像层，可直接用于空镜像库。

首次部署时按下面的机器角色复制一份模板。升级已有服务时，沿用原来的部署目录和 `.env`。

## 2. 一个中心和四个 Agent 的部署示例

假设在同一网络部署五台 Linux 机器，中心地址为 `10.20.0.10`。先在每台机器上完成第 1 节的校验和导入，再进入各自的发布目录操作。下表 IP 仅用于举例，部署时换成实际地址。

| 机器 | 角色 | 复制为 `.env` 的模板 | `NODE_ID` | `NODE_ADDRESS`（本机地址） |
| --- | --- | --- | --- | --- |
| A | 中心，同时在本机执行任务 | `.env.center.example` | 固定为 A，无需填写 | `10.20.0.10` |
| B | Agent | `.env.agent.example` | `B` | `10.20.0.12` |
| C | Agent | `.env.agent.example` | `C` | `10.20.0.13` |
| D | Agent | `.env.agent.example` | `D` | `10.20.0.14` |
| E | Agent | `.env.agent.example` | `E` | `10.20.0.15` |

**先部署中心 A。** 在 A 上执行 `cp .env.center.example .env`，编辑 `.env` 中的以下配置，保留模板中的镜像标签和卷名。

```dotenv
COMPOSE_PROFILES=center
NODE_ADDRESS=10.20.0.10
CONSOLE_PORT=8801
CENTER_DATA_DIR=./data/center
```

在 A 上启动并确认中心就绪。

```bash
docker compose config --quiet && docker compose up -d center
docker compose ps
curl -fsS http://127.0.0.1:8801/healthz
```

**再部署 B、C、D、E。** 在这四台机器上各执行一次 `cp .env.agent.example .env`。每台按表格填写自己的 `NODE_ID` 和 `NODE_ADDRESS`。四台都使用同一个 `CENTER_URL` 连接 A。下面是 C 的 `.env` 示例。

```dotenv
COMPOSE_PROFILES=agent
NODE_ID=C
NODE_ADDRESS=10.20.0.13
CENTER_URL=ws://10.20.0.10:8801/ws/agent
```

分别在 B、C、D、E 上执行以下命令。第一行从当前 Agent 检查到中心的连通性。

```bash
curl -fsS http://10.20.0.10:8801/healthz
docker compose config --quiet && docker compose up -d agent
docker compose ps
```

如果中心使用自定义端口，请同步修改四台 Agent 的 `CENTER_URL` 和上述检查命令。以后增加执行机时，沿用 Agent 模板和同一个中心地址，为新机器分配唯一的 `NODE_ID`，并填入新机器的 `NODE_ADDRESS`。

配置了 `NODE_ADDRESS` 的节点在“节点管理”中以只读方式显示该地址。留空时中心沿用已保存的地址，新发现的 Agent 使用 WebSocket 来源 IP。修改已有节点的地址后，等任务结束，再在该机运行 `docker compose up -d --force-recreate center`（中心）或 `docker compose up -d --force-recreate agent`（执行机）。

## 3. 验收

在示例环境中访问 `http://10.20.0.10:8801`，打开“执行机器 → 节点管理”。A 应显示为“中心与执行”，B、C、D、E 应显示在线。逐一核对五行节点地址与上表相符，每个节点同步完成后应有 3 份素材。

页面与 Agent 共用中心 TCP 8801。Agent 主动建立 WebSocket，连接建立后双向传递指令与上报；中心无需反向连接 Agent 的监听端口。节点还需能访问配置的 RTC 与会议业务服务。

新数据目录只展示中心本机和实际上报的 Agent。机器配额初始为空，请添加本次任务要用的执行机器。基础配置的 AP 证书域名为 `ap.434183.agora.local`。首次使用会议功能时，在“速率与环境设置”输入并保存目标会议服务的 HTTP(S) 根地址。已有保存配置优先。换环境时在启动任务前核对节点与 UID 分配、RTC App ID、AP、证书、会议服务地址和日志接收域名。启动服务不会自动启动压测或入会。

### 功能验收

- 在中心执行 `curl -fsS http://127.0.0.1:8801/healthz`（自定义端口时相应调整）。在“执行机器 → 节点管理”核对各 Agent 的在线状态、节点地址与素材数量。已退役的离线节点可从此处删除，Agent 再次连接后会被重新发现。
- 在“场景配置 → SDK 与连接参数”核对 SDK 日志上传的域名、路径、端口和 HTTPS。需要上传时填入目标环境的接收服务，保存后新任务使用 INFO 日志；在接收端确认实际到达。
- 启动一场 Go SDK 压测，在“执行机器 → 音频诊断”选频道、本地 UID 和可选的远端 UID，点击“开始诊断”。“结束诊断”停止采样并保留曲线，“清理数据”清空当前页面的采样历史。轮次交替时应在目标远端 UID 发言期间检查其音轨。

## 4. 数据与升级

| 内容 | 保存位置 |
| --- | --- |
| 中心场景、音频、监控历史 | CENTER_DATA_DIR |
| 会议设置 | CENTER_DATA_DIR/meeting/settings.json |
| 执行缓存、Netdata 数据 | .env 中指定的命名卷 |

升级时保留 .env、中心数据目录和原有卷名，导入镜像、修改 RTC_IMAGE 后再次执行 docker compose up -d。重建会重启服务，应先结束正在进行的任务。保留数据时不使用 docker compose down -v。

旧双容器部署迁移：将原会议 settings.json 复制到中心数据目录的 meeting/settings.json，再停用旧会议容器并禁用其自动重启；本机旧 8812 通知地址会自动迁移到中心端口。

常用维护命令：

    docker compose logs --tail 30
    docker compose restart
    docker compose stop

### 中心节点停服与排查

先结束正在运行的压测任务。如果执行 `docker compose down` 后中心容器仍显示 `Up`，在中心节点 A 上查询容器所属的 Compose 项目和启动目录。

```bash
docker inspect -f 'project={{index .Config.Labels "com.docker.compose.project"}} dir={{index .Config.Labels "com.docker.compose.project.working_dir"}}' rtc-stress-console-center
```

例如，输出为 `project=rtc-stress dir=/data/agora/1.0-20261201-clean-defaults` 时，执行下列命令。其他部署请将目录和 `-p` 后的项目名换成实际输出值。`--profile center` 显式启用中心服务，`down` 默认保留命名卷。

```bash
cd /data/agora/1.0-20261201-clean-defaults && docker compose -p rtc-stress --profile center down
```

中心容器的退出宽限期为 70 秒。看到 `Stopping` 时等待命令结束，再检查容器状态。

```bash
docker ps -a --filter name=rtc-stress-console-center
```

只显示表头表示中心容器已移除。若仍显示 `Up`，保留 `down` 的完整输出和上述容器状态以便排查。需要先停服时，可执行 `docker stop -t 70 rtc-stress-console-center`，再用同一条 `docker ps -a` 命令确认状态为 `Exited`。

操作流程见[功能使用说明](usage.md)；架构与发流原理见[压测机制与方案](stress-plan.html)。


## 5. 离线导入排查

如果出现 `mismatched image rootfs and manifest layers`，先在目标机执行 `sha256sum -c SHA256SUMS`，核对导入的确切文件名和本版校验清单。上一版旧包曾在 OCI 清单中遗漏重复层引用。本版 Docker 清单、OCI 清单和镜像配置均保留全部 104 项及原始顺序。校验失败时重新传输本版文件。校验通过但仍有异常时，保留完整导入输出以及 `docker version`、`docker info` 的结果用于定位。
