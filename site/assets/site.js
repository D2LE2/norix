const still = matchMedia('(prefers-reduced-motion: reduce)')
const whenSeen = (element, threshold, run) => {
  const seen = new IntersectionObserver((entries) => {
    if (!entries.some((entry) => entry.isIntersecting)) return
    seen.disconnect()
    run()
  }, { threshold })
  seen.observe(element)
}
// Changes the page with a transition when the browser has them.
const morph = (change, type) => {
  if (still.matches || !document.startViewTransition) return Promise.resolve(change())
  if (type) document.documentElement.classList.add(type)
  return document.startViewTransition(change).finished.finally(() => type && document.documentElement.classList.remove(type))
}

// The figures count up when they come into view. The one of the deploy takes its real time: 3.6 s.
const figures = document.querySelectorAll('.size dl > div')
if (figures.length && !still.matches) {
  const run = (figure) => {
    const count = figure.querySelector('.count')
    const end = count.textContent
    const [number] = end.match(/[\d.,]+(?=\D*$)/)
    const decimals = /[.,]\d$/.test(number) ? 1 : 0
    const value = parseFloat(number.replace(',', '.'))
    const real = figure.classList.contains('deploy')
    const duration = real ? value * 1000 : 1800
    const ease = (x) => (real ? x : 1 - (1 - x) ** 3)
    const put = (n) => { count.textContent = end.replace(number, n.toFixed(decimals).replace('.', number.includes(',') ? ',' : '.')) }
    const bar = figure.querySelector('.bar i')
    const full = figure.classList.contains('memory') ? 0.194 : 1
    let begin
    const step = (now) => {
      begin ??= now
      const x = Math.min((now - begin) / duration, 1)
      bar.style.transform = `scaleX(${ease(x) * full})`
      if (x === 1) { count.textContent = end; return }
      put(value * ease(x))
      requestAnimationFrame(step)
    }
    put(0)
    bar.style.transform = 'scaleX(0)'
    return () => requestAnimationFrame(step)
  }
  figures.forEach((figure) => whenSeen(figure, 0.4, run(figure)))
}

// The steps of a deploy, one after another.
const steps = document.querySelector('.flow ol')
if (steps && !still.matches) {
  const again = steps.nextElementSibling
  const wait = (ms) => new Promise((done) => setTimeout(done, ms))
  const play = async () => {
    steps.classList.add('playing')
    for (const step of steps.children) step.className = ''
    await wait(350)
    for (const step of steps.children) {
      step.className = 'now'
      await wait(620)
      step.className = 'done'
      await wait(330)
    }
    steps.classList.remove('playing')
    again.hidden = false
  }
  again.addEventListener('click', play)
  if (steps.getBoundingClientRect().top > innerHeight) steps.classList.add('playing')
  whenSeen(steps, .5, play)
}

// The model of a drain: apps move to the servers in use that have the fewest.
const rack = document.querySelector('.rack')
if (rack) {
  const t = JSON.parse(rack.dataset.text)
  const servers = [...rack.querySelectorAll('.server')]
  const status = rack.querySelector('.status')
  const list = (server) => server.querySelector('ul')
  const say = (s, values = {}) => { status.textContent = s.replace(/\{(\w+)\}/g, (_, k) => values[k]) }

  const place = (app, targets) => {
    const same = (s) => list(s).querySelectorAll(`[data-app="${app.dataset.app}"]`).length
    const [best] = targets.toSorted((a, b) => same(a) - same(b) || list(a).children.length - list(b).children.length)
    list(best).append(app)
  }
  const move = (change) => {
    const apps = [...rack.querySelectorAll('li')]
    const before = apps.map((app) => app.getBoundingClientRect())
    const height = servers[0].offsetHeight
    let turn = 0
    change()
    if (still.matches) return
    apps.forEach((app, i) => {
      const now = app.getBoundingClientRect()
      const x = before[i].left - now.left, y = before[i].top - now.top
      if (!x && !y) return
      // An app that changes server goes up a little on its way. One that only makes room slides.
      const leaves = Math.abs(x) > 1
      const middle = { transform: `translate(${x * .5}px, ${y * .5 - 28}px) scale(1.05)`, boxShadow: '0 1rem 1.5rem -.5rem rgb(16 36 26 / .5)' }
      app.style.zIndex = leaves ? 1 : ''
      app.animate([{ transform: `translate(${x}px, ${y}px)`, easing: 'cubic-bezier(.4,0,.7,.6)' }, ...(leaves ? [middle] : []), { transform: 'none' }],
        { duration: leaves ? 680 : 420, delay: leaves ? 70 * turn++ : 0, easing: 'cubic-bezier(.2,.6,.2,1)', fill: 'backwards' }).onfinish = () => { app.style.zIndex = '' }
    })
    const after = servers.map((s) => s.offsetHeight)[0]
    if (after !== height) rack.querySelector('.servers').animate([{ height: `${height}px` }, { height: `${after}px` }], { duration: 420, easing: 'cubic-bezier(.3,.7,.2,1)' })
  }

  // The first time, the apps arrive as Norix places them: the copies of one app at once, each on its own server.
  if (!still.matches && servers[0].getBoundingClientRect().top > innerHeight) {
    rack.classList.add('waiting')
    whenSeen(rack.querySelector('.servers'), .3, () => {
      rack.classList.remove('waiting')
      const names = [...new Set([...rack.querySelectorAll('li')].map((app) => app.dataset.app))]
      const count = (name) => rack.querySelectorAll(`[data-app="${name}"]`).length
      names.sort((a, b) => count(b) - count(a)).forEach((name, i) => {
        for (const app of rack.querySelectorAll(`[data-app="${name}"]`)) app.animate(
          [{ transform: 'translateY(5rem)', opacity: 0 }, { opacity: 1, offset: .45 }, { transform: 'none', opacity: 1 }],
          { duration: 720, delay: 170 * i, easing: 'cubic-bezier(.2,.75,.2,1)', fill: 'backwards' })
      })
    })
  }

  for (const server of servers) {
    const button = server.querySelector('button')
    const name = server.dataset.server
    button.addEventListener('click', () => {
      if (server.classList.contains('drained')) {
        server.classList.remove('drained')
        move(() => {
          const others = servers.filter((s) => s !== server && !s.classList.contains('drained'))
          for (let from; (from = others.toSorted((a, b) => list(b).children.length - list(a).children.length)[0]) && list(from).children.length > list(server).children.length + 1;) list(server).append(list(from).lastElementChild)
        })
        say(t.returned, { server: name })
      } else {
        const targets = servers.filter((s) => s !== server && !s.classList.contains('drained'))
        if (!targets.length) return say(t.last)
        const apps = [...list(server).children]
        server.classList.add('drained')
        move(() => apps.forEach((app) => place(app, targets)))
        say(t.moved, { server: name, n: apps.length })
      }
      const drained = server.classList.contains('drained')
      button.textContent = drained ? t.back : t.drain
      button.setAttribute('aria-label', `${button.textContent} ${name}`)
    })
  }
}

