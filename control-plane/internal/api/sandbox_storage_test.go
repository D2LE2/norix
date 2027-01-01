package api

import (
	"bytes"
	"testing"
)

func TestTheLinesOfANode(t *testing.T) {
	var lines nodeLines
	var got [][]byte
	text := []byte("{\"part\":1}\n{\"part\":2}\n")
	for i := range text { // One byte each time.
		whole, err := lines.add(text[i : i+1])
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, whole...)
	}
	both, err := lines.add([]byte("a\nb\nc"))
	if err != nil || len(got) != 2 || string(got[1]) != `{"part":2}` || len(both) != 2 || string(both[1]) != "b" || string(lines.rest) != "c" {
		t.Errorf("%q %q %q %v", got, both, lines.rest, err)
	}
	if _, err := lines.add(bytes.Repeat([]byte("x"), 4<<20)); err == nil {
		t.Error("a line without end")
	}
}
