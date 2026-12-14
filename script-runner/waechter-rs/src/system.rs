//! Alle Aufrufe in den Kernel, an einer Stelle. Nur hier steht `unsafe`; jeder
//! Block trägt seine Begründung (SEC T6, `clippy::undocumented_unsafe_blocks`).

use std::io;
use std::os::fd::RawFd;
use std::os::unix::process::CommandExt;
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
    // SAFETY: prctl mit PR_SET_DUMPABLE nimmt nur Ganzzahlen und berührt keinen Speicher.
    let r = unsafe { libc::prctl(libc::PR_SET_DUMPABLE, 0, 0, 0, 0) };
    if r < 0 {
        return Err(io::Error::last_os_error());
    }
    Ok(())
}

/// Der Handler tut nichts: Er genügt, damit der Kernel das Signal an PID 1 zustellt
/// und das Skript es nicht erbt (ein gesetzter Handler wird bei exec zurückgesetzt).
extern "C" fn nichts_tun(_signal: libc::c_int) {}

/// Handler für SIGTERM, SIGINT und SIGHUP, nie `SIG_IGN` (#1785): ein
/// ignoriertes Signal erbte das Skript über exec.
pub fn beendigungssignale_abfangen() -> io::Result<()> {
    for signal in [libc::SIGTERM, libc::SIGINT, libc::SIGHUP] {
        // SAFETY: sigaction bekommt eine vollständig initialisierte Struktur auf dem
        // Stack und einen `extern "C"`-Handler ohne Zustand; der alte Zustand wird verworfen.
        let r = unsafe {
            let mut aktion: libc::sigaction = std::mem::zeroed();
            aktion.sa_sigaction = nichts_tun as extern "C" fn(libc::c_int) as libc::sighandler_t;
            aktion.sa_flags = libc::SA_RESTART;
            libc::sigemptyset(&mut aktion.sa_mask);
            libc::sigaction(signal, &aktion, std::ptr::null_mut())
        };
        if r < 0 {
            return Err(io::Error::last_os_error());
        }
    }
    Ok(())
}

/// `kill(-1, SIGKILL)`: trifft nur als Init des eigenen PID-Namensraums das Richtige.
pub fn kill_alle() {
    // SAFETY: kill nimmt nur Ganzzahlen; der Fehlerfall (keine Ziele) ist ohne Folge.
    unsafe {
        libc::kill(-1, libc::SIGKILL);
    }
}

/// Erntet höchstens ein Kind per `wait4(-1, WNOHANG)`.
pub fn ernte_ein_kind() -> Ernte {
    let mut status: libc::c_int = 0;
    // SAFETY: `status` ist ein gültiger Zeiger auf eine lebende Variable, rusage ist NULL.
    let r = unsafe { libc::wait4(-1, &mut status, libc::WNOHANG, std::ptr::null_mut()) };
    match r {
        0 => Ernte::NichtsBereit,
        n if n > 0 => Ernte::Geerntet,
        _ if io::Error::last_os_error().raw_os_error() == Some(libc::EINTR) => Ernte::NichtsBereit,
        _ => Ernte::KeineKinder,
    }
}

/// Kernel-Version wie `uname -r`.
pub fn uname_release() -> Option<String> {
    // SAFETY: `utsname` besteht nur aus Zeichenfeldern, Nullbytes sind ein gültiger Wert.
    let mut name: libc::utsname = unsafe { std::mem::zeroed() };
    // SAFETY: uname schreibt in die eben angelegte Struktur und liest nichts.
    if unsafe { libc::uname(&mut name) } < 0 {
        return None;
    }
    #[allow(clippy::unnecessary_cast)] // c_char ist je nach Architektur i8 oder u8
    let bytes: Vec<u8> = name
        .release
        .iter()
        .take_while(|&&c| c != 0)
        .map(|&c| c as u8)
        .collect();
    Some(String::from_utf8_lossy(&bytes).into_owned())
}

/// Errno von `process_vm_readv(0, NULL, 0, NULL, 0, 0)`.
pub fn process_vm_readv_errno() -> i32 {
    // SAFETY: alle Zeiger sind NULL bei Länge 0; der Kernel liest nichts aus dem Prozess.
    let r = unsafe {
        libc::syscall(
            libc::SYS_process_vm_readv,
            0,
            std::ptr::null::<libc::iovec>(),
            0,
            std::ptr::null::<libc::iovec>(),
            0,
            0,
        )
    };
    if r >= 0 {
        return 0;
    }
    io::Error::last_os_error().raw_os_error().unwrap_or(0)
}

/// Körper von `pre_exec`: läuft zwischen fork und exec, nur Syscalls, ohne
/// Allokation, ohne Lock, ohne Ausgabe. Alle Dispositionen auf SIG_DFL, Maske
/// leer, `fd` genau als Deskriptor 3 ohne CLOEXEC, alle Deskriptoren ab 4 geschlossen.
pub fn kind_vorbereiten(fd: RawFd) -> io::Result<()> {
    // SAFETY: zwischen fork und exec nur async-signal-sichere Syscalls auf Stack-Daten;
    // SIGKILL und SIGSTOP lehnt der Kernel ab, das ist gewollt und wird übergangen.
    unsafe {
        let mut standard: libc::sigaction = std::mem::zeroed();
        standard.sa_sigaction = libc::SIG_DFL;
        for signal in 1..=64 {
            libc::sigaction(signal, &standard, std::ptr::null_mut());
        }
        let mut leer: libc::sigset_t = std::mem::zeroed();
        libc::sigemptyset(&mut leer);
        if libc::sigprocmask(libc::SIG_SETMASK, &leer, std::ptr::null_mut()) < 0 {
            return Err(io::Error::last_os_error());
        }
        let ziel = if fd == 3 { 3 } else { libc::dup2(fd, 3) };
        if ziel < 0 || libc::fcntl(3, libc::F_SETFD, 0) < 0 {
            return Err(io::Error::last_os_error());
        }
        // Alles ab 4 als close-on-exec markieren: Auch ein ohne CLOEXEC geerbter Deskriptor
        // des Elternprozesses gelangt so nie ins Skript (W1). Nur markieren, nicht schließen:
        // Die CLOEXEC-Pipe von std meldet einen exec-Fehler sonst nicht mehr als Startfehler
        // (SEC-Hinweis H1, #1923). Scheitert der Aufruf, startet kein Skript (fail-closed).
        if libc::syscall(
            libc::SYS_close_range,
            4u32,
            u32::MAX,
            libc::CLOSE_RANGE_CLOEXEC,
        ) < 0
        {
            return Err(io::Error::last_os_error());
        }
    }
    Ok(())
}

/// Hängt `kind_vorbereiten` an den Befehl.
pub fn kind_befehl_vorbereiten(cmd: &mut Command, fd: RawFd) {
    // SAFETY: der Closure ruft nur `kind_vorbereiten`, das ausschließlich Syscalls absetzt.
    unsafe {
        cmd.pre_exec(move || kind_vorbereiten(fd));
    }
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
    fn exec_fehler_kommt_als_startfehler() {
        let (a, _b) = UnixStream::pair().unwrap();
        let mut cmd = Command::new("/gibt/es/nicht");
        kind_befehl_vorbereiten(&mut cmd, a.as_raw_fd());
        assert!(cmd.spawn().is_err(), "exec-Fehler als Erfolg gemeldet");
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
