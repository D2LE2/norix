# Modelo de aislamiento micro-VM (#46)

> **Experimental.** El guest arranca, pero todavía no ejecuta el comando de tu imagen ([#342](https://github.com/D2LE2/norix/issues/342)), así que no sirve para una app de verdad. Está previsto para la [v1.3.0](https://github.com/D2LE2/norix/milestone/6).

Norix puede colocar apps en un guest **Cloud Hypervisor** cuando el agente tiene KVM y assets de boot. Los contenedores siguen siendo el runtime por defecto; micro-VM es opt-in con `runtime=microvm`.

## Modelo de amenaza (corto)

| Frontera | Contenedor | Micro-VM |
|---|---|---|
| Kernel del host compartido | Sí | **No** — el guest tiene su kernel |
| Escape por bug de kernel | Alto radio de impacto | Limitado a guest + VMM |
| Hardware | cgroup/namespace | **KVM** (`/dev/kvm`) |
| Arranque en frío | Segundos (pull) | Cientos de ms–segundos (boot + rootfs) |

Ese es el objetivo para código en el que no confías. Hoy, usa contenedores, y solo con código en el que confías.

## Assets de boot

| Asset | Cómo obtenerlo |
|---|---|
| Kernel | `scripts/microvm/fetch-kernel.sh` o `NORIX_MICROVM_KERNEL` |
| Rootfs | `scripts/microvm/oci-to-rootfs.sh <image> out.ext4` o conversión automática en el agente |
| Hypervisor | `cloud-hypervisor` en `PATH` (`NORIX_CLOUD_HYPERVISOR`) |

`images/kernel/**/vmlinux` está en `.gitignore` (binario grande). CI y operadores lo descargan con el script.

## OCI → rootfs

```bash
./scripts/microvm/oci-to-rootfs.sh alpine:3.20 /var/lib/norix/rootfs.ext4 512
```

Requiere docker/nerdctl + e2fsprogs + loop-mount (root/sudo). Si la imagen no tiene PID 1, se inyecta `/sbin/init`.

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

`isolation_mode=microvm_required` / `require_kvm` rechaza nodos sin KVM (Sprint 11). Los sandboxes corren siempre en un contenedor.

## Smoke / CI

```bash
./test/microvm/smoke.sh
```

Siempre construye rootfs + kernel. Solo arranca CH si hay `/dev/kvm` y el binario. Saltar con `SKIP_MICROVM_E2E=1`.

## Firecracker (#51)

`NORIX_MICROVM_HYPERVISOR=firecracker` (o `auto` si `firecracker` está en `PATH`).

```bash
./scripts/microvm/fetch-firecracker-kernel.sh
export NORIX_MICROVM_KERNEL=$PWD/images/kernel/firecracker/vmlinux
export NORIX_MICROVM_HYPERVISOR=firecracker
./test/microvm/smoke-firecracker.sh
```

Firecracker usa un `vmlinux` ELF (no el bzImage de Alpine para CH). El agente escribe `firecracker.json` y arranca con `--config-file`, con el mismo ciclo OCI→rootfs / TAP / logs que CH.

## Relacionado

- Firecracker GA: `#51`
- Sandboxes: `#50` / `docs/user/es/sandboxes.md`
