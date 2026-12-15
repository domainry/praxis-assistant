"""Convert a completed Seeed reSpeaker Clip session to Recorder's PCM WAV."""

import argparse
from hashlib import sha256
from itertools import groupby
import json
import os
from pathlib import Path
import tempfile
import wave

from source import CHANNELS, DEVICE_MAC, FRAME_SAMPLES, SAMPLE_RATE, SAMPLE_WIDTH, ReSpeakerSource


MAX_WAV_SECONDS = 3_600  # Recorder's default file-upload duration limit.
FRAMES_PER_SECOND = SAMPLE_RATE // FRAME_SAMPLES
UPLOAD_CHUNK_BYTES = 1 << 20
WAV_SETTINGS = (CHANNELS, SAMPLE_WIDTH, SAMPLE_RATE, 0, "NONE", "not compressed")


def write_wav(destination, frames):
    samples = 0
    with wave.open(destination, "wb") as wav:
        wav.setparams(WAV_SETTINGS)
        for frame in frames:
            samples += FRAME_SAMPLES
            if samples > MAX_WAV_SECONDS * SAMPLE_RATE:
                raise ValueError("Clip 会话超过 60 分钟，请使用 --split-seconds 3600 输出多个 WAV。")
            wav.writeframesraw(frame.pcm)
    return samples * 1000 // SAMPLE_RATE


def convert(source, output):
    if output.suffix.lower() != ".wav":
        raise ValueError("输出文件名须以 .wav 结尾。")
    if output.exists() or output.is_symlink():
        raise FileExistsError("输出 WAV 已存在，请使用新的文件名。")
    clip = ReSpeakerSource(source)
    with tempfile.NamedTemporaryFile(dir=output.parent, prefix=".clip-", suffix=".wav") as stage:
        duration_ms = write_wav(stage, clip.frames())
        stage.flush()
        # Only publish the complete WAV and preserve any file created concurrently.
        os.link(stage.name, output)
    return {"session_id": clip.session_id, "segments": len(clip.segments), "duration_ms": duration_ms}


def split_session(source, output, part_seconds=MAX_WAV_SECONDS):
    return write_session_bundle(ReSpeakerSource(source), output, part_seconds)


def json_bytes(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def archive_fingerprint(clip):
    if clip.digests is None or not isinstance(clip.device_mac, str) or not DEVICE_MAC.fullmatch(clip.device_mac):
        return None
    ordered = [clip.digests[path.name] for path in clip.segments]
    return sha256(json_bytes(ordered)).hexdigest()


def upload_key(mac, session, part):
    return "clip-v1-" + sha256(json_bytes([mac.lower(), session, part])).hexdigest()


def clip_part_title(session, index, count, title=None):
    name = title or f"Clip {session}"
    return f"{name} · {index:04d}" if count > 1 else name


def upload_fingerprint(size, chunk_bytes, hashes):
    return sha256(json_bytes([size, chunk_bytes, hashes])).hexdigest()


def add_upload_receipts(clip, manifest, stage):
    archive_sha = archive_fingerprint(clip)
    if archive_sha is None:
        return
    manifest.update(format="recorder-clip-bundle-v1", clip_archive_sha256=archive_sha, file_chunk_bytes=UPLOAD_CHUNK_BYTES)
    for index, part in enumerate(manifest["parts"], 1):
        file = stage / part["file"]
        with file.open("rb") as stream:
            hashes = [sha256(chunk).hexdigest() for chunk in iter(lambda: stream.read(UPLOAD_CHUNK_BYTES), b"")]
        size = file.stat().st_size
        part.update(upload_id=upload_key(clip.device_mac, clip.session_id, index),
                    title=clip_part_title(clip.session_id, index, len(manifest["parts"])),
                    file_bytes=size, fingerprint=upload_fingerprint(size, UPLOAD_CHUNK_BYTES, hashes))


def write_session_bundle(clip, output, part_seconds):
    if not 1 <= part_seconds <= MAX_WAV_SECONDS:
        raise ValueError("每个 WAV 的时长上限须在 1～3600 秒之间。")
    if output.exists() or output.is_symlink():
        raise FileExistsError("输出目录已存在，请使用新的目录名。")
    frames_per_part = part_seconds * FRAMES_PER_SECOND
    parts = []
    elapsed_ms = 0
    with tempfile.TemporaryDirectory(dir=output.parent, prefix=".clip-bundle-") as staging:
        stage = Path(staging)
        for part, frames in groupby(clip.frames(), key=lambda frame: frame.sequence // frames_per_part):
            name = f"{part + 1:04d}.wav"
            duration_ms = write_wav(str(stage / name), frames)
            parts.append({"file": name, "start_ms": elapsed_ms, "end_ms": elapsed_ms + duration_ms})
            elapsed_ms += duration_ms
        manifest = {"session_id": clip.session_id, "source_segments": len(clip.segments), "duration_ms": elapsed_ms,
                    "sample_rate": SAMPLE_RATE, "channels": CHANNELS, "sample_width": SAMPLE_WIDTH, "parts": parts}
        add_upload_receipts(clip, manifest, stage)
        (stage / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
        publish_bundle(stage, output, [part["file"] for part in parts] + ["manifest.json"])
    return manifest


def publish_bundle(stage, output, files):
    output.mkdir(mode=0o700)
    published = []
    try:
        for name in files:
            os.link(stage / name, output / name)
            published.append(output / name)
    except OSError:
        for path in published:
            path.unlink(missing_ok=True)
        try:
            output.rmdir()
        except OSError:
            pass
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("session_directory", type=Path)
    parser.add_argument("output", type=Path, help="WAV 路径，使用 --split-seconds 时为输出目录")
    parser.add_argument("--split-seconds", type=int, metavar="N", help="生成多个 WAV，每个最多 N 秒")
    args = parser.parse_args()
    try:
        if args.split_seconds is None:
            result = convert(args.session_directory, args.output)
        else:
            result = split_session(args.session_directory, args.output, args.split_seconds)
    except (ValueError, OSError) as exc:
        parser.exit(1, f"无法导入 Clip 会话。{exc}\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
