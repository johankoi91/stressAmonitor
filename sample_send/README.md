# 原生 RTC 压测

在 Linux amd64 上进入本目录运行。预先设置目标环境的 `RTC_TOKEN`、`RTC_AP` 和 `RTC_AP_CERT`。下面的示例在频道 `rtc-test` 以 UID 10001 发布随附的音频和 180p 视频，主循环持续 30 秒。

```sh
LD_LIBRARY_PATH="$PWD${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}" ./sample_send_h264_pcm \
  --token="${RTC_TOKEN:?}" --ap="${RTC_AP:?}" --ap_cert="${RTC_AP_CERT:?}" \
  -c rtc-test -R 0 --uid=10001 --audio-input=zxkgf.wav --video-input=ceshi_180p.h264 \
  --video-rate=15 --mute-audio=0 --mute-video=0 --hold=30000
```

同一进程内可用 `-O` 分隔多条连接，每条连接分别填写频道、UID、环境及媒体参数。多机调度使用[压测控制台](../console/README.md)。

在本目录运行 `docker build --platform linux/amd64 -t rtc-stress:native .` 构建镜像。容器运行时，将上例中的 `LD_LIBRARY_PATH=... ./sample_send_h264_pcm` 替换为 `docker run --rm --platform linux/amd64 rtc-stress:native`，后面的参数相同。
