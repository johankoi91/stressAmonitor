import {useState} from "react";
import {Alert, App, Button, Card, Empty, Input, Modal, Space, Tabs, Timeline, Typography} from "antd";
import ConnectionIssues, {groupIssues, issueMethod, latestIssues} from "./ConnectionIssues";
import {audioSendIssues} from "./taskHealth";
import {states, type Task} from "../types";
import {dateTime} from "../format";

export default function TaskDiagnosticsPage({task}: {task?: Task}) {
  const {message} = App.useApp();
  const [manualCopy, setManualCopy] = useState("");
  if (!task) return <Card><Empty description="当前没有可诊断的任务"/></Card>;
  const issues = latestIssues(task.connectionIssues || []);
  const groups = groupIssues(issues);
  const active = issues.filter(i=>!i.recoveredAt);
  const failure = active.filter(i=>i.kind==="failure" || i.kind==="connect_return");
  const media = audioSendIssues(task);
  const notificationError = task.notification?.startsWith("发送失败") ? task.notification : undefined;
  const title = failure.length ? "连接失败" : active.length ? "连接异常" : task.error || task.state==="failed" ? "任务失败" :
    task.state==="interrupted" ? "任务中断" : media.length ? "音频发送异常" : notificationError ? "会议通知失败" :
    issues.length ? "连接已恢复" : "暂无异常记录";
  const affected = failure.length ? failure : active;
  const scope = affected.length ? [
    "节点 "+[...new Set(affected.map(i=>i.node))].join("、"),
    new Set(affected.map(i=>i.channel)).size+" 个频道", affected.length+" 个连接"
  ].join(" · ") : task.name;
  const summary = [title, scope, task.id, task.error, notificationError,
    ...groups.map(g=>[g.first.node, issueMethod(g.first) || g.first.kind,
      g.first.code == null ? "无 SDK 原始码" : (g.first.kind==="connect_return"?"return=":"reason=")+g.first.code,
      g.members.length+" 个连接",g.first.recoveredAt?"已恢复":""].filter(Boolean).join(" ")),
    ...media.map(m=>`${m.node} / ${m.process} · 音频发送错误 ${m.count} 次`)].filter(Boolean).join("\n");
  const copy = async (text: string) => {
    try {await navigator.clipboard.writeText(text);message.success("已复制");}
    catch {setManualCopy(text);}
  };
  const download = () => {
    const report = {taskId:task.id,state:task.state,createdAt:task.createdAt,startedAt:task.startedAt,finishedAt:task.finishedAt,
      summary,connectionIssues:issues.map(({address:_address,...i})=>({...i,sdkMethod:issueMethod(i)})),audioSendErrors:media};
    const url=URL.createObjectURL(new Blob([JSON.stringify(report,null,2)],{type:"application/json"}));
    const link=document.createElement("a");link.href=url;link.download=task.id+"-diagnostics.json";link.click();
    setTimeout(()=>URL.revokeObjectURL(url),1000);
  };
  const logCommand = /^run-[a-zA-Z0-9-]+$/.test(task.id)
    ? `docker logs --timestamps rtc-stress-console-center 2>&1 | grep -F '${task.id}'`
    : undefined;
  const timeline = [[task.createdAt,"任务创建"],[task.startedAt,"计划发流开始"],[task.finishedAt,states[task.state] || task.state]]
    .filter(([at])=>!!at).map(([at,label])=>({content:`${dateTime(at)}　${label}`}));
  return <div className="page-stack">
    <Card>
      <div className="table-toolbar">
        <div><h2>{title}</h2><p>{scope}</p><Typography.Text type="secondary">{task.id}</Typography.Text></div>
        <Space wrap><Button onClick={()=>copy(summary)}>复制诊断摘要</Button><Button onClick={download}>导出诊断 JSON</Button></Space>
      </div>
      {task.error && <Alert type="error" showIcon title={task.error}/>}
      {notificationError && <Alert type="warning" showIcon title={notificationError}/>}
    </Card>
    <Tabs defaultActiveKey={issues.length ? "sdk" : "flow"} items={[
      {key:"flow",label:"执行流程",children:<Card title={states[task.state] || task.state}>
        <Timeline items={timeline}/>
        {media.map(m=><p key={m.process}>{m.node} / {m.process} · 音频发送错误 {m.count} 次</p>)}
      </Card>},
      {key:"sdk",label:"SDK 连接异常",children:<ConnectionIssues issues={issues}/>},
      {key:"log",label:"center 日志",children:<Card title="按任务查容器日志">
        {logCommand ? <Space wrap><Typography.Text code>{logCommand}</Typography.Text>
          <Button onClick={()=>copy(logCommand)}>复制命令</Button></Space> : <code>{task.id}</code>}
      </Card>}
    ]}/>
    <Modal open={!!manualCopy} onCancel={()=>setManualCopy("")} footer={null} title="选择并复制内容">
      <Input.TextArea readOnly value={manualCopy} autoSize onFocus={e=>e.target.select()}/>
    </Modal>
  </div>;
}
