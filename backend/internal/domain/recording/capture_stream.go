package recording

// Each transport stream carries exactly one existing checkpoint. Capture
// time uses the original sample clock, including a partial final frame.
const (
	CaptureFrameSamples   = PCMSampleRate / 50
	CaptureFramesPerChunk = CaptureChunkSamples / CaptureFrameSamples
)

type CaptureStream struct {
	Block      int64
	Samples    int64
	Frames     int64
	Missing    int64
	OutOfOrder int64
}

func (s CaptureStream) Next() int64       { return s.Block*CaptureFramesPerChunk + s.Frames }
func (s CaptureStream) SampleTime() int64 { return s.Block*CaptureChunkSamples + s.Samples }
func (s CaptureStream) ValidStart() bool {
	return s.Block >= 0 && s.Block < MaxCaptureDurationMS*PCMSampleRate/1000/CaptureChunkSamples
}

func (s CaptureStream) fitsFrame(samples int64) bool {
	return samples >= 1 && samples <= CaptureFrameSamples && s.Samples+samples <= CaptureChunkSamples
}

func (s *CaptureStream) Accept(sequence, sampleTime, samples int64) bool {
	if !s.ValidStart() || s.Samples%CaptureFrameSamples != 0 || !s.fitsFrame(samples) {
		return false
	}
	if sequence != s.Next() || sampleTime != s.SampleTime() {
		s.OutOfOrder++
		if sequence > s.Next() {
			s.Missing += sequence - s.Next()
		}
		return false
	}
	s.Frames++
	s.Samples += samples
	return true
}

func (s CaptureStream) Complete(chunk CaptureChunk, checkpoint CompleteCapture) bool {
	const limit = MaxCaptureDurationMS * PCMSampleRate / 1000
	return chunk.Valid(limit) && s.matchesChunk(chunk) &&
		checkpoint.RecordedAt > 0 && checkpoint.Valid(limit) && s.matchesCheckpoint(checkpoint)
}

func (s CaptureStream) matchesChunk(chunk CaptureChunk) bool {
	return chunk.Sequence == s.Block && chunk.Samples == s.Samples
}

func (s CaptureStream) matchesCheckpoint(checkpoint CompleteCapture) bool {
	return checkpoint.Samples == s.SampleTime() && checkpoint.Blocks == s.Block+1
}
