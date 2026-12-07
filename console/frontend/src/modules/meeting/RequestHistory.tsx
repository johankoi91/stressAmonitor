import { MeetingDetail } from "./MeetingDetail";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  Alert,
  Button,
  Card,
  Input,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from "antd";
import { api } from "../../api";

interface RequestRow {
  seq: number;
  attempt: number;
  room: string;
  uid: string;
  step: string;
  method: string;
  path: string;
  started: string;
  durationMs: number;
  state: "running" | "ok" | "failed";
  httpStatus?: number;
  code?: number;
  traceId?: string;
  detail?: string;
}
interface Result {
  total: number;
  items: RequestRow[];
}
const labels = { running: "请求中", ok: "成功", failed: "失败" };
const pageSize = 25;
interface BodyPreview {
  text?: string;
  bytes: number;
  note?: string;
}
interface Exchange {
  request: BodyPreview;
  response: BodyPreview;
  error?: string;
}

function BodyPanel({
  title,
  body,
  empty,
}: {
  title: string;
  body: BodyPreview;
  empty: string;
}) {
  return (
    <div style={{ flex: "1 1 320px", minWidth: 0 }}>
      <Typography.Text strong>{title}</Typography.Text>{" "}
      <Typography.Text type="secondary">{body.bytes} B</Typography.Text>
      {body.text ? (
        <pre
          style={{
            margin: "6px 0",
            whiteSpace: "pre-wrap",
            overflowWrap: "anywhere",
            maxHeight: 320,
            overflow: "auto",
          }}
        >
          {body.text}
        </pre>
      ) : (
        !body.note && <div>{empty}</div>
      )}
      {body.note && (
        <Typography.Text type="secondary">{body.note}</Typography.Text>
      )}
    </div>
  );
}

function RequestDetail({ task, row }: { task: string; row: RequestRow }) {
  const [data, setData] = useState<{
    record: RequestRow;
    exchange: Exchange;
  } | null>(null);
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    let alive = true;
    api<{ record: RequestRow; exchange: Exchange }>(
      "/meeting/jobs/" + encodeURIComponent(task) + "/requests?seq=" + row.seq,
    )
      .then((v) => {
        if (alive) {
          setData(v);
          setError("");
        }
      })
      .catch((e) => {
        if (alive) setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      alive = false;
    };
  }, [task, row.seq, row.state, retry]);
  if (error)
    return (
      <Alert
        type="error"
        title={error}
        action={<Button onClick={() => setRetry((v) => v + 1)}>重试</Button>}
      />
    );
  if (!data) return <span>正在读取请求详情…</span>;
  const { record, exchange } = data;
  return (
    <div style={{ overflowWrap: "anywhere" }}>
      <code>
        {record.method} {record.path}
      </code>
      {record.traceId && <div>Trace ID　{record.traceId}</div>}
      <div
        style={{ display: "flex", flexWrap: "wrap", gap: 16, margin: "12px 0" }}
      >
        <BodyPanel title="请求体" body={exchange.request} empty="无请求体" />
        <BodyPanel
          title="响应体"
          body={exchange.response}
          empty={
            record.state === "running"
              ? "等待响应"
              : record.httpStatus
                ? "响应体为空"
                : "未收到 HTTP 响应"
          }
        />
      </div>
      {record.state === "failed" && (
        <Alert
          type="error"
          showIcon
          title={record.detail || "请求失败"}
          description={exchange.error}
        />
      )}
    </div>
  );
}

interface RoomGroup {
  room: string;
  rows: RequestRow[];
  ok: number;
  failed: number;
  running: number;
}

function RoomRequests({ id, rows }: { id: string; rows: RequestRow[] }) {
  return (
    <Table<RequestRow>
      size="small"
      rowKey="seq"
      dataSource={rows}
      scroll={{ x: 800 }}
      pagination={{ pageSize, showSizeChanger: false, hideOnSinglePage: true }}
      expandable={{
        expandedRowRender: (r) => <RequestDetail task={id} row={r} />,
      }}
      columns={[
        { title: "序号", dataIndex: "seq" },
        {
          title: "发起时间",
          render: (_, r) =>
            new Date(r.started).toLocaleString("zh-CN", { hour12: false }),
        },
        { title: "执行轮次", dataIndex: "attempt" },
        { title: "成员 UID", dataIndex: "uid" },
        { title: "步骤", dataIndex: "step" },
        {
          title: "结果",
          render: (_, r) => (
            <Tag
              color={
                r.state === "failed"
                  ? "red"
                  : r.state === "ok"
                    ? "green"
                    : "blue"
              }
            >
              {labels[r.state]}
            </Tag>
          ),
        },
        {
          title: "HTTP / 业务码",
          render: (_, r) => (r.httpStatus ?? "—") + " / " + (r.code ?? "—"),
        },
        {
          title: "耗时",
          render: (_, r) =>
            r.state === "running" ? "—" : r.durationMs + " ms",
        },
      ]}
    />
  );
}

