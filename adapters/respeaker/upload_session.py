"""Publish a verified Clip sync archive to the Recorder workspace."""

import argparse
from datetime import datetime, timedelta, timezone
from hashlib import sha256
import http.client
import json
from pathlib import Path
import tempfile
from time import sleep
from urllib.parse import urlsplit

from import_session import MAX_WAV_SECONDS, archive_fingerprint, clip_part_title, json_bytes, upload_fingerprint, write_session_bundle
from source import ReSpeakerSource

MAX_RECORDED_AT_MS = 253_402_300_799_999


class RecorderError(ValueError):
    def __init__(self, status, response):
        self.status = status
        self.code = response.get("code")
        self.params = response.get("params")
        super().__init__(f"工作台请求失败（HTTP {status}），请核对会话、账号或场合后重试。")


class Recorder:
    def __init__(self, origin):
        url = urlsplit(origin)
        if not url.hostname or url.username is not None or url.password is not None or url.path not in ("", "/") or url.query or url.fragment:
            raise ValueError("工作台地址须为 HTTP 或 HTTPS 根地址。")
        port = url.port
        if url.scheme == "https":
            self.connection = lambda: http.client.HTTPSConnection(url.hostname, port, timeout=45)
        elif url.scheme == "http" and url.hostname in {"127.0.0.1", "::1"}:
            self.connection = lambda: http.client.HTTPConnection(url.hostname, port, timeout=45)
        else:
            raise ValueError("远程工作台需要 HTTPS，本机 HTTP 请使用回环地址。")
        self.headers = {"X-Domainry-Product-Surface": "business_workspace"}

    def login(self, credential):
        account = json.loads(credential.read_bytes())
        if not isinstance(account, dict) or not all(isinstance(account.get(key), str) and account[key]
                                                      for key in ("login_id", "initial_password")):
            raise ValueError("工作台凭据文件缺少账号或密码。")
        result = self.request("POST", "/api/auth/login",
                              json_bytes({"login": account["login_id"], "password": account["initial_password"]}),
                              expected=200)
        if result.get("must_change_password"):
            raise ValueError("请先在工作台完成首次登录密码变更。")
        if not all(isinstance(result.get(key), str) and result[key] for key in ("access_token", "tenant_id")):
            raise ValueError("工作台没有返回可用的登录会话。")
        self.headers.update({"Authorization": "Bearer " + result["access_token"], "X-Tenant-ID": result["tenant_id"]})

    def request(self, method, path, body=None, *, expected=200, headers=None, resume=False):
        delays = (0, 0.5, 1.0) if resume else (0,)
        # A failed connection can occur after Recorder has processed the
        # request. Resume only requests bound to the same upload and content.
        for delay in delays:
            if delay:
                sleep(delay)
            connection = self.connection()
            try:
                connection.request(method, path, body,
                                   self.headers | {"Content-Type": "application/json"} | (headers or {}))
                with connection.getresponse() as response:
                    status = response.status
                    data = response.read(262145)
            except (OSError, http.client.HTTPException):
                if delay == delays[-1]:
                    raise OSError("无法连到工作台。再次运行会复用已上传的分段。") from None
                continue
            finally:
                connection.close()
            if len(data) > 262144:
                raise ValueError("工作台回执过长。")
            try:
                payload = json.loads(data)
            except (ValueError, UnicodeError):
                payload = None
            if status != expected:
                raise RecorderError(status, payload if isinstance(payload, dict) else {})
            if not isinstance(payload, dict):
                raise ValueError("工作台回执格式无效。")
            return payload


def archived_source(source):
    clip = ReSpeakerSource(source)
    fingerprint = archive_fingerprint(clip)
    if fingerprint is None:
        raise ValueError("请选择包含设备来源和分段校验信息的 Clip 同步存档。")
    return clip, fingerprint


def read_chunk(wav, index, chunk_bytes):
    wav.seek(index * chunk_bytes)
    return wav.read(chunk_bytes)


