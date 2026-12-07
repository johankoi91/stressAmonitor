import {
  useCallback,
  useEffect,
  useRef,
  useState,
  lazy,
  Suspense,
} from "react";
import {
  App as AntApp,
  Alert,
  Badge,
  Breadcrumb,
  Button,
  Card,
  Divider,
  Layout,
  Menu,
  Space,
  Spin,
  Tag,
  Typography,
} from "antd";
import { api, APIError, uploadAudio } from "./api";
import { Icon } from "./components/Icons";
import type { Section } from "./components/ScenarioWorkspace";
const ScenarioWorkspace = lazy(() => import("./components/ScenarioWorkspace"));
const ReportsPage = lazy(() => import("./components/ReportsPage"));
const OverviewPage = lazy(() => import("./components/OverviewPage"));
const MeetingPage = lazy(() => import("./modules/meeting/MeetingPage"));
const MachinesPage = lazy(() => import("./components/MachinesPage"));
import { useHostTelemetry } from "./components/useHostTelemetry";
import { time } from "./format";
import {
  terminal,
  allocationsFor,
  reportTargets,
  nodeLabel,
  type AudioFile,
  type Config,
  type ChannelPool,
  type Host,
  type NodeState,
  type Plan,
  type Settings,
  type Task,
} from "./types";
const StatisticsPage = lazy(() => import("./components/StatisticsPage"));
const ProcessCapacityPage = lazy(() => import("./components/ProcessCapacityPage"));
const TaskDiagnosticsPage = lazy(() => import("./components/TaskDiagnosticsPage"));

