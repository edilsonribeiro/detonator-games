//! Detonator agent: reads the emulator's memory on the handheld and sends it to the server.
//! It only reads and only sends; see docs/protocol.md.

mod config;
mod pair;
mod protocol;
mod run;
mod source;
mod sync;

use std::process::ExitCode;

use source::retroarch::{self, RetroArch};

const USAGE: &str = "\
detonator-agent: sends the running game's memory to a Detonator server

Usage:
  detonator-agent pair --server <https://...> [--name <name>]
      Link this device to an account. Shows a code to type on the site.
  detonator-agent run [--retroarch <host:port>]
      Send the running game's memory. RetroArch needs Network Commands enabled.
  detonator-agent status
      Show which server and device this agent is paired as.

Options:
  --allow-insecure-http   (pair) accept an http:// server that is not this machine
  --version, --help

The config file is $DETONATOR_CONFIG, or ~/.config/detonator/agent.json.";

/// Takes `--name value` out of the arguments.
fn option(args: &mut Vec<String>, name: &str) -> Result<Option<String>, String> {
    match args.iter().position(|a| a == name) {
        None => Ok(None),
        Some(i) if i + 1 < args.len() => {
            args.remove(i);
            Ok(Some(args.remove(i)))
        }
        Some(_) => Err(format!("{name} needs a value")),
    }
}

fn flag(args: &mut Vec<String>, name: &str) -> bool {
    let before = args.len();
    args.retain(|a| a != name);
    args.len() != before
}

fn default_name() -> String {
    let name = std::fs::read_to_string("/etc/hostname").unwrap_or_default();
    let name = name.trim();
    if name.is_empty() {
        "handheld".to_string()
    } else {
        name.chars().take(40).collect()
    }
}

fn main_inner() -> Result<(), String> {
    let mut args: Vec<String> = std::env::args().skip(1).collect();
    if flag(&mut args, "--version") {
        println!("detonator-agent {}", env!("CARGO_PKG_VERSION"));
        return Ok(());
    }
    if flag(&mut args, "--help") || args.is_empty() {
        println!("{USAGE}");
        return Ok(());
    }
    let command = args.remove(0);
    let server = option(&mut args, "--server")?;
    let name = option(&mut args, "--name")?;
    let retroarch_address = option(&mut args, "--retroarch")?;
    let allow_http = flag(&mut args, "--allow-insecure-http");
    if let Some(extra) = args.first() {
        return Err(format!("unexpected argument: {extra}\n\n{USAGE}"));
    }

    match command.as_str() {
        "pair" => {
            let server = server.ok_or("pair needs --server <https://...>")?;
            let server = config::check_server(&server, allow_http)?;
            let name = name.unwrap_or_else(default_name);
            if name.chars().count() > 40 {
                return Err("the name must have at most 40 characters".into());
            }
            let paired = pair::pair(&server, &name)?;
            config::save(&paired).map_err(|e| format!("could not write {}: {e}", config::path().display()))?;
            println!("Paired as \"{}\". Start sending with: detonator-agent run", paired.name);
            Ok(())
        }
        "run" => {
            let config = load()?;
            config::check_server(&config.server, true)?;
            let address = retroarch_address.as_deref().unwrap_or(retroarch::DEFAULT_ADDRESS);
            let mut source = RetroArch::new(address)
                .map_err(|e| format!("could not open a socket to RetroArch at {address}: {e}"))?;
            run::run(&config, &mut source)
        }
        "status" => {
            let config = load()?;
            println!(
                "server: {}\ndevice: {} (id {})\nconfig: {}",
                config.server,
                config.name,
                config.device_id,
                config::path().display()
            );
            Ok(())
        }
        other => Err(format!("unknown command: {other}\n\n{USAGE}")),
    }
}

fn load() -> Result<config::Config, String> {
    config::load().map_err(|e| {
        format!(
            "not paired yet ({}: {e}); run `detonator-agent pair --server <https://...>`",
            config::path().display()
        )
    })
}

fn main() -> ExitCode {
    match main_inner() {
        Ok(()) => ExitCode::SUCCESS,
        Err(message) => {
            eprintln!("detonator-agent: {message}");
            ExitCode::FAILURE
        }
    }
}
