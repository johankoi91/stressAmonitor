import { createRoot } from "react-dom/client";
import { useState } from "react";
import HostTelemetry from "../src/components/HostTelemetry";
import {processIntervalSeconds, type ProcessPage} from "../src/components/NodeProcessTimeline";
import ConsoleTheme from "../src/theme";
import "../src/styles.css";
import type { Sample } from "../src/components/useHostTelemetry";

// Fixed, local review fixture. Node B runs services only.
const end = Date.UTC(2026, 11, 2, 6, 32);
const nodes = [
  { id: "B", label: "节点 B · 业务服务" },
  { id: "A", label: "节点 A · 压测与服务" },
];
const fixtureSeries = (step: 5|300) => nodes.map(({ id }, n) => {
  const samples: Sample[] = Array.from({ length: step===5 ? 721 : 145 }, (_, i) => {
    const wave = Math.sin(i * 0.09 + n),
      peak = Math.exp(-((i - 636) ** 2) / 300);
    return {
      at: end - ((step===5?720:144) - i) * step*1000,
      cpu: 26+wave*8+n*6,
      memoryPercent: (11 + wave * 0.3 + peak)/32*100,
      memoryUsed: (11 + wave * 0.3 + peak) * 1024 ** 3,
      memoryTotal: 32 * 1024 ** 3,
      receiveBps: (14 + wave * 2 + peak * 9) * 1e6,
      transmitBps: (6 + Math.cos(i * 0.08) + peak * 3) * 1e6,
      status: "ok",netdataVersion:"2.13.0",
    };
  });
  return { node: id, samples, latest: samples.at(-1)! };
});
async function demo(
  node: string,
  minutes: number,
  search: string,
  page: number,
): Promise<ProcessPage> {
  const names =
    node === "B"
      ? [
          "postgres",
          "nginx",
          "redis-server",
          "node_exporter",
          "sshd",
          "systemd",
        ]
      : ["rtc-sdk-worker", "rtc-sdk-worker", "nginx", "systemd"];
  const intervals = minutes * 60 / processIntervalSeconds;
  const times = Array.from(
    { length: intervals + 1 },
    (_, i) => end - (intervals - i) * processIntervalSeconds * 1000,
  );
  const rows = names
    .map((name, i) => ({
      name,
      key: node + i,
      pid: 2103 + i * 17,
      values: times.map((t) => {
        const phase = (t - end) / 30000;
        return Math.max(
          0,
          48 / (i + 1) +
            Math.sin(phase * 0.68 + i) * 5 +
            (Math.exp(-((phase + 14 - i) ** 2) / 4) * 30) / (i + 1),
        );
      }),
    }))
    .filter(
      (r) =>
        r.name.includes(search.toLowerCase()) || String(r.pid).includes(search),
    );
  return { rows, total: rows.length, times, page };
}
const fine = fixtureSeries(5), coarse = fixtureSeries(300);
const hosts = nodes.map(n=>({id:n.id,name:n.label.split(" · ")[1],address:"",workDir:""}));
const states=hosts.map(n=>({...n,online:true,mode:"websocket" as const,version:"1.0"}));
function ResourcePreview() {
  const [minutes,setMinutes]=useState(15);
  const step=minutes<=60?5:300;
  return <ConsoleTheme><HostTelemetry hosts={hosts} nodes={states} minutes={minutes}
    onMinutesChange={setMinutes} loadProcesses={demo}
    data={{series:step===5?fine:coarse,now:end,updated:end,error:"",loading:false,intervalSeconds:step}}/></ConsoleTheme>;
}
createRoot(document.getElementById("preview")!).render(<ResourcePreview/>);
