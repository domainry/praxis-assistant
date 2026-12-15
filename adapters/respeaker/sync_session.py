"""Synchronize a completed Clip recording through the released Seeed SDK."""

import argparse
import asyncio
from contextlib import ExitStack
import fcntl
from hashlib import file_digest
import json
import os
from pathlib import Path
import re
import tempfile

from clip import BleTransport, ClipClient, ClipError, CommandError, CommandTimeoutError, TransferError, UdpTransport
from clip import ConnectionError as ClipConnectionError

from import_session import convert, split_session
from source import CHANNELS, DEVICE_MAC, SAMPLE_RATE, SEGMENT_NAME, read_segment_digests
from upload_session import Recorder, upload_session


async def read_source(client, session_id):
    hardware = (await client.request("AT+SN?")).get("data")
    mac = hardware.get("mac") if isinstance(hardware, dict) else None
    if not isinstance(mac, str) or not DEVICE_MAC.fullmatch(mac):
        raise ValueError("Clip 未返回可用于断点续传的设备标识。")
    status = await client.status()
    state = status.state.upper()
    if status.session_id == session_id and (status.recording or state in {"RECORDING", "PAUSED"}):
        raise ValueError("这条 Clip 录音尚未结束。")
    if state == "TRANSMITTING":
        raise TransferError("Clip 仍在处理上一次传输，稍后可从本机分段继续。")
    details = await client.session_details(session_id)
    if not 0 < details.files <= 9999 or details.size_bytes <= 0:
        raise ValueError("Clip 会话没有可下载的完整分段。")
    if (details.sample_rate_hz, details.channels) != (SAMPLE_RATE, CHANNELS):
        raise ValueError("此适配器接收采样率为 16 kHz 的单声道 Clip 会话。")
    return {"device_mac": mac.lower(), "session_id": session_id, "files": details.files,
            "size_bytes": details.size_bytes, "channels": details.channels, "sample_rate_hz": details.sample_rate_hz}


def bind_archive(archive, source):
    path = archive / "session.json"
    if path.exists():
        metadata = json.loads(path.read_text(encoding="utf-8"))
        if not isinstance(metadata, dict) or {key: value for key, value in metadata.items() if key != "segment_sha256"} != source:
            raise ValueError("设备会话与本机存档不一致，无法合并分段。")
        return read_segment_digests(metadata, source["files"])
    if any(archive.glob("*.opus")) or (archive / ".download").exists():
        raise ValueError("现有分段缺少设备会话凭据。")
    write_archive_metadata(archive, source, {})
    return {}


