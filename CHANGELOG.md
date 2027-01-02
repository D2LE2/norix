# Changelog

## Unreleased

### Added

- **Sandboxes for your agents** (#442, #496), in beta: an agent of the Claude Agent SDK, the OpenAI Agents SDK or LangGraph runs its commands in a sandbox, and not in your computer. In the SDK for Python, with an example of each one. [Guide](docs/user/agent-frameworks.md).
- **A browser and a desktop in a sandbox** (#439, #440), in beta: `norix sandbox kit prepare browser`, and Playwright or an assistant moves a real Chromium, which only reaches the sites that you allow. The desktop has windows, and both are seen and used with `norix sandbox screen` and `input`. In the CLI, the API, the SDKs and the assistants; their page in the panel comes later. [Guide](docs/user/sandbox-browser.md).
- **MCP servers in a sandbox** (#493), in beta: the tools of other people run apart from your data, and your assistant reaches them in an address with its own token. Three are ready, and you can add yours. In the CLI and the API. [Guide](docs/user/hosted-mcp-servers.md).
- **Sandboxes that start alone** (#495), in beta: `norix sandbox trigger create` runs a command in a new sandbox with each signed webhook, at a time, or with each message of a stream of NATS. The same delivery runs once, and the result goes, signed, to the address that you choose. In the CLI and the API; its page in the panel comes later. [Guide](docs/user/sandbox-triggers.md).
- **The same work many times** (#494), in beta: `norix sandbox batch run` runs a command for each item of a list, each one in its own sandbox, with how many at the same time, attempts, a limit of time and the files to keep. A batch leaves a quarter of each node free for the rest. In the CLI, the API, the SDKs and the assistants; its page in the panel comes later. [Guide](docs/user/sandbox-batches.md).
- **A sandbox starts with the code of a repository** (#492), in beta: `norix sandbox create --git owner/name`. Then `norix sandbox git diff` says what changed, and `git propose` opens a pull request in a new branch. No key enters in the sandbox: the panel reads and writes, and refuses files that start something alone in your server until you allow them. In the API, the SDKs and the assistants; its page in the panel comes later. [Guide](docs/user/sandbox-git.md).
- **Code that keeps its variables, as in a notebook** (#438), in beta: `norix sandbox code` runs Python or JavaScript in a sandbox, and the answer has what it prints, its errors, and its tables, charts and pages apart. In the API, the SDKs and the assistants, who see the charts; its page in the panel comes later. [Guide](docs/user/sandboxes.md#run-code-as-a-notebook).
- **Sandboxes that work together** (#488), in beta: the ones of a session have a private network, find each other as `name.session`, can share a volume and end at the same time, and nothing else reaches them. With `norix sandbox session` and `--in`, the API, the SDKs and the assistants; its page in the panel comes later. Update the agents too. [Guide](docs/user/sandboxes.md#sandboxes-that-work-together).
- **A sandbox goes back to where it was** (#487), in beta: `norix sandbox checkpoint` saves it before something that can break it, and `restore` undoes what came after, in the same sandbox. In a micro-VM without secrets, with its programs too. They make a tree, and another sandbox can start from any of them. In the API, the three SDKs (`step`, that can undo by itself) and the tools for the assistants; its page in the panel comes later. Update the agents too. [Guide](docs/user/sandboxes.md#go-back-to-where-it-was).
- **What happens to the sandboxes, while it happens** (#443): `norix sandbox events --follow` and `WatchSandboxEvents` in the API show each event, and go on after a cut. Another program can get a message each time that a sandbox changes, with the new event `sandbox.changed` of the notifications; nobody gets it without choosing it. [Guide](docs/user/sandboxes.md#while-it-happens).
- **See again what a sandbox showed** (#489), in beta and off: with `--record`, or a rule of an owner for every new sandbox, Norix saves what its commands and its terminals write, and the node removes the secrets before. For 30 days, also when the sandbox is gone. With `norix sandbox recording` and the API; its page in the panel comes later. Update the agents too. [Guide](docs/user/sandbox-recordings.md).
- **What an assistant did in its sandbox, as traces** (#489), in beta: each command, each request to its model with its tokens, each place where it went and each question to a person go with OpenTelemetry to a destination of yours, without their content. The `traceparent` of your program goes on inside. Off until a destination asks for it, in the panel or with `norix drains add --sandbox-traces`. Update the agents too. [Guide](docs/user/agent-tracing.md).
- **A sandbox asks a person before** (#490), in beta: with the rules of an owner, it waits for a yes before it reaches a new site, uses a key that the node adds, or runs a command of the API. No answer in 10 minutes is a no. With `norix sandbox hold`, the API and a new notification, `sandbox.waits`; its page in the panel comes later. Update the agents too. [Guide](docs/user/sandbox-approvals.md).
- **A model for the sandboxes, without its key and with a budget** (#486), in beta: connect Anthropic, OpenAI or any provider with the API of OpenAI once, also one in your network, and the sandboxes use it at `http://model.norix:4180`. Norix counts the tokens that the provider says, and when a budget of the team, a project or a sandbox is used up, the next request gets a `429` that says why. 2 million tokens a day by default. In **Sandboxes → Models**, with what each one spends and who, and with `norix sandbox model`, the API, the SDKs and the assistants. Update the agents too. [Guide](docs/user/sandbox-models.md).
- **The map of a project** (#823): **Map**, next to the list, joins its domains, its apps and its databases, with the state of each one, and shows which domain does not open and why. [Guide](docs/user/projects-workloads.md#list-and-map).
- **What to ask an AI assistant** (#822): the page has questions that are ready to copy, with the names of your apps. An assistant also sees the processor and the memory that each app and each database uses now, so it can say which one uses the most. [Guide](docs/user/mcp.md#what-to-ask).
- **An hour, a day or 7 days in Metrics** (#821), to see what happened last night: each node with its highest value and when it was, the times when it did not answer, and the five apps that use the most memory. Norix keeps it from this version on. [Guide](docs/user/dashboard.md#metrics).
- **What each app and each database uses** (#820): **Use**, in its summary, shows its processor and its memory during the last hour, with the highest value, and in a table. When an app has little memory left, the page says so and gives it more in the same place. Update the agents to see it. [Guide](docs/user/projects-workloads.md#what-it-uses).
- **A memory limit for a database** (#832): a new one from the panel can use 512 MB, and the ones that you have stay without a limit until you set it. It changes without stopping the database, in the panel, the API, the CLI and Terraform. A full Redis refuses new data and never deletes yours. [Guide](docs/user/databases.md#its-memory).
- **What a Compose app uses** (#833): all its services together during the last hour, what each one uses now and its limit, and its place in the list of Metrics. When a service is near its limit, the page says which one. [Guide](docs/user/compose-stacks.md#what-it-uses).
- **Prove that a domain is yours** (#829), off by default: a new domain of an app or of a port of a sandbox does not open until a code is in a `TXT` record of its DNS. In the panel, the API and `norix domain-proof`. [Guide](docs/user/domains.md#prove-that-a-domain-is-yours).
- The panel opens a port of a sandbox with a name of yours also without `NORIX_SANDBOX_DOMAIN` (#829), as the API and the CLI did already.
- **Apps that stop when nobody visits them, and wake up with the next visit** (#357, #359, #725), in beta: in the app, **Settings → When nobody visits it** (#360), or `norix idle on --workload-id … --after 15m`. The first visit waits and gets its answer, a WebSocket or a download keeps the app on, and it also works with the panel off. For any app in a container with one replica and no volume. It is off by default, and no app changes with the update. Update the agents to use it. [Guide](docs/user/idle-apps.md), and [what it takes and saves](docs/user/footprint.md#apps-that-sleep-without-visits) (#362).
- **Sandboxes → Usage and Rules** in the panel (#451): what was used in 30 days by project, sandbox or day, with a CSV; the rules of the organization, the requests that wait for an owner, and what to do with a sandbox that abuses the network.
- **Sandboxes → Saved** in the panel (#451): templates with their output while they are prepared, copies and volumes, and new sandboxes from them. The form of a sandbox also has a volume, and a pause when nobody uses it. When the rules of the organization say no, it says what to change, and asks an owner only if you want. In the API, `do_not_ask` does the same.
- **Choose the isolation of a sandbox in the panel** (#342): the strongest that there is, only a micro-VM, or never a simple container. The page of a node says which ones it has.
- **The page of a sandbox does more** (#451): pause and continue, duplicate, make a copy, what it uses now, what happened and where it went on the internet, and a name of yours for a port. [Guide](docs/user/sandboxes.md#copies).
- **Sandboxes in a micro-VM** (#391, #396, #397), in beta: on a node with KVM, each sandbox has its own Linux, and it is the first choice of `best-available`. `require-microvm` gets it, or an error that says what is missing. Everything works as in the other isolations: commands, files, terminals, ports, internet rules, secrets. Prepare the node with `scripts/microvm/fetch.sh`. **A node that has KVM and gVisor, and that you prepare for this, gives micro-VMs to the new sandboxes**; the ones that exist do not change. Tried in CI, and not on real servers yet. [Guide](docs/user/sandboxes.md#micro-vms).
- **One more layer around each micro-VM** (#789): Cloud Hypervisor starts with Landlock, and opens only the files of its own sandbox. It needs Linux 6.2; without it, `norix nodes list` says it in `sandboxProblem`, as it does when gVisor or the hypervisor cannot be used.
- **Copies of a sandbox** (#403, #423): `norix sandbox snapshot create`, and start others from it with `--snapshot`. In a micro-VM, `--memory` also keeps the programs where they are. Each new sandbox has its own identity and random numbers (#426), and a memory with secrets is never copied. [Guide](docs/user/sandboxes.md#copies).
- **Pause and fork** of a sandbox in a micro-VM (#429, #430): a pause frees its memory, and it goes on where it was, also when nobody uses it (`--idle-action pause`). A fork makes up to 10 sandboxes that go on from the same point.
- **Programs in the background in a sandbox** (#394): `norix sandbox exec --background`, `ps`, `logs` and `signal`, also in the API. They go on when nobody looks, and their output can be read later. [Guide](docs/user/sandboxes.md#programs-in-the-background).
- **A demo of an assistant that writes code in a sandbox** (#418), with a guide, and three templates to start with: Python, Node and Rust (#452).
- **The CLI does everything that the API of the sandboxes can do** (#474), and a test keeps it so: also show and rebuild a template, start a sandbox from a copy with `snapshot restore`, and make and delete files. Its errors say the reason.
- **Terraform makes the templates, the pools and the rules of the sandboxes** (#477): `norix_sandbox_template`, `norix_sandbox_pool`, `norix_sandbox_policy` and the data `norix_sandbox_templates`. The sandboxes themselves stay out of it.
- **What happens with the sandboxes when you update** (#473) is in the upgrade guide, and CI does it with the last published version: the panel first, with the agent of before, and then the agent.
- **A program that uses the SDK of E2B can use Norix** (#417, Experimental): with `NORIX_E2B=1`, the panel answers the part of its protocol that creates sandboxes, runs commands and uses files. It is off by default, and the rest says that it is not there. See `docs/user/e2b-compat.md`.
- **The SDKs of Python, TypeScript and Go do the same with the sandboxes** (#450): programs in the background, copies, pause, fork, volumes, templates and keys, and any other method of the API. In Python, a sandbox without a size takes the one of its template; before, it was always 1 processor and 512 MB, which are still what the panel gives without a template.
- **Several panels with the sandboxes** (#446): with `NORIX_PANEL_ADDRESS`, a panel reaches the sandboxes of a node that is connected to another one, and when a panel is lost its nodes go to the ones that are left. [How](docs/runbooks/POSTGRES_HA_FAILOVER.md#several-panels).
- The [limits of the sandboxes](docs/user/scale-limits.md#sandboxes), with load tests in CI (#445).
- **Rules for the sandboxes of the organization** (#447), with `norix sandbox policy set`: the least isolation, the templates, and what they can open on the internet. What is not permitted can be asked to an owner. `--allow @python`, `@node` or `@github` opens the addresses that go together. [Guide](docs/user/sandboxes.md#rules-of-the-organization).
- `NORIX_AUDIT_RETENTION_DAYS` deletes the old events of the audit log (#448), never one that a destination still waits for. By default they stay for ever, as before.
- **A name of yours for a port of a sandbox** (#437): `norix sandbox ports --open 8080 --domain demo.example.com`. The proxy that Norix installs gets the certificates of the ports on its own, only for the ones that are open; before, it needed one with a wildcard. [Guide](docs/user/sandboxes.md#ports).
- **Keys that a sandbox never has** (#435, #436): with `--credential api.openai.com=OPENAI_API_KEY`, the node adds the key to the calls of the sandbox, only for the methods and paths that you say, and it can change while the sandbox runs. [Guide](docs/user/sandboxes.md#keys-that-the-sandbox-never-has).
- **Copies and templates of sandboxes outside of their node** (#427, #428), with `--outside`: encrypted with a key for each one, in the same place as the backups. Another node can start from them, and the one that already has the copy comes first. [Guide](docs/user/sandboxes.md#outside-of-the-node).
- **Templates for the sandboxes** (#424): `norix sandbox template build` prepares an image with your commands, once, and in a micro-VM also with a program that is already running. Versions never change. A name of a template that does not exist is now an error; before, it was an empty sandbox. [Guide](docs/user/sandboxes.md#templates).
- **Sandboxes that are ready before you ask** (#402, #425), with `norix sandbox pool set`. None by default. [How fast each one starts](docs/user/sandboxes.md#how-fast-it-starts) is measured in CI (#400).
- `NORIX_SANDBOX_DISK_MBPS`, in the agent: how fast each sandbox can read and write the disk of its node (#433). There is no limit by default.
- **Volumes for the sandboxes** (#404): files that stay when a sandbox ends, with `norix sandbox volume create` and `--volume data:/data`, and a copy of one as a backup. [Guide](docs/user/sandboxes.md#volumes).
- **What a sandbox did and used** (#412, #406, #444): its events, every destination that it reached or could not reach, and the processor, memory, disk and network of each sandbox, project and day, also in `/metrics`. The node counts it from outside. [Guide](docs/user/sandboxes.md#what-happened-and-what-it-uses).
- **Limits for the network of the sandboxes** (#409): Norix says when one looks like a scan, like the mining of coins, or has too many connections, and it can refuse it or stop the sandbox. By default it only says it.
- `norix sandbox place` says where a sandbox would start and why not in the other nodes (#411). A node takes 16 processors of sandboxes for each one of its own (`NORIX_SANDBOX_CPU_FACTOR`); before, there was no limit.
- The sandboxes of a node that is lost can start again in another one, without their files (#413), with `NORIX_SANDBOX_NODE_LOSS_MINUTES`. It is off by default.
- An app in a micro-VM runs the program of its image (#342). It is still experimental.
- **18 more services that start with one click** (#329): WordPress, Ghost, Nextcloud, NocoDB, Metabase, Directus, Grafana, Meilisearch, changedetection.io, Memos, Actual Budget, Stirling PDF, FreshRSS, linkding, Mealie, Jellyfin, Qdrant and Flowise. **Norix also creates the database** of the ones that need it, with daily backups, also for Umami. The other services have the current version; the ones that you already deployed do not change. [Catalog](docs/user/app-templates.md).
- **A live replica of a PostgreSQL database on another server** (#738): in **Replica**, on the page of the database, or with `norix databases replica add`. If you lose the server of the main one, a person makes the replica the main one, and the apps follow it with the same address. When both servers work, the change loses nothing. When one is lost, Norix says until which moment the data is safe, and the old one never starts again by itself. The page says which apps move with it, and the reason when a change does not end. A replica is not a backup. [Guide](docs/user/databases.md#a-live-replica-on-another-server).
- **MariaDB** among the databases that Norix manages (#739), with the same as the others: private network, encrypted password, checked backups and restore. It needs about a fifth of the memory of MySQL. Update the agents too: an older one cannot make its backups. [Guide](docs/user/databases.md#engines).
- **Apps and sandboxes enter AWS, Google Cloud or Vault without a saved key** (#491): Norix signs a token that says which app it is, as GitHub Actions does, and changes it while the app runs. Each organization has its own keys. Norix can also read the secrets of Vault with a token of its own. The settings of each app show the steps of each cloud, ready to copy; also with `norix identity` and the API. Not tried with a real cloud account. Update the agents too. [Guide](docs/user/workload-identity.md).
- **The audit log in your SIEM or in a bucket, as it is written** (#485): in **Audit log → Send outside**, or with `norix audit add`: a signed webhook, syslog with TLS, or files in S3. Nothing is lost when the destination or the panel stop, and a new notification, `export.late`, comes when it is 15 minutes late. The new page **Audit log** says in words who did what. [Guide](docs/user/audit-export.md).
- **Secrets from Vault, OpenBao or AWS Secrets Manager** (#483): a variable says where the secret is, `${secret:vault:kv/app#DB_PASSWORD}`, and the app gets its value when it is deployed. Norix never saves it. If the store does not answer, only the deploys that need it fail, and they say why. In **Team & access → Outside secrets**, `norix secrets` and the API, and the variables of an app can choose one. [Guide](docs/user/external-secrets.md).
- **The logs and the metrics of the apps, outside of Norix** (#481): **Send the logs outside**, in Metrics, or `norix drains add` sends them to an OpenTelemetry server, to syslog with TLS, or to your own server as signed JSON lines. The nodes send them; an app never waits, what cannot be sent waits on the disk up to a limit, and `norix drains ls` counts what was lost. The apps of a project can also receive where to send their traces. What the commands write in the sandboxes can go too, if you choose it. Update the agents too. [Guide](docs/user/log-drains.md).
- **Terraform also manages databases, shared variables, and the labels and the pause of a node** (#337): `norix_database`, `norix_shared_variable`, and `labels` and `cordoned` in `norix_node`. [Guide](docs/user/terraform.md#databases).
- **Terraform can set the variables of an app** (#336), with `env_vars`. The plan hides them. Its [reference](terraform-provider-norix/docs/index.md) is written from the code, and `make release` prepares a version for the Registry, where it is not published yet. CI also imports and destroys each resource (#335). [Guide](docs/user/terraform.md#variables).
- **A coding agent in a sandbox** (#647): `norix sandbox create --agent freehand` (or `aider`, or one of yours), with the key of your model as a secret. It only reaches its model and what you allow, and it opens with `norix sandbox shell`. In the panel, choose it in **New sandbox**: the terminal opens and shows its installation. In beta. [Guide](docs/user/sandboxes.md#coding-agents).
- **Sandboxes on the nodes** (#383): each one in gVisor, with a kernel of its own, where the node has it (`scripts/install-gvisor.sh`). You can ask for an isolation, and Norix never gives a weaker one in silence. They have commands with live output, files, a terminal, ports with their own address, encrypted secrets, stop and start, more time, and an end when nobody uses them. They reach nothing until you allow a name or an address, and private networks stay closed. In the panel, with the API and with `norix sandbox`, which also copies files and opens a terminal that goes on after a cut (`--session` to come back later), and the SDKs of [Python](sdk/python/README.md) and [TypeScript](sdk/typescript/README.md). An [AI assistant](docs/user/mcp.md) of the panel can use them too. Closing a port also ends the visits that are there. It is in beta. Update the agents too: an older one cannot run them. [Guide](docs/user/sandboxes.md).
- **The images that nobody needs, and a warning before the disk is full** (#732). `norix nodes clean` shows the images that Norix built or downloaded on a node and that no app, version or job needs, and `--yes` removes them. `--automatic on` lets the node do it once a day; it is off by default. It never touches volumes, images of others or the versions that you can go back to. A new notification, `node.disk_low`, comes when less than 15 % is free. In the panel, Home says first which node has no space, its page shows what fills the disk, and **Free up space** shows the exact list. Update the agents. [Guide](docs/user/ops.md#the-disk-of-each-node).
- **Repositories** (#327): connect GitHub, GitLab or Gitea once, also your own server, and choose the repositories from a list, private ones too. An app can deploy alone on each push, and make a preview for each pull request, never for one from a fork. In GitHub, Norix has no permission to change the code. Not tried yet with real accounts of GitHub and GitLab. Update the agents too. [Guide](docs/user/git-providers.md), [ADR-012](docs/adr/ADR-012-git-providers.md).
- **Scheduled jobs** (#482): a command that runs at a time and ends, with the image and the variables of an app or with another image. Time zones, retries, a maximum time, and what to do when the previous one has not ended. Each time runs once, also when the panel in charge dies at that moment. From **New resource**, with its history and what each run wrote; also with the API and `norix cron`. Update the agents too. [Guide](docs/user/cron-jobs.md).
- **Backups of the volumes of the apps** (#484): **Backups** in the menu of an app, with the schedule, how many stay, where each one is, and restore. In its place, Norix stops the app, saves what is there now and starts it again; or in a new volume, to look first. Also with `norix volume` and the API, and in another app when the server is lost. [Guide](docs/user/volumes.md#backups).
- **One place outside for all the backups** (#484), chosen in **Backups** and checked before it is saved: Cloudflare R2, Amazon S3, Backblaze B2 or another one that works like S3. It is for the databases, the volumes and, new, the panel itself. `NORIX_BACKUP_S3_…` still works. [Guide](docs/user/ops.md#where-they-are-saved).
- **Recover the panel on a new server** (#480): `norix-control-plane restore FILE` puts a backup in an empty database, and the nodes connect again on their own. [The steps](docs/runbooks/DISASTER_RECOVERY.md) run in CI: the panel and its database are destroyed, and the apps never stop.
- Service objectives with alerts for Prometheus, and what to do when each one fires (#480): [SLO.md](docs/runbooks/SLO.md) and [INCIDENT_RESPONSE.md](docs/runbooks/INCIDENT_RESPONSE.md). `/metrics` also has the requests of the API, the deployments, the nodes and the age of the last backup.
- **Hosted mode** (#677): the panel runs nothing from its users on its own server, only on the nodes that you connect. Install or update with `--hosted`, or set `NORIX_HOSTED_MODE=1`. It is off by default, and it never deletes what the server already has. [Guide](docs/user/hosted-mode.md).
- **AI assistants** (#603): connect Claude Code or another MCP client from the panel, with nothing to install. It finds apps by their name, and can only look unless you choose more. The panel serves MCP at `/mcp`; `norix-mcp` stays for clients that need a local program.
- **Duplicate in another environment** (#617), in the menu of an app: the same settings, without data or domains. You choose which variables are copied, and it stays stopped until you deploy it.
- Notifications by **Telegram**, and for **every project at once**, also the ones that come later (#310). Before, each new project was silent until somebody added a channel to it.
- **Test** sends a message to a destination and says why it does not arrive (#310), also with `ProjectService.TestNotificationChannel`.
- A Wasm function can be deleted (#307), also with `WasmService.DeleteWasmFunction`. The nodes stop it and delete its file.
- An access token can **only look**, or do the same as you (#352). The panel suggests the first one.
- **Invite a person** with a link (#305, #344). They choose their password; the link works once, for 7 days. You can also change what a person can do, and remove them, which ends their sessions and tokens.
- An access token can expire in 30, 90 or 365 days (#305).
- A circle in the top bar of every page shows everything that is running (#626): deployments, backups, restores, nodes that are being emptied, apps that move and new domains. It says what each one does now, ends green, and stays red after a failure until you open it. `GET /api/tasks` gives the same list.
- `norix nodes cordon`, `uncordon`, `drain`, `undrain` and `delete` (#345). They accept the name or the id of the node, and `delete` asks for `--yes`.
- The project has a website, in English and Spanish, with the guide, the screens and a blog: <https://d2le2.github.io/norix/> (#561). It also serves the installers of the last release.
- Private Git repositories with a deploy key for each app, also with Compose (#328). Norix makes the key, keeps it encrypted and shows only the public part. A new app from a private repository waits until you say that you have added the key; an app that you have gets it in **Settings**. Also with the API: `/api/apps/<id>/deploy-key`. Update the agents too.
- You can choose the memory limit of an application when you create it and in its configuration (#573). The panel always sent 512 MB.
- You can choose the server of an application (#574). It goes there while the server is online and has room, and to another one otherwise. The page of an application lists the server, the state and the address of each replica, and the page of a database shows the name of its server.
- Automatic backups of databases (#522): every hour, day or week, on the server and in S3. Norix keeps the last 7, or the number that you choose, and never deletes the last good one. If one fails, the page says why and a notification arrives. Backups can also be deleted one by one. Update the agents too: an older one does not delete files. A schedule that was saved before did nothing, so it is removed.
- A page that compares **New resource** with the one of Coolify: what is alike, what is different and what is missing (#332).
- For contributors: CI compares every page of the panel with its saved image and shows what changed (#601).

### Changed

- In the panel, a table becomes cards when its own space is narrow, and not only on a phone: on a tablet its last buttons were cut.
- `NORIX_MICROVM_HYPERVISOR=auto` chooses Cloud Hypervisor, and Firecracker only when it is the only one installed (#723). **If you have both and use `auto`, your micro-VMs change to Cloud Hypervisor.** `scripts/microvm/fetch.sh` downloads the hypervisor and the kernel that Norix is tested with, and checks them (#461). It replaces `fetch-kernel.sh` and `fetch-firecracker-kernel.sh`, whose kernel did not start in any recent Firecracker.
- For contributors: the tests of micro-VMs start a real one in CI, and fail without KVM (#471). [How](docs/runbooks/CI_KVM_RUNNER.md).
- `norix nodes delete` and the panel refuse to remove a node that still has sandboxes, and to empty a node says which ones stay until their time ends (#401). `norix nodes drain --destroy-sandboxes` does not wait: it destroys them with their files.
- **A more careful style for the whole panel** (#733): one scale of text, an 8-point grid, larger rows and buttons, and glass on menus, dialogs and notices, which is opaque when the system asks for less transparency. A soft light on Home and on the page of a node says if all is well, always with a text. The sign-in, the first account and the welcome have an image that the browser draws, so nothing is downloaded. The text of the browser can be at 200 %.
- The backups of volumes are now in the working directory of the agent, or in S3 when it is set up (#484). The ones in `/var/lib/norix/volume-backups` stay there; Norix does not restore them.
- **A Compose app belongs to an environment** (#658): it has the network and the names of that environment, and Staging can have one with the same name as Production. The ones that you already have stay in Production, without a restart.
- **Behaviour change:** push webhooks from before 1.0.0-rc.1 no longer work (#678). They answer `410` and say how to create a new one. The panel marks them. [What to do before you update](docs/UPGRADE.md#to-100).
- **Sandboxes** have more limits (#388): the disk (5 GB, or `NORIX_SANDBOX_DISK_MB`), no core files, and always the seccomp filter of Docker. `NORIX_SANDBOX_READ_ONLY=1` makes their system read-only. In a node without gVisor they are still **not safe for code you do not trust**.
- For contributors: the panel and the website use [Bun](https://bun.sh) 1.4.5 instead of npm (#676). Run `bun install` in `web/`. Node is only needed for the browser tests. The panel that you use is the same.
- **Projects**, **Nodes**, **Domains** and **Databases** have pages and a search when they are long (#316).
- **Each environment is separate** (#616): it has its own app names, databases and private network. `web` of Staging cannot open the database of Production. The environments that you already have keep sharing the network, so nothing stops working, and your databases are now in Production. Update the agents too.
- The first account of the panel needs three answers (#296): your name, your email and a password. The installer prints a link that already has the installation token. Then a page shows the three steps to your first app.
- **Sign in** has the look of the panel and says which server it is (#296). The code of the phone is a second step, and only if your account has it. A button shows the password, so you write it once.
- Every page with a list says the next step when it has nothing, and says what failed with **Retry** when it cannot load (#311). A test opens all of them in both cases.
- **Notifications** is one table for all the projects (#310). It asks where, the link and when, sends a test at once, and shows the last error of each destination. If the panel has no mail server, it says so before you write.
- The messages of Slack, Discord and email use plain words: `The app "web" (shop) could not be deployed` and not `[norix] deploy.failed shop/web` (#310). The JSON of a webhook is the same.
- **Observability** is now **Metrics** (#308): a card for each node with its processor and memory of the last hour, what failed with its name, and a search in the logs of every app. It makes one request (`GET /api/metrics`), and an error no longer looks like a page without data.
- The panel no longer needs a library of 370 kB for its charts (#308).
- **Sandboxes** asks for a name, what it starts with and when it is deleted, and its page gives the command to use it (#307). It says before you start if the panel has no access to Docker.
- **Previews** has the pull request, the app, the address and the state of each one (#307). Before they are configured, the page gives the exact lines for the panel and for GitHub.
- **Runtimes** is now **Wasm functions** (#307). A function is pending until a node has it, and the page says when the node cannot run it. Before, it was always ready.
- **Networks** is one table that says what each app can reach on the internet, and one for the connection between nodes when there are two or more (#304). It shows names and not identifiers.
- **Team & access** has three parts: people, my account and organization (#305). The page of a team has its members, its limits and its variables.
- **Backups** is one table with the state, the size and the person who made each backup of the panel, and with **Download** and **Restore** in each row (#306). The alerts are only in **Metrics**.
- **Databases** is one table for all the projects, and the page of a database has three parts: summary, backups and settings (#303). **Connect to an app** saves the address with its password in the app and deploys it on the node of the database, because only the apps of the same node can use it.
- **Domains** says what each domain needs to open (#302): the DNS record to create, the command for a node without a proxy, the ports to open, or the app that is stopped. The panel checks the DNS and the certificate itself (`GET /api/domains` and `GET /api/domains/{id}`). Before, a domain without a DNS record was shown as active.
- A name that is not a domain is rejected when you add it, and the panel does not take a domain away from another app (#302).
- **Nodes** is one table, and connecting a node is one command to paste (#301). The page waits and says when the server is connected. The page of a node says what it runs and what moves when you empty it, what to check when it does not answer, and when there is a new version for it. The role of a node (`worker` or `edge`) is not in the panel any more: both did the same.
- The page of an **app** has one section for each thing (#300): summary, deployments, log, variables, domains, volumes, terminal and settings. The summary says where the app opens, what is next, where each replica is and, if a deployment failed, why, with the image to correct it there. **Save and deploy** does both in one step.
- The health check of an app is a list with three options, and the JSON is only for the rest (#300).
- The page of a **project** has one table with its apps, its databases and its apps with Compose, and one tab for each environment (#299). Before, the databases were not there. It makes one request (`GET /api/projects/{id}`).
- An app with **Compose** has its own page: services, log, settings and danger zone (#299). To delete its volumes too, it asks for its name.
- The **shared variables** of a project and of its environments are in one table that says who receives each one (#299).
- **Projects** is one table with what each project has and how it is, and a **+** to add something (#298). It makes one request and not one for each project. A project is deleted in its **Danger zone**.
- Creating anything is one flow of three steps: choose, configure, deploy (#321, #324, #325, #331, #458). Paste a link of GitHub or an image and Norix knows what it is, or choose an app, a database or a ready-made service. Each form asks for two or three things, and the rest is under **More options**. The dialogs of Compose, databases and services are gone.
- An app that you create from an image is deployed at once (#321). Before, it was only saved, and you had to open it and select **Deploy**.
- A database that you create in the panel has a backup every day, if you do not choose another schedule (#324).
- **Home** shows your projects and nodes, what needs your attention and why, and the last deployments (#297). A new panel starts with two steps: connect a node and publish an app. The page asks for one answer every five seconds and not for the apps of each project: `GET /api/home`. The chart is now in **Observability**, and the use of shared variables in **Team & access**.
- The panel has a new look (#598): new colors in both themes, a typeface that is easy to read, larger text and buttons, and short notices in the bottom right corner. The panel no longer asks Google for its fonts.
- The menu fits on a laptop and shows every page, in groups (#599, #626). It says how many applications and domains are failing, and inside a resource it shows its name and its state. Your account is at the bottom: theme, language, sign out and version. The search (Ctrl+K) also finds databases, domains and the sections of an application, and does not need accents. **New resource** is in each project, and **Home** has a **+** for each one. It is no longer next to the main action of every page.
- The panel and the guides use plain words, and the same one for the same thing (#600): **app** and not workload, **Empty** a node and not drain, **Go back to this version** and not rollback. Errors say what to do next. The API, the CLI and the `NORIX_` settings do not change.
- Every page of the panel is in the language that you choose (#317). Many texts of the apps, nodes, Compose, sandboxes, functions and logs were only in English, and states such as `pending` were the word of the API. A test fails if a page gets a text without translation.
- The panel starts with less than half of the download (#380): 224 kB compressed and not 476. The chart and the terminal arrive when a page needs them, and the sign-in page does not download the rest. The CI fails if the start grows too much.

### Fixed

- The image of the panel has Git, which an app from the Compose file of a repository needs (#492).
- A sandbox that tries thousands of addresses does not take the place of the others in the list of destinations of its node (#795). Norix writes down 600 new ones of each sandbox at once and then 50 in a minute, and says that the rest look like a scan.
- In **New resource**, Enter did nothing while the page was loading, and the environment could be lost (#841).
- An app, or a Compose app, could take the name of a port of a sandbox, or the address of the panel, without a warning. Now Norix refuses it and says which sandbox has the name. The domains that you have stay (#828).
- A micro-VM that did nothing woke up the processor of the server about 100 times a second. Now it lets it sleep, and with 50 at once on a slow server the new ones start up to 15 times as fast (#834). A sandbox that already runs keeps the old program until it ends or starts again.
- On a very busy server, a command in a micro-VM said that it does not answer after 5 seconds, and a new one could fail after 10. Now Norix waits up to 30 seconds, and a micro-VM that ended still says so at once (#834).
- **A sandbox that was ready has its variables and its secrets from its first command** (#815). For an instant, a command could run without them.
- **A micro-VM with a full memory does not end when it is paused, copied or saved** (#857): what the hypervisor wrote of its memory counted in its limit, and the kernel ended it. Norix started it again with its files, and without what was in memory. Large templates, such as the one of the browser, were not built for the same reason. A sandbox that already runs has the new limit when it starts again.
- **A program that writes a lot to the disk does not end its micro-VM** (#812): what it wrote counted as memory of the sandbox, and a slow disk could not free it in time. Norix started it again with its files, and without what was in memory. The limit of memory does not change.
- **The output of a short command in a micro-VM is not lost when the server is very busy** (#808): the command ended well and with an empty output, because nobody had had time to read it.
- **A micro-VM that ends by itself is not a secret any more** (#802): the sandbox goes to `creating` while it starts again with its files, and its activity says why. A command in that moment gets a sentence, and not `No such file or directory (os error 2)`.
- **A backup of a volume is of one instant** (#798). Before, an app that wrote during the backup could leave a database such as SQLite that could not be opened, and the backup looked good. Now an app with up to 1 GB stops for a moment while its files are copied. Update the agents, and make a new backup.
- **Each service of the catalog comes back from a backup with its data** (#798), and a test checks it every night. It found these:
  - Flowise kept its files outside of its volume, so they were lost with each update.
  - The installation of Gitea could not be finished. If you have it, delete its variable `GITEA__security__INSTALL_LOCK` and deploy it again.
  - Nextcloud made a user of its own in PostgreSQL, which is not in the backups, so it could not enter after a restore in a new server.
  - In Ghost without an email server, nobody could enter a second time.
  - Metabase never ended its first start: Java used a quarter of its memory, and it needs more. If you have it, add the variable `JAVA_OPTS` with `-XX:MaxRAMPercentage=55` and deploy it again.
  - A service could start before its new database answered, and some of them ended there as a failed deploy: Ghost, for example. Now the service waits, and a database is `ready` only when it answers. Update the agents.
- **Many micro-VMs at once on a rented server of Amazon do not end by themselves** (#802). When one moved from a processor to another, the processor could refuse to go on with it. There, each one now stays in its own. Other servers do not change. Tried in CI, on the machines of Amazon that it has.
- With the rule of no internet, a sandbox without internet can be created (#447). It was refused when nobody wrote `deny`.
- Many requests at the same time in an organization whose projects have no team of their own could leave the panel without connections to its database, until it started again.
- **A project that has sandboxes, or their volumes, copies or templates, is not deleted** (#794): before, they went away with it without a word.
- The rest of the review of the sandboxes (#794). A sandbox starts from an image only through a template; the last three good versions of a template stay, also after builds that failed; closing the internet of a sandbox is always possible; and the sandboxes of a lost node that came from a template start from it again.
- The review of the sandboxes (#476) and its corrections: an image with volumes of its own has the same limit of disk, the name of a port stays with its organization for 30 days, and a node does not promise its memory twice to a sandbox that starts again.
- **The private network between the nodes works on Ubuntu 26.04.** AppArmor only lets `wg-quick` read `/etc/wireguard` there, and the agent had its configuration in another directory: the node said that it was not connected. Update the agents.
- The agent no longer opens the metadata address of a cloud provider when `NORIX_GIT_SSRF_ALLOWLIST` has a range that contains it (#481). The panel already did this. Only the address itself opens it.
- **The security review of the sandboxes** (#771): in a container without gVisor, the DNS of Docker is also closed; deleted files that are still open count for the disk; the answers of a port cannot fill the memory of the panel; and a full node with gVisor no longer means less isolation. No published version had these faults.
- Terraform no longer removes the labels of a node, nor changes its role, when it only had to change its zone (#337).
- What a program writes cannot give orders to your terminal through the errors of `norix` either (#740). `norix sandbox exec` with its output in a file still sent the errors of the program to the terminal as they were.
- On a phone, the section that is open is in the middle of its strip also when the font arrives late (#764).
- With many nodes, the report of a node could be lost when several apps with a domain changed at the same time, and the nodes waited for each other to write the same names of the private network (#679). With 32 nodes and 100 apps, the panel and PostgreSQL use about half of the processor that they used.
- A build could stay in **Building** for ever (#735): the node lost it when two answers of the panel arrived in a row. Update the agents too.
- **An app that was stopped and started again could be created again a second later** (#484), when its node read the same order twice: a second restart, and the files outside of its volumes were lost. Update the agents too.
- **The web terminal** of an app and of a node connects (#698). It never did. It is a real terminal: colors, accents, `Ctrl+C` and the size of the window. Several can be open at the same time, and closing the page ends its programs. It is still off by default. Update the panel first, and then the agents. [Guide](docs/user/web-shell.md).
- `/metrics` repeated the same series, and Prometheus refused all of them (#480).
- A new database goes to one node only (#677). With several nodes, two could start an empty copy each. It never goes to a paused node, nor to one without Docker.
- Wasm functions (experimental, #341) work with current versions of Wasmtime: the agent used options that no longer exist, so none answered and the panel said **Running**. A function that stops starts again, and the panel says when it does not answer.
- **Security:** updated dependencies of the panel, the agent and the CLI (#678). The driver of PostgreSQL fixes three vulnerabilities. If your `DATABASE_URL` has `sslmode=verify-ca` and no `sslrootcert`, the name of the server must now match its certificate.
- Micro-VMs (experimental, #371): one that ends no longer looks as running for ever, and starts again. The agent never stops the program that has its old PID. A new version stops the guest before its disk changes.
- **Security:** an app without internet could have it for some seconds if it started with the address that an open app of its project had just left (#648). The permission now also needs the network card of its container, and it ends as soon as the container stops. **Update the agents.**
- `NORIX_MAX_NODES_PER_ORG` counts the nodes of one organization (#677). It counted the ones of all of them.
- With Docker, the panel can make and restore its own backups (#677). Its image had no PostgreSQL client, so it asked Docker, which it cannot use by default, and the backup failed.
- **Security:** signing in with OIDC refuses an email that the provider says is not verified, and no longer uses `preferred_username` as an email (#660). Before, with a provider where people choose their own email, a person could enter the account of another. If your provider sends no `email`, add that claim to the ID token.
- Adding someone without an account to a team says that you have to invite them first, and a negative limit is rejected with its reason (#344). Both were an internal error.
- After removing a domain, the API and the CLI still gave it as the domain of the app (#346).
- **Previews showed the main branch and not the pull request** (#350). Git cannot clone a commit by its number, and Norix then took the default branch and said nothing. The same happened to any app with a wrong name of branch: now it says that the branch does not exist. Only `main`, which Norix writes when you do not choose, still means the default branch.
- The address of a preview did not open: its domain was never sent to the proxy (#350). `NORIX_PREVIEW_DOMAIN` chooses the end of the addresses.
- Every push wrote a new comment in the pull request, and previews ignored the limits of the team (#350).
- **Security:** a pull request from a fork does not get a preview (#350). Anyone can open one, and its code would run on the server.
- **Deploy on push**, in the settings of an app, looks like the other cards (#602). A test also deploys an app, corrects it and goes back to the previous version only with the keyboard.
- With the keyboard, closing a dialog goes back to the button that opened it, and not to the top of the page (#320). On a phone, **More options** of an app no longer leaves the screen, and the sections start at the one that is open.
- With Docker, almost 70 documented settings did nothing: they were in the settings file, and the containers never got them (#650). Among them, the backups in S3, the retention of logs and the limits.
- The private network between nodes (#348). A node looked for the others by their name, and one name without DNS left it without connection: now it uses their IP. The agent closed and opened the network at each check-in, and now only when something changes. After deleting a node, two nodes could get the same address.
- With a wrong installation token, the panel said that you had no permission (#296). Now it says what is wrong and asks for the token again.
- With the Docker installation, the mail server of the notifications could not be configured: the `NORIX_SMTP_` variables did not reach the panel (#310).
- The search in the logs only looked at the last 500 lines, and gave the same time to every line of an app (#308).
- The samples of the nodes stay for two hours (#308). Before, 5,000 stayed for all the nodes together: with five nodes or more there was less than one hour of each.
- The Docker installation gives the panel the settings of the previews (#307). Before, they were ignored.
- The agent no longer starts a second copy of each Wasm function when any of them changes, and two functions with the same name in different projects no longer share a file (#307).
- **Security:** the internet limits of an app now work (#645). Before, the panel saved and showed them, but nothing was blocked. A limited app still receives visits and reaches its project, and the page says when a node cannot apply the limit. **Update the agents**, and check your limits: an address that is not valid is now rejected.
- The `scopes` of an access token are applied (#352). Before, a token that the API created with limits could do everything. A token with a scope other than `*` can now only look: create it again if it must change something.
- The client secret of an SSO provider is encrypted in the database (#641). It was plain text. The update encrypts the ones that you already have; if someone else could read your database or a backup of the panel, change the secret at your provider too.
- Someone who entered for the first time with SSO became an owner of the default team. Now they are a member, and the update corrects the existing ones (#305).
- Saving an SSO provider with an empty secret deleted the secret, although the page said that it kept it (#305).
- After a failed restore of the panel, the backup stays usable. Before, it was marked as failed and nobody could restore or download it again (#306).
- Two backups of the panel made in the same second no longer write the same file (#306).
- A restore of the panel keeps the list of backups. Before, the newer ones, and the one in use, disappeared from the page while their files stayed on the disk (#306).
- The indicator of tasks shows a restore of the panel while it runs, and not when someone downloads a backup (#306).
- Emptying a node now says that its apps with Compose stay (#301). Before, Norix said that the node was empty.
- Saving an app in the panel turned off its automatic replicas (#300): the panel received their settings hidden and read them as off.
- A new repository, branch or Dockerfile of an app was not saved, although the panel said so (#300).
- The page of an app shows what the app writes (#300). Before, **Logs** had only the log of the build.
- Changing the settings of an app deleted values that the form did not show, such as its labels or KVM (#300).
- Apps with Compose count in their project, are in **Home** when they fail, and their deployments are in the circle of the top bar (#298).
- A node with a managed database can no longer be removed (#345). The database stayed without a node, and its data on a server that Norix no longer knew. The panel now names what the node still has, and says which databases stay when you empty it.
- When a command of the CLI fails, it prints the reason as a sentence (#351). It printed the raw answer of the API.
- A report of a node and a deploy of the same app no longer block each other in the database (#623). PostgreSQL cancelled one of the two, and the deploy could fail with an internal error.
- One app with a variable that cannot be read no longer stops the changes of the other apps on its node (#353). Only that app waits, and its page says which variable it is.
- An app can only reference the shared variables of its own organization, team, project and environment (#353). With the identifier of its store, it could receive the secrets of another app or team.
- `NORIX_ENV_STRICT` compares all the levels, as the guide says (#353). It did not notice two different values in, for example, the organization and the project.
- Saving an app can no longer copy a shared variable into it (#353). After that, a change of the shared value did not arrive.
- When the panel does not answer, the sign-in page says so and has a **Reload** button (#460). It stayed loading forever.
- The installers and `norix-control-plane update` work on a server with little memory and on a slow connection (#563). They keep cosign (150 MB) on disk and not in `/tmp`. The installers only stop a download that does not move, and the updates of the control plane and the agent wait up to 2 hours.
- The agent writes to its log only when the desired state changes (#594). It wrote the same lines with every heartbeat.
- After **Stop drain** a node takes applications again (#580). It stayed cordoned, although the panel said the opposite. A cordoned node can also be drained from its card.
- Previews of two repositories no longer mix when their pull requests have the same number (#377). Closing one deleted the other. Their address was not valid either, because it had the `/` of the repository. The webhook answers with an error when it fails, without internal details.
- A node of a private network can join a panel that is behind a router (#567). **Nodes** lets you change the address of the panel in the join command, and warns when only the panel's own server can use it. The installer of the agent checks the address before it installs anything, and the installer of the panel also shows its private address.
- A server stays online while its agent downloads an image or applies any other long change (#569). The agent sent no heartbeats meanwhile, so after 45 seconds the panel marked the server offline and moved its applications. When a download fails, the panel now shows the reason that Docker gives.
- The address of an application is the one of its server (#571). It was always `127.0.0.1`, so the link did not open an application on another server.
- When an update of an application fails, the panel says whether the previous version is still running (#576). It only showed the error, as if the application were down.
- When servers go offline one after the other, an application keeps its working copy until the new one runs (#587). A late report made Norix remove it.
- Creating something with a name or a domain that is already in use says so (#585). It answered "internal error".
- The PostgreSQL template is `running` when it works (#589). Norix checked it with an HTTP request, so it was always `unready`. An application created with the API also keeps its probes. Applications that already exist do not change: set readiness to `tcp` in their configuration.
- The panel can add a volume to an application (#583). **Add volume** showed no row. Saving the configuration also keeps a read-only volume read-only; it made it writable.
- After an outage of the panel, or a restore, applications stay where they are (#591). The panel marked every server offline before they could report, and the first one to return could get all the applications.
- Each server that goes offline leaves an alert and a notification (#596). Two tasks looked for them and only one told about it.
- Restoring a backup of the panel no longer needs a restart (#592). If the restore fails, the database stays as it was; before, it could stay half restored.
- A backup of the panel can be restored when the server of the panel has `pg_dump` 17 or newer (#607). It looked fine, but PostgreSQL 16 rejected it. The backups that you already have work too.
- A domain keeps working while a copy of its application runs on a server with a proxy, and the panel says which server has none (#593). A server without a proxy also marked the domains of all the other servers as failed.
- Draining a node does not interrupt its applications (#578). Each new copy has to work before the old one stops, and without another node nothing stops. An application with a volume keeps running on the node: before, drain stopped it for good. A node cannot be removed while an old copy is still there.

- Deploying again downloads the image again, so a new `latest` arrives (#373). Norix used the copy on the server if there was one. Without the registry it still uses that copy, and the logs of the application say so.
- An application restarts only after `failure_threshold` liveness failures in a row, and the agent respects `initial_delay_seconds` and `period_seconds` (#373). One failure was enough. The panel shows how many there are.
- Health checks with a mistake are an error (#373). The panel saved the default instead and said nothing.
- `exec` health checks and the terminal work on servers with nerdctl (#373).

### Documentation

- The owner accepted ADR 008, 009, 010, 011 and 013 (#475).
- The guide explains the three kinds of backup: the panel, a database and a volume (#349).
- The security policy, sign-in with 2FA, OIDC and SAML, and the documentation map are in Spanish too, and the Spanish README and contributing guide have all the sections (#564). CI fails when one of these pages is missing.

## 1.0.0-rc.1 - 2026-12-25

The first version we recommend trying on your own servers. There was no beta.6: its changes are here.

- Apps keep running when Norix restarts or updates, and an update of an app does not stop its domain.
- Requests run with a restricted database role, the first administrator needs a one-time token, and the installers and updates check signatures.
- Managed databases have checked backups, and the apps can reach them on a private network.
- Domains with HTTPS work right after a Docker install.
- Norix, its database and 10 apps: 97 MiB of memory for Norix ([measured](docs/user/footprint.md)).

**Before you update** from 1.0.0-beta.5: make a backup, and follow the [upgrade guide](docs/UPGRADE.md). Use the installer of this version, not the `update` command of beta.5, which does not check signatures. In the list of changes, look for **Behaviour change**: Compose stacks, push webhooks, domains and Terraform have the most important ones.

### Security

- **Update every agent**: the security review of 1.0.0 (#678) found that the code of a repository, or the image of an app, could do more on its node than it should. Norix now deploys exactly the Compose file that it checked, keeps the git data out of the reach of the containers, checks every service of a build, and no longer trusts the labels or the file names of an image. Apps and jobs cannot send raw network packets. Deploying the same stack again no longer restarts the services that it builds. A few Compose files need a change: [What a stack cannot ask for](docs/user/compose-stacks.md#what-a-stack-cannot-ask-for).
- **Security review of the panel, the CLI and the web** (#678):
  - The address of a Git repository has to be clear, and Norix checks where its server sends it before Git goes there. Only the owner and admins can read a Compose file from a repository.
  - After signing in with SSO, the session no longer goes in a part of the address that a proxy can save, and it only works in the tab that started.
  - A node can only say how its own apps and builds are.
  - With `NORIX_EMBEDDED_RUNTIME=1`, a Compose file or the scripts of `npm` cannot read the settings of the panel.
  - `norix --help` no longer shows your token, and what an app writes cannot give orders to your terminal.
  - An access token can no longer create other tokens, or change SSO, the two-step sign-in or the place of the backups: sign in to do that.
  - A SAML provider must say that the `NameID` is an email.
  - Only owners and admins download the audit and the usage, and a change of SSO is in the audit.
  - The addresses that give the keys of a cloud server are never allowed because of a range.
- App templates (#546): PostgreSQL and RabbitMQ need a password (PostgreSQL used `changeme` when the field was empty), and Norix makes the internal keys of n8n and Umami. The Redis template is gone: its image ignored `REDIS_PASSWORD`, so it ran without a password. **If you deployed one of these two templates, change the PostgreSQL password, and replace that Redis with a managed one in Databases.** MinIO and Plausible are gone too: their images no longer exist.
- App templates keep their data in a volume, and Vaultwarden starts (#546). Before, Gitea, n8n, PostgreSQL and Uptime Kuma lost their data with every change.
- Go 1.27.5, `go-jose/v4` 4.1.6 and `golang.org/x/net` 0.64.0: fixes the 9 vulnerabilities `govulncheck` reported in the control plane. Also `serde_json` 1.0.157 (agent, CLI, MCP) and `vite` 8.3.8.
- `SandboxService.ExecSandbox` now requires the owner or admin role, like Create, Run and Destroy. Members could previously run arbitrary commands in sandboxes on the control-plane host.
- `POST /api/webhooks/workloads/{id}` (push webhook token) now requires owner/admin and checks that the workload belongs to the organization. It no longer echoes raw database errors.
- GitHub push webhook (`/hooks/github/{token}`): `ping` and other non-`push` events, tag pushes and branch deletions are acknowledged with `202` and ignored instead of triggering builds. A signed payload can no longer replace the workload's configured `git_url` (#367).
- Agent: `node-state.json` (node bearer token) is written with mode `0600` (#370).
- Requests now run as the restricted `norix_app` role, so Postgres RLS isolates tenants even if a query forgets its filter (#365). Before, almost every handler used the owner connection, which ignores RLS when it is a superuser. Sign-in, token lookups and background loops use the new `norix_system` role, which the control plane creates. **Upgrade note:** if the owner cannot create roles (managed Postgres), create `norix_system` first: see `docs/runbooks/MIGRATION_PERMISSIONS.md`.
- Bare installs no longer create the database owner as a superuser, and `norix_app` can no longer create objects in the schema (#365, part of #378). Run `get-norix.sh` again to change an existing install.
- Restoring a backup gives the runtime roles their grants back and applies pending migrations (#365).
- Creating, downloading and restoring a control plane backup, and `POST /api/ops/logs/ingest`, now need the owner or admin role. Members can still list backups.
- **Behaviour change:** `GET /metrics` needs a session or a personal access token (`Authorization: Bearer …`), and returns the metrics of its organization. `org_id` is optional. Add a token to your Prometheus `authorization` settings.
- 2FA can no longer be replaced or turned off with only an open session (#504): `EnableTOTP` asks for a code of the current authenticator (`current_code`), and the current one keeps working until the new one is verified. Enrolling and replacing are written to the audit log.
- With `mandatory_2fa`, a user without an authenticator can now set it up while signing in, instead of being locked out (#504). `Login` returns `totp_enrollment_token`, valid for 10 minutes and only for `EnableTOTP` and `VerifyTOTP`.
- Norix no longer opens Caddy's admin API, which has no authentication, on all interfaces with every route change (#369). It keeps the address Caddy already uses, or `NORIX_CADDY_ADMIN_LISTEN`. **If Caddy runs on the host or on the host network, restart it after upgrading.** The `caddy-pebble` lab publishes port 2019 only on loopback.
- Sign-in is protected against guessing (#366): 5 failed passwords or codes per account every 15 minutes, 30 sign-ins per minute per address (the limit no longer depends on the client port), and each authenticator code works once. The answer and its timing no longer say if an email exists.
- **New setting:** `NORIX_TRUSTED_PROXIES`, for a proxy that is not on the same host. Without it, all the users behind that proxy share one limit (#366). The address in the shell audit log follows the same rule and can no longer be forged.
- **Behaviour change:** creating the first admin needs a one-time installation token, so the first visitor of a new panel cannot take the owner account (#368). The installer prints it, and it is in the control plane log (`bootstrap_token`). API clients send `bootstrap_token` in `CreateInitialAdmin`. Existing installations are not affected.
- The check of the first admin looks at the real client behind a proxy on the same host, and accepts HTTPS from the proxies in `NORIX_TRUSTED_PROXIES`. Before, the panel HTTPS compose file rejected its own proxy (#368).
- **Behaviour change:** new managed databases listen on `127.0.0.1` instead of all interfaces (#370). Use `NORIX_MANAGED_DB_BIND` for another address. **Databases that already exist stay open until you recreate their container:** see [Databases](docs/user/databases.md#network-access).
- Other users of the node can no longer read secrets of the agent (#370). WireGuard and TLS keys are written with mode `0600`. The values of variables and build arguments, and the Redis password, are no longer in the arguments of `docker` (`ps`). The Caddy state moves from `/tmp` to the agent directory.
- The build log of the embedded runtime no longer shows the values of the build arguments (#370).
- **Behaviour change:** a repository can use only its own files (#374). A Dockerfile path or a Compose path that is absolute, has `..`, or is a symbolic link to another place is refused. The same applies to the folders, the build secrets and the local build cache of a Compose file. Before, a repository could read files of the server.
- **Behaviour change:** a Compose stack can no longer ask for access to the server or use files outside its repository (#540). Norix refuses `privileged`, `devices`, the network and processes of the host, volumes that point to a folder of the server, `env_file` or `include` outside the repository, and [other options](docs/user/compose-stacks.md#what-a-stack-cannot-ask-for). If you trust all your repositories, set `NORIX_COMPOSE_ALLOW_HOST_ACCESS=1` on the agent.
- **Behaviour change:** **Update agent**, `norix-agent update` and `norix-control-plane update` check the signature of the release, like the installers (#540). Before, they only checked the hash that comes with the download.
- `norix-agent uninstall` no longer downloads its script from the Internet: it is part of the binary (#540).
- Notifications, SAML metadata and OIDC check the address of every connection, so a redirect or a name that changes cannot reach the server itself (#540).
- Git only uses HTTPS and SSH, also after a redirect, and never reads a repository address as an option (#374).
- **Behaviour change:** the installers stop when they cannot download the signature of a release (#378). Before, they went on with only the checksum. Checksums are only accepted over HTTPS.
- Installing again in bare mode keeps the address and port of the panel (#378). Before, a panel that listened only on `127.0.0.1` was opened to all the interfaces.
- A push webhook has its own secret, which is not in its address (#367). Before, anyone who saw the address could start builds. The secrets are encrypted, and the panel can list, create and revoke webhooks. Webhooks from earlier versions still work in this version, with a warning: **create new ones**. They stop working in 1.0.0.
- The agent log no longer shows the content of an app that it cannot read, because it can have passwords (#375).

### Added

- Releases include the MCP server: `norix-mcp-linux-amd64` and `arm64` (#516).
- Lab DB bootstrap hardening (#294): `postgres-init` script now grants default privileges to `norix_app` for RLS compatibility; dual-DSN documented in README / runbooks.
- Local lab scripts [`scripts/dev-up.sh`](scripts/dev-up.sh) / [`dev-down.sh`](scripts/dev-down.sh): postgres + Pebble + Caddy + zot registry, migrate, host preflight (Docker required; wasmtime/KVM/WireGuard warnings); CP/UI/agent still run on the host (CONTRIBUTING EN/ES).
- Shared `ResourceEmpty` for Projects / Nodes / Domains / Databases with primary next-step CTAs (#285).
- Top-of-viewport route progress bar on dashboard navigation (GitHub-style thin `--primary` bar, `prefers-reduced-motion` aware; #280).
- App templates Vaultwarden + Umami (#286).
- App template starters (#281): n8n, MinIO, RabbitMQ, Gitea, Plausible (docs EN/ES).
- Docs maturity refresh (#282): VISION / ESTADO labels for PAT, catalog, rollbacks, CLI, SDKs.
- Command palette ⌘K searches projects, applications, and nodes (#283).
- App template catalog MVP (#54): embedded YAML loader (`control-plane/internal/apptemplates/`), starters Redis / Postgres image / Uptime Kuma; `ProjectService.ListAppTemplates` + `DeployAppTemplate`; UI `/app-templates` + Projects CTA; docs EN/ES.
- Hierarchical env resolve + app refs (#250 / #254 / #255 / #257): `ResolveWorkloadEnv` merges org→team→project→environment→app store→refs→`env_vars` (optional `NORIX_ENV_STRICT`); `WorkloadService` application variables, shared catalog, and refs CRUD; Overview usage stats via `TeamService.GetSharedVariableUsageStats`; EN/ES guide `docs/user/environments-variables.md`.
- Team shared variables (#252): `TeamService` list/upsert/delete for `scope_type=team`; org owner/admin or team owner/admin write; team detail UI (EN/ES); `ResolveWorkloadEnv` merges org then team on agent desired state.
- Application detail **Summary** tab (#229 / epic #267): single dense panel — inline metrics strip, sectioned placement/network/env/volumes, endpoint CTA above the fold; removes redundant metric Cards + nested summary Card; EN/ES i18n.
- Project and environment shared variables (#253): `ProjectService` list/upsert/delete for `scope_type=project` and `environment`, validation against `projects` / `environments`, masked secrets, owner/admin write; project detail UI (project + selected env panels); docs EN/ES. Merge order: project → environment (env wins on key collision).
- Organization shared variables (#251): `TeamService` list/upsert/delete for `scope_type=organization`, masked secrets, owner/admin write / member read; Access → Teams UI + docs EN/ES (#249 schema).
- Project **environments** (#223): `environments` table + RLS; workloads carry `environment_id` (migration 000041 backfills `production`); Create/List/Update/Delete environment API; project detail env tabs + new apps scoped to selected env; docs EN/ES.
- Scoped variable stores schema (ADR-007, migration 000040): `variable_stores`, `variable_entries`, `workload_variable_refs` with tenant RLS, AES-GCM per entry via `NORIX_BUILD_SECRETS_KEY`, merge/mask helpers (#249); short user notes. Team/project/env/app CRUD is #254.
- Managed databases: provisioning progress UI (phase + poll + last error), `GetManagedDatabase` / `DeleteManagedDatabase` RPCs, soft-delete lifecycle (`deleting` → agent stop → purge), list↔detail status consistency (#233).
- Create/Edit/Deploy can set a **preferred host port** (0 = auto in 20000–28999); conflicts return a clear error (#244).
- Node fleet remove (#221): `DeleteNode` RPC (owner/admin, RLS, audit `node.deleted`) hard-deletes a remote node after drain/stop (FailedPrecondition while assigned); UI Remove AlertDialog + revoked/draining lifecycle badges; docs EN/ES how to remove a worker.
- Split web shells (#220): Nodes → Shell is host-only (gated by `NORIX_NODE_HOST_SHELL` + confirm); Application detail → Shell opens workload `docker exec` on the assigned node; same CP↔agent hub from #196; docs EN/ES.
- Secure node web shell (#196): `NORIX_WEB_SHELL=1` enables Nodes → Shell (xterm); browser⇄CP⇄agent WebSocket hub; workload `docker exec` default; host shell opt-in (`NORIX_NODE_HOST_SHELL`); owner/admin + audit; docs EN/ES + ADR-006 accepted.
- ADR-006 + threat-model notes for secure node web shell (#196): browser⇄CP⇄agent proxy, role gate, no SSRF, host shell opt-in; feature off until implementation PR.
- Web list → detail for remaining sidebar resources (#213): `/sandboxes/:id`, `/previews/:id`, `/network/policies/:id`, `/network/nodes/:id`, `/ops/backups/:id` (teams already via #202). Lists drop side panels; Destroy/Restore stay AlertDialog-gated on detail.
- Web Nodes fleet density (#203): Coolify-*inspired* (not a clone) resource cards with CPU/RAM meters, schedule badges, and one-click Open / Cordon; Drain stays AlertDialog-gated. Empty → Create join token CTA unchanged.
- Access / Teams UX (#202): sectioned Access page (Teams, Members, PATs, SSO), `/teams/:teamId` detail with invite dialog (email + role), member table with badges, Sonner toasts, `ListTeamMembers` RPC; docs note that add-member requires an existing Norix account (no email invite).
- Web list → detail routes for nodes, domains, and databases (#195): row click navigates to `/resource/:id`; detail pages reuse former side-panel actions with breadcrumbs.
- Project detail: single primary **New application** CTA with smart deploy wizard (image vs git inference from Source field, Compose stack secondary) (#201).
- Project detail “New application” wizard (#201): unified Image/Git dialog with smart source inference, ES i18n, and compose hand-off.
- Web Spanish i18n for high-traffic pages (#197) and polished project Notifications panel (#199): `messages.ts` keys, shadcn Empty/Dialog, masked webhook hints, SMTP docs link.
- Dashboard redesign epic (#172) shared UX (#181–#183): status→Badge helper, Ctrl/Cmd+K command palette, Sonner Toaster docs, green sidebar accent, dark-mode select contrast, skip-link + reduced-motion, user docs EN/ES.
- Overview command center redesign (#176 / epic #172): Card metrics, Skeleton loading, Empty states, Badge status, Recharts in Card, onboarding + quick actions; less dense than the prior compass CSS layout.
- Auth screens on shadcn Card/Field/Alert (#175 / epic #172): login + bootstrap first-admin keep ConnectRPC/i18n/SSO/TOTP; skeleton while checking bootstrap; destructive Alert for errors.
- Web app shell on shadcn Sidebar (#174 / epic #172): grouped nav (Apps / Infrastructure / Platform / Access), breadcrumbs, user menu, mobile Sheet via `SidebarProvider`, collapse persistence (`norix-sidebar`), primary New app CTA; removed duplicate Settings nav entry.
- Web design-system foundation (#173 / epic #172): Tailwind CSS v4, shadcn/ui (`radix-nova`) with `components.json`, core primitives (`button`, `card`, `badge`, `separator`, `skeleton`, `sonner`, `tooltip`), `@/` alias, and global `Toaster` + `TooltipProvider`. Legacy `shared/ui` remains until page migrations.
- Firecracker backend (#51): agent `NORIX_MICROVM_HYPERVISOR=firecracker|auto`, JSON `--config-file` lifecycle (same create/stop/logs/TAP as CH), optional jailer, sandbox one-shot FC path, `fetch-firecracker-kernel.sh` + smoke.
- Micro-VM runtime GA (#46): `scripts/microvm/oci-to-rootfs.sh` + `fetch-kernel.sh`, agent OCI→ext4 materialization, TAP/DNAT + `ch.log` tails, isolation docs EN/ES, CI `microvm-smoke` (KVM boot when available).
- Sandboxes API + CLI (#50): `norix sandbox {list,create,exec,destroy,run}`, Connect `RunSandbox` / `ExecSandbox.timeout_seconds`, container default with micro-VM preference when KVM + `NORIX_MICROVM_*` + cloud-hypervisor; quotas/TTL/cleanup; docs EN/ES.
- Dashboard i18n (#65): `en`/`es` LocaleProvider, language toggle (localStorage `norix-locale`), translated auth/onboarding, nav, projects, nodes join, and common deploy errors.
- SAML SSO (#55): `crewjam/saml` SP with metadata import (URL + XML paste), `/auth/saml/{providers,start,acs,metadata}`, Teams UI + login buttons, TestShib + Keycloak-shaped fixture tests; SP cert via `NORIX_SAML_SP_*_PEM` (ephemeral fallback for local).
- Team quota enforcement (#56): `max_workloads` / `max_replicas` on `team_quotas` (migration 000037), CPU/RAM counted per replica, Create/UpdateWorkload + autoscaler scale-up return `FailedPrecondition` when over cap; `GetTeamUsage` exposes workloads/replicas used; Teams UI form + docs EN/ES.
- Terraform provider (`terraform-provider-norix/`): `norix_project` / `norix_workload` / `norix_domain` / `norix_join_token` / `norix_node` + `data.norix_nodes` over Connect JSON + PAT; unit + TF_ACC tests; docs EN/ES; local install / Registry notes (#57).
- MCP server (`mcp/`, binary `norix-mcp`) for AI clients (#53): stdio + PAT (`NORIX_TOKEN` / `~/.norix/token`), tools `norix_deploy` / `norix_status` / `norix_logs` / `norix_rollback` / `norix_scale` over Connect JSON; docs EN/ES `docs/user/mcp.md`.
- Wasm runtime GA (#47): OCI materialization (oras/docker, no silent `.ref` stub), Wasmtime fuel/memory limits, default `wasmtime serve` (opt-out `NORIX_WASM_SERVE=0`), listen_port + hostname + edge routes, migration 000036, docs EN/ES.
- WireGuard mesh safe default-on (#48): apply unless `NORIX_APPLY_WIREGUARD=0`; skip when tools missing; rollback previous wg/nft on failure; `RotateNodeWireGuardKeys` RPC; connectivity contract tests + `test/mesh/connectivity.sh`; docs EN/ES.
- Autoscaler GA behind `NORIX_AUTOSCALER=1` (#49): per-workload CPU / memory / RPS targets, min/max, cooldown (anti-flap tests), Edit → Autoscaler UI writing `NORIX_AUTOSCALE_*` env; docs EN/ES `docs/user/autoscaler.md`.
- Postgres HA runbook + automated Patroni failover smoke (`test/patroni/failover.sh`, docs EN/ES): proves HAProxy promotion, marker data within documented RPO (~1 MiB async lag), and control-plane reconnect (`/healthz` + `GetBootstrapStatus`). CI job `patroni-failover` (skippable via `SKIP_PATRONI_FAILOVER=1`) (#52).
- Faster reconcile via `WatchDesired` long-poll (#44): agents receive desired-state changes without waiting for the next heartbeat; in-process wake hub + fingerprint for reconnect safety. Docs EN/ES `docs/user/faster-reconcile.md`. Opt out with `NORIX_WATCH_DESIRED=0`.
- Multi-node E2E smoke in CI (`test/multinode/`, job `multinode-e2e`): postgres + control plane + 3 agents (shared `docker.sock`), bootstrap, `replica_count=2`, cordon/drain, kill agent → offline. Skippable with `SKIP_MULTINODE_E2E=1` / repo variable (#37).
- Chaos scenarios + nightly workflow (`test/chaos/`, `docs/user/chaos.md` EN/ES, `.github/workflows/chaos-nightly.yml`): agent crash, control-plane restart, Postgres restart, network partition via `docker network disconnect` (#41).
- End-to-end PR preview environments (#21): `pull_request` webhook creates/updates `pr-<n>` git workloads, queues builds, sets a unique preview URL, comments on the PR (`NORIX_GITHUB_TOKEN`), and cleans up on close or TTL.
- Real k6 load tests (#40): `test/load/k6-smoke.js` (health CI smoke + mock), `k6-api.js` scenarios for login/bootstrap, CreateWorkload/Deploy pressure, API reads, and simulated agent fan-out; docs EN/ES + sample results in `docs/user/load-tests.md`.
- Playwright lifecycle E2E (#42): bootstrap → project → image app → domain → logs → delete (`web/e2e/lifecycle.spec.ts`); Docker Deploy gated on `NORIX_E2E_FULL=1`; API assertions always under `NORIX_E2E=1`.
- Agent unit tests for reconcile decisions, backoff, runtime detection, and docker command construction via a `FakeRuntime` trait; CI `build-agent` runs `cargo test` and prints `cargo llvm-cov --summary-only` (#39)
- Resource footprint script and CI budgets (`scripts/measure-footprint.sh`, docs EN/ES) for control-plane and agent binary size / idle RSS (#43).
- Configurable hard scale limits: `NORIX_MAX_NODES_PER_ORG`, `NORIX_MAX_PROJECTS_PER_ORG`, `NORIX_MAX_WORKLOADS_PER_PROJECT`, `NORIX_MAX_REPLICAS`, `NORIX_MAX_AUTOSCALER_REPLICAS` (defaults 32 / 100 / 100 / 32 / 8) with docs EN/ES (#45).
- Per-project deployment notifications (#27): webhook, Slack, Discord, and email (SMTP). Channels store encrypted targets, subscribe to `deploy.succeeded` / `deploy.failed` / `node.down`, and deliver through a transactional outbox with retries. Webhook URLs reuse the Git SSRF denylist (`NORIX_GIT_SSRF_ALLOWLIST`). Email needs `NORIX_SMTP_ADDR` and `NORIX_SMTP_FROM`. UI: Project → Notifications.
- Compose stacks share a project network (`norix-p-<project id>`). Every service gets the aliases `<service>` and `<compose project>-<service>`, and `external: true` networks keep their aliases (#144).
- Compose stack variables: set `NAME=value` in the form or in Settings. Values are write-only and stored encrypted, and `${VAR}`, `${VAR:-default}` and `${VAR:?}` interpolate through `--env-file`. `SERVICE_PASSWORD_*` and `SERVICE_BASE64_*` secrets are generated once and reused (#145).
- Compose stacks: services are internal by default (host ports removed with `!reset`). **Public services** keeps them. **Domains** route `service=hostname` through Caddy with HTTPS/WSS (#146).
- Compose stacks: the card lists named and bind volumes. Delete keeps volumes by default; **Purge volumes on delete** runs `down --volumes` and removes the checkout (#147).

- Example apps: `examples/compose-multi-service` (db, api, web) is a Compose stack example. CI starts it with `docker compose up --wait` and checks that api reaches db over the service alias (#35).

- `norix doctor` (Rust CLI) and `scripts/install.sh preflight`: read-only checks for Docker, Compose v2, overlay, ports, disk, RAM, KVM, DNS (`--domain`). Each non-pass result prints a fix. `up` runs the preflight first; `NORIX_SKIP_PREFLIGHT=1` skips it (#34).

- Parallel builds per node (`NORIX_BUILD_CONCURRENCY`, default 2). Builds over the limit show `queued` in the Build tab. `NORIX_BUILD_TIMEOUT_SECS` caps each build and kills its children. `NORIX_BUILDKIT_CPUS`/`NORIX_BUILDKIT_MEMORY` limit the shared BuildKit container. Concurrent Railpack builds no longer race to start BuildKit (#24).
- Compose stacks run as one unit: the agent clones the repo and runs `docker compose -p norix-<id> up -d --build --remove-orphans` in the background (heartbeats keep flowing). It reports per-service state, health and exit code, plus per-service logs. Start/Stop/Redeploy/Delete act on the whole stack, and Delete keeps named volumes. New `compose_stacks` / `compose_stack_logs` tables with forced RLS (migration 000033). `NORIX_COMPOSE_UP_TIMEOUT_SECS` sets the agent timeout. The old per-service split remains as "legacy" (#143).
- Log retention by age, line count, and bytes (`NORIX_LOG_RETENTION_DAYS`, `NORIX_*_MAX_LINES`, `NORIX_*_RETENTION_BYTES`). The leader prunes `workload_logs`, `build_logs`, and `log_segments` (#25).
- Workload **Stop** and **Restart** on the application page. Stop keeps the row and asks the agent to remove the container; Restart redeploys (new generation). Pause is not a runtime state.
- Rust CLI (`norix`): deploy, logs -f, env, domains, nodes, releases, rollback, completions, `--output json`; ADR-005; replaces Go stub (#28)
- Managed databases actually provision Postgres/MySQL/Redis containers via the agent (named volume, connection URI, docker-exec backups) (#20)
- Git builds without Dockerfile fall back to Railpack (Node/Go/Python/static markers); examples + CI; docs EN/ES (#18)
- Persistent named volumes for workloads: declare mounts, sticky node placement, drain warnings, Backup/Delete API + UI, docs EN/ES (#16)
- Personal access tokens (`norix_pat_…`): Create/List/Revoke API + Teams UI; Bearer auth after session miss; hashed at rest (#22)
- Env UX: bulk `.env` import in the editor + audited `RevealWorkloadEnv` (owner/admin) (#23)
- Installer `--panel-domain` / `--acme-email` wires Caddy in front of the panel with ACME HTTP-01 (`docker-compose.panel-tls.yml`); Pebble overlay + smoke script (#26)
- Workload liveness/readiness probes (HTTP/TCP/exec); unready removes edge routing; liveness restarts container; UI probe JSON + Ready status (#17)
- Docs EN/ES: probes.md (#17)
- Rolling updates: start-before-stop with surge host port + readiness HTTP/TCP; workload knobs `update_strategy` / `max_surge` / `max_unavailable`; edge refresh on host_port change (#15)
- Docs EN/ES: rolling-updates.md (#15)
- Immutable workload release history + one-click rollback (API/UI); retention `NORIX_RELEASE_RETENTION`; optional `NORIX_AUTO_ROLLBACK` on failed apply (#14)
- Docs EN/ES: releases-rollback.md (#14)
- Installer/agent verify cosign bundles when present on GitHub Releases; README EN/ES download → verify → run (#5)
- Offline smoke `scripts/test-release-verify.sh` for SHA256 fail-closed behavior (#5)
- Installer prints SSH-tunnel / TLS next steps for secure bootstrap (#6)
- Dashboard env vars editor on create/edit workloads; Summary shows masked `********` (#8, partial #23)
- `NORIX_BOOTSTRAP_JOIN_TOKEN` seed + Compose agent by default; opt-in `docker-compose.embedded-runtime.yml` (#10)
- Docs EN/ES: Docker socket threat model, proxy/rootless notes (#10)

### Changed

- **Nodes** is one table, and connecting a node is one command to paste (#301). The page waits and says when the server is connected. The page of a node says what it runs and what moves when you empty it, what to check when it does not answer, and when there is a new version for it. The role of a node (`worker` or `edge`) is not in the panel any more: both did the same.
- **Stop** keeps the stopped container, and **Start** reuses it when its spec did not change (#315). Delete and node drain still remove it. Needs both control plane and agent upgraded; with either one older, Stop removes the container as before.
- Database connections (#294): enforced split between `MIGRATION_DATABASE_URL` (Owner) and `DATABASE_URL` (App) for secure RLS.
- Dashboard UX epic (#267): shared `LogViewer` with filter/follow (#227); Actions-style pipeline header on deploy steps (#228); Notifications moved to Access → Settings (`/settings/notifications`, #226); Network egress FormSelect + in-progress alert (#235); Teams Access console hint (#237); interactive volume rows (#224) and port publish preview (#245); environment hierarchy + FormSelect (#256 / #222).
- Project UX (#256 / #222): Project → Environment → Apps breadcrumb strip, `?env=` deep-link, shared-variable scope badges + merge hint, create-app requires an environment; shadcn Select for strategy / update strategy / notification kind via `FormSelect`.
- Web visual system (#267): Norix green is now `--primary` (not only sidebar); EnvVarsEditor, DeployProgressSteps, and Compose stacks panels use shadcn primitives; shell content uses a max-width page enter. Adds shadcn Select for later UX PRs.
- Repository ownership paths now use `D2LE2/norix` (Go modules, protos, install scripts, GHCR `ghcr.io/d2le2/…`, docs, and Terraform provider source). GitHub redirects from the previous owner remain valid.
- Compose stacks: `norix.override.json` is replaced by `norix.override.yml` (generated YAML). Bind mounts must stay inside the checkout or in `NORIX_COMPOSE_BIND_ALLOWLIST`. A failed `git fetch` keeps the checkout instead of deleting it (#147).
- Docs: bare/agent integrity notes (EN + ES), `SECURITY.md` installer section (#5)
- Docs EN/ES: getting-started + production-tls bootstrap rules (#6)
- Docker one-click writes `NORIX_ALLOW_INSECURE_BOOTSTRAP=1` (remove after TLS) (#6)
- Docs EN/ES: workload env encryption + key rotation (projects-workloads, S7 ops, ADR-003, SECURITY) (#8)
- Docs EN/ES: dashboard env editor steps in projects-workloads (#8)
- Docs EN/ES: docker-socket.md; embedded runtime gated by `NORIX_EMBEDDED_RUNTIME` (#10)
- ADR-004 + docs EN/ES agent auth (rotate/revoke/mTLS) (#13)

### Fixed

- Emptying a node now says that its apps with Compose stay (#301). Before, Norix said that the node was empty.
- A new application no longer loses the port that Norix has just given (#559). The task that places applications without a server could overwrite a deploy or a stop that ended at the same moment.
- With PostgreSQL down or starting, Norix answers `unavailable` (#552). Before, an agent heard that its credential was not valid, and a sign-in got an internal error.
- **New resource** no longer offers MongoDB, which Norix cannot create (#354).
- The control plane needs about 30 MiB of memory instead of 96 MiB after someone signs in, and all of Norix with 10 applications about 97 MiB instead of 167 MiB (#542). It gives back the memory that a password check needs, and checks at most two at the same time, so many sign-ins together cannot fill a small server.
- `scripts/benchmark.py` measures a real Norix: memory, processor, deploy time, API and lost requests (#542). CI runs it on every pull request. The [footprint](docs/user/footprint.md) page has measured results.
- An application deleted while its agent was working no longer rejects the report of the other applications of that server (#314). Their state could stay old for some seconds.
- The bare installer and the agent installer work on a server without `cosign` (#378). Before, they stopped, because every release is signed. They download a fixed version, check its hash and remove it at the end.
- `install-agent.sh --update` keeps the address of the control plane and the settings of `agent.env` (#378). Before, it changed the address to `http://127.0.0.1:8080`, so the server went offline, unless you passed `--control-plane`.
- Two deploys in a row no longer leave the application in `failed` with `port is already allocated` (#548). The second one got the port of the first one.
- Installers: values with spaces, quotes or `$` are kept as they are, an old pid file no longer stops another program, and the agent starts on a server that has only containerd (#378).
- A Git build that fails no longer marks as failed the version that keeps running (#540).
- A node stays online while its agent downloads an update, and a failed update is tried again after 30 minutes, not on every heartbeat (#540).
- An application no longer stays in "Deploying" forever because Norix placed it on the control plane, where nothing runs containers unless you turn on the embedded runtime (#536). It could happen on bare installs with Docker. Applications that are stuck there move to a server with an agent after the update.
- When no server has enough free memory for an application, the error says it (#536).
- **Behaviour change:** a push webhook only builds the branch of the application (#367). Before, a push to any branch replaced the running application.
- Opening the Configuration tab of an application with a direct link shows its saved values (#514). Before, the form was empty, and saving it could erase them.
- An application whose first build failed lets you open its configuration, for example to correct the Git address (#514). Before, every tab went back to the build log.
- The panel no longer stays blank when a part of it cannot be downloaded, for example after an update of Norix with the panel open (#549). It reloads once, and then shows a message.
- The panel keeps the session open when the page reloads, the network drops or Norix restarts (#533). Before, any failed renewal signed the user out. When the database does not answer, the API returns `Unavailable` instead of `Unauthenticated`.
- A server that comes back no longer keeps a second copy of the apps that moved away (#501). Norix removes the old copy when the new one runs. It does the same after a deploy that chooses another server and after scaling down, where the extra containers stayed running. An app deleted while its previous server is down stays in the list until that server confirms. **Copies left by earlier versions are not removed:** Norix does not know them. Look for them with `docker ps --filter label=norix.workload_id`.
- An app that is not ready (`unready`) moves to another server when its own goes down or is drained (#526). Before, it stayed on the dead server.
- Updating an app no longer interrupts its domain (#517). The old container keeps answering until the proxy uses the new one, and it can finish its requests. Before, the domain answered 502 for some seconds.
- If an update fails, the previous container keeps working, or starts again (#372). Before, some failures left the app without any container, or with a temporary one. The check of the new container uses your own command when the app has one.
- A domain shares its traffic among all the ready replicas on the server of the first one (#517). Before, only the first replica got traffic.
- A domain with a failing app no longer undoes the changes of the other domains, and open WebSockets survive the changes of other apps (#517).
- A deploy no longer starts the app twice (#527). Before, the agent could replace the container it had just started.
- The first version of an application is in **Deployments**, so you can go back to it after the first change (#544). Applications created before this version get their first entry with their next deploy.
- **Behaviour change:** apps with a persistent volume, a preferred host port, or a public port of a Compose stack stop before they start again (#517). Two containers wrote to the same volume before, and the chosen port changed with every update.
- A late report from the previous server of an app no longer changes the state of the new copy (#501).
- Two apps never get the same host port, also when they are deployed at the same time (#523). Before, one of them failed to start: with 10 apps at once, 5 failed. It also covers the temporary port of a rolling update and managed databases. **If an app failed with `driver failed programming external connectivity`, deploy it again:** it moves to a free port.
- **Behaviour change:** Terraform deploys an app when it creates or changes it, and waits until it runs (#334). Before, it only saved the settings. An update keeps the volumes, variables and health checks set in the dashboard; before, it removed them. Apps from Git no longer fail with "inconsistent result after apply".
- A sandbox always runs your command (#340). Before, with micro-VMs configured, it started a virtual machine, ignored the command and reported success. Commands now run in a container, and the output says so when you asked for a micro-VM.
- A failed or cancelled build no longer leaves the repository in the temporary folder of the node, where it filled the disk (#374). The agent also removes the old ones.
- The **Sandboxes** page says what a sandbox is today: a container that is not safe for code you do not trust (#556). Before, it promised a virtual machine.
- A server no longer loses its new token when the control plane sends something the agent cannot read (#375). Before, the server stayed offline until you added it again. One unreadable app or database no longer affects the others.
- Sandboxes no longer leave containers behind (#376). They are removed when the sandbox ends, when a command takes too long and when the client disconnects, and they end on their own when the TTL is over.
- **Behaviour change:** creating a sandbox fails when the control plane cannot use Docker (#376). Before, it said "ready" and no command worked.
- **Behaviour change:** Norix no longer keeps two sandboxes started for each organization, which used memory all the time (#376). Set `NORIX_SANDBOX_WARM_POOL_SIZE` to keep them. A started sandbox is only used when it has the template and the limits you asked for; before, asking for Python could give you a container without it.
- Sandboxes have fewer privileges and limits for CPU, processes and output (#376). Sizes that are not valid are refused, and the quota counts the default sizes. The name of a finished sandbox can be used again.
- Every public service of a Compose stack gets its own port, and the variables with the public address of a service show the port that Norix really uses (#523).
- The domains of the apps work after installing with Docker (#518). The installer starts one proxy (Caddy) for the panel and the apps, with ports 80 and 443. Before, there was none for the apps, and the one of the panel used the ports.
- **Behaviour change:** a new public domain asks for a Let's Encrypt certificate (#518). Before, it got an internal one that browsers reject, unless `NORIX_FORCE_ACME=1`. Local names keep the internal one, and `NORIX_FORCE_ACME=0` keeps it for all. Domains that already exist do not change: assign them again.
- **Behaviour change:** in Docker mode the agent container uses the network of the host, so it reaches the apps for their probes and the admin API of the proxy (#518).
- `get-norix.sh --panel-domain` also works on a server that already has Norix (#518). Before, it ignored the domain if `.env` existed.
- Installing no longer fails when GitHub limits the requests of your address (#518). The agent image asked for the latest Railpack on every build; now it uses a fixed version and checks its file.
- Links to the domains of the apps no longer end in `:8443` by default (#518).
- The CLI, the MCP server and Terraform can create apps (#516). They do not send a runtime, and the control plane rejected it. The fix is in the control plane, so the CLI of 1.0.0-beta.5 works too.
- `norix deploy --workload-id … --image …` and `norix_deploy` with `workload_id` now use the new image. Before, they ignored it and deployed the old one (#516).
- Deploying an app that exists without `--port` keeps its port, instead of changing it to 80 (#516).
- Terraform reads the memory limit that the API returns (#516).
- Backups of managed databases are real (#511). Before, a failed dump was saved as a placeholder file and reported as good, a database on another server was never saved, and a restore could do nothing and report success. Now the agent makes, checks and restores them on the server of the database, for PostgreSQL, MySQL and Redis, and the web shows the history and the reason of a failure. **Make a new backup after you update:** earlier ones are not offered, because Norix cannot know which have data.
- An app can connect to a managed database (#512). Apps and databases of a project share a private network, the address uses a name that works in it, and an owner or admin can show the password (audited). An app that is already running joins at its next deploy.
- The Databases page no longer shows invented storage, backup, connection and region values (part of #514).
- **Behaviour change:** `CreateManagedDatabase` answers `unimplemented` if `backup_schedule` is not empty. It was stored, and no backup ever ran (#511).
- Restarting the agent or the control plane no longer recreates running workloads or hits `port is already allocated` (#315). The agent scans and reports its containers before applying anything, never runs a second container for a replica that has one, and starts a stopped container instead of replacing it. The control plane adopts the reported containers without a new generation and ignores obsolete inventories (migration 000043). Runbook [EN](docs/runbooks/AGENT_CP_RESTART_ADOPT.md) / [ES](docs/runbooks/AGENT_CP_RESTART_ADOPT.es.md).
- Every delete in the web follows the same steps (#292): confirm, wait, and then a message that says what happened, or an error you can read inside the dialog, in English and Spanish. Before, on four pages the error was hidden behind the dialog. Shared variables and variable references now ask for confirmation; databases and volumes ask you to type their name.
- Destroying a preview by hand (web or `UpsertPreview` with status `destroyed`) now deletes its application too. Before, it was only marked as destroyed and its container ran forever. It also works when the project is over its preview quota (#292).
- The API no longer sends database errors to the client. An id that is not a UUID is `invalid_argument` instead of `internal`, and `RevokeNodeToken` on an unknown node is `not_found` (#292).
- Deleting an application now has two phases that you can see (#293). It stays listed as `deleting` until its node confirms that the container is gone, and as `orphaned` when an offline node does not answer in `NORIX_DELETE_ORPHAN_AFTER` (5m); only then `DeleteWorkload` accepts `force`. Runbook [EN](docs/runbooks/STUCK_DELETING.md) / [ES](docs/runbooks/STUCK_DELETING.es.md). **API clients:** `ListWorkloads` now returns applications in `deleting` and `orphaned`.
- **Behaviour change:** a project can be deleted only when it has no applications, stacks or databases. Before, their containers kept running without an owner (#293).
- When a node goes down, applications that were stopped or being deleted are no longer started on another node (#293).
- Deploy, edit, rollback, volume operations, domains and finished builds can no longer revive an application that is being deleted (#293).
- Expired PR previews now stop their container (#293).
- Stopping an application no longer loses its domain, and deleting one removes its route from the proxy (#293).
- A failing readiness probe no longer discards the whole report of the node (migration 000044) (#293).
- Terraform: destroying a `norix_workload` waits until it is gone (#293).
- A volume backup no longer recreates a running workload or wakes up a stopped one (#315).
- A failed image pull no longer removes the container that was running (#315).
- Builds and webhooks no longer flip a workload in `deleting` back to `building`, which prevented its purge (#293).
- `DestroySandbox` returns `NotFound` instead of `Internal` for an unknown sandbox.
- `norix logs --follow` kept printing nothing once the log reached `--tail` lines; it now diffs the sliding window.
- `install-agent.sh --update` and re-running `get-norix.sh` in bare mode now restart the systemd service, so the new binary is actually loaded (#378).
- Re-running `get-norix.sh` from a local checkout no longer deletes or overwrites the Docker-mode `.env` (DB passwords, `NORIX_BUILD_SECRETS_KEY`) (#378).
- Control-plane startup failures on fresh volumes (#294): improved migration error handling with actionable hints for Postgres code 42501; added `MIGRATION_PERMISSIONS.md` runbook.
- Deploy pipeline no longer spins forever on **Routed** when the workload is already `running` with an endpoint (#228 UX).
- Overview agent metrics charts: dual Y-axes (CPU % / free RAM GB), units, legend, taller ResponsiveContainer, single-point padding, clearer empty states when offline or waiting for heartbeats (#225).
- Domains list vs detail status mismatch: shared normalize (`error`→`failed`), TLS/edge phase + `last_error` only when present, Retry CTA, poll until active/failed (#234).
- Agent online status: heartbeats stamp `last_seen_at` with Postgres `NOW()` (avoids CP↔DB clock skew marking healthy agents offline); stale timeout default 45s (`NORIX_NODE_STALE_SECS`); quieter shell-bridge logs when web shell is off; offline node detail shows last-seen hint (#236).
- Stale publish ports below 20000 (e.g. leftover `18080`) are reassigned on Deploy and when emitting desired state, so agents stop binding lab/CP ports (#243).
- Tabs spacing: taller list, more padding/gap between triggers and content (#230).
- Nodes sidebar: replace ambiguous green dot with `online/total` badge + tooltip (#231).
- Ops nav labeled **Backups** (was Deployments); restore discovers `norix-postgres` / `NORIX_PG_DOCKER`, requires dump on disk, prefers `MIGRATION_DATABASE_URL`, and docs clarify control-plane Postgres scope only (#232).
- Host port allocation no longer starts at `18080` (collided with multinode lab CP publish and leftover `:18081` binds). Workloads / managed DBs / compose now use **20000–28999**, excluding surge + managed DB ports; multinode smoke prunes orphan `norix-*` containers and re-resolves agent names before kill (#239).
- Multi-node / chaos Connect helpers (`test/lib/rpc.sh`) POST to `/api/v1.Service/Method` (same as Playwright and k6). Bare `/v1.…` hit the embedded SPA HTML and broke bootstrap with `jq: parse error` / `no session token`. Also fixed bash `"${2:-{}}"` which appended a stray `}` to every JSON body (#37).
- Multi-node smoke: `log`/`chaos_log` write to stderr so `$()` token capture is not polluted (Bearer with embedded newlines → HTTP 400); agent runtime image uses `debian:trixie-slim` for glibc ≥ 2.39 (#37).
- A git build no longer blocks the agent heartbeat. Deletes, compose actions and image deploys keep flowing while `docker build` runs, and a workload stays `building` (Build logs tab) until the image exists.
- Compose stack display names may include spaces, dots, and letters outside ASCII (`Infra de abogados`). The Docker Compose project name still comes from the stack id.
- `ReportWasm` is authenticated with the node token like the other agent reports. Before, the control plane treated it as a user call and rejected it.
- Backup restore no longer fails with `relation "alert_events" already exists`. The dump uses `--clean --if-exists`, and restore drops schema `public` before loading the file.
- The inventory node `control-plane` is not advertised as a Docker worker unless embedded runtime is on, so deploys are not stuck on a node that never runs containers.
- First-admin bootstrap and the login rate limit read the client IP from Connect v2 `CallInfo.PeerAddr`, so loopback HTTP is accepted again (#6)
- Agent node tokens can be rotated (heartbeat delivery) and revoked from UI/API; optional mTLS fingerprint (#13)
- Git SSRF: validate clone URLs (https/ssh only; block private/metadata ranges; `NORIX_GIT_SSRF_ALLOWLIST`) (#4)
- Control plane no longer panics on legacy AES-GCM `dev-nonce` network secrets
- First-admin bootstrap blocked on plain HTTP from non-loopback unless `NORIX_ALLOW_INSECURE_BOOTSTRAP=1` (#6)
- Workload `env_vars` encrypted at rest (AES-GCM); API masks values; startup backfill for legacy plaintext (#8)
- Docker Compose no longer mounts `docker.sock` into the control plane; agent holds the socket (#10)

### Documentation

- The user guide and the runbooks are complete in English and Spanish, and describe the current menu of the panel (#318). New: [from an empty server to your first app](docs/user/walkthrough.md). CI checks the links and that both languages have the same sections.
- The Patroni guide no longer connects the control plane as a superuser, which turned off the isolation between organizations (#318).
- The [maturity table](VISION.md#3-honest-status-feature-maturity) was checked row by row against the code and CI (#354). The status page and the work plan only list open work (#457).
- Proposed sandbox ADRs (#338): [ADR-009](docs/adr/ADR-009-sandboxes-scope-and-releases.md) (scope / v1.1–v1.2), [ADR-010](docs/adr/ADR-010-sandbox-isolation-tiers.md) (isolation tiers), [ADR-011](docs/adr/ADR-011-sandbox-control-plane-guest-snapshots.md) (control channel, guest agent, snapshots). ADR-008 remains reserved for Functions (#356).
- Sandbox backlog filed: milestones [`v1.1.0`](https://github.com/D2LE2/norix/milestone/4) / [`v1.2.0`](https://github.com/D2LE2/norix/milestone/5); epics [#383](https://github.com/D2LE2/norix/issues/383) (`SBX-100`) and [#422](https://github.com/D2LE2/norix/issues/422) (`SBX-200`); `SBX-108` maps to existing [#340](https://github.com/D2LE2/norix/issues/340)/[#342](https://github.com/D2LE2/norix/issues/342).
- README (EN/ES): accurate RLS / dual-DSN section with the known owner-pool gap (#365), released vs. unreleased features, Interfaces / layout in Spanish, pinned agent installer, fixed broken anchor.
- `ISSUES.md` rewritten as a stable guide to milestones, epics and labels; VISION is the single maturity matrix (micro-VM and Wasm → Experimental, previews and TLS → Beta); ESTADO no longer duplicates it (#354).
- Sprint closure docs moved to `docs/archive/sprints/`; doc map, user-guide indexes, CLI/agent/web/SDK READMEs, sandboxes flags and `SECURITY.md` reporting channel corrected.

## 1.0.0-beta.5 — 2026-11-16

### Fixed
- DeployFromGit maps unschedulable / placement errors to `FailedPrecondition` (#59)
- Distinct scheduler error when no online node has Docker/containerd (#60)
- Control plane fails closed without `NORIX_BUILD_SECRETS_KEY` (opt-in `NORIX_ALLOW_INSECURE_DEV_SECRETS`) (#7)
- Installer CORS defaults to panel origin; wildcard needs `NORIX_CORS_ALLOW_WILDCARD=1` (#9)
- GitHub deploy webhooks require `X-Hub-Signature-256` (#3)
- Preview webhook requires `NORIX_GITHUB_WEBHOOK_SECRET` (#11)

### Added
- `install-agent` warning when Docker/containerd sockets are missing (#63)
- CI: `govulncheck` / `npm audit` / `cargo audit` + Dependabot (#12)
- CI upgrade smoke N-1 → N (`scripts/ci-upgrade-smoke.sh`) (#38)
- Dashboard deploy progress stepper + first-run onboarding (#36, #19)
- Production TLS guide + expanded troubleshooting (#31, #32)
- Status/maturity refresh + repo About topics + README preview (#30, #33)

### Changed
- Go CI/release pin → 1.27.4; `lego` → v4.25.2 (#12)
- Required branch-protection checks documented and aligned (#67)
- Docs / installer pins → `v1.0.0-beta.5`

### Notes
- Stage 0 deeper items (#4–#6, #8, #10, #13…) remain open and do not block this beta
- Tag `v1.0.0-beta.5` to run the Release workflow

## 1.0.0-beta.4 — 2026-11-15

### Fixed
- Report real control-plane version via embedded `VERSION` / ldflags / `NORIX_VERSION` (no more hardcoded `1.0.0` fallback) (#71)
- Nodes UI shows agent version; local node reports `version+local`; agent crate version aligned to release (#71)
- Bare installer writes `NORIX_VERSION` into `control-plane.env` (#71)
- Release workflow: publish assets with sequential `gh release upload` (avoids softprops race that left beta drafts incomplete) (#62 / #70)

### Added
- GitHub pull request template + `type(#issue): …` title conventions (#74)
- In-place update tracking issue (#73)

### Changed
- Gitflow is **main-only**: branch from `main`, PR to `main` (`develop` retired)
- Default `NORIX_REF=main` in `get-norix.sh`; CI PRs target `main`
- Spanish collaborator docs: [`README.es.md`](README.es.md), [`CONTRIBUTING.es.md`](CONTRIBUTING.es.md)
- Docs / installer / Compose pins → `v1.0.0-beta.4`

### Notes
- Stage 0 trust/safety issues remain open (`ISSUES.md`)
- Tag `v1.0.0-beta.4` after merge to run the Release workflow (#75)

## 1.0.0-beta.3 — 2026-11-15

### Added
- `install-agent.sh --supervise auto|systemd|none` (default **auto**: systemd on real VPS, **nohup** in labs/containers); `--foreground` keeps the old blocking `exec`
- Published contribution backlog: [`ISSUES.md`](ISSUES.md) (triage of 55 open GitHub issues) + refreshed [`VISION.md`](VISION.md)

### Changed
- Bare installer one-click path: preflight, idempotent DB bootstrap, release binary **SHA256** verification, `--supervise auto|systemd|none`, install-state JSON
- Docs: README, [`BARE_INSTALL.md`](docs/runbooks/BARE_INSTALL.md), [`BETA1_3NODE_INSTALL.md`](docs/runbooks/BETA1_3NODE_INSTALL.md), [`ESTADO_Y_PLAN_V1.md`](docs/ESTADO_Y_PLAN_V1.md) pinned to `v1.0.0-beta.3`
- Dashboard join command / agent release pin → `v1.0.0-beta.3`

### Notes
- Stage 0 trust/safety GitHub issues remain open (see `ISSUES.md`); beta.3 does not claim Stage 0 exit
- Tag `v1.0.0-beta.3` after merge to run the Release workflow

## 1.0.0-beta.2 — 2026-11-15

### Added
- Installer `--mode bare`: system Postgres + control-plane binary + systemd (no Docker for the panel)
- Runbook [`docs/runbooks/BARE_INSTALL.md`](docs/runbooks/BARE_INSTALL.md)
- README focused on production install; local dev moved to CONTRIBUTING

### Changed
- Removed third-party PaaS comparisons from public docs
- `main` promoted as public tip alongside develop (this release)

## 1.0.0-beta.1 — 2026-11-15

First public **beta** pre-release (not GA). Semver pre-release of the 1.0 track.

### Added
- Full S0–S22 surface in code: auth/RLS, deploy image/git/**compose**, edge TLS, mesh, observability, managed DBs
- OIDC authorization-code (`/auth/oidc/*`) + real TOTP (RFC) with login enforce
- Control-plane **HA leases** wired (`ha.RunElection` → leader-only reconcile/ops/autoscaler)
- Autoscaler **applies** `replica_count` when `NORIX_AUTOSCALER=1`
- DNS-01 ACME via lego (`NORIX_ACME_DNS_PROVIDER` + `NORIX_ACME_EMAIL`)
- Managed DB dump artifacts (local `NORIX_BACKUP_DIR` + optional S3)
- Sandbox docker exec + warm pool; PR preview TTL/GC (migrations `000021`+)
- Wasm staging + optional WASI HTTP (`NORIX_WASM_SERVE=1`); micro-VM Cloud Hypervisor path
- SDKs: TypeScript, Python, Go
- Public `GET /status` + opt-in telemetry (`NORIX_TELEMETRY=1`)
- Patroni local stack: `deploy/postgresql/patroni/`
- Release workflow: multi-arch binaries, `SHA256SUMS`, keyless cosign (`.github/workflows/release.yml`)
- SBOM script, k6 smoke, chaos catalog, SECURITY/UPGRADE docs
- Apache-2.0 license; CONTRIBUTING + production install docs in README

### Beta caveats
- CI must be green before tagging `v1.0.0-beta.1`
- Several ops features are env-gated and need host validation (WG, KVM, DNS-01, Patroni, S3)
- GA / `v1.0.0` waits for stable E2E smoke on a reference host

### Ops notes
- WireGuard live apply: `NORIX_APPLY_WIREGUARD=1`
- Micro-VM boot: KVM + `NORIX_MICROVM_KERNEL` / `NORIX_MICROVM_ROOTFS`
- Publish: create git tag `v*` to run the Release workflow
