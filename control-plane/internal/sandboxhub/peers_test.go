package sandboxhub

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"
)

// other is a panel that has the node, seen from the panel that does not.
type other struct {
	hub  *Hub
	tell func()
	t    *testing.T
	down bool
}

func (o *other) Nodes() []string { return []string{"n"} }

func (o *other) Dial(context.Context, string) (Socket, error) {
	if o.down {
		return nil, errors.New("no answer")
	}
	here, there, end := make(chan []byte, 64), make(chan []byte, 64), make(chan struct{})
	ctx, cancel := context.WithCancel(o.t.Context())
	o.t.Cleanup(cancel)
	go func() {
		_ = o.hub.Relay(ctx, "n", pipe{in: here, out: there}, o.tell)
		close(end)
	}()
	return pipe{in: there, out: here, end: end}, nil
}

func TestAnotherPanelHasTheNode(t *testing.T) {
	first, second := New(), New()
	node := connect(t, first, func([]byte) {})
	told := make(chan struct{}, 4)
	second.SetPeers(&other{hub: first, t: t, tell: func() { told <- struct{}{} }})
	if !second.Connected("n") || !slices.Equal(second.Nodes(), []string{"n"}) {
		t.Fatal("the second panel does not know the node")
	}

	// A stream of each panel at the same time, with the same number in their own side.
	mine, err := first.Open("n", map[string]string{"op": "mine"})
	if err != nil {
		t.Fatal(err)
	}
	node.gets(kindOpen, mine.id, `{"op":"mine"}`)
	theirs, err := second.Open("n", map[string]string{"op": "theirs"})
	if err != nil {
		t.Fatal(err)
	}
	node.gets(kindOpen, 2, `{"op":"theirs"}`)
	if err := theirs.Send(t.Context(), []byte("keys")); err != nil {
		t.Fatal(err)
	}
	node.gets(kindData, 2, "\x00keys")
	node.says(kindData, 2, "\x01for the second")
	node.says(kindData, 1, "\x00for the first")
	if chunk, err := theirs.Next(t.Context()); err != nil || string(chunk.Data) != "for the second" || chunk.Channel != Stderr {
		t.Errorf("%q %v", chunk.Data, err)
	}
	if chunk, err := mine.Next(t.Context()); err != nil || string(chunk.Data) != "for the first" {
		t.Errorf("%q %v", chunk.Data, err)
	}
	node.says(kindResult, 2, `{"code":7}`)
	var end struct{ Code int }
	if err := theirs.Result(t.Context(), &end); err != nil || end.Code != 7 {
		t.Errorf("%v %v", end, err)
	}

	// The window is from end to end: the node gets it when the second panel reads.
	large, err := second.Open("n", map[string]string{"op": "large"})
	if err != nil {
		t.Fatal(err)
	}
	node.gets(kindOpen, 3, `{"op":"large"}`)
	part := "\x00" + string(bytes.Repeat([]byte("x"), maxPayload))
	for range Window/(maxPayload+chunkCost) - 1 {
		node.says(kindData, 3, part)
	}
	for range 3 {
		if _, err := large.Next(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case message := <-node.out:
		if message[0] != kindWindow || message[4] != 3 {
			t.Errorf("the node got %v", message[:5])
		}
	case <-time.After(2 * time.Second):
		t.Error("the node did not get the window")
	}
	large.Close()
	for {
		message := <-node.out
		if message[0] == kindReset && message[4] == 3 {
			break
		}
	}

	// A list is an order for the panel of the node.
	if err := second.Tell("n", func() (any, error) { t.Error("it made the list itself"); return nil, nil }); err != nil {
		t.Error(err)
	}
	select {
	case <-told:
	case <-time.After(time.Second):
		t.Error("the first panel did not send the list")
	}
	changed := second.Changed()
	first.Signal()
	select {
	case <-changed:
	case <-time.After(time.Second):
		t.Error("the second panel does not know that something changed")
	}
}

func TestAPanelThatIsGone(t *testing.T) {
	first, second := New(), New()
	node := connect(t, first, func([]byte) {})
	peers := &other{hub: first, t: t, tell: func() {}}
	second.SetPeers(peers)
	stream, err := second.Open("n", map[string]string{"op": "x"})
	if err != nil {
		t.Fatal(err)
	}
	close(node.in) // The node leaves, or its panel does.
	if _, err := stream.Next(t.Context()); err == nil {
		t.Error("a stream of a node that is gone goes on")
	}
	if err := stream.Result(t.Context(), &struct{}{}); err == nil || errors.Is(err, io.EOF) {
		var said struct{ Error string }
		if stream.Result(t.Context(), &said); said.Error == "" {
			t.Errorf("no reason: %v", err)
		}
	}
	peers.down = true
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if _, err = second.Open("n", map[string]string{"op": "x"}); errors.Is(err, ErrOffline) {
			break
		}
	}
	if !errors.Is(err, ErrOffline) {
		t.Errorf("without the first panel: %v", err)
	}
	// The node comes to this panel.
	connect(t, second, func([]byte) {})
	if _, err := second.Open("n", map[string]string{"op": "x"}); err != nil {
		t.Errorf("the node is here now: %v", err)
	}
}

func (a *agent) gets(kind byte, stream uint32, body string) {
	a.t.Helper()
	if id, got := a.hears(kind); id != stream || string(got) != body {
		a.t.Errorf("the node got %d %q, and not %d %q", id, got, stream, body)
	}
}
