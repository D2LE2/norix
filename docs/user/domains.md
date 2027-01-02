# Domains & TLS

## Add a domain

1. Open **Domains** → **Add domain**, or the app → **Domains**
2. Choose the app and write the name. You can paste a complete address
3. Create the DNS record that the page shows, where you bought the domain. The page checks it alone

## What a domain needs

The page of a domain has four steps. When one fails, it says what to do:

- **The DNS points to your node** — if not, the record to create (type, name and value). A service such as Cloudflare in front gives another address: that is normal when the certificate is right
- **The node receives the visits** — if it has no proxy, the command to start it
- **HTTPS certificate** — the panel opens the domain on its node. If port 443 does not answer, open the ports 80 and 443 in the firewall
- **The app is running**

The list shows the first thing that is left to do. The panel knows the address of its own server from `NORIX_PUBLIC_URL`. Without it, the page asks for the public IP of the node.

A domain opens one app. To move it to another app, remove it from the first one. If a [port of a sandbox](./sandboxes.md#ports) has the name, or a name that `*.example.com` covers, Norix says which sandbox it is: close that port first. An app cannot have the address of the panel.

**Removing a domain** closes it when the proxy confirms, usually in a few seconds. The other domains of the app and the panel stay open. The DNS record is yours: delete it where you bought the domain.

## Prove that a domain is yours

Off by default: it is enough that the DNS of the domain points to your node. Turn it on if people who do not know each other work in your panel. Without it, one of them could use a name that another person forgot in the DNS.

The owner changes it at the end of **Domains**, or with `norix domain-proof on`. Then a new domain needs two records:

1. The usual one, which takes the visits to your node
2. A `TXT` record called `_norix.<domain>`, with the value `norix-verify=<code>` that the page shows

Until the code is there, the domain says **Needs the code**: it does not open, and Norix does not ask for its certificate. Norix looks when you open **Domains** or run `norix domains`, and with **Check again**. The DNS can take some minutes.

- When `example.com` is proved, its subdomains need no code
- Once it is proved, it stays so: a failure of the DNS does not close it
- The domains that open when you turn it on stay the same. When you turn it off, the ones that wait open too
- A local name, such as `app.localhost`, needs no code
- The [ports of the sandboxes](./sandboxes.md#ports) and the previews need it too. A Compose app does not save a name without its code: the message says which record to create
- The code is of your organization and of that domain. It is not a secret

## How it works

The installer (Docker mode) starts one proxy, Caddy, for your apps **and** for the panel. It uses ports 80 and 443 of the server. The agent sends it the routes.

- **A public name** (`app.example.com`) gets a certificate from Let's Encrypt. For that, its DNS must point to the server, and ports 80 and 443 must be open to the internet. Plain HTTP goes to HTTPS.
- **A local name** (`app.localhost`, `.local`, `.lan`, `.internal`, `.test`, an IP address…) gets a certificate from Caddy itself. Browsers show a warning.
- To use the internal certificate for every name, set `NORIX_FORCE_ACME=0` in `/data/norix/source/.env`.

If something else uses port 80 or 443 when you install, Norix does not start the proxy, and it tells you. Free the port and run the installer again.

### Other servers

A domain must point to the server where the app runs. `install-agent.sh` does not start a proxy, so on each of those servers run:

```bash
docker run -d --name norix-edge --restart unless-stopped --network host \
  -v norix_edge_data:/data -v norix_edge_config:/config \
  caddy:2.8-alpine caddy run --resume
```

The panel tells you when a domain is on a server without a proxy. If the app has a working copy on another server with a proxy, Norix sends the domain there. The DNS has to point to that server too: Norix cannot change it.

## Caddy admin API

Norix changes routes through Caddy's admin API (port 2019). **It has no authentication**: whoever reaches it controls every domain.

- Norix keeps the address Caddy already uses. With none configured, that is `localhost:2019`.
- To set it from Norix, use `NORIX_CADDY_ADMIN_LISTEN` (for example `127.0.0.1:2019`) on the agent, or on the panel if it manages Caddy itself.
- The proxy of the installer is on the network of the host, so the API is only on `localhost`. If you run your own Caddy on a Docker network, it must listen on `0.0.0.0:2019` **inside** the container. Publish the port only on loopback: `127.0.0.1:2019:2019`.
- **After upgrading from 1.0.0-beta.5 or earlier**, with Caddy on the host or on the host network: restart Caddy, because older versions left the API open on all interfaces. Check with `ss -ltnp | grep 2019`: it must show `127.0.0.1`. If you run Caddy with `--resume`, set `NORIX_CADDY_ADMIN_LISTEN` too.

## Tips

- Use the public URL printed at install (`NORIX_PUBLIC_URL`) as the browser origin for the dashboard when behind TLS
- After changing routes, give agents/edge a short moment to apply the desired edge plan; watch the detail TLS phase instead of treating the “Error” field as the status
