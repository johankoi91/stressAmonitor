import { useDeferredValue, useMemo, useState } from "react";
import { Card, Input, Select, Space, Table, Typography, type TableColumnsType } from "antd";
import type { ConnectionIssue } from "../types";

const labels: Record<string, string> = {
  connect_return: "Connect 返回失败",
  failure: "SDK 连接失败",
  timeout: "入频道超时",
  disconnected: "已断线",
  reconnecting: "正在重连",
  lost: "连接丢失",
};

const sdkMethods: Record<string, string> = {
  connect_return: "RtcConnection.Connect",
  failure: "OnConnectionFailure",
  disconnected: "OnDisconnected",
  reconnecting: "OnReconnecting",
  lost: "OnConnectionLost",
};
export function issueMethod(issue: ConnectionIssue) {
  return issue.sdkMethod || sdkMethods[issue.kind];
}

// Each task snapshot carries the latest issue for each logical connection.
export function latestIssues(rows: ConnectionIssue[]) {
  const latest = new Map<string, ConnectionIssue>();
  for (const row of rows) {
    const key = JSON.stringify([row.node, row.channel, row.uid]);
    const previous = latest.get(key);
    if (!previous || Date.parse(row.at) >= Date.parse(previous.at)) latest.set(key, row);
  }
  return [...latest.values()];
}

export function groupIssues(rows: ConnectionIssue[]) {
  const groups = new Map<string, ConnectionIssue[]>();
  for (const row of rows) {
    const key = JSON.stringify([row.node, issueMethod(row) || row.kind, row.code ?? null, !!row.recoveredAt]);
    const group = groups.get(key);
    if (group) group.push(row);
    else groups.set(key, [row]);
  }
  return [...groups].map(([key, members]) => ({
    key, members, first: members[0], channels: new Set(members.map(r => r.channel)).size
  })).sort((a, b) => b.members.length - a.members.length || a.key.localeCompare(b.key));
}

const columns: TableColumnsType<ConnectionIssue> = [
  { title: "最近更新", width: 145, render: (_, r) => new Date(r.at).toLocaleString("zh-CN", {month:"2-digit", day:"2-digit", hour:"2-digit", minute:"2-digit", second:"2-digit", hour12:false}) },
  { title: "连接异常", width: 168, render: (_, r) => (
    <span>{r.kind === "reconnecting" && r.code === 11 ? "SDK 设置代理" : labels[r.kind] || r.kind}</span>
  ) },
  { title: "执行机器", width: 155, render: (_, r) => <Space orientation="vertical" size={0}><strong>{r.node}</strong>{r.address && <Typography.Text type="secondary">{r.address}</Typography.Text>}</Space> },
  { title: "Linux SDK 方法 / 回调", width: 190, render: (_, r) => <Space orientation="vertical" size={0}><code>{issueMethod(r) ?? "—"}</code>{r.recoveryMethod && <span>恢复 · <code>{r.recoveryMethod}</code></span>}</Space> },
  { title: "原始码", width: 125, render: (_, r) => r.code != null ? `${r.kind === "connect_return" ? "返回值" : "原因码"} ${r.code}` : (r.kind === "timeout" ? "等待超时，无 SDK 码" : "未提供") },

  { title: "Service", width: 82, render: (_, r) => "#" + r.service },
  { title: "Connection", width: 105, render: (_, r) => "#" + r.connection },
  { title: "UID", width: 110, dataIndex: "uid" },
  { title: "频道名（cname）", width: 160, dataIndex: "channel" },
];

export default function ConnectionIssues({ issues }: { issues: ConnectionIssue[] }) {
  const [query, setQuery] = useState("");
  const [scope, setScope] = useState("active");
  const latest = useMemo(() => latestIssues(issues), [issues]);
  const activeIssues = latest.filter(issue => !issue.recoveredAt);
  const terms = useDeferredValue(query.trim().toLowerCase()).split(/\s+/).filter(Boolean);
  const visible = scope === "active" ? activeIssues : latest.filter(r => r.recoveredAt);
  const filtered = visible.filter(r => {
    const fields = [r.node, r.address, issueMethod(r), r.recoveryMethod, r.service, r.connection,
      r.uid, r.channel, labels[r.kind], r.code].join(" ").toLowerCase();
    return terms.every(term => {
      if (term.startsWith("service:")) return term === "service:" + r.service;
      if (term.startsWith("connection:")) return term === "connection:" + r.connection;
      return fields.includes(term);
    });
  });
  const details = (rows: ConnectionIssue[]) => <Table<ConnectionIssue> size="small" columns={columns} dataSource={rows}
      rowKey={r => JSON.stringify([r.node, r.process, r.channel, r.uid])}
      pagination={{pageSize: 10, hideOnSinglePage: true, showSizeChanger: false, showTotal: total => `共 ${total} 个连接`}}
      scroll={{x: 1053}} locale={{emptyText: visible.length ? "没有匹配的连接" : scope === "active" ? "当前没有 SDK 连接异常" : "暂无已恢复记录"}} />;
  return <Card title="SDK 连接异常" extra={<Typography.Text type="secondary">当前异常 {activeIssues.length}</Typography.Text>}>
    <Select aria-label="连接异常范围" value={scope} onChange={setScope} style={{marginRight: 10, marginBottom: 12}} options={[{value:"active",label:`当前异常 (${activeIssues.length})`},{value:"recovered",label:`已恢复 (${latest.length-activeIssues.length})`}]}/>
    {issues.length > 0 && <Input allowClear aria-label="筛选 SDK 连接异常" placeholder="搜索方法、机器、UID、频道名，或输入 service:2 connection:5" value={query} onChange={e => setQuery(e.target.value)} style={{maxWidth: 520, marginBottom: 12}} />}
    {visible.length <= 10 ? details(filtered) : <Table
      size="small" rowKey="key" dataSource={groupIssues(filtered)}
      locale={{emptyText:"没有匹配的连接"}}
      pagination={{pageSize:10, hideOnSinglePage:true, showSizeChanger:false}}
      columns={[
        {title:"节点", render:(_, g) => g.first.node},
        {title:"SDK 方法 / 回调", render:(_, g) => <code>{issueMethod(g.first) || labels[g.first.kind] || g.first.kind}</code>},
        {title:"原始码", render:(_, g) => g.first.code == null ? "未提供" : String(g.first.code)},
        {title:"影响频道", dataIndex:"channels"},
        {title:"影响连接", render:(_, g) => g.members.length}
      ]}
      expandable={{expandedRowRender:g => details(g.members), expandRowByClick:true,
        columnTitle:"明细", columnWidth:56}}
    />}

  </Card>;
}
