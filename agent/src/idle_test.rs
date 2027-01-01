use super::*;

use std::sync::atomic::AtomicBool;

/// Containers that are only tasks: each one answers `ok`, or repeats what it hears after `hold`.
#[derive(Clone, Default)]
struct Fake(Arc<Mutex<Engines>>);

#[derive(Default)]
struct Engines {
    running: HashMap<String, (u16, JoinHandle<()>)>,
    starts: usize,
    stops: usize,
    /// It ends as soon as it starts.
    broken: bool,
    slow_start: Duration,
    slow_stop: Duration,
    /// It was stopped with somebody inside.
    cut: bool,
}

impl Fake {
    fn with<T>(&self, f: impl FnOnce(&mut Engines) -> T) -> T {
        f(&mut self.0.lock().unwrap())
    }

    fn up(&self) -> bool {
        self.with(|e| !e.running.is_empty())
    }

    fn starts(&self) -> usize {
        self.with(|e| e.starts)
    }
}

impl Engine for Fake {
    async fn start(&self, id: &str) -> Result<()> {
        let (slow, broken) = self.with(|e| {
            e.starts += 1;
            (e.slow_start, e.broken)
        });
        if broken {
            return Ok(());
        }
        let listener = TcpListener::bind("127.0.0.1:0").await?;
        let port = listener.local_addr()?.port();
        let fake = self.clone();
        let task = tokio::spawn(async move {
            sleep(slow).await;
            let inside = Arc::new(AtomicUsize::new(0));
            struct Cut(Fake, Arc<AtomicUsize>);
            impl Drop for Cut {
                fn drop(&mut self) {
                    let busy = self.1.load(Ordering::SeqCst) > 0;
                    self.0
                         .0
                        .try_lock()
                        .map(|mut e| e.cut |= busy)
                        .unwrap_or(());
                }
            }
            let _cut = Cut(fake, Arc::clone(&inside));
            loop {
                let (mut client, _) = listener.accept().await.unwrap();
                let inside = Arc::clone(&inside);
                inside.fetch_add(1, Ordering::SeqCst);
                tokio::spawn(async move {
                    let mut heard = [0; 1024];
                    let read = client.read(&mut heard).await.unwrap_or(0);
                    if heard.starts_with(b"hold") {
                        let _ = client.write_all(&heard[..read]).await;
                        while let Ok(read @ 1..) = client.read(&mut heard).await {
                            let _ = client.write_all(&heard[..read]).await;
                        }
                    } else if read > 0 {
                        let answer =
                            "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok";
                        let _ = client.write_all(answer.as_bytes()).await;
                    }
                    drop(client);
                    inside.fetch_sub(1, Ordering::SeqCst);
                });
            }
        });
        self.with(|e| e.running.insert(id.to_string(), (port, task)));
        Ok(())
    }

    async fn stop(&self, id: &str) -> Result<()> {
        sleep(self.with(|e| e.slow_stop)).await;
        let was = self.with(|e| {
            e.stops += 1;
            e.running.remove(id)
        });
        if let Some((_, task)) = was {
            task.abort();
            let _ = task.await;
        }
        Ok(())
    }

    async fn running(&self, id: &str) -> Result<(u16, i64)> {
        let port = self.with(|e| e.running.get(id).map(|(port, _)| *port));
        Ok((port.context("the app ended with the code 1")?, 0))
    }

    async fn healthy(&self, _app: &Saved, port: u16) -> bool {
        timeout(
            Duration::from_millis(100),
            visit(port, "GET / HTTP/1.1\r\n\r\n"),
        )
        .await
        .is_ok_and(|answer| answer.ends_with("ok"))
    }
}

const SHORT: Times = Times {
    wait: Duration::from_millis(1500),
    give_up: Duration::from_secs(4),
    retry: Duration::from_millis(700),
    silence: Duration::from_millis(300),
    poll: Duration::from_millis(10),
};

struct Home {
    dir: PathBuf,
    fake: Fake,
    doors: Arc<Doors<Fake>>,
    watch: JoinHandle<()>,
    port: u16,
}

