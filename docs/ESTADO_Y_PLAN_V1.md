# Norix: estado de la v1.0.0

**Fecha:** 2026-12-31 · **Versión:** `v1.0.0` · **Siguiente:** [`v1.3.0`](https://github.com/D2LE2/norix/milestone/6)

| Documento | Para qué |
|---|---|
| [`VISION.md`](../VISION.md) | Madurez de cada función (única matriz) y etapas |
| [`PLAN_DE_TRABAJO_ISSUES.md`](./PLAN_DE_TRABAJO_ISSUES.md) | Orden para resolver los issues |
| [`CHANGELOG.md`](../CHANGELOG.md) | Qué cambia en cada versión |
| [Checklist de seguridad](./runbooks/STAGE0_RC1_CHECKLIST.es.md) | Controles de la etapa 0, con su evidencia |
| [Guía de usuario](./user/es/README.md) | Instalar y usar Norix |

---

## 1. Dónde estamos

La v1.0.0 es la primera versión estable: el camino normal funciona y está probado en CI. No todas las funciones son estables: lo dice la tabla de madurez.

| Área | Estado |
|---|---|
| Ciclo de vida de las aplicaciones | Reiniciar Norix no toca los contenedores (#315). Los borrados terminan cuando el servidor lo confirma (#293). Un servidor que vuelve borra las copias viejas (#501) |
| Seguridad (etapa 0) | Checklist completo (#319): RLS en todas las peticiones (#365), límites de inicio de sesión (#366), token de instalación (#368), releases firmados (#378, #540). **No hay auditoría externa** ([#476](https://github.com/D2LE2/norix/issues/476)) |
| Sandboxes (beta) | En una micro-VM, en gVisor o en un contenedor, con las mismas pruebas de ataque en los tres ([modelo de amenazas](./threat-model-sandboxes.md)) |
| Pruebas en CI | Tres nodos (#312), actualización N-1 → N (#313), navegador real (#314), bases de datos (#511), instalación con dominios (#518), memoria y rendimiento (#542) |
| Consumo | Control plane, agent y PostgreSQL con 10 aplicaciones: 118 MiB ([medición](./user/es/footprint.md)) |

### Qué falta para la v1.0.0

Desde el 2026-12-30, la 1.0.0 incluye también lo previsto para la 1.1.0 (sandboxes) y la 1.2.0 (equipos, integraciones y Terraform), y desde el 2026-12-31, lo de la 1.3.0 y la 1.4.0 (micro-VM, copias, plantillas, reglas y escala). Todo se usa desde la CLI y la API, y desde el panel, salvo las pantallas nuevas de los sandboxes. Falta:

- Las pantallas de copias, plantillas, volúmenes, uso y reglas ([#451](https://github.com/D2LE2/norix/issues/451)) y la de elegir micro-VM ([#342](https://github.com/D2LE2/norix/issues/342)), que esperan el visto bueno.
- Probar las micro-VM en un servidor de verdad con KVM: hasta ahora solo se han probado en CI. Y una revisión de seguridad de fuera ([#476](https://github.com/D2LE2/norix/issues/476)).

- Probarla en servidores reales ([#595](https://github.com/D2LE2/norix/issues/595)) y con cuentas reales de GitHub y GitLab ([#327](https://github.com/D2LE2/norix/issues/327)).
- Completar la [checklist de la versión](./runbooks/V1_0_0_RELEASE_GATE.es.md) ([#470](https://github.com/D2LE2/norix/issues/470)).

El detalle, en [`PLAN_DE_TRABAJO_ISSUES.md`](./PLAN_DE_TRABAJO_ISSUES.md).

## 2. Madurez de funcionalidades

Está solo en [`VISION.md` §3](../VISION.md#3-honest-status-feature-maturity), para que no haya dos copias distintas. Una función **Experimental** no se presenta como lista.

## 3. Historia

El código empezó con los sprints S0–S22, ya cerrados: [plan](./archive/sprints/PLAN_SPRINTS_S0_S22.md) y [cierres](./archive/sprints/). Desde entonces el trabajo se organiza en [issues y milestones](../ISSUES.md).

## 4. Comprobación rápida

```bash
curl -s http://127.0.0.1:8000/healthz   # ok
curl -s http://127.0.0.1:8000/status    # versión y estado
```

En desarrollo, el control plane usa el puerto 8080.