const viewer = document.querySelector('.viewer')
if (viewer) {
  const thumbs = [...document.querySelectorAll('.open')]
  const big = viewer.querySelector('img')
  let at = 0
  const show = (i) => {
    at = (i + thumbs.length) % thumbs.length
    const img = thumbs[at].querySelector('img')
    big.src = img.src
    big.alt = img.alt
    viewer.querySelector('p').textContent = thumbs[at].parentElement.querySelector('h3').textContent
  }
  const small = () => thumbs[at].querySelector('img')
  // The capture grows from its place in the list, and goes back to it.
  const open = (i) => {
    at = i
    small().style.viewTransitionName = 'shot'
    morph(async () => {
      small().style.viewTransitionName = ''
      show(i)
      viewer.showModal()
      big.style.viewTransitionName = 'shot'
      await big.decode().catch(() => {})
    })
  }
  const close = () => {
    small().scrollIntoView({ block: 'nearest', behavior: 'instant' })
    morph(() => {
      big.style.viewTransitionName = ''
      small().style.viewTransitionName = 'shot'
      viewer.close()
    }).then(() => { small().style.viewTransitionName = '' })
  }
  const go = (by) => {
    show(at + by)
    if (!still.matches) big.animate([{ transform: `translateX(${by * 2.5}rem)`, opacity: 0 }, { transform: 'none', opacity: 1 }], { duration: 260, easing: 'cubic-bezier(.2,.7,.2,1)' })
  }
  thumbs.forEach((thumb, i) => thumb.addEventListener('click', () => open(i)))
  viewer.querySelectorAll('[data-go]').forEach((b) => b.addEventListener('click', () => go(Number(b.dataset.go))))
  viewer.querySelector('[data-close]').addEventListener('click', close)
  viewer.addEventListener('click', (event) => { if (event.target === viewer) close() })
  viewer.addEventListener('cancel', (event) => { event.preventDefault(); close() })
  viewer.addEventListener('close', () => thumbs[at].focus({ preventScroll: true }))
  viewer.addEventListener('keydown', (event) => {
    if (event.key === 'ArrowRight') go(1)
    if (event.key === 'ArrowLeft') go(-1)
  })
  document.querySelectorAll('.theme input').forEach((input) => input.addEventListener('change', () => morph(async () => {
    const images = [...document.querySelectorAll('.open img')]
    for (const img of images) img.src = img.src.replace(/shots\/(dark|light)/, `shots/${input.value}`)
    const visible = images.filter((img) => { const r = img.getBoundingClientRect(); return r.bottom > 0 && r.top < innerHeight })
    // The new captures have to be there before the sweep, but a slow network must not block the page.
    await Promise.race([Promise.allSettled(visible.map((img) => img.decode())), new Promise((done) => setTimeout(done, 1500))])
  }, 'theme-wipe')))
}

// On a phone the list of pages starts closed.
if (matchMedia('(max-width: 56rem)').matches) document.querySelector('.menu details')?.removeAttribute('open')
