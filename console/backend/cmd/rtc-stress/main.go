package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"rtcstress/internal/agent"
	"rtcstress/internal/control"
	"rtcstress/internal/meeting"
	meetingworker "rtcstress/internal/meeting/worker"
	"rtcstress/internal/monitor"
	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	mode := "serve"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	switch mode {
	case "version":
		fmt.Println("rtc-stress-console " + wire.Version)
		return nil
	case "worker":
		return worker.Serve(ctx, os.Stdin, os.Stdout)
	case "check":
		var req worker.Request
		if err := json.NewDecoder(io.LimitReader(os.Stdin, 8<<20)).Decode(&req); err != nil {
			return err
		}
		if err := worker.Check(req); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": true, "time": time.Now().UTC()})
	case "serve":
		args := []string{}
		if len(os.Args) > 2 {
			args = os.Args[2:]
		}
		return serve(ctx, args)
	case "agent":
		flags := flag.NewFlagSet("agent", flag.ContinueOnError)
		path := flags.String("config", "/etc/rtc-stress-agent.json", "节点配置文件")
		if err := flags.Parse(os.Args[2:]); err != nil {
			return err
		}
		options, err := agent.LoadOptions(*path)
		if err != nil {
			return err
		}
		stopNetdata := monitor.Supervise(ctx)
		defer stopNetdata()
		return agent.Run(ctx, options)
	default:
		return fmt.Errorf("未知命令 %s；使用 serve、agent、worker、check 或 version", mode)
	}
}

func serve(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	listen := flags.String("listen", "127.0.0.1:8801", "HTTP 监听地址")
	dataDir := flags.String("data-dir", ".local", "私有配置与任务数据目录")
	frontend := flags.String("frontend", "../frontend/dist", "独立 React 构建目录")
	defaultsDir := flags.String("defaults-dir", "/opt/rtc-stress-console/defaults", "首次部署的默认配置与音源目录")
	nodeGrace := flags.Int("node-grace", 45, "节点断线重连宽限秒数")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := os.MkdirAll(*dataDir, 0700); err != nil {
		return err
	}
	hub, err := control.OpenHub(filepath.Join(*dataDir, "node-addresses.json"), time.Duration(*nodeGrace)*time.Second, os.Getenv("NODE_ADDRESS"))
	if err != nil {
		return err
	}
	history, err := monitor.OpenStore(filepath.Join(*dataDir, "telemetry.json"))
	if err != nil {
		return err
	}
	hub.Telemetry = history
	defer func() {
		hub.Close()
		if err := history.Save(); err != nil {
			log.Printf("保存监控历史失败: %v", err)
		}
	}()
	stopNetdata := monitor.Supervise(ctx)
	defer stopNetdata()
	metricsCtx, stopMetrics := context.WithCancel(ctx)
	defer stopMetrics()
	go monitor.RunProcessCPU(metricsCtx, func(sample monitor.ProcessSnapshot) { hub.Processes.Add("A", sample) })
	go monitor.NewCollector("").Run(metricsCtx, func(sample monitor.Sample) { hub.Telemetry.Add("A", sample) })
	transport := &control.ClusterTransport{Hub: hub}
	manager, err := control.NewManager(*dataDir, transport, *defaultsDir)
	if err != nil {
		return err
	}
	defer manager.Close()
	_, port, err := net.SplitHostPort(*listen)
	if err != nil {
		return err
	}
	rtcURL := "http://127.0.0.1:" + port
	client, err := meetingworker.NewClient(meetingworker.DefaultHost, meetingworker.DefaultApp, 0)
	if err != nil {
		return err
	}
	meetingService := meetingworker.NewService(client)
	meetingDefaults := os.Getenv("MEETING_DEFAULTS_FILE")
	if meetingDefaults == "" {
		path := filepath.Join(*defaultsDir, "meeting-settings.json")
		if _, err := os.Stat(path); err == nil {
			meetingDefaults = path
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	meetingSettings := os.Getenv("MEETING_SETTINGS_FILE")
	if meetingSettings == "" {
		meetingSettings = filepath.Join(*dataDir, "meeting", "settings.json")
	}
	if err := meetingService.ConfigureDefaults(meetingSettings, meetingDefaults); err != nil {
		return fmt.Errorf("初始化会议配置: %w", err)
	}
	// Move the old same-host worker notification address to the shared listener.
	settings, _ := manager.Settings()
	if address := settings.Config.NotifyAddress; address != nil && *address != rtcURL && (*address == "http://127.0.0.1:8812" || *address == "127.0.0.1:8812" || *address == "http://localhost:8812" || *address == "localhost:8812" || *address == "http://127.0.0.1:8801") {
		settings.Config.NotifyAddress = &rtcURL
		if err := manager.Update(settings); err != nil {
			return err
		}
	}
	if err := manager.ConfigureNotifications(ctx, rtcURL, os.Getenv("RTC_NOTIFY_ALLOWED_ORIGINS"), os.Getenv("RTC_WEBHOOK_SECRET")); err != nil {
		return err
	}
	stopMeeting := meetingService.Start(ctx, *listen, rtcURL, os.Getenv("RTC_PUBLIC_URL"))
	defer stopMeeting()
	meetingModule := meeting.NewLocal(meetingService.Handler(os.Getenv("RTC_PUBLIC_URL"), os.Getenv("RTC_WEBHOOK_SECRET")))
	handler := (&control.HTTP{Manager: manager, FrontendDir: *frontend, Hub: hub, Meeting: meetingModule}).Handler()
	server := control.Server(handler, *listen)
	go func() {
		<-ctx.Done()
		manager.Close()
		wait, cancelWait := context.WithTimeout(context.Background(), time.Duration(*nodeGrace+15)*time.Second)
		_ = manager.Wait(wait)
		cancelWait()
		hub.Close()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("RTC 压测控制台 http://%s，协议版本=%s 数据目录=%q", *listen, wire.Version, *dataDir)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
