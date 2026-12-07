import { useEffect, useState, type CSSProperties } from "react";
import { Tooltip } from "antd";
import { api } from "../api";
import type { Series } from "./useHostTelemetry";
import "./node-process.css";

export const processIntervalSeconds = 10;
const processIntervalMs = processIntervalSeconds * 1000;

export type ProcessPage = {
  times: number[];
  rows: { pid: number; name: string; key: string; values: (number | null)[] }[];
  total: number;
  page: number;
  error?: string;
};
type Props = {
  node: string;
  label: string;
  minutes: number;
  intervalSeconds: number;
  frozenAt?: number;
  offset: number;
  onInspect: (fraction: number) => void;
  series: Series[];
  now: number;
  hostError?: string;
  load?: typeof readProcesses;
};
const formatTime = (t: number) =>
  new Date(t).toLocaleTimeString("zh-CN", {
    timeZone: "Asia/Shanghai",
    hour12: false,
  });
const readProcesses = (
  node: string,
  minutes: number,
  search: string,
  page: number,
  signal: AbortSignal,
  until?: number,
) => {
  const params = new URLSearchParams({
    minutes: String(minutes),
    search,
    page: String(page),
  });
  if (until !== undefined) params.set("until", String(until));
  return api<ProcessPage>(
    `/telemetry/processes/${encodeURIComponent(node)}?${params}`,
    "GET",
    undefined,
    undefined,
    signal,
  );
};
type Point = { at: number; value: number | null };
function Lane({
  label,
  detail,
  points,
  max,
  start,
  end,
  cursor,
  step,
  unit,
  color,
  inspect,
}: {
  label: string;
  detail: string;
  points: Point[];
  max: number;
  start: number;
  end: number;
  cursor: number;
  step: number;
  unit: string;
  color: string;
  inspect: (at: number) => void;
}) {
  let path = "",
    previous = 0,
    closest: Point | undefined;
  const x = (at: number) => ((at - start) / (end - start)) * 1000;
  for (const point of points) {
    if (point.at < start || point.at > end) continue;
    if (!closest || Math.abs(cursor - point.at) < Math.abs(cursor - closest.at))
      closest = point;
    if (point.value == null) {
      previous = 0;
      continue;
    }
    const y = 36 - (32 * point.value) / max;
    path +=
      (previous && point.at - previous < step * 1.7 ? "L" : "M") +
      x(point.at).toFixed(1) +
      "," +
      y.toFixed(1);
    // Render isolated samples, including processes that appeared for one interval.
    if (!previous || point.at - previous >= step * 1.7) path += "h0.01";
    previous = point.at;
  }
  const value =
    closest && Math.abs(closest.at - cursor) <= step * (cursor === end ? 1.6 : 0.65)
      ? closest.value
      : null;
  return (
    <div className="np-lane" style={{ "--trace": color } as CSSProperties}>
      <span className="np-name" title={label}>
        {label}
        <small>{detail}</small>
      </span>
      <div
        className="np-plot"
        onPointerMove={(e) => {
          const box = e.currentTarget.getBoundingClientRect();
          inspect(
            start +
              (end - start) *
                Math.max(0, Math.min(1, (e.clientX - box.left) / box.width)),
          );
        }}
      >
        <svg
          viewBox="0 0 1000 40"
          preserveAspectRatio="none"
          role="img"
          aria-label={label + "时间轴"}
        >
          <path
            d={path}
            fill="none"
            stroke={color}
            strokeWidth="1.8"
            strokeLinecap="round"
            vectorEffect="non-scaling-stroke"
          />
        </svg>
        <i style={{ left: x(cursor) / 10 + "%" }} />
      </div>
      <b>
        {value == null
          ? "—"
          : value.toFixed(unit === "Mb/s" ? 2 : 1) + " " + unit}
      </b>
    </div>
  );
}
export default function NodeProcessTimeline({
  node, label, minutes, intervalSeconds, frozenAt, offset, onInspect,
  series,
  now,
  hostError,
  load = readProcesses,
}: Props) {
  const [search, setSearch] = useState(""),
    [page, setPage] = useState(1);
  const [processes, setProcesses] = useState<ProcessPage | null>(null),
    [error, setError] = useState("");

  useEffect(() => {
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    setProcesses(null);
    setError("");
    async function poll() {
      try {
        const result = await load(
          node,
          Math.min(60, minutes),
          search.trim(),
          page,
          abort.signal,
          frozenAt,
        );
        if (!abort.signal.aborted) {
          setProcesses(result);
          setError("");
        }
      } catch (e) {
        if (!abort.signal.aborted) setError(String(e));
      }
      if (!abort.signal.aborted && frozenAt === undefined) timer = setTimeout(poll, processIntervalMs);
    }
    if (node) timer = setTimeout(poll, 150);
    return () => {
      abort.abort();
      clearTimeout(timer);
    };
  }, [node, minutes, search, page, load, frozenAt]);
  const hostStep = intervalSeconds * 1000;
  // Keep the process time axis current even when host history uses five-minute buckets.
  const end = now,
    start = end - minutes * 60000;
  const cursor = start + offset * (end - start);
  const inspect = (at: number) => onInspect((at - start) / (end - start));
  const host = series.find((s) => s.node === node);
  const samples = (host?.samples || []).filter(
    (p) => p.at >= start && p.at <= end,
  );
  const shared = { start, end, cursor, inspect };
  const axes = (
    <div className="np-axis">
      <span />
      <div>
        {[0, 0.5, 1].map((f) => (
          <time key={f}>
            {formatTime(start + (end - start) * f).slice(0, minutes <= 5 ? 8 : 5)}
          </time>
        ))}
      </div>
      <span>游标读数</span>
    </div>
  );
  const cpuMax = Math.max(
    100,
    ...(processes?.rows || []).map(
      (row) =>
        Math.ceil(Math.max(0, ...row.values.map((v) => v || 0)) / 100) * 100,
    ),
  );
  return (
    <section className="np-panel" aria-label={label + "主机与进程时间轴"}>
      <div className="np-tools">
        <h3>{label}</h3>
      </div>
      <label className="np-scrub">
        查看时刻
        <input
          aria-label="查看时刻"
          aria-valuetext={formatTime(cursor)}
          type="range"
          min={0}
          max={minutes * 12}
          step={1}
          value={Math.round(offset * minutes * 12)}
          onChange={(e) => onInspect(+e.target.value / (minutes * 12))}
        />
        <time>{formatTime(cursor)}</time>
      </label>
      <h3>整机资源</h3>
      {axes}
      {hostError && <p role="status">{hostError}</p>}
      {(
        [
          {
            key: "memoryUsed",
            label: "已用内存",
            unit: "GiB",
            factor: 1024 ** 3,
            color: "#b3a0f3",
          },
          {
            key: "transmitBps",
            label: "TX",
            unit: "Mb/s",
            factor: 1e6,
            color: "#69d7ad",
          },
          {
            key: "receiveBps",
            label: "RX",
            unit: "Mb/s",
            factor: 1e6,
            color: "#f1c27b",
          },
        ] as const
      ).map((m) => {
        const points = samples.map((p) => ({
          at: p.at,
          value: p[m.key] == null ? null : p[m.key]! / m.factor,
        }));
        const max = Math.max(
          1,
          Math.ceil(
            Math.max(
              ...points.map((p) => p.value || 0),
              m.key === "memoryUsed"
                ? (host?.latest?.memoryTotal || 0) / m.factor
                : 0,
            ),
          ),
        );
        return (
          <Lane
            key={m.key}
            {...shared}
            step={hostStep}
            label={m.label}
            unit={m.unit}
            color={m.color}
            detail={`0–${max} ${m.unit}`}
            points={points}
            max={max}
          />
        );
      })}
      <div className="np-sub">
        <h3>进程 CPU <Tooltip trigger={["hover", "focus", "click"]} title={`单核为 100% · 每 ${processIntervalSeconds} 秒采样 · 本页纵轴 0–${cpuMax}%${minutes > 60 ? " · 进程历史保留最近 1 小时" : ""}`}>
          <button type="button" className="np-help" aria-label="查看进程 CPU 指标说明">ⓘ</button>
        </Tooltip></h3>
        <input
          type="search"
          aria-label="搜索进程名或 PID"
          placeholder="搜索进程名或 PID"
          value={search}
          onChange={(e) => {
            setSearch(e.target.value);
            setPage(1);
          }}
        />
      </div>
      {axes}
      {(error || processes?.error) && (
        <p role="status">{error || processes?.error}</p>
      )}
      {processes?.rows.map((row) => (
        <Lane
          key={row.key}
          {...shared}
          step={processIntervalMs}
          unit="%"
          color="#81b7ff"
          max={cpuMax}
          label={row.name}
          detail={`PID ${row.pid}`}
          points={processes.times.map((at, i) => ({
            at,
            value: row.values[i],
          }))}
        />
      ))}
      {!processes?.rows.length && (
        <p>
          {!processes
            ? error
              ? "进程数据不可用"
              : "正在读取进程…"
            : processes.times.length
              ? "没有匹配的进程"
              : "该时间段暂无进程采样"}
        </p>
      )}
      {!!processes?.total && (
        <div className="np-pages">
          <span>
            共 {processes.total} 个进程 · 第 {processes.page} /{" "}
            {Math.ceil(processes.total / 12)} 页
          </span>
          <button
            disabled={processes.page <= 1}
            onClick={() => setPage(processes.page - 1)}
          >
            上一页
          </button>
          <button
            disabled={processes.page * 12 >= processes.total}
            onClick={() => setPage(processes.page + 1)}
          >
            下一页
          </button>
        </div>
      )}
    </section>
  );
}
