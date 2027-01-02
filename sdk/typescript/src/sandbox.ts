import type { NorixClient } from "./index.ts";

/** Everything that the panel says of a sandbox: docs/reference/sandbox-api.md. */
export type SandboxData = {
  id: string;
  name: string;
  state: string;
  stateMessage?: string;
  tier?: string;
  isolation?: string;
  nodeName?: string;
  expiresAt?: string;
  egressMode?: string;
  egressAllow?: string[];
  secretNames?: string[];
  ports?: Port[];
  snapshotId?: string;
  volumes?: Mount[];
};

/** A volume, by its name or its id, in a folder. */
export type Mount = { volume: string; path: string };
/** A key that the node adds to the calls to http://<host>.norix:4180. The sandbox never has it. */
export type Credential = { host: string; header?: string; value?: string; allow?: string[] };

export type ScreenAction =
  | { kind: "move" | "click"; x: number; y: number; button?: "left" | "middle" | "right"; count?: number }
  | { kind: "drag"; x: number; y: number; toX: number; toY: number }
  | { kind: "scroll"; x: number; y: number; direction?: "up" | "down" | "left" | "right"; count?: number }
  /** A key is like Return, Escape or ctrl+l. */
  | { kind: "type" | "key"; text: string }
  | { kind: "wait"; milliseconds: number };

export type SandboxOptions = {
  projectId: string;
  name?: string;
  /** blank, python, node, go, or a template of yours: its name, or name@version. */
  template?: string;
  /** A coding agent for the terminal. It needs the key of a model in secrets. */
  agent?: string;
  ttlSeconds?: number;
  idleTimeoutSeconds?: number;
  cpu?: number;
  memoryMb?: number;
  diskMb?: number;
  isolation?: "best-available" | "require-gvisor" | "require-microvm" | "allow-container";
  egressMode?: "restricted" | "open" | "deny";
  /** What it can reach: "example.com", "*.example.com:443", "203.0.113.0/24". */
  egressAllow?: string[];
  env?: Record<string, string>;
  secrets?: Record<string, string>;
  /** Gives it a token to enter a cloud: "sts.amazonaws.com" for AWS. */
  identityAudience?: string;
  /** Start from this copy. The size and the isolation are the ones that it had, unless they are here. */
  snapshotId?: string;
  volumes?: Mount[];
  credentials?: Credential[];
  /** One of ListSandboxModels. Its key never enters the sandbox. */
  modelId?: string;
  /** Save what its commands and its terminals write, without its secrets. */
  record?: boolean;
  /** One of createSession(): the others of the session find it as <name>.session. */
  sessionId?: string;
  /** Start with a repository: "owner/name" of an account of Repositories, or a public address. */
  git?: { repository: string; ref?: string; path?: string };
  /** What happens after idleTimeoutSeconds: "pause" keeps the programs, and it is only for a micro-VM. */
  idleAction?: "stop" | "pause";
};

export type RunOptions = {
  env?: Record<string, string>;
  cwd?: string;
  stdin?: Uint8Array | string;
  /** 0: until it ends. */
  timeoutSeconds?: number;
  signal?: AbortSignal;
};

export type Output = { data: Uint8Array; error: boolean };
/** 124 with timedOut: it reached its limit of time. */
export type Exit = { exitCode: number; timedOut: boolean };
export type Result = Exit & { stdout: string; stderr: string };
export type CodeOutput = {
  /** By its type: text/plain, text/html, image/png… The code of the sandbox made it: do not trust a page. */
  data: Record<string, string>;
  table?: { columns: string[]; rows?: string[]; index?: string[]; totalRows?: string; totalColumns?: number };
  /** The value of the last line. */
  result?: boolean;
};
export type CodeResult = {
  stdout: string;
  stderr: string;
  outputs: CodeOutput[];
  error?: { name: string; value?: string; traceback?: string };
  end: { count?: string; milliseconds?: string; timedOut?: boolean; lost?: boolean; cut?: boolean };
};
export type File = { path: string; size: number; directory: boolean; modifiedAt: number; mode: number };
export type Port = { port: number; access: string; url?: string; token?: string; domain?: string };

export const encode = (data: Uint8Array | string) => {
  const bytes = typeof data === "string" ? new TextEncoder().encode(data) : data;
  let text = "";
  for (let i = 0; i < bytes.length; i += 8192) text += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return btoa(text);
};
const decode = (text: string) => Uint8Array.from(atob(text), (letter) => letter.charCodeAt(0));

