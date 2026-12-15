"""Read ordered PCM frames from a completed reSpeaker Clip recording."""

from collections.abc import Iterator
from dataclasses import dataclass
from hashlib import file_digest
import json
from pathlib import Path
import re

import opuslib


SAMPLE_RATE = 16_000
CHANNELS = 1
SAMPLE_WIDTH = 2
FRAME_SAMPLES = 320  # Released Clip firmware uses 20 ms Opus packets.
SEGMENT_NAME = re.compile(r"[0-9]{4}\.opus")
SHA256 = re.compile(r"[0-9a-f]{64}")
DEVICE_MAC = re.compile(r"(?:[0-9a-f]{2}:){5}[0-9a-f]{2}", re.IGNORECASE)


@dataclass(frozen=True, slots=True)
class ClipPCMFrame:
    sequence: int
    source_segment: int
    pcm: bytes

    @property
    def start_ms(self) -> int:
        return self.sequence * FRAME_SAMPLES * 1000 // SAMPLE_RATE


class ReSpeakerSource:
    """A finished Clip session with continuous offsets on its decoded timeline."""

    def __init__(self, directory: Path):
        metadata = json.loads((directory / "session.json").read_text(encoding="utf-8"))
        if not isinstance(metadata, dict):
            raise ValueError("session.json 必须包含设备会话信息。")
        self.session_id, self.segments, self.digests = session_files(directory, metadata)
        self.device_mac = metadata.get("device_mac")

    def frames(self) -> Iterator[ClipPCMFrame]:
        decoder = opuslib.Decoder(SAMPLE_RATE, CHANNELS)
        sequence = 0
        for index, segment in enumerate(self.segments, 1):
            expected = self.digests[segment.name] if self.digests is not None else None
            for pcm in segment_pcm(segment, decoder, expected):
                yield ClipPCMFrame(sequence, index, pcm)
                sequence += 1


def read_segment_digests(metadata: dict, count: int) -> dict[str, str]:
    digests = metadata.get("segment_sha256", {})
    if not isinstance(digests, dict) or not all(
        SEGMENT_NAME.fullmatch(name) and 1 <= int(name[:4]) <= count and isinstance(checksum, str) and SHA256.fullmatch(checksum)
        for name, checksum in digests.items()
    ):
        raise ValueError("Clip 存档的分段校验记录无效。")
    return digests


def session_files(directory: Path, metadata: dict) -> tuple[str, tuple[Path, ...], dict[str, str] | None]:
    # Firmware SD metadata and the current SDK export use different field names.
    if "session_id" in metadata:
        session_id, sample_rate = metadata.get("session_id"), metadata.get("sample_rate_hz")
    else:
        session_id, sample_rate = metadata.get("id"), metadata.get("sample_rate")
    count = metadata.get("files")
    if not isinstance(session_id, str) or not re.fullmatch(r"[0-9]{14}", session_id):
        raise ValueError("session.json 的设备会话编号无效。")
    if type(count) is not int or not 0 < count <= 9999:
        raise ValueError("请导出一个已完成且包含音频分段的设备会话。")
    if (sample_rate, metadata.get("channels")) != (SAMPLE_RATE, CHANNELS):
        raise ValueError("此适配器接收采样率为 16 kHz 的单声道 Clip 会话。")

    # The SDK's download is flat. A direct SD copy has one numeric directory per file group.
    paths = list(directory.glob("*.opus"))
    for group in directory.iterdir():
        if re.fullmatch(r"[0-9]+", group.name) and group.is_dir() and not group.is_symlink():
            paths.extend(group.glob("*.opus"))
    found = sorted(paths, key=lambda path: path.name)
    expected = [f"{index:04d}.opus" for index in range(1, count + 1)]
    if any(not path.is_file() or path.is_symlink() for path in found):
        raise ValueError("导出目录含有无效的 Clip 分段文件。")
    if [path.name for path in found] != expected:
        raise ValueError("Clip 分段缺失或编号重复，请重新导出完整会话。")
    digests = None
    if "device_mac" in metadata or "segment_sha256" in metadata:
        digests = read_segment_digests(metadata, count)
        if digests.keys() != set(expected):
            raise ValueError("Clip 同步存档缺少分段校验记录，请重新同步。")
    return session_id, tuple(found), digests


def segment_pcm(segment: Path, decoder: opuslib.Decoder, expected: str | None) -> Iterator[bytes]:
    with segment.open("rb") as source:
        if expected is not None:
            if file_digest(source, "sha256").hexdigest() != expected:
                raise ValueError(f"Clip 分段 {segment.name} 校验失败，请重新同步。")
            source.seek(0)
        header = source.read(2)
        if not header:
            raise ValueError(f"{segment.name} 没有录音数据。")
        while header:
            size = int.from_bytes(header, "little")
            if len(header) != 2 or not size:
                raise ValueError(f"{segment.name} 包含无效的 Opus 帧长度。")
            packet = source.read(size)
            if len(packet) != size:
                raise ValueError(f"{segment.name} 的最后一个 Opus 帧未写完。")
            try:
                pcm = decoder.decode(packet, FRAME_SAMPLES)
            except opuslib.OpusError:
                raise ValueError(f"{segment.name} 包含无法解码的 Opus 帧。") from None
            if len(pcm) != FRAME_SAMPLES * SAMPLE_WIDTH:
                raise ValueError(f"{segment.name} 包含时长与固件规格不符的 Opus 帧。")
            yield pcm
            header = source.read(2)
