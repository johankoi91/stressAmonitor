import { useState } from "react";
import { Button, Space } from "antd";

export function InlineConfirm({ label, description, confirm, disabled, onConfirm }: {
  label: string;
  description: string;
  confirm: string;
  disabled: boolean;
  onConfirm: () => void;
}) {
  const [open, setOpen] = useState(false);
  if (!open) return <Button danger disabled={disabled} onClick={() => setOpen(true)}>{label}</Button>;
  return <Space wrap>
    <span>{description}</span>
    <Button onClick={() => setOpen(false)}>取消</Button>
    <Button danger disabled={disabled} onClick={() => { setOpen(false); onConfirm(); }}>{confirm}</Button>
  </Space>;
}
