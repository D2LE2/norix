# Entrar en una nube sin claves guardadas

> **Beta.** En el panel, la CLI y la API.

Una app que usa AWS o Google Cloud suele tener una clave en sus variables. La clave no caduca, y quien la copie puede usarla desde cualquier sitio. En su lugar, Norix puede dar a cada app o [sandbox](./sandboxes.md) un **token que dice quién es**, firmado por Norix. La nube lo comprueba y da a la app credenciales que caducan en una hora.

Es la misma idea que en GitHub Actions: OpenID Connect.

## Qué necesitas

- El panel tiene una dirección pública con `https`, en `NORIX_PUBLIC_URL`. **La nube lee allí las claves públicas de Norix**, así que tiene que llegar a `https://PANEL/oidc/…` desde internet. Esa página solo tiene claves públicas.
- Los agents están actualizados, y tienen Docker.

## Activarla

En el panel, los propietarios y administradores abren la app, y en **Ajustes → Entrar en la nube sin claves** pulsan **Activar**. Elige AWS, Google Cloud, Vault u otro: la página enseña los pasos de esa nube, con cada texto listo para copiar, y al final lo activa y despliega la app. Las secciones de abajo explican los mismos pasos.

Con la CLI:

```bash
norix identity on --workload-id APP_ID --audience sts.amazonaws.com
```

Responde con lo que la nube necesita:

```text
issuer    https://panel.example.com/oidc/ORGANIZATION_ID
subject   org/ORGANIZATION_ID/project/PROJECT_ID/environment/production/app/APP_ID
audience  sts.amazonaws.com
```

Despliega la app otra vez. En su contenedor, `/var/run/norix/identity/token` tiene el token, y la variable `NORIX_IDENTITY_TOKEN_FILE` dice dónde está. El token vale 30 minutos, y Norix cambia el fichero cada 10. **Lee el fichero cada vez**, y no guardes lo que tenía: los SDK de las nubes ya lo hacen.

Para un sandbox: `norix sandbox create --identity sts.amazonaws.com …`, y permítele llegar a la nube (`--allow sts.eu-west-1.amazonaws.com:443`). Su sujeto es `org/…/project/…/sandbox/SANDBOX_ID`.

## AWS

1. En IAM, añade un *proveedor de identidad* de tipo OpenID Connect. La URL es el `issuer`, y la audiencia es `sts.amazonaws.com`.
2. Crea un rol que confíe en él. **Comprueba siempre `sub`**: sin eso, cualquier app de tu organización podría usar el rol.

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

   Para todas las apps de un proyecto, usa `StringLike` con `org/ORGANIZATION_ID/project/PROJECT_ID/*`.

3. Da a la app dos variables, y nada más. Los SDK y el comando `aws` hacen el resto:

   ```text
   AWS_ROLE_ARN = arn:aws:iam::ACCOUNT:role/my-app
   AWS_WEB_IDENTITY_TOKEN_FILE = /var/run/norix/identity/token
   ```

## Google Cloud

1. Crea un *workload identity pool* con un proveedor de tipo OpenID Connect. El emisor es el `issuer`, y asigna `google.subject` a `assertion.app_id` (el sujeto completo pasa de los 127 caracteres que permite Google).
2. La audiencia de la app es la del proveedor: `//iam.googleapis.com/projects/NUMBER/locations/global/workloadIdentityPools/POOL/providers/PROVIDER`.
3. Permite a `principal://iam.googleapis.com/projects/NUMBER/locations/global/workloadIdentityPools/POOL/subject/APP_ID` usar tu cuenta de servicio, y crea el fichero de configuración:

   ```bash
   gcloud iam workload-identity-pools create-cred-config \
     projects/NUMBER/locations/global/workloadIdentityPools/POOL/providers/PROVIDER \
     --service-account=my-app@PROJECT.iam.gserviceaccount.com \
     --credential-source-file=/var/run/norix/identity/token --output-file=google.json
   ```

   El fichero no tiene secretos: ponlo en la imagen de tu app, y su ruta en `GOOGLE_APPLICATION_CREDENTIALS`.

## Vault

Una app entra en Vault con el método `jwt` y el mismo token. Norix también puede usar su propio token, en lugar de un AppRole, para leer [los secretos de tus apps](./external-secrets.md): su sujeto es `org/ORGANIZATION_ID/secret-store/NOMBRE`.

```bash
vault auth enable jwt
vault write auth/jwt/config oidc_discovery_url="https://panel.example.com/oidc/ORGANIZATION_ID"
vault write auth/jwt/role/norix role_type=jwt user_claim=sub bound_audiences=vault \
  bound_subject="org/ORGANIZATION_ID/secret-store/vault" token_policies=norix
norix secrets vault --address https://vault.example.com:8200 --jwt-role norix
```

Activa antes la identidad de una app: hasta entonces, Norix no tiene claves y la dirección no existe.

## Qué dice el token

| | |
|---|---|
| `iss`, `sub`, `aud` | El emisor, el sujeto y la audiencia de arriba |
| `organization_id`, `project_id`, `app_id` o `sandbox_id` | Los mismos identificadores que en el sujeto |
| `project_name`, `environment`, `app_name` o `sandbox_name` | Para una persona. **No escribas reglas con los nombres**: alguien puede borrar una app y crear otra con el mismo nombre |

## Lo que hay que saber

- Quien pueda ejecutar un comando en la app puede leer su token y usarlo durante 30 minutos, desde cualquier sitio.
- Un token no se puede retirar. Después de borrar una app o un sandbox, o de quitarle la identidad, su último token vale 30 minutos como mucho. Norix no le da más.
- Cada organización del panel tiene su propia dirección y sus propias claves, así que un token de una no vale para otra.
- Un nodo solo recibe los tokens de lo que ejecuta.
- Si el panel está caído más de 20 minutos, los tokens caducan, y las apps no pueden pedir credenciales nuevas a la nube hasta que vuelva. Las que tienen siguen valiendo.
- Norix cambia sus claves cada 90 días, y publica cada una un día antes de usarla. Si crees que alguien tiene una, un propietario puede cambiarlas ahora en **Equipo y acceso → Identidad de las apps**, o con `norix identity rotate --yes`.

Los tokens se prueban en CI con un Vault de verdad. Los pasos de AWS y Google Cloud están escritos a partir de su documentación, y **nadie los ha probado todavía con una cuenta real**.

Con la API: `WorkloadService.GetWorkloadIdentity`, `SetWorkloadIdentity` y `RotateIdentityKeys`.
