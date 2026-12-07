import { useState } from "react";
import { Card, Empty, Select, Space, Table, type TableColumnsType } from "antd";
import { Icon, StateTag } from "./Controls";
import { ProcessConnections } from "./AllocationPlan";
import { bytes, channelOrder } from "../format";
import { nodeLabel, type Host, type NodeState, type Plan, type Task } from "../types";

export default function ProcessCapacityPage({plan, task, hosts, nodes}: {
  plan: Plan | null;
  task?: Task;
  hosts: Host[];
  nodes: NodeState[];
}) {
  const [group, setGroup] = useState("A");
  const metrics = task?.plan || plan;
  const groupPlan = metrics?.hosts.find(h => h.host === group) ?? metrics?.hosts[0];
  const selectedGroup = groupPlan?.host;
  const groupState = task?.machines?.find(h => h.id === selectedGroup);
  const processData = (groupPlan?.processes || []).map((proc) => {
    const state = groupState?.processes.find((p) => p.id === proc.id),
      names = [...proc.channelNames].sort(channelOrder.compare);
    return {
      process: proc,
      id: proc.id,
      channels: names.length > 1 ? `${names[0]} ～ ${names.at(-1)}` : names[0],
      total: proc.connections.length,
      connected: state?.connected || 0,
      pid: state?.pid,
      services: state?.sdk?.services ?? proc.services,
      rss: state?.sdk?.rssBytes,
      state: state?.state || "pending",
    };
  });
  const processColumns: TableColumnsType<(typeof processData)[number]> = [
    {
      title: "进程",
      dataIndex: "id",
      width: 100,
      render: (v) => <code>{v}</code>,
    },
    { title: "频道范围", dataIndex: "channels", ellipsis: true },
    {
      title: "Connection / UID",
      dataIndex: "total",
      width: 140,
      align: "right",
    },
    {
      title: "当前入频道",
      width: 110,
      render: (_, r) => (task ? `${r.connected} / ${r.total}` : "—"),
    },
    { title: "PID", dataIndex: "pid", width: 85, render: (v) => v || "—" },
    {
      title: "Service",
      dataIndex: "services",
      width: 85,
      align: "right",
      render: (v) => v ?? "—",
    },
    {
      title: "RSS",
      dataIndex: "rss",
      width: 100,
      render: (v) => (v == null ? "—" : bytes(v)),
    },
    {
      title: "状态",
      dataIndex: "state",
      width: 95,
      render: (v) => <StateTag state={v} />,
    },
  ];
  return (
      <Card
        className="process-details-card"
        title={
          <Space>
            <Icon name="server" />
            worker分配情况
          </Space>
        }
      >
        <div className="table-toolbar">
          <span className="secondary-text">
            {groupPlan?.processes.length || 0} 个进程 ·{" "}
            {groupPlan?.connections || 0} 个 UID
          </span>
          <Select
            aria-label="选择执行机器"
            value={selectedGroup}
            style={{ width: 170 }}
            onChange={setGroup}
            options={(metrics?.hosts || []).map((r) => ({
              value: r.host,
              label: `${nodeLabel(r.nodeId || r.host, hosts, nodes)} - ${nodes.find((node) => node.id === (r.nodeId || r.host))?.address || hosts.find((host) => host.id === (r.nodeId || r.host))?.address || "待选择"}`,
            }))}
          />
        </div>
        <Table
          rowKey="id"
          columns={processColumns}
          dataSource={processData}
          size="small"
          pagination={{
            pageSize: 10,
            showSizeChanger: false,
            hideOnSinglePage: true,
          }}
          scroll={{ x: 850 }}
          expandable={{
            expandedRowRender: (row) => (
              <ProcessConnections process={row.process} />
            ),
            columnTitle: "展开",
            columnWidth: 65,
          }}
          locale={{
            emptyText: (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description="完善场景配置后生成进程计划"
              />
            ),
          }}
        />
      </Card>
  );
}
