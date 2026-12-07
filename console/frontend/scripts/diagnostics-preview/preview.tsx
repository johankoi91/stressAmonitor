import {useEffect, useState} from "react";
import {createRoot} from "react-dom/client";
import {App, Badge, Breadcrumb, Button, Layout, Menu, Modal, Tabs, Tag} from "antd";
import {CopyOutlined, FileTextOutlined} from "@ant-design/icons";
import ConsoleTheme from "../../src/theme";
import {Icon} from "../../src/components/Icons";
import "antd/dist/reset.css";
import "../../src/styles.css";
import "./preview.css";
import {examples, type Example} from "./data";

import ConnectionIssues, {groupIssues, issueMethod, latestIssues} from "../../src/components/ConnectionIssues";
import {ProcessCapacity} from "./process-capacity";
import {CallbackTracking, connectionEvidence} from "./media";

const modules = [
  {path: "#/overview/process-capacity", label: "worker分配情况"},
  {path: "#/overview/local-remote-statistics", label: "Local/RemoteStats"},
  {path: "#/overview/diagnostics", label: "任务诊断"},
] as const;
function currentModule() {
  if (location.hash === "#tracking") return modules[1];
  return modules.find(item => item.path === location.hash) ?? modules[2];
}
const nav = [["tune","场景配置"],["server","执行机器"],["clock","压测报告"],["team","会议入会"]];
const statusName = {ok:"已完成",bad:"异常",warn:"待确认",idle:"未执行"};

function Diagnostics({sample}: {sample: Example}) {
  const [area,setArea] = useState(sample.code==="SDK_CONNECTION_FAILURE"?"sdk":"flow");
  const issues = latestIssues(connectionEvidence(sample));
  const groups = groupIssues(issues);
  const {message} = App.useApp();
  const firstError = sample.stages.findIndex(s => s[2] === "bad");
  const [selected, setSelected] = useState(firstError);
  const [tab, setTab] = useState("evidence");
  const [copyText, setCopyText] = useState("");
  const [stage, time, tone, detail] = sample.stages[selected];
  const isError = selected === firstError;
  const log = {
    source:"center", receivedAt: time === "—" ? null : "2026-12-04T"+time+"+08:00",
    severity:isError ? "error" : "info", opId:sample.op, taskId:sample.task ?? null,
    stage, ...(isError ? {code:sample.code, nodeId:sample.scope.slice(-1), ...sample.extra, ...(sample.code==="SDK_CONNECTION_FAILURE" ? {reasons:groups.map(g=>({reason:g.first.code,affectedConnections:g.members.length}))} : {})} : {}), summary:detail
  };
  const summary = ["[诊断示例] "+sample.title, sample.op+" · "+(sample.task || "未创建任务"),sample.code,sample.finding,...groups.map(({first:r, members}) => [r.node, issueMethod(r) || r.kind, r.code == null ? "无原始码" : (r.kind === "connect_return" ? "return=" : "reason=") + r.code, members.length+" 个连接", r.recoveryMethod && "恢复 "+r.recoveryMethod].filter(Boolean).join(" ")), "建议："+sample.next].join("\n");
  async function copy(value: string) {
    try { await navigator.clipboard.writeText(value); message.success("已复制"); }
    catch {setCopyText(value);}
  }
  function download() {
    const file = new Blob([JSON.stringify({example:true, summary, evidence:sample, connectionIssues:issues, timezone:"Asia/Shanghai"},null,2)],{type:"application/json"});
    const url = URL.createObjectURL(file);
    const a = document.createElement("a");
    a.href=url; a.download=sample.op+"-diagnostics.json"; a.click();
    setTimeout(()=>URL.revokeObjectURL(url),1000);
  }
  return <>
    <div className="diag-incident">
      <div className="incident-main">
        <div className="incident-label"><span className="incident-mark"><Icon name="alert" size={15}/></span>{sample.outcome}<span className="slash">/</span><span>异常阶段 · {sample.stage}</span></div>
        <h2>{sample.title}</h2><p>{sample.finding}</p>
        <div className="id-row"><code>{sample.code}</code><span>{sample.task || "未生成任务号"}</span><span>{sample.op}</span></div>
      </div>
      <div className="incident-actions"><Button type="primary" icon={<CopyOutlined/>} onClick={()=>copy(summary)}>复制诊断摘要</Button><Button icon={<Icon name="download" size={15}/>} onClick={download}>导出示例 JSON</Button></div>
    </div>
    {sample.facts.length > 0 && <div className="diag-facts">{sample.facts.map(([label,value,color])=><div key={label}><span>{label}</span><strong className={color}>{value}</strong></div>)}</div>}
    <Tabs className="diag-sections" activeKey={area} onChange={setArea} items={[
      {key:"flow",label:"执行流程",children:<div className="diag-work">
      <section className="diag-panel steps"><header><h2>执行时间线</h2><small>北京时间</small></header>
        <ol>{sample.stages.map(([label,at,color],i)=><li key={label}><button aria-pressed={selected===i} onClick={()=>{setSelected(i);setTab("evidence")}} className={selected===i?"stage chosen":"stage"}>
          <span className={"stage-icon "+color}><Icon name={color==="ok"?"check":color==="bad"?"alert":"clock"} size={14}/></span>
          <strong>{label}</strong><small>{at==="—"?"未执行":at}</small>
        </button></li>)}</ol>
      </section>
      <section className="diag-panel evidence"><header><h2>{stage}<span className="detail-name">阶段详情</span></h2><Tag color={tone==="bad"?"error":tone==="ok"?"success":"default"}>{statusName[tone]}</Tag></header>
      <Tabs activeKey={tab} onChange={setTab} items={[
        {key:"evidence",label:isError?sample.topic:"阶段记录",children:isError?<>
          <div className="table-wrap"><table><thead><tr>{sample.columns.map(col=><th key={col}>{col}</th>)}</tr></thead>
          <tbody>{sample.rows.map((row,i)=><tr key={row[0]}>{row.map((cell,c)=><td key={c} className={c===row.length-1?(i===0?"good-cell":""):""}>{cell}</td>)}</tr>)}</tbody></table></div>
          {sample.op==="op-demo-039" && <small>¹ 节点 C 上次确认的版本。</small>}
          <div className="next"><Icon name="arrow" size={17}/><div><strong>下一步排查</strong><p>{sample.next}</p></div></div></>:<div className="stage-record"><strong>{time==="—"?"未进入此阶段":time}</strong><p>{detail}</p></div>},
        {key:"log",label:<span><FileTextOutlined/>　center 日志</span>,children:time==="—"?<p className="stage-record">该阶段未执行，没有对应日志。</p>:<>
          <div className="log-head"><span>rtc-stress-console-center</span><Button size="small" onClick={()=>copy(JSON.stringify(log))}>复制日志</Button></div>
          <pre>{JSON.stringify(log,null,2)}</pre></>}
      ]}/></section>
    </div>},
      {key:"sdk",label:"SDK 连接异常",children:<ConnectionIssues issues={issues}/>},
    ]}/>
    <Modal open={!!copyText} onCancel={()=>setCopyText("")} footer={null} title="选择并复制内容"><textarea readOnly value={copyText} aria-label="待复制内容" onFocus={e=>e.target.select()} autoFocus/></Modal>
  </>
}