def sync_directory(directory):
    descriptor = os.open(directory, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def write_archive_metadata(archive, source, digests):
    with tempfile.TemporaryDirectory(dir=archive, prefix=".manifest-") as staging:
        path = Path(staging) / "session.json"
        with path.open("w", encoding="utf-8") as manifest:
            json.dump({**source, "segment_sha256": digests}, manifest, sort_keys=True)
            manifest.flush()
            os.fsync(manifest.fileno())
        os.replace(path, archive / "session.json")
        sync_directory(archive)


def numbered_files(directory, limit):
    files = {}
    for path in directory.glob("*.opus"):
        if not SEGMENT_NAME.fullmatch(path.name) or path.is_symlink() or not path.is_file():
            raise ValueError("存档中有无效的 Clip 分段。")
        index = int(path.stem)
        if not 1 <= index <= limit:
            raise ValueError(f"分段 {path.name} 的编号无效。")
        files[index] = path
    return files


def sha256_file(path):
    with path.open("rb") as source:
        return file_digest(source, "sha256").hexdigest()


def publish_received(archive, incoming, source, digests):
    limit = source["files"]
    stored = numbered_files(archive, limit)
    staged = numbered_files(incoming, limit)
    verified = {index: path for index, path in stored.items() if path.name in digests and sha256_file(path) == digests[path.name]}
    received = {}
    for index, path in staged.items():
        if path.stat().st_size == 0:
            raise ValueError(f"分段 {path.name} 没有录音数据。")
        checksum = sha256_file(path)
        expected = digests.get(path.name)
        if expected is None and index in stored:
            expected = sha256_file(stored[index])
        if expected is not None and checksum != expected:
            raise ValueError(f"重复分段 {path.name} 的内容不同，原存档已保留。")
        received[path.name] = checksum
    combined = verified | staged
    if staged and not set(range(1, max(staged) + 1)) <= combined.keys():
        raise ValueError("Clip 分段编号有缺口，已保存的录音片段保留在本机。")
    byte_count = sum(path.stat().st_size for path in combined.values())
    if byte_count > source["size_bytes"] or (len(combined) == limit and byte_count != source["size_bytes"]):
        raise ValueError("Clip 分段总字节数与设备会话不一致。")

    # Persist expected bytes before exposing new segments. A restart can
    # verify the SDK's staged files even if publication stopped midway.
    if received.keys() - digests.keys():
        write_archive_metadata(archive, source, digests | received)
        digests.update(received)
    if staged:
        for index, path in sorted(staged.items()):
            if index in verified:
                path.unlink()
            else:
                os.replace(path, archive / path.name)
        sync_directory(archive)
    return next((index - 1 for index in range(1, limit + 1) if index not in combined), limit)


async def sync_session(connect, session_id, root, *, timeout=300.0):
    if not re.fullmatch(r"[0-9]{14}", session_id):
        raise ValueError("Clip 会话编号须为 14 位数字。")
    source = None
    with ExitStack() as resources:
        for attempt in range(3):
            try:
                async with connect() as client:
                    observed = await read_source(client, session_id)
                    if source is None:
                        archive = root / observed["device_mac"].replace(":", "") / session_id
                        archive.mkdir(parents=True, mode=0o700, exist_ok=True)
                        lock = resources.enter_context((archive / ".lock").open("a"))
                        try:
                            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                        except BlockingIOError:
                            raise ValueError("这条 Clip 会话正在被另一个进程同步。") from None
                        digests = bind_archive(archive, observed)
                        source = observed
                    elif observed != source:
                        raise ValueError("重连后设备或录音会话发生变化，原存档已保留。")

                    staging_root = archive / ".download"
                    incoming = staging_root / session_id
                    available = publish_received(archive, incoming, source, digests)
                    if available < source["files"]:
                        try:
                            await client.download_session(session_id, staging_root, start_file=f"{available + 1:04d}.opus",
                                                          timeout=timeout)
                        except CommandError as exc:
                            if not exc.command.startswith("AT+DOWNLOAD=") or exc.response.get("msg") != "Transfer already in progress":
                                raise
                            raise TransferError("Clip 仍在处理上一次传输，稍后可从本机分段继续。") from exc
                        finally:
                            available = publish_received(archive, incoming, source, digests)
                    if available < source["files"]:
                        raise TransferError("Clip 只传输了部分分段。")
                    return archive
            except (ClipConnectionError, CommandTimeoutError, TransferError):
                if attempt == 2:
                    raise
                await asyncio.sleep(0.5 * (attempt + 1))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("session_id")
    parser.add_argument("archive_root", type=Path)
    parser.add_argument("--transport", choices=("ble", "udp"), required=True)
    parser.add_argument("--address", help="BLE 设备地址，或 Wi-Fi 下载主机地址")
    output = parser.add_mutually_exclusive_group()
    output.add_argument("--output-wav", type=Path, help="同步后生成单个 PCM WAV")
    output.add_argument("--output-bundle", type=Path, help="同步后生成分段 WAV 和时间清单")
    output.add_argument("--upload-credentials", type=Path, help="同步后用工作台凭据直接导入")
    parser.add_argument("--runtime", default="http://127.0.0.1:8080", help="直接导入时使用的工作台地址")
    args = parser.parse_args()
    if args.transport == "ble" and not args.address:
        parser.error("BLE 同步需要明确的设备地址。")

    def connect():
        transport = BleTransport(address=args.address) if args.transport == "ble" else UdpTransport(host=args.address or "192.168.4.1")
        return ClipClient(transport)

    try:
        archive = asyncio.run(sync_session(connect, args.session_id, args.archive_root))
        result = {"session_directory": str(archive)}
        if args.output_wav:
            result.update(convert(archive, args.output_wav), wav=str(args.output_wav))
        elif args.output_bundle:
            result.update(split_session(archive, args.output_bundle), bundle=str(args.output_bundle))
        elif args.upload_credentials:
            recorder = Recorder(args.runtime)
            recorder.login(args.upload_credentials)
            result["recordings"] = list(upload_session(recorder, archive))
    except (ClipError, OSError, ValueError) as exc:
        parser.exit(1, f"无法同步 Clip 会话。{exc}\n")
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
