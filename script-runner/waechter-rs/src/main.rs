//! Rust-Wächter des Skript-Läufers (JanuaPort/januaport#1923): PID 1 der
//! Sandbox, verhaltensgleich zum Go-Wächter laut `contract/waechter.md`.

mod base64;
mod draht;
mod ende;
mod lauf;
mod logpuffer;
mod rahmen;
mod selbsttest;
mod system;
mod utf8;
mod vorgaben;

use std::process::ExitCode;

fn main() -> ExitCode {
    eprintln!("nicht implementiert (#1923)");
    ExitCode::from(1)
}
