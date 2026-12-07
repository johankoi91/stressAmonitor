import { InlineConfirm } from "./InlineConfirm";

export function CleanupButton({ onClean, disabled }: { onClean: () => void; disabled: boolean }) {
  return <InlineConfirm label="清理" description="将移除该任务的清单、全部入会测试和请求记录。"
    confirm="确认清理" disabled={disabled} onConfirm={onClean} />;
}
