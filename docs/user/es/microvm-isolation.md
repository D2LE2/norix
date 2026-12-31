# Modelo de aislamiento micro-VM (#46)

> **Experimental.** Esta página es sobre apps. El guest ejecuta el programa de la imagen, con las variables de la imagen (#342). Todavía no recibe las variables de la app, y su red la conectas a mano: úsalo solo para probar. Para ejecutar código en el que no confías, usa un [sandbox](./sandboxes.md#micro-vm), que tiene todo eso en una micro-VM.

Norix puede colocar apps en un guest **Cloud Hypervisor** cuando el agente tiene KVM y assets de boot. Los contenedores siguen siendo el runtime por defecto; micro-VM es opt-in con `runtime=microvm`.

## Modelo de amenaza (corto)

| Frontera | Contenedor | Micro-VM |
|---|---|---|
| Kernel del host compartido | Sí | **No** — el guest tiene su kernel |
| Escape por bug de kernel | Alto radio de impacto | Limitado a guest + VMM |
| Hardware | cgroup/namespace | **KVM** (`/dev/kvm`) |
| Arranque en frío | Segundos (pull) | Cientos de ms–segundos (boot + rootfs) |

Ese es el objetivo para código en el que no confías. Hoy, usa contenedores, y solo con código en el que confías.

## Qué necesita un nodo

- `/dev/kvm`. Un servidor alquilado puede no tenerlo: `ls /dev/kvm` te lo dice.
- Cloud Hypervisor **v54 o más nuevo**, y un kernel para los guests. Esto descarga los que Norix tiene probados (Cloud Hypervisor v55.0, Linux 7.2.8), los comprueba y los pone en `/opt/norix/microvm`, donde mira el agent:

```bash
sudo ./scripts/microvm/fetch.sh
```

`NORIX_CLOUD_HYPERVISOR` y `NORIX_MICROVM_KERNEL` eligen otros. [Qué se midió con cada versión](../../adr/ADR-011-sandbox-control-plane-guest-snapshots.md#update-of-2026-12-31-the-version-of-cloud-hypervisor).

## OCI → rootfs

```bash
./scripts/microvm/oci-to-rootfs.sh alpine:3.20 /var/lib/norix/rootfs.ext4 512
```

Requiere docker/nerdctl + e2fsprogs + loop-mount (root/sudo). El script añade `/sbin/norix-init`, que arranca el `ENTRYPOINT` y el `CMD` de la imagen, en su carpeta y con sus variables. El guest termina cuando termina su programa, y el agent lo arranca otra vez.

Si `NORIX_MICROVM_ROOTFS` no está definido, el agente convierte la imagen OCI de la app a `workdir/microvm/<id>/rootfs.ext4`.

## Vida de un guest (#371)

- **En marcha** significa que el hipervisor de ese guest está vivo. Si termina, la app aparece como que no responde y el agent la arranca otra vez en el siguiente ciclo, con el mismo disco.
- Una imagen nueva o un despliegue nuevo reinician el guest: el agent lo para, prepara el disco nuevo al lado del viejo y los cambia cuando está completo. El disco de un guest vivo no se escribe nunca. Lo que el guest escribió en el disco viejo se pierde, como en un contenedor.
- Si la imagen no se puede preparar, el despliegue falla y el guest se queda parado.
- El agent solo para el hipervisor de ese guest. Si su PID es ahora de otro programa, por ejemplo después de reiniciar el servidor, ese programa no recibe ninguna señal.

## Red y logs

- **TAP**: el agente crea `nx…` y se la pasa a Cloud Hypervisor si `ip tuntap` funciona (`CAP_NET_ADMIN`).
- **host_port**: DNAT best-effort con `iptables` hacia `NORIX_MICROVM_GUEST_IP`:`NORIX_MICROVM_GUEST_PORT` (por defecto `192.168.249.2:80`). Hay que bridgear el tap a esa subred.
- **Logs**: `hv.log` se vuelca en `log_lines` observados / UI.

Sin privilegios TAP el guest arranca igual; el agente registra que `host_port` no se publicó.

## Scheduler

`isolation_mode=microvm_required` / `require_kvm` rechaza nodos sin KVM (Sprint 11).

## Smoke / CI

```bash
./test/microvm/smoke.sh                       # sin KVM solo construye el disco, y lo dice
NORIX_REQUIRE_KVM=1 ./test/microvm/smoke.sh   # sin KVM falla
```

La CI usa el segundo: un job en verde arrancó un guest. [Cómo consigue KVM](../../runbooks/CI_KVM_RUNNER.es.md).

## Firecracker (#51)

Congelado: sigue arrancando, y no recibe nada nuevo. `NORIX_MICROVM_HYPERVISOR=firecracker` lo elige. Con `auto`, el agent usa Cloud Hypervisor, y Firecracker solo si es el único instalado.

```bash
sudo ./scripts/microvm/fetch.sh
export NORIX_MICROVM_HYPERVISOR=firecracker
./test/microvm/smoke-firecracker.sh
```

Usa el mismo kernel que Cloud Hypervisor, probado con Firecracker v1.19.0. El agente escribe `firecracker.json` y arranca con `--config-file`, con el mismo ciclo OCI→rootfs / TAP / logs que CH.

## Relacionado

- Firecracker GA: `#51`
- Sandboxes: `#50` / `docs/user/es/sandboxes.md`
