import { useMemo, useState } from "react";
import {
  Alert,
  Card,
  Empty,
  Pagination,
  Select,
  Skeleton,
  Space,
  Table,
  Tag,
} from "antd";
import type { ChannelPool, Config, Connection, Host, NodeState, Plan, Process } from "../types";
import { channelOrder } from "../format";
import { allocationsFor, channelIndexes, nodeLabel } from "../types";

export function ProcessConnections({
  process,
}: {
  process: Process;
}) {
  const [page, setPage] = useState(1);
  const groups = useMemo(() => {
    const channels = new Map<string, (Connection & { index: number })[]>();
    process.connections.forEach((connection, index) => {
      const connections = channels.get(connection.channel) || [];
      connections.push({ ...connection, index: index + 1 });
      channels.set(connection.channel, connections);
    });
    return [...channels.entries()]
      .sort(([a], [b]) => channelOrder.compare(a, b))
      .map(([channel, connections]) => ({
        channel,
        connections,
        publishers: connections.filter((connection) => connection.audioSource >= 0).length,
      }));
  }, [process.connections]);
  const pageSize = 5;
  const currentPage = Math.min(page, Math.max(1, Math.ceil(groups.length / pageSize)));
  const connections = groups
    .slice((currentPage - 1) * pageSize, currentPage * pageSize)
    .flatMap((group) => group.connections.map((connection, index) => ({
      ...connection,
      channelRowSpan: index === 0 ? group.connections.length : 0,
      channelConnections: group.connections.length,
      publishers: group.publishers,
      groupStart: index === 0,
    })));
  return (
    <div className="connection-mapping">
      <Table<(typeof connections)[number]>
        rowKey="index"
        className="channel-connections-table"
        size="small"
        dataSource={connections}
        pagination={false}
        rowClassName={(row) => row.groupStart ? "channel-group-start" : ""}
        scroll={{ x: 520 }}
        columns={[
          {
            title: "频道",
            dataIndex: "channel",
            width: 210,
            className: "connection-channel-cell",
            onCell: (row) => ({ rowSpan: row.channelRowSpan }),
            render: (name, row) => (
              <div className="connection-channel-group">
                <code>{name}</code>
                <span>{row.channelConnections} 个连接</span>
                <span>{row.publishers} 发流 · {row.channelConnections - row.publishers} 仅收流</span>
              </div>
            ),
          },
          {
            title: "Connection",
            dataIndex: "index",
            width: 110,
            render: (n) => `#${n}`,
          },
          { title: "UID", dataIndex: "uid", width: 125, render: (uid) => <code>{uid}</code> },
          {
            title: "角色",
            width: 120,
            render: (_, c) => (
              <Tag color={c.audioSource >= 0 ? "cyan" : "default"}>
                {c.audioSource >= 0 ? "发流并订阅" : "仅收流"}
              </Tag>
            ),
          },
        ]}
      />
      <Pagination
        className="connection-group-pagination"
        size="small"
        current={currentPage}
        pageSize={pageSize}
        total={groups.length}
        hideOnSinglePage
        showSizeChanger={false}
        onChange={setPage}
        showTotal={(total, range) => `第 ${range[0]}～${range[1]} 个频道，共 ${total} 个`}
      />
    </div>
  );
}

