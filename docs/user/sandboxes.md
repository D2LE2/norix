# Sandboxes

> **Beta.** A sandbox runs commands apart from the rest. How far apart depends on the node: [what each isolation protects](#isolation).

A sandbox is a small computer that lives for a while: you create it, run commands, read and write files, open a terminal or a port, and it ends by itself. It is for the code of an assistant, a test, or something that you do not want on your server.

## Start

You need a node with Docker, whose agent runs as a service of the server ([connect a node](./nodes-agents.md)). For code that you do not trust, also give it one of these, in a copy of the repository on the node:

```bash
ls /dev/kvm && sudo ./scripts/microvm/fetch.sh   # micro-VMs, the strongest: only if the server has KVM
sudo ./scripts/install-gvisor.sh                 # gVisor: on any server
sudo systemctl restart norix-agent               # the agent tests them before it offers them
```

In the panel, owners and admins open **Sandboxes** and select **New sandbox**:

1. Choose if it is to run code or for [a coding agent](#coding-agents), what it starts with, what it can reach on the internet and when it is deleted. Above the button, Norix says on which node it will be and with which isolation.
2. Its page opens in the **terminal**. If you reload the page, the same terminal comes back.
3. **Files** uploads, downloads and deletes, while the sandbox is running. **Internet** and **Ports** change what it reaches and who reaches it. The button at the top stops it and starts it, gives it more time or deletes it.

With the CLI:

```bash
# Create, run and destroy. The exit code is the one of the command.
norix sandbox run --project <project-id> -- echo hello

# One that stays
norix sandbox create --project <project-id> --name lab --ttl 1800 --template python
norix sandbox exec --id lab -- python -c 'print(1+1)'
norix sandbox shell --id lab
norix sandbox cp data.csv lab:/root/
norix sandbox kill --id lab
```

`--template` is what it starts with: `blank` (Alpine), `python`, `node` or `go`.

## Isolation

| Tier | What is between the code and your server | For code that you do not trust |
|---|---|---|
| `gvisor` | A kernel of its own, written in Go. The one of the server receives very few calls | Yes, with the [limits below](#what-it-does-not-protect) |
| `container` | The kernel of the server, with fewer permissions and the filter of Docker | No |
| `microvm` (beta) | A virtual machine: a Linux only for that sandbox, and around it a hypervisor without permissions | Yes, the best one |

You ask for it when you create the sandbox. In the panel, in **More options**: the strongest that there is, only in a micro-VM, or micro-VM or gVisor. The page of each node says which ones it has. In the CLI and the API, with `isolation`:

| Value | You get |
|---|---|
| `best-available` (default) | A micro-VM if a node can run them; if not, gVisor; and if not, a container. If the nodes with the best one are full, you get an error, and not a weaker one. On a panel [for other people](./hosted-mode.md), never a container |
| `require-gvisor` | gVisor, or an error that says what is missing |
| `require-microvm` | A micro-VM, or an error that says what is missing |
| `allow-container` | The best one that has room, also a container. Also on a panel for other people |

Norix never lowers it in silence. The sandbox says which one it has in `tier`, and a sandbox that began with one never starts again with another.

In every tier: nothing of the server inside (no folders, devices or Docker socket), no powers of root beyond the usual ones for files and users, and limits of memory, processors, processes, disk and time.

### Micro-VMs

The node needs `/dev/kvm`, systemd and `nftables`. Many rented servers have no KVM: gVisor is for them. In CI a sandbox is ready in about a quarter of a second, and it uses the memory that its programs use, up to its limit, plus about 70 MB of its own Linux.

What is different from a container:

- The disk has its size (`disk_mb`). When it is full, the programs get an error and the sandbox goes on.
- When its memory ends, its Linux ends the program that uses the most, and the sandbox goes on.
- What runs [in the background](#programs-in-the-background), or in a terminal with a name, also goes on when the agent of the node starts again, as in an update.
- There is no IPv6 inside, and no modules of the kernel.

If the node has the hypervisor and does not offer micro-VMs, the log of the agent says why: `journalctl -u norix-agent | grep hypervisor`. `norix nodes list` says it too, in `sandboxProblem`.

With Linux 6.2 or newer, as in Ubuntu 24.04, the hypervisor also starts with [Landlock](https://docs.kernel.org/userspace-api/landlock.html): even if somebody controls it, it opens only the files of its own micro-VM. With an older one the micro-VMs work without that layer, and `sandboxProblem` says so.

### What it does not protect

The details, with the test of each one: [threat model](../threat-model-sandboxes.md).

- gVisor makes an escape much harder, not impossible. For code of people who want to attack you, use nodes only for sandboxes, with nothing else that matters.
- The time of the processor is shared: a sandbox can measure how busy the server is.
- What a sandbox can reach, it can also send. If you give it a secret and an address, its code can send the secret there.
- Whoever is an administrator of the panel, or controls the node, can read what is in its sandboxes.

## Life of a sandbox

```mermaid
stateDiagram-v2
    [*] --> creating
    creating --> running
    running --> stopping: stop, or nobody uses it
    running --> pausing: pause
    pausing --> paused
    paused --> creating: start
    stopping --> stopped
    stopped --> creating: start
    creating --> failed
    running --> failed: too much disk or memory
    failed --> creating: start
    running --> expired: its time ends
    stopped --> expired
    expired --> [*]
    running --> deleted: destroy
    stopped --> deleted
    deleted --> [*]
```

- **Stopped**: its files stay and its programs end. It uses no memory of the node, only disk.
- **Paused** (only in a micro-VM): its programs are where they were, and use no memory of the node, only disk. [Pause](#pause).
- **Expired or deleted**: its files are gone, and its name is free.
- `ttl_seconds` counts from its creation, also while it is stopped. `ExtendSandbox` gives it more time, at most 7 days from now.
- `idle_timeout_seconds` stops it when nobody ran a command, moved a file, opened a terminal or visited a port for that time.
- When the panel or the agent start again, the sandboxes stay. If the node loses the panel, they keep running, and each one still ends at its time.
- A sandbox cannot move to another node. **When you empty a node**, its sandboxes stay until their time ends, and Norix says which ones. To not wait, `norix nodes drain <node> --destroy-sandboxes` destroys them with their files (`destroy_sandboxes` in the API).

### When something fails

| What | What happens |
|---|---|
| The agent of the node starts again | The sandboxes go on, and it finds them. In a micro-VM the programs in the background and the terminals with a name go on too |
| The server of the node starts again | Its sandboxes start again with their files. Their programs do not. If it lost its power, what was written in the last seconds can be lost, as in any computer |
| A micro-VM ends by itself | It starts again with its files, and its activity says why. Its programs do not. Until then, a command waits or says that it does not answer |
| The panel starts again | Nothing changes in the sandboxes |
| The node does not answer | The sandbox says so and may be alive there. When the node is back, it goes on |
| The node does not come back | Its sandboxes end at their time. If you prefer that they start again in another node, **without their files**, set `NORIX_SANDBOX_NODE_LOSS_MINUTES` in the panel. They only move to a node with the same isolation, and the ones with volumes or with a coding agent wait for their node. One that came from a copy or a template starts from it again, when another node has it. The old node removes its copy when it comes back |

## Internet

A new sandbox reaches **nothing**: neither the internet, nor your networks, nor the node, nor other sandboxes. You open what it needs, when you create it or later, with `egress_mode` and `egress_allow`:

| `egress_mode` | It reaches |
|---|---|
| `restricted` (default) | Only what is in `egress_allow`. Empty: nothing |
| `open` | The whole internet |
| `deny` | Nothing |

In `egress_allow`: `example.com`, `*.example.com` (the names below it, not itself), `203.0.113.7` or `203.0.113.0/24`, and any of them with a port, `example.com:443`.

Some addresses go together, and have a name: `--allow @python` opens the ones of PyPI. There are `@python`, `@node`, `@go`, `@rust`, `@alpine`, `@debian`, `@ubuntu` and `@github`.

- `norix sandbox egress --id lab --allow example.com:443` changes it at once, without a stop. A connection that is not permitted any more ends.
- The rules are in the node, outside the sandbox: its programs cannot change them, whatever they do inside.
- Its only DNS is the one of Norix, which does not answer names that are not allowed. This also stops sending data hidden in names.
- A name opens the addresses that it has. Where many sites share an address (a CDN), the others that are in the same address are open too.
- **Private networks are always closed**, also with `open`, and also when a public name points to them. The only exception is one address with its port, such as a model in your office: `192.168.1.20:11434`. The addresses of the node and the data of the cloud (`169.254.169.254`) cannot be opened. If you add the address and port of the panel, it stays closed.

If the agent cannot write these rules (it runs in a container, or the node has no `nftables`), its sandboxes have no network at all, and Norix says so when you ask for one.

## Secrets

`env` are normal variables. `secrets` are variables too, but Norix keeps them encrypted and never shows them again: only their names. They reach the programs that you start, and they are not in the image, the description or the logs of the container.

A secret can also come [from Vault or AWS](./external-secrets.md). And to enter a cloud without any key, give the sandbox [a token of its own](./workload-identity.md) with `--identity`.

### Keys that the sandbox never has

A secret is inside the sandbox, so what runs there can read it and send it away. For an AI model, [connect it to Norix](./sandbox-models.md): it also counts the tokens and has budgets. For the key of any other API, let the node add it:

```bash
export OPENAI_API_KEY=…        # in your terminal
norix sandbox create --project <project-id> --name lab \
  --credential api.openai.com=OPENAI_API_KEY \
  --credential-allow "api.openai.com POST /v1/chat/*"
norix sandbox exec --id lab -- wget -q -O - http://api.openai.com.norix:4180/v1/models
```

- Inside, the address of the API is `http://<host>.norix:4180`, without a key. Most programs have a variable for it, such as `OPENAI_BASE_URL=http://api.openai.com.norix:4180/v1`. The node adds the key and asks the real API with HTTPS. The step without encryption does not leave the server.
- `api.example.com=VARIABLE` sends `Authorization: Bearer …`. For another header: `api.example.com=x-api-key:VARIABLE`.
- `--credential-allow` says for which methods and paths; without it, for everything. A path with `..` or two bars together is refused when there are rules.
- **The key is nowhere inside**: not in the variables, the files or the memory, so a [copy with its memory](#copies) of this sandbox is possible, and it does not have the key. Give it to the new one. Other sandboxes cannot use it.
- What is inside can still **use** it while it runs: the rules and the limits of the key in the API are what stops an abuse. If an API repeats in its answer the headers that it gets, the key comes back: do not use it with one like that.
- `norix sandbox credentials --id lab` with the same options changes them at once, without a stop. The ones that are not there go away.
- It works with any rule for the internet, also `deny`, and the calls are in its [destinations](#what-happened-and-what-it-uses). Only for a public name; with `http://` before the host, the node asks without encryption.
- Norix does not open the HTTPS of your programs, so there is no certificate to trust. The price is the other address.

## Files and terminal

`norix sandbox cp` and `norix sandbox shell` do it for you. Without the CLI, files go through HTTP, so they can be as large as the disk of the sandbox:

```bash
curl -H "Authorization: Bearer $NORIX_TOKEN" -T data.csv "$PANEL/api/sandboxes/<id>/files?path=/root/data.csv"
curl -H "Authorization: Bearer $NORIX_TOKEN" -o out.csv "$PANEL/api/sandboxes/<id>/files?path=/root/out.csv"
```

A file appears complete or does not appear: a copy that is cut leaves the one before. `mode=755` sets its permissions, and `new=1` refuses to replace a file. Only normal files can be downloaded.

The terminal is a WebSocket, `/api/sandboxes/<id>/terminal`. The first message is text with the size, `{"columns":80,"rows":24}`; send it again when it changes. The keys and the output are binary messages. At the end comes `{"exit":0}`, or `{"error":"…","code":"…"}`.

**If the connection is cut**, the program goes on. The CLI connects again alone, for 10 minutes, and shows what you missed. To leave a terminal open and come back, also from another computer, give it a name:

```bash
norix sandbox shell --id lab --session work
```

- Without anybody, its program runs for one hour more. It does not count as use for `idle_timeout_seconds`.
- It keeps the last 128 KiB of what the program wrote. A sandbox has at most 8 of these terminals.
- One person at a time: who opens it last stays with it.
- It is lost if the sandbox stops, or, outside of a micro-VM, if the agent of the node starts again, as in an update.

In the WebSocket, put the name in the first message, `{"columns":80,"rows":24,"session":"work"}`. The answer is text, `{"session":"work","at":0}`: where the output that follows begins, in bytes since the start of the program. To come back with a part of it, add how much you have, `"seen":5120`; if the terminal ended, that is an error and not a new one. When you do not give a name, the program ends with the connection.

## Programs in the background

A server or a long job, that goes on when you close the terminal:

```bash
norix sandbox exec --id lab --background -- python -m http.server 8000   # prints its id
norix sandbox ps --id lab
norix sandbox logs --id lab --process 3f2a -f                             # -f: until it ends
norix sandbox signal --id lab --process 3f2a                              # TERM, or --signal KILL
```

- Norix keeps the last 128 KiB of what it writes, its output and its errors together, and its exit code.
- At most 32 in each sandbox. The oldest ones that ended make room for the new ones.
- They end when the sandbox stops. In a container or in gVisor, Norix also loses their output when the agent of the node starts again: the program goes on, and it is not in `ps` any more.
- A program in the background does not count as use for `idle_timeout_seconds`.

In the API: `StartSandboxProcess`, `ListSandboxProcesses`, `FollowSandboxProcess` and `SignalSandboxProcess`. To go on after a cut, `FollowSandboxProcess` takes how many bytes you have, in `from`.

## Run code, as a notebook

`code` runs a piece of Python or of JavaScript, and **its variables stay for the next one**. The sandbox needs the language: the templates `python` and `node` have it.

```bash
norix sandbox create --project <project-id> --name lab --template python \
  --allow pypi.org:443 --allow files.pythonhosted.org:443
norix sandbox code --id lab -e '!pip install pandas matplotlib'
norix sandbox code --id lab -e 'import pandas as pd; df = pd.DataFrame({"city": ["Lugo", "Vigo"], "n": [1, 2]})'
norix sandbox code --id lab -e 'df.n.sum()'                          # 3
norix sandbox code --id lab --save charts -e 'df.plot.bar(x="city")'  # the chart, in charts/1.png
```

With the SDKs it is `run_code`, `runCode` and `RunCode`; in the API, `RunSandboxCode`, and `StreamSandboxCode` to get the answer while it runs. The assistants have `norix_sandbox_code`, and they see the charts.

- **What comes back** is what it prints, its errors, and what it shows: the value of the last line, each `display(…)` and each open chart of matplotlib. Each one has its types, such as `text/plain`, `text/html` or `image/png`. A DataFrame, or an array of objects, also comes as a table with at most 1000 rows.
- An error of the code is part of the answer, with its name and the lines of your code. The variables stay.
- In Python, a line that starts with `!` is for the shell. In both, `await` works outside of a function.
- After `--timeout` seconds, 300 if you do not say it, the code is interrupted and its variables stay. If it does not listen in 5 seconds, its program ends and the variables are lost. The answer says which one.
- `--context` has other variables. Two pieces at once in the same one go one after the other. `--restart` forgets them.
- The variables are in the memory of the sandbox. They end when it stops. They stay with [a pause](#pause), and with a [checkpoint](#go-back-to-where-it-was) that has the programs.
- At most 1 MiB of code, 100 outputs and 20 MB in each answer, and 5 MB each output.
- **What comes back was made by the code.** If you show its `text/html` in a page of yours, do it where it can do nothing, such as an `iframe` with `sandbox`.

## Copies

In the panel, open the sandbox and choose **More → Make a copy**: its name, if it also keeps the programs, and when it is deleted. If Backups has a place outside of the nodes, the copy can go there too.

A copy (snapshot) lets you prepare a sandbox once and start many from it. The sandbox goes on:

```bash
norix sandbox snapshot create --id lab --name ready
norix sandbox snapshot ls
norix sandbox create --project <project-id> --name test-1 --snapshot ready
norix sandbox snapshot rm ready
```

- It has **the files**, without the programs. With `--memory`, in a micro-VM, it also has the programs where they are at that moment: the new sandbox goes on from there, in less time than a start.
- Some images, such as the ones of databases, keep a folder in a volume of their own, which Docker leaves out of a copy. If there are files in it, Norix says so and makes no copy. A micro-VM does not have this limit.
- **It never has secrets.** They are not in the files that Norix writes; what your programs wrote is in the copy. One with secrets or with an identity cannot be copied with its memory, because they could be in it. Give each new sandbox its own.
- Every sandbox from a copy is another computer: another name, address, card, clock and random numbers, also when they come from the same memory. In a micro-VM it also gets another `machine-id`, and loses the keys of its SSH server. A program that keeps random numbers in its own memory still has the same ones: start it after the copy.
- It starts in the node where the copy is, with the same isolation and disk, and with `--memory` also with the same size.
- A copy is deleted after 30 days, or `--days`, at most 365. The sandboxes that started from it do not change. An organization has at most 100 copies, and 50 GB (`NORIX_SANDBOX_SNAPSHOT_GB`); they also count in the disk of the quota of the team.
- **They are not encrypted** in the disk of the node, as the files of the sandboxes are not. What leaves the node is.
- **To keep one outside of its node, or to start from it in another one**, add `--outside`: [below](#outside-of-the-node).

### Outside of the node

`--outside`, in `snapshot create` and in `template build`, also sends the copy to the place that you chose in **Backups** (Cloudflare R2, Amazon S3 or another one that works like S3). Then:

- When its node is lost, full or paused, another node with the same isolation gets the copy and starts the sandbox. The first time it takes as long as the download. A node that has it already always comes first.
- A new version of a template that somebody used in the last week, or that has [sandboxes that are ready](#sandboxes-that-are-ready), goes to all the nodes that can start it, before somebody asks.
- **It is encrypted in the node, with a key that is only for that copy** (AES-256-GCM). The panel keeps the key, encrypted with its own. A file that somebody changed or cut is refused. If you lose the database of the panel or its key, these copies cannot be opened.
- With `--memory`, and in a template of a micro-VM, the other node needs the same version of the hypervisor and the same model of processor, because the memory has what they had. Norix looks at it and says so. A copy of only files goes to any node with the isolation.
- It has the image of the sandbox too, so it can be large. Deleting the copy also deletes the file.

### Pause

In the panel, **Pause** is the main button of a sandbox in a micro-VM, and then **Continue**. **Stop** is in the menu next to it.

`norix sandbox pause --id lab` saves its memory in the disk and frees the memory of the node. `norix sandbox resume --id lab` goes on where it was, with its programs in the background, its terminals with a name and its address. Commands that somebody was waiting for, and connections with the outside, end.

- Its time (`ttl_seconds`) goes on. When it ends, the sandbox is deleted.
- To pause when nobody uses it: `--idle 600 --idle-action pause --isolation require-microvm`.
- If it cannot be paused, it goes on, and the error says why. If it cannot go on after a pause, it fails, and the next start goes on with only its files.

### Fork

In the panel, **More → Duplicate**, with how many you want and if they have its programs or only its files.

`norix sandbox fork --id lab --count 3` makes three sandboxes like this one, with its programs where they are, to try several ways at once. At most 10. If one cannot start, none stays. One with secrets, or in another isolation, needs `--files-only`.

### Go back to where it was

A program that writes code makes mistakes. Save a **checkpoint** before something that can break the sandbox, and go back if it goes wrong:

```bash
norix sandbox checkpoint create --id lab --label "before the migration"
norix sandbox exec --id lab -- ./migrate.sh                  # it breaks everything
norix sandbox checkpoint restore --id lab               # the sandbox is as it was
norix sandbox checkpoint ls --id lab
norix sandbox fork --id lab --checkpoint CHECKPOINT_ID  # try another way from there, in another sandbox
```

With the SDKs, a step makes its checkpoint, and can undo by itself:

```python
with sandbox.step("migration", undo_on_error=True):
    sandbox.run("./migrate.sh")
    check(sandbox)          # with an exception, the sandbox goes back
```

```ts
await sandbox.step("migration", async () => { await sandbox.run("./migrate.sh") }, { undoOnError: true })
```

- In a micro-VM that runs, without secrets and without volumes, a checkpoint also has **the programs**, and they go on from that moment. In the others, and with `--files-only`, it has only the files, and the programs end when it goes back.
- **What the sandbox has now is lost when it goes back**, if no checkpoint has it: save another one before if you could want it. Its address, its ports, its rules, its time and its volumes stay as they are. What is in a volume does not go back.
- After going back, it gets new random numbers and its clock is right, as [a copy](#copies) does. Connections with the outside end.
- The checkpoints are a tree: if you go back and save another one, it is another branch. `restore` without an id goes to the one where the sandbox is.
- They end with their sandbox. To keep one for longer, make a [copy](#copies).
- One sandbox has at most 50, and then a new one is an error: nothing is deleted without saying it. `--keep 20` deletes the oldest ones after the new one; the SDKs do it in `step`. Their size counts in the space of the copies and in the quota of the team.
- The assistants have it too, with `norix_sandbox_checkpoint` and `norix_sandbox_undo` ([MCP](./mcp.md)).

CI measures both in each change, in the same table as [the starts](#how-fast-it-starts).

## Templates

In the panel, **Sandboxes → Saved → New template**: what it starts with and its steps, one in each line. Its page shows the output while it is prepared. If a step fails, it says which one, and the version of before is still used. **Change** prepares the next version, and **Have some ready** keeps [sandboxes that are ready](#sandboxes-that-are-ready). To use it, press **Create a sandbox** there, or choose **Something saved** in the form of a new one.

A template is what a sandbox starts with, made once: your packages, your files, and in a micro-VM also a program that is already running.

```bash
norix sandbox template build --project <project-id> --name tools --from python \
  --run "apk add git" --run "pip install requests"
norix sandbox create --project <project-id> --name lab --template tools
norix sandbox template ls
norix sandbox template rebuild --project <project-id> tools
norix sandbox template rm --project <project-id> tools
```

- `--from` is `blank`, `python`, `node`, `go`, another template, or an image: `image:debian:12-slim`. Only public images: the node asks the registry every time, and never uses one that it has for an app. A sandbox cannot start from an image without a template.
- Each `--run` is a command for `sh`. The first one that fails ends the build, and you see its output. The build has the whole internet, or only what `--allow` says; the sandboxes that start from it have their own rules.
- **A version never changes.** Another build of `tools` makes the next one. `--template tools` is the last one that is ready, and `--template tools@2` is always that one. Norix keeps the last 3; the sandboxes that started from an older one do not change.
- **In a micro-VM** its sandboxes go on from its memory. `--start "node server.js" --ready "wget -q -O - localhost:3000"` leaves the program running, and the build waits until the second command ends well. A program that keeps random numbers in its memory has the same ones in all of them.
- **Do not put a secret in a template**: everybody who starts from it can read it. Give it to the sandbox with `--secret`.
- It takes the size and the isolation of its build (`--memory-mb`, `--disk-mb`, `--isolation`). It is in the node that built it, and its sandboxes start there; with [`--outside`](#outside-of-the-node), also in others. A build ends after 55 minutes.

Three to start with, in [`examples/sandbox-templates`](../../examples/sandbox-templates/). CI builds them. Run one with your project, `sh examples/sandbox-templates/python.sh <project-id>`, or copy it and change it:

| File | Template | It has |
|---|---|---|
| `python.sh` | `python-tools` | numpy, pandas, requests and pytest |
| `node.sh` | `node-tools` | TypeScript and tsx |
| `rust.sh` | `rust-tools` | Cargo, clippy and rustfmt |

### Sandboxes that are ready

`norix sandbox pool set --project <project-id> --template tools --size 2` keeps two of them started. Who asks for a sandbox with the same template, isolation and size gets one of those, with its own name, secrets and internet, and Norix starts another one in its place.

- They use memory and count in the quota of the team, so there is none until you ask. `--size 0` ends them. At most 32 for each kind.
- `norix sandbox pool ls` says how many are ready, how many requests got one (`hits`) and how many did not (`misses`), and why some are missing.
- When a node has no room for a sandbox that somebody asks for, the ones that wait end first.
- One with volumes or with an identity always starts from zero.

### How fast it starts

From the request until the first command answered, measured by CI in a shared server with 4 processors and the program of the agent without optimizations. A server of yours can be faster:

| Isolation | How it starts | Half of the times, in less than | 95 of 100, in less than |
|---|---|---|---|
| Micro-VM | From zero | 308 ms | 358 ms |
| Micro-VM | From a template | 178 ms | 201 ms |
| Micro-VM | One that was ready | 44 ms | 81 ms |
| Micro-VM | 10 at once, from a template | 947 ms | 1103 ms |

CI measures it in each change, 15 times each one, and fails when it is much slower. The table of each run is in the summary of the job *Sandboxes in micro-VMs*.

## Volumes

In the panel, **Sandboxes → Saved → New volume**. Then choose it in **More options** when you create a sandbox. The list says who uses each one; the ones that nobody uses can be duplicated and deleted.

A volume has files that stay when a sandbox ends:

```bash
norix sandbox volume create --project <project-id> --name data --size-mb 2048
norix sandbox create --project <project-id> --name lab --volume data:/data
norix sandbox volume ls
norix sandbox volume rm data
```

- **One sandbox at a time has it**, until somebody destroys that sandbox or its time ends, also while it is stopped or paused. Two at once would damage the files. The exception is [a session](#sandboxes-that-work-together) in containers or gVisor.
- Only `volume rm` deletes it, with its files, for ever. Destroying the sandbox does not.
- It is in one node, and its sandboxes start there. It is for micro-VMs, or for containers and gVisor, and never for both: the node does not open a disk that a micro-VM wrote. `--isolation` chooses, with the same words as for a sandbox; without it, it is for the best one that there is.
- **Backup**: `norix sandbox volume create --project <project-id> --name data-monday --from data` makes another volume with its files, in the same node, when no sandbox has it. To keep the files outside of the node, start a sandbox with the volume and take them with `norix sandbox cp`.
- It has its size from the start (1024 MB, or `--size-mb`), and it counts whole in the disk of the quota of the team. In the node it takes what its files take. An organization has at most 100.
- A node with volumes cannot be deleted while it answers: delete them first. If the server is lost, its volumes are lost. A copy of a sandbox does not have what is in its volumes, and one with volumes cannot be copied with its memory.
- They are not encrypted in the disk of the node.

## Sandboxes that work together

Each sandbox is alone: it does not see the others. For several agents that share a task, or a program with its database, make a **session**. Its sandboxes have a private network between them, and end together:

```bash
norix sandbox session create --project PROJECT_ID --name team --ttl 7200
norix sandbox create --project PROJECT_ID --name data --template python --in team
norix sandbox create --project PROJECT_ID --name web --template python --in team
norix sandbox exec --id data --background -- python -m http.server 8000
norix sandbox exec --id web -- python -c "import urllib.request as r; print(r.urlopen('http://data.session:8000').status)"   # the others find it as <name>.session
norix sandbox session ls
norix sandbox session destroy team                  # with all of its sandboxes
```

With the SDKs: `with client.session(project, "team") as team:` in Python, `createSession` in TypeScript, and `session_id` when you create a sandbox. The assistants have `norix_sandbox_session`.

- **They see each other in all the ports, and nothing else comes in**: not a sandbox of another session, not one without a session, not one of another project or organization. Their rules for the internet do not change: with `--egress deny`, a sandbox reaches its session and nothing more.
- The name is the one of the sandbox, in lower case and with `-` in the place of anything that is not a letter from a to z or a number. Two of a session cannot have the same one.
- They are all on **one node**, the one of the first sandbox. If there is no room there, the next one is an error that says so. If the node is lost, they wait for it: they do not move to another.
- They can have different isolation. A micro-VM and a container of a session also see each other.
- `--max` is how many it can have: 10, and at most 20. `--max-cpu` and `--max-memory-mb` are for all of them together. The quota of the team counts too.
- All of them end when the session does, at most after 7 days. `norix sandbox session extend team --ttl 7200` gives more time to all of them.
- **A volume for all of them:** several sandboxes of a session can have the same [volume](#volumes), if they are in containers or gVisor. In micro-VMs they cannot, because two systems that write in one disk break it: send the files by the network.
- What you trust is the session: a program that takes one of its sandboxes can talk with the others. Ask for a password in your database there too.

## What happened and what it uses

In the panel, the page of a sandbox has **Activity**, with what happened and where it went on the internet, and **Summary**, with what it uses now. **Sandboxes → Usage** adds up the last 30 days by project, by sandbox or by day, and downloads them as CSV. What the terminal shows is not saved, unless somebody asks for it: see [recordings](./sandbox-recordings.md). An owner can send the output of the commands [outside of Norix](./log-drains.md#the-output-of-the-sandboxes).

```bash
norix sandbox events --id lab              # its states, its commands and what was strange
norix sandbox destinations --id lab        # where it went on the internet; --denied: where it could not go
norix sandbox stats --id lab               # processor, memory, disk and network, now
norix sandbox usage --days 30 --by project # hours, processor, memory, disk and network; also by sandbox or day
norix sandbox place --isolation require-microvm --memory-mb 2048   # where it would start, and why not in the others
```

- The node counts from outside, every 15 seconds, so nothing inside a sandbox can change it. It sees names, addresses, ports and sizes. **It does not see what they say**, and the events have the name of each program, never its arguments: a secret can be there.
- A destination is a name when the sandbox asked for it to the DNS of Norix, and an address when it did not. At most 2000 for each sandbox; many at once are one line.
- Events and destinations stay 30 days (`NORIX_SANDBOX_HISTORY_DAYS`), also after the sandbox, which leaves the list after the same time. The usage stays 400 days. Of each sandbox, a node writes down 600 new destinations at once and then 50 in a minute. What goes over it is not in the list, and counts as a `scan`.
- `/metrics` has the sandboxes by state and isolation, and what each running one uses, with its id and without its name.
- What a sandbox uses needs a node with cgroup v2, as any current Linux has. Without it, only the destinations are counted.

### While it happens

`norix sandbox events --follow` stays and shows each event when it happens, of one sandbox with `--id` or of all of them. In the API it is `WatchSandboxEvents`. Each message has `after`: if the connection is cut, send the last one and it goes on from there. After a cut, an event can come twice: look at its `id`. The panel closes the connection after an hour, and then the CLI opens it again. At most 50 at once in an organization.

To tell **another program**, use the [notifications](./ops.md#project-notifications): a destination of type `webhook` with the event `sandbox.changed` gets a message each time that a sandbox starts, runs, is paused, stops, fails or ends. It is off until somebody chooses it. It has `sandbox_id`, `sandbox_name`, `state`, `message`, `at` and `event_id`. It can be late up to 20 seconds, and if your program does not answer, Norix tries again. The messages have no signature: put a long secret in the address, and ask the API before you do something important.

### A work of many hours

What is open in a sandbox does not need your connection: [a terminal with a name](#files-and-terminal) and [a program in the background](#programs-in-the-background) go on when you close the computer, and when the panel stops. In a micro-VM they are also there after [a pause](#pause), exactly where they were.

### Limits of the network

In the panel, an owner chooses in **Sandboxes → Rules** what to do when a sandbox abuses the network: say it, slow it down or stop it. The numbers are changed with the CLI.

A sandbox that attacks others from your server is your problem. Norix says when one looks like that, in its events:

| Signal | When |
|---|---|
| `connections` | More than 1000 connections at the same time |
| `scan` | More than 300 different destinations in a minute, or more than the node writes down |
| `mining` | A connection to a port that the mining of coins uses, with the processors full for 10 minutes |
| `bandwidth` | More than the megabits that you choose. Without it, there is no limit |

`norix sandbox limits` shows them, and an administrator changes them for the whole organization: `norix sandbox limits --mode limit --connections 200 --mbit 50`. The mode `watch`, the one by default, only says it; `limit` also refuses what goes over; `stop` also stops the sandbox. A signal is not a proof: a crawler looks like a scan.

## Rules of the organization

In the panel, only for owners: **Sandboxes → Rules**. They are for all the projects; the ones of one project are written with the CLI. When the rules do not permit what a person asks for, the form says what to change, with **Ask for permission** if you let people ask. The request appears in **Rules**, where an owner allows it for a day or refuses it.

An owner can say what the sandboxes can be, for all the projects or for one more. They count for everybody, also for the owners:

```bash
norix sandbox policy set --isolation require-gvisor --egress restricted \
  --allow @python --allow "*.example.com" --template python --template "image:ghcr.io/acme/*" --approvals
norix sandbox policy ls
norix sandbox policy requests
norix sandbox policy approve <request>
```

- Each option is a limit: the least isolation, the templates (`python`, one of yours, `image:…*`, `agent:*`), the most of internet (`open`, `restricted` or `deny`) and the only addresses that can be opened, also with a [credential](#keys-that-the-sandbox-never-has). `policy set` writes all of them again; without options there are no rules. With `restricted` and no address, people choose theirs, but not a range that is most of the internet (wider than `/8`).
- One that does not say its isolation gets the one of the rules. One that asks for less gets an error that says which rule.
- `--project` adds rules for one project. The ones of the organization still count there.
- With `--approvals`, what is not permitted becomes a request for the owners. A yes is for that person and that same thing, for a day; then the person asks for the sandbox again. If one of the rules has no `--approvals`, nobody can ask.
- They are looked at when somebody creates a sandbox, a template or a pool, or changes the internet. What is running stays as it is. To close its internet, or to open less, is always possible.
- Every change, request and answer is in the [audit log](./audit-export.md).
- Other rules [ask a person](./sandbox-approvals.md) while the sandbox works: before it reaches a new site, uses a key or runs a command.
- `--record` [records](./sandbox-recordings.md) every new sandbox.

## Coding agents

A coding agent runs commands without asking. In a sandbox it cannot touch your server, and it only reaches its model and what you allow:

In the panel: **New sandbox → A coding agent**, with [your model](./sandbox-models.md). The terminal opens and shows the installation, a few minutes the first time. If it fails, it says why, with **Try again**. With the CLI:

```bash
norix sandbox agents                      # The ones that there are, and the key that each one needs
export ANTHROPIC_API_KEY=…
norix sandbox create --project <project-id> --name helper --agent freehand --secret ANTHROPIC_API_KEY --ttl 86400
norix sandbox shell --id helper           # The first time it installs the agent; then it opens it
norix sandbox shell --id helper -- sh     # A normal terminal, to look at what it did
```

- **Better without the key inside:** connect your model once, with a budget, and use `--model` in the place of `--secret`. See [Models for the sandboxes](./sandbox-models.md).
- With `--secret`, **the agent can read its own key**, and it could write it in what it sends to its model. Use a key only for this, with a limit of spending.
- While it is being installed, it also reaches the places it comes from (`pypi.org`, `deb.debian.org`…), without the key. Then that closes.
- To let it clone a repository or install packages, add `--allow github.com:443` when you create it, or `norix sandbox egress` later.
- Its sessions stay while the sandbox exists, also stopped. **To destroy the sandbox deletes its work, its sessions and its key.** Copy what you want to keep.

Norix does not make these agents and does not have them inside: each sandbox installs its own from its authors. FreeHand is in alpha. We checked how Norix opens an agent with one of our tests; FreeHand and Aider themselves have not been tried here yet.

Yours can be there too: a file for each one in a folder of the panel, and its path in `NORIX_SANDBOX_AGENTS_DIR`. [The ones of Norix](../../control-plane/internal/sandboxagents/agents) are the example. If a file is wrong, the list says which one and what field.

## Ports

A program of the sandbox can have an address: `https://8080-<id>.<your domain>`. First, give the panel a domain only for this, with a wildcard:

1. In your DNS, `*.sandbox.example.com` to the server of the panel.
2. `NORIX_SANDBOX_DOMAIN=sandbox.example.com` in the panel, and start it again.

The proxy that Norix installs gets a certificate for each address in its first visit, so that one takes some seconds. The public authority gives 50 new ones in a week for each domain: with more, use a proxy of yours with a certificate for `*.sandbox.example.com`.

**With a name of yours**: point the DNS of `demo.example.com` to the server of the panel, and `norix sandbox ports --id lab --open 8080 --domain demo.example.com`. It does not need the domain with the wildcard, and it has the same access as the other address. When you close the port, the name is free again. When the sandbox ends, it stays with your organization for 30 days: until you take away the DNS, what answers there would look like yours. Take it away when you stop using the name. In the panel, **Open a port → Use a name of yours**. Without `NORIX_SANDBOX_DOMAIN`, the panel always asks for the name.

If your organization [asks for a code](./domains.md#prove-that-a-domain-is-yours), the port does not open until its `TXT` record is there. The list says **Needs the code**; in the terminal, `norix sandbox ports --id lab --check 8080`. An access by token gets its token then.

If the proxy is yours, send all of those names to the panel with their `Host`. With Caddy, `on_demand_tls` can ask `http://<panel>/api/sandbox-domains/ask` before it makes a certificate: the panel says yes only for a port that is open.

Do not use a name below the domain of the panel if you can choose: what answers there is code that nobody checked.

| `access` | Who enters |
|---|---|
| `token` (default) | Who has its token: `?norix_token=…` once in a browser, or the header `X-Norix-Token` |
| `public` | Everybody with the address |
| `private` | An administrator, with an access token of the panel in `X-Norix-Token` |

The address closes with the sandbox. When you close a port, or open it again with another access or token, the visits that are there end in a few seconds. The program has to listen on all of its addresses (`0.0.0.0`), not only on `127.0.0.1`.

## API

Connect JSON in `/api/v1.SandboxService/…`, with the same access tokens as the rest of the panel. [All the methods and fields](../reference/sandbox-api.md). A program that already uses the SDK of E2B can [keep a part of it](./e2b-compat.md) (Experimental).

Errors have the usual code and message of Connect, and a detail `v1.SandboxError` with a reason that does not change:

| Reason | What to do |
|---|---|
| `INVALID` | Correct the request |
| `NOT_FOUND` | It does not exist, or it is of another organization |
| `QUOTA` | Your team is at its limit |
| `NO_NODE` | Connect a node, resume it, or free memory |
| `ISOLATION` | Prepare a node for micro-VMs or gVisor, or ask for less |
| `NODE_OFFLINE` | Try again when the node is back |
| `NOT_RUNNING` | Start it, or create another one |
| `START` | The node could not start it: the message says why |
| `FILE` | The file does not exist, or it cannot be read or written |
| `POLICY` | The [rules of the organization](#rules-of-the-organization) do not permit it |
| `UNSUPPORTED` | Not in this version, or not on this node |

Only owners and administrators create and use sandboxes. The rest of the team sees the list.

## Limits

| Setting | Default | Maximum |
|---|---|---|
| Processors | 1 | 64 |
| Memory | 512 MB | 262144 MB |
| Time | 1 hour | 7 days |
| Disk | `NORIX_SANDBOX_DISK_MB` of the panel (5120) | The same |
| Processes | 512 | 512 |
| Programs in the background | | 32 |
| Open ports | | 16 |
| Output of `ExecSandbox` | | 1 MiB. `StreamExecSandbox` has no limit |

- The node looks at the disk every 15 seconds and stops the sandbox that wrote too much, so it can go over for a moment.
- `ExecSandbox` ends after 60 seconds, or `timeout_seconds`, at most 600. The exit code is then 124. `StreamExecSandbox` has no limit unless you give one.
- When the client goes away, its command ends (a [terminal with a name](#files-and-terminal) does not). To leave a program running, start it [in the background](#programs-in-the-background).
- **Where it starts**: in the node with the strongest isolation of the ones that it accepts, then the one with fewer sandboxes. Memory is never promised twice. The processors are shared: a node takes 16 processors of sandboxes for each one that it has (`NORIX_SANDBOX_CPU_FACTOR`).
- **One that takes all that it can does not stop the others.** Processors and memory have their limit in the node, and the memory that a program leaves goes back to the server, also from a micro-VM. The speed of the disk has no limit until you set `NORIX_SANDBOX_DISK_MBPS` in the agent; it is for the sandboxes that start later. For containers and gVisor, Docker has to be on a disk or a partition (not on btrfs or ZFS).
- The quota of a team (sandboxes, processors, memory) counts the ones that are stopped too.

## Without a node: on the server of the panel

As in 1.0.0, when no node can take a sandbox and the panel has access to [Docker](./docker-socket.md), it runs there, as a container. Only commands work: no terminal, files, ports, stop, or rules for the internet (only all or nothing). That server has the database and the keys of Norix, so do not do it with code that you do not trust. A panel for other people never does it.

`NORIX_SANDBOX_WARM_POOL_SIZE`, `NORIX_SANDBOX_READ_ONLY` and `NORIX_SANDBOX_EXEC_TIMEOUT` are of these sandboxes; the last one is also the limit of `ExecSandbox` on the nodes.

## Settings

| Where | Variable | What it does |
|---|---|---|
| Panel | `NORIX_SANDBOX_RECORDING_DAYS`, `NORIX_SANDBOX_RECORDINGS_MB` | Days and megabytes of the [recordings](./sandbox-recordings.md) (30, 512) |
| Panel | `NORIX_SANDBOX_DISK_MB` | What each sandbox can write |
| Panel | `NORIX_SANDBOX_SNAPSHOT_GB` | What the copies of an organization can take together (50) |
| Panel | `NORIX_SANDBOX_NODE_LOSS_MINUTES` | After how long a sandbox of a lost node starts again in another one, without its files. 0, the default: never |
| Panel | `NORIX_SANDBOX_RUNS` | Items of [batches](./sandbox-batches.md) at the same time in an organization (20) |
| Panel | `NORIX_SANDBOX_KITS_DIR` | A folder with more [kits](./hosted-mcp-servers.md#how-long-it-lives), or your own version of one |
| Panel | `NORIX_SANDBOX_CPU_FACTOR` | Processors of sandboxes for each processor of a node (16) |
| Panel | `NORIX_SANDBOX_HISTORY_DAYS` | How long the events and the destinations stay (30) |
| Panel | `NORIX_SANDBOX_DOMAIN` | The domain of the ports |
| Panel | `NORIX_E2B` | With `1`, a program that uses the SDK of E2B can use the panel (off) |
| Panel | `NORIX_SANDBOX_AGENTS_DIR` | A folder with your own coding agents |
| Agent | `NORIX_SANDBOX_DISK_MBPS` | Megabytes in a second that each sandbox can read, and write, of the disk of the node. 0, the default: no limit |
| Agent | `NORIX_SANDBOX_DNS` | The DNS server that the agent asks. Without it, the ones of the node |

## Problems

| You see | Then |
|---|---|
| "no node can run sandboxes now" | The agent of the node is from 1.0.0, or its Docker does not answer. [Update it](./nodes-agents.md) |
| "no node has gVisor" after you installed it | Look in the log of the agent (`journalctl -u norix-agent`): it says what did not pass its test |
| "no node can limit the internet of a sandbox" | Install `nftables` on the node, and run the agent as a service, not in a container |
| A name does not work, and it is allowed | The program can have its own DNS (DNS over HTTPS). Use the one of the system |
