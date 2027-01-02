# Models for the sandboxes

**Español:** [es/sandbox-models.md](./es/sandbox-models.md)

An agent in a [sandbox](./sandboxes.md) needs a model, and a model costs money. Connect the model to Norix once, and the sandboxes use it **without having its key**. Norix counts the tokens that the provider says, and stops the next request when a budget is used up. **Beta**: it is tried in CI with a provider of test, and not yet with a real one.

A token is a piece of a word. It is what the providers count.

It is off until you connect a model.

## Connect a model

Only an owner or an administrator can do it. Everybody in the organization can see what the models spend.

In the panel: **Sandboxes → Models → Connect a model**. Choose whose it is, paste the key and leave the limit of each day, or write another one. The page of the model then says if the provider accepted the key.

With the CLI:

```bash
export ANTHROPIC_API_KEY=…                # in your terminal: it is not in the command
norix sandbox model connect --provider anthropic --key ANTHROPIC_API_KEY
norix sandbox model ls
```

`--provider` is `anthropic`, `openai`, or `compatible` for anything with the API of OpenAI:

```bash
norix sandbox model connect --provider compatible --name office --address http://192.168.1.20:11434/v1
norix sandbox model connect --provider compatible --address https://openrouter.ai/api/v1 --key OPENROUTER_API_KEY
```

- The key is encrypted in the panel, and Norix never shows it again. Norix asks the provider if it is good. If the panel cannot ask, the state stays in `checking`, and the first request of a sandbox decides.
- In a private network, one IPv4 address with its port. The node has to reach it, and the panel does not. Never the node itself or the panel. Anywhere else, only `https://`.
- **All the team can use 2 million tokens a day**, unless you say another number with `--daily-tokens`, or `--no-budget`.
- `--per-minute 60` also limits the requests, for all the sandboxes together.

| State | What it means |
|---|---|
| `checking` | Nobody knows yet if the key is good |
| `works` | The last answer was good |
| `low` | A budget is over 80 % |
| `used_up` | The budget of all the team is used up |
| `key_refused` | The provider does not accept the key: `norix sandbox model change --model Anthropic --key NEW_KEY` |

## Use it

In the panel: **New sandbox → A coding agent**, and choose the model. If there is none, you connect it in the same form, and it stays in **Models**. For a sandbox without an agent, use the CLI:

```bash
norix sandbox create --project <project-id> --name helper --agent aider --model Anthropic --ttl 86400
norix sandbox shell --id helper
```

Or without an agent: `norix sandbox create --project <project-id> --name lab --model Anthropic`.

Inside, the model is in `http://model.norix:4180`. The variables that most programs read are already there: `ANTHROPIC_BASE_URL`, or `OPENAI_BASE_URL` and `OPENAI_API_BASE`. There is also a key that says `norix`, because many programs do not start without one. It is not the real one. The node puts the real one when the request goes out.

With a `compatible` provider, tell the agent the name of the model as it expects it: for Aider, `--env AIDER_MODEL=openai/<name>`.

These requests pass, and no others: with the key, the rest of the API could spend without a limit.

| Provider | Counted | Free |
|---|---|---|
| `anthropic` | `POST /v1/messages` | `POST /v1/messages/count_tokens`, `GET /v1/models` |
| `openai` and `compatible` | `POST /v1/chat/completions`, `/v1/completions`, `/v1/responses` and `/v1/embeddings` | `GET /v1/models` |

It works with any rule for the internet, also `deny`: the sandbox does not need to reach the provider. The requests are in its [destinations](./sandboxes.md#what-happened-and-what-it-uses), and they count as use, so a sandbox with an idle time does not stop in the middle of its work.

## Budgets

In the panel, on the page of the model: **New budget**, for all the team, a project or each sandbox. When one is used up, the page of the sandbox says it too, with **Raise the budget**. With the CLI:

```bash
norix sandbox model budget --model Anthropic --tokens 5000000                      # all the team, each day
norix sandbox model budget --model Anthropic --for sandbox --tokens 500000         # each sandbox, each day
norix sandbox model budget --model Anthropic --for project --project <project-id> --period month --tokens 50000000
norix sandbox model budget --model Anthropic --for sandbox --remove
```

- There can be several, and the first one that is used up counts. Each one starts again with the day, the week (on Monday) or the month, in UTC.
- **The answer that is coming is never cut.** The next request gets an error `429` that says which budget it is and when it starts again. The files and the programs of the sandbox stay as they are. More budget opens it at once.
- All the tokens count the same: the ones that are sent, the ones that are repeated (the cache of the provider) and the ones that are received.
- **Many requests at the same time** do not pass a budget without a limit. While one is being answered, Norix keeps the most that it can use: the limit of its answer (`max_tokens`; 32,000 when it does not say it) and a quarter of its bytes. When that does not fit, the next one waits with a `429` and `Retry-After`. So a budget is passed by one request at most.
- **When the provider does not say what a request used**, such as when a program goes away in the middle, Norix counts it apart as not known. It is never a zero: the budgets count an estimate.

### In dollars

Norix has no list of prices: write what you pay, for each million tokens: in **Prices → New price**, or with the CLI, in the order sent / repeated / received.

```bash
norix sandbox model prices --model Anthropic --set my-model=3/0.3/15
norix sandbox model budget --model Anthropic --usd 50 --period month
```

- The name is the one that your programs use in their requests. With a budget in dollars, **a model without a price does not work**: its cost would be a zero.
- What was used before the price has no cost, and a new price does not change the old cost.
- It is an estimate, and the invoice of the provider is what counts. What a provider charges in another way is not here: to write in its cache, searches on the web, or a faster service.

## What was used

The page of the model has the tokens of the last 14 days, also in a table, and who spent them: by sandbox, project or model. With the CLI:

```bash
norix sandbox model usage --days 14                          # by day
norix sandbox model usage --model Anthropic --by sandbox     # also project, or model
```

A sandbox that was deleted is still there. The numbers stay 400 days. `/metrics` has `norix_sandbox_model_tokens_total` and `norix_sandbox_model_requests_total`.

## Problems

| What the program sees | Why, and what to do |
|---|---|
| `429 … the budget of this model is used up` | It says which one and until when. An administrator can give it more |
| `429 … the requests that are being answered now` | Too many at once for what is left. The programs try again alone |
| `403 … has no price in Norix` | There is a budget in dollars: write the price of that model |
| `403 … somebody disconnected the model` | Create a sandbox with another model. The files of this one are still there |
| `404 … Norix does not pass` | That part of the API is not counted, so it is closed |
| `502 … refused the key` | Change the key |
| `503 … the panel does not answer` | Without the panel nobody can say if there is budget, so nothing goes out. Programs try again |
| `no node can use a model for a sandbox` | Update the agents, in **Nodes** |

## What it does not do

- Who is inside the sandbox can use the model while there is budget. What it writes to the model, Norix does not read or keep.
- A fork of a sandbox keeps its model, and each one has its own budget of sandbox. A new sandbox from a copy or a template needs `--model`.
- A request in the background of OpenAI (`background`) is refused: nobody could count it.
