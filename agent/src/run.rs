//! The live connection: say which game is running, read what the server asks for, send what changed.

use std::io::ErrorKind;
use std::net::TcpStream;
use std::thread::sleep;
use std::time::{Duration, Instant};

use tungstenite::client::IntoClientRequest;
use tungstenite::stream::MaybeTlsStream;
use tungstenite::{Error, Message, WebSocket};

use crate::config::{self, Config};
use crate::protocol::{self, Game, ServerMessage};
use crate::source::MemorySource;
use crate::sync::Tracker;

/// How long a read from the server may block: this is also the pace of the main loop.
const TICK: Duration = Duration::from_millis(100);
const GAME_CHECK: Duration = Duration::from_secs(1);
/// The server pings every 30 seconds; this long without a word means the connection is dead.
const SERVER_SILENCE: Duration = Duration::from_secs(90);
const MAX_BACKOFF: Duration = Duration::from_secs(60);

enum Ended {
    /// Try again later.
    Retry(String),
    /// The server does not know this device any more.
    Revoked,
}

/// Runs until the device is revoked. Network problems are retried forever, with a growing pause.
pub fn run(config: &Config, source: &mut dyn MemorySource) -> Result<(), String> {
    let mut pause = Duration::from_secs(1);
    loop {
        let started = Instant::now();
        match session(config, source) {
            Ended::Revoked => {
                return Err("the server no longer accepts this device; run `detonator-agent pair` again".into());
            }
            Ended::Retry(reason) => {
                if started.elapsed() > MAX_BACKOFF {
                    pause = Duration::from_secs(1); // it had been working: start over quickly
                }
                eprintln!("disconnected ({reason}); trying again in {}s", pause.as_secs());
                sleep(pause);
                pause = (pause * 2).min(MAX_BACKOFF);
            }
        }
    }
}

type Socket = WebSocket<MaybeTlsStream<TcpStream>>;

fn tcp(socket: &Socket) -> Option<&TcpStream> {
    match socket.get_ref() {
        MaybeTlsStream::Plain(stream) => Some(stream),
        MaybeTlsStream::Rustls(stream) => Some(stream.get_ref()),
        _ => None,
    }
}

fn connect(config: &Config) -> Result<Socket, Ended> {
    let retry = |e: &dyn std::fmt::Display| Ended::Retry(e.to_string());
    let mut request = config::agent_url(&config.server)
        .into_client_request()
        .map_err(|e| retry(&e))?;
    let bearer = format!("Bearer {}", config.token).parse().map_err(|_| Ended::Revoked)?;
    request.headers_mut().insert("Authorization", bearer);
    let (socket, _) = tungstenite::connect(request).map_err(|e| match e {
        Error::Http(response) if response.status() == 401 => Ended::Revoked,
        Error::Http(response) => Ended::Retry(format!("HTTP {}", response.status())),
        other => retry(&other),
    })?;
    let stream = tcp(&socket).ok_or_else(|| Ended::Retry("unknown stream".into()))?;
    stream.set_read_timeout(Some(TICK)).map_err(|e| retry(&e))?;
    stream
        .set_write_timeout(Some(Duration::from_secs(10)))
        .map_err(|e| retry(&e))?;
    Ok(socket)
}

fn session(config: &Config, source: &mut dyn MemorySource) -> Ended {
    let mut socket = match connect(config) {
        Ok(socket) => socket,
        Err(ended) => return ended,
    };
    eprintln!("connected to {}", config.server);

    let mut tracker = Tracker::default();
    let mut announced: Option<Option<Game>> = None; // what the server was last told is running
    let mut next_game_check = Instant::now();
    let mut last_heard = Instant::now();

    loop {
        // 1. What the server says. The only thing it can ask for is a list of regions to read.
        match socket.read() {
            Ok(message) => {
                last_heard = Instant::now();
                match message {
                    Message::Text(text) => match serde_json::from_str::<ServerMessage>(&text) {
                        Ok(ServerMessage::Watch { regions }) => match protocol::check_watch(&regions) {
                            Ok(()) => tracker.set_watch(regions),
                            Err(why) => {
                                eprintln!("ignoring what the server asked for: {why}");
                                tracker.set_watch(Vec::new());
                            }
                        },
                        Ok(ServerMessage::Unknown) | Err(_) => {} // a newer server: ignore what is not understood
                    },
                    Message::Close(_) => return Ended::Retry("closed by the server".into()),
                    _ => {} // pings are answered by the library
                }
            }
            Err(Error::Io(e)) if matches!(e.kind(), ErrorKind::WouldBlock | ErrorKind::TimedOut) => {}
            Err(e) => return Ended::Retry(e.to_string()),
        }
        if last_heard.elapsed() > SERVER_SILENCE {
            return Ended::Retry("the server went silent".into());
        }

        // 2. Which game is running. An emulator that does not answer means "nothing running".
        let now = Instant::now();
        if now >= next_game_check {
            next_game_check = now + GAME_CHECK;
            let game = source.game().unwrap_or(None);
            if announced.as_ref() != Some(&game) {
                match &game {
                    Some(game) => eprintln!("running: {}", game.name),
                    None => eprintln!("nothing running"),
                }
                tracker.clear(); // the server answers with a new watch
                if let Err(e) = socket.send(Message::text(protocol::hello(source.name(), game.as_ref()))) {
                    return Ended::Retry(e.to_string());
                }
                announced = Some(game);
            }
        }

        // 3. Read what is due and send what changed.
        for region in tracker.due(Instant::now()) {
            match source.read(region.address, region.length) {
                Ok(bytes) => {
                    if tracker.record(&region, &bytes, Instant::now()) {
                        let frame = protocol::data_frame(region.address, &bytes);
                        if let Err(e) = socket.send(Message::binary(frame)) {
                            return Ended::Retry(e.to_string());
                        }
                    }
                }
                Err(_) => tracker.failed(&region, Instant::now()),
            }
        }
    }
}
