# Enter a cloud without saved keys

> **Beta.** In the panel, the CLI and the API.

An app that uses AWS or Google Cloud usually has a key in its variables. The key does not end, and whoever copies it can use it from anywhere. Instead, Norix can give each app or [sandbox](./sandboxes.md) a **token that says who it is**, signed by Norix. The cloud checks it and gives the app credentials that end in an hour.

It is the same idea as in GitHub Actions: OpenID Connect.

## What you need

- The panel has a public address with `https`, in `NORIX_PUBLIC_URL`. **The cloud reads there the public keys of Norix**, so it has to reach `https://PANEL/oidc/…` from the internet. That page has only public keys.
- The agents are up to date, and have Docker.

## Turn it on

In the panel, owners and admins open the app, and in **Settings → Enter the cloud without keys** select **Turn on**. Choose AWS, Google Cloud, Vault or another one: the page shows the steps of that cloud, with each text ready to copy, and at the end turns it on and deploys the app. The sections below explain the same steps.

With the CLI:

```bash
norix identity on --workload-id APP_ID --audience sts.amazonaws.com
```

It answers with what the cloud needs:

```text
issuer    https://panel.example.com/oidc/ORGANIZATION_ID
subject   org/ORGANIZATION_ID/project/PROJECT_ID/environment/production/app/APP_ID
audience  sts.amazonaws.com
```

Deploy the app again. In its container, `/var/run/norix/identity/token` has the token, and the variable `NORIX_IDENTITY_TOKEN_FILE` says where it is. The token is good for 30 minutes, and Norix changes the file every 10. **Read the file each time**, and do not keep what it had: the SDKs of the clouds already do it.

For a sandbox: `norix sandbox create --identity sts.amazonaws.com …`, and allow it to reach the cloud (`--allow sts.eu-west-1.amazonaws.com:443`). Its subject is `org/…/project/…/sandbox/SANDBOX_ID`.

## AWS

1. In IAM, add an *identity provider* of the type OpenID Connect. The URL is the `issuer`, and the audience is `sts.amazonaws.com`.
2. Make a role that trusts it. **Always check `sub`**: without it, every app of your organization could use the role.

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [{
       "Effect": "Allow",
       "Principal": { "Federated": "arn:aws:iam::ACCOUNT:oidc-provider/panel.example.com/oidc/ORGANIZATION_ID" },
       "Action": "sts:AssumeRoleWithWebIdentity",
       "Condition": { "StringEquals": {
         "panel.example.com/oidc/ORGANIZATION_ID:aud": "sts.amazonaws.com",
         "panel.example.com/oidc/ORGANIZATION_ID:sub": "org/ORGANIZATION_ID/project/PROJECT_ID/environment/production/app/APP_ID"
       } }
     }]
   }
   ```

   For all the apps of a project, use `StringLike` with `org/ORGANIZATION_ID/project/PROJECT_ID/*`.

3. Give the app two variables, and nothing else. The SDKs and the `aws` command do the rest:

   ```text
   AWS_ROLE_ARN = arn:aws:iam::ACCOUNT:role/my-app
   AWS_WEB_IDENTITY_TOKEN_FILE = /var/run/norix/identity/token
   ```

## Google Cloud

1. Make a *workload identity pool* with a provider of the type OpenID Connect. The issuer is the `issuer`, and map `google.subject` to `assertion.app_id` (the whole subject is longer than the 127 characters that Google allows).
2. The audience of the app is the one of the provider: `//iam.googleapis.com/projects/NUMBER/locations/global/workloadIdentityPools/POOL/providers/PROVIDER`.
3. Let `principal://iam.googleapis.com/projects/NUMBER/locations/global/workloadIdentityPools/POOL/subject/APP_ID` use your service account, and make the configuration file:

   ```bash
   gcloud iam workload-identity-pools create-cred-config \
     projects/NUMBER/locations/global/workloadIdentityPools/POOL/providers/PROVIDER \
     --service-account=my-app@PROJECT.iam.gserviceaccount.com \
     --credential-source-file=/var/run/norix/identity/token --output-file=google.json
   ```

   The file has no secrets: put it in the image of your app, and its path in `GOOGLE_APPLICATION_CREDENTIALS`.

## Vault

An app enters Vault with the method `jwt` and the same token. Norix can also use its own token, instead of an AppRole, to read [the secrets of your apps](./external-secrets.md): its subject is `org/ORGANIZATION_ID/secret-store/NAME`.

```bash
vault auth enable jwt
vault write auth/jwt/config oidc_discovery_url="https://panel.example.com/oidc/ORGANIZATION_ID"
vault write auth/jwt/role/norix role_type=jwt user_claim=sub bound_audiences=vault \
  bound_subject="org/ORGANIZATION_ID/secret-store/vault" token_policies=norix
norix secrets vault --address https://vault.example.com:8200 --jwt-role norix
```

Turn on the identity of one app first: before that, Norix has no keys and the address does not exist.

## What the token says

| | |
|---|---|
| `iss`, `sub`, `aud` | The issuer, the subject and the audience of above |
| `organization_id`, `project_id`, `app_id` or `sandbox_id` | The same ids as in the subject |
| `project_name`, `environment`, `app_name` or `sandbox_name` | For a person. **Do not write rules with the names**: somebody can delete an app and make another with the same name |

## What to know

- Whoever can run a command in the app can read its token and use it for 30 minutes, from anywhere.
- A token cannot be taken back. After you delete an app or a sandbox, or turn its identity off, its last token is good for 30 minutes at most. Norix gives it no more.
- Each organization of the panel has its own address and its own keys, so a token of one is not good for another.
- A node only gets the tokens of what it runs.
- If the panel is down for more than 20 minutes, the tokens end, and the apps cannot ask the cloud for new credentials until it returns. The ones that they have go on.
- Norix changes its keys every 90 days, and publishes each new one a day before it uses it. If you think that somebody has one, an owner can change them now in **Team & access → Identity of the apps**, or with `norix identity rotate --yes`.

The tokens are tested in CI with a real Vault. The steps of AWS and Google Cloud are written from their documentation, and **nobody has tried them with a real account yet**.

With the API: `WorkloadService.GetWorkloadIdentity`, `SetWorkloadIdentity` and `RotateIdentityKeys`.
