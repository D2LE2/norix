# Modelo de amenazas de los sandboxes

Qué puede salir mal cuando Norix ejecuta código en el que nadie confía, qué lo detiene y qué prueba lo comprueba (#419). La guía para las personas es [Sandboxes](./user/es/sandboxes.md); esta página es para quien cambia el código o decide si le basta.

## Quién ataca y qué quiere

| Quién | Tiene | Quiere |
|---|---|---|
| El código de un sandbox | Root dentro de su sandbox, y tiempo | El nodo, otros sandboxes, la red privada, el panel, o pararlos |
| Alguien con la dirección de un puerto | Un navegador | El puerto de otro sandbox, o una sesión del panel |
| Un miembro u otra organización | Una cuenta del panel | Sandboxes que no son suyos |
| Un cliente lento o que se va | Una conexión | Dejar programas en marcha, o llenar la memoria del panel |

Confiamos en: los administradores de la organización, que ya pueden ejecutar lo que quieran en sus nodos; el servidor del panel; el agent; Docker, gVisor y el kernel del nodo.

## Qué los detiene

| Ataque | Qué lo detiene | Dónde | Prueba |
|---|---|---|---|
| Salir con una llamada al kernel | gVisor responde a las llamadas. En un contenedor, solo seccomp y menos permisos: no basta, y la guía lo dice | `agent/src/sandbox.rs` | `TestLiveSandboxIsolationIsNeverLower`, `TestLiveHostileCannotGetPower` |
| Salir de una micro-VM | Tiene un kernel propio, y sus programas tienen en él los mismos pocos permisos. Alrededor, el hipervisor es otro usuario sin permisos, que solo ve sus dos discos, KVM y su tarjeta de red, con el filtro de llamadas al sistema de Cloud Hypervisor, y con Landlock: de lo poco que ve, solo abre sus propios archivos, y el kernel y la imagen solo para leer | `agent/src/vm.rs`, `guest/` | `TestLiveHostileCannotGetPower`, y el hipervisor al que se le piden otros archivos en `test/smoke/sandboxes.sh` |
| Usar la dirección de otro sandbox, desde una micro-VM | Su kernel podría intentarlo. El puente del nodo tira lo que no lleva la dirección de esa tarjeta, y no pasa nada entre dos tarjetas | `sandbox_net.rs` | `a_micro_vm_has_one_address` |
| Dar órdenes al guest | Solo responde al servidor. Lo que responde son datos: los tamaños tienen un límite, y sus textos se limpian | `guest/src/boot.rs`, `vm.rs` | `an_answer_of_a_guest_is_only_data`, `random_bytes_do_no_harm` |
| Recibir menos aislamiento del pedido | El panel elige el nivel y el agent rechaza otro. Un nodo ofrece gVisor solo después de ejecutar un programa en él | `sandbox_nodes.go`, `sandbox.rs` | `TestChooseSandboxNode` |
| Conseguir poderes dentro | Seis capacidades, `no-new-privileges`, sin dispositivos ni carpetas del servidor | `sandbox.rs` | `TestLiveHostileCannotGetPower` |
| Llegar al nodo, al panel o a la red privada | nftables en el nodo: todo cerrado, y los rangos privados antes de cualquier permiso. Se rechaza después de que Docker cambie la dirección, así que un puerto publicado no lo abre | `agent/src/sandbox_net.rs` | `TestLiveSandboxNetwork`, `TestLiveSandboxInternet` |
| Llegar a otro sandbox | El puente no pasa nada entre ellos | `sandbox_net.rs` | `TestLiveSandboxesDoNotSeeEachOther` |
| Usar la dirección de otro sandbox | Sin `NET_ADMIN` ni `NET_RAW` | `sandbox.rs` | `TestLiveHostileCannotGetPower` |
| Sacar datos en los nombres del DNS | Un nombre no permitido nunca se pregunta fuera | `sandbox_net.rs` | `a_name_that_is_not_allowed_is_never_asked` |
| Enviar una respuesta falsa del DNS, para abrir otra dirección | La pregunta sale con un número que el sandbox no conoce, y la respuesta tiene que tener el mismo nombre | `sandbox_net.rs` | `the_sandbox_does_not_choose_the_number_of_a_question` |
| Un nombre público con una dirección privada | Los rangos privados también están cerrados para los nombres | `sandbox_net.rs` | `TestLiveSandboxInternet` (`rebind.test`) |
| Parar el nodo: memoria, procesadores, procesos, disco | Límites del contenedor, y una mirada al disco cada 15 segundos | `sandbox.rs` | `TestLiveHostileCannotStopTheNode`, `TestLiveSandboxOverItsDisk` |
| Llenar con salida la memoria del panel o del agent | Cada canal se detiene tras 256 KiB que nadie ha leído | `sandboxhub/hub.go`, `sandbox_channel.rs` | `TestTheWindow` |
| Mentir en las respuestas: nombres, tamaños, programas falsos | El panel lee números y los comprueba; una ruta es solo texto; un archivo se envía como descarga, nunca como página | `sandbox_files.go` | `TestLiveHostileAnswers` |
| Cambiar un programa del servidor con una variable | Los comandos arrancan con la API de Docker: una variable como `LD_PRELOAD` nunca llega a un programa del servidor | `sandbox_channel.rs` | `TestLiveSandboxCommands` |
| Robar la sesión del panel desde un puerto | Otro dominio. Los tokens y la cookie de Norix se quitan antes de que entre la petición, y la cookie de una respuesta se queda en su dirección | `sandbox_ports.go` | `TestLiveSandboxPorts` |
| Seguir en un puerto después de cerrarlo, o de cambiar su token | El panel lo mira otra vez cada 10 segundos y termina la visita | `sandbox_ports.go` | `TestLiveSandboxClosedPortEndsItsVisits` |
| Leer secretos | Cifrados en la base de datos, nunca en una respuesta, la imagen, la descripción ni el registro | `sandbox_nodes.go` | `TestLiveSandboxSecrets` |
| Ver o usar el sandbox de otra organización | La misma comprobación que el resto de la API, y seguridad por filas. La respuesta es la misma que para uno que no existe | `sandbox.go` | `TestAnotherOrganizationLearnsNothing` |
| Quedarse después del final | El agent lo para a su hora, también sin el panel, y quita lo que no está en la lista del panel | `sandbox.rs` | `test/smoke/sandboxes.sh` |
| Leer la clave de un modelo, o gastar sin fin | El nodo pone la clave y cuenta lo que dice el proveedor. Un presupuesto acabado rechaza la siguiente petición, y lo que nadie pudo contar nunca es un cero | `sandbox_models.rs`, `db/sandbox_models.go` | `TestLiveSandboxModel`, `TestSandboxModels` (#486) |
| Contestar su propia pregunta | Solo una persona con su sesión dice que sí a un comando, y un token de acceso no puede quitar una regla. Sin respuesta es un no | `db/sandbox_holds.go`, `sandbox_policies.go` | `TestLiveSandboxHolds`, `TestSandboxHolds` (#490) |
| Dejar un secreto en una grabación o una traza | El nodo quita los que conoce antes de que salga nada, y una traza no lleva argumentos, preguntas ni respuestas | `sandbox_recording.rs`, `sandbox_spans.rs` | `TestLiveSandboxRecordings`, `TestLiveSandboxTraces` (#489) |
| Entrar en la sesión de otros | Solo pasan las direcciones de la misma sesión, en nftables y en el puente de las micro-VM, y sus nombres son solo para ellos | `sandbox_net.rs` | `TestLiveSandboxSessions` (#488) |
| Ejecutar algo en el panel con un repositorio | Lo que viene de un sandbox es texto o archivos: no se sigue ningún enlace, nada llega a `.git`, y git no ejecuta ningún hook. Las claves nunca entran | `gitrepo/publish.go` | `TestNothingGoesThroughALink`, `TestLiveSandboxGit` (#492) |
| Arrancar trabajo en el servidor del repositorio | Los archivos que arrancan algo solos, como los de CI, se rechazan hasta que una persona los acepta | `gitrepo/publish.go` | `TestStartsWork` (#492) |
| Usar un webhook de otro, o enviar el mismo otra vez | Su propio secreto, que no está en la dirección, y la misma respuesta para una firma mala y para uno que no existe. Una entrega se ejecuta una vez | `sandbox_triggers.go` | `TestSignedDelivery`, `TestSandboxTriggerHook` (#495) |
| Meter una orden en los datos de un webhook | Lo que llega está en la entrada estándar y en variables, y nunca en la orden | `db/sandbox_triggers.go` | `TestSandboxTriggerHook` (#495) |
| Una cola que quiere parar el panel | Cada tamaño tiene un límite, y su dirección no puede ser la del panel ni la de una nube | `natsstream` | `TestBadServers` (#495) |
| Ocupar todo el servidor con muchos sandboxes | Un lote deja libre un cuarto de cada nodo, y una organización tiene un límite para todos | `db/sandbox_batches.go`, `sandbox_nodes.go` | `TestSandboxBatches`, `TestSpareSandbox` (#494) |
| Usar el navegador, el escritorio o el servidor MCP de otro sandbox | Un token solo para ese, solo en una cabecera. Una página web no puede pedir nada, y ninguna respuesta es una página | `sandbox_kits.go` | `TestLiveSandboxKits` (#439, #440, #493) |

`test/smoke/sandboxes.sh` ejecuta las pruebas reales tres veces en CI: en contenedores, en gVisor y en micro-VM. Un fallo impide unir los cambios y, por tanto, publicar.

## Lo que aceptamos

- **Un agujero nuevo en gVisor o en el kernel.** Es una barrera, no dos. Para código de personas que quieren atacarte, da a los sandboxes nodos propios y actualiza gVisor (`scripts/install-gvisor.sh` tiene la versión).
- **Canales a través del hardware** (Spectre y otros), y medir lo que hacen los vecinos.
- **El número de archivos.** Norix limita los bytes y no cuántos archivos hay: muchos vacíos pueden gastar todos los inodos del disco del nodo.
- **Las cookies entre sandboxes.** Una página puede dejar con su propio código una cookie para todo el dominio de los puertos, y el navegador la envía a los demás sandboxes. No ve las cookies de los otros ni impide el acceso de Norix, pero la app de otro sandbox no debe fiarse de una cookie solo porque esté.
- **Destinos que nadie ve.** De un sandbox que intenta miles de direcciones solo se apuntan 600 de golpe y 50 más por minuto. Norix dice que parece un escaneo, las listas de los demás siguen completas y las reglas funcionan igual. Solo más de 30 sandboxes de un mismo nodo que lo hagan a la vez podrían llenar la lista del nodo.
- **La cuota, con muchas peticiones a la vez.** Se mira antes de guardar el sandbox, así que varias peticiones de la misma organización en el mismo momento pueden pasarla un poco. Quien puede hacerlo también puede cambiar la cuota.
- **Lo que se permitió.** Un sandbox puede enviar cualquier cosa a una dirección que abriste, y una CDN tiene muchos sitios en una dirección. La clave de una API no tiene que estar dentro: puede ponerla el nodo (#435). Lo que hay dentro sigue pudiendo usarla, para los métodos y rutas que permitiste.
- **El modelo de un sandbox (#486).** Quien está dentro puede gastar su presupuesto, y no puede leer su clave: la clave está en la memoria del nodo solo mientras se contesta una petición. Solo pasan las peticiones cuyo uso se puede contar. Lo que se usó lo dice el nodo, así que quien controla un nodo puede mentir sobre sus propios sandboxes, y tiene las claves de los modelos que usan.
- **Un comando que espera a una persona (#490).** La regla mira el texto que llega por la API, así que un programa de dentro puede hacer lo mismo sin preguntar. Una dirección y una clave sí esperan siempre: están fuera, en el nodo.
- **Chromium sin sus propios muros (#439).** Un sandbox no le deja hacerlos, así que un agujero del navegador solo tiene delante el muro del sandbox. Lo que dice una página también puede intentar dar órdenes a un asistente.
- **Una organización puede buscar colas en la red privada del panel (#495).** Un disparador puede leer una que esté ahí, que es lo que casi todos necesitan, y su error no dice qué encontró. El tiempo de la respuesta sí puede.
- **El agent es root en su nodo** y habla con Docker. Quien controla el panel controla los nodos ([ADR-004](./adr/ADR-004-agent-auth.md)).
- **Todavía no lo ha revisado nadie de fuera** (#476).

Una micro-VM pone dos barreras, su kernel y su hipervisor. Un agujero nuevo en KVM o en los dispositivos de Cloud Hypervisor sigue siendo posible, y nadie de fuera lo ha revisado. Landlock (#789) limita archivos: no la red, que cierran otras reglas, ni protege de un agujero en el kernel del servidor. Un servidor con un Linux anterior al 6.2 funciona sin esta capa, y su nodo lo dice. La CI arranca micro-VM de verdad, con KVM dentro de la máquina virtual de GitHub; todavía no se ha probado en servidores reales.

Si encuentras una salida, no la escribas en un issue: [SECURITY.es.md](../SECURITY.es.md).
