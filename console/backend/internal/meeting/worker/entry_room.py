#!/usr/bin/env python3
"""以参会者身份入会，房间不存在时自动建房，再上报用户在线。"""

import argparse
import json
import re
import sys
import time
from contextlib import contextmanager
from threading import local
from http.client import HTTPConnection, HTTPSConnection, HTTPException
from urllib.error import HTTPError
from urllib.parse import quote, urlsplit
from urllib.request import Request, getproxies, proxy_bypass, urlopen


DEFAULT_HOST = "https://api-solutions-private.agoralab.co"
PRIVATE_APP_ID = "50b7cb2ccd4f46f7936d0e2a52e56d1d"
TEST_APP_ID = "f488493d1886435f963dfb3d95984fd4"
TOKEN_TTL_SECONDS = 24 * 60 * 60
ROOM_NOT_FOUND = 20404100
ROOM_ALREADY_EXISTS = 20409100
CREATE_HOST = "https://api-solutions-test.shengwang.cn"
ROOMS_PATH = "/conference/companys/v1/rooms"
DAY_MS = 24 * 60 * 60 * 1000
ROOM_NUMBER = re.compile(r"[1-9][0-9]{8}")
_worker_session = local()




@contextmanager
def batch_connection(host, before_http=None):
    previous = getattr(_worker_session, "pace", None)
    _worker_session.pace = before_http
    try:
        with _connection(host):
            yield
    finally:
        _worker_session.pace = previous


@contextmanager
def _connection(host):
    origin = urlsplit(host)
    if getproxies().get(origin.scheme) and not proxy_bypass(origin.netloc):
        yield
        return
    transport = HTTPSConnection if origin.scheme == "https" else HTTPConnection
    conn = transport(origin.hostname, origin.port, timeout=30)
    previous = getattr(_worker_session, "connection", None)
    _worker_session.connection = (origin, conn)
    try:
        yield
    finally:
        _worker_session.connection = previous
        conn.close()


def parse_room_number(value):
    if not ROOM_NUMBER.fullmatch(value):
        raise argparse.ArgumentTypeError("房间号必须是 9 位数字，且首位非零")
    return value


def parse_host(value):
    value = value.strip()
    origin = urlsplit(value if "://" in value else "https://" + value)
    if (origin.scheme not in ("http", "https") or not origin.hostname
            or origin.path not in ("", "/") or origin.query or origin.fragment
            or origin.username is not None or any(ch.isspace() for ch in origin.netloc)):
        raise argparse.ArgumentTypeError("请提供主机名或 HTTP(S) 地址，可带端口")
    try:
        origin.port
    except ValueError as err:
        raise argparse.ArgumentTypeError("端口格式无效") from err
    return f"{origin.scheme}://{origin.netloc}"


def build_payload(room_uuid, room_name, user_name, creator_uuid):
    start_ms = int(time.time() * 1000)
    payload = {
        "roomName": room_uuid if room_name is None else room_name,
        "startTime": start_ms,
        "endTime": start_ms + DAY_MS,
        "sceneType": 11,
        "widgets": {},
        "aimm": {"state": 0},
        "security": {
            "waitingRoom": {"enable": 0},
            "joinWithMuteAudio": {"enable": 0},
            "joinWithCloseVideo": {"enable": 0},
            "joinBeforeHost": {"enable": 1},
        },
        "setting": {
            "ability": {
                "live": 1,
                "interpreter": 1,
                "recording": 1,
                "clientRecording": 1,
                "room:detail": 1,
                "caption": 1,
                "transcribe": 1,
                "setting:virtualBackground": 1,
                "setting:beautyMode": 1,
            },
            "streamLimit": {},
        },
        "version": "3.11.0",
    }
    if room_uuid is not None:
        payload["roomUuid"] = room_uuid
    if user_name is not None:
        payload["userName"] = user_name
    if creator_uuid is not None:
        payload["creatorUuid"] = creator_uuid
    return payload


class RoomAPIError(RuntimeError):
    def __init__(self, step, status, code, message, trace_id=None):
        parts = [f"{step}失败", f"HTTP {status}"]
        if code is not None:
            parts.append(f"code={code}")
        if trace_id:
            parts.append(f"traceId={trace_id}")
        super().__init__(f"{' '.join(parts)}：{message}")
        self.status = status
        self.code = code


