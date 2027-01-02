import { Batch, toBase64, type BatchData, type BatchOptions } from "./batch.ts";
import { Sandbox, type SandboxData, type SandboxOptions } from "./sandbox.ts";

export type Volume = { id: string; name: string; state: string; sizeMb: number; tier: string; nodeName: string; usedBy?: string };
export type Session = { id: string; name: string; expiresAt: string; sandboxes?: { id: string; name: string; address: string; state: string }[] };
export type Snapshot = { id: string; name: string; state: string; memory?: boolean; outside?: boolean; sizeBytes?: string; nodeNames?: string[] };
export type Template = { id: string; name: string; version: number; state: string; message?: string; log?: string; base: string; tier?: string };

export * from "./batch.ts";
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

  /** Any method of docs/reference/sandbox-api.md: client.sandboxApi("ListSandboxUsage", { projectId }). */
  sandboxApi<T>(method: string, body: object = {}): Promise<T> {
    return this.connect<T>(`v1.SandboxService/${method}`, body);
  }

  async listSnapshots(projectId = ""): Promise<Snapshot[]> {
    return (await this.sandboxApi<{ snapshots?: Snapshot[] }>("ListSandboxSnapshots", { projectId })).snapshots ?? [];
  }

  deleteSnapshot = async (id: string) => void (await this.sandboxApi("DeleteSandboxSnapshot", { id }));

  /**
   * Runs a command for each item, each one in its own sandbox, and returns at once:
   * `for await (const run of (await client.batch({ … })).results()) …`.
   */
  async batch(options: BatchOptions): Promise<Batch> {
    const items = options.items.map((item) => ({ ...item, input: toBase64(item.input ?? "") }));
    const { batch } = await this.sandboxApi<{ batch: BatchData }>("CreateSandboxBatch", { name: "batch", ...options, items });
    return new Batch(this, batch);
  }

  async getBatch(id: string): Promise<Batch> {
    return new Batch(this, (await this.sandboxApi<{ batch: BatchData }>("GetSandboxBatch", { id })).batch);
  }

  /** Sandboxes that work together: createSandbox({ sessionId: session.id, name: "db", … }). */
  async createSession(options: { projectId: string; name: string; ttlSeconds?: number; maxSandboxes?: number; maxCpu?: number; maxMemoryMb?: number }): Promise<Session> {
    return (await this.sandboxApi<{ session: Session }>("CreateSandboxSession", options)).session;
  }

  async listSessions(projectId = ""): Promise<Session[]> {
    return (await this.sandboxApi<{ sessions?: Session[] }>("ListSandboxSessions", { projectId })).sessions ?? [];
  }

  /** With all of its sandboxes and their files. */
  deleteSession = async (id: string) => void (await this.sandboxApi("DeleteSandboxSession", { id }));

  /** Files that stay when a sandbox ends. With `from`, the files of another volume. */
  async createVolume(options: { projectId: string; name: string; sizeMb?: number; isolation?: string; from?: string }): Promise<Volume> {
    return (await this.sandboxApi<{ volume: Volume }>("CreateSandboxVolume", options)).volume;
  }

  async listVolumes(projectId = ""): Promise<Volume[]> {
    return (await this.sandboxApi<{ volumes?: Volume[] }>("ListSandboxVolumes", { projectId })).volumes ?? [];
  }

  /** Its files too, for ever. */
  deleteVolume = async (id: string) => void (await this.sandboxApi("DeleteSandboxVolume", { id }));

  /** Builds a new version and waits until it is ready. */
  async buildTemplate(options: {
    projectId: string;
    name: string;
    /** blank, python, node, go, another template, or "image:debian:12-slim". */
    base?: string;
    steps?: string[];
    startCommand?: string;
    readyCommand?: string;
    isolation?: string;
    cpu?: number;
    memoryMb?: number;
    diskMb?: number;
    env?: Record<string, string>;
    egressAllow?: string[];
    outside?: boolean;
  }): Promise<Template> {
    let { template } = await this.sandboxApi<{ template: Template }>("BuildSandboxTemplate", options);
    while (template.state === "building") {
      await new Promise((done) => setTimeout(done, 1000));
      ({ template } = await this.sandboxApi<{ template: Template }>("GetSandboxTemplate", { id: template.id }));
    }
    if (template.state !== "ready") throw new NorixError(`the template was not built: ${template.message}\n${template.log ?? ""}`, "failed_precondition", "START");
    return template;
  }

  async listTemplates(projectId = ""): Promise<Template[]> {
    return (await this.sandboxApi<{ templates?: Template[] }>("ListSandboxTemplates", { projectId })).templates ?? [];
  }

  /** One version, or all of them. */
  deleteTemplate = async (projectId: string, name: string, version = 0) => void (await this.sandboxApi("DeleteSandboxTemplate", { projectId, name, version }));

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
