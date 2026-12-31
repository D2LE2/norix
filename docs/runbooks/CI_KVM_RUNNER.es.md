# La CI que arranca máquinas virtuales

[English](./CI_KVM_RUNNER.md)

Las pruebas de micro-VM arrancan micro-VM de verdad. Los runners de GitHub para Linux (`ubuntu-latest`) tienen `/dev/kvm`, así que no hay un servidor nuestro que pagar, actualizar o proteger ([#471](https://github.com/D2LE2/norix/issues/471)). Comprobado el 31-12-2026: Ubuntu 26.04, 4 procesadores, 16 GB, Intel con KVM anidado, `/dev/vhost-vsock` y Landlock.

## En un job

```yaml
- uses: actions/checkout@v4
- uses: ./.github/actions/require-kvm
```

Deja que el usuario del runner abra `/dev/kvm`, o **falla** con `KVM not available`. Una prueba de micro-VM nunca pasa, ni dice «omitida», sin arrancar una. Además, `microvm-smoke` esconde `/dev/kvm` al final y comprueba que la prueba falla.

## Si GitHub quita KVM

GitHub no lo promete para este uso. Los jobs se ponen en rojo y no se une nada. Entonces:

1. Repite el job: una máquina puede estar rota.
2. Busca un cambio en [las imágenes de los runners](https://github.com/actions/runner-images/releases).
3. Si es para siempre, decide el dueño: un runner más grande de GitHub, o uno nuestro. Uno nuestro tiene que ser **efímero** (`--ephemeral`, una máquina nueva para cada job), correr solo para `main` y para ramas de este repositorio, nunca para forks, y no tener ningún secreto de una release. [Por qué](https://docs.github.com/en/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions#hardening-for-self-hosted-runners).

No quites la comprobación para tener la CI en verde: diría que algo funciona sin que nadie lo haya probado.

## Tiempos

Una micro-VM dentro de la máquina virtual de GitHub es más lenta que en un servidor. Los números de la CI sirven para comparar una versión con otra; no dicen lo rápido que es tu servidor.
