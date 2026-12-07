import { useState } from "react";
import { Button, Drawer, Select, Space, Typography } from "antd";
import { materialFiles, type AudioFile, type Config, type Plan, type RoleAllocation } from "../types";
export default function PublisherAudioSelector({row,config,files,plan,locked,label,onChange}: {
 row:RoleAllocation;config:Config;files:AudioFile[];plan:Plan|null;locked:boolean;label:string;onChange:(refs:string[])=>void;
}) {
 const [open,setOpen]=useState(false);
 const count=row.publishersPerChannel || 0;
 if(count<1)return <Typography.Text type="secondary">—</Typography.Text>;
 const materials=materialFiles(config);
 const host=plan?.hosts.find(h=>h.host===row.role);
 const refs=Array.from({length:Math.min(count,100)},(_,slot)=>{
  if(row.publisherAudioFiles?.[slot])return row.publisherAudioFiles[slot];
  const connection=host?.processes.flatMap(p=>p.connections).find(c=>c.uid===(row.uidBase || 0)+slot&&c.audioSource>=0);
  return connection?materials[connection.audioSource]:config.audioFiles[slot%2];
 });
 const options=files.map(f=>({value:"asset:"+f.id,label:f.name}));
 for(const ref of refs)if(ref&&!options.some(o=>o.value===ref))options.push({value:ref,label:config.audioLabels?.[config.audioFiles.indexOf(ref)] || ref});
 const same=refs.every(ref=>ref===refs[0]);
 return <div className="publisher-audio-selector">
  <Select aria-label={`${label} 发流音频`} disabled={locked} showSearch={{optionFilterProp:"label"}} value={same?refs[0]:undefined} placeholder={`已分别设置 ${count} 个 UID`} options={options} onChange={value=>onChange(refs.map(()=>value))} style={{width:"100%"}} />
  {count>1&&<Button type="link" size="small" disabled={locked} onClick={()=>setOpen(true)}>分别设置 {count} 个 UID</Button>}
  <Drawer title={`${label} · 发流音频`} open={open} onClose={()=>setOpen(false)} size={500}>
   <Typography.Paragraph type="secondary">每个频道使用相同的 UID 与素材对应关系；行内选择素材可一次应用到全部发流 UID。</Typography.Paragraph>
   <Space orientation="vertical" size={18} style={{width:"100%"}}>{refs.map((ref,slot)=><div key={slot}><label className="publisher-audio-label" htmlFor={`material-${row.role}-${slot}`}>UID {(row.uidBase || 0)+slot}{!row.uidBase?"（请先填写基值）":""}</label><Select id={`material-${row.role}-${slot}`} aria-label={`${label} UID ${(row.uidBase || 0)+slot} 音频素材`} value={ref} options={options} showSearch={{optionFilterProp:"label"}} disabled={locked} style={{width:"100%"}} onChange={value=>onChange(refs.map((old,i)=>i===slot?value:old))} /></div>)}</Space>
  </Drawer>
 </div>;
}
