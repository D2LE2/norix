# A browser and a desktop

**Español:** [es/sandbox-browser.md](./es/sandbox-browser.md)

A [sandbox](./sandboxes.md) can have a **browser** that Playwright or an assistant moves, or a small **desktop** with windows. They are like any other sandbox: apart from your apps, for a while, and they only reach the sites that you allow.

It is **Beta**. Their page in the panel comes later; now they are in the CLI, the API, the SDKs and [the assistants](./mcp.md).

## Prepare them

Norix does not have the browser inside: your server downloads it from Debian the first time. It is once in each project, and it takes a few minutes.

```bash
norix sandbox kit ls
norix sandbox kit prepare browser --project PROJECT_ID
norix sandbox create --project PROJECT_ID --name shop --template browser --allow example.com
```

The browser needs 1 GB of memory, and the desktop 1.5 GB. Their templates take about 1 GB of disk. To have a newer browser, prepare it again: it is a new version of the template.

## With Playwright

**Inside the sandbox**, the browser is already open in `http://127.0.0.1:9222`, and Playwright for Python is there:

```python
# norix sandbox cp visit.py shop:/root/ && norix sandbox exec --id shop -- python3 /root/visit.py
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.connect_over_cdp("http://127.0.0.1:9222")
    page = browser.contexts[0].new_page()
    page.goto("https://example.com")
    page.screenshot(path="/root/page.png")
```

**From your computer**, ask for its address and its token:

```bash
norix sandbox kit open --id shop
```

```python
browser = p.chromium.connect_over_cdp(ADDRESS, headers={"Authorization": f"Bearer {TOKEN}"})
```

**Who has that token controls the browser**, with the sessions that you opened in it. It works until the sandbox ends, or until `norix sandbox kit close --id shop`. It goes in the header and never in the address, and a web page cannot use it. Puppeteer and others that speak CDP work too, if they let you add a header.

## See it and use it

Without Playwright, with the mouse and the keyboard. It is also how an assistant does it:

```bash
norix sandbox screen --id shop --file shop.png
norix sandbox input --id shop --file after.png "key ctrl+l" "type example.com" "key Return" "wait 1000"
norix sandbox input --id shop "click 640 400" "scroll 640 400 down 5"
```

| Action | What it does |
|---|---|
| `click X Y`, `double X Y`, `right X Y` | The left button once or twice, or the right one |
| `move X Y`, `drag X Y X Y` | Move the mouse, or drag something |
| `scroll X Y down 3` | `up`, `down`, `left` or `right` |
| `type TEXT` | Type it, also with accents |
| `key Return` | One key, or several: `ctrl+l`, `alt+Tab` |
| `wait 500` | Wait, in milliseconds |

The places are in pixels, from the top left. The screen is 1280 x 800: `--env NORIX_SCREEN=1024x768` in `create` changes it. In the API they are `GetSandboxScreen` and `SendSandboxInput`, and in the SDKs `screen` and `input`.

## The desktop

```bash
norix sandbox kit prepare desktop --project PROJECT_ID
norix sandbox create --project PROJECT_ID --name office --template desktop
norix sandbox exec --id office -- sh -c 'mousepad >/dev/null 2>&1 &'
norix sandbox screen --id office
```

It has Chromium, a file manager, a text editor and a terminal. To add a program, put it in the template: `norix sandbox kit prepare desktop --project PROJECT_ID --name drawing --run "apt-get update && apt-get install -y inkscape"`.

## Good to know

- **A page can try to give orders to an assistant.** What the screen says is data. Give it only the sites that it needs, do not open there an account that matters, and use [the approvals](./sandbox-approvals.md) for what cannot be undone. The rule about commands does not see what is typed on the screen.
- Chromium runs without its own walls, because a sandbox does not let it make them: **the wall is the sandbox**. Use a [micro-VM](./sandboxes.md#isolation) for sites that you do not trust.
- A blocked site does not open. Many pages need more than one name: the error of the page, or `norix sandbox destinations --denied`, says which ones.
- The [recordings](./sandbox-recordings.md) do not have the screen. With Playwright, save a video with `record_video_dir` after `playwright install ffmpeg`, or take screenshots.
- After a stop, the windows open again with the next use, without the pages that were there. In a micro-VM, a [pause](./sandboxes.md#pause) keeps them.
- There is no sound, and no graphics card.

It was tried in CI with the real Chromium of Debian, in containers, gVisor and micro-VMs, and not on a real server.
