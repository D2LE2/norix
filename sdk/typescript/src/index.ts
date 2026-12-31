import { Sandbox, type SandboxData, type SandboxOptions } from "./sandbox.ts";

export * from "./sandbox.ts";

export type NorixClientOptions = {
  baseUrl: string;
  token?: string;
};

export const REASONS = ["", "INVALID", "NOT_FOUND", "QUOTA", "NO_NODE", "ISOLATION", "NODE_OFFLINE", "NOT_RUNNING", "FILE", "UNSUPPORTED", "START", "POLICY"];

/** What the panel answered. `code` is of Connect, such as "not_found"; `reason` is only of the sandboxes. */
export class NorixError extends Error {
  constructor(message: string, readonly code = "", readonly reason = "") {
    super(message);
    this.name = "NorixError";
  }
}

type Answer = { code?: string; message?: string; details?: { type?: string; value?: string }[] };

export class NorixClient {
  private readonly baseUrl: string;
  private readonly token?: string;

  constructor(options: NorixClientOptions) {
    this.baseUrl = options.baseUrl.replace(/\/$/, "");
    this.token = options.token;
  }

  async health(): Promise<string> {
    return (await this.request("GET", "/healthz")).text();
  }

  async status(): Promise<unknown> {
    return (await this.request("GET", "/status")).json();
  }

  async listProjects(): Promise<unknown> {
    return this.connect("v1.ProjectService/ListProjects", {});
  }

  async listWorkloads(projectId: string): Promise<unknown> {
    return this.connect("v1.WorkloadService/ListWorkloads", { projectId });
  }

  async queryLogs(query = "", limit = 100): Promise<unknown> {
    return this.connect("v1.MetricsService/QueryLogs", { query, limit });
  }

  /** Creates a sandbox and waits until it runs. */
  async createSandbox(options: SandboxOptions): Promise<Sandbox> {
    const name = options.name ?? `sdk-${crypto.randomUUID().slice(0, 13)}`;
    const { sandbox } = await this.connect<{ sandbox: SandboxData }>("v1.SandboxService/CreateSandbox", { ...options, name });
    return new Sandbox(this, sandbox);
  }

  async getSandbox(id: string): Promise<Sandbox> {
    const { sandbox } = await this.connect<{ sandbox: SandboxData }>("v1.SandboxService/GetSandbox", { id });
    return new Sandbox(this, sandbox);
  }

  async listSandboxes(projectId = ""): Promise<Sandbox[]> {
    const { sandboxes = [] } = await this.connect<{ sandboxes?: SandboxData[] }>("v1.SandboxService/ListSandboxes", { projectId });
    return sandboxes.map((data) => new Sandbox(this, data));
  }

  /** @internal */
  async request(method: string, path: string, body?: BodyInit, type?: string, signal?: AbortSignal): Promise<Response> {
    const headers: Record<string, string> = { "Connect-Protocol-Version": "1" };
    if (type) headers["Content-Type"] = type;
    if (this.token) headers.Authorization = `Bearer ${this.token}`;
    const response = await fetch(this.baseUrl + path, { method, headers, body, signal });
    if (response.ok) return response;
    const text = await response.text();
    let answer: Answer = { message: `${method} ${path}: HTTP ${response.status} ${text.slice(0, 200)}` };
    try {
      answer = JSON.parse(text) as Answer;
    } catch {
      // It is from a proxy, and not from the panel.
    }
    throw this.error(answer);
  }

  /** @internal */
  error(answer: Answer): NorixError {
    const detail = answer.details?.find((item) => item.type === "v1.SandboxError");
    // A message with one number: its field and the number.
    const reason = detail?.value ? REASONS[atob(detail.value).charCodeAt(1)] : "";
    return new NorixError(answer.message ?? "the panel gave no reason", answer.code, reason);
  }

  /** @internal */
  async connect<T>(procedure: string, body: object): Promise<T> {
    return (await this.request("POST", `/api/${procedure}`, JSON.stringify(body), "application/json")).json() as Promise<T>;
  }

  /** @internal */
  socket(path: string, protocol: string): WebSocket {
    const socket = new WebSocket(this.baseUrl.replace(/^http/, "ws") + path, [protocol, `bearer.${this.token ?? ""}`]);
    socket.binaryType = "arraybuffer";
    return socket;
  }
}
