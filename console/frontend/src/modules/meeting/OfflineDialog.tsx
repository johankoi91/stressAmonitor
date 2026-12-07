import { MeetingDetail } from "./MeetingDetail";
import { useEffect, useState } from "react";
import { Alert, Button, Select, Space, Typography } from "antd";
import { api } from "../../api";

export interface OfflineInfo {
  offlineState?: string;
  offlineOk: number;
  offlineFailed: number;
  offlineTotal: number;
}
type UID = { uid: string; available: number; missing: number; failed: number };
type Preview = { uids: UID[]; targetHost: string; appId: string };

export default function OfflineDialog({
  job,
  close,
  submitted,
}: {
  job: { id: string; name: string };
  close: () => void;
  submitted: () => void;
}) {
  const [preview, setPreview] = useState<Preview | null>(null);
  const [selection, setSelection] = useState<string[]>([]);
  const [error, setError] = useState(""),
    [loading, setLoading] = useState(false),
    [refresh, setRefresh] = useState(0);
  useEffect(() => {
    let active = true;
    api<Preview>(
      "/meeting/jobs/" + encodeURIComponent(job.id) + "/requests?view=offline",
    )
      .then((p) => {
        if (active) {
          setPreview(p);
          setSelection(
            p.uids.filter((row) => row.available > 0).map((row) => row.uid),
          );
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      active = false;
    };
  }, [job.id, refresh]);
  const selected = (preview?.uids || []).filter((row) =>
    selection.includes(row.uid),
  );
  const total = selected.reduce((n, row) => n + row.available, 0);
  const failed = selected.reduce((n, row) => n + row.failed, 0);
  const missing = (preview?.uids || []).reduce((n, row) => n + row.missing, 0);
  async function submit(retry = false) {
    const count = retry ? failed : total;
    if (!selection.length || !count || loading) return;
    setLoading(true);
    setError("");
    try {
      await api("/meeting/events", "POST", {
        type: "meeting.offline",
        taskId: job.id,
        uids: selection,
        count,
        retry,
      });
      submitted();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }
  return (
    <MeetingDetail
      title="批量下线"
      onBack={loading ? undefined : close}
      footer={[
        <Button key="cancel" disabled={loading} onClick={close}>
          取消
        </Button>,
        ...(failed
          ? [
              <Button
                key="retry"
                disabled={loading || !failed}
                onClick={() => void submit(true)}
              >
                重试失败 {failed} 人
              </Button>,
            ]
          : []),
        <Button
          key="confirm"
          type="primary"
          loading={loading}
          disabled={!total || !selection.length}
          onClick={() => void submit()}
        >
          确认下线 {total} 人
        </Button>,
      ]}
    >
      <Space orientation="vertical" size="middle" style={{ width: "100%" }}>
        <Typography.Text strong>{job.name}</Typography.Text>
        {!preview && !error && <p role="status">正在加载成员清单…</p>}
        {preview && (
          <>
            <Typography.Text type="secondary">
              目标会议服务　{preview.targetHost}
            </Typography.Text>
            <label style={{ display: "grid", gap: 8 }}>
              成员 UID
              <Select
                aria-label="下线成员 UID"
                mode="multiple"
                value={selection}
                style={{ width: "100%" }}
                disabled={loading}
                placeholder="选择要下线的成员 UID"
                onChange={setSelection}
                options={preview.uids.map((row) => ({
                  value: row.uid,
                  label: row.uid + " · " + row.available + " 人",
                  disabled: !row.available,
                }))}
              />
            </label>
            <Button
              disabled={loading}
              onClick={() =>
                setSelection(
                  preview.uids
                    .filter((row) => row.available > 0)
                    .map((row) => row.uid),
                )
              }
            >
              选择全部 UID
            </Button>
            <Typography.Text>
              已选 {selection.length} 个 UID，共 {total}{" "}
              名成员。按当前速率逐个上报下线，复用原上线请求的凭据。
            </Typography.Text>
            {missing > 0 && (
              <Alert
                type="info"
                title={missing + " 名成员没有可复用的上线凭据"}
                description="仅能处理当前仍保存在内存中的成员凭据。旧版或已被后续入会覆盖的凭据不能复用。"
              />
            )}
          </>
        )}
        {error && (
          <Alert
            type="error"
            title={error}
            action={
              <Button
                disabled={loading}
                onClick={() => setRefresh((n) => n + 1)}
              >
                重新加载
              </Button>
            }
          />
        )}
      </Space>
    </MeetingDetail>
  );
}
