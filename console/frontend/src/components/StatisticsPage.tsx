import { Tabs, Space, Typography } from "antd";
import AudioDiagnostics from "./AudioDiagnostics";
import type { Task } from "../types";

export default function StatisticsPage({task}: {task?: Task}) {
  return <Tabs items={[
    {key:"audio", label:"音频诊断", children:<div className="page-stack">
      <Space wrap size="large">
        <Typography.Text>本地音轨 <code>OnLocalAudioTrackStatistics</code></Typography.Text>
        <Typography.Text>远端音轨 <code>OnRemoteAudioTrackStatistics</code></Typography.Text>
      </Space>
      <AudioDiagnostics task={task}/>
    </div>},
    {key:"video", label:"视频诊断 · 待接入", disabled:true}
  ]}/>;
}
