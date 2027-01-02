# Un navegador y un escritorio

**English:** [sandbox-browser.md](../sandbox-browser.md)

Un [sandbox](./sandboxes.md) puede tener un **navegador** que mueve Playwright o un asistente, o un **escritorio** pequeño con ventanas. Son como cualquier otro sandbox: separados de tus apps, durante un rato, y solo llegan a los sitios que permites.

Está en **Beta**. Su página en el panel llega después; ahora están en la CLI, la API, los SDK y [los asistentes](./mcp.md).

## Prepararlos

Norix no lleva el navegador dentro: tu servidor lo descarga de Debian la primera vez. Es una vez por proyecto, y tarda unos minutos.

```bash
norix sandbox kit ls
norix sandbox kit prepare browser --project ID_PROYECTO
norix sandbox create --project ID_PROYECTO --name tienda --template browser --allow example.com
```

El navegador necesita 1 GB de memoria, y el escritorio 1,5 GB. Sus plantillas ocupan alrededor de 1 GB de disco. Para tener un navegador más nuevo, prepáralo otra vez: es una versión nueva de la plantilla.

## Con Playwright

**Dentro del sandbox**, el navegador ya está abierto en `http://127.0.0.1:9222`, y Playwright para Python está ahí:

```python
# norix sandbox cp visita.py tienda:/root/ && norix sandbox exec --id tienda -- python3 /root/visita.py
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.connect_over_cdp("http://127.0.0.1:9222")
    page = browser.contexts[0].new_page()
    page.goto("https://example.com")
    page.screenshot(path="/root/pagina.png")
```

**Desde tu ordenador**, pide su dirección y su token:

```bash
norix sandbox kit open --id tienda
```

```python
browser = p.chromium.connect_over_cdp(DIRECCION, headers={"Authorization": f"Bearer {TOKEN}"})
```

**Quien tiene ese token controla el navegador**, con las sesiones que abriste en él. Funciona hasta que el sandbox termina, o hasta `norix sandbox kit close --id tienda`. Va en la cabecera y nunca en la dirección, y una página web no puede usarlo. Puppeteer y otros que hablan CDP también funcionan, si te dejan añadir una cabecera.

## Verlo y usarlo

Sin Playwright, con el ratón y el teclado. Es también como lo hace un asistente:

```bash
norix sandbox screen --id tienda --file tienda.png
norix sandbox input --id tienda --file despues.png "key ctrl+l" "type example.com" "key Return" "wait 1000"
norix sandbox input --id tienda "click 640 400" "scroll 640 400 down 5"
```

| Acción | Qué hace |
|---|---|
| `click X Y`, `double X Y`, `right X Y` | El botón izquierdo una o dos veces, o el derecho |
| `move X Y`, `drag X Y X Y` | Mover el ratón, o arrastrar algo |
| `scroll X Y down 3` | `up`, `down`, `left` o `right` |
| `type TEXTO` | Lo escribe, también con acentos |
| `key Return` | Una tecla, o varias: `ctrl+l`, `alt+Tab` |
| `wait 500` | Espera, en milisegundos |

Los sitios van en píxeles, desde arriba a la izquierda. La pantalla es de 1280 x 800: `--env NORIX_SCREEN=1024x768` en `create` la cambia. En la API son `GetSandboxScreen` y `SendSandboxInput`, y en los SDK `screen` e `input`.

## El escritorio

```bash
norix sandbox kit prepare desktop --project ID_PROYECTO
norix sandbox create --project ID_PROYECTO --name oficina --template desktop
norix sandbox exec --id oficina -- sh -c 'mousepad >/dev/null 2>&1 &'
norix sandbox screen --id oficina
```

Tiene Chromium, un gestor de archivos, un editor de texto y un terminal. Para añadir un programa, ponlo en la plantilla: `norix sandbox kit prepare desktop --project ID_PROYECTO --name dibujo --run "apt-get update && apt-get install -y inkscape"`.

## Conviene saber

- **Una página puede intentar dar órdenes a un asistente.** Lo que dice la pantalla son datos. Dale solo los sitios que necesita, no abras ahí una cuenta importante, y usa [las preguntas a una persona](./sandbox-approvals.md) para lo que no se puede deshacer. La regla sobre comandos no ve lo que se escribe en la pantalla.
- Chromium funciona sin sus propios muros, porque un sandbox no le deja hacerlos: **el muro es el sandbox**. Usa un [micro-VM](./sandboxes.md#aislamiento) para sitios en los que no confías.
- Un sitio bloqueado no se abre. Muchas páginas necesitan más de un nombre: el error de la página, o `norix sandbox destinations --denied`, dice cuáles.
- Las [grabaciones](./sandbox-recordings.md) no tienen la pantalla. Con Playwright, guarda un vídeo con `record_video_dir` después de `playwright install ffmpeg`, o haz capturas.
- Después de pararlo, las ventanas se abren otra vez con el siguiente uso, sin las páginas que había. En un micro-VM, una [pausa](./sandboxes.md#pausar) las conserva.
- No hay sonido ni tarjeta gráfica.

Se probó en la CI con el Chromium de verdad de Debian, en contenedores, gVisor y micro-VM, y no en un servidor real.
