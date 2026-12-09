import {
  Alert,
  Badge,
  Button,
  Card,
  Col,
  Form,
  Input,
  Row,
  Select,
  Space,
  Tag,
  Typography,
} from "antd";
import AllocationEditor from "./AllocationEditor";
import AudioLibrary from "./AudioLibrary";
import { Field, Icon, NumericInput } from "./Controls";
import {
  allocationsFor,
  requiredUIDs,
  type AudioFile,
  type Config,
  type ChannelPool,
  type Host,
  type NodeState,
  type Plan,
  type SDKLogUploadServerInfo,
} from "../types";
export type Section = "basic" | "machines" | "audio" | "advanced";
const outOfRange = (value: number, min: number, max: number) =>
  value < min || value > max ? `请输入 ${min}～${max}` : undefined;
export default function ScenarioWorkspace({
  section,
  onSectionChange,
  config,
  channelPool,
  hosts,
  nodes,
  audioFiles,
  plan,
  planError,
  checking,
  locked,
  dirty,
  saving,
  onChange,
  onSave,
  onUpload,
  onSyncAudio,
  uploading,
  progress,
}: {
  section: Section;
  onSectionChange: (section: Section) => void;
  config: Config;
  channelPool: ChannelPool | null;
  hosts: Host[];
  nodes: NodeState[];
  audioFiles: AudioFile[];
  plan: Plan | null;
  planError: string;
  checking: boolean;
  locked: boolean;
  dirty: boolean;
  saving: boolean;
  onChange: (value: Partial<Config>) => void;
  onSave: () => void;
  onUpload: (files: File[]) => void;
  onSyncAudio: () => void;
  uploading: string | null;
  progress: number;
}) {
  const rows = allocationsFor(config),
    processes = rows.reduce((s, row) => s + row.processCount, 0),
    connections = rows.reduce((s, _, i) => s + requiredUIDs(config, i), 0),
    ready = !checking && !planError && !!plan;
  const logServer: SDKLogUploadServerInfo = config.sdkLogUploadServer || {
    serverDomain: "", serverPath: "/", serverPort: 443, serverHttps: true,
  };
  const updateLogServer = (value: Partial<SDKLogUploadServerInfo>) =>
    onChange({ sdkLogUploadServer: { ...logServer, ...value } });
  const logError = planError.startsWith("SDK 日志") ? planError : "";
  const locateIssue = () => {
    if (outOfRange(config.durationSec, 1, 86400) && planError.includes("运行时长")) {
      onSectionChange("machines");
      window.scrollTo({ top: 0 });
      return;
    }
    const target: Section =
      /UID.*音频|节点.*素材/.test(planError) ? "machines" :
      /VOS|AUT|Service|SDK 音频模式|SDK 日志|Service 布局|启动间隔|入频道超时/.test(
        planError,
      )
        ? "advanced"
        : /第二路|音频|Opus|采样|声道|音源|轮次|交接|讲话/.test(planError)
          ? "audio"
          : /分组|容量|频道|index|UID|单进程|PCU|配额|先决条件|进程|节点|机器/.test(
                planError,
              )
            ? "machines"
            : "basic";
    onSectionChange(target);
    window.scrollTo({ top: 0 });
  };
  return (
    <Form layout="vertical" component="div" className="scenario-workspace">
      <div className="scenario-name-row">
        <label htmlFor="scenario-name" className="secondary-text">
          场景名称
        </label>
        <Input
          id="scenario-name"
          aria-label="任务名称"
          size="small"
          value={config.name}
          disabled={locked}
          onChange={(event) => onChange({ name: event.target.value })}
        />
      </div>
      {locked && (
        <Alert
          type="info"
          showIcon
          title="任务执行期间配置已锁定，结束后可继续编辑。"
        />
      )}
      {config.allocationPolicy === "indexed" && rows.some((row) => !row.uidBase) && (
        <Alert type="info" showIcon className="inner-alert"
          title="请为参与任务的机器填写 UID 基值"
          description="当前为待保存草稿，请在机器与配额中核对频道 index 范围和 UID 基值，保存后用于新任务。" />
      )}
      {planError && !checking && (
        <Alert
          type="warning"
          showIcon
          title={planError}
          action={
            <Button size="small" onClick={locateIssue}>
              定位问题
            </Button>
          }
        />
      )}
      <Card className="scenario-tabs-card">
        {section === "basic" && (
          <div className="scenario-pane">
            <div className="pane-intro">
              <h2>目标 RTC 环境</h2>
            </div>
            <div className="form-group">
              <Field label="Token / AppId" hint="留空保存时保留原值。">
                <Input
                  autoComplete="off"
                  spellCheck={false}
                  value={config.token}
                  disabled={locked}
                  onChange={(event) =>
                    onChange({ token: event.target.value })
                  }
                />
              </Field>
              <Row gutter={20}>
                <Col span={12}>
                  <Field label="Local AP">
                    <Input
                      spellCheck={false}
                      value={config.ap}
                      disabled={locked}
                      onChange={(event) =>
                        onChange({ ap: event.target.value })
                      }
                    />
                  </Field>
                </Col>
                <Col span={12}>
                  <Field label="AP 证书域名">
                    <Input
                      spellCheck={false}
                      value={config.apCert}
                      disabled={locked}
                      onChange={(event) =>
                        onChange({ apCert: event.target.value })
                      }
                    />
                  </Field>
                </Col>
              </Row>
            </div>
          </div>
        )}
        {section === "machines" && (
          <div className="scenario-pane">
            <div className="form-group">
              <div className="form-group-heading">
                <h3>任务规模</h3>
              </div>
              <Row gutter={20}>
                <Col span={5}>
                  <Field
                    label="运行时长（秒）"
                    required
                    error={outOfRange(config.durationSec, 1, 86400)}
                  >
                    <NumericInput
                      value={config.durationSec}
                      min={1}
                      max={86400}
                      disabled={locked}
                      onChange={(event) =>
                        onChange({ durationSec: +event.target.value })
                      }
                    />
                  </Field>
                </Col>
                <Col span={10}>
                  <Field
                    label="起始频道号"
                    required
                    hint="频道号为 9 位数字，后续频道依次递增。"
                    error={
                      !Number.isInteger(config.channelStart) ||
                      config.channelStart < 100000000 ||
                      config.channelStart > 999999999
                        ? "请输入 100000000～999999999 的 9 位频道号"
                        : config.channelStart + config.channels - 1 >
                            999999999
                          ? "末尾频道号超过 999999999，请减小起始频道号或频道数"
                          : undefined
                    }
                  >
                    <NumericInput
                      aria-label="频道起始编号"
                      min={100000000}
                      max={999999999}
                      value={config.channelStart}
                      disabled={locked}
                      onChange={(event) =>
                        onChange({
                          channelStart: +event.target.value,
                          channelPrefix: "",
                        })
                      }
                    />
                  </Field>
                </Col>
                <Col xs={24} md={9}>
                  <Field label="任务通知地址" hint="填写会议接收端的地址和端口。留空关闭本场景通知。">
                    <Input aria-label="任务通知地址" value={config.notifyAddress ?? ""} placeholder="127.0.0.1:8812" disabled={locked} onChange={event => onChange({notifyAddress:event.target.value})}/>
                  </Field>
                </Col>
              </Row>
              <div className="form-range">
                <Icon name="grid" size={14} />
                <code>
                  {config.channelStart} ～{" "}
                  {config.channelStart + Math.max(0, config.channels - 1)}
                </code>
                <span>· 时长从音频开始发送计时</span>
              </div>
            </div>
            <AllocationEditor
              config={config}
              files={audioFiles}
              nodes={nodes}
              hosts={hosts}
              locked={locked}
              onChange={(allocations) => onChange({ allocations })}
              onConfigChange={onChange}
              plan={plan}
              channelPool={channelPool}
              checking={checking}
              planError={planError}
            />
          </div>
        )}
        {section === "audio" && (
          <div className="scenario-pane">
            <AudioLibrary
              config={config}
              plan={plan}
              files={audioFiles}
              nodes={nodes}
              hosts={hosts}
              locked={locked}
              onChange={onChange}
              onUpload={onUpload}
              onSync={onSyncAudio}
              uploading={uploading}
              progress={progress}
            />
          </div>
        )}
        {section === "advanced" && (
          <div className="scenario-pane">
            <div className="pane-intro">
              <h2>SDK 与连接参数</h2>
              <Typography.Text type="secondary">
                调整运行模式、连接节奏及用户身份。
              </Typography.Text>
            </div>
            <div className="form-group">
              <div className="form-group-heading">
                <h3>运行参数</h3>
                <Tag>Go SDK 2.6.6</Tag>
              </div>
              <Row gutter={20}>
                <Col span={12}>
                  <Field label="SDK 音频模式">
                    <Select
                      value={config.audioScenario || "chorus"}
                      disabled={locked}
                      onChange={(audioScenario) =>
                        onChange({ engine: "go-sdk", audioScenario })
                      }
                      options={[
                        { value: "standard", label: "标准音频" },
                        { value: "chorus", label: "超低延迟合唱" },
                      ]}
                    />
                  </Field>
                </Col>
                <Col span={12}>
                  <Field label="每进程 Service 布局">
                    <Select
                      value={config.serviceLayout || "single"}
                      disabled={locked}
                      onChange={(serviceLayout) =>
                        onChange({ engine: "go-sdk", serviceLayout })
                      }
                      options={[
                        {
                          value: "single",
                          label: "1 个 Service · 多个 Connection",
                        },
                        {
                          value: "multi",
                          label: "多个 Service（当前 SDK 不支持）",
                          disabled: true,
                        },
                      ]}
                    />
                  </Field>
                </Col>
                <Col span={12}>
                  <Field
                    label="入频道超时（秒）"
                    error={outOfRange(config.readyTimeoutSec, 10, 3600)}
                  >
                    <NumericInput
                      min={10}
                      max={3600}
                      disabled={locked}
                      value={config.readyTimeoutSec}
                      onChange={(event) =>
                        onChange({ readyTimeoutSec: +event.target.value })
                      }
                    />
                  </Field>
                </Col>
                <Col span={12}>
                  <Field
                    label="进程启动间隔（毫秒）"
                    error={outOfRange(config.launchIntervalMs, 0, 10000)}
                  >
                    <NumericInput
                      min={0}
                      max={10000}
                      disabled={locked}
                      value={config.launchIntervalMs}
                      onChange={(event) =>
                        onChange({
                          launchIntervalMs: +event.target.value,
                        })
                      }
                    />
                  </Field>
                </Col>
              </Row>
              <Typography.Text type="secondary" className="small-text">
                接收端将音频解码为单声道 16 kHz PCM；合唱模式会增加发包与调度频率。
              </Typography.Text>
            </div>
            <div className="form-group">
              <div className="form-group-heading">
                <h3>传输选项</h3>
                <Typography.Text type="secondary">
                  按目标环境需要填写
                </Typography.Text>
              </div>
              <Row gutter={20}>
                <Col span={6}>
                  <Field label="AUT">
                    <Select
                      disabled={locked}
                      value={config.useAut ? "1" : "0"}
                      onChange={(value) =>
                        onChange({ useAut: value === "1" })
                      }
                      options={[
                        { value: "0", label: "关闭" },
                        { value: "1", label: "开启" },
                      ]}
                    />
                  </Field>
                </Col>
                <Col span={10}>
                  <Field label="VOS IP（可选）">
                    <Input
                      disabled={locked}
                      value={config.vosIp}
                      onChange={(event) =>
                        onChange({ vosIp: event.target.value })
                      }
                    />
                  </Field>
                </Col>
                <Col span={8}>
                  <Field label="VOS 端口（可选）">
                    <NumericInput
                      min={1}
                      max={65535}
                      disabled={locked}
                      value={config.vosPort || ""}
                      onChange={(event) =>
                        onChange({ vosPort: +event.target.value })
                      }
                    />
                  </Field>
                </Col>
                <Col span={24}>
                  <div className="form-group-heading">
                    <h3>SDK 日志上传</h3>
                    <Typography.Text type="secondary">可选</Typography.Text>
                  </div>
                  <Row gutter={20}>
                    <Col xs={24} md={12} lg={8}>
                      <Field label="域名" error={logError.startsWith("SDK 日志上传域名") ? logError : undefined}>
                        <Input aria-label="SDK 日志上传域名" allowClear spellCheck={false}
                          disabled={locked} maxLength={253} placeholder="logs.example.com"
                          value={logServer.serverDomain}
                          aria-describedby="sdk-log-upload-help"
                          aria-invalid={logError.startsWith("SDK 日志上传域名")}
                          onBlur={(event) => {
                            const value = event.target.value.trim();
                            if (value !== event.target.value) updateLogServer({ serverDomain: value });
                          }}
                          onChange={(event) => updateLogServer({ serverDomain: event.target.value })} />
                      </Field>
                    </Col>
                    <Col xs={24} md={12} lg={8}>
                      <Field label="路径" error={logError.startsWith("SDK 日志上传路径") ? logError : undefined}>
                        <Input aria-label="SDK 日志上传路径" spellCheck={false}
                          disabled={locked} maxLength={2048} placeholder="/upload"
                          value={logServer.serverPath}
                          aria-invalid={logError.startsWith("SDK 日志上传路径")}
                          onChange={(event) => updateLogServer({ serverPath: event.target.value })} />
                      </Field>
                    </Col>
                    <Col xs={12} md={12} lg={4}>
                      <Field label="端口" error={logError.startsWith("SDK 日志上传端口") ? logError : undefined}>
                        <NumericInput aria-label="SDK 日志上传端口" min={1} max={65535}
                          disabled={locked} value={logServer.serverPort}
                          aria-invalid={logError.startsWith("SDK 日志上传端口")}
                          onChange={(event) => updateLogServer({ serverPort: +event.target.value })} />
                      </Field>
                    </Col>
                    <Col xs={12} md={12} lg={4}>
                      <Field label="HTTPS">
                        <Select aria-label="SDK 日志上传 HTTPS" disabled={locked}
                          value={logServer.serverHttps ? "1" : "0"}
                          onChange={(value) => updateLogServer({ serverHttps: value === "1" })}
                          options={[{ value: "1", label: "开启" }, { value: "0", label: "关闭" }]} />
                      </Field>
                    </Col>
                  </Row>
                  <Typography.Text id="sdk-log-upload-help" type="secondary" className="small-text">
                    清空域名并保存，可关闭向自定义地址上传日志。路径留空时使用 /。
                    <br />
                    任务运行期间无法保存。保存后，配置会立即推送到所有在线节点，离线节点重连后同步。新配置从下一轮压测开始生效。
                  </Typography.Text>
                </Col>
              </Row>
            </div>
          </div>
        )}
      </Card>
      <Card className="scenario-savebar" size="small">
        <div className="scenario-savebar-content">
          <div className="scenario-validation-state" role="status">
            <Badge
              status={checking ? "processing" : ready ? "success" : "warning"}
            />
            <div>
              <strong>
                {checking
                  ? "正在校验配置"
                  : planError
                    ? "配置需要调整"
                    : ready
                      ? dirty
                        ? "配置已通过校验，尚未保存"
                        : "配置已保存"
                      : "正在生成任务计划"}
              </strong>
              <div className="secondary-text small-text">
                {rows.length} 台机器 · {processes} 个进程 ·{" "}
                {connections.toLocaleString("zh-CN")} 个 UID
              </div>
            </div>
            {planError && !checking && (
              <Button type="link" onClick={locateIssue}>
                定位配置问题
              </Button>
            )}
          </div>
          <Space size={20}>
            <Typography.Text type={channelPool?.coveredChannels === config.channels ? "secondary" : "warning"}>
              频道覆盖 {channelPool?.coveredChannels || 0}/{config.channels}
            </Typography.Text>
            <Button
              type={dirty ? "primary" : "default"}
              className={`scenario-save-button${dirty ? " is-dirty" : ""}`}
              aria-label={dirty ? "保存配置，有未保存修改" : "保存配置"}
              icon={<Icon name="check" />}
              loading={saving}
              disabled={locked || !dirty || !ready}
              onClick={onSave}
            >
              保存配置
            </Button>
          </Space>
        </div>
      </Card>
    </Form>
  );
}
