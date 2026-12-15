from array import array
from hashlib import sha256
import json
from pathlib import Path
import tempfile
import unittest
import wave

import opuslib

from import_session import convert, json_bytes, split_session
from source import CHANNELS, FRAME_SAMPLES, SAMPLE_RATE, SAMPLE_WIDTH, ReSpeakerSource


class ClipSessionImportTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.source = self.root / "session"
        self.source.mkdir()
        self.output = self.root / "recording.wav"
        (self.source / "session.json").write_text(json.dumps({
            "id": "20261213141000", "sample_rate": SAMPLE_RATE, "channels": CHANNELS, "files": 2,
        }))
        encoder = opuslib.Encoder(SAMPLE_RATE, CHANNELS, opuslib.APPLICATION_VOIP)
        self.packets = []
        for offset in range(4):
            tone = array("h", [((offset * FRAME_SAMPLES + at) % 80 - 40) * 110 for at in range(FRAME_SAMPLES)])
            self.packets.append(encoder.encode(tone.tobytes(), FRAME_SAMPLES))

    def write_segment(self, path, packets):
        path.write_bytes(b"".join(len(packet).to_bytes(2, "little") + packet for packet in packets))

    def test_sd_and_sdk_layouts_produce_the_same_wav_in_segment_order(self):
        group = self.source / "0"
        group.mkdir()
        self.write_segment(group / "0002.opus", self.packets[2:])
        self.write_segment(group / "0001.opus", self.packets[:2])
        result = convert(self.source, self.output)
        self.assertEqual(result, {"session_id": "20261213141000", "segments": 2, "duration_ms": 80})
        decoder = opuslib.Decoder(SAMPLE_RATE, CHANNELS)
        expected = b"".join(decoder.decode(packet, FRAME_SAMPLES) for packet in self.packets)
        with wave.open(str(self.output), "rb") as wav:
            self.assertEqual((wav.getframerate(), wav.getnchannels(), wav.getsampwidth()), (SAMPLE_RATE, CHANNELS, SAMPLE_WIDTH))
            self.assertEqual(wav.readframes(wav.getnframes()), expected)
        for path in group.iterdir():
            path.rename(self.source / path.name)
        flat_output = self.root / "flat.wav"
        convert(self.source, flat_output)
        self.assertEqual(flat_output.read_bytes(), self.output.read_bytes())

    def test_missing_or_duplicate_segments_cannot_publish_a_wav(self):
        self.write_segment(self.source / "0001.opus", self.packets[:2])
        with self.assertRaisesRegex(ValueError, "分段缺失或编号重复"):
            convert(self.source, self.output)
        group = self.source / "0"
        group.mkdir()
        self.write_segment(group / "0001.opus", self.packets[2:])
        with self.assertRaisesRegex(ValueError, "分段缺失或编号重复"):
            convert(self.source, self.output)
        self.assertFalse(self.output.exists())

    def test_truncated_packet_leaves_input_and_existing_output_intact(self):
        self.write_segment(self.source / "0001.opus", self.packets[:2])
        truncated = self.source / "0002.opus"
        truncated.write_bytes(b"\x20\x00\x01")
        with self.assertRaisesRegex(ValueError, "Opus 帧未写完"):
            convert(self.source, self.output)
        self.assertFalse(self.output.exists())
        self.assertFalse(list(self.root.glob(".clip-*.wav")))
        self.assertEqual(truncated.read_bytes(), b"\x20\x00\x01")
        self.output.write_bytes(b"keep")
        with self.assertRaises(FileExistsError):
            convert(self.source, self.output)
        self.assertEqual(self.output.read_bytes(), b"keep")

    def test_pcm_offsets_and_sequence_continue_across_source_segments(self):
        self.write_segment(self.source / "0001.opus", self.packets[:2])
        self.write_segment(self.source / "0002.opus", self.packets[2:])
        recording = ReSpeakerSource(self.source)
        frames = list(recording.frames())
        self.assertEqual(recording.session_id, "20261213141000")
        self.assertEqual([(frame.sequence, frame.source_segment, frame.start_ms) for frame in frames],
                         [(0, 1, 0), (1, 1, 20), (2, 2, 40), (3, 2, 60)])
        self.assertEqual(frames, list(recording.frames()))

    def test_split_can_cut_inside_source_segments_without_losing_samples(self):
        packets = self.packets * 33
        self.write_segment(self.source / "0001.opus", packets[:37])
        self.write_segment(self.source / "0002.opus", packets[37:])
        directory = self.root / "bundle"
        result = split_session(self.source, directory, part_seconds=1)
        self.assertEqual(result["parts"], [{"file": "0001.wav", "start_ms": 0, "end_ms": 1000},
                                          {"file": "0002.wav", "start_ms": 1000, "end_ms": 2000},
                                          {"file": "0003.wav", "start_ms": 2000, "end_ms": 2640}])
        self.assertEqual(result, json.loads((directory / "manifest.json").read_text()))
        convert(self.source, self.output)
        pcm_parts = []
        for part in result["parts"]:
            with wave.open(str(directory / part["file"]), "rb") as wav:
                pcm_parts.append(wav.readframes(wav.getnframes()))
        with wave.open(str(self.output), "rb") as wav:
            self.assertEqual(b"".join(pcm_parts), wav.readframes(wav.getnframes()))

    def test_synced_bundle_preserves_upload_identity_and_wav_content(self):
        self.write_segment(self.source / "0001.opus", self.packets * 13)
        self.write_segment(self.source / "0002.opus", self.packets * 13)
        metadata = self.source / "session.json"
        doc = json.loads(metadata.read_text())
        doc["device_mac"] = "AA:BB:CC:DD:EE:FF"
        doc["segment_sha256"] = {
            path.name: sha256(path.read_bytes()).hexdigest() for path in sorted(self.source.glob("*.opus"))
        }
        metadata.write_text(json.dumps(doc))

        directory = self.root / "wav-bundle"
        result = split_session(self.source, directory, part_seconds=1)
        self.assertEqual(result["format"], "recorder-clip-bundle-v1")
        self.assertEqual(result["clip_archive_sha256"], sha256(json_bytes(list(doc["segment_sha256"].values()))).hexdigest())
        for index, part in enumerate(result["parts"], 1):
            wav = (directory / part["file"]).read_bytes()
            expected_id = "clip-v1-" + sha256(json_bytes(["aa:bb:cc:dd:ee:ff", doc["id"], index])).hexdigest()
            self.assertEqual(part["upload_id"], expected_id)
            self.assertEqual(part["file_bytes"], len(wav))
            self.assertEqual(part["fingerprint"], sha256(json_bytes([
                len(wav), result["file_chunk_bytes"], [sha256(wav).hexdigest()]
            ])).hexdigest())

    def test_corruption_after_first_split_does_not_publish_a_partial_bundle(self):
        self.write_segment(self.source / "0001.opus", self.packets * 13)
        (self.source / "0002.opus").write_bytes(b"\x20\x00\x01")
        directory = self.root / "bundle"
        with self.assertRaisesRegex(ValueError, "Opus 帧未写完"):
            split_session(self.source, directory, part_seconds=1)
        self.assertFalse(directory.exists())
        self.assertFalse(list(self.root.glob(".clip-bundle-*")))
