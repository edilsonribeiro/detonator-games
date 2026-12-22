//! Messages exchanged with the server (docs/protocol.md).

use serde::{Deserialize, Serialize};

pub const PROTOCOL: u32 = 0;

// Limits the agent enforces on what the server may ask for, whatever the server says:
// reading memory must never slow the game down.
pub const MAX_REGIONS: usize = 64;
pub const MAX_REGION_BYTES: usize = 64 * 1024;
pub const MAX_TOTAL_BYTES: usize = 256 * 1024;
pub const MIN_EVERY_MS: u64 = 250;

/// The game the memory source says is running.
#[derive(Serialize, Clone, PartialEq, Eq, Debug)]
pub struct Game {
    pub system: String,
    pub name: String,
    pub crc32: String,
}

#[derive(Serialize)]
struct Hello<'a> {
    r#type: &'static str,
    protocol: u32,
    agent: &'static str,
    source: &'a str,
    game: Option<&'a Game>,
}

/// The text frame that opens a connection and announces every game change.
pub fn hello(source: &str, game: Option<&Game>) -> String {
    let hello = Hello {
        r#type: "hello",
        protocol: PROTOCOL,
        agent: env!("CARGO_PKG_VERSION"),
        source,
        game,
    };
    serde_json::to_string(&hello).expect("hello is always serializable")
}

/// A piece of game memory the server asks for.
#[derive(Deserialize, Clone, Copy, PartialEq, Eq, Debug)]
pub struct Region {
    pub address: u32,
    pub length: usize,
    pub every_ms: u64,
}

/// Everything the server can say. Reading a list of regions is the only thing it can ask for.
#[derive(Deserialize, Debug)]
#[serde(tag = "type", rename_all = "lowercase")]
pub enum ServerMessage {
    Watch {
        regions: Vec<Region>,
    },
    #[serde(other)]
    Unknown,
}

/// Refuses a watch that asks for too much.
pub fn check_watch(regions: &[Region]) -> Result<(), &'static str> {
    if regions.len() > MAX_REGIONS {
        return Err("too many regions");
    }
    let mut total = 0usize;
    for r in regions {
        if r.length == 0 || r.length > MAX_REGION_BYTES {
            return Err("region size out of range");
        }
        if r.address.checked_add(r.length as u32).is_none() {
            return Err("region past the end of the address space");
        }
        if r.every_ms < MIN_EVERY_MS {
            return Err("region read too often");
        }
        total += r.length;
    }
    if total > MAX_TOTAL_BYTES {
        return Err("too many bytes");
    }
    Ok(())
}

const FRAME_DATA: u8 = 1;
const ENCODING_RAW: u8 = 0;

/// Binary frame with one reading: kind · address (u32 LE) · encoding · bytes.
pub fn data_frame(address: u32, bytes: &[u8]) -> Vec<u8> {
    let mut frame = Vec::with_capacity(6 + bytes.len());
    frame.push(FRAME_DATA);
    frame.extend_from_slice(&address.to_le_bytes());
    frame.push(ENCODING_RAW);
    frame.extend_from_slice(bytes);
    frame
}

#[cfg(test)]
mod tests {
    use super::*;

    fn region(length: usize, every_ms: u64) -> Region {
        Region {
            address: 0x0200_0000,
            length,
            every_ms,
        }
    }

    #[test]
    fn hello_matches_the_protocol() {
        let game = Game {
            system: "gba".into(),
            name: "Game (USA, Europe)".into(),
            crc32: "84ee4776".into(),
        };
        let v: serde_json::Value = serde_json::from_str(&hello("retroarch", Some(&game))).unwrap();
        assert_eq!(v["type"], "hello");
        assert_eq!(v["protocol"], 0);
        assert_eq!(v["source"], "retroarch");
        assert_eq!(v["game"]["name"], "Game (USA, Europe)");
        let v: serde_json::Value = serde_json::from_str(&hello("retroarch", None)).unwrap();
        assert!(v["game"].is_null());
    }

    #[test]
    fn parses_watch_and_ignores_what_it_does_not_know() {
        let m: ServerMessage =
            serde_json::from_str(r#"{"type":"watch","regions":[{"address":33702532,"length":600,"every_ms":1000}]}"#)
                .unwrap();
        match m {
            ServerMessage::Watch { regions } => {
                assert_eq!(
                    regions,
                    vec![Region {
                        address: 0x0202_4284,
                        length: 600,
                        every_ms: 1000
                    }]
                )
            }
            other => panic!("{other:?}"),
        }
        let m: ServerMessage = serde_json::from_str(r#"{"type":"run","command":"rm -rf /"}"#).unwrap();
        assert!(matches!(m, ServerMessage::Unknown));
    }

    #[test]
    fn refuses_a_watch_that_asks_for_too_much() {
        assert!(check_watch(&[region(600, 1000)]).is_ok());
        assert!(check_watch(&[]).is_ok());
        assert!(check_watch(&[region(0, 1000)]).is_err());
        assert!(check_watch(&[region(MAX_REGION_BYTES + 1, 1000)]).is_err());
        assert!(check_watch(&[region(600, MIN_EVERY_MS - 1)]).is_err());
        assert!(check_watch(&vec![region(1, 1000); MAX_REGIONS + 1]).is_err());
        assert!(check_watch(&[region(MAX_REGION_BYTES, 1000); 5]).is_err()); // 320 KiB in total
        assert!(
            check_watch(&[Region {
                address: u32::MAX - 10,
                length: 600,
                every_ms: 1000
            }])
            .is_err()
        );
    }

    #[test]
    fn data_frame_layout() {
        assert_eq!(
            data_frame(0x0202_4284, &[0xAA, 0xBB]),
            vec![1, 0x84, 0x42, 0x02, 0x02, 0, 0xAA, 0xBB]
        );
    }
}
