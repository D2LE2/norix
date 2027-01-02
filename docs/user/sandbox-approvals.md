# Ask a person before

**Español:** [es/sandbox-approvals.md](./es/sandbox-approvals.md)

Some things that an agent does in a [sandbox](./sandboxes.md) should wait for you: reach a new site, use a key, run a certain command. With these rules, **it stops there until a person says yes**. Who does not answer in 10 minutes says no, and so does a panel that does not answer. **Beta**: it is tried in CI, and not yet with a real agent.

It is off until an owner writes a rule. For now it is in the CLI and the API; its page in the panel comes later.

## Write the rules

Only an owner, as the other [rules of the organization](./sandboxes.md#rules-of-the-organization):

```bash
norix sandbox policy set \
  --hold-address "*.example.com:443" \
  --hold-credential api.stripe.com \
  --hold-command "git push" --hold-command "rm -rf *"
```

`policy set` writes all the rules again, so add the ones that you had. `--project` is for one project.

| Rule | What waits | How it waits |
|---|---|---|
| `--hold-address` | A name that the sandbox cannot reach, when a program looks for it | The connection gets no answer. After a yes, it goes on |
| `--hold-credential` | A call with a [key that the node adds](./sandboxes.md#keys-that-the-sandbox-never-has) | The call. The key does not go out |
| `--hold-command` | A command that somebody runs with the CLI, the API, an SDK or an assistant | The command. Nothing has started |

## Answer

```bash
norix sandbox hold ls                       # what waits now; --all, also what had an answer
norix sandbox hold approve <id>             # for an hour; --minutes 1440 is the most
norix sandbox hold deny <id>
```

- Owners and administrators can answer. Each question and each answer is in the [audit log](./audit-export.md), with who it was.
- A yes for an address is only for that name, in that sandbox, on the port of the rule. A yes for a key is for that key in that sandbox.
- **A yes for a command is for one time**, and only for the same command with the same folder, variables and input.
- **A command cannot be accepted with an access token**, because it could be the one that asked for it: an owner or an administrator has to sign in. An assistant cannot answer anything.
- Nor can an access token take away one of these rules: it can only add more. An owner who signed in to the panel can.
- Members see that something waits, and of a command only which program it is: the rest can have a password.
- After a no, the same question is a no for 10 minutes, without asking again.
- At most 20 questions of a sandbox can wait.

The panel does not have a page for this yet. Until then, sign in from the terminal, as the panel does. With 2FA, add `totpCode` with the code:

```bash
read -r EMAIL; read -rs PASSWORD      # write your email, Enter, your password, Enter
export NORIX_TOKEN=$(EMAIL="$EMAIL" PASSWORD="$PASSWORD" jq -n '{email: env.EMAIL, password: env.PASSWORD}' |
  curl -fsS "$NORIX_API/api/v1.AuthService/Login" -H 'Content-Type: application/json' -d @- | jq -r .token)
norix sandbox hold approve <id>
unset NORIX_TOKEN PASSWORD
```

To know about them, choose **A sandbox waits for a person** in [Notifications](./ops.md#project-notifications). The message says what it wants. Of a command it only says the rule, because a command can have a password.

## What the program sees

| What | Why |
|---|---|
| The connection takes long, and then goes on | Somebody said yes |
| The connection fails | Somebody said no, or nobody answered. Most programs stop waiting after about two minutes: with a yes after that, the next attempt works |
| `403 … APPROVAL_DENIED` or `APPROVAL_EXPIRED` | The same, for a key |
| The command ends with `APPROVAL_DENIED` or `APPROVAL_EXPIRED` | The same, for a command |

## What it does not do

- **`--hold-command` is a reminder, and not a wall.** It looks at the text of the command that comes through the API. It does not see what a program runs inside, or what a person writes in a terminal, and the same thing can be written in many ways. What really stops something is not giving it: no address, no key, no volume.
- `--hold-address` is for a sandbox that only reaches some addresses, which is the default. With all the internet open there is nothing to ask, and with `deny` it is always a no. Only names: an address in numbers stays closed.
- The internet is opened by address. If two sites share one, a yes for the first one also opens the second, as with [`--allow`](./sandboxes.md#internet).
- What is in `--secret` is inside the sandbox, so nobody can hold it. Use `--credential`.
- The agents of the nodes have to be up to date. An older one does not get the keys that wait.
