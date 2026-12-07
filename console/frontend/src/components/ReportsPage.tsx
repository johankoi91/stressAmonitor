/// <reference types="vite/client" />
import { useEffect, useMemo, useRef, useState } from "react";
import { Alert, Button, Card, Empty, Select, Space, Spin } from "antd";
import type { Host, NodeState } from "../types";
import { api } from "../api";
import viewer from "../../../docs/offline-report/index.html?raw";

interface ReportHeader {
  id: string;
  host: string;
  hostName?: string;
  name: string;
  start: string;
  state: string;
}

// The recorder appends a numeric suffix for additional machines in the same run.
function groupTasks(rows: ReportHeader[]) {
  const tasks = new Map<string, ReportHeader[]>();
  for (const row of rows) {
    const id = row.id.replace(/\.\d+$/, "");
    const entries = tasks.get(id) ?? [];
    entries.push(row);
    tasks.set(id, entries);
  }
  return tasks;
}

function reportDocument(data: unknown) {
  // Embed only JSON in the trusted viewer, including when opening a local HTML report.
  const json = JSON.stringify(data).replace(/</g, "\\u003c");
  return viewer.replace('<script type="application/json" id="rr-archive">null</script>',
    () => '<script type="application/json" id="rr-archive">' + json + '</script>');
}

interface ReportsPageProps {
  taskState?: string;
  nodes: NodeState[];
  hosts: Host[];
  targets: string[];
  locked: boolean;
  dirty: boolean;
  saving: boolean;
  onTargetsChange: (ids: string[]) => void;
  onSave: () => void;
}

export default function ReportsPage({
  taskState, nodes, hosts, targets, locked, dirty, saving, onTargetsChange, onSave,
}: ReportsPageProps) {
  const [headers, setHeaders] = useState<ReportHeader[]>([]);
  const tasks = useMemo(() => groupTasks(headers), [headers]);
  const [selected, setSelected] = useState("");
  const [document, setDocument] = useState("");
  const [local, setLocal] = useState<{name: string; content: string} | null>(null);
  const [error, setError] = useState("");
  const [listError, setListError] = useState("");
  const [revision, refresh] = useState(0);
  const [loading, setLoading] = useState(true);
  const input = useRef<HTMLInputElement>(null);
  const frame = useRef<HTMLIFrameElement>(null);
  function sizeTimeline() {
    frame.current?.contentWindow?.postMessage({
      type: "rtc-report-layout",
      viewportWidth: window.innerWidth,
    }, "*");
  }
  useEffect(() => {
    window.addEventListener("resize", sizeTimeline);
    return () => window.removeEventListener("resize", sizeTimeline);
  }, []);
  useEffect(() => {
    const abort = new AbortController();
    api<ReportHeader[]>("/reports", "GET", undefined, undefined, abort.signal).then(rows => {
      setHeaders(rows);
      setListError("");
      const groups = groupTasks(rows);
      setSelected(id => id === "local" || groups.has(id) ? id : groups.keys().next().value ?? "");
    }).catch(e => { if (!abort.signal.aborted) setListError(e.message); })
      .finally(() => { if (!abort.signal.aborted) setLoading(false); });
    return () => abort.abort();
  }, [revision, taskState]);
  const entries = tasks.get(selected);
  const recording = entries?.some(row => row.state === "recording");
  useEffect(() => {
    const abort = new AbortController();
    setError("");
    setDocument("");
    if (selected === "local") setDocument(local?.content || "");
    else if (entries && !recording) {
      Promise.all(entries.map(row => api<unknown>("/reports/" + encodeURIComponent(row.id), "GET", undefined, undefined, abort.signal)))
        .then(hosts => {
          const data = hosts.length === 1 ? hosts[0] : {format: "rtc-task-report-v1", hosts};
          if (!abort.signal.aborted) setDocument(reportDocument(data));
        })
        .catch(e => { if (!abort.signal.aborted) setError(e.message); });
    }
    return () => abort.abort();
  }, [selected, entries, recording, local, revision]);
  async function openFile(file: File) {
    try {
      const content = await file.text();
      const payload = content.trimStart().startsWith("{") ? content :
        content.match(/<script type="application\/json" id="rr-archive">([^<]*)<\/script>/)?.[1];
      if (!payload) throw Error();
      const data = JSON.parse(payload);
      const hosts = data?.format === "rtc-task-report-v1" ? data.hosts : [data];
      if (!Array.isArray(hosts) || !hosts.length || hosts.some(host => !host?.format || !Array.isArray(host.samples) || !host.samples.length)) throw Error();
      setLocal({name: file.name, content: reportDocument(data)});
      setSelected("local");
      setError("");
    } catch { setError("无法打开报告，请选择导出的 HTML 或采样 JSON。"); }
  }

  return <Space direction="vertical" size="middle" style={{width: "100%"}}>
    <Card size="small" title="报告目标机器">
      <Space wrap>
        <Select mode="multiple" aria-label="报告目标机器" disabled={locked}
          style={{minWidth:320}} placeholder="选择一台或多台在线机器"
          value={targets} onChange={onTargetsChange}
          options={nodes.map(node => {
            const host = hosts.find(item => item.id === node.id);
            return {
              value: node.id,
              disabled: !node.online && !targets.includes(node.id),
              label: [node.id, host?.name || node.name, node.address || host?.address,
                node.online ? "在线" : "离线"].filter(Boolean).join(" · "),
            };
          })}/>
        <Button onClick={onSave} loading={saving} disabled={locked || !dirty}
          type={dirty ? "primary" : "default"}>保存配置</Button>
      </Space>
      <p className="secondary-text small-text">下次压测的报告将展示所选机器的资源曲线。</p>
    </Card>
    <Space wrap>
      <Select aria-label="选择压测报告" style={{minWidth: 320}} placeholder="选择压测报告"
        value={selected || undefined} onChange={setSelected} options={[
          ...(local ? [{value: "local", label: local.name}] : []),
          ...Array.from(tasks, ([id, group]) => ({value: id, label: [
            new Date(group[0].start).toLocaleString("zh-CN"), group[0].name,
            group.length > 1 ? group.length + " 台机器" : group[0].hostName || group[0].host,
            group.some(row => row.state === "recording") ? "采样中" : ""
          ].filter(Boolean).join(" · ")}))
        ]}/>
      <Button onClick={() => input.current?.click()}>打开本地报告</Button>
      <Button onClick={() => refresh(n => n + 1)}>刷新报告</Button>
      <input ref={input} hidden type="file" accept=".html,.json" onChange={event => {
        const file = event.target.files?.[0];
        if (file) void openFile(file);
        event.target.value = "";
      }}/>
    </Space>
    {(listError || error) && <Alert type="error" showIcon title={error || listError}/>}
    {document ? <iframe ref={frame} onLoad={sizeTimeline} title="任务压测报告" sandbox="allow-scripts allow-downloads"
      style={{border: 0, width: "100%", height: "75vh", minHeight: 520}} srcDoc={document}/> :
      recording ? <Alert type="info" showIcon title="正在记录压测数据，任务结束后可查看并导出报告。"/> :
      loading || (selected && !error) ? <Spin/> :
      <Card><Empty description="暂无报告。选择报告目标机器并启动压测后，可在这里查看报告。"/></Card>}
  </Space>;
}