/** A point where a sandbox can go back to. */
export interface Checkpoint {
  id: string;
  parentId?: string;
  label?: string;
  metadata?: Record<string, string>;
  memory?: boolean;
  state: string;
  current?: boolean;
}

export interface CheckpointOptions {
  metadata?: Record<string, string>;
  /** Without its programs. */
  filesOnly?: boolean;
  /** Delete the oldest ones after it, until this many are left. */
  keep?: number;
}

export class Sandbox {
  data: SandboxData;

  constructor(private readonly client: NorixClient, data: SandboxData) {
    this.data = data;
  }

  get id() {
    return this.data.id;
  }

  /** creating, running, stopping, stopped, failed, expired or deleted. */
  get state() {
    return this.data.state.replace("SANDBOX_STATE_", "").toLowerCase();
  }

  private call<T>(method: string, body: object = {}): Promise<T> {
    return this.client.connect(`v1.SandboxService/${method}`, { id: this.id, ...body });
  }

  private async change(method: string, body?: object): Promise<this> {
    this.data = (await this.call<{ sandbox: SandboxData }>(method, body)).sandbox;
    return this;
  }

  refresh = () => this.change("GetSandbox");
  /** Its files stay, and its programs end. */
  stop = () => this.change("StopSandbox");
  start = () => this.change("StartSandbox");
  /** Its programs stop where they are, and use no memory. Only in a micro-VM. */
  pause = () => this.change("PauseSandbox");
  resume = () => this.change("StartSandbox");
  /** The keys that the node adds to its calls. All of them: the others go away. */
  setCredentials = (credentials: Credential[]) => this.change("SetSandboxCredentials", { credentials });

  /** Others like this one, that go on from here. All of them, or none. */
  async fork(count = 1, options: { name?: string; filesOnly?: boolean; ttlSeconds?: number } = {}): Promise<Sandbox[]> {
    const { sandboxes } = await this.call<{ sandboxes: SandboxData[] }>("ForkSandbox", { count, ...options });
    return sandboxes.map((data) => new Sandbox(this.client, data));
  }

  /** A copy to start others from: createSandbox({ snapshotId: copy.id, … }). */
  async snapshot(name: string, options: { memory?: boolean; outside?: boolean; ttlSeconds?: number } = {}): Promise<{ id: string; name: string }> {
    return (await this.call<{ snapshot: { id: string; name: string } }>("SnapshotSandbox", { name, ...options })).snapshot;
  }

  /** What the screen of a browser or a desktop shows, a PNG. */
  async screen(): Promise<Uint8Array> {
    return Buffer.from((await this.client.sandboxApi<{ png: string }>("GetSandboxScreen", { id: this.id })).png, "base64");
  }

  /** Uses the mouse and the keyboard, and gives the screen after that. */
  async input(...actions: ScreenAction[]): Promise<Uint8Array> {
    const { screen } = await this.client.sandboxApi<{ screen: { png: string } }>("SendSandboxInput", { id: this.id, actions, screen: true });
    return Buffer.from(screen.png, "base64");
  }

  /** The path in the panel, and the token, of its browser (CDP) or of its server of tools (MCP). */
  openKit(): Promise<{ path: string; token: string }> {
    return this.client.sandboxApi("OpenSandboxKit", { id: this.id });
  }

  /** What changed in the repository that it started with, for `git apply`. */
  async diff(): Promise<Uint8Array> {
    return decode((await this.call<{ patch?: string }>("GetSandboxDiff")).patch ?? "");
  }

  /** Proposes the changes in a new branch. Look at diff() before. */
  async openPullRequest(title: string, options: { description?: string; branch?: string; into?: string } = {}): Promise<{ url: string; number: string; branch: string }> {
    return this.call("OpenSandboxPullRequest", { title, ...options });
  }

  /** A point to go back to with restore(). With `keep`, the oldest ones are deleted until that many are left. */
  async checkpoint(label = "", options: CheckpointOptions = {}): Promise<Checkpoint> {
    return (await this.call<{ checkpoint: Checkpoint }>("CreateSandboxCheckpoint", { label, ...options })).checkpoint;
  }

