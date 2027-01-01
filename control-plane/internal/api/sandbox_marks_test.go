package api

import (
	"testing"
	"time"
)

func TestAMarkBetweenPanelsIsForOneCall(t *testing.T) {
	marks := usedMarks{used: map[string]time.Time{"old": time.Now().Add(-time.Hour)}}
	if !marks.first("a") || marks.first("a") || !marks.first("b") {
		t.Error("a mark was good twice, or a new one was not good")
	}
	if _, there := marks.used["old"]; there {
		t.Error("the old ones stay for ever")
	}
}
