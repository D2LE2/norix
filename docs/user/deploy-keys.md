# Private Git repositories (deploy key)

**Español:** [Repositorios Git privados](./es/deploy-keys.md)

Norix makes an SSH key for one app. You add its public part to the repository, and the node uses the private part only while it downloads the code.

Update the agents before you use it: an older one does not use the key.

## A new app

1. **New resource** → **Git repository**. Paste the link and choose **Who can see the repository**: *It is private*. Norix changes an `https://` link to its SSH form, the only one that uses a key.
2. Press **Deploy**. Norix creates the app and shows its key. It builds nothing yet.
3. **Copy** the key, press **Open GitHub** (or **Open GitLab**) and add it there. In GitHub, leave *Allow write access* unchecked; in GitLab, leave the permission to write unchecked. Norix only needs to read.
4. Press **I have added it: deploy**.

With **Later** the app stays without building. Its key is in **Settings**, and **Start** builds it when you have added the key.

If the link is `https://` and has a port, write the SSH link yourself: the port of SSH is another one.

## An app that you have

**Settings** → **Private repository**:

| Button | What it does |
|---|---|
| Create a key | Makes the key. When you say that you have added it, the link of the app changes to its SSH form, and the next build uses the key |
| Change the key | Makes a new one. The old one stops working at once: add the new one to the repository and delete the old one there |
| Remove the key | The app keeps running, but it cannot be built again with that link. Delete the key in the repository too |

An app with Compose has the same card in its **Settings** when its link is SSH. The first deployment of a private one fails, because its key does not exist yet: create it there, add it to the repository and deploy again.

## With the API

You need an [access token](./access.md#personal-access-tokens) that can do the same as you, and the id of the app, which is in the address of its page. Set the address of the repository in its SSH form, make the key, add it to the repository and deploy:

```bash
curl -fsS -X POST -H "Authorization: Bearer $NORIX_TOKEN" https://panel.example.com/api/apps/<app id>/deploy-key
```

The answer has `public_key`, which starts with `ssh-ed25519`. `GET` shows it again, `POST` changes it and `DELETE` removes it. For an app with Compose, use `/api/compose/<id>/deploy-key`.

## Who can

Only an owner or an administrator can make, change or remove a key; a member only sees its public part. Each app has its own: GitHub does not accept the same key in two repositories.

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
