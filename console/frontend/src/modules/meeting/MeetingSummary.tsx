import { Badge } from "antd";
import type { OfflineInfo } from "./OfflineDialog";
import type { LeaveInfo } from "./LeaveAction";
import "./meeting-summary.css";

interface Limits {
  inFlight: number;
  membersPerSecond: number;
  maxJobs: number;
  maxMembers: number;
  memberRate: number;
  requestRate: number;
}

export function MeetingSummary({
  host,
  listener,
  limits,
}: {
  host: string;
  listener: string;
  limits: Limits;
}) {
  const connected = listener === "connected";
  const status = connected
    ? "已连接"
    : listener === "disabled"
      ? "未启用"
      : "连接失败";
  return (
    <section aria-label="调度概况" className="mc-summary">
      <div className="mc-service">
        <Badge
          status={
            connected
              ? "success"
              : listener === "disabled"
                ? "default"
                : "error"
          }
          text={`RTC 监听${status}`}
        />
        <span className="mc-host">
          <span>目标会议服务</span>
          <code>{host || "未设置"}</code>
        </span>
      </div>
      <dl className="mc-metrics">
        <div className="mc-metric-live">
          <dt>正在办理</dt>
          <dd>
            {limits.inFlight}
            <small>人</small>
          </dd>
        </div>
        <div className="mc-metric-live">
          <dt>近 10 秒速率</dt>
          <dd>
            {limits.membersPerSecond.toFixed(1)}
            <small>人/秒</small>
          </dd>
        </div>
        <div>
          <dt>并发上限</dt>
          <dd>
            <span className="mc-unit">{limits.maxJobs} <small>任务</small></span>
            <span className="mc-sep">/</span>
            <span className="mc-unit">{limits.maxMembers} <small>人</small></span>
          </dd>
        </div>
        <div>
          <dt>速率上限</dt>
          <dd>
            <span className="mc-unit">{limits.memberRate} <small>人/秒</small></span>
            <span className="mc-sep">/</span>
            <span className="mc-unit">{limits.requestRate} <small>请求/秒</small></span>
          </dd>
        </div>
      </dl>
    </section>
  );
}

const dateFormat = new Intl.DateTimeFormat("zh-CN", {
  timeZone: "Asia/Shanghai",
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
});
const clockFormat = new Intl.DateTimeFormat("zh-CN", {
  timeZone: "Asia/Shanghai",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

function TimeLine({ label, value }: { label: string; value: string }) {
  const time = new Date(value);
  if (!(time.getTime() > 0)) return null;
  return (
    <div className="mc-time-row">
      <span>{label}</span>
      <time
        dateTime={value}
        title={
          dateFormat.format(time) +
          " " +
          clockFormat.format(time) +
          "（北京时间）"
        }
      >
        <span>{dateFormat.format(time)}</span> <b>{clockFormat.format(time)}</b>
      </time>
    </div>
  );
}

export function MeetingTimes({
  created,
  expiresAt,
  runNumber,
}: {
  created: string;
  expiresAt: string;
  runNumber: number;
}) {
  return (
    <div className="mc-times" aria-label="北京时间">
      <TimeLine
        label={runNumber > 1 ? "测试创建" : "通知接收"}
        value={created}
      />
      <TimeLine label="预计结束" value={expiresAt} />
    </div>
  );
}

export function MemberProgress({
  job,
  live,
}: {
  job: LeaveInfo & OfflineInfo & { failed: number; total: number };
  live: number;
}) {
  const waiting = Math.max(0, job.total - job.ok - job.failed - live);
  const counts: [string, number][] = [
    ["失败", job.failed],
    ["办理中", live],
    [job.state === "cleanable" ? "未入会" : "待处理", waiting],
  ];
  return (
    <div className="mc-progress">
      <div className="mc-joined">
        <span>已入会</span>
        <b>{job.ok.toLocaleString("zh-CN")}</b>
        <span>/ {job.total.toLocaleString("zh-CN")}</span>
      </div>
      <div className="mc-progress-track" aria-hidden="true">
        <span style={{width: Math.min(100, 100 * job.ok / Math.max(1, job.total)) + "%"}} />
      </div>
      <div className="mc-counts">
        {counts
          .filter(([, n]) => n > 0)
          .map(([label, n]) => (
            <span
              key={label}
              className={label === "失败" ? "mc-problem" : undefined}
            >
              {label} <b>{n.toLocaleString("zh-CN")}</b>
            </span>
          ))}
      </div>
    </div>
  );
}

export function SessionResults({job}: {job: LeaveInfo & OfflineInfo}) {
  return (
    <div className="mc-session-results">
      {job.leaveState && (
        <div className="mc-leave">
          <span>
            {job.leaveTrigger === "rtc_stop" ? "自动离会" : "手动离会"}
          </span>
          <div className="mc-counts">
            <span>
              离会请求成功 <b>{job.leaveOk}</b>
            </span>
            {job.leaveFailed > 0 && (
              <span className="mc-problem">
                失败 <b>{job.leaveFailed}</b>
              </span>
            )}
            {job.leaveAvailable > 0 && (
              <span>
                待离会 <b>{job.leaveAvailable}</b>
              </span>
            )}
          </div>
        </div>
      )}
      {job.offlineState && <div className="mc-leave"><span>下线请求{job.offlineState==="queued"?" · 排队中":job.offlineState==="running"?" · 执行中":""}</span>
        <div className="mc-counts"><span>成功 <b>{job.offlineOk}</b> / {job.offlineTotal}</span>
          {job.offlineFailed>0&&<span className="mc-problem">失败 <b>{job.offlineFailed}</b></span>}</div></div>}
      {job.leaveMissing > 0 && (
        <div className="mc-problem">缺少离会凭据 {job.leaveMissing} 人</div>
      )}
    </div>
  );
}