def request_json(step, request):
    pace = getattr(_worker_session, "pace", None)
    if pace:
        pace()
    session = getattr(_worker_session, "connection", None)
    origin = urlsplit(request.full_url)
    conn = session[1] if session and origin[:2] == session[0][:2] else None
    try:
        if conn is None:
            try:
                response = urlopen(request, timeout=30)
            except HTTPError as exc:
                response = exc
        else:
            conn.request(request.get_method(), request.selector, request.data, dict(request.header_items()))
            response = conn.getresponse()
        with response:
            status = response.status
            reason = response.reason
            trace_id = response.headers.get("x-trace-id")
            raw = response.read().decode("utf-8", errors="replace")
    except (OSError, HTTPException, ValueError) as exc:
        if conn is not None:
            conn.close()
        raise RuntimeError(f"{step}请求失败：{exc}") from exc

    try:
        result = json.loads(raw)
    except ValueError:
        raise RoomAPIError(step, status, None, raw.strip()[:1000] or reason or "响应为空", trace_id) from None
    if not isinstance(result, dict):
        raise RoomAPIError(step, status, None, f"响应格式错误：{raw[:1000]}", trace_id)
    if not 200 <= status < 300 or result.get("code") != 0:
        message = result.get("msg") or result.get("message") or result.get("error") or raw[:1000]
        raise RoomAPIError(step, status, result.get("code"), message, result.get("traceId") or trace_id)
    return status, result


def create_room(host, room_uuid, room_name=None, user_name=None, creator_uuid=None):
    payload = build_payload(room_uuid, room_name, user_name, creator_uuid)
    request = Request(
        host + ROOMS_PATH,
        data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
        headers={
            "Content-Type": "application/json",
            "Accept": "application/json",
            "Referer": "https://solutions-apaas.agora.io/",
        },
        method="POST",
    )
    status, result = request_json("建房", request)
    data = result.get("data")
    room_id = data.get("roomId") if isinstance(data, dict) else None
    if not isinstance(room_id, str) or not ROOM_NUMBER.fullmatch(room_id) or (room_uuid and room_id != room_uuid):
        raise RuntimeError(f"建房响应校验失败：预期 {room_uuid or '9 位数字会议号'}，收到 {room_id!r}")
    return status, result


def call(step, url, method, headers=None, payload=None):
    request = Request(url, method=method, headers={"Accept": "application/json", **(headers or {})})
    if payload is not None:
        request.add_header("Content-Type", "application/json")
        request.data = json.dumps(payload, ensure_ascii=False).encode("utf-8")
    _, result = request_json(step, request)
    return result.get("data")


def enter_or_create(host, room_uuid, entry_url, headers, payload):
    try:
        return call("入会", entry_url, "PUT", headers, payload)
    except RoomAPIError as exc:
        if exc.status not in (200, 404) or exc.code != ROOM_NOT_FOUND:
            raise

        print(f"{exc}；尝试自动建房", file=sys.stderr)
    try:
        create_room(host, room_uuid)
    except RoomAPIError as exc:
        # Another participant may have created this room after our first entry.
        if exc.status not in (200, 409) or exc.code != ROOM_ALREADY_EXISTS:
            raise
        print(f"{exc}；重试加入已有房间", file=sys.stderr)
    return call("重新入会", entry_url, "PUT", headers, payload)


