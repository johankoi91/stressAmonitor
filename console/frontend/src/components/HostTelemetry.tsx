import { useMemo, useState, type ComponentProps } from "react";
import NodeProcessTimeline from "./NodeProcessTimeline";
import {
  Alert,
  Badge,
  Button,
  Select,
  Space,
  Typography,
} from "antd";
import { Icon } from "./Controls";
import {
  nodeLabel,
  type Host,
  type HostID,
  type NodeState,
} from "../types";

import type { HostTelemetryData } from "./useHostTelemetry";
export type { HostTelemetryData } from "./useHostTelemetry";
const clock = (at: number) =>
  new Date(at).toLocaleTimeString("zh-CN", {
    hour12: false,
    timeZone: "Asia/Shanghai",
  });
const value = (n: number | null | undefined, unit = "%") =>
  n == null ? "—" : `${(unit === "Mb/s" ? n / 1e6 : n).toFixed(1)} ${unit}`;
const gib = (n: number | null | undefined) =>
  n == null ? "—" : (n / 1024 ** 3).toFixed(1);

const rangeLabel = (minutes: number) =>
  minutes >= 60 ? `${minutes / 60} 小时` : `${minutes} 分钟`;
export default function HostTelemetry({
  data,
  nodes,
  hosts,
  minutes,
  onMinutesChange,
  loadProcesses,
}: {
  data: HostTelemetryData;
  loadProcesses?: ComponentProps<typeof NodeProcessTimeline>["load"];
  nodes: NodeState[];
  hosts: Host[];
  minutes: number;
  onMinutesChange: (minutes: number) => void;
}) {
  const ids = [
    ...new Set([
      ...hosts.map((host) => host.id),
      ...nodes.map((node) => node.id),
    ]),
  ].sort();
  const nodeLabels = useMemo(() => {
    const labels: Record<string, string> = {};
    for (const host of hosts)
      labels[host.id] = host.address
        ? `${nodeLabel(host.id, hosts, nodes)} - ${host.address}`
        : nodeLabel(host.id, hosts, nodes);
    for (const node of nodes)
      labels[node.id] = node.address
        ? `${nodeLabel(node.id, hosts, nodes)} - ${node.address}`
        : labels[node.id] || nodeLabel(node.id, hosts, nodes);
    return labels;
  }, [hosts, nodes]);
  const [node, setNode] = useState<HostID | "all">("all");
  const [frozen, setFrozen] = useState<HostTelemetryData | null>(null);
  const view = frozen || data;
  const { series, now, updated, error, intervalSeconds, loading } = view;
  const [offset, setOffset] = useState(1);
  const intervalLabel = intervalSeconds === 5 ? "5 秒" : "5 分钟";
  const paused = frozen !== null;
  const selectedIds = ids.filter((id) => node === "all" || node === id);
  return (
    <div className="host-telemetry page-stack">
      <div className="telemetry-toolbar">
        <div>
          <h2>CPU、内存与网络时间轴</h2>
        </div>
        <Space>
          <Select
            aria-label="监控机器"
            value={node}
            onChange={setNode}
            style={{ width: 190 }}
            options={[
              { value: "all", label: "全部机器" },
              ...ids.map((id) => ({ value: id, label: nodeLabels[id] || id })),
            ]}
          />
          <Select
            aria-label="监控时间范围"
            value={minutes}
            onChange={(value) => {
              setFrozen(null);
              onMinutesChange(value);
            }}
            style={{ width: 155 }}
            options={[1, 5, 15, 60, 180, 360, 720].map((n) => ({
              value: n,
              label: `最近 ${rangeLabel(n)}`,
            }))}
          />
          <Button
            aria-pressed={paused}
            icon={<Icon name={paused ? "play" : "stop"} />}
            onClick={() => setFrozen(paused ? null : data)}
          >
            {paused ? "继续刷新" : "暂停刷新"}
          </Button>
        </Space>
      </div>
      <div className="telemetry-meta">
        <Space wrap size={18}>
          {(paused || loading) && (
            <Badge
              status={paused ? "warning" : "processing"}
              text={paused ? "视图已暂停" : `正在读取${intervalLabel}数据`}
            />
          )}
          <Typography.Text type="secondary">
            {updated ? `最近更新 ${clock(updated)}` : "等待采样"}
          </Typography.Text>
        </Space>
      </div>
      {error && (
        <Alert type="error" showIcon title="监控更新失败" description={error} />
      )}
      <div className="telemetry-summary">
        <table aria-label="节点实时资源概览">
          <thead><tr>
            {["节点", "采集状态", "CPU 使用率", "内存使用率", "TX", "RX"].map(title => <th key={title} scope="col">{title}</th>)}
          </tr></thead>
          <tbody>
        {selectedIds.map((id) => {
          const latest = series.find((s) => s.node === id)?.latest,
            online = !!nodes.find((n) => n.id === id)?.online,
            stale = !latest || now - latest.at > 8000,
            healthy = online && !stale && !error && latest?.status === "ok";
          const status = !online
            ? "节点离线"
            : error
              ? "更新失败"
              : stale
                ? "采样未更新"
                : latest?.status === "unavailable"
                  ? "采集不可用"
                  : latest?.status === "partial"
                    ? "部分指标可用"
                    : "采集正常";
          return (
            <tr key={id}>
              <th scope="row">
                <span className="telemetry-machine-name" title={nodeLabels[id] || id}>{nodeLabels[id] || id}</span>
              </th>
              <td>
                <Badge status={healthy ? "success" : "warning"} text={status} />
                {stale && latest && <small>显示最后记录值</small>}
                {latest?.error && <details><summary>采集详情</summary>{latest.error}</details>}
              </td>
              <td>{value(latest?.cpu)}</td>
              <td>{value(latest?.memoryPercent)} <small>{gib(latest?.memoryUsed)} / {gib(latest?.memoryTotal)} GiB</small></td>
              <td>{value(latest?.transmitBps, "Mb/s")}</td>
              <td>{value(latest?.receiveBps, "Mb/s")}</td>
            </tr>
          );
        })}
          </tbody>
        </table>
      </div>
      {selectedIds.map(id => (
        <NodeProcessTimeline key={id} node={id} label={`节点 ${id} · ${nodeLabels[id] || id}`}
          series={series} now={now} minutes={minutes} intervalSeconds={intervalSeconds}
          frozenAt={frozen?.now} offset={offset} onInspect={setOffset} load={loadProcesses} />
      ))}
    </div>
  );
}
