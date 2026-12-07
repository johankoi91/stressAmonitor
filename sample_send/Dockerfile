FROM ubuntu:22.04

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libstdc++6 zlib1g \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /var/log/agora /data/tmp

WORKDIR /home/bbt
ENV LD_LIBRARY_PATH=/home/bbt

COPY sample_send_h264_pcm libagora_rtc_sdk.so libagora-fdkaac.so libaosl.so ./
COPY ceshi_180p.h264 zxkgf.wav ./

ENTRYPOINT ["/home/bbt/sample_send_h264_pcm"]
