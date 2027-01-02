# Preguntar antes a una persona

**English:** [../sandbox-approvals.md](../sandbox-approvals.md)

Algunas cosas que hace un agente en un [sandbox](./sandboxes.md) deberían esperarte: llegar a un sitio nuevo, usar una clave, ejecutar cierto comando. Con estas reglas, **se para ahí hasta que una persona dice que sí**. Quien no contesta en 10 minutos dice que no, y un panel que no responde también. **Beta**: está probado en la CI, y todavía no con un agente de verdad.

Está apagado hasta que un propietario escribe una regla. Por ahora está en la CLI y en la API; su página del panel llega después.

## Escribir las reglas

Solo un propietario, como las demás [reglas de la organización](./sandboxes.md#reglas-de-la-organización):

```bash
norix sandbox policy set \
  --hold-address "*.example.com:443" \
  --hold-credential api.stripe.com \
  --hold-command "git push" --hold-command "rm -rf *"
```

`policy set` escribe todas las reglas otra vez, así que añade las que tenías. `--project` es para un solo proyecto.

| Regla | Qué espera | Cómo espera |
|---|---|---|
| `--hold-address` | Un nombre al que el sandbox no llega, cuando un programa lo busca | La conexión no recibe respuesta. Después de un sí, sigue |
| `--hold-credential` | Una llamada con una [clave que pone el nodo](./sandboxes.md#claves-que-el-sandbox-nunca-tiene) | La llamada. La clave no sale |
| `--hold-command` | Un comando que alguien ejecuta con la CLI, la API, un SDK o un asistente | El comando. No ha empezado nada |

## Contestar

```bash
norix sandbox hold ls                       # lo que espera ahora; con --all, también lo contestado
norix sandbox hold approve <id>             # durante una hora; --minutes 1440 es lo máximo
norix sandbox hold deny <id>
```

- Contestan los propietarios y los administradores. Cada pregunta y cada respuesta queda en la [auditoría](./audit-export.md), con quién fue.
- Un sí a una dirección vale solo para ese nombre, en ese sandbox y en el puerto de la regla. Un sí a una clave, para esa clave en ese sandbox.
- **Un sí a un comando vale una vez**, y solo para el mismo comando con la misma carpeta, variables y entrada.
- **Un comando no se puede aceptar con un token de acceso**, porque podría ser el mismo que lo pidió: tiene que entrar un propietario o un administrador. Un asistente no puede contestar nada.
- Un token de acceso tampoco puede quitar una de estas reglas: solo añadir más. Un propietario que entró en el panel sí.
- Los miembros ven que algo espera, y de un comando solo qué programa es: el resto puede tener una contraseña.
- Después de un no, la misma pregunta es un no durante 10 minutos, sin volver a preguntar.
- Como mucho pueden esperar 20 preguntas de un sandbox.

El panel todavía no tiene una página para esto. Mientras tanto, entra desde la terminal, como hace el panel. Con 2FA, añade `totpCode` con el código:

```bash
read -r EMAIL; read -rs PASSWORD      # escribe tu email, Intro, tu contraseña, Intro
export NORIX_TOKEN=$(EMAIL="$EMAIL" PASSWORD="$PASSWORD" jq -n '{email: env.EMAIL, password: env.PASSWORD}' |
  curl -fsS "$NORIX_API/api/v1.AuthService/Login" -H 'Content-Type: application/json' -d @- | jq -r .token)
norix sandbox hold approve <id>
unset NORIX_TOKEN PASSWORD
```

Para enterarte, elige **Un sandbox espera a una persona** en [Avisos](./ops.md#avisos). El mensaje dice lo que quiere. De un comando solo dice la regla, porque puede llevar una contraseña.

## Qué ve el programa

| Qué | Por qué |
|---|---|
| La conexión tarda, y después sigue | Alguien dijo que sí |
| La conexión falla | Alguien dijo que no, o nadie contestó. La mayoría de programas deja de esperar a los dos minutos: con un sí posterior, funciona el siguiente intento |
| `403 … APPROVAL_DENIED` o `APPROVAL_EXPIRED` | Lo mismo, con una clave |
| El comando termina con `APPROVAL_DENIED` o `APPROVAL_EXPIRED` | Lo mismo, con un comando |

## Qué no hace

- **`--hold-command` es un recordatorio, y no un muro.** Mira el texto del comando que llega por la API. No ve lo que un programa ejecuta dentro, ni lo que una persona escribe en una terminal, y lo mismo se puede escribir de muchas formas. Lo que de verdad impide algo es no darlo: ni dirección, ni clave, ni volumen.
- `--hold-address` es para un sandbox que solo llega a algunas direcciones, que es lo normal. Con todo internet abierto no hay nada que preguntar, y con `deny` siempre es un no. Solo nombres: una dirección en números sigue cerrada.
- Internet se abre por dirección. Si dos sitios comparten una, un sí al primero abre también el segundo, igual que con [`--allow`](./sandboxes.md#internet).
- Lo que está en `--secret` está dentro del sandbox, así que nadie puede retenerlo. Usa `--credential`.
- Los agentes de los nodos tienen que estar al día. Uno anterior no recibe las claves que esperan.
