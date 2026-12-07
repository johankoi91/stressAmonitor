import type { Task } from "../types";

export function audioSendIssues(task: Task) {
  return (task.machines || []).flatMap(machine => machine.processes.flatMap(proc => {
    const count = proc.sdk?.sendErrors || 0;
    return count > 0 ? [{node: machine.nodeId || machine.id, process: proc.id, count}] : [];
  }));
}

export function hasTaskIssues(task: Task) {
  return !!(task.error || task.state === "failed" || task.state === "interrupted" ||
    task.notification?.startsWith("发送失败") || task.connectionIssues?.length || audioSendIssues(task).length);
}
