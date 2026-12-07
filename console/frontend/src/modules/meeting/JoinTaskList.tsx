import { useId, useState } from "react";
import { Button, Empty, Pagination, Tag } from "antd";
import { Icon } from "../../components/Icons";
import type { RangeChoice } from "./RoomRangeDialog";
import type { OfflineInfo } from "./OfflineDialog";
import LeaveAction, { type LeaveInfo } from "./LeaveAction";
import { CleanupButton } from "./CleanupButton";
import { MeetingTimes, MemberProgress, SessionResults } from "./MeetingSummary";
import "./join-tasks.css";

export type Job = LeaveInfo &
  OfflineInfo & {
    selection?: RangeChoice;
    receiptRooms: number;
    receiptTotal: number;
    expiresAt: string;
    rtcTaskId: string;
    runNumber: number;
    created: string;
    received: string;
    source: string;
    targetHost: string;
    id: string;
    name: string;
    state: string;
    finished: string;
    rooms: number;
    total: number;
    ok: number;
    failed: number;
  };
const states: Record<string, string> = {
  pending: "待开始",
  queued: "已排队",
  running: "执行中",
  partial: "有成员失败",
  interrupted: "执行中断",
  done: "已完成",
  cleanable: "可删除",
};
const stateColors: Record<string, string> = {
  queued: "processing",
  running: "processing",
  done: "success",
  partial: "warning",
  interrupted: "error",
};
const actions: Record<string, string> = {
  pending: "开始入会",
  partial: "重试失败成员",
  interrupted: "继续入会",
};

type JobActions = {
  busy: boolean;
  onRange: (job: Job, action: "start" | "retest") => void;
  onHistory: (job: Job) => void;
  onOffline: (job: Job) => void;
  onClean: (job: Job) => void;
  onStart: (job: Job) => void;
  onLeave: (job: Job) => void;
  onEndSimulation: (job: Job) => void;
  onFailures: (job: Job) => void;
};

