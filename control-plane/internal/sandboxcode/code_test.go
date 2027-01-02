package sandboxcode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReader(t *testing.T) {
	const all = "one\x1b]7777;M;eyJmaWxlIjoiTS0xIn0=\x07two\x1b]0;title\x07\x1b]7777;other;x\x07end\x1b]77"
	for size := 1; size <= len(all); size++ {
		r, text, files := NewReader("M"), "", []string{}
		for rest := []byte(all); len(rest) > 0; {
			n := min(size, len(rest))
			texts, events := r.Read(rest[:n])
			rest = rest[n:]
			for i, part := range texts {
				text += string(part)
				if i < len(events) {
					text += "|"
					files = append(files, events[i].File)
				}
			}
		}
		text += string(r.Rest())
		if want := "one|two\x1b]0;title\x07\x1b]7777;other;x\x07end\x1b]77"; text != want || len(files) != 1 || files[0] != "M-1" {
			t.Fatalf("in parts of %d: %q %q", size, text, files)
		}
	}
	r := NewReader("M")
	r.Read([]byte("\x1b]7777;M;"))
	r.Read(bytes.Repeat([]byte("A"), mostEvent+1))
	if len(r.held) > mostEvent {
		t.Errorf("an event without end keeps %d bytes", len(r.held))
	}
}

func TestNames(t *testing.T) {
	if _, name, err := Find("", ""); err != nil || name != "python-main" {
		t.Errorf("%q %v", name, err)
	}
	for _, bad := range [][2]string{{"ruby", ""}, {"python", "../x"}, {"python", "A"}, {"python", strings.Repeat("a", 41)}, {"python", "-a"}} {
		if _, _, err := Find(bad[0], bad[1]); err == nil {
			t.Errorf("%v is good", bad)
		}
	}
}

// The programs themselves, where this computer has the language. TestLiveSandboxCode runs them in a sandbox.
func TestKernels(t *testing.T) {
	type want struct{ code, shows string }
	for language, pieces := range map[string][]want{
		"python": {
			{"x = 41; print('hola ñ')", "hola ñ\n"},
			{"x + 1", `result:{"text/plain":"42"}`},
			{"def f(n):\n    return 1 / n\nf(0)", "error:ZeroDivisionError:division by zero:line 2, in f"},
			{"import os; os.system('echo from a program')\nNone", "from a program\n"},
			{"!echo $((40+5))", "45\n"},
			{"import asyncio\nawait asyncio.sleep(0)\n'waited'", "result:{\"text/plain\":\"'waited'\"}"},
			{"raise SystemExit(3)", "error:SystemExit:3"},
			{"x = ", "error:SyntaxError"},
			{"x", `result:{"text/plain":"41"}`},
			{"x;", ""},
			{"class Page:\n    def _repr_html_(self): return '<b>hi</b>'\ndisplay(Page())\nprint('after')", `"text/html":`},
		},
		"javascript": {
			{"const x = 41; console.log('hola ñ')", "hola ñ\n"},
			{"const x = 42; x", `result:{"text/plain":"42"}`},
			{"null.x", "error:TypeError:Cannot read properties of null"},
			{"import { basename as last } from 'node:path'\nlast('/a/b')", "result:{\"text/plain\":\"'b'\"}"},
			{"await new Promise((r) => setTimeout(r, 5)); const y = 'waited'; y", "'waited'"},
			{"y", "'waited'"},
			{"x =", "error:SyntaxError"},
			{"display({ 'image/png': Buffer.from('png') })", `output:{"image/png":"cG5n"}`},
			{"[{ a: 1 }, { a: null, b: 'c' }]", `table:["a","b"]:[1,null][null,"c"]`},
		},
	} {
		t.Run(language, func(t *testing.T) {
			l, _, _ := Find(language, "")
			if _, err := exec.LookPath(l.program); err != nil {
				t.Skip(l.program + " is not here")
			}
			folder := t.TempDir()
			for name, text := range map[string]string{l.kernelFile: l.kernel, l.clientFile: l.client} {
				if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			kernel := exec.Command(l.program, append(l.flags, filepath.Join(folder, l.kernelFile), folder, "one")...)
			kernel.Stderr = os.Stderr
			if err := kernel.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = kernel.Process.Kill(); _ = kernel.Wait() }()
			for range 100 {
				if _, err := os.Stat(filepath.Join(folder, "one.sock")); err == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			run := func(code string, limit time.Duration) (string, error) {
				client := exec.Command(l.program, filepath.Join(folder, l.clientFile), folder, "one", "M")
				client.Stdin = strings.NewReader(code)
				var out bytes.Buffer
				client.Stdout, client.Stderr = &out, &out
				if err := client.Start(); err != nil {
					t.Fatal(err)
				}
				timer := time.AfterFunc(limit, func() { _ = client.Process.Kill() })
				defer timer.Stop()
				err := client.Wait()
				texts, events := NewReader("M").Read(out.Bytes())
				shown := ""
				for i, text := range texts {
					shown += string(text)
					if i >= len(events) {
						continue
					}
					if o := events[i].Output; o != nil {
						data, _ := json.Marshal(o.Data)
						if shown += "output:" + string(data); o.Result {
							shown += "result:" + string(data)
						}
						if o.Table != nil {
							columns, _ := json.Marshal(o.Table.Columns)
							shown += "table:" + string(columns) + ":" + string(bytes.Join(raw(o.Table.Rows), nil))
						}
					}
					if e := events[i].Error; e != nil {
						shown += fmt.Sprintf("error:%s:%s:%s", e.Name, e.Value, e.Traceback)
					}
				}
				return shown, err
			}
			for _, it := range pieces {
				shown, err := run(it.code, 10*time.Second)
				for part := range strings.SplitSeq(it.shows, ":line ") { // An error has its line.
					if err != nil || !strings.Contains(shown, part) {
						t.Errorf("%s\nshows %q, %v, without %q", it.code, shown, err, part)
					}
				}
				if it.shows == "" && shown != "" {
					t.Errorf("%s\nshows %q", it.code, shown)
				}
			}
			// One without an end stops, and the variables stay.
			for _, forever := range map[string][]string{"python": {"while True: pass", "import time\ntime.sleep(100)"}, "javascript": {"while (true) {}", "await new Promise(() => {})"}}[language] {
				if _, err := run(forever, time.Second); err == nil {
					t.Errorf("%s ended well", forever)
				}
				if shown, err := run("x", 10*time.Second); err != nil || !strings.Contains(shown, "4") {
					t.Errorf("after %s: %q %v", forever, shown, err)
				}
			}
			if shown, err := run("print('y' * 30000)\nconsole = None", 10*time.Second); language == "python" && (err != nil || len(shown) < 30000) {
				t.Errorf("a long output: %d %v", len(shown), err)
			}
		})
	}
}

func raw(rows []json.RawMessage) (out [][]byte) {
	for _, row := range rows {
		out = append(out, row)
	}
	return out
}

func TestInstall(t *testing.T) {
	for name, l := range languages {
		command, input := l.Install("one")
		command[4] = t.TempDir() + "/folder"
		install := exec.Command(command[0], command[1:]...)
		install.Stdin = bytes.NewReader(input)
		if out, err := install.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		for file, want := range map[string]string{l.kernelFile: l.kernel, l.clientFile: l.client} {
			if got, err := os.ReadFile(filepath.Join(command[4], file)); err != nil || string(got) != want {
				t.Errorf("%s is another one: %v", file, err)
			}
		}
	}
}
