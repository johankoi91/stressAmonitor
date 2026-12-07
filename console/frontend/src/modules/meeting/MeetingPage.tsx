import { MeetingDetail } from "./MeetingDetail";
import { useCallback, useEffect, useRef, useState } from "react";
import { Alert, Button, Card, Select, Tabs, Typography } from "antd";
import { Icon } from "../../components/Icons";
import { api } from "../../api";

import RoomRangeDialog from "./RoomRangeDialog";
import OfflineDialog from "./OfflineDialog";
import JoinTaskList, { type Job } from "./JoinTaskList";
import ReceivedRosters from "./ReceivedRosters";
import SettingsPanel from "./SettingsPanel";
import { MeetingSummary } from "./MeetingSummary";
import RequestHistory from "./RequestHistory";

type Overview = {
  host: string;
  jobs: Job[];
  limits: {
    maxJobs: number;
    maxMembers: number;
    memberRate: number;
    requestRate: number;
    inFlight: number;
    membersPerSecond: number;
    byTask: Record<string, number>;
  };
  listener: { state: string };
};
type Failure = { room: string; uid: string; detail: string };
function query<T>(path: string, method = "GET", body?: unknown) {
  return api<T>("/meeting" + path, method, body);
}

export default function MeetingPage() {
  const [data, setData] = useState<Overview | null>(null);
  const [error, setError] = useState(""),
    [busy, setBusy] = useState(""),
    [info, setInfo] = useState("");
  const [scale, setScale] = useState("1x2"),
    [filter, setFilter] = useState("all");
  const [failures, setFailures] = useState<Failure[] | null>(null);
  const [history, setHistory] = useState<Job | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [rangeJob, setRangeJob] = useState<{
    job: Job;
    action: "start" | "retest";
  } | null>(null);
  const [offlineJob, setOfflineJob] = useState<Job | null>(null);
  const alive = useRef(false);
  const reload = useCallback(async () => {
    try {
      const d = await query<Overview>("/jobs");
      if (alive.current) {
        setData(d);
        setError("");
      }
    } catch (e) {
      if (alive.current) setError(e instanceof Error ? e.message : String(e));
    }
  }, []);
  useEffect(() => {
    alive.current = true;
    void reload();
    return () => {
      alive.current = false;
    };
  }, [reload]);
  useEffect(() => {
    const timer = setInterval(() => {
      if (!document.hidden) void reload();
    }, 4000);
    return () => clearInterval(timer);
  }, [reload]);
  async function act(key: string, run?: () => Promise<unknown>) {
    if (busy) return;
    setBusy(key);
    setInfo("");
    try {
      await run?.();
      await reload();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  }
  function submitJob(job: Job, action: string, message: string) {
    void act(job.id, async () => {
      await query(
        "/jobs/" + encodeURIComponent(job.id) + "/" + action,
        "POST",
        {},
      );
      setInfo(message);
    });
  }
  const clean = (id: string) =>
    void act(id, async () => {
      await query("/jobs/" + encodeURIComponent(id) + "/clean", "POST", {});
      setInfo("已清理该 RTC 任务及其入会记录。");
    });
  const rows =
    data?.jobs.filter(
      (j) =>
        filter === "all" ||
        j.state === filter ||
        (filter === "attention" &&
          ["partial", "interrupted"].includes(j.state)),
    ) || [];
  const receipts = data?.jobs.filter((job) => job.runNumber === 1) ?? [];
  const detailOpen =
    settingsOpen ||
    !!rangeJob ||
    !!offlineJob ||
    !!history ||
    failures !== null;
  return (
    <div className="meeting-page">
      <div hidden={detailOpen}>
        <div className="mc-workspace">
          <header className="page-heading mc-heading">
            <div>
              <Typography.Title level={1}>会议入会</Typography.Title>
              <p>RTC 运行期间可发起入会，任务结束后可清理记录。</p>
            </div>
            <Button
              icon={<Icon name="settings" size={16} />}
              onClick={() => setSettingsOpen(true)}
            >
              速率与环境设置
            </Button>
          </header>
          {error && <Alert type="error" showIcon title={error} />}
          {info && (
            <Alert
              type="success"
              showIcon
              title={info}
              closable={{ onClose: () => setInfo("") }}
            />
          )}
          {data && (
            <>
              <MeetingSummary
                host={data.host}
                listener={data.listener.state}
                limits={data.limits}
              />
              <section className="mc-task-panel" aria-label="任务工作区">
                <Tabs
                  aria-label="任务类型"
                  defaultActiveKey="rosters"
                  animated={false}
                  items={[
                    {
                      key: "rosters",
                      label: (
                        <>
                          RTC 压测任务清单{" "}
                          <span className="mc-tab-count">
                            {receipts.length}
                          </span>
                        </>
                      ),
                      children: (
                        <ReceivedRosters
                          jobs={receipts}
                          onClean={clean}
                          busy={!!busy}
                        />
                      ),
                    },
                    {
                      key: "jobs",
                      label: (
                        <>
                          入会任务{" "}
                          <span className="mc-tab-count">
                            {data.jobs.length}
                          </span>
                        </>
                      ),
                      children: (
                        <>
                          <div className="mc-job-toolbar">
                            <label className="mc-field">
                              任务状态
                              <Select
                                aria-label="筛选任务"
                                value={filter}
                                onChange={setFilter}
                                options={[
                                  ["all", "全部任务"],
                                  ["pending", "待开始"],
                                  ["queued", "已排队"],
                                  ["running", "执行中"],
                                  ["attention", "需处理"],
                                  ["done", "已完成"],
                                  ["cleanable", "可删除"],
                                ].map(([value, label]) => ({ value, label }))}
                              />
                            </label>
                            <Button
                              icon={<Icon name="refresh" size={15} />}
                              loading={busy === "refresh"}
                              disabled={!!busy}
                              onClick={() => void act("refresh")}
                            >
                              刷新
                            </Button>
                            <div className="mc-simulation-tools">
                              <label className="mc-field">
                                模拟规模
                                <Select
                                  aria-label="模拟规模"
                                  value={scale}
                                  onChange={setScale}
                                  options={[
                                    { value: "1x2", label: "1 场 × 2 人" },
                                    { value: "200x5", label: "200 场 × 5 人" },
                                  ]}
                                />
                              </label>
                              <Button
                                icon={<Icon name="plus" size={15} />}
                                disabled={!!busy}
                                loading={busy === "simulate"}
                                onClick={() =>
                                  void act("simulate", async () => {
                                    await query("/simulations", "POST", {
                                      scale,
                                    });
                                    setFilter("pending");
                                    setInfo("模拟入会任务已添加。");
                                  })
                                }
                              >
                                添加模拟入会任务
                              </Button>
                            </div>
                          </div>
                          <JoinTaskList
                            key={filter}
                            rows={rows}
                            allJobs={data.jobs}
                            live={data.limits.byTask}
                            filtered={filter !== "all"}
                            busy={!!busy}
                            onRange={(job, action) =>
                              setRangeJob({ job, action })
                            }
                            onHistory={setHistory}
                            onOffline={setOfflineJob}
                            onClean={(job) => clean(job.id)}
                            onStart={(job) =>
                              submitJob(job, "start", "任务已加入执行队列。")
                            }
                            onLeave={(job) =>
                              submitJob(
                                job,
                                "leave",
                                "离会任务已加入执行队列。",
                              )
                            }
                            onEndSimulation={(job) =>
                              submitJob(
                                job,
                                "end-simulation",
                                "模拟 RTC 已停止，任务可清理。",
                              )
                            }
                            onFailures={(job) =>
                              void act("failures", async () => {
                                setFailures(
                                  await query<Failure[]>(
                                    "/jobs/" +
                                      encodeURIComponent(job.id) +
                                      "/failures",
                                  ),
                                );
                              })
                            }
                          />
                        </>
                      ),
                    },
                  ]}
                />
              </section>
            </>
          )}
          {!error && !data && <Card loading />}
        </div>
      </div>
      {rangeJob && (
        <RoomRangeDialog
          job={rangeJob.job}
          action={rangeJob.action}
          onCancel={() => setRangeJob(null)}
          onStarted={() => {
            setRangeJob(null);
            setFilter("all");
            setInfo("已按所选范围加入执行队列。");
            void reload();
          }}
        />
      )}
      {offlineJob && (
        <OfflineDialog
          job={offlineJob}
          close={() => setOfflineJob(null)}
          submitted={() => {
            setOfflineJob(null);
            setInfo("批量下线已加入执行队列。");
            void reload();
          }}
        />
      )}
      {settingsOpen && (
        <SettingsPanel
          close={() => setSettingsOpen(false)}
          saved={() => {
            setSettingsOpen(false);
            setInfo("会议设置已保存。");
            void reload();
          }}
        />
      )}
      {history && (
        <RequestHistory
          key={history.id}
          id={history.id}
          name={
            (history.name || history.id) +
            " · 第 " +
            history.runNumber +
            " 次测试"
          }
          close={() => setHistory(null)}
        />
      )}
      {failures !== null && (
        <MeetingDetail
          title="成员失败原因（最多 50 条）"
          onBack={() => setFailures(null)}
        >
          {failures?.map((f) => (
            <p key={f.room + "/" + f.uid}>
              <strong>
                {f.room} / {f.uid}
              </strong>
              <br />
              {f.detail}
            </p>
          ))}
        </MeetingDetail>
      )}
    </div>
  );
}