function JobRow({
  job,
  live,
  conflicting,
  controls,
}: {
  job: Job;
  live: number;
  conflicting: boolean;
  controls: JobActions;
}) {
  const [expanded, setExpanded] = useState(false);
  const detailId = useId();
  const titleId = useId();
  const canManageMembers = ["done", "partial", "cleanable"].includes(job.state);
  const startLabel = actions[job.state];
  const isRetest = job.state === "done";
  const showsHistory = !startLabel && !isRetest;
  const mainLabel = startLabel || (isRetest ? "再次入会测试" : "查看请求记录");
  const detailsLabel = expanded ? "收起详情" : "任务详情";
  function runMainAction() {
    if (showsHistory) controls.onHistory(job);
    else if (isRetest) controls.onRange(job, "retest");
    else if (job.state === "pending") controls.onRange(job, "start");
    else controls.onStart(job);
  }
  const { busy } = controls;
  return (
    <li className="mc-job-row" aria-labelledby={titleId}>
      <div className="mc-job-overview">
        <div className="mc-job-identity">
          <div className="mc-job-title">
            <h2 id={titleId}>{job.name || job.rtcTaskId || job.id}</h2>
            <Tag color={stateColors[job.state]}>
              {states[job.state] || job.state}
            </Tag>
          </div>
          <div className="mc-job-meta">
            <span>{job.rooms.toLocaleString("zh-CN")} 场会议</span>
            {job.runNumber > 1 && <span>第 {job.runNumber} 次测试</span>}
            {job.source === "simulation" && <span>模拟任务</span>}
            {job.selection && (
              <span>
                会议下标 {job.selection.from}–{job.selection.to}
              </span>
            )}
          </div>
          {job.name && (
            <code className="mc-job-id">{job.rtcTaskId || job.id}</code>
          )}
        </div>
        <div className="mc-job-progress">
          <MemberProgress job={job} live={live} />
          {job.failed > 0 && (
            <button
              type="button"
              className="mc-job-link"
              disabled={busy}
              onClick={() => controls.onFailures(job)}
            >
              查看失败原因
            </button>
          )}
        </div>
        <MeetingTimes
          created={job.created}
          expiresAt={job.expiresAt}
          runNumber={job.runNumber}
        />
        <div className="mc-job-controls" role="group" aria-label={`${job.name || job.id}的操作`}>
          <button
            type="button"
            className={showsHistory ? "mc-row-action" : "mc-row-action mc-row-action-accent"}
            disabled={!showsHistory && (busy || (isRetest && conflicting))}
            onClick={runMainAction}
          >
            {mainLabel}
          </button>
          <button
            type="button"
            className="mc-job-toggle"
            aria-label={detailsLabel}
            title={detailsLabel}
            aria-expanded={expanded}
            aria-controls={detailId}
            onClick={() => setExpanded(!expanded)}
          >
            <Icon name="chevron" size={13} />
          </button>
        </div>
      </div>
      <div id={detailId} hidden={!expanded} className="mc-job-details">
        <dl className="mc-job-facts">
          <div>
            <dt>入会任务号</dt>
            <dd>
              <code>{job.id}</code>
            </dd>
          </div>
          {job.targetHost && (
            <div>
              <dt>目标服务</dt>
              <dd>
                <code>{job.targetHost}</code>
              </dd>
            </div>
          )}
        </dl>
        <SessionResults job={job} />
        <div className="mc-job-secondary">
          {!showsHistory && <Button onClick={() => controls.onHistory(job)}>查看请求记录</Button>}
          {job.state === "partial" && (
            <Button
              disabled={busy || conflicting}
              onClick={() => controls.onRange(job, "retest")}
            >
              再次入会测试
            </Button>
          )}
          {canManageMembers && (
            <>
              <Button
                disabled={busy || conflicting}
                onClick={() => controls.onOffline(job)}
              >
                {job.offlineState === "queued"
                  ? "下线排队中"
                  : job.offlineState === "running"
                    ? "正在下线"
                    : "批量下线"}
              </Button>
              <LeaveAction
                job={job}
                busy={busy}
                conflicting={conflicting}
                submit={() => controls.onLeave(job)}
              />
            </>
          )}
          {job.state === "cleanable" && (
            <CleanupButton
              disabled={busy}
              onClean={() => controls.onClean(job)}
            />
          )}
          {job.state !== "cleanable" && job.source === "simulation" && (
            <Button
              disabled={busy}
              onClick={() => controls.onEndSimulation(job)}
            >
              模拟 RTC 停止
            </Button>
          )}
        </div>
      </div>
    </li>
  );
}

export default function JoinTaskList({
  rows,
  allJobs,
  live,
  filtered,
  ...controls
}: JobActions & {
  rows: Job[];
  allJobs: Job[];
  live: Record<string, number>;
  filtered: boolean;
}) {
  const [page, setPage] = useState(1);
  const pageSize = 10;
  const current = Math.max(
    1,
    Math.min(page, Math.ceil(rows.length / pageSize)),
  );
  const activeRtcIds = new Set(
    allJobs
      .filter((job) =>
        [job.state, job.leaveState, job.offlineState].some(
          (state) => state === "queued" || state === "running",
        ),
      )
      .map((job) => job.rtcTaskId),
  );
  if (!rows.length)
    return (
      <Empty
        image={Empty.PRESENTED_IMAGE_SIMPLE}
        description={filtered ? "没有符合当前状态的入会任务" : "暂无入会任务"}
      />
    );
  return (
    <>
      <div className="mc-job-columns" aria-hidden="true">
        <span>任务与范围</span>
        <span>入会进度</span>
        <span>时间（北京）</span>
        <span>操作</span>
      </div>
      <ul className="mc-job-list" aria-label="入会任务列表">
        {rows.slice((current - 1) * pageSize, current * pageSize).map((job) => (
          <JobRow
            key={job.id}
            job={job}
            live={live[job.id] || 0}
            conflicting={activeRtcIds.has(job.rtcTaskId)}
            controls={controls}
          />
        ))}
      </ul>
      <Pagination
        className="mc-job-pages"
        current={current}
        total={rows.length}
        pageSize={pageSize}
        hideOnSinglePage
        showSizeChanger={false}
        onChange={setPage}
      />
    </>
  );
}
