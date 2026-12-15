import asyncio
import json
import os
from pathlib import Path
import struct
import tempfile
import unittest
import wave
import zlib
from unittest.mock import AsyncMock, patch

from clip import BaseTransport, ClipClient, UdpTransport
from clip import ConnectionError as ClipConnectionError
import opuslib

from import_session import convert
from sync_session import sync_session


SESSION_ID = "20261213141000"
MAC = "aa:bb:cc:dd:ee:ff"


def file_frames(index, payload, *, udp=False, sequence=0, valid_crc=True):
    name = f"{index:04d}.opus".encode()
    crc = zlib.crc32(payload)
    datagram_crc = struct.pack("<I", crc) if udp else b""
    return (
        bytes((0x10, len(name))) + name + struct.pack("<I", len(payload)),
        struct.pack("<BHH", 0x01, sequence, len(payload)) + datagram_crc + payload,
        struct.pack("<BI", 0x11, crc if valid_crc else crc ^ 1),
    )


def transfer_done(count):
    value = SESSION_ID.encode()
    return bytes((0x12, len(value))) + value + struct.pack("<I", count)


class ClipProtocolFixture(BaseTransport):
    """Supply v0.1.5 BLE file frames to the installed SDK's real transfer receiver."""

    def __init__(self, segments, actions):
        super().__init__()
        self.segments = segments
        self.actions = list(actions)
        self.download_commands = []
        self.connections = 0
        self.mac = MAC
        self.connected = False

    @property
    def is_connected(self):
        return self.connected

    async def connect(self):
        self.connections += 1
        self.connected = True

    async def disconnect(self):
        self.connected = False

    async def send_command(self, command, *, timeout):
        if command == "AT+SN?":
            return {"ok": True, "data": {"mac": self.mac}}
        if command == "AT+GSTAT":
            return {"ok": True, "data": {"state": "IDLE", "recording": False}}
        if command == f"AT+LIST={SESSION_ID}":
            return {"ok": True, "data": {"files": len(self.segments), "size": sum(map(len, self.segments)),
                    "sample_rate": 16000, "channels": 1}}
        if command == "AT+CANCEL":
            return {"ok": True}
        if command == f"AT+DOWNLOAD={SESSION_ID}" or command.startswith(f"AT+DOWNLOAD={SESSION_ID}:"):
            self.download_commands.append(command)
            response = self.actions.pop(0)(self)
            return response if response is not None else {"ok": True, "data": {}}
        raise AssertionError(f"Unexpected Clip command {command}")

    def emit_segment(self, index, *, valid_crc=True, payload=None):
        if payload is None:
            payload = self.segments[index - 1]
        for frame in file_frames(index, payload, valid_crc=valid_crc):
            self._emit_file_frame(frame)

    def finish(self, count):
        self._emit_file_frame(transfer_done(count))


class ClipUdpFixture(asyncio.DatagramProtocol):
    def __init__(self, segments):
        self.segments = segments
        self.acks = []
        self.responses = {
            "AT+SN?": {"mac": MAC},
            "AT+GSTAT": {"state": "WIFI_SYNC", "recording": False},
            f"AT+LIST={SESSION_ID}": {"files": len(segments), "size": sum(map(len, segments)),
                                      "sample_rate": 16000, "channels": 1},
            f"AT+DOWNLOAD={SESSION_ID}:0001.opus": {},
        }

    def connection_made(self, transport):
        self.transport = transport

    def emit_file(self, index, peer, *, sequence=0):
        for frame in file_frames(index, self.segments[index - 1], udp=True, sequence=sequence):
            self.transport.sendto(frame, peer)

    def datagram_received(self, packet, peer):
        if packet[0] == 0x30:
            return
        if packet[0] == 0x03:
            self.acks.append(packet[1])
            if len(self.acks) == 1:
                self.emit_file(1, peer)
            elif len(self.acks) == 2:
                self.emit_file(2, peer)
            elif len(self.acks) == 3:
                self.transport.sendto(transfer_done(2), peer)
            return
        command = packet.decode()
        body = json.dumps({"ok": True, "data": self.responses[command]}).encode()
        self.transport.sendto(struct.pack("<BH", 0x20, len(body)) + body, peer)
        if command.startswith("AT+DOWNLOAD="):
            self.emit_file(1, peer, sequence=1)


