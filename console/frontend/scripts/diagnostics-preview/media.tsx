import {useState} from "react";
import {Tabs} from "antd";
import {SnapshotQuery} from "../../src/components/AudioDiagnostics";
import type {ConnectionIssue, Plan} from "../../src/types";
import type {Example} from "./data";

const channel = "300000000";
const at = (time: string) => "2026-12-04T"+time+"+08:00";

export function connectionEvidence(sample: Example): ConnectionIssue[] {
  if (sample.code === "JN_STAGE_DEADLINE")
    return Array.from({length:5}, (_, i) => ({
      kind:"timeout", node:"B", process:"B-002", service:1, connection:i+26,
      channel, uid:10026+i, since:at("14:32:10"), at:at("14:32:33")
    }));
  if (sample.code === "SDK_CONNECTION_FAILURE")
    return Array.from({length:120}, (_, i) => ({
      kind:"failure", sdkMethod:"OnConnectionFailure", node:"B", process:"B-"+(1+Math.floor(i/10)),
      service:1, connection:1+i%10, channel:String(Number(channel)+Math.floor(i/10)), uid:10001+i%10,
      code:i<90?8:9, since:at("14:55:02"), at:at("14:55:02")
    }));
  if (sample.code === "AUDIO_PUSH_RETURN")
    return [{kind:"reconnecting",sdkMethod:"OnReconnecting",recoveryMethod:"OnReconnected",node:"B",process:"B-001",service:1,connection:1,channel,uid:10001,
      code:2,since:at("14:50:01"),at:at("14:50:03"),recoveredAt:at("14:50:03")}];
  return [];
}

export const previewPlan: Plan = {
  hosts:[["B",10001,0],["A",20001,-1]].map(([node,uid,source]) => ({
    host:String(node), channels:1, connections:1, processes:[{id:node+"-001",host:String(node),channelNames:[channel],
      connections:[{channel,uid:Number(uid),role:source===0?0:1,audioSource:Number(source)}]}]
  })), totalProcesses:2, totalConnections:2, audioPublishers:1
};
function AudioTrace() {
  const [tick] = useState(()=>({index:0}));
  return <div className="media-review">
    <div className="trace-methods">
      <span>本地音轨 <code>OnLocalAudioTrackStatistics</code></span>
      <span>远端音轨 <code>OnRemoteAudioTrackStatistics</code></span>
    </div>
    <SnapshotQuery task={{id:"run-demo-tracking",name:"多节点音频压测",plan:previewPlan}} initialTarget={{channel,uid:20001,remoteUid:10001}}
      loadSample={async (_id, target) => {
        const n=tick.index++, stamp=new Date(Date.parse(at("14:50:04"))+2000*n).toISOString();
        const sending=target.uid===10001, rate=122+n%5;
        return {local:{at:stamp,txKbps:sending?rate:0,rxKbps:sending?0:rate,txBytes:sending?n*30000:0,
          rxBytes:sending?0:n*30000,txLoss:0,rxLoss:0,delayMs:20+n%5},
          remote:target.remoteUid ? {at:stamp,kbps:rate,bytes:n*30000,frameLoss:0,jitterMs:22,frozenMs:0}:undefined};
      }}/>
  </div>;
}

export function CallbackTracking() {
  return <>
    <div className="diag-heading">
      <div><h1>Local/RemoteStats</h1><p>Linux RTC SDK · 运行中的任务</p></div>
    </div>
    <Tabs className="diag-sections" items={[
      {key:"audio", label:"音频诊断", children:<AudioTrace/>},
      {key:"video", label:"视频诊断 · 待接入", disabled:true}
    ]}/>
  </>;
}
