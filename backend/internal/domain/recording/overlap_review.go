package recording

const (
	MaxOverlapReviewMS           = 12_000
	MinOverlapReviewEventMS      = 200
	CodeOverlapReviewInvalid     = "recorder.overlap_review_invalid"
	CodeOverlapReviewUnavailable = "recorder.overlap_review_unavailable"
)

type AudioInterval struct {
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
}

func (a AudioInterval) within(start, end int64) bool {
	return a.StartMS >= start && a.EndMS > a.StartMS && a.EndMS <= end
}

type OverlapReview struct {
	AudioInterval
	Intervals []AudioInterval `json:"intervals"`
}
