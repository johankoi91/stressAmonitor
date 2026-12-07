import { useEffect, useRef, useState } from "react";
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Col,
  Input,
  Row,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
  type GetRef,
  type TableColumnsType,
} from "antd";
import {
  allocationsFor,
  channelIndexes,
  nodeColor,
  nodeLabel,
  nodeOrdinal,
  requiredUIDs,
  type Config,
  type ChannelPool,
  type Host,
  type NodeState,
  type RoleAllocation,
  type Plan,
} from "../types";
import { Field, Icon, NumericInput } from "./Controls";
import AllocationPlan from "./AllocationPlan";
import PublisherAudioSelector from "./PublisherAudioSelector";
import type { AudioFile } from "../types";

export default function AllocationEditor({
  config,
  files,
  nodes,
  hosts,
  locked,
  onChange,
  onConfigChange,
  plan,
  channelPool,
  checking,
  planError,
}: {
  config: Config;
  files: AudioFile[];
  nodes: NodeState[];
  hosts: Host[];
  locked: boolean;
  onChange: (rows: RoleAllocation[]) => void;
  onConfigChange: (config: Partial<Config>) => void;
  plan: Plan | null;
  channelPool: ChannelPool | null;
  checking: boolean;
  planError: string;
}) {
  const rows = allocationsFor(config);
  const [focusRole, setFocusRole] = useState<string | null>(null),
    [feedback, setFeedback] = useState(""),
    [search, setSearch] = useState("");
  const tableRef = useRef<GetRef<typeof Table>>(null);
  useEffect(() => {
    if (!focusRole) return;
    tableRef.current?.scrollTo({ key: focusRole });
    const frame = requestAnimationFrame(() => {
      document.getElementById(`allocation-node-${focusRole}`)?.focus();
      setFocusRole(null);
    });
    return () => cancelAnimationFrame(frame);
  }, [focusRole, rows]);
  const patch = (role: string, value: Partial<RoleAllocation>) =>
    onChange(
      rows.map((row) => (row.role === role ? { ...row, ...value, ...(value.publishersPerChannel !== undefined && row.publisherAudioFiles?.length ? {publisherAudioFiles: value.publishersPerChannel > 0 ? Array.from({length:Math.min(100,value.publishersPerChannel)},(_,i)=>row.publisherAudioFiles?.[i] || row.publisherAudioFiles![0]) : undefined} : {}) } : row)),
    );
  const processCountFor = (row: RoleAllocation, index: number) => {
    const required = requiredUIDs(config, index);
    if (
      required <= 0 ||
      row.maxUidsPerProcess <= 0 ||
      row.maxUidsPerProcess > 3000 ||
      required % row.maxUidsPerProcess !== 0
    )
      return null;
    return required / row.maxUidsPerProcess;
  };
  const add = () => {
    let index = 0,
      role = "A";
    while (rows.some((row) => row.role === role)) {
      index++;
      role = index < 26 ? String.fromCharCode(65 + index) : `G${index + 1}`;
    }
    onChange([
      ...rows,
      {
        role,
        nodeId:
          hosts.find((host) => !rows.some((row) => row.nodeId === host.id))
            ?.id || "",
        channelCount: 1,
        channelIndexes: "0",
        uidBase: undefined,
        publishersPerChannel: 0,
        receiversPerChannel: 1,
        processCount: 1,
        maxUidsPerProcess: 1,
      },
    ]);
    setSearch("");
    setFocusRole(role);
  };
  const remove = (role: string) => {
    const index = rows.findIndex((row) => row.role === role),
      next = rows.filter((row) => row.role !== role);
    onChange(next);
    setFocusRole(next[Math.min(index, next.length - 1)]?.role || null);
  };
  const select = (role: string, nodeId: string) => {
    const old = rows.find((row) => row.role === role)!;
    if (old.nodeId === nodeId) return;
    const chosen = rows.find((row) => row.nodeId === nodeId);
    onChange(
      rows.map((row) =>
        row.role === role
          ? { ...row, nodeId, uidBase: chosen?.uidBase }
          : nodeId && row.nodeId === nodeId
            ? { ...row, nodeId: old.nodeId, uidBase: old.uidBase }
            : row,
      ),
    );
  };
  const entered = rows.reduce((sum, row) => sum + (row.channelCount || 0), 0);
  const data = rows.map((row, index) => {
    const required = requiredUIDs(config, index),
      own = (row.publishersPerChannel || 0) + (row.receiversPerChannel || 0);
    return {
      ...row,
      index,
      required,
      minimum: processCountFor(row, index),
      node: nodes.find((node) => node.id === row.nodeId),
      fits:
        required > 0 &&
        (row.channelCount || 0) > 0 &&
        (channelIndexes(row.channelIndexes || "", config.channels)?.length ?? -1) === row.channelCount &&
        (row.uidBase || 0) > 0 && (row.uidBase || 0) + own - 1 <= 4294967295 &&
        own > 0 &&
        row.processCount === processCountFor(row, index),
    };
  });
  type Item = (typeof data)[number];
  const columns: TableColumnsType<Item> = [
    {
      title: "执行机器",
      key: "machine",
      fixed: "left",
      width: 220,
      render: (_, row) => (
        <div>
          <div className="allocation-machine">
            <Avatar
              shape="square"
              size={26}
              style={{
                background: nodeColor(row.nodeId) + "22",
                color: nodeColor(row.nodeId),
              }}
            >
              {nodeOrdinal(row.index)}
            </Avatar>
            <Select
              id={`allocation-node-${row.role}`}
              aria-label={`分组 ${row.role} 执行机器`}
              value={row.nodeId || undefined}
              placeholder="选择机器"
              disabled={locked}
              status={
                !row.nodeId ? "error" : row.node?.online ? undefined : "warning"
              }
              onChange={(nodeId) => select(row.role, nodeId)}
              options={hosts.map((host) => ({
                value: host.id,
                label: `${nodeLabel(host.id, hosts, nodes)} · ${nodes.find((node) => node.id === host.id)?.address || host.address}`,
              }))}
            />
          </div>
          {!row.fits && row.required > 0 && (
            <div className="allocation-capacity-issue">
              <Tag color="warning">分配不匹配</Tag>
              {row.minimum !== null && row.minimum !== row.processCount && (
                <Button
                  type="link"
                  size="small"
                  disabled={locked}
                  onClick={() => {
                    if (row.minimum !== null)
                      patch(row.role, { processCount: row.minimum });
                  }}
                >
                  改为 {row.minimum} 个进程
                </Button>
              )}
            </div>
          )}
        </div>
      ),
    },
    {
      title: "进入频道数量",
      key: "channelCount",
      width: 110,
      render: (_, row) => (
        <NumericInput aria-label={`${row.role} 进入频道数量`} min={1} max={config.channels}
          disabled={locked} value={row.channelCount || ""}
          onChange={(event) => patch(row.role, {channelCount: +event.target.value})} />
      ),
    },
    {
      title: <Tooltip title="从 0 开始，包含起止两端；支持 0-99 或 0-49,100-149">频道 index 范围</Tooltip>,
      key: "channelIndexes",
      width: 190,
      render: (_, row) => (
        <Input aria-label={`${row.role} 频道 index 范围`} placeholder="0-99" disabled={locked}
          value={row.channelIndexes || ""} maxLength={60000}
          onChange={(event) => patch(row.role, {channelIndexes: event.target.value})} />
      ),
    },
    {
      title: <Tooltip title="每个频道均从该基值开始，仅在频道内按 +1 递增；同一频道内 UID 不能重复">UID 基值</Tooltip>,
      key: "uidBase",
      width: 135,
      render: (_, row) => (
        <NumericInput aria-label={`${row.role} UID 基值`} min={1} max={4294967295}
          disabled={locked} value={row.uidBase || ""}
          onChange={(event) => patch(row.role, {uidBase: +event.target.value})} />
      ),
    },
    {
      title: "频道内 UID 行为/个数",
      key: "ownerUsers",
      width: 200,
      render: (_, row) => (
        <div className="allocation-creator-users">
          <div>
            <label htmlFor={`owner-publish-${row.role}`}>发流</label>
            <NumericInput
              id={`owner-publish-${row.role}`}
              aria-label={`${row.role} 单频道内发流人数`}
              min={0}
              max={100}
              disabled={locked}
              value={row.publishersPerChannel || 0}
              onChange={(event) =>
                patch(row.role, { publishersPerChannel: +event.target.value })
              }
            />
          </div>
          <div>
            <label htmlFor={`owner-receive-${row.role}`}>纯观众</label>
            <NumericInput
              id={`owner-receive-${row.role}`}
              aria-label={`${row.role} 单频道内纯观众人数`}
              min={0}
              disabled={locked}
              value={row.receiversPerChannel || 0}
              onChange={(event) =>
                patch(row.role, { receiversPerChannel: +event.target.value })
              }
            />
          </div>
        </div>
      ),
    },
    {
      title: "发流音频素材",
      key: "audioMaterials",
      width: 240,
      render: (_,row)=><PublisherAudioSelector row={row} config={config} files={files} plan={plan} locked={locked} label={nodeLabel(row.nodeId,hosts,nodes)} onChange={refs=>patch(row.role,{publisherAudioFiles:refs})} />,
    },
    {
      title: "承载 UID 总数",
      key: "totalUids",
      width: 110,
      align: "right",
      render: (_, row) => <strong>{row.required.toLocaleString("zh-CN")}</strong>,
    },
    {
      title: "进程数",
      key: "processes",
      width: 75,
      render: (_, row) => (
        <NumericInput
          aria-label={`${row.role} 进程数`}
          min={1}
          disabled={locked}
          value={row.processCount}
          onChange={(event) =>
            patch(row.role, { processCount: +event.target.value })
          }
        />
      ),
    },
    {
      title: "单进程分配 UID 数",
      key: "capacity",
      width: 135,
      render: (_, row) => (
        <NumericInput
          aria-label={`${row.role} 单进程分配 UID 数`}
          min={1}
          max={3000}
          disabled={locked}
          value={row.maxUidsPerProcess}
          onChange={(event) =>
            patch(row.role, { maxUidsPerProcess: +event.target.value })
          }
        />
      ),
    },
    {
      title: "",
      key: "remove",
      fixed: "right",
      width: 45,
      render: (_, row) => (
        <Tooltip title={`移除分组 ${row.role}`}>
          <Button
            type="text"
            danger
            aria-label={`移除执行分组 ${row.role}`}
            icon={<Icon name="trash" />}
            disabled={locked || rows.length === 1}
            onClick={() => remove(row.role)}
          />
        </Tooltip>
      ),
    },
  ];
  const visible = data.filter(
    (row) =>
      !search ||
      `${nodeLabel(row.nodeId, hosts, nodes)} ${row.node?.address || ""}`
        .toLowerCase()
        .includes(search.toLowerCase()),
  );
  const total = data.reduce((sum, row) => sum + row.required, 0);
  return (
    <section className="allocation-editor">
      <div className="pane-intro with-actions">
        <div>
          <h2>机器与发流配额</h2>
          <Typography.Text type="secondary">
            从全局频道数组领取 index 范围，每个频道的 UID 均从本机基值开始按 +1 递增。
          </Typography.Text>
        </div>
        <Button
          icon={<Icon name="plus" />}
          disabled={locked || rows.length >= 128}
          onClick={add}
        >
          添加机器
        </Button>
      </div>
      <Row gutter={16} className="allocation-targets">
        <Col span={8}>
          <Field label="总 PCU（UID 连接）">
            <NumericInput
              aria-label="目标总 PCU"
              min={1}
              disabled={locked}
              value={config.totalUids || 0}
              onChange={(event) =>
                onConfigChange({ totalUids: +event.target.value })
              }
            />
          </Field>
        </Col>
        <Col span={8}>
          <Field label="总频道数">
            <NumericInput
              aria-label="目标总频道数"
              min={1}
              max={10000}
              disabled={locked}
              value={config.channels}
              onChange={(event) =>
                onConfigChange({ channels: +event.target.value })
              }
            />
          </Field>
        </Col>
        <Col span={8}>
          <Field label="每频道 UID">
            <NumericInput
              aria-label="目标每频道 UID"
              min={1}
              disabled={locked}
              value={config.usersPerChannel || 0}
              onChange={(event) =>
                onConfigChange({ usersPerChannel: +event.target.value })
              }
            />
          </Field>
        </Col>
      </Row>
      <div className="table-toolbar">
        <Space wrap size={16}>
          <Badge status={channelPool?.coveredChannels === config.channels ? "success" : "warning"}
            text={`频道覆盖 ${channelPool?.coveredChannels || 0} / ${config.channels}`} />
          <Badge status="default" text={`频道参与 ${entered} 次`} />
          <Badge status={total === config.totalUids ? "success" : "warning"}
            text={`计划承载 ${total.toLocaleString("zh-CN")} / ${(config.totalUids || 0).toLocaleString("zh-CN")} UID`} />
          <Badge status={channelPool?.assignedUids === config.totalUids ? "success" : "warning"}
            text={`已生成 UID ${(channelPool?.assignedUids || 0).toLocaleString("zh-CN")}`} />
        </Space>
        <Space>
          {rows.length > 6 && (
            <Input.Search
              aria-label="搜索机器或分组"
              placeholder="搜索机器或分组"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              allowClear
              style={{ width: 180 }}
            />
          )}
          <Button
            disabled={locked}
            onClick={() => {
              let unmatched = 0;
              onChange(
                rows.map((row, index) => {
                  const count = processCountFor(row, index);
                  if (count === null) {
                    unmatched++;
                    return row;
                  }
                  return { ...row, processCount: count };
                }),
              );
              setFeedback(
                unmatched
                  ? `${unmatched} 组无法整除，请调整单进程分配 UID 数；可整除的组已更新。`
                  : "已按固定分配 UID 数更新进程数。",
              );
            }}
          >
            计算进程数
          </Button>
        </Space>
      </div>
      <Table<Item>
        className="allocation-table"
        ref={tableRef}
        rowKey="role"
        size="small"
        pagination={false}
        virtual={rows.length > 40}
        scroll={{ x: 1590, y: 430 }}
        dataSource={visible}
        columns={columns}
        rowClassName={(row) =>
          !row.fits || !row.nodeId ? "allocation-needs-attention" : ""
        }
        summary={() => (
          <Table.Summary fixed>
            <Table.Summary.Row>
              <Table.Summary.Cell index={0}>
                <div className="allocation-summary-label">
                  合计 {rows.length} 台
                </div>
              </Table.Summary.Cell>
              {[
                entered,
                "—",
                "—",
                "—",
                "—",
                total.toLocaleString("zh-CN"),
                rows.reduce((sum, row) => sum + row.processCount, 0),
                "—",
              ].map((value, index) => (
                <Table.Summary.Cell index={index + 1} key={index} align="right">
                  <div className="allocation-summary-value">{value}</div>
                </Table.Summary.Cell>
              ))}
              <Table.Summary.Cell index={9} />
            </Table.Summary.Row>
          </Table.Summary>
        )}
      />
      {feedback && (
        <div className="allocation-feedback" role="status">
          <Icon name="check" size={14} />
          {feedback}
        </div>
      )}
      {channelPool && channelPool.issues.length > 0 && !checking && (
        <Alert className="inner-alert" type="warning" title="分配校验提示" showIcon
          description={<ul className="allocation-issues">{channelPool.issues.slice(0,8).map((issue,index) => <li key={index}>{issue}</li>)}</ul>} />
      )}
      <AllocationPlan
        plan={plan}
        channelPool={channelPool}
        config={config}
        checking={checking}
        error={planError}
        hosts={hosts}
        nodes={nodes}
      />
    </section>
  );
}
