//! The loop: see which game is running, read what the server asked for, send what changed,
//! and take the server's answer as the new list of what to read. One plain HTTPS request per round.

use std::thread::sleep;
use std::time::{Duration, Instant};

use crate::config::{self, Config};
use crate::protocol::{self, Game, Reading, Reply};
use crate::source::MemorySource;
use crate::sync::Tracker;

const REQUEST_TIMEOUT: Duration = Duration::from_secs(15);
const MIN_INTERVAL: Duration = Duration::from_millis(protocol::MIN_EVERY_MS);
const MAX_INTERVAL: Duration = Duration::from_secs(60);
const MAX_BACKOFF: Duration = Duration::from_secs(60);

enum Failure {
    /// A network or server problem: try again later.
    Retry(String),
    /// The server will never accept this agent as it is.
    Fatal(String),
}

fn post(http: &ureq::Agent, url: &str, token: &str, body: &[u8]) -> Result<Reply, Failure> {
    let mut response = http
        .post(url)
        .header("Authorization", format!("Bearer {token}"))
        .header("Content-Type", "application/octet-stream")
        .send(body)
        .map_err(|e| Failure::Retry(e.to_string()))?;
    match response.status().as_u16() {
        200 => response
            .body_mut()
            .read_json()
            .map_err(|e| Failure::Retry(e.to_string())),
        401 => Err(Failure::Fatal(
            "the server no longer accepts this device; run `detonator-agent pair` again".into(),
        )),
        400 => Err(Failure::Fatal(
            "the server does not understand this agent; it probably needs an update".into(),
        )),
        status => Err(Failure::Retry(format!("HTTP {status}"))),
    }
}

/// Runs until the device is revoked. Network problems are retried forever, with a growing pause.
pub fn run(config: &Config, source: &mut dyn MemorySource) -> Result<(), String> {
    let http: ureq::Agent = ureq::Agent::config_builder()
        .http_status_as_error(false)
        .timeout_global(Some(REQUEST_TIMEOUT))
        .build()
        .into();
    let url = config::sync_url(&config.server);

    let mut tracker = Tracker::default();
    let mut session = String::new(); // what the server and this agent agree was already sent
    let mut announced: Option<Option<Game>> = None;
    let mut pause = Duration::from_secs(1);
    let mut connected = false;

    loop {
        let started = Instant::now();

        // 1. Which game is running. An emulator that does not answer means "nothing running".
        let game = source.game().unwrap_or(None);
        if announced.as_ref() != Some(&game) {
            match &game {
                Some(game) => eprintln!("running: {}", game.name),
                None => eprintln!("nothing running"),
            }
            tracker.clear(); // the server's answer brings what to read for this game
            announced = Some(game.clone());
        }

        // 2. Read what is due and keep what changed.
        let mut readings: Vec<Reading> = Vec::new();
        for region in tracker.due(Instant::now()) {
            match source.read(region.address, region.length) {
                Ok(bytes) => {
                    if tracker.record(&region, &bytes, Instant::now()) {
                        readings.push((region.address, bytes));
                    }
                }
                Err(_) => tracker.failed(&region, Instant::now()),
            }
        }

        // 3. Send it. The answer is the list of what to read from now on, and nothing else.
        let body = protocol::sync_body(source.name(), &session, game.as_ref(), &readings);
        match post(&http, &url, &config.token, &body) {
            Ok(reply) => {
                if !connected {
                    eprintln!("connected to {}", config.server);
                    connected = true;
                }
                pause = Duration::from_secs(1);
                if reply.session != session {
                    tracker.clear(); // the server knows nothing of what was sent before
                    session = reply.session;
                }
                match protocol::check_watch(&reply.regions) {
                    Ok(()) => tracker.set_watch(reply.regions),
                    Err(why) => {
                        eprintln!("ignoring what the server asked for: {why}");
                        tracker.set_watch(Vec::new());
                    }
                }
                let interval = Duration::from_millis(reply.interval_ms).clamp(MIN_INTERVAL, MAX_INTERVAL);
                sleep(interval.saturating_sub(started.elapsed()));
            }
            Err(Failure::Fatal(message)) => return Err(message),
            Err(Failure::Retry(reason)) => {
                eprintln!(
                    "could not reach the server ({reason}); trying again in {}s",
                    pause.as_secs()
                );
                connected = false;
                tracker.forget_sent(); // it may or may not have arrived: send it all again
                sleep(pause);
                pause = (pause * 2).min(MAX_BACKOFF);
            }
        }
    }
}
