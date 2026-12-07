import {useState} from "react";
import {Card, Select, Table} from "antd";
import {ProcessConnections} from "../../src/components/AllocationPlan";
import {previewPlan} from "./media";

export function ProcessCapacity() {
  const [node, setNode] = useState(previewPlan.hosts[0].host);
  const host = previewPlan.hosts.find(item => item.host === node)!;
  return <>
    <div className="diag-heading"><div><h1>worker分配情况</h1><p>多节点音频压测</p></div></div>
    <Card>
      <div className="table-toolbar">
        <span>{host.processes.length} 个进程 · {host.connections} 个连接</span>
        <Select aria-label="选择执行机器" value={node} onChange={setNode}
          options={previewPlan.hosts.map(item => ({value:item.host, label:"节点 "+item.host}))}/>
      </div>
      <Table key={node} rowKey="id" size="small" dataSource={host.processes} pagination={false}
        columns={[
          {title:"进程",dataIndex:"id",render:value=><code>{value}</code>},
          {title:"频道",render:(_,proc)=>proc.channelNames.join("、")},
          {title:"分配连接",render:(_,proc)=>proc.connections.length},
          {title:"发流 UID",render:(_,proc)=>proc.connections.filter(c=>c.audioSource>=0).length},
        ]}
        expandable={{columnTitle:"明细", expandedRowRender:proc=><ProcessConnections process={proc}/>}}/>
    </Card>
  </>;
}
