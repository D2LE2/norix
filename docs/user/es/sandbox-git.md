# Código de un repositorio

**English:** [../sandbox-git.md](../sandbox-git.md)

Un [sandbox](./sandboxes.md) puede empezar con el código de un repositorio Git. Cuando el trabajo está hecho, ves qué cambió, y Norix abre una pull request con ello. **El programa propone, y una persona decide qué entra.**

Está en **Beta**. Su página en el panel llega más adelante; ahora está en la CLI, la API, los SDK y [los asistentes](./mcp.md).

## Empezar

```bash
norix sandbox create --project PROJECT_ID --name fix --template node --git acme/web
norix sandbox exec --id fix --cwd /root/web -- sh -c 'npm ci && npm test'
# … un agente, o tú, cambiáis el código …
norix sandbox git diff --id fix --stat
norix sandbox git diff --id fix
norix sandbox git propose --id fix --title "Corregir la fecha de las facturas"
```

- `--git` es `dueño/nombre` de una cuenta de GitHub, GitLab o Gitea conectada en [Repositorios](./git-providers.md), o la dirección de un repositorio público.
- `--git-ref` es una rama, una etiqueta o un commit. Sin él, la rama principal. `--git-path` es adónde va el código: aquí `/root/web`.
- Solo llega el último commit, sin su historia, sus submódulos ni los archivos de Git LFS.

## Dónde están las claves

- **Ninguna clave entra en el sandbox**, ni para leer ni para escribir. El panel descarga el código y pone ahí los archivos. Con GitHub usa una clave que solo vale para ese repositorio, y la termina cuando tiene el código.
- Así que `git push` no funciona dentro. La dirección del repositorio está, sin clave.
- Para abrir una pull request, el panel toma solo los cambios, los aplica en una copia suya y envía un commit a una **rama nueva**. Nunca cambia una que ya existe.

## La pull request

- Tiene todo lo que cambió desde el principio, también lo que el programa metió en commits, y sin lo que dice `.gitignore`.
- La rama es `norix/` y el nombre del sandbox, o `--branch`. Va a la rama de la que salió el sandbox, o a `--into`.
- **Los archivos que arrancan algo solos se rechazan**, como `.github/workflows` o `.gitlab-ci.yml`: tu servidor los ejecuta en cuanto existe la rama, quizá con tus secretos. Míralos, y entonces usa `--allow-work`. Un asistente no puede.
- Mira también el resto antes de dejar que tu CI lo ejecute. Un cambio en `package.json`, un `Makefile` o una prueba también se ejecuta ahí.
- **Con GitHub**, la App que creó Norix solo puede leer el código. Para abrir pull requests, dale *Contents: Read and write* en sus ajustes de GitHub, **Permissions & events**, y acéptalo en su instalación. Aun así, cada clave que pide Norix es solo para lo que hace en ese momento.
- Con GitLab y Gitea, la clave de la cuenta necesita permiso para escribir en el repositorio y abrir merge requests.

## Paquetes ya listos

Para no descargar los mismos paquetes cada vez:

- **Una [plantilla](./sandboxes.md#plantillas)** que los tenga: `norix sandbox template build --project PROJECT_ID --name web --from node --run 'npm install -g pnpm typescript'`. Después, `--template web --git acme/web`.
- **Un [volumen](./sandboxes.md#volúmenes)** para la caché de los paquetes: `--volume npm:/root/.npm`, o `/root/.cache/pip` para Python. Lo tiene un sandbox cada vez.

## Si algo falla

- **"is not in an account of Repositories".** Conecta la cuenta, o elige el repositorio en los ajustes de la App en GitHub.
- **"could not be downloaded".** Dice lo que dijo Git. El sandbox no se crea.
- **"has more than 100 MB, and the sandbox has no git".** Sin Git en el sandbox, el panel compara los archivos él mismo, y solo hasta ahí. Usa una plantilla con Git, por ejemplo con `--run 'apk add git'`.
- **"the changes have more than 10 MB".** Hay algo que debería estar en `.gitignore`.
- **"the branch … is in the repository, and its pull request could not be opened".** Ábrela a mano en tu servidor.

En la API: `git` en `CreateSandbox`, `GetSandboxDiff` y `OpenSandboxPullRequest`. En los SDK: `git`, `diff` y `open_pull_request`.

Se ha probado con un Gitea simulado y el Git de verdad, y no con una cuenta de GitHub, GitLab o Gitea.
