package natsstream

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// server answers the greeting, and then `say` decides. The real one is in TestRealServer.
func server(t *testing.T, say func(line string, in *bufio.Reader, out net.Conn)) (address string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				fmt.Fprint(conn, "INFO {\"nonce\":\"abc\"}\r\n")
				in := bufio.NewReader(conn)
				for {
					line, err := in.ReadString('\n')
					if err != nil {
						return
					}
					say(strings.TrimSpace(line), in, conn)
				}
			}()
		}
	}()
	return "nats://" + listener.Addr().String()
}

func options(key string) Options {
	return Options{Key: key, Keep: 10, Dial: new(net.Dialer).DialContext}
}

// A server that wants to end the panel (#495): it gets an error, and no memory.
func TestBadServers(t *testing.T) {
	for name, bad := range map[string]string{
		"a huge message":      "MSG a 1 9000000000000000000\r\nx",
		"one that is large":   "MSG a 1 2000000000\r\nx",
		"less than nothing":   "MSG a 1 -5\r\nx",
		"headers that do not": "HMSG a 1 900 5\r\nx",
		"no sizes":            "MSG a\r\n",
		"a line without end":  strings.Repeat("x", 2*mostLine),
		"an error":            "-ERR 'Stale Connection'\r\n",
	} {
		address := server(t, func(line string, _ *bufio.Reader, out net.Conn) {
			if line == "PING" {
				fmt.Fprint(out, "PONG\r\n")
			} else if strings.HasPrefix(line, "PUB") {
				fmt.Fprint(out, bad)
				_ = out.Close()
			}
		})
		conn, err := Connect(t.Context(), address, options(""))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := conn.Request("a", nil); err == nil {
			t.Errorf("%s: no error", name)
		}
		conn.Close()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	silent := server(t, func(string, *bufio.Reader, net.Conn) {})
	start := time.Now()
	if _, err := Connect(ctx, silent, options("")); err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("one that says nothing: %v in %s", err, time.Since(start))
	}
	refuses := server(t, func(line string, _ *bufio.Reader, out net.Conn) {
		if line == "PING" {
			fmt.Fprint(out, "-ERR 'Authorization Violation'\r\n")
		}
	})
	if _, err := Connect(t.Context(), refuses, options("x")); err == nil || !strings.Contains(err.Error(), "Authorization Violation") {
		t.Errorf("one that refuses: %v", err)
	}
}

func TestKeys(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	raw := append([]byte{18<<3 | 20<<3>>5, 0}, append(seed, 0, 0)...)
	creds := "-----BEGIN NATS USER JWT-----\nthe.jwt\n------END NATS USER JWT------\n\n-----BEGIN USER NKEY SEED-----\n" +
		base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw) + "\n------END USER NKEY SEED------\n"
	hello := map[string]any{}
	if err := addKey(hello, creds, "abc"); err != nil || hello["jwt"] != "the.jwt" {
		t.Fatalf("a .creds: %v %v", hello, err)
	}
	signature, err := base64.RawURLEncoding.DecodeString(hello["sig"].(string))
	if err != nil || !ed25519.Verify(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey), []byte("abc"), signature) {
		t.Errorf("its signature: %v", err)
	}
	if err := addKey(map[string]any{}, "-----BEGIN NATS USER JWT-----\nx\n-----", "abc"); err == nil {
		t.Error("half of a .creds")
	}
	for key, want := range map[string]string{"": "{}", "me:se:cret": `{"pass":"se:cret","user":"me"}`, "token": `{"auth_token":"token"}`} {
		hello := map[string]any{}
		err := addKey(hello, key, "")
		if got, _ := json.Marshal(hello); err != nil || string(got) != want {
			t.Errorf("%q: %s %v", key, got, err)
		}
	}
}

// With NORIX_SMOKE_NATS: test/smoke/sandboxes.sh starts one.
func TestRealServer(t *testing.T) {
	address := os.Getenv("NORIX_SMOKE_NATS")
	if address == "" {
		t.Skip("NORIX_SMOKE_NATS required")
	}
	conn, err := Connect(t.Context(), address, options(os.Getenv("NORIX_SMOKE_NATS_TOKEN")))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, retention := range []string{"limits", "workqueue"} {
		stream := "REAL" + strings.ToUpper(retention)
		must(conn.API("STREAM.CREATE."+stream, map[string]any{"name": stream, "subjects": []string{stream + ".>"}, "retention": retention, "storage": "memory", "num_replicas": 1}, nil))
		defer func() { _ = conn.API("STREAM.DELETE."+stream, nil, nil) }()
		send := func(text string) {
			t.Helper()
			_, err := conn.Request(stream+".a", []byte(text))
			must(err)
		}
		settings := Settings{Stream: stream, Name: "norix-1", Subject: stream + ".a", From: time.Now().Add(-time.Minute), Batch: 2, AnswerIn: 30 * time.Second, ForgetAfter: time.Hour}
		queue, err := conn.Consume(settings)
		must(err)
		start := time.Now()
		if none, err := queue.Next(time.Second); err != nil || len(none) != 0 || time.Since(start) > 3*time.Second {
			t.Errorf("nothing: %v %v", none, err)
		}
		for _, text := range []string{"one", "two", "a text that is long"} {
			send(text)
		}
		first := map[string]Delivery{}
		read := func(count int) (got []Delivery) {
			t.Helper()
			for end := time.Now().Add(10 * time.Second); len(got) < count && time.Now().Before(end); {
				some, err := queue.Next(time.Second)
				must(err)
				got = append(got, some...)
			}
			return got
		}
		for _, one := range read(3) {
			first[string(one.Data)] = one
		}
		if len(first) != 3 || first["one"].Cut || !first["a text tha"].Cut || first["one"].Sequence != "1" || first["two"].Sequence != "2" {
			t.Fatalf("%s: what came: %+v", retention, first)
		}
		must(first["one"].Done())
		must(first["a text tha"].Drop("too long"))
		must(first["two"].Back(100 * time.Millisecond))
		if again := read(1); len(again) != 1 || again[0].Sequence != "2" || again[0].Time != first["two"].Time {
			t.Errorf("%s: it does not come again: %+v", retention, again)
		} else {
			must(again[0].Done())
		}
		_, err = conn.Consume(settings) // Another panel, or the same one later.
		must(err)
		var info struct {
			Pending int `json:"num_ack_pending"`
			Left    int `json:"num_pending"`
		}
		must(conn.API("CONSUMER.INFO."+stream+".norix-1", nil, &info))
		if info.Pending != 0 || info.Left != 0 {
			t.Errorf("%s: %+v", retention, info)
		}
	}
	if _, err := conn.Consume(Settings{Stream: "NOTHING", Name: "x", Batch: 1}); err == nil || !strings.Contains(err.Error(), "stream not found") {
		t.Errorf("a stream that does not exist: %v", err)
	}
	if _, err := Connect(t.Context(), address, options("wrong")); err == nil {
		t.Error("a wrong token")
	}
}
