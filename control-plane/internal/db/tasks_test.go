package db

import (
	"errors"
	"testing"
)

func TestPanelTasksEndWithTheirRequest(t *testing.T) {
	var list panelTaskList
	first := list.start("org", "panel_backup")
	if got := list.list("org"); len(got) != 1 || got[0].Fail || got[0].Step != "running" {
		t.Fatalf("running: %+v", got)
	}
	if got := list.list("other"); len(got) != 0 {
		t.Fatalf("another organization sees %+v", got)
	}
	first(errors.New("disk full"))
	if got := list.list("org"); len(got) != 1 || !got[0].Fail || got[0].Detail != "disk full" {
		t.Fatalf("failed: %+v", got)
	}
	second := list.start("org", "panel_backup")
	if got := list.list("org"); len(got) != 1 || got[0].Fail {
		t.Fatalf("a new attempt replaces the failed one: %+v", got)
	}
	second(nil)
	if got := list.list("org"); len(got) != 0 {
		t.Fatalf("finished: %+v", got)
	}
}
