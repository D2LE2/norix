# Private Git repositories (deploy key)

**Español:** [Repositorios Git privados](./es/deploy-keys.md)

Norix makes an SSH key for one app. You add its public part to the repository, and the node uses the private part only while it downloads the code.

> The panel has no button for this yet: use the API. Update the agents too, because an older one does not use the key.

## Use it

You need an [access token](./access.md#personal-access-tokens) that can do the same as you, and the id of the app, which is in the address of its page.

1. Set the address of the repository in the app, in the SSH form: `git@github.com:org/repo.git`. With an `https://` address Norix does not use the key.
2. Make the key:

   ```bash
   curl -fsS -X POST -H "Authorization: Bearer $NORIX_TOKEN" https://panel.example.com/api/apps/<app id>/deploy-key
   ```

   The answer has `public_key`, which starts with `ssh-ed25519`.
3. Add it to the repository. In GitHub: **Settings** → **Deploy keys** → **Add deploy key**. **Do not** select *Allow write access*: Norix only reads.
4. Deploy the app.

For an app with Compose, use `/api/compose/<id>/deploy-key`.

| Request | What it does |
|---|---|
| `GET` | Shows the public part again |
| `POST` | Makes a new key. The old one stops working at once: add the new one to the repository and delete the old one there |
| `DELETE` | Removes the key |

Only an owner or an administrator can make or remove a key. Each app has its own: GitHub does not accept the same key in two repositories.

## Which servers

The node only connects to a server whose identity it knows:

| Server | Fingerprint of its key |
|---|---|
| `github.com` | `SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU` |
| `gitlab.com` | `SHA256:eUXGGm1YGsMAS7vkcx6JOJdOGHPem5gQp4taiCfCLB8` |

For another one, such as your own GitLab, add its line to the file `known_hosts` in the folder of the agent, on each node that builds. That folder is `/var/lib/norix-agent`, unless you changed `NORIX_AGENT_WORKDIR`; with Docker, it is inside the container of the agent.

```bash
ssh-keyscan -t ed25519 git.example.com > line       # what the server says that it is
ssh-keygen -lf line                                 # compare this with what its administrator gives you
```

A server in a private network also needs `NORIX_GIT_SSRF_ALLOWLIST`.

## Where the key is

- In the database of Norix, encrypted with `NORIX_BUILD_SECRETS_KEY`. No answer of the API and no log has the private part.
- In the node that builds, in a file that only the agent can read. It is deleted before the code of the repository runs.

## If it fails

| The log of the build says | What to do |
|---|---|
| `Permission denied (publickey)` | The public part is not in the repository, or you made a new key after adding it |
| `Host key verification failed` | The node does not know the server: see [Which servers](#which-servers) |
| `could not get main` | The key works, and the branch does not exist |
| `an app with a deploy key needs a node with the agent` | The panel builds by itself. Connect a [node](./nodes-agents.md) |

**See its services**, in an app with Compose, runs in the panel and does not use the key. Deploy it directly.