class ClipSessionSyncTest(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        sandbox = tempfile.TemporaryDirectory()
        self.addCleanup(sandbox.cleanup)
        self.root = Path(sandbox.name)
        self.archive = self.root / MAC.replace(":", "") / SESSION_ID
        encoder = opuslib.Encoder(16000, 1, opuslib.APPLICATION_VOIP)
        self.segments = []
        for _ in range(2):
            packet = encoder.encode(bytes(640), 320)
            self.segments.append(struct.pack("<H", len(packet)) + packet)

    async def sync(self, fixture):
        return await sync_session(lambda: ClipClient(fixture), SESSION_ID, self.root, timeout=0.5)

    async def test_sdk_reconnects_at_first_missing_segment_and_publishes_once(self):
        def disconnect_during_second_file(transport):
            transport.emit_segment(1)
            transport.connected = False
            raise ClipConnectionError("fixture disconnected")

        def bad_crc(transport):
            transport.emit_segment(2, valid_crc=False)

        def finish(transport):
            self.assertFalse((self.archive / "0002.opus").exists())
            transport.emit_segment(1)  # The same file can be replayed without overwriting the archive.
            transport.emit_segment(2)
            transport.finish(2)

        fixture = ClipProtocolFixture(self.segments, [disconnect_during_second_file, bad_crc, finish])
        self.assertEqual(await self.sync(fixture), self.archive)
        self.assertEqual(fixture.download_commands, [f"AT+DOWNLOAD={SESSION_ID}:{name}" for name in
                                                    ("0001.opus", "0002.opus", "0002.opus")])
        self.assertEqual(fixture.connections, 3)
        self.assertEqual(await self.sync(fixture), self.archive)
        self.assertEqual(len(fixture.download_commands), 3)
        wav_path = self.root / "synced.wav"
        convert(self.archive, wav_path)
        with wave.open(str(wav_path), "rb") as wav:
            self.assertEqual((wav.getframerate(), wav.getnframes()), (16000, 640))

    async def test_gap_is_reported_even_when_sdk_returns_transfer_success(self):
        def skip_first(transport):
            transport.emit_segment(2)
            transport.finish(1)

        fixture = ClipProtocolFixture(self.segments, [skip_first])
        with self.assertRaisesRegex(ValueError, "分段编号有缺口"):
            await self.sync(fixture)
        self.assertEqual(list(self.archive.glob("*.opus")), [])

    async def test_conflicting_duplicate_cannot_change_previously_verified_data(self):
        def disconnect(transport):
            transport.emit_segment(1)
            transport.connected = False
            raise ClipConnectionError("fixture disconnected")

        def replay_different_file(transport):
            original = self.segments[0]
            transport.emit_segment(1, payload=original[:-1] + bytes((original[-1] ^ 1,)))
            transport.emit_segment(2)
            transport.finish(2)

        fixture = ClipProtocolFixture(self.segments, [disconnect, replay_different_file])
        with self.assertRaisesRegex(ValueError, "重复分段.*内容不同"):
            await self.sync(fixture)
        self.assertEqual((self.archive / "0001.opus").read_bytes(), self.segments[0])
        self.assertFalse((self.archive / "0002.opus").exists())

    async def test_sync_rechecks_contents_and_resumes_at_a_damaged_middle_segment(self):
        self.segments.append(self.segments[0])

        def complete(transport):
            for index in (1, 2, 3):
                transport.emit_segment(index)
            transport.finish(3)

        def repair(transport):
            transport.emit_segment(2)
            transport.emit_segment(3)
            transport.finish(2)

        fixture = ClipProtocolFixture(self.segments, [complete, repair])
        self.assertEqual(await self.sync(fixture), self.archive)
        original_wav = self.root / "original.wav"
        convert(self.archive, original_wav)
        damaged = self.archive / "0002.opus"
        original = damaged.read_bytes()
        damaged.write_bytes(original[:-1] + bytes((original[-1] ^ 1,)))
        last = self.archive / "0003.opus"
        last_inode = last.stat().st_ino
        self.assertEqual(await self.sync(fixture), self.archive)
        self.assertEqual(fixture.download_commands, [f"AT+DOWNLOAD={SESSION_ID}:0001.opus", f"AT+DOWNLOAD={SESSION_ID}:0002.opus"])
        self.assertEqual(damaged.read_bytes(), original)
        self.assertEqual(last.stat().st_ino, last_inode)
        repaired_wav = self.root / "repaired.wav"
        convert(self.archive, repaired_wav)
        self.assertEqual(repaired_wav.read_bytes(), original_wav.read_bytes())

    async def test_import_checks_the_archived_digest_before_publishing_audio(self):
        def complete(transport):
            transport.emit_segment(1)
            transport.emit_segment(2)
            transport.finish(2)

        self.assertEqual(await self.sync(ClipProtocolFixture(self.segments, [complete])), self.archive)
        damaged = self.archive / "0002.opus"
        original = damaged.read_bytes()
        damaged.write_bytes(original[:-1] + bytes((original[-1] ^ 1,)))
        output = self.root / "should-not-exist.wav"
        with self.assertRaisesRegex(ValueError, "0002.opus.*校验"):
            convert(self.archive, output)
        self.assertFalse(output.exists())

    async def test_interrupted_publication_rechecks_verified_staging_without_downloading_again(self):
        def complete(transport):
            transport.emit_segment(1)
            transport.emit_segment(2)
            transport.finish(2)

        fixture = ClipProtocolFixture(self.segments, [complete])
        replace = os.replace

        def fail_second_publication(source, target):
            if Path(target) == self.archive / "0002.opus":
                raise OSError("fixture interrupted publication")
            return replace(source, target)

        with patch("sync_session.os.replace", side_effect=fail_second_publication):
            with self.assertRaisesRegex(OSError, "interrupted publication"):
                await self.sync(fixture)
        self.assertTrue((self.archive / "0001.opus").is_file())
        self.assertFalse((self.archive / "0002.opus").exists())
        self.assertEqual(await self.sync(fixture), self.archive)
        self.assertEqual(fixture.download_commands, [f"AT+DOWNLOAD={SESSION_ID}:0001.opus"])
        self.assertEqual((self.archive / "0002.opus").read_bytes(), self.segments[1])

    async def test_sdk_original_download_metadata_is_importable(self):
        def finish(transport):
            transport.emit_segment(1)
            transport.emit_segment(2)
            transport.finish(2)

        fixture = ClipProtocolFixture(self.segments, [finish])
        async with ClipClient(fixture) as client:
            result = await client.download_session(SESSION_ID, self.root)
        source = Path(result.output_dir)
        metadata = json.loads((source / "session.json").read_text())
        self.assertEqual(metadata["session_id"], SESSION_ID)
        self.assertEqual(metadata["sample_rate_hz"], 16000)
        self.assertEqual(convert(source, self.root / "sdk.wav")["duration_ms"], 40)

    async def test_sdk_udp_receiver_requests_retransmission_for_sequence_gap(self):
        loop = asyncio.get_running_loop()
        transport, peer = await loop.create_datagram_endpoint(lambda: ClipUdpFixture(self.segments),
                                                               local_addr=("127.0.0.1", 0))
        self.addCleanup(transport.close)
        host, port = transport.get_extra_info("sockname")
        archive = await sync_session(lambda: ClipClient(UdpTransport(host, port), command_timeout=1),
                                     SESSION_ID, self.root, timeout=1)
        self.assertEqual(peer.acks, [1, 0, 0])
        self.assertEqual([(archive / f"{index:04d}.opus").read_bytes() for index in (1, 2)], self.segments)

    async def test_sdk_waits_for_previous_transfer_to_stop_after_reconnect(self):
        def drop_connection(transport):
            transport.emit_segment(1)
            transport.connected = False
            raise ClipConnectionError("fixture disconnected")

        def finish(transport):
            transport.emit_segment(2)
            transport.finish(1)

        class ClipDrainingFixture(ClipProtocolFixture):
            async def send_command(self, command, *, timeout):
                if self.connections == 2 and command == "AT+GSTAT":
                    return {"ok": True, "data": {"state": "TRANSMITTING", "recording": False}}
                return await super().send_command(command, timeout=timeout)

        fixture = ClipDrainingFixture(self.segments, [drop_connection, finish])
        with patch("sync_session.asyncio.sleep", new_callable=AsyncMock):
            self.assertEqual(await self.sync(fixture), self.archive)
        self.assertEqual(fixture.connections, 3)
        self.assertEqual(fixture.download_commands, [f"AT+DOWNLOAD={SESSION_ID}:0001.opus", f"AT+DOWNLOAD={SESSION_ID}:0002.opus"])

    async def test_sdk_retries_the_firmware_busy_response(self):
        def busy(_transport):
            return {"ok": False, "msg": "Transfer already in progress"}

        def finish(transport):
            transport.emit_segment(1)
            transport.emit_segment(2)
            transport.finish(2)

        fixture = ClipProtocolFixture(self.segments, [busy, finish])
        with patch("sync_session.asyncio.sleep", new_callable=AsyncMock):
            self.assertEqual(await self.sync(fixture), self.archive)
        self.assertEqual(fixture.download_commands, [f"AT+DOWNLOAD={SESSION_ID}:0001.opus"] * 2)
