import { useState } from "react";
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Card,
  Col,
  Drawer,
  Progress,
  Row,
  Skeleton,
  Space,
  Statistic,
  Steps,
  Tag,
} from "antd";
import { Icon, StateTag } from "./Controls";
import { hasTaskIssues } from "./taskHealth";
import ConfigurationSummary from "./ConfigurationSummary";
import {
  allocationsFor,
  nodeColor,
  nodeLabel,
  nodeOrdinal,
  requiredUIDs,
  terminal,
  channelPopulation,
  totalPublishers,
  type Config,
  type Host,
  type NodeState,
  type Plan,
  type Task,
} from "../types";
import { bandwidth } from "../format";
import type { HostTelemetryData } from "./useHostTelemetry";
interface Props {
  config: Config;
  plan: Plan | null;
  task?: Task;
  telemetry: HostTelemetryData;
  taskLoading: boolean;
  taskError: string;
  onRetryTask: () => void;
  nodes: NodeState[];
  hosts: Host[];
  planError: string;
  dirty: boolean;
  busy: string;
  onStop: () => void;
  onEdit: () => void;
  onMachines: () => void;
}
export default function OverviewPage({
  config,
  plan,
  task,
  telemetry,
  taskLoading,
  taskError,
  onRetryTask,
  nodes,
  hosts,
  planError,
  dirty,
  busy,
  onStop,
  onEdit,
  onMachines,
}: Props) {
  const [detailOpen, setDetailOpen] = useState(false);
  const metrics = task?.plan || plan,
    rows = allocationsFor(config),
    targetProcesses =
      metrics?.totalProcesses ?? rows.reduce((s, r) => s + r.processCount, 0),
    targetUIDs =
      metrics?.totalConnections ??
      rows.reduce((s, _, i) => s + requiredUIDs(config, i), 0);
  const step = !task
    ? -1
    : task.state === "completed"
      ? 4
      : task.state === "running" || task.state === "stopping"
        ? 3
        : task.state === "arming"
          ? 2
          : task.state.startsWith("joining")
            ? 1
            : 0;
  const selectedMachinesOnline =
    rows.length > 0 &&
    rows.every((row) => nodes.find((node) => node.id === row.nodeId)?.online);
  const readinessText = selectedMachinesOnline
    ? "所选执行机器均在线"
    : "部分所选执行机器尚未连接";
  const toolbar = dirty && (
    <div className="overview-toolbar">
      <Tag color="warning">有未保存修改</Tag>
    </div>
  );
  if (!task && (taskLoading || taskError))
    return (
      <div className="page-stack">
        {toolbar}
        <Card>
          {taskError ? (
            <Alert
              type="error"
              showIcon
              title="任务详情加载失败"
              description={taskError}
              action={<Button onClick={onRetryTask}>重试</Button>}
            />
          ) : (
            <Skeleton active={taskLoading} paragraph={{ rows: 7 }} />
          )}
        </Card>
      </div>
    );
  return (
    <div className="page-stack">
      {toolbar}
      {!task && planError && (
        <Alert
          type="warning"
          showIcon
          title={planError}
          action={
            <Button size="small" onClick={onEdit}>
              检查配置
            </Button>
          }
        />
      )}
      <Row gutter={16} className="metric-row">
        {[
          {
            label: "目标频道",
            value: config.channels,
            unit: "个",
          },
          {
            label: "UID 连接",
            value: targetUIDs,
            unit: "个",
            hint: `每频道 ${channelPopulation(config)} 人`,
          },
          {
            label: "执行进程",
            value: targetProcesses,
            unit: "个",
          },
          {
            label: "音频发送者",
            value: metrics?.audioPublishers ?? totalPublishers(config),
            unit: "人",
          },
        ].map((item) => (
          <Col span={6} key={item.label}>
            <Card className="metric-card">
              <Statistic
                title={item.label}
                value={item.value}
                suffix={<span className="stat-unit">{item.unit}</span>}
              />
              {item.hint && <div className="metric-caption">{item.hint}</div>}
            </Card>
          </Col>
        ))}
      </Row>
      <Card
        className="run-card"
        title={
          <Space>
            <span>{task?.name || config.name}</span>
            {(task?.config || config).schedule.mode === "round_robin" && <Tag color="cyan">轮次交替</Tag>}
            {task ? (
              <StateTag state={task.state} />
            ) : (
              <Tag color="blue">待启动</Tag>
            )}
          </Space>
        }
        extra={
          <Space size={4} wrap>
            <Button
              type="text"
              icon={<Icon name="tune" />}
              onClick={() => setDetailOpen(true)}
            >
              配置详情
            </Button>
            <Button
              type="link"
              onClick={onMachines}
              icon={
                <Badge
                  status={selectedMachinesOnline ? "success" : "warning"}
                />
              }
            >
              {readinessText}
            </Button>
          </Space>
        }
      >
        <div className="run-card-top">
          <Space wrap>
            <span className="secondary-text">
              计划运行 {config.durationSec} 秒
            </span>
          </Space>
          {task && (
            <Space>
              <Button
                danger
                icon={<Icon name="stop" />}
                disabled={terminal(task.state) || !!busy}
                loading={busy === "stop"}
                onClick={onStop}
              >
                停止任务
              </Button>
            </Space>
          )}
        </div>
        <Steps
          size="small"
          current={step}
          status={
            task?.state === "failed" || task?.state === "interrupted"
              ? "error"
              : undefined
          }
          items={[
            { title: "环境检查" },
            { title: "加入频道" },
            { title: "同步就绪" },
            { title: "发送音频" },
            { title: "任务结束" },
          ]}
        />
        {task?.notification && <Alert className="inner-alert" type={task.notification.startsWith("发送失败") ? "warning" : "info"} showIcon title={`会议任务通知 · ${task.notification}`}/>}
        {task?.error && (
          <Alert
            className="inner-alert"
            type="error"
            showIcon
            title={task.error}
          />
        )}
      </Card>
      {task && hasTaskIssues(task) && (
        <Alert type="warning" showIcon title="任务有异常记录"
          action={<Button href="#/overview/diagnostics">查看诊断</Button>} />
      )}
      <div className="section-title">
        <h2>执行分布</h2>
      </div>
      <div className="execution-grid">
        {rows.map((row, index) => {
          const hp = metrics?.hosts.find((h) => h.host === row.role),
            state = task?.machines?.find((m) => m.id === row.role),
            nodeId = hp?.nodeId || row.nodeId,
            node = nodes.find((n) => n.id === nodeId),
            sample = telemetry.series.find((series) => series.node === nodeId)?.latest,
            finished = !!task && terminal(task.state),
            networkReady =
              !finished &&
              !!node?.online &&
              !telemetry.error &&
              !!sample &&
              sample.status !== "unavailable" &&
              Date.now() - sample.at <= 8000,
            joined = finished ? state?.joined || 0 : state?.connected || 0,
            total = hp?.connections ?? requiredUIDs(config, index),
            pubs =
              hp?.audioPublishers ??
              (config.allocationPolicy === "indexed" ? row.channelCount || 0 : row.publishingChannels || 0) * (row.publishersPerChannel ?? 2);
          return (
            <Card
              key={row.role}
              className="execution-card"
              title={
                <Space>
                  <Avatar
                    shape="square"
                    size={32}
                    style={{
                      background: nodeColor(nodeId) + "22",
                      color: nodeColor(nodeId),
                    }}
                  >
                    {nodeOrdinal(index)}
                  </Avatar>
                  <div>
                    <div className="card-address">
                      {nodeLabel(nodeId, hosts, nodes)} - {" "}
                      {hp?.nodeAddress ||
                        node?.address ||
                        hosts.find((h) => h.id === nodeId)?.address ||
                        "尚未选择机器"}
                    </div>
                  </div>
                </Space>
              }
              extra={
                <Badge
                  status={node?.online ? "success" : "default"}
                  text={node?.online ? "在线" : "离线"}
                />
              }
            >
              <div className="execution-labels">
                <Tag color={pubs > 0 ? "blue" : "default"}>
                  {pubs > 0 ? "发布与接收" : "仅接收"}
                </Tag>
              </div>
              <Statistic
                title={
                  task
                    ? finished
                      ? "本机已入频道 UID"
                      : "本机入频道 UID"
                    : "计划 UID 连接"
                }
                value={task ? joined : total}
                suffix={
                  task ? (
                    <span className="connection-denominator">
                      / {total} UID
                    </span>
                  ) : (
                    <span className="stat-unit">UID</span>
                  )
                }
              />
              {task && (
                <Progress
                  percent={Math.min(
                    100,
                    Math.round((100 * joined) / Math.max(1, total)),
                  )}
                  showInfo={false}
                  strokeColor={nodeColor(nodeId)}
                  size="small"
                />
              )}
              <div className="execution-facts">
                <div>
                  <span>执行进程</span>
                  <strong>{hp?.processes.length ?? row.processCount}</strong>
                </div>
                <div>
                  <span>单进程分配 UID 数</span>
                  <strong>
                    {hp?.maxUidsPerProcess ?? row.maxUidsPerProcess}
                  </strong>
                </div>
                <div>
                  <span>进入频道</span>
                  <strong>
                    {hp?.channels ?? row.channelCount ?? ((row.publishingChannels || 0) + (row.joiningChannels || 0))}
                  </strong>
                </div>
              </div>
              {task && (
                <div className="execution-traffic">
                  <span>发送 {bandwidth(networkReady ? sample?.transmitBps : null)}</span>
                  <span>接收 {bandwidth(networkReady ? sample?.receiveBps : null)}</span>
                </div>
              )}
            </Card>
          );
        })}
      </div>
      <Drawer
        title={
          <Space>
            <Icon name="tune" />
            配置详情
          </Space>
        }
        open={detailOpen}
        onClose={() => setDetailOpen(false)}
        size={820}
      >
        <ConfigurationSummary
          config={config}
          plan={metrics}
          nodes={nodes}
          hosts={hosts}
          record={!!task}
          dirty={dirty}
        />
      </Drawer>
    </div>
  );
}
