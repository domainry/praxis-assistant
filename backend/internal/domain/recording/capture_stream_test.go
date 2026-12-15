package recording

import "testing"

func TestCaptureStreamChecksFrameClockAndTerminalTail(t *testing.T) {
	const block = 3
	valid := CaptureStream{Block: block}
	base := valid.Next()
	offset := valid.SampleTime()
	if !valid.Accept(base, offset, 320) {
		t.Fatal("first packet rejected")
	}
	for _, row := range []struct{ seq, stamp, size, missing, unordered int64 }{
		{base, offset, 320, 0, 1}, {base + 3, offset + 960, 320, 2, 1}, {base + 1, offset + 321, 320, 0, 1},
		{base + 1, offset + 320, 0, 0, 0}, {base + 1, offset + 320, 321, 0, 0},
	} {
		s := valid
		if s.Accept(row.seq, row.stamp, row.size) || s.Samples != 320 || s.Frames != 1 || s.Missing != row.missing || s.OutOfOrder != row.unordered {
			t.Fatalf("accepted or miscounted invalid frame: %+v", s)
		}
	}
	if !valid.Accept(base+1, offset+320, 51) || valid.Accept(base+2, offset+371, 320) {
		t.Fatal("a short packet must be terminal")
	}
	for _, i := range []int64{-1, MaxCaptureDurationMS * PCMSampleRate / 1000 / CaptureChunkSamples} {
		if (CaptureStream{Block: i}).ValidStart() {
			t.Fatal("accepted an invalid block")
		}
	}
	var full CaptureStream
	for range CaptureFramesPerChunk {
		if !full.Accept(full.Next(), full.SampleTime(), 320) {
			t.Fatal("short block")
		}
	}
	if full.Accept(full.Next(), full.SampleTime(), 1) || full.Samples != CaptureChunkSamples {
		t.Fatal("block size exceeded")
	}
}
