//! Decides what to read now and what is worth sending: a region goes out only when it changed.

use std::collections::HashMap;
use std::time::{Duration, Instant};

use crate::protocol::Region;

/// A region is identified by where it is, so readings already sent stay valid when a new watch keeps it.
type Place = (u32, usize);

#[derive(Default)]
pub struct Tracker {
    regions: Vec<Region>,
    sent: HashMap<Place, Vec<u8>>,
    next: HashMap<Place, Instant>,
}

impl Tracker {
    /// Replaces the list of regions to read. Regions that stay keep their state; the others are forgotten.
    pub fn set_watch(&mut self, regions: Vec<Region>) {
        let keep = |place: &Place| regions.iter().any(|r| (r.address, r.length) == *place);
        self.sent.retain(|place, _| keep(place));
        self.next.retain(|place, _| keep(place));
        self.regions = regions;
    }

    /// Forgets everything, for example when the game changes.
    pub fn clear(&mut self) {
        *self = Tracker::default();
    }

    /// Forgets what was sent, keeping the watch: after a failed sync nothing can be assumed delivered.
    pub fn forget_sent(&mut self) {
        self.sent.clear();
    }

    /// The regions whose time to be read has come.
    pub fn due(&self, now: Instant) -> Vec<Region> {
        let is_due = |r: &&Region| self.next.get(&(r.address, r.length)).is_none_or(|at| *at <= now);
        self.regions.iter().filter(is_due).copied().collect()
    }

    fn schedule(&mut self, region: &Region, now: Instant) {
        self.next.insert(
            (region.address, region.length),
            now + Duration::from_millis(region.every_ms),
        );
    }

    /// Records a reading and reports whether it must be sent (first reading, or it changed).
    pub fn record(&mut self, region: &Region, bytes: &[u8], now: Instant) -> bool {
        self.schedule(region, now);
        let place = (region.address, region.length);
        if self.sent.get(&place).is_some_and(|last| last == bytes) {
            return false;
        }
        self.sent.insert(place, bytes.to_vec());
        true
    }

    /// A reading failed: try again at the region's usual pace.
    pub fn failed(&mut self, region: &Region, now: Instant) {
        self.schedule(region, now);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const PARTY: Region = Region {
        address: 0x0202_4284,
        length: 4,
        every_ms: 1000,
    };
    const BOXES: Region = Region {
        address: 0x0202_9000,
        length: 4,
        every_ms: 10_000,
    };

    #[test]
    fn sends_only_what_changed() {
        let (mut t, now) = (Tracker::default(), Instant::now());
        t.set_watch(vec![PARTY]);
        assert!(t.record(&PARTY, &[1, 2, 3, 4], now), "first reading");
        assert!(!t.record(&PARTY, &[1, 2, 3, 4], now), "unchanged");
        assert!(t.record(&PARTY, &[1, 2, 3, 5], now), "changed");
        assert!(!t.record(&PARTY, &[1, 2, 3, 5], now));
    }

    #[test]
    fn each_region_has_its_own_pace() {
        let (mut t, start) = (Tracker::default(), Instant::now());
        t.set_watch(vec![PARTY, BOXES]);
        assert_eq!(t.due(start), vec![PARTY, BOXES]);
        t.record(&PARTY, &[0; 4], start);
        t.failed(&BOXES, start);
        assert!(t.due(start + Duration::from_millis(999)).is_empty());
        assert_eq!(t.due(start + Duration::from_millis(1000)), vec![PARTY]);
        assert_eq!(t.due(start + Duration::from_secs(10)), vec![PARTY, BOXES]);
    }

    #[test]
    fn a_new_watch_keeps_only_the_regions_that_stay() {
        let (mut t, now) = (Tracker::default(), Instant::now());
        t.set_watch(vec![PARTY, BOXES]);
        t.record(&PARTY, &[7; 4], now);
        t.record(&BOXES, &[9; 4], now);

        t.set_watch(vec![PARTY]);
        assert!(!t.record(&PARTY, &[7; 4], now), "kept region is not sent again");
        t.set_watch(vec![PARTY, BOXES]);
        assert_eq!(t.due(now), vec![BOXES], "a region that comes back is read at once");
        assert!(t.record(&BOXES, &[9; 4], now), "and sent again: the server forgot it");

        t.forget_sent();
        assert!(
            t.record(&PARTY, &[7; 4], now),
            "after a failed sync everything is sent again"
        );
        assert!(t.due(now).is_empty(), "but the pace is kept");
        assert_eq!(
            t.due(now + Duration::from_secs(10)),
            vec![PARTY, BOXES],
            "and so is the watch"
        );

        t.clear();
        assert!(t.due(now).is_empty());
        t.set_watch(vec![PARTY]);
        assert!(t.record(&PARTY, &[7; 4], now), "after a clear everything is sent again");
    }
}
