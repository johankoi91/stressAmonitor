// Command meeting-connect serves the in-memory meeting queue or performs a single room operation.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"rtcstress/internal/meeting/worker"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string) error {
	mode := "serve"
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		mode = args[0]
		args = args[1:]
	}
	f := flag.NewFlagSet(mode, flag.ContinueOnError)
	host := f.String("host", "", "会议服务地址")
	app := f.String("app-id", "", "App ID")
	f.StringVar(app, "appId", "", "App ID")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if mode == "simulate" {
		room := f.String("room-number", "", "9 位起始会议号")
		scale := f.String("scale", "1x2", "1x2 或 200x5")
		if err := f.Parse(args); err != nil {
			return err
		}
		rooms, people := 1, 2
		switch *scale {
		case "1x2":
		case "200x5":
			rooms, people = 200, 5
		default:
			return errors.New("模拟规模无效")
		}
		event, err := worker.Simulation(rooms, people, *room)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(event)
	}
	if mode == "serve" {
		listen := f.String("listen", "127.0.0.1", "监听地址")
		port := f.Int("port", 8812, "监听端口")

		rtc := f.String("rtc-url", "", "RTC 只读接口地址")
		standalone := f.String("standalone-page", "", "独立页面文件，可配合空 rtc-public-url 使用")
		public := f.String("rtc-public-url", "http://127.0.0.1:8801", "RTC 页面地址")
		if err := f.Parse(args); err != nil {
			return err
		}
		secret := os.Getenv("RTC_WEBHOOK_SECRET")
		if *listen != "localhost" && !net.ParseIP(*listen).IsLoopback() && secret == "" {
			return errors.New("监听局域网需要 RTC_WEBHOOK_SECRET")
		}
		c, err := worker.NewClient(*host, *app, 0)
		if err != nil {
			return err
		}
		s := worker.NewService(c)
		if err = s.ConfigureDefaults(os.Getenv("MEETING_SETTINGS_FILE"), os.Getenv("MEETING_DEFAULTS_FILE")); err != nil {
			return err
		}
		if path := os.Getenv("MEETING_UPGRADE_PIPE"); path != "" {
			if err := s.ImportLegacyPipe(path); err != nil {
				return err
			}
		}
		s.StandalonePage = *standalone
		return s.Serve(ctx, net.JoinHostPort(*listen, strconv.Itoa(*port)), *rtc, *public, secret)
	}
	room := f.String("room-uuid", "", "9 位会议号")
	name := f.String("user-name", "", "用户名")
	var action func(*worker.Client) (any, error)
	switch mode {
	case "create":
		title := f.String("room-name", "", "会议名")
		creator := f.String("creator-uuid", "", "创建者用户标识")
		action = func(c *worker.Client) (any, error) {
			id, err := c.Create(ctx, *room, *title, *name, *creator)
			return map[string]string{"roomId": id}, err
		}
	case "join":
		uid := f.String("stream-uuid", "", "主流 ID")
		user := f.String("user-uuid", "", "用户标识")
		audio := f.Int("audio-state", 1, "麦克风状态")
		video := f.Int("video-state", 1, "摄像头状态")
		action = func(c *worker.Client) (any, error) {
			return c.Join(ctx, worker.Member{Room: *room, UID: *uid, User: *user, Name: *name, Audio: *audio, Video: *video})
		}
	default:
		return errors.New("使用 serve、join、create 或 simulate 子命令")
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	c, err := worker.NewClient(*host, *app, 0)
	if err != nil {
		return err
	}
	v, err := action(c)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(v)
}
