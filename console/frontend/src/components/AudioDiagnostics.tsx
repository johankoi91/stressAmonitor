import { useEffect, useRef, useState } from "react";
import {
  Alert,
  Badge,
  Button,
  Card,
  Empty,
  Select,
  Space,
  Typography,
} from "antd";
import { api } from "../api";
import type { Task } from "../types";
import AudioTimeline, {
  type AudioSample,
  type AudioObservation,
  sampleTime,
} from "./AudioTimeline";

type AudioTarget = { channel: string; uid: number; remoteUid?: number };
type LoadSample = (id: string, target: AudioTarget, signal: AbortSignal) => Promise<AudioSample>;
const loadLiveSample: LoadSample = (id, target, signal) =>
  api<AudioSample>(`/tasks/${encodeURIComponent(id)}/audio-snapshot`, "POST", target, undefined, signal);

export function SnapshotQuery({ task, loadSample = loadLiveSample, initialTarget }: {
  task: Pick<Task, "id" | "name" | "plan">;
  loadSample?: LoadSample;
  initialTarget?: AudioTarget;
}) {
  const [channel, setChannel] = useState<string | undefined>(initialTarget?.channel);
  const [localUID, setLocalUID] = useState<number | undefined>(initialTarget?.uid);
  const [remoteUID, setRemoteUID] = useState<number | undefined>(initialTarget?.remoteUid);
  const [history, setHistory] = useState<AudioObservation[]>([]);
  const [error, setError] = useState("");
  const [running, setRunning] = useState(false);
  const [ended, setEnded] = useState(false);
  const [minutes, setMinutes] = useState(1);
  const historyVersion = useRef(0);
  const active = useRef<AbortController | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  function cancel() {
    active.current?.abort();
    active.current = null;
    clearTimeout(timer.current);
  }
  useEffect(() => cancel, []);
  function stop() {
    cancel();
    setRunning(false);
    setEnded(true);
  }
  function clearHistory() {
    historyVersion.current++;
    setHistory([]);
  }
  function clear() {
    clearHistory();
    setError("");
    setEnded(false);
  }
  function start() {
    if (!channel || !localUID || active.current) return;
    clear();
    setRunning(true);
    const controller = new AbortController();
    active.current = controller;
    const target = {channel, uid: localUID, remoteUid: remoteUID};
    async function next() {
      const began = performance.now();
      const version = historyVersion.current;
      try {
        const sample = await loadSample(task.id, target, controller.signal);
        if (controller.signal.aborted) return;
        const stamps = [sample.local?.at, sample.remote?.at]
          .filter((v): v is string => !!v)
          .map(Date.parse);
        const at = stamps.length ? Math.max(...stamps) : Date.now();
        if (version === historyVersion.current) {
          setHistory((prev) =>
            [
              ...prev.filter((point) => point.at >= at - 15 * 60000),
              { at, sample },
            ].slice(-600),
          );
        }
        timer.current = setTimeout(
          next,
          Math.max(100, 2000 - (performance.now() - began)),
        );
      } catch (err) {
        if (controller.signal.aborted) return;
        setError(err instanceof Error ? err.message : "采样失败");
        stop();
      }
    }
    void next();
  }
  const channels = new Set<string>();
  const connections = [];
  for (const host of task.plan.hosts) {
    for (const process of host.processes) {
      for (const conn of process.connections) {
        channels.add(conn.channel);
        if (conn.channel === channel)
          connections.push({ ...conn, node: host.nodeId || host.host });
      }
    }
  }
  const latest = history.at(-1);
  return (
    <div className="host-telemetry page-stack">
      <div className="telemetry-toolbar">
        <h2>音频诊断时间轴</h2>
        <Space wrap>
          <Select
            aria-label="诊断时间范围"
            value={minutes}
            onChange={setMinutes}
            options={[1, 5, 15].map((value) => ({
              value,
              label: `最近 ${value} 分钟`,
            }))}
          />
          {running ? (
            <Button danger onClick={stop}>
              结束诊断
            </Button>
          ) : (
            <Button type="primary" disabled={!localUID} onClick={start}>
              开始诊断
            </Button>
          )}
          <Button disabled={history.length === 0} onClick={clearHistory}>
            清理数据
          </Button>
        </Space>
      </div>
      <Card
        size="small"
        title="诊断目标"
        extra={<Typography.Text type="secondary">{task.name}</Typography.Text>}
      >
        <Space wrap align="end">
          <label>
            频道
            <br />
            <Select
              aria-label="频道"
              showSearch
              disabled={running}
              value={channel}
              placeholder="选择或搜索频道"
              style={{ width: 230 }}
              options={[...channels].map((value) => ({ value, label: value }))}
              onChange={(v) => {
                setChannel(v);
                setLocalUID(undefined);
                setRemoteUID(undefined);
                clear();
              }}
            />
          </label>
          <label>
            本地 UID
            <br />
            <Select
              aria-label="本地 UID"
              showSearch
              disabled={!channel || running}
              value={localUID}
              placeholder="选择本地连接"
              style={{ width: 195 }}
              options={connections.map((c) => ({
                value: c.uid,
                label: `${c.uid} · 节点 ${c.node}`,
              }))}
              onChange={(v) => {
                setLocalUID(v);
                setRemoteUID(undefined);
                clear();
              }}
            />
          </label>
          <label>
            远端 UID（可选）
            <br />
            <Select
              aria-label="远端 UID"
              showSearch
              allowClear
              disabled={!localUID || running}
              value={remoteUID}
              placeholder="仅查本地"
              style={{ width: 175 }}
              options={connections
                .filter((c) => c.uid !== localUID && c.audioSource >= 0)
                .map((c) => ({ value: c.uid, label: String(c.uid) }))}
              onChange={(v) => {
                setRemoteUID(v);
                clear();
              }}
            />
          </label>
        </Space>
      </Card>
      <div className="telemetry-meta" role="status">
        <Space wrap>
          <Badge
            status={running ? "processing" : "default"}
            text={
              running
                ? latest
                  ? "诊断中"
                  : "等待采样"
                : ended
                  ? "诊断已结束"
                  : "待开始"
            }
          />
          {latest && (
            <Typography.Text type="secondary">
              最近采样 {sampleTime(latest.at)}
            </Typography.Text>
          )}
          {latest && remoteUID && !latest.sample.remote && (
            <Typography.Text type="secondary">
              本次未收到远端 UID {remoteUID} 的音轨统计
            </Typography.Text>
          )}
        </Space>
      </div>
      {error && <Alert type="error" showIcon title={error} />}
      {(running || ended) && (
        <AudioTimeline
          history={history}
          minutes={minutes}
          hasPeer={remoteUID !== undefined}
        />
      )}
    </div>
  );
}

export default function AudioDiagnostics({ task }: { task?: Task }) {
  if (!task || task.state !== "running" || task.config.engine !== "go-sdk")
    return (
      <Card>
        <Empty description="运行 Go SDK 压测任务后，可在这里开始音频诊断。" />
      </Card>
    );
  return <SnapshotQuery key={task.id} task={task} />;
}
