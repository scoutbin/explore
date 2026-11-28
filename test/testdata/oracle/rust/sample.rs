use std::collections::HashMap;
use std::fmt;

pub const DEFAULT_LIMIT: usize = 50;

/// A named entity stored by the repository.
#[derive(Debug, Clone)]
pub struct Entity {
    pub id: u32,
    pub name: String,
}

pub type Index = HashMap<u32, Entity>;

pub union Raw {
    int: u32,
    float: f32,
}

pub enum Level {
    Low,
    High(u8),
}

/// Anything that can check an entity.
pub trait Validate {
    fn validate(&self, entity: &Entity) -> bool;

    fn label(&self) -> String {
        String::from("validator")
    }
}

pub struct NonEmpty;

impl Validate for NonEmpty {
    fn validate(&self, entity: &Entity) -> bool {
        !entity.name.is_empty()
    }
}

impl Entity {
    pub fn new(id: u32, name: &str) -> Self {
        Entity { id, name: name.to_string() }
    }

    fn shout(&self) -> String {
        self.name.to_uppercase()
    }
}

impl fmt::Display for Entity {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        write!(f, "{}", self.name)
    }
}

macro_rules! twice {
    ($e:expr) => {
        $e + $e
    };
}

pub mod util {
    pub fn clamp(n: usize) -> usize {
        n.min(super::DEFAULT_LIMIT)
    }
}

pub fn load(names: &[&str]) -> Index {
    let mut index = Index::new();
    for (i, name) in names.iter().enumerate() {
        index.insert(i as u32, Entity::new(i as u32, name));
    }
    println!("{}", twice!(index.len()));
    index
}
