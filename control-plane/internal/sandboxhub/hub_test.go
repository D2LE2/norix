package sandboxhub

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"time"
)

// pipe is a socket in memory.
type pipe struct {
	in, out chan []byte
	end     chan struct{} // Closed when the other side is gone. Nil: never.
}

func (p pipe) Read(ctx context.Context) ([]byte, error) {
	select {
	case message, ok := <-p.in:
		if !ok {
			return nil, io.EOF
		}
		return message, nil
	case <-p.end:
		select {
		case message := <-p.in: // What it said before.
			return message, nil
		default:
			return nil, io.EOF
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p pipe) Write(ctx context.Context, message []byte) error {
	select {
	case p.out <- message:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type agent struct {
	t *testing.T
	pipe
}

func connect(t *testing.T, hub *Hub, control func([]byte)) *agent {
	a := &agent{t, pipe{in: make(chan []byte, 64), out: make(chan []byte, 64)}}
	before := hub.conn("n")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { _ = hub.Serve(ctx, "n", a.pipe, control); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for end := time.Now().Add(time.Second); hub.conn("n") == before; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not connected")
		}
	}
	return a
}

func (a *agent) says(kind byte, id uint32, body string) {
	a.in <- append(binary.BigEndian.AppendUint32([]byte{kind}, id), body...)
}

func (a *agent) hears(kind byte) (uint32, []byte) {
	a.t.Helper()
	for {
		select {
		case message := <-a.out:
			if message[0] == kind {
				return binary.BigEndian.Uint32(message[1:5]), message[5:]
			}
		case <-time.After(time.Second):
			a.t.Fatalf("nothing of kind %d", kind)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestACommand(t *testing.T) {
	hub, told := New(), make(chan string, 1)
	a := connect(t, hub, func(body []byte) { told <- string(body) })
	a.says(kindControl, 0, "report")
	if got := <-told; got != "report" {
		t.Fatal(got)
	}
	stream, err := hub.Open("n", map[string]string{"op": "exec"})
	must(t, err)
	defer stream.Close()
	id, body := a.hears(kindOpen)
	if string(body) != `{"op":"exec"}` {
		t.Fatalf("open %s", body)
	}
	must(t, stream.Send(t.Context(), []byte("in")))
	if _, data := a.hears(kindData); string(data) != "\x00in" {
		t.Fatalf("data %q", data)
	}
	must(t, stream.End())
	a.hears(kindEnd)
	a.says(kindData, id, "\x00out")
	a.says(kindData, id, "\x01err")
	a.says(kindResult, id, `{"code":3}`)
	for _, want := range []Chunk{{0, []byte("out")}, {Stderr, []byte("err")}} {
		got, err := stream.Next(t.Context())
		if err != nil || got.Channel != want.Channel || !bytes.Equal(got.Data, want.Data) {
			t.Fatalf("%+v %v", got, err)
		}
	}
	var result struct{ Code int }
	must(t, stream.Result(t.Context(), &result))
	if result.Code != 3 {
		t.Fatalf("%+v", result)
	}
}

// A slow side stops its own stream, and not the others.
func TestTheWindow(t *testing.T) {
	hub := New()
	a := connect(t, hub, func([]byte) {})
	slow, err := hub.Open("n", 1)
	must(t, err)
	defer slow.Close()
	id, _ := a.hears(kindOpen)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := slow.Send(ctx, make([]byte, Window+1)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("it sent more than the window: %v", err)
	}
	other, err := hub.Open("n", 2)
	must(t, err)
	defer other.Close()
	must(t, other.Send(t.Context(), []byte("x")))
	a.says(kindWindow, id, "\x00\x00\x01\x00")
	must(t, slow.Send(t.Context(), []byte("y")))

	// This side gives space when somebody reads, and stops a node that does not wait.
	part := "\x00" + string(make([]byte, Window/4))
	a.says(kindData, id, part)
	_, err = slow.Next(t.Context())
	must(t, err)
	if _, more := a.hears(kindWindow); binary.BigEndian.Uint32(more) != Window/4+chunkCost {
		t.Fatalf("window %v", more)
	}
	for range 5 {
		a.says(kindData, id, part)
	}
	// Nobody reads now, so the last part does not fit.
	limit, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	must(t, slow.wait(limit, func() bool { return slow.over }))
	var result any
	if err := slow.Result(limit, &result); err == nil {
		t.Fatal("it took more than the window")
	}
}

// Each message counts more than its bytes: a program that writes one by one does not fill the memory.
func TestManySmallMessages(t *testing.T) {
	hub := New()
	a := connect(t, hub, func([]byte) {})
	stream, err := hub.Open("n", 1)
	must(t, err)
	defer stream.Close()
	id, _ := a.hears(kindOpen)
	for range Window/(chunkCost+1) + 1 {
		a.says(kindData, id, "\x00x")
	}
	limit, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	must(t, stream.wait(limit, func() bool { return stream.over }))
	if _, err := hub.Open("n", string(make([]byte, maxOpen))); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a large operation: %v", err)
	}
}

func TestACutEndsTheStreams(t *testing.T) {
	hub := New()
	if _, err := hub.Open("n", 1); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
	a := connect(t, hub, func([]byte) {})
	stream, err := hub.Open("n", 1)
	must(t, err)
	// The agent is back before this side knows that the first one ended.
	b := connect(t, hub, func([]byte) {})
	close(a.in)
	if _, err := stream.Next(t.Context()); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
	again, err := hub.Open("n", 2)
	must(t, err)
	b.hears(kindOpen)
	again.Close()
	b.hears(kindReset)
	if _, err := again.Next(t.Context()); err == nil {
		t.Fatal("closed, and it still reads")
	}
}
