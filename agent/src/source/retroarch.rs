//! Memory source: RetroArch's network commands (`GET_STATUS`, `READ_CORE_MEMORY`) over UDP.
//! RetroArch must have "Network Commands" enabled (`network_cmd_enable = "true"`).

use std::io::{self, Error, ErrorKind};
use std::net::UdpSocket;
use std::time::Duration;

use super::MemorySource;
use crate::protocol::Game;

pub const DEFAULT_ADDRESS: &str = "127.0.0.1:55355";

/// Bytes asked per command. The reply is text, three characters per byte.
const CHUNK: usize = 1024;
const TIMEOUT: Duration = Duration::from_millis(500);
/// Late replies to earlier commands that are skipped before giving up.
const MAX_STALE: usize = 8;

pub struct RetroArch {
    socket: UdpSocket,
}

impl RetroArch {
    pub fn new(address: &str) -> io::Result<Self> {
        let socket = UdpSocket::bind("0.0.0.0:0")?;
        socket.connect(address)?;
        socket.set_read_timeout(Some(TIMEOUT))?;
        socket.set_write_timeout(Some(TIMEOUT))?;
        Ok(Self { socket })
    }

    /// Sends a command and returns the reply that starts with `prefix`.
    fn command(&self, command: &str, prefix: &str) -> io::Result<String> {
        self.socket.send(command.as_bytes())?;
        let mut buffer = vec![0u8; 65536];
        for _ in 0..MAX_STALE {
            let n = self.socket.recv(&mut buffer)?;
            let reply = String::from_utf8_lossy(&buffer[..n]);
            if reply.starts_with(prefix) {
                return Ok(reply.into_owned());
            }
        }
        Err(Error::new(ErrorKind::InvalidData, "no matching reply from RetroArch"))
    }
}

impl MemorySource for RetroArch {
    fn name(&self) -> &'static str {
        "retroarch"
    }

    fn game(&mut self) -> io::Result<Option<Game>> {
        Ok(parse_status(&self.command("GET_STATUS\n", "GET_STATUS")?))
    }

    fn read(&mut self, address: u32, length: usize) -> io::Result<Vec<u8>> {
        let mut out = Vec::with_capacity(length);
        while out.len() < length {
            let at = address
                .checked_add(out.len() as u32)
                .ok_or_else(|| Error::new(ErrorKind::InvalidInput, "address overflow"))?;
            let n = CHUNK.min(length - out.len());
            let prefix = format!("READ_CORE_MEMORY {at:x} ");
            let reply = self.command(&format!("READ_CORE_MEMORY {at:x} {n}\n"), &prefix)?;
            out.extend(parse_memory(&reply[prefix.len()..], n)?);
        }
        Ok(out)
    }
}

/// `GET_STATUS PLAYING gba,Some Game (USA, Europe),crc32=84ee4776` → the game; `GET_STATUS CONTENTLESS` → none.
fn parse_status(reply: &str) -> Option<Game> {
    let rest = reply.trim().strip_prefix("GET_STATUS ")?;
    let (state, info) = rest.split_once(' ')?;
    if state != "PLAYING" && state != "PAUSED" {
        return None;
    }
    let (system, rest) = info.split_once(',')?;
    // the name may contain commas, so the checksum is taken from the end
    let (name, crc32) = rest.rsplit_once(",crc32=").unwrap_or((rest, ""));
    Some(Game {
        system: system.to_string(),
        name: name.to_string(),
        crc32: crc32.to_lowercase(),
    })
}

