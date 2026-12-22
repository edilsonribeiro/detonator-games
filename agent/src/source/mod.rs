//! Where game memory comes from. The rest of the agent only knows this trait (ADR 0013).

use std::io;

use crate::protocol::Game;

pub mod retroarch;

pub trait MemorySource {
    /// Short name sent to the server for diagnostics.
    fn name(&self) -> &'static str;
    /// The game running now, or `None` when nothing is running.
    fn game(&mut self) -> io::Result<Option<Game>>;
    /// Reads `length` bytes of the running game's memory. A source never writes.
    fn read(&mut self, address: u32, length: usize) -> io::Result<Vec<u8>>;
}