const overviewModules: Record<string, string> = {
  "/overview/process-capacity": "worker分配情况",
  "/overview/local-remote-statistics": "Local/RemoteStats",
  "/overview/diagnostics": "任务诊断",
};
const scenarioModules: {section: Section; title: string}[] = [
  {section: "basic", title: "基础配置"},
  {section: "machines", title: "机器与配额"},
  {section: "audio", title: "上传音频素材"},
  {section: "advanced", title: "高级参数"},
];
const machineModules = [
  {path: "/machines/telemetry", section: "telemetry", title: "资源监控"},
  {path: "/machines/registry", section: "registry", title: "节点管理"},
] as const;
const scenarioPath = (section: Section) => `/scenario/${section}`;
const pageFromHash = () => {
  const value = window.location.hash.slice(1);
  if (value === "machines") return "/machines/telemetry";
  if (machineModules.some(item => item.path === value)) return value;
  if (value === "scenario") return scenarioPath("basic");
  if (scenarioModules.some(item => scenarioPath(item.section) === value)) return value;
  if (Object.hasOwn(overviewModules, value)) return value;
  return ["overview", "meeting", "reports"].includes(value)
    ? value
    : "overview";
};
async function indexedDraft(config: Config): Promise<Config> {
  return config.allocationPolicy === "indexed"
    ? config
    : api<Config>("/scenario/indexed-draft", "POST", config);
}
export default function App() {
  const { message } = AntApp.useApp();
  const [loaded, setLoaded] = useState(false);
  const [settings, setSettings] = useState<Settings | null>(null);
  const savedConfig = useRef<Config | null>(null);
  const savedHosts = useRef<Host[]>([]);
  const [page, setPage] = useState(pageFromHash),
    [selected, setSelected] = useState(""),
    [plan, setPlan] = useState<Plan | null>(null),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [busy, setBusy] = useState(""),
    [lastUpdated, setLastUpdated] = useState(""),
    [output, setOutput] = useState("");
  const scenarioModule = scenarioModules.find(item => scenarioPath(item.section) === page);
  const machineModule = machineModules.find(item => item.path === page);
  const [openMenus, setOpenMenus] = useState<string[]>(() => scenarioModule ? ["overview-group", "scenario-group"] : ["overview-group"]);
  useEffect(() => {
    const parent = machineModule ? "machines-group" : scenarioModule ? "scenario-group" : page === "overview" || overviewModules[page] ? "overview-group" : "";
    if (parent) setOpenMenus(current => current.includes(parent) ? current : [...current, parent]);
  }, [page, scenarioModule, machineModule]);
  const navigate = (next: string) => {
    setPage(next);
    window.location.hash = next;
    window.scrollTo({ top: 0 });
  };
  useEffect(() => {
    document.getElementById("main-content")?.focus();
  }, [page]);
  useEffect(() => {
    const onHashChange = () => setPage(pageFromHash());
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);
  const registryRevision = useRef(0);
  const [nodes, setNodes] = useState<NodeState[]>([]);
  const [audioFiles, setAudioFiles] = useState<AudioFile[]>([]);
  const [uploading, setUploading] = useState<string | null>(null),
    [uploadProgress, setUploadProgress] = useState(0);
  const [overviewMode, setOverviewMode] = useState<"configuration" | "task">(
    "configuration",
  );
  const [taskDetails, setTaskDetails] = useState<Record<string, Task>>({});
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState("");
  const [detailRetry, setDetailRetry] = useState(0);
  const taskRequests = useRef(new Map<string, Promise<Task>>());
  const fetchTask = useCallback((id: string) => {
    const existing = taskRequests.current.get(id);
    if (existing) return existing;
    const request = api<Task>(`/tasks/${encodeURIComponent(id)}`)
      .then((task) => {
        setTaskDetails((current) => {
          const latest = Object.values(current)[0];
          return latest && latest.createdAt > task.createdAt
            ? current
            : { [task.id]: task };
        });
        return task;
      })
      .finally(() => taskRequests.current.delete(id));
    taskRequests.current.set(id, request);
    return request;
  }, []);
  const taskDetailsRef = useRef(taskDetails);
  useEffect(() => {
    taskDetailsRef.current = taskDetails;
  }, [taskDetails]);
  const [planPending, setPlanPending] = useState(true);
  const [channelPool, setChannelPool] = useState<ChannelPool | null>(null);
  const [dirty, setDirty] = useState(false),
    [planError, setPlanError] = useState("");
  const load = useCallback(async () => {
    try {
      const value = await api<{
        settings: Settings;
        nodes: NodeState[];
        audio: AudioFile[];
        currentTaskId: string;
      }>("/bootstrap");
      const nodeList = value.nodes,
        audioList = value.audio;
      savedConfig.current = value.settings.config;
      savedHosts.current = value.settings.hosts;
      setSettings({
        ...value.settings,
        config: await indexedDraft(value.settings.config),
      });
      setDirty(value.settings.config.allocationPolicy !== "indexed");
      setAudioFiles(audioList);
      setNodes(nodeList);
      if (value.currentTaskId) {
        setSelected(value.currentTaskId);
        setOverviewMode("task");
      }
      setLoaded(true);
      setLastUpdated(new Date().toISOString());
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);
  useEffect(() => {
    const loading =
      scenarioModule
        ? import("./components/ScenarioWorkspace")
        : machineModule
          ? import("./components/MachinesPage")
          : page === "reports" ? import("./components/ReportsPage")
          : page === "meeting"
            ? import("./modules/meeting/MeetingPage")
            : import("./components/OverviewPage");
    void loading.catch(() => {});
  }, [page]);
  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => {
    if (!loaded) return;
    let active = true;
    let inFlight = false;
    const poll = async () => {
      if (document.hidden || inFlight) return;
      inFlight = true;
      const revision = registryRevision.current;
      try {
        const [nodeList, remoteSettings] = await Promise.all([
          api<NodeState[]>("/nodes"),
          api<{ settings: Settings }>("/settings"),
        ]);
        if (active && revision === registryRevision.current) {
          setNodes(nodeList);
          if (dirty) {
            // Follow registry membership while preserving unsaved form values.
            const reconcile = (hosts: Host[]) => remoteSettings.settings.hosts.map(
              host => hosts.find(draft => draft.id === host.id) ?? host,
            );
            savedHosts.current = reconcile(savedHosts.current);
            setSettings(current => {
              if (!current) return current;
              const hosts = reconcile(current.hosts);
              return hosts.length === current.hosts.length && hosts.every((host, i) => host === current.hosts[i])
                ? current : {...current, hosts};
            });
          } else {
            savedConfig.current = remoteSettings.settings.config;
            savedHosts.current = remoteSettings.settings.hosts;
            const next = {
              ...remoteSettings.settings,
              config: await indexedDraft(remoteSettings.settings.config),
            };
            if (!active || revision !== registryRevision.current) return;
            setSettings((current) =>
              JSON.stringify(current) === JSON.stringify(next) ? current : next,
            );
            if (
              remoteSettings.settings.config.allocationPolicy !== "indexed"
            )
              setDirty(true);
          }
          setLastUpdated(new Date().toISOString());
        }
        const centerTaskId = nodeList.find(
          (node) => node.mode === "local",
        )?.activeTaskId;
        const taskIds = centerTaskId
          ? [centerTaskId]
          : Object.values(taskDetailsRef.current)
              .filter((task) => !terminal(task.state) || task.notification === "发送中")
              .map((task) => task.id);
        const unseen = taskIds.some((id) => !taskDetailsRef.current[id]);
        const updates = (
          await Promise.all(
            taskIds.map((id) =>
              fetchTask(id).catch((error) => {
                if (error instanceof APIError && error.status === 404) {
                  setTaskDetails((current) => (current[id] ? {} : current));
                  setSelected((current) => (current === id ? "" : current));
                  return null;
                }
                throw error;
              }),
            ),
          )
        ).filter((value): value is Task => value !== null);
        const latest = Object.values(taskDetailsRef.current)[0];
        if (
          active &&
          unseen &&
          updates.length &&
          (!latest || updates[0].createdAt >= latest.createdAt)
        ) {
          setSelected(updates[0].id);
          setOverviewMode("task");
        }
      } catch (e) {
        if (active) {
          setError(e instanceof Error ? e.message : String(e));
        }
      } finally {
        inFlight = false;
      }
    };
    // Bootstrap already provided nodes/settings; begin refreshing on the next interval.
    const interval = setInterval(() => void poll(), 2000);
    document.addEventListener("visibilitychange", poll);
    return () => {
      active = false;
      clearInterval(interval);
      document.removeEventListener("visibilitychange", poll);
    };
  }, [loaded, dirty, fetchTask]);
  useEffect(() => {
    if (!settings || !loaded) return;
    setPlanPending(true);
    let active = true;
    const timer = setTimeout(() => {
      const namedIssue = (text: string) => text.replace(/(节点 |与 )([A-Za-z0-9_-]+)/g, (match, prefix, id) =>
        settings.hosts.some(host => host.id === id)
          ? `${prefix === "与 " ? prefix : ""}${nodeLabel(id, settings.hosts)}`
          : match);
      const preview = settings.config.allocationPolicy === "indexed"
        ? api<{ plan: Plan | null; pool: ChannelPool; error: string }>("/scenario/preview", "POST", settings.config)
        : api<Plan>("/plan", "POST", settings.config).then((plan) => ({ plan, pool: null, error: "" }));
      preview.then((result) => {
        if (active) {
          setPlan(result.plan);
          setChannelPool(result.pool ? {...result.pool, issues: result.pool.issues.map(namedIssue)} : null);
          setPlanError(namedIssue(result.error));
          setPlanPending(false);
        }
      }).catch((error) => {
        if (active) {
          setPlan(null);
          setChannelPool(null);
          setPlanError(namedIssue(error instanceof Error ? error.message : String(error)));
          setPlanPending(false);
        }
      });
    }, 250);
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [settings, loaded]);
  const selectedTaskId = selected || undefined;
  const task =
    overviewMode === "task" && selectedTaskId
      ? taskDetails[selectedTaskId]
      : undefined;
  useEffect(() => {
    if (
      overviewMode !== "task" ||
      !selectedTaskId ||
      taskDetails[selectedTaskId]
    ) {
      setDetailLoading(false);
      return;
    }
    let active = true;
    setDetailLoading(true);
    setDetailError("");
    fetchTask(selectedTaskId)
      .catch((error) => {
        if (!active) return;
        if (error instanceof APIError && error.status === 404) {
          setTaskDetails({});
          setSelected("");
          setDetailError("");
        } else
          setDetailError(
            error instanceof Error ? error.message : String(error),
          );
      })
      .finally(() => {
        if (active) setDetailLoading(false);
      });
    return () => {
      active = false;
    };
  }, [overviewMode, selectedTaskId, taskDetails, fetchTask, detailRetry]);
  const activeTask = Object.values(taskDetails).find((t) => !terminal(t.state)),
    locked =
      !!activeTask || nodes.some((node) => !!node.activeTaskId) || !!busy;
  const config = settings?.config;
  const hostsDirty = !!settings && JSON.stringify(settings.hosts) !== JSON.stringify(savedHosts.current);
  const patch = (value: Partial<Config>) => {
    setPlanPending(true);
    setDirty(true);
    setOverviewMode("configuration");
    setSelected("");
    setTaskDetails({});
    setSettings((s) =>
      s
        ? {
            ...s,
            config: {
              ...s.config,
              ...value,
              allocations: value.allocations ?? allocationsFor(s.config),
            },
          }
        : s,
    );
  };
  const updateHost = (index: number, value: Partial<Host>) => {
    setDirty(true);
    setSettings((s) =>
      s
        ? {
            ...s,
            hosts: s.hosts.map((h, i) =>
              i === index ? { ...h, ...value } : h,
            ),
          }
        : s,
    );
  };
  const perform = async (name: string, action: () => Promise<void>) => {
    setBusy(name);
    setError("");
    setNotice("");
    try {
      await action();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  };
  const save = async () => {
    if (!settings) return;
    const result = await api<{
      sync: { version: string; applied: string[]; failed?: Record<string, string> };
    }>("/settings", "PUT", settings);
    const saved = await api<{ settings: Settings }>("/settings");
    savedConfig.current = saved.settings.config;
    savedHosts.current = saved.settings.hosts;
    setSettings(saved.settings);
    const failed = Object.entries(result.sync.failed || {});
    setDirty(failed.length > 0);
    setOverviewMode("configuration");
    setSelected("");
    setTaskDetails({});
    if (failed.length)
      throw new Error(
        `中心配置已保存，部分节点未确认接收：${failed.map(([node, reason]) => `${node}（${reason}）`).join("；")}。请重新保存重试。`,
      );
    return result.sync.applied;
  };
  const start = () =>
    perform("start", async () => {
      const targets = reportTargets(settings?.config);
      if (!targets.length || targets.some(id => !nodes.some(node => node.id === id && node.online))) {
        navigate("reports");
        throw new Error("启动前请在压测报告中选择在线的报告目标机器。");
      }
      await save();
      const value = await api<Task>("/tasks", "POST", settings!.config);
      setTaskDetails({ [value.id]: value });
      setSelected(value.id);
      setOverviewMode("task");
      navigate("overview");
      setNotice("任务已创建，正在检查所选执行机器。");
    });
  const hostAction = (host: Host, action: "check" | "reconnect") =>
    perform(host.id + action, async () => {
      if (action === "check") await save();
      const r = await api<{ message: string }>(
        action === "check"
          ? "/hosts/" + host.id + "/check"
          : "/nodes/" + host.id + "/reconnect",
        "POST",
        {},
      );
      setOutput(r.message);
      setNotice(
        `${host.id} ${action === "reconnect" ? "已请求重新连接并同步任务" : "检查通过"}`,
      );
    });
  const removeNode = (host: Host) => perform(host.id + "delete", async () => {
    if (settings?.config.allocations?.some(row => row.nodeId === host.id)) {
      throw new Error("当前场景分组仍在使用此节点，请先调整分配并保存场景。");
    }
    const { sync } = await api<{sync: {failed?: Record<string, string>}}>(
      "/nodes/" + encodeURIComponent(host.id), "DELETE",
    );
    registryRevision.current++;
    savedHosts.current = savedHosts.current.filter(item => item.id !== host.id);
    setSettings(current => current && {...current, hosts: current.hosts.filter(item => item.id !== host.id)});
    setNodes(current => current.filter(item => item.id !== host.id));
    const failed = Object.keys(sync.failed || {});
    if (failed.length) throw new Error(`节点已删除，${failed.join("、")} 尚未确认配置同步。`);
    setNotice(`已删除离线节点 ${host.name || host.id}。`);
  });
  const refreshNodes = () =>
    void perform("refresh", async () => {
      const [nodeList, files] = await Promise.all([
        api<NodeState[]>("/nodes"),
        api<AudioFile[]>("/audio"),
      ]);
      setNodes(nodeList);
      setAudioFiles(files);
      setNotice("机器与音频列表已更新。");
    });
  const syncAudio = () => void perform("audio-sync", async () => {
    const result = await api<{sync:{applied:string[];failed?:Record<string,string>}}>("/audio/sync", "POST", {});
    setNodes(await api<NodeState[]>("/nodes"));
    const failed=Object.entries(result.sync.failed || {});
    if (failed.length) throw new Error(failed.map(([id,reason])=>`${nodeLabel(id,settings?.hosts || [])}：${reason}`).join("；"));
    setNotice(`素材已同步至 ${result.sync.applied.length} 个在线节点。`);
  });
  const handleUpload = (files: File[]) => void perform("upload", async () => {
    if (!settings || !files.length) return;
    const failures:string[]=[];
    let success=0;
    try {
      for (let i=0;i<files.length;i++) {
        const file=files[i];setUploading(file.name);
        try {
          const saved=await uploadAudio(file,settings.config.sampleRate,settings.config.audioChannels,p=>setUploadProgress(Math.round((i+p/100)*100/files.length)));
          setAudioFiles(list=>[saved,...list.filter(f=>f.id!==saved.id)]);success++;
        } catch(e) { failures.push(`${file.name}：${e instanceof Error ? e.message : String(e)}`); }
      }
      if (success) {
        setUploading("正在同步至全部节点");
        const result=await api<{sync:{applied:string[];failed?:Record<string,string>}}>("/audio/sync","POST",{});
        setNodes(await api<NodeState[]>("/nodes"));
        for (const [id,reason] of Object.entries(result.sync.failed || {})) failures.push(`${nodeLabel(id,settings.hosts)}：${reason}`);
        setNotice(`已上传 ${success} 份素材，同步至 ${result.sync.applied.length} 个在线节点。`);
      }
      if (failures.length) throw new Error(failures.join("；"));
    } finally {setUploading(null);setUploadProgress(0);}
  });
  const [telemetryMinutes, setTelemetryMinutes] = useState(15);
  const telemetry = useHostTelemetry(
    loaded &&
      (machineModule?.section === "telemetry" ||
        (page === "overview" && !!task && !terminal(task.state))),
    machineModule?.section === "telemetry" && telemetryMinutes > 60 ? 300 : 5,
  );
  useEffect(() => {
    if (notice)
      void message.success({
        content: notice,
        key: "action-feedback",
        duration: 4,
      });
  }, [notice, message]);
  const saveSettings = () =>
    void perform("save", async () => {
      const applied = await save();
      setNotice(`配置已保存，已同步至节点 ${(applied || []).join("、")}。`);
    });
  const saveNodeSettings = () => void perform("save", async () => {
    if (!settings) return;
    const response = await api<{sync:{applied:string[];failed?:Record<string,string>}}>("/settings", "PUT", {
      config: savedConfig.current || settings.config,
      hosts: settings.hosts,
    });
    const stored = await api<{settings:Settings}>("/settings");
    savedConfig.current = stored.settings.config;
    const failures = Object.keys(response.sync.failed || {});
    if (!failures.length) savedHosts.current = stored.settings.hosts;
    setSettings(current => current ? {...current, hosts: stored.settings.hosts} : stored.settings);
    setDirty(failures.length > 0 || JSON.stringify(settings.config) !== JSON.stringify(stored.settings.config));
    if (failures.length) throw new Error(`节点名称已保存，${failures.join("、")} 尚未确认同步，请重试。`);
    setNotice(`节点配置已保存，已同步至 ${response.sync.applied.join("、")}。`);
  });
  if (!loaded || !settings || !config)
    return (
      <div className="loading-screen">
        <Card>
          <Space orientation="vertical" align="center" size={20}>
            <Spin size="large" />
            <Typography.Title level={4}>
              正在连接 RTC 压测控制台
            </Typography.Title>
            <Typography.Text type="secondary">
              读取场景、执行节点与音频资源
            </Typography.Text>
            {error && (
              <Alert
                type="error"
                title={error}
                action={<Button onClick={() => void load()}>重新连接</Button>}
              />
            )}
          </Space>
        </Card>
      </div>
    );
  const online = nodes.filter((node) => node.online).length;
  const pageTitle = machineModule?.title ?? overviewModules[page] ?? (
    page === "overview"
      ? "开始压测"
      : scenarioModule
        ? scenarioModule.title
        : page === "reports" ? "压测报告" : page === "meeting" ? "会议入会" : "执行机器");
  return (
    <Layout className="console-shell">
      <a
        className="skip-link"
        href="#main-content"
        onClick={(event) => {
          event.preventDefault();
          document.getElementById("main-content")?.focus();
        }}
      >
        跳转到主要内容
      </a>
      <Layout.Sider width={216} className="console-sidebar">
        <a
          className="console-brand"
          href="#overview"
          onClick={() => navigate("overview")}
        >
          <span className="console-brand-icon">
            <Icon name="audio" size={23} />
          </span>
          <div>
            <strong>RTC STRESS</strong>
            <span>音频压测控制台</span>
          </div>
        </a>
        <div className="sidebar-section-label">工作空间</div>
        <Menu
          theme="dark"
          mode="inline"
          openKeys={openMenus}
          onOpenChange={setOpenMenus}
          selectedKeys={[page]}
          onClick={({ key, domEvent }) => {
            if ("ctrlKey" in domEvent && (domEvent.ctrlKey || domEvent.metaKey || domEvent.shiftKey || domEvent.altKey)) return;
            navigate(key);
          }}
          items={[
            {
              key: "overview-group",
              icon: <Icon name="grid" />,
              label: "任务总览",
              children: [
                { key: "overview", label: <a href="#overview">开始压测</a> },
                ...Object.entries(overviewModules).map(([key, title]) => ({
                  key, label: <a href={`#${key}`}>{title}</a>
                }))
              ]
            },
            {
              key: "scenario-group", icon: <Icon name="tune" />,
              label: "场景配置",
              children: scenarioModules.map(({section, title}) => ({
                key: scenarioPath(section), label: <a href={`#${scenarioPath(section)}`}>{title}</a>
              }))
            },
            {
              key: "machines-group",
              icon: <Icon name="server" />,
              label: (
                <span className="menu-machine-label">
                  执行机器
                  <Badge count={nodes.length} showZero color="#314c70" />
                </span>
              ),
              children: machineModules.map(({path, title}) => ({
                key: path, label: <a href={`#${path}`}>{title}</a>
              }))
            },
            { key: "reports", icon: <Icon name="clock" />, label: "压测报告" },
            { key: "meeting", icon: <Icon name="team" />, label: "会议入会" },
          ]}
        />
        <div className="sidebar-footer">
          <Badge
            status={online === nodes.length ? "success" : "warning"}
            text={`执行节点 ${online} / ${nodes.length} 在线`}
          />
        </div>
      </Layout.Sider>
      <Layout className="console-main">
        <Layout.Header className="console-topbar">
          <Breadcrumb items={[{ title: "RTC 控制台" }, ...(page === "overview" || overviewModules[page] ? [{title:<a href="#overview">任务总览</a>}] : scenarioModule ? [{title:<a href="#/scenario/basic">场景配置</a>}] : machineModule ? [{title:"执行机器"}] : []), { title: pageTitle }]} />
          <Space size={16}>
            <Badge
              status={online === nodes.length ? "success" : "warning"}
              text={`${online} 个节点在线`}
            />
            <Divider orientation="vertical" />
            <Typography.Text type="secondary" className="small-text">
              {time(lastUpdated)}
            </Typography.Text>
          </Space>
        </Layout.Header>
        <main id="main-content" tabIndex={-1} className="console-content">
          {page !== "meeting" && (
            <div className="page-heading">
              <div>
                <Typography.Title level={1}>{pageTitle}</Typography.Title>
              </div>
              <Space>
                {dirty && !scenarioModule && !machineModule && (
                  <Tag color="warning">有未保存修改</Tag>
                )}
                {page === "overview" ? (
                  <>
                    <Button
                      icon={<Icon name="tune" />}
                      onClick={() => navigate(scenarioPath("basic"))}
                    >
                      编辑场景
                    </Button>
                    <Button
                      type="primary"
                      icon={<Icon name="play" />}
                      loading={busy === "start"}
                      disabled={
                        locked ||
                        planPending ||
                        !plan ||
                        allocationsFor(config).some(
                          (row) =>
                            !nodes.find((node) => node.id === row.nodeId)
                              ?.online,
                        )
                      }
                      onClick={() => void start()}
                    >
                      启动任务
                    </Button>
                  </>
                ) : scenarioModule ? (
                  <Button
                    icon={<Icon name="arrow" />}
                    onClick={() => navigate("overview")}
                  >
                    返回任务总览
                  </Button>
                ) : null}
              </Space>
            </div>
          )}
          {machineModule?.section === "registry" && hostsDirty && (
            <Tag color="warning">有未保存修改</Tag>
          )}
          {error && (
            <Alert
              className="global-alert"
              type="error"
              title={error}
              showIcon
              closable={{ onClose: () => setError("") }}
            />
          )}
          <Suspense
            fallback={
              <Card className="page-loading">
                <Spin /> 正在加载页面…
              </Card>
            }
          >
            {overviewModules[page] && detailLoading && <Spin/>}
            {overviewModules[page] && detailError && <Alert type="error" showIcon title={detailError}
              action={<Button onClick={() => setDetailRetry(v=>v+1)}>重试</Button>}/>}
            {!detailLoading && !detailError && <>
              {page === "/overview/local-remote-statistics" && <StatisticsPage task={activeTask}/>}
              {page === "/overview/process-capacity" && <ProcessCapacityPage
                plan={plan} task={task} hosts={settings.hosts} nodes={nodes}/>}
              {page === "/overview/diagnostics" && <TaskDiagnosticsPage key={task?.id || "empty"} task={task}/>}
            </>}
            {page === "reports" && <ReportsPage
              taskState={task?.state} nodes={nodes} hosts={settings.hosts} targets={reportTargets(config)}
              locked={locked} dirty={dirty && !planPending && !!plan && !planError} saving={busy === "save"}
              onTargetsChange={reportNodeIds => patch({reportNodeIds, reportNodeId: undefined})}
              onSave={saveSettings}
            />}
            {page === "meeting" && <MeetingPage />}
            {page === "overview" && (
              <OverviewPage
                config={task?.config || config}
                plan={plan}
                task={task}
                telemetry={telemetry}
                taskLoading={detailLoading}
                taskError={detailError}
                onRetryTask={() => setDetailRetry((value) => value + 1)}
                nodes={nodes}
                hosts={settings.hosts}
                planError={planError}
                dirty={dirty}
                busy={busy}
                onStop={() => {
                  if (task)
                    void perform("stop", async () => {
                      await api(`/tasks/${task.id}/stop`, "POST", {});
                      setNotice("已请求停止本任务。");
                    });
                }}
                onEdit={() => navigate(scenarioPath("basic"))}
                onMachines={() => navigate("/machines/telemetry")}
              />
            )}
            {scenarioModule && (
              <ScenarioWorkspace
                section={scenarioModule.section}
                onSectionChange={section => navigate(scenarioPath(section))}
                config={config}
                channelPool={channelPool}
                hosts={settings.hosts}
                nodes={nodes}
                audioFiles={audioFiles}
                plan={plan}
                planError={planError}
                checking={planPending}
                locked={locked}
                dirty={dirty}
                saving={busy === "save"}
                onChange={patch}
                onSave={saveSettings}
                onUpload={handleUpload}
                onSyncAudio={syncAudio}
                uploading={uploading}
                progress={uploadProgress}
              />
            )}
            {machineModule && (
              <MachinesPage key={machineModule.section} section={machineModule.section}
                task={Object.values(taskDetails).find(item => item.state === "running")}
                hosts={settings.hosts}
                nodes={nodes}
                telemetry={telemetry}
                minutes={telemetryMinutes}
                onMinutesChange={setTelemetryMinutes}
                busy={busy}
                locked={locked}
                dirty={hostsDirty}
                output={output}
                onUpdate={updateHost}
                onCheck={(host) => void hostAction(host, "check")}
                onRemove={removeNode}
                onReconnect={(host) => void hostAction(host, "reconnect")}
                onSave={saveNodeSettings}
                onRefresh={refreshNodes}
              />
            )}
          </Suspense>
        </main>
      </Layout>
    </Layout>
  );
}
