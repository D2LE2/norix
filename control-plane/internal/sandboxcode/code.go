// Package sandboxcode has the programs that run pieces of code in a sandbox and keep their variables (#438), and reads
// what they answer. What comes from there was written by the code of somebody: it is data.
package sandboxcode

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

//go:embed kernel.py
var pythonKernel string

//go:embed client.py
var pythonClient string

//go:embed kernel.mjs
var nodeKernel string

//go:embed client.mjs
var nodeClient string

// Folder is in the sandbox, for the programs, their sockets and the large answers.
const Folder = "/tmp/.norix-code"

// How the first program of `Run` ends when it could not ask.
const (
	NoLanguage = 96
	NoKernel   = 97
	KernelGone = 98
)

// Language is python or javascript.
type Language struct {
	Name, program, kernel, client string
	kernelFile, clientFile        string
	flags                         []string
}

var languages = map[string]Language{
	"python":     {Name: "python", program: "python3", kernel: pythonKernel, client: pythonClient, kernelFile: "kernel.py", clientFile: "client.py", flags: []string{"-u"}},
	"javascript": {Name: "javascript", program: "node", kernel: nodeKernel, client: nodeClient, kernelFile: "kernel.mjs", clientFile: "client.mjs", flags: []string{"--no-warnings", "--expose-internals"}},
}

var contextName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// Find gives the language, and the whole name of a context: each language has its own.
func Find(language, context string) (Language, string, error) {
	if language == "" {
		language = "python"
	}
	if context == "" {
		context = "main"
	}
	found, ok := languages[language]
	if !ok {
		return found, "", fmt.Errorf("the language is python or javascript")
	}
	if !contextName.MatchString(context) {
		return found, "", fmt.Errorf("the name of a context has at most 40 letters from a to z, numbers and dashes")
	}
	return found, found.Name + "-" + context, nil
}

// Run is the command that takes the code from its input. With `wait`, the kernel is starting.
func (l Language) Run(name, mark string, wait bool) []string {
	ready := "[ -S \"$1/$2.sock\" ] || exit 97"
	if wait {
		ready = "n=0; while [ ! -S \"$1/$2.sock\" ]; do n=$((n+1)); [ $n -lt 100 ] || exit 97; sleep 0.1; done"
	}
	script := fmt.Sprintf(`command -v %[1]s >/dev/null 2>&1 || exit 96; [ -f "$1/%[2]s" ] || exit 97; %[3]s; exec %[1]s "$1/%[2]s" "$@"`, l.program, l.clientFile, ready)
	return []string{"/bin/sh", "-c", script, "code", Folder, name, mark}
}

// Install is the command that saves the programs, which come in its input. It takes away what a kernel of this name left.
func (l Language) Install(name string) (command []string, input []byte) {
	// Without "head" or "sed": some of them read more of a pipe than what they show. Another context can use the files
	// of before in the meantime, so the new ones take their place at once.
	const next = "---- the client ----"
	script := fmt.Sprintf(`umask 077; mkdir -p "$1" && cd "$1" || exit 1; rm -f "$3.sock" "$3.pid"; k="%[1]s.$$"; c="%[2]s.$$"; f="$k"
while IFS= read -r line; do [ "$line" != "$2" ] || { f="$c"; continue; }; printf '%%s\n' "$line" >>"$f" || exit 1; done
mv "$k" "%[1]s" && mv "$c" "%[2]s"`, l.kernelFile, l.clientFile)
	return []string{"/bin/sh", "-c", script, "code", Folder, next, name}, []byte(l.kernel + next + "\n" + l.client)
}

// Start is the command of the kernel, which stays.
func (l Language) Start(name string) []string {
	return append(append([]string{l.program}, l.flags...), Folder+"/"+l.kernelFile, Folder, name)
}

// Stop ends a kernel, with its variables.
func (l Language) Stop(name string) []string { return l.Run(name, "stop", false) }

// Table is a list of rows that the code had, such as a DataFrame.
type Table struct {
	Columns      []string          `json:"columns"`
	Rows         []json.RawMessage `json:"rows"`
	Index        []string          `json:"index"`
	TotalRows    int64             `json:"totalRows"`
	TotalColumns int32             `json:"totalColumns"`
}

// Event is one thing of the answer: only one field has something.
type Event struct {
	Output *struct {
		Data   map[string]string `json:"data"`
		Table  *Table            `json:"table"`
		Result bool              `json:"result"`
	} `json:"output"`
	Error *struct{ Name, Value, Traceback string } `json:"error"`
	Done  *struct{ Count, Milliseconds int64 }     `json:"done"`
	File  string                                   `json:"file"`
}

const (
	mostEvent = 32 << 10
	opening   = "\x1b]7777;"
)

// Reader takes the events out of the output of the client.
type Reader struct {
	mark string
	held []byte
}

func NewReader(mark string) *Reader { return &Reader{mark: opening + mark + ";"} }

// Read returns the text before, and the events, in order: each one goes after the text with its place.
func (r *Reader) Read(data []byte) (text [][]byte, events []Event) {
	r.held = append(r.held, data...)
	for {
		at := bytes.Index(r.held, []byte(r.mark))
		if at < 0 {
			// The start of a mark waits for the rest.
			keep := 0
			for n := min(len(r.mark)-1, len(r.held)); n > 0; n-- {
				if strings.HasPrefix(r.mark, string(r.held[len(r.held)-n:])) {
					keep = n
					break
				}
			}
			text = append(text, bytes.Clone(r.held[:len(r.held)-keep]))
			r.held = bytes.Clone(r.held[len(r.held)-keep:])
			return text, events
		}
		rest := r.held[at+len(r.mark):]
		end := bytes.IndexByte(rest, 7)
		if end < 0 && len(rest) <= mostEvent {
			text = append(text, bytes.Clone(r.held[:at]))
			r.held = bytes.Clone(r.held[at:])
			return text, events
		}
		if end < 0 {
			end = len(rest) // It is not one of ours.
		}
		var event Event
		if plain, err := base64.StdEncoding.DecodeString(string(rest[:end])); err == nil && json.Unmarshal(plain, &event) == nil {
			text, events = append(text, bytes.Clone(r.held[:at])), append(events, event)
		} else {
			text, events = append(text, bytes.Clone(r.held[:at])), append(events, Event{})
		}
		r.held = bytes.Clone(rest[min(end+1, len(rest)):])
	}
}

// Rest is what was waiting for a mark that did not come.
func (r *Reader) Rest() []byte { return r.held }
