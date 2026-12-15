package recording

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"runtime"
	"testing"
	"time"

	"verdent.ai/verdent-recorder/backend/backend/internal/domain/recording"
)

// Run explicitly because the 8-hour case stages and finalizes about 1.84 GB
// of PCM on disk before t.TempDir is cleaned.
func TestCaptureMultiHourRecording(t *testing.T) {
	if os.Getenv("RECORDER_TEST_LONG_CAPTURE") != "1" {
		t.Skip("set RECORDER_TEST_LONG_CAPTURE=1 to run the multi-hour capture acceptance test")
	}
	for _, hours := range []int{2, 8} {
		t.Run(fmt.Sprintf("%dh", hours), func(t *testing.T) {
			store := &Store{root: t.TempDir(), maxCaptureDuration: 8 * time.Hour}
			const tenant, owner, id = "tenant-a", "user-a", "capture-long-test"
			blocks := int64(hours * 120)
			data := make([]byte, recording.CaptureChunkSamples*recording.PCMBytesPerSample)
			started := time.Now()
			stopSampling := make(chan struct{})
			samples := sampleCaptureHeap(stopSampling)
			t.Cleanup(func() {
				close(stopSampling)
				peak := <-samples
				t.Logf("elapsed %s; peak Go heap %d MiB", time.Since(started).Round(time.Millisecond), peak>>20)
				if peak > 128<<20 {
					t.Errorf("capture heap exceeded 128 MiB while streaming a multi-hour file")
				}
			})
			for sequence := int64(0); sequence < blocks; sequence++ {
				data[len(data)-1] = byte(sequence)
				chunk := testChunk(sequence, data)
				if err := store.PutCaptureChunk(t.Context(), tenant, owner, id, chunk, bytes.NewReader(data), nil); err != nil {
					t.Fatalf("chunk %d: %v", sequence, err)
				}
			}
			total := blocks * recording.CaptureChunkSamples
			audio, err := store.PrepareCapture(t.Context(), tenant, owner, id, recording.CompleteCapture{
				Title: "Long capture acceptance", Blocks: blocks, Samples: total,
			})
			if err != nil {
				t.Fatal(err)
			}
			if audio.WAVBytes != total*recording.PCMBytesPerSample+recording.WAVHeaderBytes || audio.DurationMS != int64(hours*3600000) {
				t.Fatalf("unexpected WAV size or duration: %+v", audio)
			}
			file, _, err := store.Open(tenant, owner, audio.StorageKey)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			pcm, err := openPCMRecording(file.(io.ReaderAt), audio.WAVBytes)
			if err != nil {
				t.Fatal(err)
			}
			plan := pcm.planWindows(nil)
			if plan.count() != hours*12 {
				t.Fatalf("unexpected window count: %d", plan.count())
			}
			last, err := plan.window(plan.count() - 1)
			if err != nil || last.ReadTo != total || last.ReadTo-last.ReadFrom > 320*recording.PCMSampleRate {
				t.Fatalf("unexpected last analysis window %+v: %v", last, err)
			}
			if _, err := file.Seek(-1, io.SeekEnd); err != nil {
				t.Fatal(err)
			}
			var end [1]byte
			if _, err := io.ReadFull(file, end[:]); err != nil || end[0] != byte(blocks-1) {
				t.Fatalf("seek did not return the final PCM byte: %x, %v", end, err)
			}
		})
	}
}

func sampleCaptureHeap(stop <-chan struct{}) <-chan uint64 {
	result := make(chan uint64, 1)
	go func() {
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		var peak uint64
		for {
			select {
			case <-ticker.C:
				var stats runtime.MemStats
				runtime.ReadMemStats(&stats)
				peak = max(peak, stats.HeapAlloc)
			case <-stop:
				result <- peak
				return
			}
		}
	}()
	return result
}
