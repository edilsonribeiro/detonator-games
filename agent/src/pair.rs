//! Pairing: the handheld shows a code and the person types it on the site (ADR 0015).

use std::thread::sleep;
use std::time::Duration;

use serde::Deserialize;
use serde_json::json;

use crate::config::Config;

#[derive(Deserialize)]
struct Started {
    code: String,
    poll_token: String,
    interval_seconds: u64,
}

#[derive(Deserialize)]
struct Paired {
    device_id: i64,
    name: String,
    token: String,
}

pub fn pair(server: &str, name: &str) -> Result<Config, String> {
    let agent: ureq::Agent = ureq::Agent::config_builder()
        .http_status_as_error(false)
        .timeout_global(Some(Duration::from_secs(20)))
        .build()
        .into();
    let failed = |e: ureq::Error| format!("could not reach {server}: {e}");

    let mut response = agent
        .post(format!("{server}/v0/devices/pairings"))
        .send_json(json!({ "name": name }))
        .map_err(failed)?;
    match response.status().as_u16() {
        201 => {}
        429 => return Err("too many pairings started from this network; try again later".into()),
        status => return Err(format!("the server refused to start a pairing (HTTP {status})")),
    }
    let started: Started = response.body_mut().read_json().map_err(failed)?;

    println!("Open {server} on your phone or computer, sign in and type this code:");
    println!();
    println!("    {}", started.code);
    println!();
    println!("Waiting...");

    let interval = Duration::from_secs(started.interval_seconds.clamp(1, 60));
    loop {
        sleep(interval);
        let mut response = match agent
            .post(format!("{server}/v0/devices/pairings/poll"))
            .send_json(json!({ "poll_token": started.poll_token }))
        {
            Ok(response) => response,
            Err(_) => continue, // a network hiccup: the code is still valid, keep trying
        };
        match response.status().as_u16() {
            202 => continue,
            201 => {
                let paired: Paired = response.body_mut().read_json().map_err(failed)?;
                return Ok(Config {
                    server: server.to_string(),
                    device_id: paired.device_id,
                    name: paired.name,
                    token: paired.token,
                });
            }
            404 => return Err("the code expired before it was typed; run `detonator-agent pair` again".into()),
            status => return Err(format!("the server answered HTTP {status}")),
        }
    }
}
