# Repositorios: GitHub, GitLab y Gitea

Conecta tu cuenta una vez en **Repositorios**, y elige los repositorios de una lista, también los privados. Solo el owner y los administradores pueden conectar una.

> **Todavía sin probar con cuentas reales de GitHub y GitLab.** Las pruebas usan un Gitea de verdad, y GitHub y GitLab simulados (#327).

El panel necesita una dirección pública con HTTPS en `NORIX_PUBLIC_URL`, para que puedan avisarle de los cambios.

## GitHub

1. **Repositorios** → **Conectar GitHub**. Para una organización, escribe su nombre.
2. GitHub enseña una App con un nombre como `Norix ABCD1234`. Créala. Es solo para tu panel y tu cuenta.
3. Elige los repositorios, y ya estás otra vez en el panel.

**Elegir repositorios** los cambia después. Para conectar otra cuenta u organización, conecta GitHub otra vez.

La App lee el código, sabe cuándo hay cambios y escribe en los pull requests. No pide permiso para cambiar el código.

Con GitHub Enterprise Server, define `NORIX_GITHUB_URL` en el servidor del panel.

## GitLab y Gitea

1. **Conectar GitLab** o **Conectar Gitea**, y escribe la dirección. También sirve la de tu propio servidor.
2. Crea allí una clave. El formulario tiene un enlace a la página.

| | Permisos de la clave |
|---|---|
| GitLab | `api`. En cada proyecto, tu cuenta tiene que ser al menos *Maintainer* |
| Gitea | `repository` e `issue` de lectura y escritura, `user` de lectura |

Estos permisos también dejan cambiar el código. Norix no lo hace, y la clave nunca sale del panel: para cada repositorio privado, Norix añade una deploy key que solo lee, y los nodos usan esa. Un repositorio privado necesita el SSH del servidor. Cuando caduque una clave, conecta la misma cuenta otra vez con una nueva: las apps se quedan.

Un servidor dentro de una red privada solo funciona si quien lleva el panel lo permite, en el panel y en los nodos:

```bash
NORIX_GIT_SSRF_ALLOWLIST=git.internal.example.com   # o 10.0.0.0/8
```

## Una app nueva

**Nuevo recurso** → **Repositorio Git** enseña tus repositorios y sus ramas. **Pegar un enlace** tiene el formulario sin cuenta. Eliges qué pasa después, y puedes cambiarlo en los **Ajustes** de la app:

- **Cuando subas cambios a esa rama**: desplegar solo, o nada.
- **Cuando abras un pull request**: nada, o crear una [preview](./previews.md). Tiene su propia dirección, y Norix la escribe en el pull request. Funciona en el entorno *Previews*, que no comparte red con los demás, y no tiene las variables de la app. **Un pull request de un fork nunca tiene preview.** Una app por repositorio puede crearlas.

Si escribes otro enlace en los ajustes de la app, deja de seguir el repositorio de la cuenta.

## Desconectar

Las apps siguen funcionando, pero dejan de desplegarse solas. Norix no puede construir las de repositorios privados hasta que conectes la cuenta y los elijas otra vez. Norix quita sus webhooks y sus claves de la cuenta. En GitHub, borra también la App en *Settings → Developer settings → GitHub Apps*.

## Qué se guarda

La clave privada de la App, las claves y los secretos de los webhooks están cifrados con `NORIX_BUILD_SECRETS_KEY`. La API nunca los devuelve. Por qué funciona así: [ADR-012](../../adr/ADR-012-git-providers.md).

## Con la API

`GET` y `POST /api/git/connections`, `DELETE /api/git/connections/<id>`, `GET /api/git/connections/<id>/repositories`, y `GET` y `PUT /api/apps/<id>/git`. La app tiene que existir antes de unirla.