  /** The oldest first. `parentId` says after which one each one is. */
  async checkpoints(): Promise<Checkpoint[]> {
    return (await this.call<{ checkpoints?: Checkpoint[] }>("ListSandboxCheckpoints")).checkpoints ?? [];
  }

  /** Goes back to a checkpoint, or to the last one. What it has now is lost. */
  restore(checkpointId = ""): Promise<this> {
    return this.change("RestoreSandboxCheckpoint", { checkpointId });
  }

  /** A checkpoint before something that can go wrong. With `undoOnError`, an error inside also sends the sandbox back. */
  async step<T>(label: string, work: (point: Checkpoint) => Promise<T>, options: CheckpointOptions & { undoOnError?: boolean } = {}): Promise<T> {
    const { undoOnError, ...rest } = options;
    const point = await this.checkpoint(label, { keep: 20, ...rest });
    try {
      return await work(point);
    } catch (cause) {
      if (undoOnError) await this.restore(point.id);
      throw cause;
    }
  }

  /** Runs Python, or JavaScript, that keeps its variables for the next time. An error of the code is in `error`. */
  async runCode(code: string, options: { language?: "python" | "javascript"; context?: string; timeoutSeconds?: number; restart?: boolean } = {}): Promise<CodeResult> {
    const { stdout = "", stderr = "", outputs = [], end = {}, error } = await this.call<Partial<CodeResult>>("RunSandboxCode", { code, ...options });
    return { stdout, stderr, outputs, end, ...(error && { error }) };
  }

  /** A program in the background. It goes on when nobody looks. */
  async startProcess(command: string | string[], options: Pick<RunOptions, "env" | "cwd"> = {}): Promise<Process> {
    const { process } = await this.call<{ process: ProcessData }>("StartSandboxProcess", { command: argv(command), ...options });
    return new Process(this, process);
  }

  async processes(): Promise<Process[]> {
    const { processes = [] } = await this.call<{ processes?: ProcessData[] }>("ListSandboxProcesses");
    return processes.map((data) => new Process(this, data));
  }
  /** It ends that many seconds from now. */
  extend = (ttlSeconds: number) => this.change("ExtendSandbox", { ttlSeconds });
  setEgress = (egressAllow: string[], egressMode = "restricted") => this.change("SetSandboxEgress", { egressMode, egressAllow });
  destroy = async () => void (await this.call("DestroySandbox"));

  /** The output while the command runs. The last one is how it ended. */
  async *stream(command: string | string[], options: RunOptions = {}): AsyncGenerator<Output | Exit> {
    const body = {
      command: argv(command),
      env: options.env,
      cwd: options.cwd,
      stdin: options.stdin && encode(options.stdin),
      timeoutSeconds: options.timeoutSeconds,
    };
    let exit: Exit | undefined;
    for await (const { last, message } of await this.events("StreamExecSandbox", body, options.signal)) {
      if (last) {
        if (message.error) throw this.client.error(message.error);
        if (!exit) break;
        yield exit;
        return;
      }
      if (message.exit) exit = { exitCode: message.exit.code ?? 0, timedOut: message.exit.timedOut ?? false };
      else if (message.stdout ?? message.stderr) yield { data: decode(message.stdout ?? message.stderr!), error: !message.stdout };
    }
    throw new Error("the panel closed the connection before the command ended");
  }

  /** @internal */
  async events(method: string, more: object, signal?: AbortSignal) {
    const body = new TextEncoder().encode(JSON.stringify({ id: this.id, ...more }));
    const frame = new Uint8Array(5 + body.length);
    new DataView(frame.buffer).setUint32(1, body.length);
    frame.set(body, 5);
    return frames((await this.client.request("POST", `/api/v1.SandboxService/${method}`, frame, "application/connect+json", signal)).body!);
  }

  /** @internal */
  fail = (error: { code?: string; message?: string }) => this.client.error(error);
  /** @internal */
  ask = <T>(method: string, body: object) => this.call<T>(method, body);

  /** Runs a command and waits. A text goes to the shell, and a list is the program with its arguments. */
  async run(command: string | string[], options: RunOptions = {}): Promise<Result> {
    const [out, err] = [new TextDecoder(), new TextDecoder()];
    let [stdout, stderr] = ["", ""];
    for await (const part of this.stream(command, { timeoutSeconds: 60, ...options })) {
      if ("exitCode" in part) return { ...part, stdout: stdout + out.decode(), stderr: stderr + err.decode() };
      if (part.error) stderr += err.decode(part.data, { stream: true });
      else stdout += out.decode(part.data, { stream: true });
    }
    throw new Error("a stream ends with its result");
  }