function Preview() {
  const [scenario,setScenario]=useState(new URLSearchParams(location.search).get("review") === "connection" ? 4 : 3);
  const [page, setPage] = useState(currentModule);
  useEffect(() => {
    function syncPage() {
      const next = currentModule();
      if (location.hash !== next.path) history.replaceState(null, "", next.path);
      document.title = next.label + " · 任务总览 · RTC 压测控制台";
      setPage(next);
    }
    syncPage();
    window.addEventListener("hashchange", syncPage);
    return () => window.removeEventListener("hashchange", syncPage);
  }, []);
  return <Layout className="console-shell diag-shell">
    <Layout.Sider width={216} className="console-sidebar"><div className="console-brand"><span className="console-brand-icon"><Icon name="audio" size={23}/></span><div><strong>RTC STRESS</strong><span>音频压测控制台</span></div></div>
      <div className="sidebar-section-label">工作空间</div><Menu theme="dark" mode="inline" selectedKeys={[page.path]} defaultOpenKeys={["overview"]}
        items={[
          {key:"overview", label:"任务总览", icon:<Icon name="grid"/>,
            children:modules.map(item=>({key:item.path,label:<a href={item.path}>{item.label}</a>}))},
          ...nav.map(([icon,label])=>({key:label,label,icon:<Icon name={icon}/>,disabled:true}))
        ]}/>
      <div className="sidebar-footer"><Badge status="success" text="执行节点 3 / 3 在线"/></div>
    </Layout.Sider>
    <Layout className="console-main"><Layout.Header className="console-topbar"><Breadcrumb items={["RTC 控制台","任务总览",page.label].map(title=>({title}))}/><Tag color="processing">交互预览 · 示例数据</Tag></Layout.Header>
    <main className="console-content">
      <nav className="preview-mobile-nav" aria-label="任务总览子页面">
        {modules.map(item=><a key={item.path} href={item.path} aria-current={page === item ? "page" : undefined}>{item.label}</a>)}
      </nav>
      {page.path === "#/overview/local-remote-statistics" ? <CallbackTracking/> : page.path === "#/overview/process-capacity" ? <ProcessCapacity/> : <><div className="diag-heading"><div><h1>任务诊断</h1><p>多节点音频压测</p></div><label>切换示例<select value={scenario} onChange={e=>setScenario(Number(e.target.value))}>{examples.map((s,i)=><option key={s.name} value={i}>{s.name}</option>)}</select></label></div>
    <Diagnostics key={scenario} sample={examples[scenario]}/></>}</main></Layout>
  </Layout>
}
createRoot(document.getElementById("root")!).render(<ConsoleTheme><Preview/></ConsoleTheme>);
