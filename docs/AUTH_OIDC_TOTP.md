# Auth: TOTP and OIDC

## TOTP (authenticator 2FA)

1. Sign in, open **Teams → SSO and 2FA → Enable TOTP**.
2. Scan or copy the secret into an authenticator app.
3. **Verify** with a current 6-digit code (marks TOTP enabled).
4. On the next login, after email/password the UI asks for the authenticator code.

Enforcement:

- User has TOTP enabled → `Login` requires `totp_code`.
- Organization `mandatory_2fa = true` → same. A user without an authenticator sets it up while signing in: `Login` returns `totp_enrollment_token` instead of a session. It lasts 10 minutes and only allows `EnableTOTP` and `VerifyTOTP`. Until that user enrolls, anyone with their password can do it in their place, so ask everyone to enroll before you turn the policy on.
- `mandatory_2fa` has no screen or RPC yet: `UPDATE organizations SET mandatory_2fa = TRUE WHERE id = '…';`. It covers password logins, not SSO.

Changing the authenticator: type a code of the current one in **TOTP code**, press **Enable TOTP**, add the new secret and **Verify**. The current authenticator works until the new one is verified. The audit log records `user.totp_enabled` and `user.totp_replaced`.

### En español

- Con 2FA activo, cambiar de autenticador exige un código del actual: escríbelo en **Código TOTP**, pulsa **Activar TOTP**, añade el secreto nuevo y **Verificar**. El autenticador actual sigue valiendo hasta que verificas el nuevo.
- Con `mandatory_2fa = true`, quien no tenga autenticador lo configura al iniciar sesión. `Login` devuelve `totp_enrollment_token`, que dura 10 minutos y solo permite `EnableTOTP` y `VerifyTOTP`. Hasta que esa persona se dé de alta, cualquiera que tenga su contraseña puede hacerlo en su lugar: pide a todos que se den de alta antes de activar la política.
- `mandatory_2fa` todavía no tiene pantalla ni RPC: se activa en la base de datos. Solo afecta al login con contraseña, no al SSO.
- La auditoría registra `user.totp_enabled` y `user.totp_replaced`.

Secrets are AES-GCM encrypted with `NORIX_BUILD_SECRETS_KEY` (64 hex chars). The control plane **fails closed** at startup if the key is missing. Local/dev plaintext (`dev-nonce`) is only allowed when `NORIX_ALLOW_INSECURE_DEV_SECRETS=1` is set explicitly.

## OIDC SSO

HTTP endpoints on the control plane:

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/auth/oidc/providers` | Public list of enabled OIDC providers `{id,name}` |
| GET | `/auth/oidc/start?provider_id=` | Redirect to IdP |
| GET | `/auth/oidc/callback` | Code exchange → session → redirect to web |

### Environment

```bash
# Control plane public URL (used as OIDC redirect base)
NORIX_PUBLIC_URL=http://127.0.0.1:8080

# Where the browser lands after SSO (Vite or embedded UI)
NORIX_WEB_ORIGIN=http://127.0.0.1:5173

# Optional: encrypt TOTP secrets (recommended outside local-only use)
# NORIX_BUILD_SECRETS_KEY=$(openssl rand -hex 32)
```

Redirect URI to register at the IdP:

`http://127.0.0.1:8080/auth/oidc/callback`

### Configure a provider in Norix

Teams → SSO: set issuer URL, client id, client secret → **Save OIDC provider**.

Login page shows **Sign in with \<name\>** for each enabled OIDC provider.

### Local test with Dex

Minimal Dex static client (issuer `http://127.0.0.1:5556/dex`):

```yaml
issuer: http://127.0.0.1:5556/dex
storage:
  type: memory
web:
  http: 0.0.0.0:5556
staticClients:
  - id: norix-local
    redirectURIs:
      - 'http://127.0.0.1:8080/auth/oidc/callback'
    name: Norix
    secret: norix-oidc-secret
enablePasswordDB: true
staticPasswords:
  - email: "admin@example.com"
    # bcrypt hash of "password"
    hash: "$2a$10$2b2cU8CPhOTaGrs1HRQuAueS7JTT5ZHsHSzYiFPm1leZck7Mc8T4W"
    username: "admin"
    userID: "08a8684b-db88-4b37-9b03-b8ac5c6a7a1d"
```

In Norix Teams SSO form:

- Issuer: `http://127.0.0.1:5556/dex`
- Client ID: `norix-local`
- Client secret: `norix-oidc-secret`

Then open the login page → **Sign in with …** → Dex → lands on `/login?sso_token=…` and the session is stored.

## SAML SSO (#55)

HTTP endpoints:

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/auth/saml/providers` | Public list of enabled SAML providers `{id,name,kind}` |
| GET | `/auth/saml/start?provider_id=` | Redirect (or POST form) to IdP |
| POST | `/auth/saml/acs?provider_id=` | Assertion Consumer Service → session → web UI |
| GET | `/auth/saml/metadata?provider_id=` | SP metadata XML to register at the IdP |

### Configure

Teams → SSO → **SAML**: paste IdP metadata XML and/or set an IdP metadata URL → **Save SAML provider**.

- Metadata URL fetch uses the same SSRF denylist as webhooks (`NORIX_GIT_SSRF_ALLOWLIST` for private IdPs such as Keycloak on loopback).
- After save, `issuer_url` becomes the IdP `entityID`; SP ACS/EntityID are derived from `NORIX_PUBLIC_URL`.

Register at the IdP:

- **ACS URL:** `{NORIX_PUBLIC_URL}/auth/saml/acs?provider_id=<id>`
- **SP Entity ID / metadata:** `{NORIX_PUBLIC_URL}/auth/saml/metadata?provider_id=<id>`

### SP signing certificate

```bash
# Production: persistent PEM (RSA)
# NORIX_SAML_SP_KEY_PEM="$(cat sp-key.pem)"
# NORIX_SAML_SP_CERT_PEM="$(cat sp-cert.pem)"
```

If unset, the control plane generates an ephemeral RSA keypair in memory (OK for local smoke; IdP trust breaks on CP restart).

### Tested metadata shapes

Unit tests import two fixtures:

1. **TestShib**-style IdP metadata (`testdata/testshib_idp_metadata.xml`)
2. **Keycloak**-shaped realm metadata (`testdata/keycloak_idp_metadata.xml`)

Live login: Keycloak SAML client + a second IdP (e.g. [mocksaml.com](https://mocksaml.com) or Azure AD) using paste/import of their metadata XML, then Sign in with SSO on the login page (same `sso_token` handoff as OIDC).