  private file = (path: string, more = "") => `/api/sandboxes/${this.id}/files?path=${encodeURIComponent(path)}${more}`;

  /** Writes a complete file. For a large one, give a Blob, such as Bun.file(path) or fs.openAsBlob(path). */
  async write(path: string, data: BodyInit, mode = ""): Promise<void> {
    await this.client.request("PUT", this.file(path, mode && `&mode=${mode}`), data, "application/octet-stream");
  }

  /** The file as a Response: use its text(), its bytes, or its body to read it in parts. */
  read(path: string): Promise<Response> {
    return this.client.request("GET", this.file(path));
  }

  async files(path = "/root"): Promise<File[]> {
    type Found = { path: string; sizeBytes?: string; directory?: boolean; modifiedAt?: string; mode?: number };
    const { files = [] } = await this.call<{ files?: Found[] }>("ListSandboxFiles", { path });
    return files.map((file) => ({
      path: file.path,
      size: Number(file.sizeBytes ?? 0),
      directory: file.directory ?? false,
      modifiedAt: Number(file.modifiedAt ?? 0),
      mode: (file.mode ?? 0) & 0o7777,
    }));
  }

  makeDir = async (path: string) => void (await this.call("MakeSandboxDir", { path }));
  remove = async (path: string, recursive = false) => void (await this.call("DeleteSandboxFile", { path, recursive }));

  /** An address for a port: for who has its token, for everybody or for administrators. */
  async expose(port: number, access: "token" | "public" | "private" = "token", domain = ""): Promise<Port> {
    return (await this.call<{ port: Port }>("ExposeSandboxPort", { port, access, domain })).port;
  }

  closePort = async (port: number) => void (await this.call("CloseSandboxPort", { port }));

  /** A terminal: the first message has to be its size, as docs/user/sandboxes.md says. */
  terminal = (): WebSocket => this.client.socket(`/api/sandboxes/${this.id}/terminal`, "norix-terminal");
}

export type ProcessData = { id: string; command?: string[]; running?: boolean; exitCode?: number; startedAt?: string; outputBytes?: string };

/** A program in the background of a sandbox. */
export class Process {
  constructor(private readonly sandbox: Sandbox, readonly data: ProcessData) {}

  get id() {
    return this.data.id;
  }

  /** What it wrote, from that byte, and then what it writes. The last one is its exit code, if it ended. */
  async *follow(options: { from?: number; wait?: boolean; signal?: AbortSignal } = {}): AsyncGenerator<Uint8Array | number> {
    const body = { processId: this.id, from: options.from ?? 0, noWait: options.wait === false };
    for await (const { last, message } of await this.sandbox.events("FollowSandboxProcess", body, options.signal)) {
      if (last && message.error) throw this.sandbox.fail(message.error);
      if (message.output) yield decode(message.output);
      else if (message.exit) yield message.exit.code ?? 0;
    }
  }

  signal = async (name = "TERM") => void (await this.sandbox.ask("SignalSandboxProcess", { processId: this.id, signal: name }));
}

const argv = (command: string | string[]) => (typeof command === "string" ? ["/bin/sh", "-c", command] : command);

type Event = {
  output?: string;
  stdout?: string;
  stderr?: string;
  exit?: { code?: number; timedOut?: boolean };
  error?: { code?: string; message?: string };
};

async function* frames(body: ReadableStream<Uint8Array>): AsyncGenerator<{ last: boolean; message: Event }> {
  const reader = body.getReader();
  let left = new Uint8Array();
  try {
    for (;;) {
      const size = left.length < 5 ? 0 : 5 + new DataView(left.buffer, left.byteOffset).getUint32(1);
      if (size && left.length >= size) {
        const message = JSON.parse(new TextDecoder().decode(left.subarray(5, size))) as Event;
        const last = (left[0]! & 2) !== 0;
        left = left.subarray(size);
        yield { last, message };
        continue;
      }
      const { done, value } = await reader.read();
      if (done) return;
      const joined = new Uint8Array(left.length + value.length);
      joined.set(left);
      joined.set(value, left.length);
      left = joined;
    }
  } finally {
    // The command ends when nobody reads it any more.
    await reader.cancel().catch(() => {});
  }
}
