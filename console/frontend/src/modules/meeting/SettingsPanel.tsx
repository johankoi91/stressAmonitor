import { MeetingDetail } from "./MeetingDetail";
import { useEffect, useState } from "react";
import {
  Alert,
  Button,
  Col,
  Form,
  Input,
  InputNumber,
  Radio,
  Row,
  Typography,
} from "antd";
import { api } from "../../api";

type Settings = {
  host: string;
  appId: string;
  maxJobs: number;
  maxMembers: number;
  memberRate: number;
  requestRate: number;
  timeoutSec: number;
};
type Config = {
  settings: Settings;
  rtcUrl: string;
  listenAddress: string;
  publicUrl: string;
};
type Pace = Pick<
  Settings,
  "memberRate" | "requestRate" | "maxJobs" | "maxMembers"
>;
const presets = [
  {
    id: "slow",
    label: "慢速",
    pace: { memberRate: 2, requestRate: 6, maxMembers: 4, maxJobs: 2 },
  },
  {
    id: "standard",
    label: "中速",
    pace: { memberRate: 6, requestRate: 22, maxMembers: 8, maxJobs: 2 },
  },
  {
    id: "fast",
    label: "快速",
    pace: { memberRate: 10, requestRate: 36, maxMembers: 12, maxJobs: 2 },
  },
] as const satisfies readonly { id: string; label: string; pace: Pace }[];
type Mode = (typeof presets)[number]["id"] | "custom";
const customFields = [
  { name: "memberRate", label: "每秒开始办理", unit: "人/秒", max: 30 },
  { name: "requestRate", label: "每秒请求上限", unit: "次/秒", max: 100 },
  { name: "maxMembers", label: "同时办理成员", unit: "人", max: 32 },
  { name: "maxJobs", label: "同时运行任务", unit: "个", max: 8 },
] as const;

function matchMode(settings: Settings): Mode {
  return (
    presets.find(({ pace }) =>
      customFields.every(({ name }) => settings[name] === pace[name]),
    )?.id ?? "custom"
  );
}

function duration(rate: number) {
  const seconds = Math.ceil(1000 / rate);
  return [
    Math.floor(seconds / 60) ? Math.floor(seconds / 60) + "分" : "",
    seconds % 60 ? (seconds % 60) + "秒" : "",
  ].join("");
}

export default function SettingsPanel({
  close,
  saved,
}: {
  close: () => void;
  saved: () => void;
}) {
  const [form] = Form.useForm<Settings>();
  const [mode, setMode] = useState<Mode>("custom");
  const preset = presets.find((item) => item.id === mode);
  const [data, setData] = useState<Config>(),
    [error, setError] = useState(""),
    [saving, setSaving] = useState(false);
  useEffect(() => {
    let alive = true;
    api<Config>("/meeting/config")
      .then((conf) => {
        if (alive) {
          setMode(matchMode(conf.settings));
          setData(conf);
          form.setFieldsValue(conf.settings);
        }
      })
      .catch((e) => {
        if (alive) setError(String(e.message || e));
      });
    return () => {
      alive = false;
    };
  }, [form]);
  async function save(values: Settings) {
    setSaving(true);
    setError("");
    try {
      await api("/meeting/config", "PUT", { ...values, ...preset?.pace });
      saved();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  }
  return (
    <MeetingDetail
      title="速率与环境设置"
      onBack={saving ? undefined : close}
      footer={[
        <Button key="cancel" disabled={saving} onClick={close}>
          取消
        </Button>,
        <Button
          key="save"
          type="primary"
          disabled={!data}
          loading={saving}
          onClick={() => form.submit()}
        >
          保存设置
        </Button>,
      ]}
    >
      {!data && !error && <p role="status">正在加载会议设置…</p>}
      {error && <Alert type="error" title={error} showIcon />}
      {data && (
        <Form form={form} layout="vertical" onFinish={save}>
          <Typography.Title id="mc-speed-label" level={5}>
            入会与离会速度
          </Typography.Title>
          <Typography.Paragraph type="secondary">
            按 1,000 人估算开始办理所需时间，实际速度取决于会议服务响应。
          </Typography.Paragraph>
          <Radio.Group
            className="mc-speed-options"
            aria-labelledby="mc-speed-label"
            value={mode}
            onChange={(event) => setMode(event.target.value)}
          >
            {presets.map(({ id, label, pace }) => (
              <Radio.Button key={id} value={id}>
                <strong>{label}</strong>
                <span>{pace.memberRate} 人/秒</span>
                <small>约 {duration(pace.memberRate)}</small>
              </Radio.Button>
            ))}
            <Radio.Button value="custom">
              <strong>自定义</strong>
              <span>自行设定限额</span>
            </Radio.Button>
          </Radio.Group>
          {preset ? (
            <Typography.Paragraph className="mc-speed-summary" type="secondary">
              此档同时运行 {preset.pace.maxJobs} 个任务、办理{" "}
              {preset.pace.maxMembers} 人，每秒最多发送{" "}
              {preset.pace.requestRate} 次请求。
            </Typography.Paragraph>
          ) : (
            <Row gutter={16} className="mc-speed-custom">
              {customFields.map(({ name, label, unit, max }) => (
                <Col xs={24} sm={12} key={name}>
                  <Form.Item
                    label={label}
                    name={name}
                    rules={[
                      { required: true, message: "请填写数值" },
                      {
                        type: "integer",
                        min: 1,
                        max,
                        message: `请输入 1–${max} 的整数`,
                      },
                    ]}
                  >
                    <InputNumber
                      min={1}
                      max={max}
                      precision={0}
                      suffix={unit}
                      style={{ width: "100%" }}
                    />
                  </Form.Item>
                </Col>
              ))}
            </Row>
          )}
          <Typography.Title level={5}>会议服务</Typography.Title>
          <Typography.Paragraph type="secondary">
            新收到的任务使用下方地址、App ID
            和超时。已有任务重试时继续使用接收通知时的配置。
          </Typography.Paragraph>
          <Form.Item
            label="目标会议服务"
            name="host"

            validateTrigger="onBlur"
            rules={[{ required: true, message: "请输入会议服务地址" }, {
              validator: async (_, value: string) => {
                if (!value) return;
                const raw = value.trim();
                try {
                  const url = new URL(raw);
                  if (/^https?:\/\/[^/?#\s@\\]+\/?$/i.test(raw) && url.hostname) return;
                } catch { /* Use the same field error for malformed URLs. */ }
                throw new Error("请输入 HTTP(S) 根地址，例如 http://10.0.0.20:18080");
              },
            }]}
          >
            <Input placeholder="http://10.0.0.20:18080" />
          </Form.Item>
          <Form.Item
            label="App ID"
            name="appId"
            rules={[
              { required: true },
              {
                pattern: /^[a-f0-9]{32}$/i,
                message: "请输入 32 位十六进制 App ID",
              },
            ]}
          >
            <Input />
          </Form.Item>
          <Form.Item
            label="请求超时"
            name="timeoutSec"
            rules={[
              { required: true, message: "请填写超时时间" },
              { type: "integer", min: 1, max: 120, message: "请输入 1–120 秒" },
            ]}
          >
            <InputNumber
              min={1}
              max={120}
              precision={0}
              suffix="秒"
              style={{ width: 150 }}
            />
          </Form.Item>
          <Typography.Text type="secondary">
            任务通知接收端　{data.listenAddress}/api/events
            <br />
            RTC 监听地址　{data.rtcUrl || "未启用"}
            <br />
            RTC 页面地址　{data.publicUrl || "未设置"}
          </Typography.Text>
        </Form>
      )}
    </MeetingDetail>
  );
}
