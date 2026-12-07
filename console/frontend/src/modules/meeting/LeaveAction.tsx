import { Button } from "antd";
import { InlineConfirm } from "./InlineConfirm";

export interface LeaveInfo {
  id: string; name: string; state: string; ok: number;
  leaveAvailable: number; leaveFailed: number; leaveOk: number;
  leaveState?: string; leaveTrigger?:string; leaveMissing: number;
}

export default function LeaveAction({ job, busy, conflicting, submit }: {
  job: LeaveInfo; busy: boolean; conflicting: boolean; submit: () => void;
}) {
  const active = job.leaveState === "queued" || job.leaveState === "running";
  const label = active ? (job.leaveState === "queued" ? "离会排队中" : "正在离会")
    : job.leaveAvailable ? (job.leaveFailed ? "重试离会" : "一键离会")
    : job.leaveOk ? "离会请求已成功" : "一键离会";
  let reason = "";
  if (active || conflicting) reason = "请等待该任务当前操作完成";
  else if (!["done","partial","cleanable"].includes(job.state)) reason = "请等待本轮入会结束";
  else if (!job.leaveAvailable) {
    reason = job.leaveMissing ? "本轮缺少离会凭据，请使用新版入会记录" : "本轮没有待离会成员";
  }
  if (reason) return <Button disabled title={reason}>{label}</Button>;
  return <InlineConfirm label={label} description={`将按当前速率移出 ${job.leaveAvailable} 名成员。`}
    confirm="确认离会" disabled={busy} onConfirm={submit} />;
}
