# Sandboxes

> **Beta.** Un sandbox ejecuta comandos separados del resto. Cuánto los separa depende del nodo: [qué protege cada aislamiento](#aislamiento).

Un sandbox es un ordenador pequeño que vive un rato: lo creas, ejecutas comandos, lees y escribes archivos, abres una terminal o un puerto, y termina solo. Sirve para el código de un asistente, una prueba o algo que no quieres en tu servidor.

## Empezar

Necesitas un nodo con Docker cuyo agent se ejecute como un servicio del servidor ([conectar un nodo](./nodes-agents.md)). Para código en el que no confías, dale también una de estas dos cosas, en una copia del repositorio en el nodo:

```bash
ls /dev/kvm && sudo ./scripts/microvm/fetch.sh   # micro-VM, lo más fuerte: solo si el servidor tiene KVM
sudo ./scripts/install-gvisor.sh                 # gVisor: en cualquier servidor
sudo systemctl restart norix-agent               # el agent las prueba antes de ofrecerlas
```

En el panel, los propietarios y administradores abren **Sandboxes** y pulsan **Nuevo sandbox**:

1. Elige si es para ejecutar código o para [un agente de programación](#agentes-de-programación), con qué empieza, a qué puede salir en internet y cuándo se borra. Encima del botón, Norix dice en qué nodo estará y con qué aislamiento.
2. Su página se abre en la **terminal**. Si recargas la página, vuelve la misma terminal.
3. **Archivos** sube, descarga y borra, mientras el sandbox está en marcha. **Internet** y **Puertos** cambian a qué llega y quién llega a él. El botón de arriba lo para y lo arranca, le da más tiempo o lo borra.

Con la CLI:

```bash
# Crear, ejecutar y destruir. El código de salida es el del comando.
norix sandbox run --project <project-id> -- echo hello

# Uno que se queda
norix sandbox create --project <project-id> --name lab --ttl 1800 --template python
norix sandbox exec --id lab -- python -c 'print(1+1)'
norix sandbox shell --id lab
norix sandbox cp data.csv lab:/root/
norix sandbox kill --id lab
```

`--template` es con qué empieza: `blank` (Alpine), `python`, `node` o `go`.

## Aislamiento

| Nivel | Qué hay entre el código y tu servidor | Para código en el que no confías |
|---|---|---|
| `gvisor` | Un kernel propio, escrito en Go. El del servidor recibe muy pocas llamadas | Sí, con los [límites de abajo](#lo-que-no-protege) |
| `container` | El kernel del servidor, con menos permisos y el filtro de Docker | No |
| `microvm` (beta) | Una máquina virtual: un Linux solo para ese sandbox y, alrededor, un hipervisor sin permisos | Sí, lo mejor |

Lo pides al crear el sandbox. En el panel, en **Más opciones**: el más fuerte que haya, solo en una micro-VM, o micro-VM o gVisor. La página de cada nodo dice cuáles tiene. En la CLI y la API, con `isolation`:

| Valor | Recibes |
|---|---|
| `best-available` (por defecto) | Una micro-VM si un nodo puede arrancarla; si no, gVisor; y si no, un contenedor. Si los nodos con lo mejor están llenos recibes un error, y no algo más débil. En un panel [para otras personas](./hosted-mode.md), nunca un contenedor |
| `require-gvisor` | gVisor, o un error que dice qué falta |
| `require-microvm` | Una micro-VM, o un error que dice qué falta |
| `allow-container` | Lo mejor que tenga sitio, también un contenedor. También en un panel para otras personas |

Norix nunca lo baja sin decirlo. El sandbox indica cuál tiene en `tier`, y uno que empezó con un nivel nunca vuelve a arrancar con otro.

En todos los niveles: nada del servidor dentro (ni carpetas, ni dispositivos, ni el socket de Docker), ningún poder de root más allá de los normales para archivos y usuarios, y límites de memoria, procesadores, procesos, disco y tiempo.

### Micro-VM

El nodo necesita `/dev/kvm`, systemd y `nftables`. Muchos servidores alquilados no tienen KVM: para ellos está gVisor. En la CI un sandbox está listo en un cuarto de segundo, y gasta la memoria que usan sus programas, hasta su límite, más unos 70 MB de su propio Linux.

Lo que cambia respecto a un contenedor:

- El disco tiene su tamaño (`disk_mb`). Cuando se llena, los programas reciben un error y el sandbox sigue.
- Cuando se acaba su memoria, su Linux termina el programa que más usa, y el sandbox sigue.
- Lo que corre [en segundo plano](#programas-en-segundo-plano), o en una terminal con nombre, sigue también cuando el agent del nodo arranca de nuevo, como en una actualización.
- Dentro no hay IPv6 ni módulos del kernel.

Si el nodo tiene el hipervisor y no ofrece micro-VM, el registro del agent dice por qué: `journalctl -u norix-agent | grep hypervisor`. También lo dice `norix nodes list`, en `sandboxProblem`.

Con Linux 6.2 o posterior, como en Ubuntu 24.04, el hipervisor arranca además con [Landlock](https://docs.kernel.org/userspace-api/landlock.html): aunque alguien lo controle, solo abre los archivos de su micro-VM. Con uno anterior las micro-VM funcionan sin esa capa, y `sandboxProblem` lo dice.

### Lo que no protege

Los detalles, con la prueba de cada uno: [modelo de amenazas](../../threat-model-sandboxes.es.md).

- gVisor hace una fuga mucho más difícil, no imposible. Para código de personas que quieren atacarte, usa nodos solo para sandboxes, sin nada más que importe.
- El tiempo del procesador se comparte: un sandbox puede medir si el servidor está ocupado.
- Lo que un sandbox puede alcanzar, también lo puede enviar. Si le das un secreto y una dirección, su código puede enviar el secreto allí.
- Quien administra el panel, o controla el nodo, puede leer lo que hay en sus sandboxes.

## La vida de un sandbox

```mermaid
stateDiagram-v2
    [*] --> creating
    creating --> running
    running --> stopping: parar, o nadie lo usa
    running --> pausing: pausar
    pausing --> paused
    paused --> creating: arrancar
    stopping --> stopped
    stopped --> creating: arrancar
    creating --> failed
    running --> failed: demasiado disco o memoria
    failed --> creating: arrancar
    running --> expired: se acaba su tiempo
    stopped --> expired
    expired --> [*]
    running --> deleted: destruir
    stopped --> deleted
    deleted --> [*]
```

- **Parado** (`stopped`): sus archivos se quedan y sus programas terminan. No usa memoria del nodo, solo disco.
- **Pausado** (solo en una micro-VM): sus programas están donde estaban y no usan memoria del nodo, solo disco. [Pausar](#pausar).
- **Caducado o borrado** (`expired`, `deleted`): sus archivos ya no existen y su nombre queda libre.
- `ttl_seconds` cuenta desde que se crea, también mientras está parado. `ExtendSandbox` le da más tiempo, como mucho 7 días desde ahora.
- `idle_timeout_seconds` lo para cuando nadie ha ejecutado un comando, movido un archivo, abierto una terminal o visitado un puerto durante ese tiempo.
- Cuando el panel o el agent arrancan de nuevo, los sandboxes siguen. Si el nodo pierde el panel, siguen en marcha y cada uno termina igualmente a su hora.
- Un sandbox no puede pasar a otro nodo. **Al vaciar un nodo**, sus sandboxes se quedan hasta que acaba su tiempo, y Norix dice cuáles son. Para no esperar, `norix nodes drain <nodo> --destroy-sandboxes` los destruye con sus archivos (`destroy_sandboxes` en la API).

### Cuando algo falla

| Qué | Qué pasa |
|---|---|
| El agent del nodo arranca de nuevo | Los sandboxes siguen, y él los encuentra. En una micro-VM siguen también los programas en segundo plano y las terminales con nombre |
| El servidor del nodo arranca de nuevo | Sus sandboxes arrancan otra vez con sus archivos. Sus programas, no. Si se fue la luz, puede perderse lo escrito en los últimos segundos, como en cualquier ordenador |
| Una micro-VM se para sola | Arranca otra vez con sus archivos, y su actividad dice por qué. Sus programas no. Hasta entonces, un comando espera o dice que no responde |
| El panel arranca de nuevo | En los sandboxes no cambia nada |
| El nodo no responde | El sandbox lo dice, y puede seguir vivo allí. Cuando el nodo vuelve, sigue |
| El nodo no vuelve | Sus sandboxes terminan a su hora. Si prefieres que empiecen de nuevo en otro nodo, **sin sus archivos**, pon `NORIX_SANDBOX_NODE_LOSS_MINUTES` en el panel. Solo se mueven a un nodo con el mismo aislamiento, los que tienen volúmenes o un agente de programación esperan a su nodo. Uno que salió de una copia o de una plantilla empieza otra vez desde ella, cuando otro nodo la tiene. El nodo viejo elimina su copia cuando vuelve |

## Internet

Un sandbox nuevo no alcanza **nada**: ni internet, ni tus redes, ni el nodo, ni otros sandboxes. Abres lo que necesita, al crearlo o después, con `egress_mode` y `egress_allow`:

| `egress_mode` | Alcanza |
|---|---|
| `restricted` (por defecto) | Solo lo que hay en `egress_allow`. Vacío: nada |
| `open` | Todo internet |
| `deny` | Nada |

En `egress_allow`: `example.com`, `*.example.com` (los nombres por debajo, no él mismo), `203.0.113.7` o `203.0.113.0/24`, y cualquiera de ellos con un puerto, `example.com:443`.

Algunas direcciones van juntas y tienen un nombre: `--allow @python` abre las de PyPI. Hay `@python`, `@node`, `@go`, `@rust`, `@alpine`, `@debian`, `@ubuntu` y `@github`.

- `norix sandbox egress --id lab --allow example.com:443` lo cambia al momento, sin parar nada. Una conexión que ya no se permite termina.
- Las reglas están en el nodo, fuera del sandbox: sus programas no pueden cambiarlas, hagan lo que hagan dentro.
- Su único DNS es el de Norix, que no responde a los nombres no permitidos. Así tampoco se pueden sacar datos escondidos en nombres.
- Un nombre abre las direcciones que tiene. Donde muchos sitios comparten una dirección (una CDN), los demás de esa dirección también quedan abiertos.
- **Las redes privadas están siempre cerradas**, también con `open`, y también cuando un nombre público apunta a ellas. La única excepción es una dirección con su puerto, como un modelo en tu oficina: `192.168.1.20:11434`. No se pueden abrir las direcciones del nodo ni los datos de la nube (`169.254.169.254`). Si añades la dirección y el puerto del panel, sigue cerrado.

Si el agent no puede escribir estas reglas (se ejecuta en un contenedor, o el nodo no tiene `nftables`), sus sandboxes no tienen ninguna red, y Norix lo dice cuando pides una.

## Secretos

`env` son variables normales. `secrets` también son variables, pero Norix las guarda cifradas y no las vuelve a mostrar: solo sus nombres. Llegan a los programas que arrancas, y no están en la imagen, la descripción ni los registros del contenedor.

Un secreto también puede venir [de Vault o AWS](./external-secrets.md). Y para entrar en una nube sin ninguna clave, da al sandbox [un token propio](./workload-identity.md) con `--identity`.

### Claves que el sandbox nunca tiene

Un secreto está dentro del sandbox, así que lo que se ejecuta ahí puede leerlo y enviarlo fuera. Para un modelo de IA, [conéctalo a Norix](./sandbox-models.md): además cuenta los tokens y tiene presupuestos. Para la clave de cualquier otra API, deja que la ponga el nodo:

```bash
export OPENAI_API_KEY=…        # en tu terminal
norix sandbox create --project <project-id> --name lab \
  --credential api.openai.com=OPENAI_API_KEY \
  --credential-allow "api.openai.com POST /v1/chat/*"
norix sandbox exec --id lab -- wget -q -O - http://api.openai.com.norix:4180/v1/models
```

- Dentro, la dirección de la API es `http://<host>.norix:4180`, sin clave. La mayoría de los programas tienen una variable para eso, como `OPENAI_BASE_URL=http://api.openai.com.norix:4180/v1`. El nodo pone la clave y pregunta a la API de verdad con HTTPS. El tramo sin cifrar no sale del servidor.
- `api.example.com=VARIABLE` envía `Authorization: Bearer …`. Para otra cabecera: `api.example.com=x-api-key:VARIABLE`.
- `--credential-allow` dice para qué métodos y rutas; sin él, para todo. Una ruta con `..` o con dos barras seguidas se rechaza cuando hay reglas.
- **La clave no está dentro en ningún sitio**: ni en las variables, ni en los archivos, ni en la memoria, así que se puede hacer una [copia con su memoria](#copias) de este sandbox, y no lleva la clave. Dásela al nuevo. Los otros sandboxes no pueden usarla.
- Lo que hay dentro sí puede **usarla** mientras está en marcha: las reglas, y los límites de la clave en la API, son lo que frena un abuso. Si una API repite en su respuesta las cabeceras que recibe, la clave vuelve: no lo uses con una así.
- `norix sandbox credentials --id lab`, con las mismas opciones, las cambia al momento, sin parar nada. Las que no pongas desaparecen.
- Funciona con cualquier regla de internet, también con `deny`, y las llamadas están en sus [destinos](#qué-ha-pasado-y-cuánto-usa). Solo para un nombre público; con `http://` delante del host, el nodo pregunta sin cifrar.
- Norix no abre el HTTPS de tus programas, así que no hay ningún certificado en el que confiar. El precio es la otra dirección.

## Archivos y terminal

`norix sandbox cp` y `norix sandbox shell` lo hacen por ti. Sin la CLI, los archivos van por HTTP, así que pueden ser tan grandes como el disco del sandbox:

```bash
curl -H "Authorization: Bearer $NORIX_TOKEN" -T data.csv "$PANEL/api/sandboxes/<id>/files?path=/root/data.csv"
curl -H "Authorization: Bearer $NORIX_TOKEN" -o out.csv "$PANEL/api/sandboxes/<id>/files?path=/root/out.csv"
```

Un archivo aparece completo o no aparece: una copia que se corta deja el de antes. `mode=755` fija sus permisos, y `new=1` no deja reemplazar un archivo. Solo se pueden descargar archivos normales.

La terminal es un WebSocket, `/api/sandboxes/<id>/terminal`. El primer mensaje es texto con el tamaño, `{"columns":80,"rows":24}`; envíalo otra vez cuando cambie. Las teclas y la salida son mensajes binarios. Al final llega `{"exit":0}`, o `{"error":"…","code":"…"}`.

**Si se corta la conexión**, el programa sigue. La CLI se conecta otra vez sola, durante 10 minutos, y enseña lo que te perdiste. Para dejar una terminal abierta y volver, también desde otro ordenador, dale un nombre:

```bash
norix sandbox shell --id lab --session work
```

- Sin nadie, su programa sigue una hora más. No cuenta como uso para `idle_timeout_seconds`.
- Guarda los últimos 128 KiB de lo que escribió el programa. Un sandbox tiene como mucho 8 de estas terminales.
- Una persona cada vez: se queda con ella quien la abre en último lugar.
- Se pierde si el sandbox se para o, fuera de una micro-VM, si el agent del nodo arranca de nuevo, como en una actualización.

En el WebSocket, pon el nombre en el primer mensaje, `{"columns":80,"rows":24,"session":"work"}`. La respuesta es texto, `{"session":"work","at":0}`: dónde empieza la salida que viene, en bytes desde que arrancó el programa. Para volver teniendo ya una parte, añade cuánto tienes, `"seen":5120`; si la terminal ha terminado, es un error y no una nueva. Sin nombre, el programa termina con la conexión.

## Programas en segundo plano

Un servidor o un trabajo largo, que sigue cuando cierras la terminal:

```bash
norix sandbox exec --id lab --background -- python -m http.server 8000   # escribe su id
norix sandbox ps --id lab
norix sandbox logs --id lab --process 3f2a -f                             # -f: hasta que termine
norix sandbox signal --id lab --process 3f2a                              # TERM, o --signal KILL
```

- Norix guarda los últimos 128 KiB de lo que escribe, su salida y sus errores juntos, y su código de salida.
- Como mucho 32 en cada sandbox. Los más antiguos que ya terminaron dejan sitio a los nuevos.
- Terminan cuando el sandbox se para. En un contenedor o en gVisor, Norix pierde además su salida cuando el agent del nodo arranca de nuevo: el programa sigue, y ya no está en `ps`.
- Un programa en segundo plano no cuenta como uso para `idle_timeout_seconds`.

En la API: `StartSandboxProcess`, `ListSandboxProcesses`, `FollowSandboxProcess` y `SignalSandboxProcess`. Para seguir tras un corte, `FollowSandboxProcess` recibe en `from` cuántos bytes tienes.

## Ejecutar código, como en un cuaderno

`code` ejecuta un trozo de Python o de JavaScript, y **sus variables se quedan para el siguiente**. El sandbox necesita el lenguaje: las plantillas `python` y `node` lo tienen.

```bash
norix sandbox create --project <project-id> --name lab --template python \
  --allow pypi.org:443 --allow files.pythonhosted.org:443
norix sandbox code --id lab -e '!pip install pandas matplotlib'
norix sandbox code --id lab -e 'import pandas as pd; df = pd.DataFrame({"city": ["Lugo", "Vigo"], "n": [1, 2]})'
norix sandbox code --id lab -e 'df.n.sum()'                          # 3
norix sandbox code --id lab --save charts -e 'df.plot.bar(x="city")'  # el gráfico, en charts/1.png
```

Con los SDK es `run_code`, `runCode` y `RunCode`; en la API, `RunSandboxCode`, y `StreamSandboxCode` para recibir la respuesta mientras se ejecuta. Los asistentes tienen `norix_sandbox_code`, y ven los gráficos.

- **Lo que vuelve** es lo que escribe, sus errores y lo que muestra: el valor de la última línea, cada `display(…)` y cada gráfico abierto de matplotlib. Cada cosa tiene sus tipos, como `text/plain`, `text/html` o `image/png`. Un DataFrame, o una lista de objetos, también llega como una tabla de 1000 filas como mucho.
- Un error del código es parte de la respuesta, con su nombre y las líneas de tu código. Las variables se quedan.
- En Python, una línea que empieza por `!` es para la shell. En los dos, `await` funciona fuera de una función.
- Después de `--timeout` segundos, 300 si no lo dices, el código se interrumpe y sus variables se quedan. Si no hace caso en 5 segundos, su programa termina y las variables se pierden. La respuesta dice cuál de las dos.
- `--context` tiene otras variables. Dos trozos a la vez en el mismo van uno después del otro. `--restart` las olvida.
- Las variables están en la memoria del sandbox. Terminan cuando se para. Se quedan con [una pausa](#pausar), y con un [punto de restauración](#volver-a-donde-estaba) que tenga los programas.
- Como mucho, 1 MiB de código, 100 salidas y 20 MB en cada respuesta, y 5 MB cada salida.
- **Lo que vuelve lo hizo el código.** Si muestras su `text/html` en una página tuya, hazlo donde no pueda hacer nada, como un `iframe` con `sandbox`.

## Copias

En el panel, abre el sandbox y elige **Más → Hacer una copia**: su nombre, si guarda también los programas y cuándo se borra. Si Backups tiene un sitio fuera de los nodos, la copia también puede ir ahí.

Una copia (snapshot) te deja preparar un sandbox una vez y arrancar muchos desde ahí. El sandbox sigue:

```bash
norix sandbox snapshot create --id lab --name ready
norix sandbox snapshot ls
norix sandbox create --project <project-id> --name test-1 --snapshot ready
norix sandbox snapshot rm ready
```

- Tiene **los archivos**, sin los programas. Con `--memory`, en una micro-VM, tiene también los programas donde están en ese momento: el sandbox nuevo sigue desde ahí, en menos tiempo que un arranque.
- Algunas imágenes, como las de bases de datos, guardan una carpeta en un volumen propio, que Docker deja fuera de la copia. Si hay archivos en él, Norix lo dice y no hace la copia. Una micro-VM no tiene este límite.
- **Nunca tiene secretos.** No están en los archivos que escribe Norix; lo que escribieron tus programas sí está en la copia. Uno con secretos o con identidad no se puede copiar con su memoria, porque podrían estar en ella. Da a cada sandbox nuevo los suyos.
- Cada sandbox que sale de una copia es otro ordenador: otro nombre, dirección, tarjeta, reloj y números aleatorios, también cuando salen de la misma memoria. En una micro-VM recibe además otro `machine-id`, y pierde las claves de su servidor SSH. Un programa que guarda números aleatorios en su propia memoria sigue teniendo los mismos: arráncalo después de la copia.
- Arranca en el nodo donde está la copia, con el mismo aislamiento y el mismo disco, y con `--memory` también con el mismo tamaño.
- Una copia se elimina a los 30 días, o en `--days`, como mucho 365. Los sandboxes que salieron de ella no cambian. Una organización tiene como mucho 100 copias y 50 GB (`NORIX_SANDBOX_SNAPSHOT_GB`); también cuentan en el disco de la cuota del equipo.
- **No están cifradas** en el disco del nodo, como tampoco lo están los archivos de los sandboxes. Lo que sale del nodo sí lo está.
- **Para guardar una fuera de su nodo, o arrancar desde ella en otro**, añade `--outside`: [abajo](#fuera-del-nodo).

### Fuera del nodo

`--outside`, en `snapshot create` y en `template build`, envía además la copia al sitio que elegiste en **Copias de seguridad** (Cloudflare R2, Amazon S3 u otro que funcione como S3). Entonces:

- Cuando su nodo se pierde, está lleno o en pausa, otro nodo con el mismo aislamiento recibe la copia y arranca el sandbox. La primera vez tarda lo que tarde la descarga. Un nodo que ya la tiene va siempre primero.
- Una versión nueva de una plantilla que alguien usó en la última semana, o que tiene [sandboxes ya listos](#sandboxes-ya-listos), va a todos los nodos que pueden arrancarla, antes de que alguien lo pida.
- **Se cifra en el nodo, con una clave que es solo para esa copia** (AES-256-GCM). El panel guarda la clave, cifrada con la suya. Un archivo que alguien cambió o cortó se rechaza. Si pierdes la base de datos del panel o su clave, estas copias no se pueden abrir.
- Con `--memory`, y en una plantilla de micro-VM, el otro nodo necesita la misma versión del hipervisor y el mismo modelo de procesador, porque la memoria tiene lo que ellos tenían. Norix lo mira y lo dice. Una copia solo de archivos va a cualquier nodo con el aislamiento.
- Tiene también la imagen del sandbox, así que puede ser grande. Al eliminar la copia se elimina también el archivo.

### Pausar

En el panel, **Pausar** es el botón principal de un sandbox en una micro-VM, y después **Continuar**. **Parar** está en el menú de al lado.

`norix sandbox pause --id lab` guarda su memoria en el disco y libera la del nodo. `norix sandbox resume --id lab` sigue donde estaba, con sus programas en segundo plano, sus terminales con nombre y su dirección. Los comandos que alguien esperaba, y las conexiones con el exterior, terminan.

- Su tiempo (`ttl_seconds`) sigue contando. Cuando acaba, el sandbox se elimina.
- Para que se pause cuando nadie lo usa: `--idle 600 --idle-action pause --isolation require-microvm`.
- Si no se puede pausar, sigue, y el error dice por qué. Si no puede seguir después de una pausa, falla, y el siguiente arranque sigue solo con sus archivos.

### Fork

En el panel, **Más → Duplicar**, con cuántos quieres y si tienen sus programas o solo sus archivos.

`norix sandbox fork --id lab --count 3` hace tres sandboxes como este, con sus programas donde están, para probar varios caminos a la vez. Como mucho 10. Si uno no puede arrancar, no queda ninguno. Uno con secretos, o en otro aislamiento, necesita `--files-only`.

### Volver a donde estaba

Un programa que escribe código se equivoca. Guarda un **punto de restauración** antes de algo que pueda romper el sandbox, y vuelve si sale mal:

```bash
norix sandbox checkpoint create --id lab --label "antes de la migración"
norix sandbox exec --id lab -- ./migrate.sh                  # lo rompe todo
norix sandbox checkpoint restore --id lab               # el sandbox está como estaba
norix sandbox checkpoint ls --id lab
norix sandbox fork --id lab --checkpoint CHECKPOINT_ID  # probar otro camino desde ahí, en otro sandbox
```

Con los SDK, un paso crea su punto de restauración, y puede deshacer solo:

```python
with sandbox.step("migración", undo_on_error=True):
    sandbox.run("./migrate.sh")
    check(sandbox)          # con una excepción, el sandbox vuelve atrás
```

```ts
await sandbox.step("migración", async () => { await sandbox.run("./migrate.sh") }, { undoOnError: true })
```

- En una micro-VM en marcha, sin secretos y sin volúmenes, un punto de restauración también tiene **los programas**, y siguen desde ese momento. En los demás, y con `--files-only`, solo tiene los archivos, y los programas terminan al volver.
- **Lo que el sandbox tiene ahora se pierde al volver**, si no está en otro punto de restauración: guarda otro antes si lo puedes querer. Su dirección, sus puertos, sus reglas, su tiempo y sus volúmenes se quedan como están. Lo que hay en un volumen no vuelve atrás.
- Al volver, recibe números aleatorios nuevos y su reloj está en hora, como en [una copia](#copias). Las conexiones con el exterior terminan.
- Los puntos de restauración son un árbol: si vuelves y guardas otro, es otra rama. `restore` sin un id va a aquel en el que está el sandbox.
- Terminan con su sandbox. Para guardar uno más tiempo, haz una [copia](#copias).
- Un sandbox tiene como mucho 50, y después uno nuevo es un error: no se borra nada sin decirlo. `--keep 20` borra los más antiguos después del nuevo; los SDK lo hacen en `step`. Su tamaño cuenta en el espacio de las copias y en la cuota del equipo.
- Los asistentes también lo tienen, con `norix_sandbox_checkpoint` y `norix_sandbox_undo` ([MCP](./mcp.md)).

La CI mide las dos cosas en cada cambio, en la misma tabla que [los arranques](#cuánto-tarda-en-arrancar).

## Plantillas

En el panel, **Sandboxes → Guardado → Nueva plantilla**: con qué empieza y sus pasos, uno por línea. Su página enseña la salida mientras se prepara. Si un paso falla, dice cuál, y se sigue usando la versión de antes. **Cambiar** prepara la versión siguiente, y **Tener algunos listos** guarda [sandboxes ya listos](#sandboxes-ya-listos). Para usarla, pulsa allí **Crear un sandbox**, o elige **Algo guardado** en el formulario de uno nuevo.

Una plantilla es con lo que empieza un sandbox, hecho una vez: tus paquetes, tus archivos, y en una micro-VM también un programa que ya está en marcha.

```bash
norix sandbox template build --project <project-id> --name tools --from python \
  --run "apk add git" --run "pip install requests"
norix sandbox create --project <project-id> --name lab --template tools
norix sandbox template ls
norix sandbox template rebuild --project <project-id> tools
norix sandbox template rm --project <project-id> tools
```

- `--from` es `blank`, `python`, `node`, `go`, otra plantilla, o una imagen: `image:debian:12-slim`. Solo imágenes públicas: el nodo pregunta cada vez al registro, y nunca usa una que tenga para una app. Un sandbox no puede empezar desde una imagen sin una plantilla.
- Cada `--run` es un comando para `sh`. El primero que falla termina la preparación, y ves su salida. La preparación tiene todo internet, o solo lo que diga `--allow`; los sandboxes que salen de ella tienen sus propias reglas.
- **Una versión nunca cambia.** Preparar `tools` otra vez hace la siguiente. `--template tools` es la última que está lista, y `--template tools@2` es siempre esa. Norix guarda las 3 últimas; los sandboxes que salieron de una más vieja no cambian.
- **En una micro-VM** sus sandboxes siguen desde su memoria. `--start "node server.js" --ready "wget -q -O - localhost:3000"` deja el programa en marcha, y la preparación espera a que el segundo comando termine bien. Un programa que guarda números aleatorios en su memoria tiene los mismos en todos.
- **No pongas un secreto en una plantilla**: cualquiera que empiece desde ella puede leerlo. Dáselo al sandbox con `--secret`.
- Tiene el tamaño y el aislamiento de su preparación (`--memory-mb`, `--disk-mb`, `--isolation`). Está en el nodo que la preparó, y sus sandboxes arrancan ahí; con [`--outside`](#fuera-del-nodo), también en otros. Una preparación termina a los 55 minutos.

Tres para empezar, en [`examples/sandbox-templates`](../../../examples/sandbox-templates/). CI las construye. Ejecuta una con tu proyecto, `sh examples/sandbox-templates/python.sh <project-id>`, o cópiala y cámbiala:

| Archivo | Plantilla | Tiene |
|---|---|---|
| `python.sh` | `python-tools` | numpy, pandas, requests y pytest |
| `node.sh` | `node-tools` | TypeScript y tsx |
| `rust.sh` | `rust-tools` | Cargo, clippy y rustfmt |

### Sandboxes ya listos

`norix sandbox pool set --project <project-id> --template tools --size 2` mantiene dos en marcha. Quien pide un sandbox con la misma plantilla, el mismo aislamiento y el mismo tamaño recibe uno de esos, con su nombre, sus secretos y su internet, y Norix arranca otro en su lugar.

- Usan memoria y cuentan en la cuota del equipo, así que no hay ninguno hasta que lo pides. `--size 0` los termina. Como mucho 32 de cada tipo.
- `norix sandbox pool ls` dice cuántos están listos, cuántas peticiones recibieron uno (`hits`) y cuántas no (`misses`), y por qué falta alguno.
- Cuando un nodo no tiene sitio para un sandbox que alguien pide, los que esperan terminan antes.
- Uno con volúmenes o con identidad arranca siempre desde cero.

### Cuánto tarda en arrancar

Desde la petición hasta la respuesta del primer comando, medido por la CI en un servidor compartido con 4 procesadores y el programa del agent sin optimizar. Un servidor tuyo puede ser más rápido:

| Aislamiento | Cómo arranca | La mitad de las veces, en menos de | 95 de cada 100, en menos de |
|---|---|---|---|
| Micro-VM | Desde cero | 308 ms | 358 ms |
| Micro-VM | Desde una plantilla | 178 ms | 201 ms |
| Micro-VM | Uno que ya estaba listo | 44 ms | 81 ms |
| Micro-VM | 10 a la vez, desde una plantilla | 947 ms | 1103 ms |

La CI lo mide en cada cambio, 15 veces cada uno, y falla si es mucho más lento. La tabla de cada ejecución está en el resumen del trabajo *Sandboxes in micro-VMs*.

## Volúmenes

En el panel, **Sandboxes → Guardado → Nuevo volumen**. Después elígelo en **Más opciones** al crear un sandbox. La lista dice quién usa cada uno; los que nadie usa se pueden duplicar y borrar.

Un volumen tiene archivos que se quedan cuando un sandbox termina:

```bash
norix sandbox volume create --project <project-id> --name data --size-mb 2048
norix sandbox create --project <project-id> --name lab --volume data:/data
norix sandbox volume ls
norix sandbox volume rm data
```

- **Lo tiene un sandbox cada vez**, hasta que alguien elimina ese sandbox o acaba su tiempo, también mientras está parado o en pausa. Dos a la vez estropearían los archivos. La excepción es [una sesión](#sandboxes-que-trabajan-juntos) en contenedores o gVisor.
- Solo `volume rm` lo elimina, con sus archivos y para siempre. Eliminar el sandbox no lo hace.
- Está en un nodo, y sus sandboxes arrancan ahí. Es para micro-VM, o para contenedores y gVisor, y nunca para los dos: el nodo no abre un disco que ha escrito una micro-VM. `--isolation` lo elige, con las mismas palabras que en un sandbox; sin él, es para el mejor que haya.
- **Copia de seguridad**: `norix sandbox volume create --project <project-id> --name data-lunes --from data` hace otro volumen con sus archivos, en el mismo nodo, cuando ningún sandbox lo tiene. Para guardar los archivos fuera del nodo, arranca un sandbox con el volumen y sácalos con `norix sandbox cp`.
- Tiene su tamaño desde el principio (1024 MB, o `--size-mb`), y cuenta entero en el disco de la cuota del equipo. En el nodo ocupa lo que ocupan sus archivos. Una organización tiene como mucho 100.
- Un nodo con volúmenes no se puede eliminar mientras responde: elimínalos antes. Si pierdes el servidor, pierdes sus volúmenes. La copia de un sandbox no tiene lo que hay en sus volúmenes, y uno con volúmenes no se puede copiar con su memoria.
- No están cifrados en el disco del nodo.

## Sandboxes que trabajan juntos

Cada sandbox está solo: no ve a los demás. Para varios agentes que comparten una tarea, o un programa con su base de datos, crea una **sesión**. Sus sandboxes tienen una red privada entre ellos, y terminan juntos:

```bash
norix sandbox session create --project PROJECT_ID --name team --ttl 7200
norix sandbox create --project PROJECT_ID --name data --template python --in team
norix sandbox create --project PROJECT_ID --name web --template python --in team
norix sandbox exec --id data --background -- python -m http.server 8000
norix sandbox exec --id web -- python -c "import urllib.request as r; print(r.urlopen('http://data.session:8000').status)"   # los demás lo encuentran como <nombre>.session
norix sandbox session ls
norix sandbox session destroy team                  # con todos sus sandboxes
```

Con los SDK: `with client.session(project, "team") as team:` en Python, `createSession` en TypeScript, y `session_id` al crear un sandbox. Los asistentes tienen `norix_sandbox_session`.

- **Se ven entre ellos en todos los puertos, y no entra nada más**: ni un sandbox de otra sesión, ni uno sin sesión, ni uno de otro proyecto u organización. Sus reglas de internet no cambian: con `--egress deny`, un sandbox llega a su sesión y a nada más.
- El nombre es el del sandbox, en minúsculas y con `-` en lugar de lo que no sea una letra de la a a la z o un número. Dos de una sesión no pueden tener el mismo.
- Están todos en **un nodo**, el del primer sandbox. Si no hay sitio ahí, el siguiente es un error que lo dice. Si se pierde el nodo, lo esperan: no se mueven a otro.
- Pueden tener distinto aislamiento. Una micro-VM y un contenedor de una sesión también se ven.
- `--max` es cuántos puede tener: 10, y como mucho 20. `--max-cpu` y `--max-memory-mb` son para todos juntos. La cuota del equipo también cuenta.
- Todos terminan con la sesión, como mucho a los 7 días. `norix sandbox session extend team --ttl 7200` da más tiempo a todos.
- **Un volumen para todos:** varios sandboxes de una sesión pueden tener el mismo [volumen](#volúmenes), si están en contenedores o gVisor. En micro-VM no pueden, porque dos sistemas que escriben en un disco lo rompen: envía los archivos por la red.
- En lo que confías es en la sesión: un programa que se hace con uno de sus sandboxes puede hablar con los demás. Pide también ahí una contraseña en tu base de datos.

## Qué ha pasado y cuánto usa

En el panel, la página de un sandbox tiene **Actividad**, con lo que pasó y adónde salió en internet, y **Resumen**, con lo que usa ahora. **Sandboxes → Uso** suma los últimos 30 días por proyecto, por sandbox o por día, y los descarga en CSV. Lo que muestra la terminal no se guarda, salvo que alguien lo pida: mira las [grabaciones](./sandbox-recordings.md). Un propietario puede enviar la salida de los comandos [fuera de Norix](./log-drains.md#lo-que-escriben-los-sandboxes).

```bash
norix sandbox events --id lab              # sus estados, sus comandos y lo que fue raro
norix sandbox destinations --id lab        # a dónde fue en internet; --denied: a dónde no pudo ir
norix sandbox stats --id lab               # procesador, memoria, disco y red, ahora
norix sandbox usage --days 30 --by project # horas, procesador, memoria, disco y red; también por sandbox o por día
norix sandbox place --isolation require-microvm --memory-mb 2048   # dónde arrancaría, y por qué no en los otros
```

- El nodo cuenta desde fuera, cada 15 segundos, así que nada dentro de un sandbox puede cambiarlo. Ve nombres, direcciones, puertos y tamaños. **No ve lo que dicen**, y los eventos tienen el nombre de cada programa, nunca sus argumentos: puede haber un secreto ahí.
- Un destino es un nombre cuando el sandbox lo preguntó al DNS de Norix, y una dirección cuando no. Como mucho 2000 por sandbox; muchos a la vez son una línea.
- Los eventos y los destinos se quedan 30 días (`NORIX_SANDBOX_HISTORY_DAYS`), también después del sandbox, que sale de la lista en el mismo tiempo. El uso se queda 400 días. De cada sandbox, un nodo apunta 600 destinos nuevos de golpe y después 50 por minuto. Lo que pase de ahí no sale en la lista, y cuenta como `scan`.
- `/metrics` tiene los sandboxes por estado y aislamiento, y lo que usa cada uno de los que están en marcha, con su id y sin su nombre.
- Para saber lo que usa un sandbox, el nodo necesita cgroup v2, como tiene cualquier Linux actual. Sin él, solo se cuentan los destinos.

### Mientras pasa

`norix sandbox events --follow` se queda y muestra cada suceso cuando pasa, de un sandbox con `--id` o de todos. En la API es `WatchSandboxEvents`. Cada mensaje tiene `after`: si se corta la conexión, envía el último y sigue desde ahí. Después de un corte, un suceso puede llegar dos veces: mira su `id`. El panel cierra la conexión a la hora, y entonces la CLI la abre otra vez. Como mucho 50 a la vez en una organización.

Para avisar a **otro programa**, usa los [avisos](./ops.md#avisos): un destino de tipo `webhook` con el suceso `sandbox.changed` recibe un mensaje cada vez que un sandbox arranca, está en marcha, se pausa, se para, falla o termina. Está apagado hasta que alguien lo elige. Tiene `sandbox_id`, `sandbox_name`, `state`, `message`, `at` y `event_id`. Puede tardar hasta 20 segundos, y si tu programa no responde, Norix lo intenta otra vez. Los mensajes no llevan firma: pon un secreto largo en la dirección, y pregunta a la API antes de hacer algo importante.

### Un trabajo de muchas horas

Lo que está abierto en un sandbox no necesita tu conexión: [un terminal con nombre](#archivos-y-terminal) y [un programa en segundo plano](#programas-en-segundo-plano) siguen cuando cierras el ordenador, y cuando el panel se para. En una micro-VM también están después de [una pausa](#pausar), justo donde estaban.

### Límites de la red

En el panel, una persona propietaria elige en **Sandboxes → Reglas** qué hacer si un sandbox abusa de la red: avisar, frenarlo o pararlo. Los números se cambian con la CLI.

Un sandbox que ataca a otros desde tu servidor es un problema tuyo. Norix avisa cuando uno lo parece, en sus eventos:

| Señal | Cuándo |
|---|---|
| `connections` | Más de 1000 conexiones a la vez |
| `scan` | Más de 300 destinos distintos en un minuto, o más de los que apunta el nodo |
| `mining` | Una conexión a un puerto que usa la minería de monedas, con los procesadores llenos durante 10 minutos |
| `bandwidth` | Más megabits de los que elijas. Si no eliges, no hay límite |

`norix sandbox limits` los muestra, y un administrador los cambia para toda la organización: `norix sandbox limits --mode limit --connections 200 --mbit 50`. El modo `watch`, el de por defecto, solo avisa; `limit` además rechaza lo que se pasa; `stop` además para el sandbox. Una señal no es una prueba: un rastreador web se parece a un escaneo.

## Reglas de la organización

En el panel, solo para propietarios: **Sandboxes → Reglas**. Son para todos los proyectos; las de un solo proyecto se escriben con la CLI. Si las reglas no permiten lo que alguien pide, el formulario dice qué cambiar, con **Pedir permiso** si dejas que se pida. La petición sale en **Reglas**, donde una persona propietaria la permite un día o la rechaza.

Un propietario puede decir cómo pueden ser los sandboxes, para todos los proyectos o, además, para uno. Valen para todas las personas, también para los propietarios:

```bash
norix sandbox policy set --isolation require-gvisor --egress restricted \
  --allow @python --allow "*.example.com" --template python --template "image:ghcr.io/acme/*" --approvals
norix sandbox policy ls
norix sandbox policy requests
norix sandbox policy approve <petición>
```

- Cada opción es un límite: el aislamiento mínimo, las plantillas (`python`, una tuya, `image:…*`, `agent:*`), el máximo de internet (`open`, `restricted` o `deny`) y las únicas direcciones que se pueden abrir, también con una [credencial](#claves-que-el-sandbox-nunca-tiene). `policy set` las escribe todas de nuevo; sin opciones no hay reglas. Con `restricted` y ninguna dirección, cada persona elige las suyas, pero no un rango que sea casi todo internet (más ancho que `/8`).
- Uno que no dice su aislamiento recibe el de las reglas. Uno que pide menos recibe un error que dice qué regla.
- `--project` añade reglas para un proyecto. Las de la organización siguen valiendo ahí.
- Con `--approvals`, lo que no se permite se convierte en una petición para los propietarios. Un sí es para esa persona y esa misma cosa, durante un día; después la persona pide el sandbox otra vez. Si una de las reglas no tiene `--approvals`, nadie puede pedirlo.
- Se miran cuando alguien crea un sandbox, una plantilla o una reserva, o cambia el internet. Lo que está en marcha se queda como está. Cerrar su internet, o abrir menos, siempre se puede.
- Cada cambio, petición y respuesta está en la [auditoría](./audit-export.md).
- Otras reglas [preguntan a una persona](./sandbox-approvals.md) mientras el sandbox trabaja: antes de llegar a un sitio nuevo, usar una clave o ejecutar un comando.
- `--record` [graba](./sandbox-recordings.md) cada sandbox nuevo.

## Agentes de programación

Un agente de programación ejecuta comandos sin preguntar. En un sandbox no puede tocar tu servidor, y solo alcanza su modelo y lo que permitas:

En el panel: **Nuevo sandbox → Un agente de programación**, con [tu modelo](./sandbox-models.md). Se abre la terminal y enseña la instalación, unos minutos la primera vez. Si falla, dice por qué, con **Probar otra vez**. Con la CLI:

```bash
norix sandbox agents                      # Los que hay, y la clave que necesita cada uno
export ANTHROPIC_API_KEY=…
norix sandbox create --project <project-id> --name helper --agent freehand --secret ANTHROPIC_API_KEY --ttl 86400
norix sandbox shell --id helper           # La primera vez instala el agente; después lo abre
norix sandbox shell --id helper -- sh     # Una terminal normal, para mirar lo que hizo
```

- **Mejor sin la clave dentro:** conecta tu modelo una vez, con un presupuesto, y usa `--model` en lugar de `--secret`. Mira [Modelos para los sandboxes](./sandbox-models.md).
- Con `--secret`, **el agente puede leer su propia clave**, y podría escribirla en lo que envía a su modelo. Usa una clave solo para esto, con un límite de gasto.
- Mientras se instala, también alcanza los sitios de donde viene (`pypi.org`, `deb.debian.org`…), sin la clave. Después se cierran.
- Para que pueda clonar un repositorio o instalar paquetes, añade `--allow github.com:443` al crearlo, o usa `norix sandbox egress` después.
- Sus sesiones se quedan mientras exista el sandbox, también parado. **Destruir el sandbox borra su trabajo, sus sesiones y su clave.** Copia lo que quieras conservar.

Norix no hace estos agentes ni los lleva dentro: cada sandbox instala el suyo desde sus autores. FreeHand está en fase alfa. Hemos comprobado cómo abre Norix un agente con uno de nuestras pruebas; FreeHand y Aider en sí todavía no se han probado aquí.

También puede estar el tuyo: un archivo por agente en una carpeta del panel, y su ruta en `NORIX_SANDBOX_AGENTS_DIR`. [Los de Norix](../../../control-plane/internal/sandboxagents/agents) sirven de ejemplo. Si un archivo está mal, la lista dice cuál y qué campo.

## Puertos

Un programa del sandbox puede tener una dirección: `https://8080-<id>.<tu dominio>`. Antes, da al panel un dominio solo para esto, con un comodín:

1. En tu DNS, `*.sandbox.example.com` hacia el servidor del panel.
2. `NORIX_SANDBOX_DOMAIN=sandbox.example.com` en el panel, y arráncalo de nuevo.

El proxy que instala Norix consigue un certificado para cada dirección en su primera visita, así que esa tarda unos segundos. La autoridad pública da 50 nuevos por semana para cada dominio: si necesitas más, usa un proxy tuyo con un certificado para `*.sandbox.example.com`.

**Con un nombre tuyo**: apunta el DNS de `demo.example.com` al servidor del panel, y `norix sandbox ports --id lab --open 8080 --domain demo.example.com`. No necesita el dominio con el comodín, y tiene el mismo acceso que la otra dirección. Al cerrar el puerto, el nombre queda libre. Cuando el sandbox termina, se queda 30 días con tu organización: mientras no quites el DNS, lo que responda ahí parecería tuyo. Quítalo cuando dejes de usar el nombre. En el panel, **Abrir un puerto → Usar un nombre tuyo**. Sin `NORIX_SANDBOX_DOMAIN`, el panel pide siempre el nombre.

Si tu organización [pide un código](./domains.md#demostrar-que-un-dominio-es-tuyo), el puerto no abre hasta que esté su registro `TXT`. La lista dice **Falta el código**; en la terminal, `norix sandbox ports --id lab --check 8080`. Un acceso con token recibe entonces su token.

Si el proxy es tuyo, envía todos esos nombres al panel con su `Host`. Con Caddy, `on_demand_tls` puede preguntar a `http://<panel>/api/sandbox-domains/ask` antes de hacer un certificado: el panel dice que sí solo para un puerto que está abierto.

No uses un nombre por debajo del dominio del panel si puedes elegir: lo que responde ahí es código que nadie ha revisado.

| `access` | Quién entra |
|---|---|
| `token` (por defecto) | Quien tiene su token: `?norix_token=…` una vez en un navegador, o la cabecera `X-Norix-Token` |
| `public` | Cualquiera con la dirección |
| `private` | Un administrador, con un token de acceso del panel en `X-Norix-Token` |

La dirección se cierra con el sandbox. Al cerrar un puerto, o al abrirlo otra vez con otro acceso u otro token, las visitas que hay terminan en unos segundos. El programa tiene que escuchar en todas sus direcciones (`0.0.0.0`), no solo en `127.0.0.1`.

## API

Connect JSON en `/api/v1.SandboxService/…`, con los mismos tokens de acceso que el resto del panel. [Todos los métodos y campos](../../reference/sandbox-api.md) (en inglés). Un programa que ya usa el SDK de E2B puede [conservar una parte](./e2b-compat.md) (Experimental).

Los errores tienen el código y el mensaje habituales de Connect, y un detalle `v1.SandboxError` con un motivo que no cambia:

| Motivo | Qué hacer |
|---|---|
| `INVALID` | Corrige la petición |
| `NOT_FOUND` | No existe, o es de otra organización |
| `QUOTA` | Tu equipo está en su límite |
| `NO_NODE` | Conecta un nodo, reanúdalo o libera memoria |
| `ISOLATION` | Prepara un nodo para micro-VM o gVisor, o pide menos |
| `NODE_OFFLINE` | Prueba otra vez cuando vuelva el nodo |
| `NOT_RUNNING` | Arráncalo, o crea otro |
| `START` | El nodo no pudo arrancarlo: el mensaje dice por qué |
| `FILE` | El archivo no existe, o no se puede leer o escribir |
| `POLICY` | Las [reglas de la organización](#reglas-de-la-organización) no lo permiten |
| `UNSUPPORTED` | No está en esta versión, o no en este nodo |

Solo los propietarios y administradores crean y usan sandboxes. El resto del equipo ve la lista.

## Límites

| Ajuste | Por defecto | Máximo |
|---|---|---|
| Procesadores | 1 | 64 |
| Memoria | 512 MB | 262144 MB |
| Tiempo | 1 hora | 7 días |
| Disco | `NORIX_SANDBOX_DISK_MB` del panel (5120) | El mismo |
| Procesos | 512 | 512 |
| Programas en segundo plano | | 32 |
| Puertos abiertos | | 16 |
| Salida de `ExecSandbox` | | 1 MiB. `StreamExecSandbox` no tiene límite |

- El nodo mira el disco cada 15 segundos y para el sandbox que ha escrito demasiado, así que puede pasarse un momento.
- `ExecSandbox` termina a los 60 segundos, o a los `timeout_seconds`, como mucho 600. El código de salida es entonces 124. `StreamExecSandbox` no tiene límite si no le das uno.
- Cuando el cliente se va, su comando termina (una [terminal con nombre](#archivos-y-terminal) no). Para dejar un programa en marcha, arráncalo [en segundo plano](#programas-en-segundo-plano).
- **Dónde arranca**: en el nodo con el aislamiento más fuerte de los que acepta, y después en el que tiene menos sandboxes. La memoria nunca se promete dos veces. Los procesadores se comparten: un nodo acepta 16 procesadores de sandboxes por cada uno que tiene (`NORIX_SANDBOX_CPU_FACTOR`).
- **Uno que coge todo lo que puede no para a los demás.** Los procesadores y la memoria tienen su límite en el nodo, y la memoria que deja un programa vuelve al servidor, también desde una micro-VM. La velocidad del disco no tiene límite hasta que pones `NORIX_SANDBOX_DISK_MBPS` en el agent; vale para los sandboxes que arrancan después. En contenedores y gVisor, Docker tiene que estar en un disco o una partición (no en btrfs ni ZFS).
- La cuota de un equipo (sandboxes, procesadores, memoria) cuenta también los que están parados.

## Sin un nodo: en el servidor del panel

Como en la 1.0.0, cuando ningún nodo puede con un sandbox y el panel tiene acceso a [Docker](./docker-socket.md), se ejecuta allí, como contenedor. Solo funcionan los comandos: sin terminal, archivos, puertos, parar, ni reglas para internet (solo todo o nada). Ese servidor tiene la base de datos y las claves de Norix, así que no lo hagas con código en el que no confías. Un panel para otras personas nunca lo hace.

`NORIX_SANDBOX_WARM_POOL_SIZE`, `NORIX_SANDBOX_READ_ONLY` y `NORIX_SANDBOX_EXEC_TIMEOUT` son de estos sandboxes; el último es también el límite de `ExecSandbox` en los nodos.

## Ajustes

| Dónde | Variable | Qué hace |
|---|---|---|
| Panel | `NORIX_SANDBOX_RECORDING_DAYS`, `NORIX_SANDBOX_RECORDINGS_MB` | Días y megabytes de las [grabaciones](./sandbox-recordings.md) (30, 512) |
| Panel | `NORIX_SANDBOX_DISK_MB` | Lo que puede escribir cada sandbox |
| Panel | `NORIX_SANDBOX_SNAPSHOT_GB` | Lo que pueden ocupar juntas las copias de una organización (50) |
| Panel | `NORIX_SANDBOX_NODE_LOSS_MINUTES` | Cuánto tarda un sandbox de un nodo perdido en empezar de nuevo en otro, sin sus archivos. 0, por defecto: nunca |
| Panel | `NORIX_SANDBOX_RUNS` | Elementos de [lotes](./sandbox-batches.md) a la vez en una organización (20) |
| Panel | `NORIX_SANDBOX_KITS_DIR` | Una carpeta con más [kits](./hosted-mcp-servers.md#cuánto-vive), o con tu versión de uno |
| Panel | `NORIX_SANDBOX_CPU_FACTOR` | Procesadores de sandboxes por cada procesador de un nodo (16) |
| Panel | `NORIX_SANDBOX_HISTORY_DAYS` | Cuánto se quedan los eventos y los destinos (30) |
| Panel | `NORIX_SANDBOX_DOMAIN` | El dominio de los puertos |
| Panel | `NORIX_E2B` | Con `1`, un programa que usa el SDK de E2B puede usar el panel (apagado) |
| Panel | `NORIX_SANDBOX_AGENTS_DIR` | Una carpeta con tus propios agentes de programación |
| Agent | `NORIX_SANDBOX_DISK_MBPS` | Megabytes por segundo que cada sandbox puede leer, y escribir, en el disco del nodo. 0, por defecto: sin límite |
| Agent | `NORIX_SANDBOX_DNS` | El servidor DNS al que pregunta el agent. Sin él, los del nodo |

## Problemas

| Ves | Entonces |
|---|---|
| "no node can run sandboxes now" | El agent del nodo es de la 1.0.0, o su Docker no responde. [Actualízalo](./nodes-agents.md) |
| "no node has gVisor" después de instalarlo | Mira el registro del agent (`journalctl -u norix-agent`): dice qué no pasó su prueba |
| "no node can limit the internet of a sandbox" | Instala `nftables` en el nodo y ejecuta el agent como servicio, no en un contenedor |
| Un nombre no funciona, y está permitido | El programa puede tener su propio DNS (DNS sobre HTTPS). Usa el del sistema |
