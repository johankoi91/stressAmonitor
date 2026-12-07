import { useEffect, useState } from "react";
import { Alert, Button, Input, Progress, Space, Table, Tag, Typography, Upload, Select, Row, Col } from "antd";
import { api } from "../api";
import { nodeLabel, type AudioFile, type Config, type Host, type NodeState, type Plan } from "../types";
import { Field, NumericInput, Icon } from "./Controls";

export default function AudioLibrary({config,files,nodes,hosts,locked,onChange,plan,onUpload,onSync,uploading,progress}: {
 config:Config;plan:Plan|null;files:AudioFile[];nodes:NodeState[];hosts:Host[];locked:boolean;
 onChange:(value:Partial<Config>)=>void;onUpload:(files:File[])=>void;onSync:()=>void;
 uploading:string|null;progress:number;
}) {
 const [search,setSearch]=useState("");
 const [catalog,setCatalog]=useState<{version:string;count:number;nodes:NodeState[]}|null>(null);
 useEffect(()=>{let active=true;const refresh=()=>void api<{version:string;count:number;nodes:NodeState[]}>("/audio/library").then(v=>{if(active)setCatalog(v)}).catch(()=>{});refresh();const timer=setInterval(refresh,3000);return()=>{active=false;clearInterval(timer)}},[files]);
 const round=config.schedule.mode==="round_robin";
 const grouped=config.schedule.mode==="alternating";
 const speakerCounts=[...new Set((plan?.channelAssignments || []).map(channel=>channel.publishers))];
 const count=speakerCounts.length===1?speakerCounts[0]:null;
 const currentNodes=catalog?.nodes || nodes;
 const ready=currentNodes.filter(n=>n.online&&n.audioVersion===catalog?.version);
 return <section className="audio-material-library">
  <div className="pane-intro with-actions"><div><h2>上传音频素材</h2><Typography.Text type="secondary">支持一次选择多个文件，上传后同步到所有在线节点；离线节点重连后自动补齐。在机器与发流配额中为 UID 选择素材。</Typography.Text></div></div>
  <section className="audio-send-mode" aria-label="发流逻辑配置">
   <div className="form-group-heading"><h3>发流逻辑</h3></div>
   <Row gutter={[20,12]}>
    <Col xs={24} lg={10}><Field label="发流逻辑模式"><Select aria-label="发流逻辑模式" disabled={locked} value={config.schedule.mode} onChange={mode=>onChange({...(mode==="round_robin"?{engine:"go-sdk" as const}:{}),schedule:{...config.schedule,mode,...(mode==="round_robin"?{gapMs:Math.max(500,config.schedule.gapMs)}:{})}})} options={[
     {value:"staggered",label:"持续发流（延迟启动）"},
     {value:"round_robin",label:"轮次交替（逐 UID）"},
     ...(grouped?[{value:"alternating",label:"双路交替（兼容模式）"}]:[]),
    ]} /></Field></Col>
    {(round||grouped)?<>
     <Col xs={24} sm={12} lg={7}><Field label="每位 UID 讲话时长（毫秒）" hint="例如 5000 表示每人讲 5 秒"><NumericInput aria-label="每位 UID 讲话时长" min={100} max={3600000} disabled={locked} value={config.schedule.windowMs} onChange={e=>onChange({schedule:{...config.schedule,windowMs:+e.target.value}})} /></Field></Col>
     <Col xs={24} sm={12} lg={7}><Field label="交接间隔（毫秒）" hint="至少 500 毫秒，给音轨切换和声音首尾留出时间"><NumericInput aria-label="交接间隔" min={round?500:0} max={60000} disabled={locked} value={config.schedule.gapMs} onChange={e=>onChange({schedule:{...config.schedule,gapMs:+e.target.value}})} /></Field></Col>
    </>:<Col xs={24} lg={7}><Field label="第二组启动延迟（毫秒）"><NumericInput aria-label="第二组启动延迟" min={0} max={3600000} disabled={locked} value={config.schedule.offsetMs} onChange={e=>onChange({schedule:{...config.schedule,offsetMs:+e.target.value}})} /></Field></Col>}
   </Row>
   {round?<Alert type="info" showIcon title={count?`当前每频道 ${count} 位发流 UID，按 UID 数值从小到大依次讲话，一轮约 ${count*(config.schedule.windowMs+config.schedule.gapMs)/1000} 秒。`:"按各频道的发流 UID 顺序依次讲话。"} description="沿用机器与发流配额中的成员和素材设置；每次轮到 UID 时从素材开头播放，等待期间保持连接及订阅。跨节点共用起始时间，启动前检查时钟偏差。" />:<Typography.Paragraph type="secondary">{grouped?"按原来的两组音源交替发送。":"所有 UID 入频道后，第一组开始发送，第二组延迟指定时间后开始，随后持续并发发流。"}</Typography.Paragraph>}
  </section>
  <div className="material-upload-actions">
   <Upload multiple accept=".wav,.pcm,.opus,.ogg" showUploadList={false} disabled={locked} beforeUpload={(file,batch)=>{if(file===batch[0])onUpload(batch);return false}}>
    <Button type="primary" disabled={locked} icon={<Icon name="plus" />}>选择多个音频文件</Button>
   </Upload>
   <Button disabled={locked} onClick={onSync} icon={<Icon name="refresh" />}>同步全部素材</Button>
   <Typography.Text type="secondary">单文件不超过 128 MiB · WAV / PCM / Ogg Opus</Typography.Text>
  </div>
  {uploading&&<div className="material-upload-progress" role="status"><span>{uploading}</span><Progress percent={progress} /></div>}
  <div className="material-sync-status" aria-live="polite"><Space wrap><strong>节点素材准备</strong><Tag color={ready.length===currentNodes.length?"success":"processing"}>{ready.length} / {currentNodes.length} 节点已就绪</Tag>{currentNodes.map(node=><Tag key={node.id} color={!node.online?"default":node.audioError?"error":node.audioVersion===catalog?.version?"success":"processing"}>{nodeLabel(node.id,hosts,currentNodes)} · {!node.online?"离线待同步":node.audioError?"同步失败":node.audioVersion===catalog?.version?`${node.audioCount || 0} 份已就绪`:"同步中"}</Tag>)}</Space></div>
  {currentNodes.some(n=>n.audioError)&&<Alert type="warning" showIcon title="部分节点素材同步失败" description={currentNodes.filter(n=>n.audioError).map(n=>`${nodeLabel(n.id,hosts,currentNodes)}：${n.audioError}`).join("；")} />}
  <div className="table-toolbar"><span>素材库 · {files.length} 份</span><Input.Search aria-label="搜索音频素材" placeholder="搜索素材名称" allowClear value={search} onChange={e=>setSearch(e.target.value)} style={{width:240}} /></div>
  <Table<AudioFile> rowKey="id" size="small" pagination={{pageSize:8,showSizeChanger:false}} scroll={{x:850}} dataSource={files.filter(f=>f.name.toLowerCase().includes(search.toLowerCase()))} columns={[
   {title:"音频素材",dataIndex:"name",width:300,render:(name,file)=><div><strong>{name}</strong><div className="secondary-text small-text">{(file.size/1048576).toFixed(2)} MiB</div></div>},
   {title:"格式",width:210,render:(_,file)=><Space wrap size={4}><Tag>{(file.codec || "pcm").toUpperCase()}</Tag><span>{file.sampleRate/1000} kHz · {file.channels===1?"单声道":"双声道"}{file.bitrate?` · ${Math.round(file.bitrate/1000)} kbps`:""}</span></Space>},
   {title:"时长",width:90,render:(_,file)=>`${file.durationSec.toFixed(1)} 秒`},
   {title:"试听",width:260,render:(_,file)=>file.extension===".pcm"?<Typography.Text type="secondary">原始 PCM 无浏览器预览</Typography.Text>:<audio controls preload="none" src={`/api/audio/${file.id}/content`} aria-label={`试听 ${file.name}`} style={{width:240,height:34}} />},
  ]} />
  {config.audioInputMode==="opus"&&<Typography.Paragraph type="secondary" className="small-text">当前任务使用 Opus 直发。所选素材需与任务的采样率和声道一致。</Typography.Paragraph>}
 </section>;
}
