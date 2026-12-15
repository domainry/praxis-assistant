package recording

import "testing"

func TestMemorySourceMatchesSavedSpan(t *testing.T) {
	saved := MemorySource{
		RecordingID: "recording", SegmentID: "segment", ContactID: "contact", AssignmentID: "assignment",
		TextSHA: TranscriptTextSHA("记忆的来源发言"), StartMS: 1600, EndMS: 5400, AssignmentRevision: 1,
	}
	current := saved
	current.AssignmentRevision = 2
	if !current.Matches(saved) {
		t.Fatal("reconfirming the same person with identical evidence must preserve the memory source")
	}
	current.StartMS += 20
	if current.Matches(saved) {
		t.Fatal("a changed start time must invalidate the saved span")
	}
	current = saved
	current.EndMS -= 20
	if current.Matches(saved) {
		t.Fatal("a changed end time must invalidate the saved span")
	}
}
