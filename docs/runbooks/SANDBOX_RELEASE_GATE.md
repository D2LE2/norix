# Release gate of the sandboxes

**Español:** [`SANDBOX_RELEASE_GATE.es.md`](./SANDBOX_RELEASE_GATE.es.md)

What has to be true before 1.0.0 says that the sandboxes are **Beta** (#421), and what is missing for more than that (#453). Both gates were for versions of their own; since 2026-12-31 they are part of 1.0.0. The criteria are the ones of [ADR-009](../adr/ADR-009-sandboxes-scope-and-releases.md).

Each row says what shows it. To check it again, open the last run of `main`, and look at the job and the test. "The three" is a container, gVisor and a micro-VM: `test/smoke/sandboxes.sh` runs the same tests in each one, and fails if the machine has no KVM.

## Beta: what is needed

| Criterion | | What shows it |
|---|---|---|
| The program of the person runs in the micro-VM, with its variables and its exit code | ✅ | `TestLiveSandboxCommands` in the three (#342, #397) |
| One API for the three, with a guest of our own | ✅ | The same tests in the three; `guest/` and its protocol with a version (#391, #472) |
| A channel only for sandboxes | ✅ | `sandboxhub` and `TestTheWindow`; two panels in the smoke (#446) |
| Internet closed by default, and the node decides it | ✅ | `TestLiveSandboxNetwork`, `TestLiveSandboxInternet` in the three (#396) |
| Addresses for the ports | ✅ | `TestLiveSandboxPorts`; HTTPS with a name of a person in *Install and app domains smoke* (#437) |
| Copies of the files | ✅ | `TestLiveSandboxSnapshot` in the three (#403) |
| Limits, history and hostile code | ✅ | `TestLiveHostile…` in the three (#419, #432); quotas (#409) |
| Never less isolation than what was asked | ✅ | `TestLiveSandboxIsolationIsNeverLower` |
| It comes back after the agent, the panel or the server start again | ✅ | `test/smoke/sandboxes.sh` (#413) |
| A real task of an assistant in gVisor and in a micro-VM | ✅ | `examples/sandbox-agent-demo` in the three, in the jobs *Sandboxes in micro-VMs* and *Sandboxes in containers and gVisor* (#418) |
| The part of E2B | ✅ Experimental | The published packages in the three (#417) |
| How fast it starts, measured in each change | ✅ | The table in the summary of *Sandboxes in micro-VMs* (#400) |
| The upgrade keeps what is alive | ✅ | *Upgrade smoke (N-1 → N)* (#473) |
| No critical or high finding open | ✅ of the AI reviews | The table of the [last review](https://github.com/D2LE2/norix/issues/795). Nobody from outside looked yet |
| The documents do not promise more | ✅ | [VISION.md](../../VISION.md), [Sandboxes](../user/sandboxes.md) |

**Result: Beta.** The owner of the project decides the tag, in #470.

## Fast and at scale

| Criterion | | What shows it |
|---|---|---|
| Copies with memory, pause and fork | ✅ | `TestLiveSandboxFromMemory`, `TestLiveSandboxPause`, `TestLiveSandboxFork` in micro-VMs (#423, #429, #430) |
| After a copy, nothing is shared: random numbers, identity, address | ✅ | `TestLiveSandboxFork` in micro-VMs (#426) |
| Templates that start from their memory, and ready ones | ✅ | `TestLiveSandboxTemplates` and the table of times (#424, #425) |
| Copies outside of the node, encrypted | ✅ | The smoke, with an S3 of test: it loses the copy, brings it, and refuses one that was changed (#427) |
| Keys that the sandbox never has | ✅ | `TestLiveSandboxCredentials` in the three (#435) |
| Rules of the organization, and requests | ✅ | `TestSandboxPolicies` (#447) |
| Usage by project, sandbox and day | ✅ | `TestSandboxActivity` (#444) |
| Many: 5000 rows, several panels, neighbours | ✅ simulated | `TestManySandboxesInTheDatabase`, `TestLiveSandboxNeighbours` (#433, #445, #446) |
| CLI, SDKs and Terraform with everything | ✅ | `every_procedure_exists_in_the_api`, the live tests of the SDKs, `TestAccNorixSandboxes` (#474, #450, #477) |
| The panel with everything | ✅ | `sandboxes.spec.ts`, `sandbox-saved.spec.ts` and `sandbox-rules.spec.ts`; the ones called `with a real node` use a real panel and node, in a container (#451, #342) |
| A security review by people from outside | ❌ | The [brief](../security/SANDBOX_REVIEW_BRIEF.md) is ready (#476) |
| Real servers with KVM | ❌ | Only the machines of CI until now |

**Result: it is in 1.0.0 as Beta.** It cannot be Stable while one of the two last rows is open.

## Not part of it

Firecracker and Wasm for sandboxes are frozen. Browser, desktop, code interpreter and adapters are of 1.5.0.
