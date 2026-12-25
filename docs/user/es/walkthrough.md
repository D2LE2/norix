# De un servidor vacío a tu primera aplicación

Instala Norix, despliega una aplicación, ponle un dominio con HTTPS, deshaz un despliegue malo y bórralo todo. Son unos 20 minutos. Necesitas la versión **1.0.0-rc.1** o posterior.

**Necesitas**

- Un servidor Linux (amd64 o arm64) con 2 GB de memoria o más, una IP pública y acceso root. Norix usa [menos de 100 MiB](./footprint.md); la primera instalación además construye dos imágenes.
- Los puertos **80** y **443** abiertos, y libres en el servidor.
- Dos nombres DNS que apunten al servidor, por ejemplo `norix.example.com` para el panel y `web.example.com` para la aplicación.

## 1. Instala

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-rc.1/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0-rc.1 bash -s -- \
      --panel-domain norix.example.com --acme-email tu@example.com
```

El instalador añade Docker si falta y arranca Norix, PostgreSQL, el agent y el proxy. Al final muestra la dirección y un **token de instalación**. Comprueba que responde:

```bash
curl -sf https://norix.example.com/healthz
```

Si el certificado no está listo, espera un minuto y consulta [Solución de problemas](./troubleshooting.md#problemas-de-dns-y-tls).

## 2. Crea el primer administrador

Abre `https://norix.example.com` y escribe tu correo, una contraseña de 12 caracteres o más y el token de instalación. El token evita que otra persona se quede con la cuenta antes que tú. Si lo perdiste, consulta [Primeros pasos](./getting-started.md#1-primer-administrador).

En **Nodos**, el servidor debe estar **online** con **Docker = sí**. El agent puede tardar un minuto.

## 3. Despliega una aplicación

1. **Proyectos** → **Nuevo proyecto** → escribe un nombre.
2. **Nuevo recurso** → **Imagen Docker** → **Configurar**.
3. Nombre `web`, imagen `nginx:1.29-alpine`, puerto `80` → **Crear**.
4. Si la aplicación no arranca sola, pulsa **Deploy**. Espera a que diga `running`.

Para desplegar tu propio código, elige **Repositorio Git público**: consulta [Desplegar](./deploying.md#desplegar-desde-git).

## 4. Añade un dominio

1. **Dominios** → **Añadir dominio**.
2. Elige el proyecto y la aplicación, y escribe `web.example.com`.
3. El estado pasa de `provisioning` a `active`. El certificado es de Let's Encrypt.

```bash
curl -I https://web.example.com     # HTTP/2 200
```

## 5. Cámbiala y vuelve atrás

1. Abre la aplicación → **Configuración**, cambia la imagen a `nginx:1.29-alpine-slim`, guarda y pulsa **Redeploy**. El contenedor antiguo responde hasta que el nuevo está listo.
2. Abre **Despliegues**, elige la anterior y pulsa **Roll back**.

Usa un tag nuevo o un digest en cada versión. Norix no vuelve a descargar un tag que ya tiene, como `latest` ([#373](https://github.com/D2LE2/norix/issues/373)).

## 6. Haz un backup

**Backups** guarda los datos de Norix: usuarios, proyectos y ajustes. **No** guarda los volúmenes ni las bases de datos de tus aplicaciones: consulta [Volúmenes](./volumes.md) y [Bases de datos](./databases.md#backups). Copia también a otro sitio el fichero `.env` de la instalación. Sin sus claves, un backup no puede mostrar tus secretos.

## 7. Borra

Abre la aplicación → **Eliminar**. Sigue en la lista como `deleting` hasta que el servidor confirma que el contenedor ya no existe. Su dominio también se borra. Después puedes borrar el proyecto.

Para comprobar que no queda nada:

```bash
docker ps -a --filter name=norix- --format '{{.Names}}'
```

Solo ves los contenedores del propio Norix.

Para quitar Norix del servidor: [Actualizar y desinstalar](../../UPDATE_AND_UNINSTALL.es.md).

## Siguiente paso

- Más servidores: [Nodos y agents](./nodes-agents.md)
- Desplegar con cada push: [Webhook de GitHub](./deploying.md#webhook-de-push-de-github)
- Qué es estable y qué no: [tabla de madurez](../../../VISION.md#3-honest-status-feature-maturity) (en inglés)
