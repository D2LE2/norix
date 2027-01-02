# Threat model of the sandboxes

What can go wrong when Norix runs code that nobody trusts, what stops it, and which test checks it (#419). The guide for people is [Sandboxes](./user/sandboxes.md); this page is for who changes the code or decides if it is enough for them.

## Who attacks, and what they want

| Who | Has | Wants |
|---|---|---|
| The code of a sandbox | Root inside its sandbox, and time | The node, other sandboxes, the private network, the panel, or to stop them |
| Somebody with the address of a port | A browser | The port of another sandbox, or a session of the panel |
| A member or another organization | An account of the panel | Sandboxes that are not theirs |
| A client that is slow or that leaves | A connection | To leave programs running, or to fill the memory of the panel |

We trust: the administrators of the organization, who can run what they want on their nodes anyway; the server of the panel; the agent; Docker, gVisor and the kernel of the node.

## What stops them

| Attack | What stops it | Where | Test |
|---|---|---|---|
| Escape with a call to the kernel | gVisor answers the calls. In a container, only seccomp and fewer permissions: it is not enough, and the guide says it | `agent/src/sandbox.rs` | `TestLiveSandboxIsolationIsNeverLower`, `TestLiveHostileCannotGetPower` |
| Escape from a micro-VM | It has a kernel of its own, and its programs have the same few permissions there. Around it, the hypervisor is another user without permissions, that sees only its two disks, KVM and its network card, with the filter of system calls of Cloud Hypervisor, and with Landlock: of the little that it sees, it opens only its own files, and the kernel and the image only to read | `agent/src/vm.rs`, `guest/` | `TestLiveHostileCannotGetPower`, and the hypervisor that is asked for other files in `test/smoke/sandboxes.sh` |
| Use the address of another sandbox, from a micro-VM | Its kernel could try. The bridge of the node drops what does not have the address of that card, and does not pass anything between two cards | `sandbox_net.rs` | `a_micro_vm_has_one_address` |
| Order the guest what to do | It only answers to the host. What it answers is data: sizes have a limit, and its texts are cleaned | `guest/src/boot.rs`, `vm.rs` | `an_answer_of_a_guest_is_only_data`, `random_bytes_do_no_harm` |
| Get less isolation than was asked | The panel chooses the tier and the agent refuses another one. A node offers gVisor only after it ran a program in it | `sandbox_nodes.go`, `sandbox.rs` | `TestChooseSandboxNode` |
| Get powers inside | Six capabilities, `no-new-privileges`, no devices, no folders of the server | `sandbox.rs` | `TestLiveHostileCannotGetPower` |
| Reach the node, the panel or the private network | nftables in the node: everything closed, private ranges before any permission. It is rejected after Docker changes the address, so a published port does not open it | `agent/src/sandbox_net.rs` | `TestLiveSandboxNetwork`, `TestLiveSandboxInternet` |
| Reach another sandbox | The bridge does not forward between them | `sandbox_net.rs` | `TestLiveSandboxesDoNotSeeEachOther` |
| Use the address of another sandbox | No `NET_ADMIN` and no `NET_RAW` | `sandbox.rs` | `TestLiveHostileCannotGetPower` |
| Send data in the names of the DNS | A name that is not allowed is never asked outside | `sandbox_net.rs` | `a_name_that_is_not_allowed_is_never_asked` |
| Send a false answer of the DNS, to open another address | The question goes out with a number that the sandbox does not know, and the answer must have the same name | `sandbox_net.rs` | `the_sandbox_does_not_choose_the_number_of_a_question` |
| A public name with a private address | The private ranges are closed for names too | `sandbox_net.rs` | `TestLiveSandboxInternet` (`rebind.test`) |
| Stop the node: memory, processors, processes, disk | Limits of the container, and a look at the disk every 15 seconds | `sandbox.rs` | `TestLiveHostileCannotStopTheNode`, `TestLiveSandboxOverItsDisk` |
| Fill the memory of the panel or the agent with output | Each stream stops after 256 KiB that nobody read | `sandboxhub/hub.go`, `sandbox_channel.rs` | `TestTheWindow` |
| Lie in the answers: names, sizes, false programs | The panel reads numbers and checks them; a path is only text; a file is sent as a download, never as a page | `sandbox_files.go` | `TestLiveHostileAnswers` |
| Change a program of the server with a variable | The commands start with the API of Docker: a variable such as `LD_PRELOAD` never reaches a program of the server | `sandbox_channel.rs` | `TestLiveSandboxCommands` |
| Steal the session of the panel from a port | Another domain. The tokens and the cookie of Norix are taken out before the request goes in, and a cookie of an answer stays in its address | `sandbox_ports.go` | `TestLiveSandboxPorts` |
| Stay in a port after it is closed, or after its token changes | The panel looks again every 10 seconds and ends the visit | `sandbox_ports.go` | `TestLiveSandboxClosedPortEndsItsVisits` |
| Read secrets | Encrypted in the database, never in an answer, the image, the description or the log | `sandbox_nodes.go` | `TestLiveSandboxSecrets` |
| See or use the sandbox of another organization | The same check as the rest of the API, and row level security. The answer is the same as for one that does not exist | `sandbox.go` | `TestAnotherOrganizationLearnsNothing` |
| Stay after the end | The agent stops it at its time, also without the panel, and removes what is not in the list of the panel | `sandbox.rs` | `test/smoke/sandboxes.sh` |
| Read the key of a model, or spend without an end | The node adds the key and counts what the provider says. A used-up budget refuses the next request, and what nobody could count is never a zero | `sandbox_models.rs`, `db/sandbox_models.go` | `TestLiveSandboxModel`, `TestSandboxModels` (#486) |
| Answer its own question | Only a person with a session says yes to a command, and an access token cannot take a rule away. No answer is a no | `db/sandbox_holds.go`, `sandbox_policies.go` | `TestLiveSandboxHolds`, `TestSandboxHolds` (#490) |
| Leave a secret in a recording or a trace | The node takes out the ones that it knows before anything leaves it, and a trace has no arguments, no questions and no answers | `sandbox_recording.rs`, `sandbox_spans.rs` | `TestLiveSandboxRecordings`, `TestLiveSandboxTraces` (#489) |
| Enter in the session of others | Only the addresses of the same session pass, in nftables and in the bridge of the micro-VMs, and its names are only for them | `sandbox_net.rs` | `TestLiveSandboxSessions` (#488) |
| Run something in the panel with a repository | What comes from a sandbox is text or files: no link is followed, nothing gets to `.git`, and git runs no hook. The keys never go in | `gitrepo/publish.go` | `TestNothingGoesThroughALink`, `TestLiveSandboxGit` (#492) |
| Start work in the server of the repository | The files that start something alone, such as the ones of CI, are refused until a person accepts them | `gitrepo/publish.go` | `TestStartsWork` (#492) |
| Use a webhook of somebody else, or send the same one again | Its own secret, that is not in the address, and the same answer for a bad signature and for one that does not exist. A delivery runs once | `sandbox_triggers.go` | `TestSignedDelivery`, `TestSandboxTriggerHook` (#495) |
| Put an order in the data of a webhook | What comes is in the standard input and in variables, and never in the command | `db/sandbox_triggers.go` | `TestSandboxTriggerHook` (#495) |
| A queue that wants to stop the panel | Each size has a limit, and its address cannot be the one of the panel or of a cloud | `natsstream` | `TestBadServers` (#495) |
| Take the whole server with many sandboxes | A batch leaves a quarter of each node free, and an organization has a limit for all of them | `db/sandbox_batches.go`, `sandbox_nodes.go` | `TestSandboxBatches`, `TestSpareSandbox` (#494) |
| Use the browser, the desktop or the MCP server of another sandbox | A token only for that one, only in a header. A web page cannot ask, and no answer is a page | `sandbox_kits.go` | `TestLiveSandboxKits` (#439, #440, #493) |

`test/smoke/sandboxes.sh` runs the live tests three times in CI: in containers, in gVisor and in micro-VMs. A failure stops the merge, and so the release.

## What we accept

- **A new hole in gVisor or in the kernel.** It is one barrier, not two. For code of people who want to attack you, give the sandboxes nodes of their own, and update gVisor (`scripts/install-gvisor.sh` has the version).
- **Channels through the hardware** (Spectre and others), and to measure what the neighbours do.
- **The number of files.** Norix limits the bytes and not how many files there are: many empty ones can use all the inodes of the disk of the node.
- **Cookies between sandboxes.** A page can leave a cookie for the whole domain of the ports with its own code, and the browser sends it to the other sandboxes. It does not see the cookies of the others and does not stop the access of Norix, but the app of another sandbox must not trust a cookie only for being there.
- **Destinations that nobody sees.** Of a sandbox that tries thousands of addresses, only 600 at once and 50 more in a minute are written down. Norix says that it looks like a scan, the lists of the others stay complete, and the rules work the same. Only more than 30 sandboxes of one node that do it together could fill the list of the node.
- **The quota, with many requests at once.** It is looked at before the sandbox is saved, so several requests of the same organization at the same moment can go a little over it. Who can do that can also change the quota.
- **What was allowed.** A sandbox can send anything to an address that you opened, and a CDN has many sites in one address. A key for an API does not have to be inside: the node can add it (#435). What is inside can still use it, for the methods and paths that you allowed.
- **The model of a sandbox (#486).** Who is inside can spend its budget, and cannot read its key: the key is in the memory of the node only while a request is answered. Only the requests whose use can be counted pass. A node says what was used, so who controls a node can lie about its own sandboxes, and has the keys of the models that they use.
- **A command that waits for a person (#490).** The rule looks at the text that comes through the API, so a program inside can do the same without asking. An address and a key do wait always: they are outside, in the node.
- **Chromium without its own walls (#439).** A sandbox does not let it make them, so a hole of the browser only has the wall of the sandbox in front. What a page says can also try to give orders to an assistant.
- **An organization can look for queues in the private network of the panel (#495).** A trigger can read one that is there, which is what most people need, and its error does not say what it found. The time of the answer can.
- **The agent is root on its node** and talks with Docker. Who controls the panel controls the nodes ([ADR-004](./adr/ADR-004-agent-auth.md)).
- **No review by somebody from outside yet** (#476).

A micro-VM puts two barriers, its kernel and its hypervisor. A new hole in KVM or in the devices of Cloud Hypervisor is still possible, and nobody from outside has looked at it. Landlock (#789) limits files: not the network, which other rules close, and not a hole in the kernel of the server. A server with a Linux older than 6.2 works without this layer, and its node says so. CI starts real ones with KVM inside the virtual machine of GitHub; it was not tried on real servers yet.

If you find a way out, do not write it in an issue: [SECURITY.md](../SECURITY.md).
