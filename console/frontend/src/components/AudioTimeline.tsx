import { useEffect, useId, useRef, useState, type CSSProperties } from "react";
import { Card } from "antd";

export interface AudioSample {
  local?: {
    at: string;
    txKbps: number;
    rxKbps: number;
    txBytes: number;
    rxBytes: number;
    txLoss: number;
    rxLoss: number;
    delayMs: number;
  };
  remote?: {
    at: string;
    kbps: number;
    bytes: number;
    frameLoss: number;
    jitterMs: number;
    frozenMs: number;
  };
}
export interface AudioObservation {
  at: number;
  sample: AudioSample;
}
type Inspection = { row: AudioObservation; at: number; panel: string };
type Trace = {
  name: string;
  side: "local" | "remote";
  read: (s: AudioSample) => number | undefined;
};
type Panel = { title: string; unit: string; traces: Trace[] };
const local = (
  name: string,
  key: Exclude<keyof NonNullable<AudioSample["local"]>, "at">,
): Trace => ({ name, side: "local", read: (s) => s.local?.[key] });
const remote = (
  name: string,
  key: Exclude<keyof NonNullable<AudioSample["remote"]>, "at">,
): Trace => ({ name, side: "remote", read: (s) => s.remote?.[key] });
const panels: Panel[] = [
  {
    title: "音频码率",
    unit: "Kbps",
    traces: [
      local("本地发送", "txKbps"),
      local("本地接收", "rxKbps"),
      remote("远端音轨", "kbps"),
    ],
  },
  {
    title: "丢包与丢帧率",
    unit: "%",
    traces: [
      local("上行丢包", "txLoss"),
      local("下行丢包", "rxLoss"),
      remote("音轨丢帧", "frameLoss"),
    ],
  },
  {
    title: "音频延迟",
    unit: "ms",
    traces: [local("网络延迟", "delayMs"), remote("抖动缓冲", "jitterMs")],
  },
  {
    title: "累计音频字节",
    unit: "B",
    traces: [
      local("本地发送", "txBytes"),
      local("本地接收", "rxBytes"),
      remote("远端音轨", "bytes"),
    ],
  },
  {
    title: "远端累计卡顿",
    unit: "ms",
    traces: [remote("累计卡顿", "frozenMs")],
  },
];
const colors = ["#76afff", "#52d3bc", "#f5be73"];
export const sampleTime = (ms: number) =>
  new Date(ms).toLocaleTimeString("zh-CN", {
    hour12: false,
    timeZone: "Asia/Shanghai",
  });
const compact = new Intl.NumberFormat("zh-CN", {
  notation: "compact",
  maximumFractionDigits: 1,
});

