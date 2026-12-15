package assistant

import (
	"fmt"
	"testing"
)

func TestSliceTurnsPageSupportsDefaultBeforeAfterAndAround(t *testing.T) {
	turns := make([]ChatTurnRecord, 50)
	for i := range turns {
		turns[i] = ChatTurnRecord{
			TurnIndex:     i + 1,
			MessageID:     fmt.Sprintf("m_%02d", i+1),
			CreatedAt:     int64(1700000000000 + i*60000),
			UserText:      fmt.Sprintf("问题 %d", i+1),
			AssistantText: fmt.Sprintf("回答 %d", i+1),
		}
	}

	// Default returns latest 10 turns
	latest, hasOlder, hasNewer, _ := sliceTurnsPage(turns, "", "", "", 10)
	if len(latest) != 10 || latest[0].MessageID != "m_41" || latest[9].MessageID != "m_50" || !hasOlder || hasNewer {
		t.Fatalf("unexpected default page: len=%d first=%s last=%s older=%v newer=%v", len(latest), latest[0].MessageID, latest[9].MessageID, hasOlder, hasNewer)
	}

	// Before cursor returns 10 strictly older turns
	older, hasOlder, hasNewer, _ := sliceTurnsPage(turns, "m_41", "", "", 10)
	if len(older) != 10 || older[0].MessageID != "m_31" || older[9].MessageID != "m_40" || !hasOlder || !hasNewer {
		t.Fatalf("unexpected before page: len=%d first=%s last=%s older=%v newer=%v", len(older), older[0].MessageID, older[9].MessageID, hasOlder, hasNewer)
	}

	// After cursor returns 10 strictly newer turns
	newer, hasOlder, hasNewer, _ := sliceTurnsPage(turns, "", "m_20", "", 10)
	if len(newer) != 10 || newer[0].MessageID != "m_21" || newer[9].MessageID != "m_30" || !hasOlder || !hasNewer {
		t.Fatalf("unexpected after page: len=%d first=%s last=%s older=%v newer=%v", len(newer), newer[0].MessageID, newer[9].MessageID, hasOlder, hasNewer)
	}

	// Around cursor centers window around m_12
	around, hasOlder, hasNewer, anchor := sliceTurnsPage(turns, "", "", "m_12", 10)
	if len(around) != 10 || anchor != "m_12" || around[0].MessageID != "m_07" || around[9].MessageID != "m_16" || !hasOlder || !hasNewer {
		t.Fatalf("unexpected around page: len=%d first=%s last=%s anchor=%s older=%v newer=%v", len(around), around[0].MessageID, around[9].MessageID, anchor, hasOlder, hasNewer)
	}
}
