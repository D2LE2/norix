# Cuando algo va mal

[English](./INCIDENT_RESPONSE.md)

Para cualquier incidente de una instalación de Norix. Qué significa cada alerta y qué mirar está en [`SLO.es.md`](./SLO.es.md). Un problema de seguridad del propio Norix va a [`SECURITY.es.md`](../../SECURITY.es.md), nunca a un issue público.

## Cómo de grave es

| Nivel | Qué pasa | Ejemplos | Empezar |
|---|---|---|---|
| **1** | Los usuarios pierden servicio o datos, o alguien puede ver lo que no debe | Apps caídas en un nodo, una base de datos perdida, un token filtrado | Ya, a cualquier hora |
| **2** | Las apps responden, pero no se pueden gestionar | El panel está caído, fallan todos los despliegues | En una hora |
| **3** | Falla una cosa y hay otra manera de hacerla | Una app no se despliega, no hay copia reciente | El siguiente día laborable |

Si dudas, elige el más grave. Luego puedes bajarlo.

## Quién hace qué

En un equipo pequeño una persona tiene todos los papeles. Decid en voz alta quién tiene cada uno.

- **Quien dirige**: decide y pide ayuda. No escribe comandos si hay otra persona para eso.
- **Las manos**: la única persona que cambia los servidores. Dice cada cambio antes de hacerlo.
- **La voz**: escribe a las personas afectadas: qué falla, qué funciona y cuándo llega el siguiente mensaje, aunque no haya novedades.

## Pasos

1. Apunta la hora, lo que ves y el nivel.
2. **Para el daño antes de buscar la causa.** Vuelve a la versión anterior, aparta el nodo o revoca el token.
3. Antes de cambiar algo, guarda las pruebas: los logs del panel y del agent (`docker logs norix-control-plane-1 > panel.log 2>&1`) y la auditoría, que se descarga en **Acceso**.
4. Si puede haber pérdida de datos, haz una copia de lo que queda antes de tocarlo.
5. Si se ha perdido el servidor del panel: [`DISASTER_RECOVERY.es.md`](./DISASTER_RECOVERY.es.md).
6. Cuando vuelva a funcionar, vigílalo 30 minutos antes de cerrarlo.
7. En los niveles 1 y 2, escribe el postmortem en los 5 días siguientes.

Si se ha filtrado un secreto: revoca los tokens en **Acceso**, cambia las variables que alguien haya podido leer y despliega otra vez esas apps. Cambiar `NORIX_BUILD_SECRETS_KEY` necesita más pasos: [`S7_OPERATIONS.es.md`](./S7_OPERATIONS.es.md).

## Postmortem

Busca qué permitió el fallo, no quién lo hizo. Quita los secretos y los nombres de clientes antes de compartirlo. Un ejemplo real: [el simulacro de 2026-12](./DISASTER_RECOVERY.es.md#el-simulacro-de-2026-12).

```markdown
# <fecha>: <qué pasó, en una frase>

- Nivel, inicio, detección, fin:
- A quién afectó, y cómo:
- Datos perdidos:

## Tiempos
- hh:mm  qué pasó, o qué hizo alguien

## Causas
Qué falló, y por qué nada lo paró antes.

## Qué fue bien y qué no

## Cambios
| Qué | Quién | Hasta cuándo |
|---|---|---|
```
