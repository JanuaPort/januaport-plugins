//! Ablauf des Wächters: auf den job warten, das Skript starten, drei Pumpen,
//! Ende melden. Nichts hier ruft `kill(-1)`: das bleibt in `ende` und `main`.

use crate::draht::{Exited, Hello, Job, SkriptFehler};
use std::os::unix::net::UnixStream;
use std::path::Path;
use std::process::ExitStatus;
use std::time::Duration;

/// Baut das `exited` aus dem Prozessstatus des direkten Kindes und der
/// Fehlermeldung des Bootstraps: Exit-Code oder, bei einem Signal, Code -1
/// samt Signalnummer.
pub fn exited_aus_status(_status: ExitStatus, _fehler: Option<&SkriptFehler>) -> Exited {
    unimplemented!("S1")
}

/// Verbindet sich, meldet `hello` und wartet auf den `job`. Ein ungültiger oder
/// abgeschnittener Rahmen schließt die Verbindung; nach `pause` folgt eine neue,
/// mit derselben Instanz: In dieser Instanz lief noch kein Skript.
pub fn warte_auf_job(_socket: &Path, _hello: &Hello, _pause: Duration) -> (UnixStream, Job) {
    unimplemented!("S1")
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::draht::TYP_HELLO;
    use crate::rahmen::{MAX_JOB_RAHMEN, lies_rahmen, schreibe_rahmen};
    use std::os::unix::net::UnixListener;
    use std::os::unix::process::ExitStatusExt;

    fn hello() -> Hello {
        Hello {
            r#type: TYP_HELLO,
            instance: "0123456789abcdef0123456789abcdef".into(),
            isolation: "standard",
            seccomp: 2,
            profile: "jnpt",
        }
    }

    #[test]
    fn exited_aus_exit_code() {
        for code in [0, 1, 3, 255] {
            let e = exited_aus_status(ExitStatus::from_raw(code << 8), None);
            assert_eq!(e, Exited::mit_code(code));
        }
    }

    #[test]
    fn exited_aus_signal_hat_code_minus_eins() {
        for sig in [9, 11, 15] {
            let e = exited_aus_status(ExitStatus::from_raw(sig), None);
            assert_eq!((e.code, e.signal), (-1, sig));
        }
    }

    #[test]
    fn exited_traegt_die_fehlermeldung_des_bootstraps() {
        let f = SkriptFehler {
            error_type: "ValueError".into(),
            error_at: "p/main.py:3".into(),
        };
        let e = exited_aus_status(ExitStatus::from_raw(1 << 8), Some(&f));
        assert_eq!(
            (e.code, e.error_type.as_str(), e.error_at.as_str()),
            (1, "ValueError", "p/main.py:3")
        );
    }

    #[test]
    fn ungueltiger_job_schliesst_und_meldet_dieselbe_instanz_erneut() {
        let dir = std::env::temp_dir().join(format!("jnpt-waechter-test-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let sock = dir.join("sandbox.sock");
        let _ = std::fs::remove_file(&sock);
        let ln = UnixListener::bind(&sock).unwrap();
        let server = std::thread::spawn(move || {
            let mut instanzen = Vec::new();
            // Verbindung 1 bis 4: kein JSON, Länge 0, falscher Typ, Überlänge; Verbindung 5: gültiger job.
            for i in 0..5 {
                let (mut c, _) = ln.accept().unwrap();
                let h = lies_rahmen(&mut c, MAX_JOB_RAHMEN).unwrap();
                instanzen.push(
                    serde_json::from_slice::<serde_json::Value>(&h).unwrap()["instance"]
                        .as_str()
                        .unwrap()
                        .to_string(),
                );
                match i {
                    0 => schreibe_rahmen(&mut c, b"nope!").unwrap(),
                    1 => std::io::Write::write_all(&mut c, &0u32.to_be_bytes()).unwrap(),
                    2 => schreibe_rahmen(&mut c, br#"{"type":"hello"}"#).unwrap(),
                    3 => std::io::Write::write_all(&mut c, &0xFFFF_FFFFu32.to_be_bytes()).unwrap(),
                    _ => {
                        schreibe_rahmen(&mut c, br#"{"type":"job","entry":"main.py","files":[]}"#)
                            .unwrap();
                        std::thread::sleep(Duration::from_millis(200));
                    }
                }
            }
            instanzen
        });
        let (_conn, job) = warte_auf_job(&sock, &hello(), Duration::from_millis(20));
        assert_eq!(job.entry, "main.py");
        let instanzen = server.join().unwrap();
        assert_eq!(instanzen.len(), 5);
        assert!(
            instanzen
                .iter()
                .all(|i| *i == "0123456789abcdef0123456789abcdef"),
            "{instanzen:?}"
        );
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn ohne_socket_wird_wiederholt_bis_er_da_ist() {
        let dir = std::env::temp_dir().join(format!("jnpt-waechter-test2-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let sock = dir.join("sandbox.sock");
        let _ = std::fs::remove_file(&sock);
        let sock2 = sock.clone();
        let server = std::thread::spawn(move || {
            std::thread::sleep(Duration::from_millis(150));
            let ln = UnixListener::bind(&sock2).unwrap();
            let (mut c, _) = ln.accept().unwrap();
            lies_rahmen(&mut c, MAX_JOB_RAHMEN).unwrap();
            schreibe_rahmen(&mut c, br#"{"type":"job","entry":"x.py"}"#).unwrap();
            std::thread::sleep(Duration::from_millis(100));
        });
        let (_c, job) = warte_auf_job(&sock, &hello(), Duration::from_millis(20));
        assert_eq!(job.entry, "x.py");
        server.join().unwrap();
        let _ = std::fs::remove_dir_all(&dir);
    }
}
