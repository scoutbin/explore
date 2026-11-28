//! Sample crate.
use std::collections::{HashMap, HashSet};
use crate::util::*;
use a::b as c;
use std::fmt;
extern crate serde;

/// MAX caps the sessions of one user.
pub(crate) const MAX: u32 = 8;
const HIDDEN: &str = "x";
static mut COUNTER: u32 = 0;

/// Util holds helpers.
pub mod util {
    pub fn helper() {}
}
mod ext;

/// Pair is two values.
#[derive(Debug, Clone)]
pub struct Pair<K, V> {
    /// The key.
    pub key: K,
    val: V,
    pub(crate) n: u8,
}
struct Unit;
pub struct Tup(pub u8, u8);
pub union Bits {
    a: u32,
    pub b: f32,
}
/// Alias is a byte vector.
pub type Alias = Vec<u8>;

/// Shape is a kind of shape.
pub enum Shape {
    Dot,
    Circle(u8),
    Rect { w: u8, h: u8 },
    Fixed = 4,
}

pub trait Area: Sized {
    const SIDES: u8;
    type Out;
    /// Area returns the area.
    fn area(&self) -> Self::Out;
    fn name(&self) -> String {
        String::new()
    }
}

impl<K> Pair<K, u8> {
    pub const ZERO: u8 = 0;
    /// new builds a pair.
    #[inline]
    pub fn new(key: K) -> Self {
        Self::build();
        key.touch();
        helper()
    }
    fn build() {}
}

impl Area for Unit {
    type Out = u8;
    fn area(&self) -> u8 {
        0
    }
}

macro_rules! mk {
    () => {};
}

extern "C" {
    fn ext_fn();
}

/// run does the work.
pub async fn run<T>(x: T) -> Result<(), fmt::Error>
where
    T: Copy,
{
    fn inner() {}
    mk!();
    println!("x");
    Ok(())
}
fn private() {}