/// The part of a `READ_CORE_MEMORY` reply after the address: hex bytes, or `-1 reason`.
fn parse_memory(body: &str, expected: usize) -> io::Result<Vec<u8>> {
    let body = body.trim();
    if let Some(reason) = body.strip_prefix("-1") {
        return Err(Error::other(format!("RetroArch refused the read: {}", reason.trim())));
    }
    let bad = || Error::new(ErrorKind::InvalidData, "malformed READ_CORE_MEMORY reply");
    let bytes = body
        .split_ascii_whitespace()
        .map(|h| u8::from_str_radix(h, 16).map_err(|_| bad()))
        .collect::<io::Result<Vec<u8>>>()?;
    if bytes.len() != expected {
        return Err(bad());
    }
    Ok(bytes)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::thread;

    #[test]
    fn status_with_commas_in_the_name() {
        let game =
            parse_status("GET_STATUS PLAYING gba,Pokemon - FireRed Version (USA, Europe) (Rev 1),crc32=84EE4776\n")
                .unwrap();
        assert_eq!(game.system, "gba");
        assert_eq!(game.name, "Pokemon - FireRed Version (USA, Europe) (Rev 1)");
        assert_eq!(game.crc32, "84ee4776");
        assert!(parse_status("GET_STATUS PAUSED gba,Game,crc32=1").is_some());
        assert_eq!(parse_status("GET_STATUS PLAYING gba,No Checksum").unwrap().crc32, "");
    }

    #[test]
    fn status_without_a_game() {
        assert_eq!(parse_status("GET_STATUS CONTENTLESS\n"), None);
        assert_eq!(parse_status("garbage"), None);
        assert_eq!(parse_status(""), None);
    }

    #[test]
    fn memory_replies() {
        assert_eq!(parse_memory("0a FF 00\n", 3).unwrap(), vec![0x0A, 0xFF, 0x00]);
        assert!(parse_memory("0a ff", 3).is_err(), "short reply");
        assert!(parse_memory("0a zz 00", 3).is_err(), "not hex");
        let refused = parse_memory("-1 no memory map defined\n", 3).unwrap_err();
        assert!(refused.to_string().contains("no memory map defined"));
    }

    /// A pretend RetroArch whose memory is `address & 0xFF` at every address.
    fn fake_retroarch(stale_first: bool) -> String {
        let server = UdpSocket::bind("127.0.0.1:0").unwrap();
        let address = server.local_addr().unwrap().to_string();
        thread::spawn(move || {
            let mut buffer = [0u8; 2048];
            while let Ok((n, from)) = server.recv_from(&mut buffer) {
                let command = String::from_utf8_lossy(&buffer[..n]).trim().to_string();
                let words: Vec<&str> = command.split(' ').collect();
                let reply = match words[0] {
                    "GET_STATUS" => "GET_STATUS PLAYING gba,Test Game,crc32=0000abcd\n".to_string(),
                    "READ_CORE_MEMORY" => {
                        let at = u32::from_str_radix(words[1], 16).unwrap();
                        let n: u32 = words[2].parse().unwrap();
                        if at >= 0x0800_0000 {
                            format!("READ_CORE_MEMORY {at:x} -1 no memory map defined\n")
                        } else {
                            let hex: Vec<String> = (0..n).map(|i| format!("{:02x}", (at + i) & 0xFF)).collect();
                            format!("READ_CORE_MEMORY {at:x} {}\n", hex.join(" "))
                        }
                    }
                    _ => continue,
                };
                if stale_first {
                    server.send_to(b"READ_CORE_MEMORY dead 00 00\n", from).unwrap();
                }
                server.send_to(reply.as_bytes(), from).unwrap();
            }
        });
        address
    }

    #[test]
    fn reads_across_chunks_from_a_fake_retroarch() {
        let mut source = RetroArch::new(&fake_retroarch(false)).unwrap();
        assert_eq!(source.game().unwrap().unwrap().name, "Test Game");
        let bytes = source.read(0x0200_00F0, 2500).unwrap();
        assert_eq!(bytes.len(), 2500);
        assert!(bytes.iter().enumerate().all(|(i, b)| *b == ((0xF0 + i) & 0xFF) as u8));
        assert!(source.read(0x0800_0000, 4).is_err(), "refused by the core");
    }

    #[test]
    fn skips_late_replies_to_other_commands() {
        let mut source = RetroArch::new(&fake_retroarch(true)).unwrap();
        assert_eq!(source.read(0x0200_0010, 2).unwrap(), vec![0x10, 0x11]);
    }

    #[test]
    fn a_silent_emulator_is_an_error_not_a_hang() {
        let silent = UdpSocket::bind("127.0.0.1:0").unwrap();
        let mut source = RetroArch::new(&silent.local_addr().unwrap().to_string()).unwrap();
        assert!(source.game().is_err());
    }
}
