export type Tone = "ok" | "warn" | "bad" | "idle";
export type Stage = [label: string, time: string, tone: Tone, evidence: string];
export interface Example {
  name: string; title: string; outcome: string; code: string; task?: string; op: string;
  finding: string; next: string; scope: string; stage: string; topic: string;
  facts: [string, string, Tone][]; columns: string[]; rows: string[][];
  stages: Stage[]; extra: Record<string, number | string | null>;
}

export const examples: Example[] = [
  {
    name: "入频道超时", title: "节点 B 入频道等待超时", outcome: "启动失败", code: "JN_STAGE_DEADLINE",
    task: "run-demo-120", op: "op-demo-041", scope: "节点 B", stage: "入频道", topic: "进程回执",
    finding: "30 秒截止时，B 的 4 个计划进程中有 2 个返回启动回执。center 最后一次收到节点快照距截止 1 秒，未收到 SDK 失败码。",
    next: "先核对 B-003 和 B-004 的启动回执，再检查进程启动间隔和入频道等待时长。",
    facts: [["计划连接","120","idle"],["已入频道","55","ok"],["等待 Connect 回调","5","warn"],["无进程启动回执","60","idle"]],
    columns: ["执行单元","计划连接","已入频道","截止时的证据"],
    rows: [["B-001","30","30","已全部加入"],["B-002","30","25","5 个 Connect 待回调"],["B-003","30","—","未收到启动回执"],["B-004","30","—","未收到启动回执"]],
    stages: [["配置同步","14:32:00","ok","执行节点已确认本次配置版本。"],["环境预检","14:32:01","ok","Worker 和所需素材均通过检查。"],["进程下发","14:32:03","ok","center 已发送 B 的 4 个进程计划。"],["入频道","14:32:33","bad","center 等待 30 秒到期，仍有 65 个连接没有入频道确认。"],["定时发流","—","idle","未进入发流阶段。"],["停止回收","14:32:35","ok","节点已确认本轮退出。"]],
    extra: {expected:120,connected:55,pendingConnect:5,noProcessAck:60,budgetMs:30000,snapshotAgeMs:1000,sdkReason:null}
  },
  {
    name: "配置同步未确认", title: "配置已保存，节点 C 未确认", outcome: "未创建任务", code: "CFG_ACK_TIMEOUT",
    op: "op-demo-039", scope: "节点 C", stage: "配置同步", topic: "配置回执",
    finding: "center 已保存配置并收到 A、B 的确认。C 在 8 秒确认窗口内未返回版本，本次页面启动流程停在保存步骤。",
    next: "核对 C 的节点角色与最后确认版本。本例中 C 未参与执行，可据此评审是否应阻止启动。",
    facts: [["在线节点","3","idle"],["版本已确认","2","ok"],["未确认","1","warn"],["等待时长","8 s","idle"]],
    columns: ["节点","本次角色","期望版本","确认版本","同步结果"],
    rows: [["A","center / 执行","cfg-62a1","cfg-62a1","已保存"],["B","执行","cfg-62a1","cfg-62a1","已确认"],["C","未参与执行","cfg-62a1","cfg-59e4¹","等待超时"]],
    stages: [["保存配置","14:20:00","ok","中心写入本次配置 cfg-62a1。"],["配置同步","14:20:08","bad","节点 C 未确认，启动操作停止。"],["创建任务","—","idle","尚未提交任务创建请求。"],["环境预检","—","idle","尚无任务执行计划。"],["入频道","—","idle","未启动 RTC 进程。"],["定时发流","—","idle","未安排发流。"]],
    extra:{configVersion:"cfg-62a1",lastAckVersion:"cfg-59e4",budgetMs:8000,nodeRole:"non-participant"}
  },
  {
    name: "发流确认不全", title: "节点 B 缺少一个发流准备回执", outcome: "发流准备超时", code: "ARM_PROCESS_ACK_MISSING",
    task: "run-demo-121", op: "op-demo-042", scope: "节点 B", stage: "定时发流", topic: "发流回执",
    finding: "全部连接已入频道。center 给 B 的两个进程下发同一开始时刻，确认截止时仅收到 B-001 的 armed 回执。",
    next: "按进程核对 B-002 的 begin 命令交付情况，以及该进程在截止时是否仍在线。",
    facts: [["应确认进程","2","idle"],["已确认","1","ok"],["缺少回执","1","warn"],["计划开始","14:40:10","idle"]],
    columns: ["执行单元","计划开始","确认到达","准备结果"],
    rows: [["B-001","14:40:10","14:40:06","已确认 epoch"],["B-002","14:40:10","—","缺少 armed 回执"]],
    stages: [["配置同步","14:40:00","ok","节点配置一致。"],["环境预检","14:40:01","ok","执行检查通过。"],["入频道","14:40:04","ok","所有计划连接已收到 SDK 成功回调。"],["时钟检查","14:40:05","ok","时钟测量在本轮同步预算内。"],["定时发流","14:40:09.500","bad","确认窗口截止，B-002 没有回执。"],["停止回收","14:40:11","ok","节点已确认本轮退出。"]],
    extra:{expectedProcesses:2,acknowledged:1,missingProcess:"B-002",epoch:"2026-12-04T06:40:10Z"}
  }
  ,{
    name:"运行中音频发送异常", title:"节点 B 发送编码音频失败", outcome:"运行中有异常",
    code:"AUDIO_PUSH_RETURN", task:"run-demo-122", op:"op-demo-043", scope:"节点 B", stage:"音频发送", topic:"发送证据",
    finding:"频道 300000000 的 UID 10001 已入频道。推送 Opus 素材时，Linux Go SDK 方法 RtcConnection.PushAudioEncodedData 返回 -2000。",
    next:"核对发送端的连接和编码发送器是否已初始化，再采样同频道的接收端 UID 20001。",
    facts:[["发送节点","B","idle"],["发送 UID","10001","idle"],["方法返回值","-2000","bad"],["异常次数","3","warn"]],
    columns:["时间","频道","发送 UID","方法返回值"],rows:[["14:50:10","300000000","10001","-2000"]],
    stages:[["配置同步","14:49:50","ok","节点配置一致。"],["入频道","14:49:56","ok","SDK 已确认成员加入。"],["定时发流","14:50:00","ok","节点确认开始时刻。"],["音频发送","14:50:10","bad","推送素材连续三次返回 -2000。"]],
    extra:{sdkMethod:"RtcConnection.PushAudioEncodedData",codeType:"return",rawCode:-2000,channel:"300000000",uid:10001,occurrences:3}
  },
  {
    name: "连接失败", title: "连接失败", outcome: "启动失败",
    code: "SDK_CONNECTION_FAILURE", task: "run-demo-123", op: "op-demo-044", scope: "节点 B", stage: "入频道", topic: "SDK 回调",
    finding: "节点 B · 12 个频道 · 120 个连接",
    next: "按 OnConnectionFailure、频道和 UID 在 center 日志中定位同一条回调。",
    facts: [],
    columns: ["时间","SDK 回调","原始原因码","影响连接"], rows: [["14:55:02","OnConnectionFailure","8","90"],["14:55:02","OnConnectionFailure","9","30"]],
    stages: [["环境预检","14:55:00","ok","执行检查通过。"],["入频道","14:55:02","bad","OnConnectionFailure · 120 个已确认失败的连接"],["停止回收","14:55:04","ok","节点已确认退出。"]],
    extra: {sdkMethod:"OnConnectionFailure",codeType:"reason",affectedConnections:120,affectedChannels:12}
  }
];
