import { useEffect, useRef, type ReactNode } from "react";
import { Button, Card, Space } from "antd";

export function MeetingDetail({ title, onBack, children, footer }: {
  title: string;
  onBack?: () => void;
  children: ReactNode;
  footer?: ReactNode;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus();
    heading.current?.scrollIntoView({ block: "start" });
  }, []);
  return (
    <section className="mc-detail" aria-labelledby="meeting-detail-heading">
      <Button disabled={!onBack} onClick={onBack}>返回会议列表</Button>
      <h2 id="meeting-detail-heading" ref={heading} tabIndex={-1}>{title}</h2>
      <Card>
        {children}
        {footer && <Space className="mc-detail-actions" wrap>{footer}</Space>}
      </Card>
    </section>
  );
}
