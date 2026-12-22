//! The agent's small config file: where the server is and the device token.

use std::fs;
use std::io::{self, Write};
use std::path::PathBuf;

use serde::{Deserialize, Serialize};
use tungstenite::http::Uri;

#[derive(Serialize, Deserialize)]
pub struct Config {
    pub server: String,
    pub device_id: i64,
    pub name: String,
    /// The device's secret. Never printed or logged.
    pub token: String,
}

/// `$DETONATOR_CONFIG`, or `detonator/agent.json` under the user's config directory.
pub fn path() -> PathBuf {
    if let Some(path) = std::env::var_os("DETONATOR_CONFIG") {
        return path.into();
    }
    let base = std::env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .or_else(|| std::env::var_os("HOME").map(|home| PathBuf::from(home).join(".config")))
        .unwrap_or_else(|| PathBuf::from("."));
    base.join("detonator").join("agent.json")
}

pub fn load() -> io::Result<Config> {
    let raw = fs::read(path())?;
    serde_json::from_slice(&raw).map_err(|e| io::Error::new(io::ErrorKind::InvalidData, e))
}

/// Writes the config so that only its owner can read it.
pub fn save(config: &Config) -> io::Result<()> {
    let path = path();
    if let Some(dir) = path.parent() {
        fs::create_dir_all(dir)?;
    }
    let temporary = path.with_extension("json.new");
    let mut options = fs::OpenOptions::new();
    options.write(true).create(true).truncate(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.mode(0o600);
    }
    let mut file = options.open(&temporary)?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        file.set_permissions(fs::Permissions::from_mode(0o600))?; // also when the file already existed
    }
    file.write_all(&serde_json::to_vec_pretty(config)?)?;
    file.sync_all()?;
    fs::rename(temporary, path)
}

/// Normalizes the server address and refuses one that would send the token in the clear.
pub fn check_server(server: &str, allow_http: bool) -> Result<String, String> {
    let server = server.trim().trim_end_matches('/');
    let uri: Uri = server.parse().map_err(|_| format!("not a valid address: {server}"))?;
    let host = uri.host().ok_or_else(|| format!("not a valid address: {server}"))?;
    if uri.path() != "/" && !uri.path().is_empty() || uri.query().is_some() {
        return Err("the server address must not have a path".into());
    }
    match uri.scheme_str() {
        Some("https") => Ok(server.to_string()),
        Some("http") if allow_http || matches!(host, "localhost" | "127.0.0.1" | "[::1]") => Ok(server.to_string()),
        Some("http") => Err("refusing plain http: the device token would travel unencrypted (use https)".into()),
        _ => Err(format!("the server address must start with https://: {server}")),
    }
}

/// `https://host` → `wss://host/v0/agent`.
pub fn agent_url(server: &str) -> String {
    let ws = match server.strip_prefix("https://") {
        Some(rest) => format!("wss://{rest}"),
        None => format!("ws://{}", server.trim_start_matches("http://")),
    };
    format!("{ws}/v0/agent")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_token_never_travels_in_the_clear() {
        assert_eq!(
            check_server("https://detonator.example/", false).unwrap(),
            "https://detonator.example"
        );
        assert_eq!(
            check_server("http://127.0.0.1:8080", false).unwrap(),
            "http://127.0.0.1:8080"
        );
        assert!(check_server("http://localhost:8080", false).is_ok());
        assert!(check_server("http://detonator.example", false).is_err());
        assert!(check_server("http://127.0.0.1.evil.example", false).is_err());
        assert!(check_server("http://detonator.example", true).is_ok());
        assert!(check_server("detonator.example", false).is_err());
        assert!(check_server("ftp://detonator.example", false).is_err());
        assert!(check_server("https://detonator.example/some/path", false).is_err());
    }

    #[test]
    fn agent_urls() {
        assert_eq!(
            agent_url("https://detonator.example"),
            "wss://detonator.example/v0/agent"
        );
        assert_eq!(agent_url("http://127.0.0.1:8080"), "ws://127.0.0.1:8080/v0/agent");
    }
}
