import { MeetingDetail } from "./MeetingDetail";
import { useEffect, useState } from "react";
import { Alert, Button, InputNumber, Slider, Space, Spin, Typography } from "antd";
import { api } from "../../api";

export interface RangeChoice { from: number; to: number }
type Room = {room:string; members:unknown[]};

export default function RoomRangeDialog({job,action,onCancel,onStarted}:{
  job:{id:string;name:string;rtcTaskId:string;selection?:RangeChoice};
  action:"start"|"retest";onCancel:()=>void;onStarted:()=>void;
}){
  const [rooms,setRooms]=useState<Room[]>([]);
  const [bounds,setBounds]=useState<[number,number]>([0,0]);
  const [saving,setSaving]=useState(false),[error,setError]=useState("");
  const [reload,setReload]=useState(0);
  useEffect(()=>{
    let active=true;
    api<{rooms:Room[]}>("/meeting/jobs/"+encodeURIComponent(job.rtcTaskId)+"/requests?view=roster&scope=receipt")
      .then(data=>{
        if(!active)return;
        if(!data.rooms.length)throw new Error("会议清单为空");
        setRooms(data.rooms);
        setBounds(job.selection?[job.selection.from,job.selection.to]:[0,data.rooms.length-1]);
        setError("");
      }).catch(e=>{if(active)setError(e.message||"无法加载会议清单")});
    return ()=>{active=false};
  },[job.rtcTaskId,job.selection,reload]);
  const [from,to]=bounds;
  const count=to-from+1;
  const members=rooms.slice(from,to+1).reduce((n,r)=>n+r.members.length,0);
  async function submit(){
    if(saving||!rooms.length)return;
    setSaving(true);
    try{
      await api("/meeting/events","POST",{type:"meeting.join-range",taskId:job.id,action,from,to});
      onStarted();
    }catch(e){setError(e instanceof Error?e.message:String(e));setSaving(false);}
  }
  return <MeetingDetail title="选择入会范围" onBack={saving ? undefined : onCancel}
    footer={[<Button key="cancel" disabled={saving} onClick={onCancel}>取消</Button>,
      <Button key="start" type="primary" disabled={!rooms.length} loading={saving} onClick={submit}>确认入会</Button>]}>
    <Typography.Paragraph><strong>{job.name}</strong><br/><code>{job.rtcTaskId}</code></Typography.Paragraph>
    {error&&<Alert type="error" showIcon title={error} action={!rooms.length&&<Button onClick={()=>setReload(n=>n+1)}>重新加载</Button>}/>}
    {!rooms.length&&!error&&<Spin/>}
    {!!rooms.length&&<>
      <Typography.Paragraph>共 {rooms.length} 场会议，下标从 0 开始，包含起止两端。</Typography.Paragraph>
      {rooms.length>1&&<Slider range min={0} max={rooms.length-1} step={1} value={bounds} onChange={v=>setBounds([v[0],v[1]])}/>}
      <Space wrap>
        <label>起始下标 <InputNumber aria-label="起始下标" min={0} max={to} precision={0} value={from} onChange={v=>{if(v!==null&&v>=0&&v<=to)setBounds([v,to]);}}/></label>
        <label>结束下标 <InputNumber aria-label="结束下标" min={from} max={rooms.length-1} precision={0} value={to} onChange={v=>{if(v!==null&&v>=from&&v<rooms.length)setBounds([from,v]);}}/></label>
        <label>入会场数 <InputNumber aria-label="入会场数" min={1} max={rooms.length-from} precision={0} value={count} onChange={v=>{if(v!==null&&v>=1&&v<=rooms.length-from)setBounds([from,from+v-1]);}}/></label>
      </Space>
      <Typography.Paragraph style={{marginTop:16}}>已选 <strong>{count} 场会议 · {members} 名成员</strong><br/>
        首场 {rooms[from]?.room}　末场 {rooms[to]?.room}</Typography.Paragraph>
    </>}
  </MeetingDetail>;
}