impl Drop for Home {
    fn drop(&mut self) {
        self.watch.abort();
        let _ = std::fs::remove_dir_all(&self.dir);
    }
}

fn app(port: u16) -> DesiredWorkload {
    DesiredWorkload {
        id: "replica".into(),
        host_port: port.into(),
        idle_seconds: 1,
        ..Default::default()
    }
}

impl Home {
    async fn new() -> Self {
        static NUMBER: AtomicUsize = AtomicUsize::new(0);
        let number = NUMBER.fetch_add(1, Ordering::Relaxed);
        let dir = std::env::temp_dir().join(format!("norix-idle-{}-{number}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let free = std::net::TcpListener::bind("0.0.0.0:0").unwrap();
        let port = free.local_addr().unwrap().port();
        drop(free);
        let fake = Fake::default();
        let doors = Arc::new(Doors::new(fake.clone(), &dir, SHORT));
        doors.prepare(&app(port)).await.unwrap();
        fake.start("one").await.unwrap();
        doors.attach(port.into(), "one").await.unwrap();
        fake.with(|e| e.starts = 0);
        let watch = tokio::spawn(Arc::clone(&doors).watch());
        Self {
            dir,
            fake,
            doors,
            watch,
            port,
        }
    }

    fn phase(&self) -> Phase {
        self.doors.phase(self.port.into()).unwrap()
    }

    async fn until(&self, phase: Phase) {
        for _ in 0..500 {
            if self.phase() == phase {
                return;
            }
            sleep(Duration::from_millis(10)).await;
        }
        panic!("it is {:?}, and not {phase:?}", self.phase());
    }

    async fn get(&self) -> String {
        visit(self.port, "GET / HTTP/1.1\r\nHost: a\r\n\r\n").await
    }
}

async fn visit(port: u16, says: &str) -> String {
    let mut out = String::new();
    if let Ok(mut stream) = TcpStream::connect(("127.0.0.1", port)).await {
        let _ = stream.write_all(says.as_bytes()).await;
        let _ = stream.read_to_string(&mut out).await;
    }
    out
}

#[tokio::test]
async fn it_sleeps_without_visits_and_many_at_once_start_it_once() {
    let home = Home::new().await;
    assert!(home.get().await.ends_with("ok"));
    home.until(Phase::Asleep).await;
    assert!(!home.fake.up());
    assert_eq!(home.fake.starts(), 0);

    home.fake
        .with(|e| e.slow_start = Duration::from_millis(300));
    let visits = (0..100).map(|_| home.get());
    let answers = futures_util::future::join_all(visits).await;
    assert_eq!(
        answers.iter().filter(|one| one.ends_with("ok")).count(),
        100
    );
    assert_eq!(home.fake.starts(), 1);
    let report = home.doors.report(home.port.into()).unwrap();
    assert_eq!((report.state.as_str(), report.wakes_today), ("awake", 1));
    assert!((300..1500).contains(&report.last_wake_ms), "{report:?}");
}

/// The hardest moment: again and again, a visit comes just when the app is going to stop.
#[tokio::test]
async fn a_visit_while_it_stops_is_not_lost() {
    let home = Home::new().await;
    home.fake.with(|e| e.slow_stop = Duration::from_millis(60));
    let wrong = Arc::new(AtomicBool::new(false));
    for turn in 0..6 {
        home.until(Phase::Awake).await;
        while home.phase() == Phase::Awake {
            sleep(Duration::from_millis(1)).await;
        }
        sleep(Duration::from_millis(turn * 12)).await;
        if !home.get().await.ends_with("ok") {
            wrong.store(true, Ordering::Relaxed);
        }
    }
    assert!(!wrong.load(Ordering::Relaxed));
    assert!(!home.fake.with(|e| e.cut));
}

#[tokio::test]
async fn an_open_connection_keeps_it_on() {
    let home = Home::new().await;
    let mut long = TcpStream::connect(("127.0.0.1", home.port)).await.unwrap();
    long.write_all(b"hold").await.unwrap();
    sleep(Duration::from_millis(2500)).await;
    assert_eq!(home.phase(), Phase::Awake);
    let mut heard = [0; 4];
    long.read_exact(&mut heard).await.unwrap();
    long.write_all(b"more").await.unwrap();
    long.read_exact(&mut heard).await.unwrap();
    assert_eq!(&heard, b"more");
    drop(long);
    home.until(Phase::Asleep).await;
    assert!(!home.fake.with(|e| e.cut));
}

#[tokio::test]
async fn who_says_nothing_wakes_nobody() {
    let home = Home::new().await;
    home.until(Phase::Asleep).await;
    assert_eq!(visit(home.port, "").await, "");
    let silent = TcpStream::connect(("127.0.0.1", home.port)).await.unwrap();
    sleep(Duration::from_millis(500)).await;
    drop(silent);
    assert_eq!((home.phase(), home.fake.starts()), (Phase::Asleep, 0));

    // And it does not take the place of who wants the app.
    assert!(home.doors.most > WAITING);
    let silent = (0..WAITING).map(|_| TcpStream::connect(("127.0.0.1", home.port)));
    let silent = futures_util::future::join_all(silent).await;
    assert!(home.get().await.ends_with("ok"));
    drop(silent);
}

#[tokio::test]
async fn an_app_that_does_not_start_gives_a_clear_error_and_is_not_tried_all_the_time() {
    let home = Home::new().await;
    home.until(Phase::Asleep).await;
    home.fake.with(|e| e.broken = true);
    for _ in 0..20 {
        let answer = home.get().await;
        assert!(answer.starts_with("HTTP/1.1 503 "), "{answer}");
        assert!(answer.contains("\r\nRetry-After: 60\r\n"), "{answer}");
        assert!(!answer.to_lowercase().contains("norix") && !answer.contains("code 1"));
    }
    assert_eq!(home.fake.starts(), 1);
    let report = home.doors.report(home.port.into()).unwrap();
    assert_eq!(report.state, "failed");
    assert!(report.error.contains("code 1"), "{report:?}");

    home.fake.with(|e| e.broken = false);
    sleep(SHORT.retry).await;
    assert!(home.get().await.ends_with("ok"));
    let report = home.doors.report(home.port.into()).unwrap();
    assert_eq!(
        (report.state.as_str(), report.error.as_str()),
        ("awake", "")
    );
}

#[tokio::test]
async fn a_slow_app_is_ready_for_the_next_visits() {
    let home = Home::new().await;
    home.until(Phase::Asleep).await;
    home.fake
        .with(|e| e.slow_start = Duration::from_millis(2200));
    let began = Instant::now();
    assert!(home.get().await.starts_with("HTTP/1.1 503 "));
    assert!(began.elapsed() < Duration::from_millis(2100));
    home.until(Phase::Awake).await;
    assert!(home.get().await.ends_with("ok"));
    assert_eq!(home.fake.starts(), 1);
}

#[tokio::test]
async fn nobody_wakes_an_app_that_a_person_stopped() {
    let home = Home::new().await;
    home.until(Phase::Asleep).await;
    home.fake
        .with(|e| e.slow_start = Duration::from_millis(400));
    // Also with a visit that is waking it in that moment.
    let (answer, ()) = tokio::join!(home.get(), async {
        home.until(Phase::Waking).await;
        home.doors.close(home.port.into()).await;
        home.fake.stop("one").await.unwrap();
    });
    assert!(!answer.ends_with("ok"));
    sleep(Duration::from_millis(600)).await;
    assert!(!home.fake.up());
    assert!(TcpStream::connect(("127.0.0.1", home.port)).await.is_err());
    std::net::TcpListener::bind(("0.0.0.0", home.port)).unwrap();
}

#[tokio::test]
async fn after_the_agent_starts_again_it_is_still_asleep_and_wakes_up() {
    let mut home = Home::new().await;
    home.get().await;
    home.until(Phase::Asleep).await;
    for turn in 0..2 {
        // The old process is gone.
        home.watch.abort();
        for door in home.doors.all() {
            lock(&door.listener).take().unwrap().abort();
        }
        sleep(Duration::from_millis(50)).await;
        home.doors = Arc::new(Doors::new(home.fake.clone(), &home.dir, SHORT));
        home.doors.restore().await;
        home.watch = tokio::spawn(Arc::clone(&home.doors).watch());
        if turn == 0 {
            assert_eq!(home.phase(), Phase::Asleep);
            assert!(!home.fake.up());
            assert!(home.get().await.ends_with("ok"));
        } else {
            assert_eq!(home.phase(), Phase::Awake);
        }
    }
    home.until(Phase::Asleep).await;
    let report = home.doors.report(home.port.into()).unwrap();
    assert_eq!(report.wakes_today, 1);
}

#[tokio::test]
async fn the_panel_wakes_it_changes_its_time_and_turns_it_off() {
    let home = Home::new().await;
    home.until(Phase::Asleep).await;
    let exists = ["one".to_string()];
    let mut wanted = app(home.port);
    home.doors.sync(&exists, &[], &[wanted.clone()]).await;
    assert_eq!(home.phase(), Phase::Asleep);

    wanted.wake = 7;
    home.doors.sync(&exists, &[], &[wanted.clone()]).await;
    home.until(Phase::Awake).await;
    home.until(Phase::Asleep).await;
    // The same order is not a new one.
    home.doors.sync(&exists, &[], &[wanted.clone()]).await;
    assert_eq!(home.phase(), Phase::Asleep);

    // A broken app is not tried in each message of the panel.
    home.fake.with(|e| (e.broken, e.starts) = (true, 0));
    home.get().await;
    home.until(Phase::Failed).await;
    wanted.idle_seconds = 0;
    for _ in 0..20 {
        home.doors.sync(&exists, &[], &[wanted.clone()]).await;
        sleep(Duration::from_millis(5)).await;
    }
    assert_eq!(home.fake.starts(), 1);

    home.fake.with(|e| e.broken = false);
    sleep(SHORT.retry).await;
    home.doors.sync(&exists, &[], &[wanted.clone()]).await;
    home.until(Phase::Awake).await;
    sleep(Duration::from_millis(1500)).await;
    assert_eq!(home.phase(), Phase::Awake);

    // Its container is not there any more.
    home.doors.sync(&[], &[], &[wanted]).await;
    assert!(home.doors.none());
}

/// With the engine of this machine: on, asleep, a deploy while it sleeps, stopped by a person, and off.
#[tokio::test]
#[ignore = "needs Docker"]
async fn real_containers_sleep_and_wake_up() {
    use crate::client::ObservedWorkload;

    let runtime = Runtime::detect().await.unwrap();
    let dir = std::env::temp_dir().join(format!("norix-725-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    start(&runtime, &dir).await;
    let doors = doors().unwrap();
    let id = format!("{:032x}", 0x725_0000_u128 + u128::from(std::process::id()));
    let mut ports = 20000 + (std::process::id() % 5000) as u16..29000;
    let mut free = || {
        let free = |port| std::net::TcpListener::bind(("0.0.0.0", port)).is_ok();
        i32::from(
            ports
                .find(|port| free(*port) && free(*port + 9000))
                .unwrap(),
        )
    };
    let mut app = DesiredWorkload {
        id: id.clone(),
        workload_id: id.clone(),
        name: "idle".into(),
        image: "nginx:alpine".into(),
        runtime: "container".into(),
        memory_limit_mb: 64,
        container_port: 80,
        host_port: free(),
        surge_host_port: free(),
        desired_generation: 1,
        action: "run".into(),
        probe_spec_json: r#"{"readiness":{"type":"http"}}"#.into(),
        ..Default::default()
    };
    let docker = |args: &str| {
        let args = args.split(' ');
        let out = std::process::Command::new("docker").args(args).output();
        String::from_utf8_lossy(&out.unwrap().stdout)
            .trim()
            .to_string()
    };
    let up = || docker(&format!("ps -q --filter label=norix.replica_id={id}"));
    let apply = |app: DesiredWorkload| {
        let runtime = &runtime;
        async move {
            let observed = runtime.reconcile(std::slice::from_ref(&app)).await;
            runtime
                .remove_replaced(std::slice::from_ref(&app), true)
                .await;
            observed.into_iter().next().unwrap()
        }
    };
    // Until the app is there, as the panel does: it learns the new port, and asks for nothing more.
    let deploy = |mut app: DesiredWorkload| async move {
        for _ in 0..60 {
            let observed: ObservedWorkload = apply(app.clone()).await;
            if observed.status == "running"
                && observed.observed_generation == app.desired_generation
            {
                app.host_port = observed.host_port;
                app.action = "none".into();
                return app;
            }
            sleep(Duration::from_millis(300)).await;
        }
        panic!("the deploy does not end");
    };
    let get = |port: i32| {
        visit(
            port as u16,
            "GET / HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n",
        )
    };
    let asleep = |app: DesiredWorkload| async move {
        for _ in 0..80 {
            let observed = apply(app.clone()).await;
            if observed.idle.is_some_and(|idle| idle.state == "asleep") {
                assert!(observed.ready && observed.status == "running");
                return;
            }
            sleep(Duration::from_millis(250)).await;
        }
        panic!("the app does not sleep");
    };

    let mut app = {
        app = deploy(app).await;
        assert!(get(app.host_port).await.contains("200 OK"));
        assert!(doors.none());
        app
    };

    app.idle_seconds = 2;
    app.surge_host_port = free();
    (app.desired_generation, app.action) = (2, "run".into());
    app = deploy(app).await;
    assert!(get(app.host_port).await.contains("200 OK"));
    asleep(app.clone()).await;
    assert_eq!(up(), "");

    let answers = futures_util::future::join_all((0..100).map(|_| get(app.host_port))).await;
    assert!(
        answers.iter().all(|one| one.contains("200 OK")),
        "{answers:?}"
    );
    let report = doors.report(app.host_port).unwrap();
    assert_eq!((report.state.as_str(), report.wakes_today), ("awake", 1));

    // As when Docker starts again: a port that changes can be the one of another app.
    let inner = doors.inner(app.host_port).unwrap();
    assert_eq!(i32::from(inner), app.host_port + 9000);
    docker(&format!("restart -t 1 {}", up()));
    assert!(docker(&format!("port {} 80", up())).ends_with(&format!(":{inner}")));

    // Norix did not stop it, so it starts again, as any other app.
    docker(&format!("stop -t 1 {}", up()));
    let mut again = false;
    for _ in 0..20 {
        apply(app.clone()).await;
        again |= !up().is_empty(); // Two seconds later it sleeps.
    }
    assert!(again);
    assert!(get(app.host_port).await.contains("200 OK"));

    asleep(app.clone()).await;
    app.surge_host_port = free();
    (app.desired_generation, app.action) = (3, "run".into());
    app = deploy(app).await;
    assert!(get(app.host_port).await.contains("200 OK"));

    asleep(app.clone()).await;
    (app.desired_generation, app.action, app.keep_container) = (4, "stop".into(), true);
    assert_eq!(apply(app.clone()).await.status, "stopped");
    assert_eq!(get(app.host_port).await, "");
    assert_eq!(up(), "");
    (app.desired_generation, app.action) = (5, "run".into());
    app = deploy(app).await;
    assert!(get(app.host_port).await.contains("200 OK"));

    asleep(app.clone()).await;
    app.idle_seconds = 0;
    app.surge_host_port = free();
    (app.desired_generation, app.action) = (6, "run".into());
    app = deploy(app).await;
    assert!(get(app.host_port).await.contains("200 OK"));
    sleep(Duration::from_secs(4)).await;
    apply(app.clone()).await;
    assert!(get(app.host_port).await.contains("200 OK"));
    assert!(doors.none());

    (app.desired_generation, app.action, app.keep_container) = (7, "stop".into(), false);
    apply(app.clone()).await;
    assert_eq!(
        docker(&format!("ps -aq --filter label=norix.replica_id={id}")),
        ""
    );
    std::fs::remove_dir_all(&dir).unwrap();
}
