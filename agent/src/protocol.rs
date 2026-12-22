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
struct Head<'a> {
    protocol: u32,
    agent: &'static str,
    source: &'a str,
    session: &'a str,
    game: Option<&'a Game>,
}

/// One reading to send: where it was read and what was there.
pub type Reading = (u32, Vec<u8>);

/// The body of a sync request:
/// header length (u32 LE) · header JSON · then, per reading: address (u32 LE) · length (u32 LE) · bytes.
pub fn sync_body(source: &str, session: &str, game: Option<&Game>, readings: &[Reading]) -> Vec<u8> {
    let head = Head {
        protocol: PROTOCOL,
        agent: env!("CARGO_PKG_VERSION"),
        source,
        session,
        game,
    };
    let head = serde_json::to_vec(&head).expect("the header is always serializable");
    let mut body = Vec::with_capacity(4 + head.len() + readings.iter().map(|(_, b)| 8 + b.len()).sum::<usize>());
    body.extend_from_slice(&(head.len() as u32).to_le_bytes());
    body.extend_from_slice(&head);
    for (address, bytes) in readings {
        body.extend_from_slice(&address.to_le_bytes());
        body.extend_from_slice(&(bytes.len() as u32).to_le_bytes());
        body.extend_from_slice(bytes);
    }
    body
}

/// A piece of game memory the server asks for.
#[derive(Deserialize, Clone, Copy, PartialEq, Eq, Debug)]
pub struct Region {
    pub address: u32,
    pub length: usize,
    pub every_ms: u64,
}

/// The server's answer to a sync. A list of regions to read is the only thing it can ask for;
/// anything else it sends is ignored.
#[derive(Deserialize, Debug)]
pub struct Reply {
    pub session: String,
    pub interval_ms: u64,
    pub regions: Vec<Region>,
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
    fn sync_body_layout() {
        let game = Game {
            system: "gba".into(),
            name: "Game (USA, Europe)".into(),
            crc32: "84ee4776".into(),
        };
        let body = sync_body(
            "retroarch",
            "abc",
            Some(&game),
            &[(0x0202_4284, vec![0xAA, 0xBB]), (0x0300_5008, vec![1])],
        );
        let n = u32::from_le_bytes(body[..4].try_into().unwrap()) as usize;
        let head: serde_json::Value = serde_json::from_slice(&body[4..4 + n]).unwrap();
        assert_eq!(head["protocol"], 0);
        assert_eq!(head["source"], "retroarch");
        assert_eq!(head["session"], "abc");
        assert_eq!(head["game"]["name"], "Game (USA, Europe)");
        assert_eq!(
            body[4 + n..],
            [
                0x84, 0x42, 0x02, 0x02, 2, 0, 0, 0, 0xAA, 0xBB, 0x08, 0x50, 0x00, 0x03, 1, 0, 0, 0, 1
            ]
        );

        let body = sync_body("retroarch", "", None, &[]);
        let n = u32::from_le_bytes(body[..4].try_into().unwrap()) as usize;
        let head: serde_json::Value = serde_json::from_slice(&body[4..]).unwrap();
        assert!(head["game"].is_null());
        assert_eq!(body.len(), 4 + n);
    }

    #[test]
    fn a_reply_can_only_ask_for_regions() {
        let reply: Reply = serde_json::from_str(
            r#"{"session":"s1","interval_ms":1000,"regions":[{"address":33702532,"length":600,"every_ms":1000}],"run":"rm -rf /"}"#,
        )
        .unwrap();
        assert_eq!(reply.session, "s1");
        assert_eq!(
            reply.regions,
            vec![Region {
                address: 0x0202_4284,
                length: 600,
                every_ms: 1000
            }]
        );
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
}
