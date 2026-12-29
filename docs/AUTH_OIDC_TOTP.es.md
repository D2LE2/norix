# Inicio de sesión: TOTP y OIDC

**English:** [`AUTH_OIDC_TOTP.md`](./AUTH_OIDC_TOTP.md)

## TOTP (segundo factor con autenticador)

1. Inicia sesión y abre **Equipo y acceso → SSO y doble factor → Activar TOTP**.
2. Escanea o copia el secreto en una app de autenticación.
3. Escribe un código actual de 6 dígitos y pulsa **Verificar**. Desde ese momento, el segundo factor está activo.
4. La próxima vez, después del correo y la contraseña, el panel pide el código.

Cuándo se exige:

- La persona tiene TOTP activo → `Login` pide `totp_code`.
- La organización tiene `mandatory_2fa = true` → lo mismo. Quien no tenga autenticador lo configura al iniciar sesión: `Login` devuelve `totp_enrollment_token` en lugar de una sesión. Dura 10 minutos y solo permite `EnableTOTP` y `VerifyTOTP`. Hasta que esa persona se dé de alta, cualquiera que tenga su contraseña puede hacerlo en su lugar: pide a todo el mundo que se dé de alta antes de activar la política.
- `mandatory_2fa` todavía no tiene pantalla ni RPC: `UPDATE organizations SET mandatory_2fa = TRUE WHERE id = '…';`. Afecta al login con contraseña, no al SSO.

Para cambiar de autenticador: escribe un código del actual en **Código TOTP**, pulsa **Activar TOTP**, añade el secreto nuevo y pulsa **Verificar**. El actual sigue valiendo hasta que verificas el nuevo. La auditoría registra `user.totp_enabled` y `user.totp_replaced`.

Los secretos se cifran con AES-GCM y `NORIX_BUILD_SECRETS_KEY` (64 caracteres hexadecimales). Sin esa clave, el control plane **no arranca**. Guardarlos sin cifrar (`dev-nonce`) solo es posible en local, con `NORIX_ALLOW_INSECURE_DEV_SECRETS=1`.

## SSO con OIDC

Rutas HTTP del control plane:

| Método | Ruta | Para qué |
|--------|------|---------|
| GET | `/auth/oidc/providers` | Lista pública de proveedores OIDC activos `{id,name}` |
| GET | `/auth/oidc/start?provider_id=` | Redirige al proveedor de identidad (IdP) |
| GET | `/auth/oidc/callback` | Cambia el código por una sesión y vuelve al panel |

### Variables de entorno

```bash
# URL pública del control plane (base de la redirección OIDC)
NORIX_PUBLIC_URL=http://127.0.0.1:8080

# Adónde vuelve el navegador después del SSO (Vite o el panel embebido)
NORIX_WEB_ORIGIN=http://127.0.0.1:5173

# Opcional: cifra los secretos TOTP (recomendado fuera de un uso local)
# NORIX_BUILD_SECRETS_KEY=$(openssl rand -hex 32)
```

URI de redirección que hay que registrar en el IdP:

`http://127.0.0.1:8080/auth/oidc/callback`

### Configurar un proveedor en Norix

Equipo y acceso → SSO y doble factor: escribe la URL del issuer, el client ID y el client secret → **Guardar proveedor OIDC**.

La página de inicio muestra **Entrar con \<nombre\>** por cada proveedor OIDC activo.

### Qué cuenta se abre

Norix busca la cuenta por el `email` del ID token, así que el proveedor debe responder de ese correo.

| El ID token tiene | Resultado |
|---|---|
| `email` y `email_verified: true` | Entra |
| `email` y `email_verified: false` | Se rechaza. Verifica el correo en el proveedor, o pide a quien lo administra que lo marque como verificado |
| `email` sin `email_verified` | Entra: algunos proveedores de empresa nunca lo envían. Usa uno así solo si las personas no pueden elegir allí su propio correo |
| Sin `email` | Se rechaza, aunque `preferred_username` parezca un correo. Añade el claim `email` en el proveedor |