export default function AllocationPlan({
  plan,
  channelPool,
  config,
  checking,
  error,
  hosts,
  nodes,
}: {
  plan: Plan | null;
  channelPool: ChannelPool | null;
  config: Config;
  checking: boolean;
  error: string;
  hosts: Host[];
  nodes: NodeState[];
}) {
  const [selected, setSelected] = useState("");
  const [channelNode, setChannelNode] = useState("all");
  const rows = allocationsFor(config);
  const selectedRole = rows.some((row) => row.role === selected)
    ? selected
    : rows[0]?.role;
  const current = plan?.hosts.find((host) => host.host === selectedRole);
  const channelRows = useMemo(() => {
    type Member = { key: string; uid: number; nodeId: string; publishing: boolean };
    if (channelPool) return channelPool.channels.map((channel) => ({
      index: channel.index,
      channel: channel.channel,
      capacity: channel.capacity,
      members: channel.members.map((member) => ({key: `${member.group}/${member.nodeId}/${member.uid}`, uid: member.uid, nodeId: member.nodeId, publishing: member.publishing})),
      totalUids: channel.members.length,
    }));
    const channels = new Map<string, Member[]>();
    for (const host of plan?.hosts || []) {
      const nodeId = host.nodeId || host.host;
      for (const process of host.processes) {
        for (const connection of process.connections) {
          const members = channels.get(connection.channel) || [];
          members.push({
            key: `${nodeId}/${process.id}/${connection.uid}`,
            uid: connection.uid,
            nodeId,
            publishing: connection.audioSource >= 0,
          });
          channels.set(connection.channel, members);
        }
      }
    }
    return [...channels.entries()]
      .sort(([a], [b]) => channelOrder.compare(a, b))
      .map(([channel, members]) => ({
        channel,
        members,
        index: Number(channel) - config.channelStart,
        capacity: config.usersPerChannel || members.length,
        totalUids: members.length,
      }));
  }, [plan, channelPool, config.channelStart, config.usersPerChannel]);
  const channelNodeOptions = [
    { value: "all", label: "全部节点" },
    ...[...new Set(rows.map((row) => row.nodeId).filter(Boolean))]
      .map((id) => ({ value: id, label: nodeLabel(id, hosts, nodes) })),
  ];
  const selectedChannelNode = channelNodeOptions.some((option) => option.value === channelNode)
    ? channelNode
    : "all";
  const selectedIndexes = new Set(channelIndexes(rows.find((row) => row.nodeId === selectedChannelNode)?.channelIndexes || "", config.channels) || []);
  const status = checking ? (
    <Skeleton active paragraph={{ rows: 4 }} />
  ) : error ? (
    <Alert type="warning" showIcon title="调整配置后生成执行计划" description={error} />
  ) : null;
  return (
    <section className="allocation-plan" aria-label="执行计划明细">
      <Card size="small" className="allocation-processes" role="region" aria-label="进程明细">
        <div className="table-toolbar">
          <Space size={12}>
            <h2>进程明细</h2>
            <Tag color={checking ? "processing" : error ? "warning" : "success"}>
              {checking ? "正在计算" : error ? "待调整配置" : plan?.coverage?.verified ? "覆盖已校验" : "当前配置"}
            </Tag>
          </Space>
          <Space>
            <span className="secondary-text">机器 / 分组</span>
            <Select
              aria-label="进程明细机器与分组"
              value={selectedRole}
              onChange={setSelected}
              style={{ width: 230 }}
              showSearch
              optionFilterProp="label"
              options={rows.map((row) => ({
                value: row.role,
                label: nodeLabel(row.nodeId, hosts, nodes),
              }))}
            />
          </Space>
        </div>
        {status || (!current ? (
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="填写机器配额后生成进程计划" />
        ) : (
          <Table<Process>
            key={current.host}
            rowKey="id"
            size="small"
            dataSource={current.processes}
            scroll={{ x: 650 }}
            pagination={{ pageSize: 8, hideOnSinglePage: true, showSizeChanger: false }}
            expandable={{
              expandedRowRender: (process) => <ProcessConnections process={process} />,
              columnTitle: "展开",
              columnWidth: 65,
            }}
            columns={[
              { title: "进程", dataIndex: "id", width: 100, render: (id) => <code>{id}</code> },
              {
                title: "Service 实例",
                dataIndex: "services",
                width: 115,
                render: (n) => config.engine === "go-sdk" ? n || 1 : "—",
              },
              {
                title: "单个 Service 的 Connection 数",
                width: 210,
                render: (_, process) => config.engine === "go-sdk" ? process.connections.length : "—",
              },
              { title: "总 UID 数", width: 110, render: (_, process) => process.connections.length },
            ]}
          />
        ))}
      </Card>
      <Card size="small" className="channel-allocation-panel" role="region" aria-label="频道分配清单">
        <div className="table-toolbar">
          <h2>频道分配清单</h2>
          <Select
            aria-label="频道清单节点筛选"
            value={selectedChannelNode}
            onChange={setChannelNode}
            style={{ width: 230 }}
            options={channelNodeOptions}
          />
        </div>
        {checking ? <Skeleton active paragraph={{rows: 4}} /> : (
          <Table<(typeof channelRows)[number]>
            rowKey="channel"
            size="small"
            className="channel-allocation-table"
            scroll={{ x: 650 }}
            pagination={{ pageSize: 10, showSizeChanger: false, hideOnSinglePage: true }}
            dataSource={channelRows.filter((entry) => selectedChannelNode === "all" || entry.members.some((member) => member.nodeId === selectedChannelNode) || selectedIndexes.has(entry.index))}
            columns={[
              { title: "index", dataIndex: "index", width: 75 },
              { title: "频道", dataIndex: "channel", width: 160, render: (channel) => <code>{channel}</code> },
              {
                title: "UID / 所属节点 / 角色",
                render: (_, entry) => (
                  <div className="channel-uid-list">
                    {entry.members.map((member) => (
                      <div className="channel-uid-member" key={member.key}>
                        <code>{member.uid}</code>
                        <span>{nodeLabel(member.nodeId, hosts, nodes)}</span>
                        <Tag color={member.publishing ? "cyan" : "default"}>
                          {member.publishing ? "发流" : "收流"}
                        </Tag>
                      </div>
                    ))}
                    {entry.members.length < entry.capacity && <span className="secondary-text">待分配 {entry.capacity-entry.members.length} 个 UID 席位</span>}
                  </div>
                ),
              },
              { title: "UID 分配", width: 110, render: (_, entry) => `${entry.totalUids} / ${entry.capacity}` },
            ]}
            locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="填写全局参数后生成频道数组" /> }}
          />
        )}
      </Card>
    </section>
  );
}
