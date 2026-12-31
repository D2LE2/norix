# Secrets from Vault or AWS

> **Beta.** In the panel, the CLI and the API.

Norix can keep the secrets of your apps, encrypted. If your team already has them in another place, a variable can say **where the secret is**, and Norix reads it when it deploys the app:

```text
DATABASE_URL = postgres://app:${secret:vault:kv/app#DB_PASSWORD}@db:5432/app
```

The value goes to the container and to nowhere else: it is not in the database of Norix, nor in the logs, the audit log or the API.

| Store | Reference | How Norix enters |
|---|---|---|
| HashiCorp Vault, or OpenBao | `${secret:vault:ENGINE/PATH#KEY}` | With an AppRole, or [with the identity of Norix](./workload-identity.md#vault), so there is no key to save. The engine is KV version 2 |
| AWS Secrets Manager | `${secret:aws:NAME#KEY}`, or without `#KEY` for all its text | With an access key |

`vault` and `aws` are the names of the stores: you can have several, with other names.

## Connect Vault

1. In Vault, make a policy that only reads what your apps need, and an AppRole that has it:

   ```bash
   echo 'path "kv/data/app/*" { capabilities = ["read"] }' | vault policy write norix -
   vault auth enable approle
   vault write auth/approle/role/norix token_policies=norix token_ttl=1h
   vault read -field=role_id auth/approle/role/norix/role-id
   vault write -f -field=secret_id auth/approle/role/norix/secret-id > secret-id.txt
   ```

2. In Norix, as an owner or an admin, open **Team & access → Outside secrets → Connect a store**. It is saved only if Vault answers. With the CLI:

   ```bash
   norix secrets vault --address https://vault.example.com:8200 --role-id ROLE_ID --secret-id @secret-id.txt
   norix secrets check vault kv/app/web --key DB_PASSWORD
   ```

3. In the **Variables** of the app, select **Add**, choose **From an outside secret**, and write the path and the key. Save and deploy. You can also write the reference yourself, in a variable of the app or in a shared one: inside a longer text, for example.

## Connect AWS Secrets Manager

Make an access key that can only do `secretsmanager:GetSecretValue` on the secrets of your apps. Then connect it in **Outside secrets**, or with the CLI:

```bash
norix secrets aws --region eu-west-1 --access-key-id AKIA… --secret-access-key @aws-key.txt
norix secrets check aws prod/db --key password
```

## When a secret changes

An app gets its secrets **when it is deployed**. After you change one, deploy it again, or all the apps that use a store: **Deploy them again**, in the page of the store, or

```bash
norix secrets redeploy vault
```

## If the store does not answer

- The page of the store says so, and **Try** asks it again. Norix sends no notification: it only looks when you open the page, or when it deploys.
- The deploy of an app that needs it **fails and says why**. It never starts with an empty variable or with the text of the reference.
- What is running goes on, and the apps that do not use the store do not notice.
- Norix keeps the values only in the memory of the panel. If the panel starts again and the store is down, an app that has to start on another node waits until the store returns.

| Error | What it means |
|---|---|
| `SECRET_NOT_FOUND` | The secret, or that key, does not exist |
| `SECRET_DENIED` | The credentials are not right, or their policy does not reach it. Vault also says this for a path that does not exist |
| `SECRET_STORE_DOWN` | It does not answer, or its address cannot be used |
| `SECRET_TOO_LARGE` | The value has more than 64 KB. An app can have 100 different secrets, and 1 MB in one variable |

## Who can use a store

- Only owners and admins connect a store and change variables. **Whoever can change the variables of an app can read any secret that the store reaches**, by running a program that prints it. Give the store only what your apps need.
- Everyone in the organization sees **which** secret a variable uses, its path and its key, and never its value.
- `--project` limits a store to the apps of one project.
- The address needs `https`, and it cannot be in a private network. If your Vault is in one, whoever runs the panel adds its name to `NORIX_GIT_SSRF_ALLOWLIST` in the settings of the panel. It is the same list as for the repositories and the webhooks.
- The credentials of a store are saved encrypted, and are not shown again. If you change its address, write them again.

## Where references work

| Place | |
|---|---|
| Variables of an app, and the shared ones | Yes |
| [Scheduled jobs](./cron-jobs.md) | Yes |
| Secrets of a [sandbox](./sandboxes.md) (`--secret`) | Yes. Norix reads them once, and keeps them encrypted until the sandbox ends |
| Normal variables of a sandbox | No: they are saved in clear text |
| [Compose apps](./compose-stacks.md) and builds | Not yet |

With the API: `TeamService.ListSecretStores`, `SaveSecretStore`, `CheckSecretStore`, `RedeploySecretStoreApps` and `DeleteSecretStore`.
