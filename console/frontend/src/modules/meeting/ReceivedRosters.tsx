import { useEffect, useState } from "react";
import {
  Alert,
  Button,
  Empty,
  Input,
  Select,
  Space,
  Table,
  Tag,
} from "antd";
import {CleanupButton} from "./CleanupButton";
interface Receipt {
  receiptRooms?:number;receiptTotal?:number;
 state:string;
  id: string;
  name: string;
  received: string;
  source: string;
  rooms: number;
  total: number;
}
interface Member {
  uid: string;
  nodeId: string;
  publishing: boolean;
}
interface Room {
  index: number;
  room: string;
  members: Member[];
}
import { Icon } from "../../components/Icons";
import { api } from "../../api";
const sources: Record<string, string> = {
  rtc: "RTC 监听",
  webhook: "RTC 通知",
  simulation: "模拟通知",
};

export function RosterRooms({receipt,scope="receipt"}:{receipt:Receipt;scope?:"receipt"|"run"}) {
  const [rooms, setRooms] = useState<Room[] | null>(null);
  const [error, setError] = useState(""),
    [retry, setRetry] = useState(0),
    [search, setSearch] = useState("");
  const [node, setNode] = useState("");
  useEffect(() => {
    let active = true;
    api<{ rooms: Room[] }>(
      "/meeting/jobs/" +
        encodeURIComponent(receipt.id) +
        "/requests?view=roster&scope="+scope,
    )
      .then((result) => {
        if (active) {
          setRooms(result.rooms);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      active = false;
    };
  }, [receipt.id, scope, retry]);
  const query = search.trim();
  const data = (rooms || []).filter(
    (r) =>
      (!node || r.members.some((m) => m.nodeId === node)) &&
      (r.room.includes(query) || r.members.some((m) => m.uid.includes(query))),
  );
  const nodes = Array.from(
    new Set(
      (rooms || []).flatMap((r) =>
        r.members.map((m) => m.nodeId).filter(Boolean),
      ),
    ),
  ).sort();
  return (
    <>
      <div className="table-toolbar">
        <strong>会议明细</strong>
        <Space wrap>
          <Input
            aria-label="查找会议号或 UID"
            placeholder="会议号或 UID"
            allowClear
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            style={{ width: 145 }}
          />
          <Select
            aria-label="清单节点筛选"
            value={node}
            onChange={setNode}
            style={{ minWidth: 120 }}
            options={[
              { value: "", label: "全部节点" },
              ...nodes.map((value) => ({ value, label: value })),
            ]}
          />
        </Space>
      </div>
      {error ? (
        <Alert
          type="error"
          title={error}
          action={<Button onClick={() => setRetry((n) => n + 1)}>重试</Button>}
        />
      ) : (
        <Table<Room>
          key={node + "/" + query}
          rowKey="room"
          size="small"
          className="channel-allocation-table"
          scroll={{ x: 650 }}
          dataSource={data}
          loading={rooms === null}
          pagination={{
            pageSize: 10,
            showSizeChanger: false,
            hideOnSinglePage: true,
          }}
          locale={{
            emptyText: (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description="未找到匹配的会议"
              />
            ),
          }}
          columns={[
            { title: "index", dataIndex: "index", width: 75 },
            {
              title: "会议号",
              dataIndex: "room",
              width: 160,
              render: (room: string) => <code>{room}</code>,
            },
            {
              title: "UID / 所属节点 / 角色",
              render: (_, r) => (
                <div className="channel-uid-list">
                  {r.members.map((m) => (
                    <div className="channel-uid-member" key={m.uid}>
                      <code>{m.uid}</code>
                      <span>{m.nodeId || "—"}</span>
                      <Tag color={m.publishing ? "cyan" : "default"}>
                        {m.publishing ? "发流" : "收流"}
                      </Tag>
                    </div>
                  ))}
                </div>
              ),
            },
            {
              title: "清单人数",
              width: 110,
              render: (_, r) => r.members.length,
            },
          ]}
        />
      )}
    </>
  );
}

export default function ReceivedRosters({ jobs,onClean,busy }: { jobs: Receipt[];onClean:(id:string)=>void;busy:boolean }) {
  const [search, setSearch] = useState("");
  const query = search.trim().toLowerCase();
  const sorted = jobs
    .filter((job) => (job.id + " " + job.name).toLowerCase().includes(query))
    .sort((a, b) => Date.parse(b.received) - Date.parse(a.received));
  return (
    <section aria-label="任务接收记录">
      <div className="table-toolbar">
        <Input
          aria-label="查找任务号或名称"
          prefix={<Icon name="search" size={15} />}
          placeholder="查找任务号或名称"
          allowClear
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          style={{ width: 230, maxWidth: "100%" }}
        />
      </div>
      <Table<Receipt>
        key={query}
        size="small"
        rowKey="id"
        dataSource={sorted}
        scroll={{ x: 760 }}
        pagination={{
          pageSize: 10,
          showSizeChanger: false,
          hideOnSinglePage: true,
        }}
        locale={{
          emptyText: (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={query ? "未找到匹配的任务" : "尚未收到任务清单"}
            />
          ),
        }}
        expandable={{
          expandRowByClick: true,
          columnTitle: "展开",
          columnWidth: 60,
          expandedRowRender: (receipt) => (
            <RosterRooms key={receipt.id} receipt={receipt} />
          ),
        }}
        columns={[
          {
            title: "任务",
            render: (_, receipt) => (
              <div className="mc-task-name">
                {receipt.name && receipt.name !== receipt.id && <strong>{receipt.name}</strong>}
                <code>{receipt.id}</code>
              </div>
            ),
          },
          {
            title: "接收时间",
            dataIndex: "received",
            render: (received: string) =>
              new Date(received).toLocaleString("zh-CN", { hour12: false }),
          },
          {
            title: "会议数",
            dataIndex: "rooms",
            render: (rooms:number,r:Receipt) => (r.receiptRooms??rooms) + " 场",
          },
          {
            title: "成员数",
            dataIndex: "total",
            render: (total:number,r:Receipt) => (r.receiptTotal??total) + " 人",
          },
          {title:"RTC 状态",render:(_,r)=><Tag color={r.state==="cleanable"?"default":"green"}>{r.state==="cleanable"?"可删除":"运行中"}</Tag>},
          {title:"操作",render:(_,r)=>r.state==="cleanable"?<span onClick={event=>event.stopPropagation()}><CleanupButton disabled={busy} onClean={()=>onClean(r.id)}/></span>:"—"},
          {
            title: "来源",
            dataIndex: "source",
            render: (source: string) => <Tag>{sources[source] || "通知"}</Tag>,
          },
        ]}
      />
    </section>
  );
}
