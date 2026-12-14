//! Gerüst für den Rust-Wächter des Skript-Läufers (JanuaPort/januaport#1922).
//!
//! Der Wächter ist noch nicht gebaut: Umsetzung und Maßstab stehen in
//! JanuaPort/januaport#1923. Das Gerüst wird nicht ins Image kopiert; die
//! Nachweise dafür liefern `internal/hygiene/waechter_test.go` und `.dockerignore`.

use std::process::ExitCode;

const NICHT_IMPLEMENTIERT: &str = "nicht implementiert (#1923)";

/// Ergebnis des Gerüsts: Exit-Code und Meldung auf stderr.
fn lauf() -> (u8, &'static str) {
    (1, NICHT_IMPLEMENTIERT)
}

fn main() -> ExitCode {
    let (code, meldung) = lauf();
    eprintln!("{meldung}");
    ExitCode::from(code)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn geruest_endet_mit_exit_1_und_fester_meldung() {
        assert_eq!(lauf(), (1, "nicht implementiert (#1923)"));
    }
}
