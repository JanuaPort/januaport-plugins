//! Auswertung der Selbstauskunft für `hello` (Vertrag A.1): Seccomp-Modus,
//! Isolation aus `uname -r`, Profil aus dem Fehlercode von `process_vm_readv`.

use crate::draht::{Hello, TYP_HELLO};
use crate::system;
use std::fmt::Write as _;
use std::fs::File;
use std::io::Read;

/// Feld `Seccomp:` aus /proc/self/status; -1, wenn es fehlt oder unlesbar ist.
pub fn seccomp_aus_status(status: &str) -> i64 {
    status
        .lines()
        .find_map(|zeile| zeile.strip_prefix("Seccomp:"))
        .and_then(|wert| wert.trim().parse().ok())
        .unwrap_or(-1)
}

/// `gvisor`, wenn die Kernel-Version es nennt, sonst `standard`.
pub fn isolation_aus_release(release: &str) -> &'static str {
    if release.to_ascii_lowercase().contains("gvisor") {
        "gvisor"
    } else {
        "standard"
    }
}

/// `jnpt` nur bei EPERM, sonst `other`: nur unser Profil sperrt `process_vm_readv`.
pub fn profil_aus_errno(errno: i32) -> &'static str {
    if errno == libc::EPERM {
        "jnpt"
    } else {
        "other"
    }
}

/// Kleinbuchstaben-Hex, zwei Zeichen je Byte.
pub fn hex(bytes: &[u8]) -> String {
    let mut aus = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        let _ = write!(aus, "{b:02x}");
    }
    aus
}

/// 16 Zufallsbyte aus dem Kernel als Instanzkennung (32 Hexzeichen).
fn neue_instanz() -> Option<String> {
    let mut zufall = [0u8; 16];
    File::open("/dev/urandom")
        .and_then(|mut f| f.read_exact(&mut zufall))
        .ok()?;
    Some(hex(&zufall))
}

/// Das `hello` dieser Instanz; `None`, wenn der Kernel keine Zufallsbytes liefert.
pub fn hello() -> Option<Hello> {
    let status = std::fs::read_to_string("/proc/self/status").unwrap_or_default();
    let isolation = system::uname_release().map_or("standard", |r| isolation_aus_release(&r));
    Some(Hello {
        r#type: TYP_HELLO,
        instance: neue_instanz()?,
        isolation,
        seccomp: seccomp_aus_status(&status),
        profile: profil_aus_errno(system::process_vm_readv_errno()),
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn seccomp_feld() {
        assert_eq!(
            seccomp_aus_status("Name:\tx\nSeccomp:\t2\nSeccomp_filters:\t1\n"),
            2
        );
        assert_eq!(seccomp_aus_status("Seccomp:\t0\n"), 0);
        assert_eq!(seccomp_aus_status("Seccomp:   2  \n"), 2);
        assert_eq!(seccomp_aus_status("Name:\tx\n"), -1);
        assert_eq!(seccomp_aus_status(""), -1);
        assert_eq!(seccomp_aus_status("Seccomp:\tx\n"), -1);
        assert_eq!(seccomp_aus_status("Seccomp_filters:\t1\n"), -1);
        // Das erste Vorkommen zählt, wie im Go-Wächter.
        assert_eq!(seccomp_aus_status("Seccomp:\t1\nSeccomp:\t2\n"), 1);
    }

    #[test]
    fn hex_ist_klein_und_zweistellig() {
        assert_eq!(hex(&[0, 1, 0xab, 0xff]), "0001abff");
        assert_eq!(hex(&[]), "");
    }

    #[test]
    fn hello_hat_32_hexzeichen_und_gueltige_werte() {
        let a = hello().unwrap();
        let b = hello().unwrap();
        assert_eq!(a.instance.len(), 32);
        assert!(
            a.instance
                .bytes()
                .all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c))
        );
        assert_ne!(a.instance, b.instance);
        assert!(["standard", "gvisor"].contains(&a.isolation));
        assert!(["jnpt", "other"].contains(&a.profile));
    }

    #[test]
    fn isolation() {
        assert_eq!(isolation_aus_release("6.18.0-generic"), "standard");
        assert_eq!(isolation_aus_release("4.19.0-gvisor"), "gvisor");
        assert_eq!(isolation_aus_release("4.4.0-GVisor"), "gvisor");
        assert_eq!(isolation_aus_release(""), "standard");
    }

    #[test]
    fn profil_nur_bei_eperm() {
        assert_eq!(profil_aus_errno(libc::EPERM), "jnpt");
        for e in [0, libc::EINVAL, libc::ENOSYS, libc::EACCES, libc::EFAULT] {
            assert_eq!(profil_aus_errno(e), "other", "errno {e}");
        }
    }
}