// Sequence numbers are append-only. Completed entries never change; refresh
// the suffix from the earliest unfinished request to include state transitions.
function useRequestRows(id: string) {
  const [rows, setRows] = useState<RequestRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const refresh = useRef<() => void>(() => {});
  useEffect(() => {
    let active = true,
      busy = false,
      cache: RequestRow[] = [],
      firstMutable = 0;
    setRows([]);
    setLoading(true);
    setError("");
    async function load() {
      if (busy) return;
      busy = true;
      try {
        let offset = firstMutable;
        const url =
          "/meeting/jobs/" +
          encodeURIComponent(id) +
          "/requests?limit=200&offset=";
        const first = await api<Result>(url + offset);
        if (!active) return;
        const total = first.total;
        const updates = first.items.slice();
        offset += updates.length;
        while (offset < total) {
          const next = await api<Result>(url + offset);
          if (!active) return;
          if (!next.items.length) throw new Error("请求记录已变化，请刷新。");
          const batch = next.items.slice(0, total - offset);
          updates.push(...batch);
          offset += batch.length;
        }
        if (updates.length) {
          cache = cache.slice(0, firstMutable).concat(updates);
          while (
            firstMutable < cache.length &&
            cache[firstMutable].state !== "running"
          )
            firstMutable++;
          setRows(cache);
        }
        setError("");
      } catch (e) {
        if (active) setError(e instanceof Error ? e.message : String(e));
      } finally {
        busy = false;
        if (active) setLoading(false);
      }
    }
    refresh.current = load;
    void load();
    const timer = setInterval(() => {
      if (!document.hidden) void load();
    }, 3000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [id]);
  return { rows, loading, error, refresh };
}

export default function RequestHistory({
  id,
  name,
  close,
}: {
  id: string;
  name: string;
  close: () => void;
}) {
  const [room, setRoom] = useState(""),
    [uid, setUID] = useState(""),
    [state, setState] = useState("");
  const [page, setPage] = useState(1);
  const { rows, loading, error, refresh } = useRequestRows(id);
  const groups = useMemo(() => {
    const byRoom = new Map<string, RoomGroup>();
    for (const row of rows) {
      if (
        (room.trim() && row.room !== room.trim()) ||
        (uid.trim() && row.uid !== uid.trim()) ||
        (state && row.state !== state)
      )
        continue;
      let group = byRoom.get(row.room);
      if (!group) {
        group = { room: row.room, rows: [], ok: 0, failed: 0, running: 0 };
        byRoom.set(row.room, group);
      }
      group.rows.push(row);
      group[row.state]++;
    }
    return Array.from(byRoom.values()).sort((a, b) =>
      a.room.localeCompare(b.room),
    );
  }, [rows, room, uid, state]);
  return (
    <MeetingDetail
      title={"请求记录 · " + name}
      onBack={close}
    >
      <Card size="small" className="channel-allocation-panel">
        <div className="table-toolbar">
          <h2>会议请求清单</h2>
          <Space wrap>
            <Input
              aria-label="按会议号筛选"
              placeholder="会议号"
              allowClear
              value={room}
              onChange={(e) => {
                setRoom(e.target.value);
                setPage(1);
              }}
              style={{ width: 150 }}
            />
            <Input
              aria-label="按 UID 筛选"
              placeholder="成员 UID"
              allowClear
              value={uid}
              onChange={(e) => {
                setUID(e.target.value);
                setPage(1);
              }}
              style={{ width: 135 }}
            />
            <Select
              aria-label="请求状态"
              value={state}
              onChange={(v) => {
                setState(v);
                setPage(1);
              }}
              options={[
                { value: "", label: "全部状态" },
                ...Object.entries(labels).map(([value, label]) => ({
                  value,
                  label,
                })),
              ]}
            />
            <Button onClick={() => refresh.current()}>刷新记录</Button>
            <Typography.Text type="secondary">
              {groups.length} 场会议 ·{" "}
              {groups.reduce((n, g) => n + g.rows.length, 0)} 次请求
            </Typography.Text>
          </Space>
        </div>
        {error && <Alert type="error" showIcon title={error} />}
        <Table<RoomGroup>
          className="channel-allocation-table"
          scroll={{ x: 650 }}
          size="small"
          rowKey="room"
          dataSource={groups}
          loading={loading}
          pagination={{
            current: page,
            pageSize: 10,
            onChange: setPage,
            showSizeChanger: false,
            hideOnSinglePage: true,
          }}
          locale={{
            emptyText:
              room || uid || state ? "没有匹配的请求" : "尚未发出会议请求",
          }}
          expandable={{
            expandRowByClick: true,
            expandedRowRender: (g) => (
              <RoomRequests
                key={[g.room, uid, state].join("/")}
                id={id}
                rows={g.rows}
              />
            ),
          }}
          columns={[
            {
              title: "会议号",
              dataIndex: "room",
              width: 160,
              render: (value: string) => <code>{value}</code>,
            },
            {
              title: "成员 UID",
              render: (_, g) => (
                <div className="channel-uid-list">
                  {Array.from(new Set(g.rows.map((r) => r.uid))).map((uid) => (
                    <code key={uid}>{uid}</code>
                  ))}
                </div>
              ),
            },
            { title: "请求数", render: (_, g) => g.rows.length },
            { title: "成功", dataIndex: "ok" },
            {
              title: "失败",
              dataIndex: "failed",
              render: (n: number) => (n ? <Tag color="red">{n}</Tag> : 0),
            },
            { title: "请求中", dataIndex: "running" },
          ]}
        />
      </Card>
    </MeetingDetail>
  );
}
