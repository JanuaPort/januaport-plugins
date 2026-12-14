//! Alle Aufrufe in den Kernel, an einer Stelle. Nur hier steht `unsafe`; jeder
//! Block trägt seine Begründung (SEC T6, `clippy::undocumented_unsafe_blocks`).

use std::io;
use std::os::fd::RawFd;
use std::process::Command;

/// Ergebnis eines nicht blockierenden Erntens.
#[derive(Debug, PartialEq, Eq)]
pub enum Ernte {
    Geerntet,
    KeineKinder,
    NichtsBereit,
}

/// `PR_SET_DUMPABLE 0`: Das Skript läuft mit derselben UID und darf weder
/// /proc/1/environ noch /proc/1/fd noch /proc/1/mem öffnen (M2).
pub fn dumpable_aus() -> io::Result<()> {
    unimplemented!("S1")
}

/// Handler für SIGTERM, SIGINT und SIGHUP, nie `SIG_IGN` (#1785): ein
/// ignoriertes Signal erbte das Skript über exec.
pub fn beendigungssignale_abfangen() -> io::Result<()> {
    unimplemented!("S1")
}

/// `kill(-1, SIGKILL)`: trifft nur als Init des eigenen PID-Namensraums das Richtige.
pub fn kill_alle() {
    unimplemented!("S1")
}

/// Erntet höchstens ein Kind per `wait4(-1, WNOHANG)`.
pub fn ernte_ein_kind() -> Ernte {
    unimplemented!("S1")
}

/// Kernel-Version wie `uname -r`.
pub fn uname_release() -> Option<String> {
    unimplemented!("S1")
}

/// Errno von `process_vm_readv(0, NULL, 0, NULL, 0, 0)`.
pub fn process_vm_readv_errno() -> i32 {
    unimplemented!("S1")
}

/// Körper von `pre_exec`: läuft zwischen fork und exec, nur Syscalls, ohne
/// Allokation, ohne Lock, ohne Ausgabe. Alle Dispositionen auf SIG_DFL, Maske
/// leer, `fd` genau als Deskriptor 3 ohne CLOEXEC.
pub fn kind_vorbereiten(_fd: RawFd) -> io::Result<()> {
    unimplemented!("S1")
}

/// Hängt `kind_vorbereiten` an den Befehl.
pub fn kind_befehl_vorbereiten(_cmd: &mut Command, _fd: RawFd) {
    unimplemented!("S1")
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::fd::AsRawFd;
    use std::os::unix::net::UnixStream;
    use std::process::Stdio;

    fn feld(status: &str, name: &str) -> String {
        status
            .lines()
            .find_map(|l| l.strip_prefix(&format!("{name}:")))
            .map(|v| v.trim().to_string())
            .unwrap_or_default()
    }

    fn kind_ausgabe(programm: &str, args: &[&str]) -> String {
        let (_ours, theirs) = UnixStream::pair().unwrap();
        let mut cmd = Command::new(programm);
        cmd.args(args)
            .env_clear()
            .stdin(Stdio::null())
            .stderr(Stdio::null())
            .stdout(Stdio::piped());
        kind_befehl_vorbereiten(&mut cmd, theirs.as_raw_fd());
        let out = cmd.output().unwrap();
        assert!(
            out.status.success(),
            "{programm} {args:?}: {:?}",
            out.status
        );
        String::from_utf8(out.stdout).unwrap()
    }

    #[test]
    fn kind_startet_mit_leeren_signalmengen() {
        // Elternseite: SIGUSR1 ignoriert und SIGUSR2 blockiert; das Kind muss beides los sein.
        // SAFETY: nur der Test-Prozess; SIG_IGN und die Maske des aktuellen Threads werden
        // gesetzt, die das Kind laut Vertrag nicht erben darf, und danach zurückgesetzt.
        unsafe {
            libc::signal(libc::SIGUSR1, libc::SIG_IGN);
            let mut set: libc::sigset_t = std::mem::zeroed();
            libc::sigemptyset(&mut set);
            libc::sigaddset(&mut set, libc::SIGUSR2);
            libc::pthread_sigmask(libc::SIG_BLOCK, &set, std::ptr::null_mut());
        }
        let status = kind_ausgabe("cat", &["/proc/self/status"]);
        // SAFETY: stellt den Zustand des Test-Threads wieder her (siehe oben).
        unsafe {
            libc::signal(libc::SIGUSR1, libc::SIG_DFL);
            let mut set: libc::sigset_t = std::mem::zeroed();
            libc::sigemptyset(&mut set);
            libc::sigaddset(&mut set, libc::SIGUSR2);
            libc::pthread_sigmask(libc::SIG_UNBLOCK, &set, std::ptr::null_mut());
        }
        for name in ["SigBlk", "SigIgn", "SigCgt"] {
            assert_eq!(feld(&status, name), "0000000000000000", "{name}");
        }
    }

    #[test]
    fn kind_hat_fd_3_als_socket_und_sonst_nur_0_bis_2() {
        assert!(kind_ausgabe("readlink", &["/proc/self/fd/3"]).starts_with("socket:["));
        let fds: Vec<u32> = kind_ausgabe("ls", &["/proc/self/fd"])
            .split_whitespace()
            .map(|s| s.parse().unwrap())
            .collect();
        for soll in [0, 1, 2, 3] {
            assert!(fds.contains(&soll), "fd {soll} fehlt: {fds:?}");
        }
        // Das Verzeichnis, das `ls` selbst liest, liegt bei 4; mehr darf nicht offen sein.
        assert!(fds.iter().all(|&f| f <= 4), "geerbte Deskriptoren: {fds:?}");
    }

    #[test]
    fn beendigungssignale_werden_abgefangen_nie_ignoriert() {
        beendigungssignale_abfangen().unwrap();
        for sig in [libc::SIGTERM, libc::SIGINT, libc::SIGHUP] {
            // SAFETY: schickt dem eigenen Prozess ein Signal, für das eben ein Handler steht.
            assert_eq!(unsafe { libc::kill(libc::getpid(), sig) }, 0);
        }
        std::thread::sleep(std::time::Duration::from_millis(100)); // Zustellung; ohne Handler endete der Test-Prozess
        let status = std::fs::read_to_string("/proc/self/status").unwrap();
        let maske = |n: &str| u64::from_str_radix(&feld(&status, n), 16).unwrap();
        for sig in [libc::SIGTERM, libc::SIGINT, libc::SIGHUP] {
            let bit = 1u64 << (sig - 1);
            assert_ne!(maske("SigCgt") & bit, 0, "Signal {sig} nicht gefangen");
            assert_eq!(maske("SigIgn") & bit, 0, "Signal {sig} ignoriert");
        }
    }

    #[test]
    fn uname_und_profilprobe_liefern_werte() {
        assert!(!uname_release().unwrap().is_empty());
        // Außerhalb unseres Profils darf process_vm_readv nie EPERM liefern.
        assert_ne!(process_vm_readv_errno(), libc::EPERM);
    }
}
