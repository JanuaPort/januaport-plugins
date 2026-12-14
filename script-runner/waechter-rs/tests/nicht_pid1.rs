//! Ende-zu-Ende ohne Namensraum: Als normaler Prozess (nicht PID 1) meldet der
//! Wächter das, endet mit Exit 1 und verbindet sich nirgends (Vertrag A.2, 1).

use std::process::Command;

#[test]
fn nicht_pid_1_endet_mit_exit_1_und_meldung() {
    let out = Command::new(env!("CARGO_BIN_EXE_jnpt-waechter"))
        .env_clear()
        .output()
        .unwrap();
    assert_eq!(out.status.code(), Some(1));
    assert_eq!(
        String::from_utf8_lossy(&out.stderr).trim(),
        "guard: nicht PID 1"
    );
    assert!(out.stdout.is_empty());
}