def join(args):
    user_uuid = args.user_uuid or f"user-{args.stream_uuid}"
    room = quote(args.room_uuid, safe="")
    user = quote(user_uuid, safe="")
    app = quote(args.app_id or (PRIVATE_APP_ID if args.host == DEFAULT_HOST else TEST_APP_ID), safe="")
    token_url = f"{args.host}/conference/companys/v1/apaas/room/{room}/user/{user}/role/2/token"
    ticket = call("获取参会者 token", f"{token_url}?expire={TOKEN_TTL_SECONDS}", "GET")
    if not isinstance(ticket, dict) or not ticket.get("token"):
        raise RuntimeError("签发响应缺少参会者 token")
    token = ticket["token"]
    headers = {"Authorization": f'agora token="{token}"', "X-Agora_token": token, "X-Agora-Uid": user_uuid}
    name = args.user_name or f"用户-{args.stream_uuid}"
    stream = {
        "streamName": "default", "audioSourceType": 1, "videoSourceType": 1,
        "audioSourceState": args.audio_state, "audioState": args.audio_state,
        "videoSourceState": args.video_state, "videoState": args.video_state,
    }
    payload = {
        "role": "participant", "userName": name, "streamUuid": args.stream_uuid,
        "streams": [stream], "platform": 1, "version": "3.11.0",
    }
    entry_url = f"{args.host}/cn/conference/apps/{app}/v1/rooms/{room}/users/{user}/entry"
    data = enter_or_create(args.host, args.room_uuid, entry_url, headers, payload)
    if not isinstance(data, dict):
        raise RuntimeError("入会响应缺少 data")
    local = data.get("localUser") or {}
    actual_id = str(local.get("streamUuid", ""))
    if local.get("userUuid") != user_uuid or actual_id != args.stream_uuid:
        raise RuntimeError(f"入会返回 userUuid={local.get('userUuid')}、streamUuid={actual_id}，与请求不符")
    actual_room = ((data.get("room") or {}).get("roomInfo") or {}).get("roomUuid")
    if not actual_room:
        raise RuntimeError("入会响应缺少实际房间号，无法上报在线")
    if local.get("userToken"):
        headers["token"] = local["userToken"]
    online_url = f"{args.host}/cn/scene/apps/{app}/v1/rooms/{quote(actual_room, safe='')}/users/{user}/states/1"
    call("上报在线", online_url, "PUT", headers)
    main_stream = next((s for s in local.get("streams") or [] if str(s.get("streamUuid")) == actual_id), {})
    return {
        "roomUuid": actual_room, "userUuid": user_uuid, "userName": local.get("userName"),
        "streamUuid": actual_id, "online": True,
        **{key: main_stream.get(key) for key in ("audioState", "videoState", "audioSourceState", "videoSourceState")},
    }


def create_main(argv):
    parser = argparse.ArgumentParser(prog="entry_room.py create", description="创建一个 24 小时会议")
    parser.add_argument("--host", type=parse_host, default=CREATE_HOST,
                        help="服务地址，省略协议时使用 HTTPS（默认 %(default)s）")
    parser.add_argument("--room-uuid", type=parse_room_number, help="9 位数字会议号，首位非零")
    parser.add_argument("--room-name", help="会议名称，默认使用指定的会议号")
    parser.add_argument("--user-name", help="请求中的 userName")
    parser.add_argument("--creator-uuid", help="请求中的 creatorUuid")
    args = parser.parse_args(argv)
    if args.room_uuid is None and not args.room_name:
        parser.error("请指定 --room-uuid 或 --room-name")

    status, result = create_room(args.host, args.room_uuid, args.room_name, args.user_name, args.creator_uuid)
    print(f"HTTP {status}", json.dumps(result, ensure_ascii=False))


def join_main():
    parser = argparse.ArgumentParser(description=__doc__, epilog="仅建房的用法见 entry_room.py create --help")
    parser.add_argument("--host", type=parse_host, default=DEFAULT_HOST, help="服务地址，默认 %(default)s")
    parser.add_argument("--app-id", "--appId", help="指定该 host 签发 token 使用的 App ID")
    parser.add_argument("--room-uuid", type=parse_room_number, required=True, help="9 位数字会议号，首位非零")
    parser.add_argument("--user-uuid", help="默认使用 user-<流ID>")
    parser.add_argument("--user-name", help="参会者显示名，默认使用 用户-<流ID>")
    parser.add_argument("--stream-uuid", required=True, help="自定义数字主流 ID")
    parser.add_argument("--audio-state", type=int, choices=(0, 1), default=1, help="0 关闭，1 开启")
    parser.add_argument("--video-state", type=int, choices=(0, 1), default=1, help="0 关闭，1 开启")
    args = parser.parse_args()
    value = args.stream_uuid
    if (not re.fullmatch(r"[0-9]+", value) or not value.isdecimal() or len(value) > 10 or value.startswith("0")
            or not 1000 <= int(value) <= 4294967295):
        parser.error("--stream-uuid 应为 1000 至 4294967295 之间的十进制数字字符串")
    print(json.dumps(join(args), ensure_ascii=False))


def main():
    try:
        if sys.argv[1:2] == ["create"]:
            create_main(sys.argv[2:])
        else:
            join_main()
    except RuntimeError as exc:
        print(exc, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