function Chart({
  panel,
  rows,
  start,
  end,
  hasPeer,
  inspection,
  setInspection,
}: {
  panel: Panel;
  rows: AudioObservation[];
  start: number;
  end: number;
  hasPeer: boolean;
  inspection: Inspection | null;
  setInspection: (v: Inspection | null) => void;
}) {
  const tooltipId = useId();
  const ref = useRef<SVGSVGElement>(null);
  const [width, setWidth] = useState(500);
  useEffect(() => {
    if (!ref.current) return;
    const observer = new ResizeObserver(([entry]) =>
      setWidth(Math.max(220, entry.contentRect.width)),
    );
    observer.observe(ref.current);
    return () => observer.disconnect();
  }, []);
  const traces = panel.traces.filter((t) => hasPeer || t.side === "local");
  const left = 60,
    right = width - 12,
    top = 12,
    bottom = 164,
    height = 194;
  const max = Math.max(
    1,
    ...rows.flatMap((r) => traces.map((t) => t.read(r.sample) ?? 0)),
  );
  const x = (at: number) =>
      left + ((at - start) / (end - start)) * (right - left),
    y = (n: number) => bottom - (n / max) * (bottom - top);
  const inspected = inspection && rows.includes(inspection.row) ? inspection : null;
  const selected = inspected?.row ?? rows.at(-1);
  const showTooltip = inspected?.panel === panel.title;
  function inspectAt(target: number) {
    let nearest: Inspection | null = null;
    let distance = Infinity;
    const sides = new Set(traces.map((trace) => trace.side));
    for (const row of rows) {
      for (const side of sides) {
        const stamp = row.sample[side]?.at;
        if (!stamp) continue;
        const at = Date.parse(stamp);
        const delta = Math.abs(at - target);
        if (at >= start && at <= end && delta < distance) {
          nearest = { row, at, panel: panel.title };
          distance = delta;
        }
      }
    }
    if (nearest?.row !== inspected?.row || nearest?.at !== inspected?.at || nearest?.panel !== inspected?.panel)
      setInspection(nearest);
  }
  return (
    <Card className="telemetry-chart" size="small">
      <div className="telemetry-chart-title">
        <h3>{panel.title}</h3>
        <span>{panel.unit}</span>
      </div>
      <div className="telemetry-plot">
        <svg
          ref={ref}
          viewBox={`0 0 ${width} ${height}`}
          tabIndex={0}
          role="img"
          aria-label={panel.title + "时间轴，左右方向键查看采样"}
          aria-describedby={showTooltip ? tooltipId : undefined}
          onPointerMove={(e) => {
            const box = e.currentTarget.getBoundingClientRect();
            inspectAt(
              start +
                (((e.clientX - box.left) * width / box.width - left) / (right - left)) *
                  (end - start),
            );
          }}
          onPointerLeave={() => setInspection(null)}
          onBlur={() => setInspection(null)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              setInspection(null);
              return;
            }
            if (
              !["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key) ||
              !rows.length
            )
              return;
            e.preventDefault();
            const index = selected ? rows.indexOf(selected) : rows.length - 1;
            const nextIndex = index + (e.key === "ArrowLeft" ? -1 : 1);
            const row = e.key === "Home" ? rows[0]
              : e.key === "End" ? rows[rows.length - 1]
              : rows[Math.max(0, Math.min(rows.length - 1, nextIndex))];
            setInspection({ row, at: row.at, panel: panel.title });
          }}
        >
          {[0, 0.5, 1].map((f) => (
            <g key={f}>
              <line
                x1={left}
                x2={right}
                y1={y(f * max)}
                y2={y(f * max)}
                className="chart-grid"
              />
              <text x={left - 7} y={y(f * max) + 4} textAnchor="end">
                {compact.format(max * f)}
              </text>
            </g>
          ))}
          {traces.map((t, i) => {
            let path = "",
              last: number | undefined;
            const dots = rows.flatMap((r) => {
              const n = t.read(r.sample),
                stamp = r.sample[t.side]?.at;
              if (n === undefined || !stamp) {
                last = undefined;
                return [];
              }
              const at = Date.parse(stamp);
              if (at < start || at > end) return [];
              path +=
                (last === undefined || at - last > 8000 ? "M" : "L") +
                x(at) +
                "," +
                y(n) +
                " ";
              last = at;
              return [{ at, n }];
            });
            return (
              <g
                key={t.name}
                style={{ "--node-color": colors[i] } as CSSProperties}
              >
                <path
                  className="chart-line"
                  fill="none"
                  strokeWidth={2}
                  strokeDasharray={
                    i === 1 ? "6 3" : i === 2 ? "2 3" : undefined
                  }
                  d={path}
                />
                {dots.map(({ at, n }, j) => (
                  <circle
                    className="chart-point"
                    key={j}
                    cx={x(at)}
                    cy={y(n)}
                    r={2}
                  />
                ))}
              </g>
            );
          })}
          {[start, (start + end) / 2, end].map((at, i) => (
            <text
              key={i}
              x={x(at)}
              y={height - 6}
              textAnchor={i === 0 ? "start" : i === 2 ? "end" : "middle"}
            >
              {sampleTime(at)}
            </text>
          ))}
          {inspected && (
            <line
              className="chart-cursor"
              x1={x(inspected.at)}
              x2={x(inspected.at)}
              y1={top}
              y2={bottom}
            />
          )}
        </svg>
        {showTooltip && (
          <div
            className="chart-tooltip audio-sample-tooltip"
            role="tooltip"
            id={tooltipId}
            style={{ left: Math.max(0, Math.min(width - 200,
              x(inspected.at) + (x(inspected.at) < width / 2 ? 10 : -210))) }}
          >
            <time dateTime={new Date(inspected.at).toISOString()}>{sampleTime(inspected.at)}</time>
            <div className="chart-tooltip-values">
              {traces.map((trace, i) => {
                const value = trace.read(inspected.row.sample);
                const stamp = inspected.row.sample[trace.side]?.at;
                return (
                  <div key={trace.name}>
                    <span className="chart-tooltip-node"><i style={{ background: colors[i] }} />{trace.name}</span>
                    <span className="audio-sample-value">
                      <strong>{value === undefined || !stamp ? "无采样" : value.toLocaleString() + " " + panel.unit}</strong>
                      {stamp && Date.parse(stamp) !== inspected.at && <small>{sampleTime(Date.parse(stamp))}</small>}
                    </span>
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </div>
      <div className="chart-readout">
        {traces.map((t, i) => {
          const n = selected && t.read(selected.sample);
          const at = selected?.sample[t.side]?.at;
          return (
            <span key={t.name}>
              <i style={{ background: colors[i] }} />
              {t.name}{" "}
              <strong>
                {n === undefined
                  ? "无采样"
                  : n.toLocaleString() + " " + panel.unit}
              </strong>
              {at && <small> {sampleTime(Date.parse(at))}</small>}
            </span>
          );
        })}
      </div>
    </Card>
  );
}

export default function AudioTimeline({
  history,
  minutes,
  hasPeer,
}: {
  history: AudioObservation[];
  minutes: number;
  hasPeer: boolean;
}) {
  const [inspection, setInspection] = useState<Inspection | null>(null);
  const end = history.at(-1)?.at ?? Date.now(),
    start = end - minutes * 60000;
  const rows = history.filter((r) => r.at >= start);
  return (
    <div className="telemetry-charts audio-timelines">
      {panels
        .filter(
          (panel) => hasPeer || panel.traces.some((t) => t.side === "local"),
        )
        .map((panel) => (
          <Chart
            key={panel.title}
            {...{ panel, rows, start, end, hasPeer, inspection, setInspection }}
          />
        ))}
    </div>
  );
}
