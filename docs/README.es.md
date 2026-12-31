# Mapa de la documentación

**English:** [`README.md`](./README.md)

Dónde leer y escribir documentación en este repositorio. Para colaborar, empieza por [`CONTRIBUTING.es.md`](../CONTRIBUTING.es.md).

| Para quién | Empieza aquí |
|---|---|
| **Usar Norix** (el panel) | **[Guía de usuario](./user/es/README.md)**, completa en español |
| **Instalar y operar** en un VPS | [`README.es.md`](../README.es.md) · [Instalar](./user/es/install.md) · [Instalación bare](./runbooks/BARE_INSTALL.es.md) |
| **Colaborar y desarrollar** | [`CONTRIBUTING.es.md`](../CONTRIBUTING.es.md) · [Mapa del código](./ESTRUCTURA_Y_ARQUITECTURA.md) |
| **Estado y plan** | [`ESTADO_Y_PLAN_V1.md`](./ESTADO_Y_PLAN_V1.md) · [Orden de los issues](./PLAN_DE_TRABAJO_ISSUES.md) · [`VISION.md`](../VISION.md) e [`ISSUES.md`](../ISSUES.md) (en inglés) |
| **Guías de operación** | [Cuando algo va mal](./runbooks/INCIDENT_RESPONSE.es.md) · [Se ha perdido el servidor del panel](./runbooks/DISASTER_RECOVERY.es.md) · [Objetivos y alertas](./runbooks/SLO.es.md) · [Tres servidores](./runbooks/BETA1_3NODE_INSTALL.md) · [Reinicios y adopción](./runbooks/AGENT_CP_RESTART_ADOPT.es.md) · [Apps atascadas en `deleting`](./runbooks/STUCK_DELETING.es.md) · [Permisos de las migraciones](./runbooks/MIGRATION_PERMISSIONS.es.md) · [Backups y alertas](./runbooks/S7_OPERATIONS.es.md) · [PostgreSQL con réplica](./runbooks/POSTGRES_HA_FAILOVER.es.md) · [Fallos de la prueba multinodo](./runbooks/MULTINODE_E2E_FAILURES.es.md) · [Lista de seguridad](./runbooks/STAGE0_RC1_CHECKLIST.es.md) |
| **Agent en producción** | [`AGENT_PRODUCTION_CHECKLIST.md`](./AGENT_PRODUCTION_CHECKLIST.md) |
| **Arquitectura** | [`ARQUITECTURA_Y_BUENAS_PRACTICAS.md`](./ARQUITECTURA_Y_BUENAS_PRACTICAS.md): dónde está el código y cómo se conectan el panel, el control plane y el agent |
| **Inicio de sesión (TOTP, OIDC, SAML)** | [`AUTH_OIDC_TOTP.es.md`](./AUTH_OIDC_TOTP.es.md) |
| **Seguridad** | [`SECURITY.es.md`](../SECURITY.es.md) · [Modelo de amenazas](./threat-model-s19.md) · [Sandboxes](./threat-model-sandboxes.es.md) |
| **Actualizar y desinstalar** | [`UPDATE_AND_UNINSTALL.es.md`](./UPDATE_AND_UNINSTALL.es.md) · [`UPGRADE.es.md`](./UPGRADE.es.md) |
| **Cada componente** (en inglés) | [`agent/`](../agent/README.md) · [`cli/`](../cli/README.md) · [`control-plane/`](../control-plane/README.md) · [`web/`](../web/README.md) · [`mcp/`](../mcp/README.md) · [`terraform-provider-norix/`](../terraform-provider-norix/README.md) · [`sdk/`](../sdk/typescript/README.md) |
| **Decisiones técnicas** | [Índice con su estado](./adr/README.md): cada una está en un solo idioma, el de quien la escribió |
| **Archivo** | [`archive/`](./archive/README.md): notas antiguas, solo como historia |

## Idioma

- La guía de usuario está completa en inglés y en español. CI lo comprueba.
- Toda página con versión `.es.md` tiene las mismas secciones que la inglesa. CI también lo comprueba.
- El código, sus comentarios, el CHANGELOG y la documentación de cada componente están en inglés.

## Reglas para escribir

- Si un cambio lo nota quien usa Norix, actualiza la guía en los dos idiomas y rellena **Cómo probarlo** en el PR.
- No repitas guías largas en CONTRIBUTING: enlaza al README o a la instalación bare.
- Enlaza los issues de GitHub en vez de copiar listas de tareas en la documentación.
- La tabla de contribuidores del README sale de [contrib.rocks](https://contrib.rocks) y de una lista corta de quienes mantienen el proyecto.