def send_part(recorder, upload, path, chunk_bytes, metadata):
    endpoint = f"/api/recording-uploads/{upload}"
    with path.open("rb") as wav:
        size = path.stat().st_size
        hashes = [sha256(data).hexdigest() for data in iter(lambda: wav.read(chunk_bytes), b"")]
        fingerprint = upload_fingerprint(size, chunk_bytes, hashes)
        progress = recorder.request("GET", endpoint, resume=True)
        if progress.get("upload_id") != upload:
            raise ValueError("已有上传的编号或文件大小与 Clip 分段不符。")
        received = set()
        chunks = progress.get("chunks", [])
        if not isinstance(chunks, list) or progress.get("file_bytes") != (size if chunks else 0):
            raise ValueError("Clip 上传进度回执无效。")
        for receipt in chunks:
            index = receipt.get("sequence") if isinstance(receipt, dict) else None
            if (type(index) is not int or not 0 <= index < len(hashes) or index in received
                    or receipt.get("file_bytes") != size or receipt.get("sha256") != hashes[index]):
                raise ValueError("工作台已收到不同的 Clip 内容，原有录音已保留。")
            received.add(index)
        received_bytes = sum(min(chunk_bytes, size - index * chunk_bytes) for index in received)
        if progress.get("received_bytes") != received_bytes:
            raise ValueError("Clip 上传进度的字节数无法核对。")

        def send_chunk(index):
            checksum = hashes[index]
            receipt = recorder.request("PUT", f"{endpoint}/chunks/{index}", read_chunk(wav, index, chunk_bytes),
                                       headers={"Content-Type": "application/octet-stream", "X-Audio-File-Bytes": str(size),
                                                "X-Audio-SHA256": checksum}, resume=True)
            if (receipt.get("upload_id"), receipt.get("sequence"), receipt.get("file_bytes"), receipt.get("sha256")) != (upload, index, size, checksum):
                raise ValueError("Clip 分段的保存回执无法核对。")

        for index in range(len(hashes)):
            if index not in received:
                send_chunk(index)

        submitted = json_bytes({**metadata, "file_bytes": size})

        def complete():
            return recorder.request("POST", f"{endpoint}/complete", submitted, expected=201, resume=True)

        try:
            receipt = complete()
        except RecorderError as exc:
            sequences = exc.params.get("sequences") if isinstance(exc.params, dict) else None
            if exc.status != 422 or exc.code != "recorder.file_upload_checksum_invalid" or not isinstance(sequences, str):
                raise
            damaged = sequences.split(",")
            if not all(index.isascii() and index.isdecimal() and len(index) <= len(str(len(hashes))) for index in damaged):
                raise
            indexes = sorted({int(index) for index in damaged})
            if indexes[-1] >= len(hashes):
                raise
            for index in indexes:
                send_chunk(index)
            receipt = complete()

        if (receipt.get("upload_id") != upload or receipt.get("file_bytes") != size or receipt.get("fingerprint") != fingerprint
                or receipt.get("source") != "file" or receipt.get("recorded_at", 0) != metadata.get("recorded_at", 0)
                or type(receipt.get("duration_ms")) is not int or receipt["duration_ms"] <= 0
                or not isinstance(receipt.get("id"), str) or not receipt["id"]):
            raise ValueError("Clip 录音的保存回执无法核对。再次运行会复用原上传编号。")
        return receipt


def upload_session(recorder, source, *, title=None, occasion=None, recorded_at=None, part_seconds=MAX_WAV_SECONDS):
    clip, archive_sha = archived_source(source)
    limits = recorder.request("GET", "/api/recordings/limits")
    if not all(type(limits.get(key)) is int and limits[key] > 0 for key in ("bytes", "seconds", "file_chunk_bytes")):
        raise ValueError("工作台没有返回有效的文件限制。")
    if not 1 <= part_seconds <= min(limits["seconds"], MAX_WAV_SECONDS):
        raise ValueError("分卷时长超过工作台限制，请用 --part-seconds 指定此会话的分卷时长。")
    with tempfile.TemporaryDirectory(prefix="recorder-clip-upload-") as temporary:
        bundle = Path(temporary) / "wav"
        manifest = write_session_bundle(clip, bundle, part_seconds)
        files = [bundle / part["file"] for part in manifest["parts"]]
        if any(path.stat().st_size > limits["bytes"] for path in files):
            raise ValueError("分卷文件超过工作台上传大小限制，请减小 --part-seconds。")
        starts = [clip_volume_time(recorded_at, part["start_ms"]) for part in manifest["parts"]]
        for index, (part, path, start) in enumerate(zip(manifest["parts"], files, starts, strict=True), 1):
            name = clip_part_title(clip.session_id, index, len(files), title)
            metadata = {"title": name, "clip_archive_sha256": archive_sha}
            if occasion:
                metadata["occasion_id"] = occasion
            if start is not None:
                metadata["recorded_at"] = start
            saved = send_part(recorder, part["upload_id"], path, limits["file_chunk_bytes"], metadata)
            yield {"recording_id": saved["id"], "file": part["file"], "start_ms": part["start_ms"], "end_ms": part["end_ms"]}


def clip_volume_time(recorded_at, start_ms):
    if recorded_at is None:
        return None
    if not 0 < recorded_at <= recorded_at + start_ms <= MAX_RECORDED_AT_MS:
        raise ValueError("Clip 分卷的开始时间超出工作台支持的范围。")
    return recorded_at + start_ms


def recorded_at_ms(value):
    instant = datetime.fromisoformat(value)
    if instant.tzinfo is None:
        raise ValueError("录制时间需要明确的时区偏移，例如 +08:00。")
    milliseconds = (instant - datetime(1970, 1, 1, tzinfo=timezone.utc)) // timedelta(milliseconds=1)
    if not 0 < milliseconds <= MAX_RECORDED_AT_MS:
        raise ValueError("录制时间超出工作台支持的范围。")
    return milliseconds


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("--credentials", required=True, type=Path, help="已可登录的工作台凭据文件")
    parser.add_argument("--runtime", default="http://127.0.0.1:8080")
    parser.add_argument("--part-seconds", type=int, default=MAX_WAV_SECONDS)
    parser.add_argument("--title")
    parser.add_argument("--occasion-id")
    parser.add_argument("--recorded-at", type=recorded_at_ms, help="已确认的录制开始时间，须包含时区偏移")
    args = parser.parse_args()
    try:
        recorder = Recorder(args.runtime)
        recorder.login(args.credentials)
        for part in upload_session(recorder, args.archive, title=args.title, occasion=args.occasion_id,
                                   recorded_at=args.recorded_at, part_seconds=args.part_seconds):
            print(json.dumps(part, ensure_ascii=False), flush=True)
    except (OSError, ValueError, http.client.HTTPException) as exc:
        parser.exit(1, f"无法导入 Clip 会话。{exc}\n")


if __name__ == "__main__":
    main()
