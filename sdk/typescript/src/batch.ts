import type { NorixClient } from "./index.ts";
import type { SandboxOptions } from "./sandbox.ts";

export type BatchItem = { name?: string; command?: string[]; input?: string | Uint8Array; env?: Record<string, string> };

export type BatchOptions = {
  name?: string;
  /** How each sandbox is. They have no name, time, session or volumes of their own. */
  sandbox: Omit<SandboxOptions, "name" | "ttlSeconds" | "sessionId" | "volumes">;
  /** For the items that do not have their own. */
  command?: string[];
  items: BatchItem[];
  maxConcurrency?: number;
  timeoutSeconds?: number;
  attempts?: number;
  /** Files and folders to keep in the S3 of Backups, such as /root/report. */
  artifacts?: string[];
};

export type BatchData = {
  id: string;
  name: string;
  finishedAt?: string;
  /** What is zero is not here. */
  summary: { total: number; waiting?: number; running?: number; succeeded?: number; failed?: number; timeout?: number; cancelled?: number; averageMs?: string; waitingFor?: string };
};

export type BatchRun = {
  id: string;
  position: number;
  name: string;
  state: "waiting" | "running" | "succeeded" | "failed" | "timeout" | "cancelled";
  attempt?: number;
  exitCode?: number;
  stdout?: string;
  stderr?: string;
  message?: string;
  artifactsBytes?: string;
};

export const toBase64 = (data: string | Uint8Array): string => Buffer.from(data as Uint8Array).toString("base64");

/** The same work many times. `data` is what the panel said the last time. */
export class Batch {
  constructor(private readonly client: NorixClient, public data: BatchData) {}

  get id(): string {
    return this.data.id;
  }

  async refresh(): Promise<this> {
    return this.ask("GetSandboxBatch");
  }

  /** Each item when it ends, in the order of the items. */
  async *results(): AsyncGenerator<BatchRun> {
    for (let after = 0; ; ) {
      const { runs = [] } = await this.client.sandboxApi<{ runs?: BatchRun[] }>("ListSandboxRuns", { batchId: this.id, after, limit: 100 });
      const open = runs.findIndex((run) => run.state === "waiting" || run.state === "running");
      for (const run of open < 0 ? runs : runs.slice(0, open)) {
        after = run.position;
        yield run;
      }
      if (open >= 0) await new Promise((done) => setTimeout(done, 1000));
      else if (runs.length < 100) break;
    }
    await this.refresh();
  }

  async wait(): Promise<BatchRun[]> {
    const all: BatchRun[] = [];
    for await (const run of this.results()) all.push(run);
    return all;
  }

  /** The files of an item, a .tar.gz. */
  async artifacts(run: BatchRun): Promise<ReadableStream<Uint8Array> | null> {
    return (await this.client.request("GET", `/api/sandbox-runs/${run.id}/artifacts`)).body;
  }

  /** Stops what runs. What ended stays. */
  cancel = (): Promise<this> => this.ask("CancelSandboxBatch");

  /** Forgets its results and its files. */
  delete = async (): Promise<void> => void (await this.client.sandboxApi("DeleteSandboxBatch", { id: this.id }));

  private async ask(method: string): Promise<this> {
    this.data = (await this.client.sandboxApi<{ batch: BatchData }>(method, { id: this.id })).batch;
    return this;
  }
}
