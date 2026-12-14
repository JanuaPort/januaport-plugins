//! Auswertung der Selbstauskunft für `hello` (Vertrag A.1): Seccomp-Modus,
//! Isolation aus `uname -r`, Profil aus dem Fehlercode von `process_vm_readv`.

/// Feld `Seccomp:` aus /proc/self/status; -1, wenn es fehlt oder unlesbar ist.
pub fn seccomp_aus_status(_status: &str) -> i64 {
    unimplemented!("S1")
}

/// `gvisor`, wenn die Kernel-Version es nennt, sonst `standard`.
pub fn isolation_aus_release(_release: &str) -> &'static str {
    unimplemented!("S1")
}

/// `jnpt` nur bei EPERM, sonst `other`: nur unser Profil sperrt `process_vm_readv`.
pub fn profil_aus_errno(_errno: i32) -> &'static str {
    unimplemented!("S1")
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