### Prueba local con Dex

Cliente estático mínimo de Dex (issuer `http://127.0.0.1:5556/dex`):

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
    # hash bcrypt de "password"
    hash: "$2a$10$2b2cU8CPhOTaGrs1HRQuAueS7JTT5ZHsHSzYiFPm1leZck7Mc8T4W"
    username: "admin"
    userID: "08a8684b-db88-4b37-9b03-b8ac5c6a7a1d"
```

En el formulario de SSO de Norix:

- URL del issuer: `http://127.0.0.1:5556/dex`
- Client ID: `norix-local`
- Client secret: `norix-oidc-secret`

Después abre la página de inicio → **Entrar con …** → Dex → vuelve a `/login#sso_token=…&browser=…` y la sesión queda guardada. El token va después de `#`, así que ningún proxy lo escribe en su registro, y solo sirve en la pestaña que empezó: `browser` es un número que el panel eligió allí (#678).

## SSO con SAML (#55)

También se puede empezar desde el portal del proveedor de identidad: el panel le pregunta otra vez, y la persona no nota nada.

El proveedor tiene que enviar el correo en un atributo (`email` o `mail`), o un `NameID` con el formato `emailAddress`. Norix no toma otro `NameID` como correo, aunque lo parezca (#678).

Rutas HTTP:

| Método | Ruta | Para qué |
|--------|------|---------|
| GET | `/auth/saml/providers` | Lista pública de proveedores SAML activos `{id,name,kind}` |
| GET | `/auth/saml/start?provider_id=` | Redirige al IdP (o envía un formulario POST) |
| POST | `/auth/saml/acs?provider_id=` | Recibe la respuesta del IdP → sesión → panel |
| GET | `/auth/saml/metadata?provider_id=` | XML con los metadatos de Norix, para registrarlo en el IdP |

### Configurarlo

Equipo y acceso → SSO y doble factor → **SAML**: pega el XML de metadatos del IdP o escribe su URL → **Guardar proveedor SAML**.

- La URL de metadatos pasa por la misma lista de direcciones prohibidas que los webhooks. Para un IdP privado, como Keycloak en loopback, usa `NORIX_GIT_SSRF_ALLOWLIST`.
- Al guardar, `issuer_url` pasa a ser el `entityID` del IdP. La dirección ACS y el EntityID de Norix salen de `NORIX_PUBLIC_URL`.

Registra en el IdP:

- **URL ACS:** `{NORIX_PUBLIC_URL}/auth/saml/acs?provider_id=<id>`
- **Entity ID / metadatos de Norix:** `{NORIX_PUBLIC_URL}/auth/saml/metadata?provider_id=<id>`

### Certificado de firma de Norix

```bash
# Producción: PEM persistente (RSA)
# NORIX_SAML_SP_KEY_PEM="$(cat sp-key.pem)"
# NORIX_SAML_SP_CERT_PEM="$(cat sp-cert.pem)"
```

Si no lo defines, el control plane crea un par de claves RSA en memoria. Sirve para una prueba local, pero la confianza con el IdP se rompe cada vez que reinicias el control plane.

### Qué prueba la CI

La entrada completa con un proveedor simulado, con OIDC y con SAML: la cuenta que crea, una respuesta firmada con otra clave, la misma respuesta dos veces y un proveedor desactivado (`control-plane/internal/api/sso_test.go`). El secreto del cliente y el certificado nunca aparecen en una respuesta de la API.

### Formatos de metadatos probados

Las pruebas unitarias importan dos ejemplos:

1. Metadatos de IdP de tipo **TestShib** (`testdata/testshib_idp_metadata.xml`)
2. Metadatos de realm de tipo **Keycloak** (`testdata/keycloak_idp_metadata.xml`)

Para probar un login real: un cliente SAML de Keycloak y un segundo IdP (por ejemplo [mocksaml.com](https://mocksaml.com) o Azure AD). Importa su XML de metadatos y entra con SSO desde la página de inicio. El último paso (`sso_token`) es el mismo que con OIDC.
