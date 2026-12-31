# Secretos de Vault o AWS

> **Beta.** En el panel, la CLI y la API.

Norix puede guardar los secretos de tus apps, cifrados. Si tu equipo ya los tiene en otro sitio, una variable puede decir **dónde está el secreto**, y Norix lo lee al desplegar la app:

```text
DATABASE_URL = postgres://app:${secret:vault:kv/app#DB_PASSWORD}@db:5432/app
```

El valor va al contenedor y a ningún otro sitio: no está en la base de datos de Norix, ni en los logs, la auditoría o la API.

| Almacén | Referencia | Cómo entra Norix |
|---|---|---|
| HashiCorp Vault, u OpenBao | `${secret:vault:MOTOR/RUTA#CLAVE}` | Con un AppRole, o [con la identidad de Norix](./workload-identity.md#vault), para no guardar ninguna clave. El motor es KV versión 2 |
| AWS Secrets Manager | `${secret:aws:NOMBRE#CLAVE}`, o sin `#CLAVE` para todo su texto | Con una clave de acceso |

`vault` y `aws` son los nombres de los almacenes: puedes tener varios, con otros nombres.

## Conectar Vault

1. En Vault, crea una política que solo lea lo que tus apps necesitan, y un AppRole que la tenga:

   ```bash
   echo 'path "kv/data/app/*" { capabilities = ["read"] }' | vault policy write norix -
   vault auth enable approle
   vault write auth/approle/role/norix token_policies=norix token_ttl=1h
   vault read -field=role_id auth/approle/role/norix/role-id
   vault write -f -field=secret_id auth/approle/role/norix/secret-id > secret-id.txt
   ```

2. En Norix, como propietario o administrador, abre **Equipo y acceso → Secretos de fuera → Conectar un almacén**. Solo se guarda si Vault responde. Con la CLI:

   ```bash
   norix secrets vault --address https://vault.example.com:8200 --role-id ROLE_ID --secret-id @secret-id.txt
   norix secrets check vault kv/app/web --key DB_PASSWORD
   ```

3. En las **Variables** de la app, pulsa **Añadir**, elige **De un secreto de fuera**, y escribe la ruta y la clave. Guarda y despliega. También puedes escribir tú la referencia, en una variable de la app o en una compartida: dentro de un texto más largo, por ejemplo.

## Conectar AWS Secrets Manager

Crea una clave de acceso que solo pueda hacer `secretsmanager:GetSecretValue` sobre los secretos de tus apps. Después conéctala en **Secretos de fuera**, o con la CLI:

```bash
norix secrets aws --region eu-west-1 --access-key-id AKIA… --secret-access-key @aws-key.txt
norix secrets check aws prod/db --key password
```

## Cuando cambia un secreto

Una app recibe sus secretos **cuando se despliega**. Después de cambiar uno, despliégala otra vez, o todas las apps que usan un almacén: **Volver a desplegarlas**, en la página del almacén, o

```bash
norix secrets redeploy vault
```

## Si el almacén no responde

- La página del almacén lo dice, y **Probar** le pregunta otra vez. Norix no envía ningún aviso: solo mira cuando abres la página, o cuando despliega.
- El despliegue de una app que lo necesita **falla y dice por qué**. Nunca arranca con una variable vacía ni con el texto de la referencia.
- Lo que está en marcha sigue, y las apps que no usan el almacén no lo notan.
- Norix guarda los valores solo en la memoria del panel. Si el panel arranca de nuevo y el almacén está caído, una app que tiene que arrancar en otro nodo espera hasta que vuelva.

| Error | Qué significa |
|---|---|
| `SECRET_NOT_FOUND` | El secreto, o esa clave, no existe |
| `SECRET_DENIED` | Las credenciales no son correctas, o su política no llega hasta ahí. Vault también dice esto de una ruta que no existe |
| `SECRET_STORE_DOWN` | No responde, o su dirección no se puede usar |
| `SECRET_TOO_LARGE` | El valor tiene más de 64 KB. Una app puede tener 100 secretos distintos, y 1 MB en una variable |

## Quién puede usar un almacén

- Solo los propietarios y administradores conectan un almacén y cambian variables. **Quien puede cambiar las variables de una app puede leer cualquier secreto al que llegue el almacén**, ejecutando un programa que lo escriba. Dale al almacén solo lo que tus apps necesitan.
- Todas las personas de la organización ven **qué** secreto usa una variable, con su ruta y su clave, y nunca su valor.
- `--project` limita un almacén a las apps de un proyecto.
- La dirección necesita `https`, y no puede estar en una red privada. Si tu Vault está en una, quien lleva el panel añade su nombre a `NORIX_GIT_SSRF_ALLOWLIST` en los ajustes del panel. Es la misma lista que para los repositorios y los webhooks.
- Las credenciales de un almacén se guardan cifradas, y no se vuelven a enseñar. Si cambias su dirección, escríbelas otra vez.

## Dónde funcionan las referencias

| Sitio | |
|---|---|
| Variables de una app, y las compartidas | Sí |
| [Tareas programadas](./cron-jobs.md) | Sí |
| Secretos de un [sandbox](./sandboxes.md) (`--secret`) | Sí. Norix los lee una vez, y los guarda cifrados hasta que el sandbox termina |
| Variables normales de un sandbox | No: se guardan en claro |
| [Apps de Compose](./compose-stacks.md) y compilaciones | Todavía no |

Con la API: `TeamService.ListSecretStores`, `SaveSecretStore`, `CheckSecretStore`, `RedeploySecretStoreApps` y `DeleteSecretStore`.
