//! Rust-Wächter des Skript-Läufers (JanuaPort/januaport#1923): PID 1 der
//! Sandbox, verhaltensgleich zum Go-Wächter laut `contract/waechter.md`.

#[cfg(not(target_os = "linux"))]
compile_error!("der Wächter läuft nur unter Linux");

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
use std::time::{Duration, Instant};
use vorgaben::{Konfig, MIN_LEBENSZEIT_MS};

/// Pause zwischen zwei Verbindungsversuchen zum vermittler.
const WIEDERHOLPAUSE: Duration = Duration::from_millis(200);

fn main() -> ExitCode {
    let start = Instant::now();
    // M2 und T5: DUMPABLE zuerst, danach der Signal-Handler, danach alles andere.
    // Zwischen exec und Handler wirft der Kernel ein SIGTERM an PID 1 weg; das kostet
    // `docker stop` nur die Frist, bis SIGKILL kommt. Nichts darf davor passieren,
    // was Zeit braucht oder das Skript berührt.
    if system::dumpable_aus().is_err() {
        eprintln!("guard: PR_SET_DUMPABLE fehlgeschlagen");
        return ExitCode::from(1);
    }
    if system::beendigungssignale_abfangen().is_err() {
        eprintln!("guard: Signalbehandlung fehlgeschlagen");
        return ExitCode::from(1);
    }
    // kill(-1) trifft nur als Init des eigenen PID-Namensraums das Richtige.
    if std::process::id() != 1 {
        eprintln!("guard: nicht PID 1");
        return ExitCode::from(1);
    }
    let Some(hello) = selbsttest::hello() else {
        eprintln!("guard: keine Zufallsbytes");
        return ExitCode::from(1);
    };
    let konf = Konfig::standard();
    let (verbindung, job) = lauf::warte_auf_job(&konf.socket, &hello, WIEDERHOLPAUSE);
    let mut abschluss = lauf::fuehre_aus(&konf, verbindung, job);
    let restprozesse = ende::beende(
        &mut abschluss,
        start,
        Duration::from_millis(MIN_LEBENSZEIT_MS),
    );
    ExitCode::from(if restprozesse { 2 } else { 0 })
}
