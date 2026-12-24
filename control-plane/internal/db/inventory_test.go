package db

import (
	"fmt"
	"testing"
)

func TestInventoryVersionAdvance(t *testing.T) {
	stored := inventoryVersion{bootID: "b2", sequence: 5, retired: []string{"b1"}}
	for _, tc := range []struct {
		name string
		boot string
		seq  int64
		want bool
	}{
		{"next sequence", "b2", 6, true},
		{"gap in sequence", "b2", 60, true},
		{"same sequence", "b2", 5, false},
		{"older sequence", "b2", 4, false},
		{"new boot starts at 1", "b3", 1, true},
		{"replaced boot, even with a high sequence", "b1", 999, false},
		{"no boot id", "", 6, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := stored.advance(NodeInventory{BootID: tc.boot, Sequence: tc.seq})
			if ok != tc.want {
				t.Fatalf("accepted = %v, want %v", ok, tc.want)
			}
			if ok && (got.bootID != tc.boot || got.sequence != tc.seq) {
				t.Fatalf("stored %+v", got)
			}
		})
	}
}

func TestInventoryVersionForgetsVeryOldBoots(t *testing.T) {
	var version inventoryVersion
	for i := range maxRetiredBoots + 5 {
		version, _ = version.advance(NodeInventory{BootID: fmt.Sprint("b", i), Sequence: 1})
	}
	if len(version.retired) != maxRetiredBoots {
		t.Fatalf("retired = %v", version.retired)
	}
}
