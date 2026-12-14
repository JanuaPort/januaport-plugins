//! Ende des Laufs (Vertrag A.3): feste Reihenfolge, getrennt von echten
//! Prozessen, damit sie ohne Namensraum prüfbar ist.

use std::time::{Duration, Instant};

pub trait EndeOps {
    fn sende_exited(&mut self);
    fn kill_alle(&mut self);
    fn ernte_alle(&mut self);
    fn andere_leben(&mut self) -> bool;
    fn schliesse(&mut self);
    fn schlafe_bis(&mut self, zeitpunkt: Instant);
}

/// exited → kill(-1) → ernten → Restprozesse? → schließen → warten bis
/// `start + mindestens`. Lebt nach dem Ernten noch etwas, endet der Wächter
/// sofort (V3); `true` heißt: sofort mit Exit 2 beenden.
pub fn beende(ops: &mut dyn EndeOps, start: Instant, mindestens: Duration) -> bool {
    ops.sende_exited();
    ops.kill_alle();
    ops.ernte_alle();
    if ops.andere_leben() {
        return true;
    }
    ops.schliesse();
    ops.schlafe_bis(start + mindestens);
    false
}

#[cfg(test)]
mod tests {
    use super::*;

    struct Protokoll {
        schritte: Vec<&'static str>,
        rest: bool,
        schlaf_bis: Option<Instant>,
    }
    impl EndeOps for Protokoll {
        fn sende_exited(&mut self) {
            self.schritte.push("exited");
        }
        fn kill_alle(&mut self) {
            self.schritte.push("kill");
        }
        fn ernte_alle(&mut self) {
            self.schritte.push("ernte");
        }
        fn andere_leben(&mut self) -> bool {
            self.schritte.push("rest?");
            self.rest
        }
        fn schliesse(&mut self) {
            self.schritte.push("schliessen");
        }
        fn schlafe_bis(&mut self, zeitpunkt: Instant) {
            self.schritte.push("schlafen");
            self.schlaf_bis = Some(zeitpunkt);
        }
    }

    #[test]
    fn reihenfolge_ohne_rest() {
        let mut p = Protokoll {
            schritte: vec![],
            rest: false,
            schlaf_bis: None,
        };
        let start = Instant::now();
        assert!(!beende(&mut p, start, Duration::from_millis(10_500)));
        assert_eq!(
            p.schritte,
            ["exited", "kill", "ernte", "rest?", "schliessen", "schlafen"]
        );
        assert_eq!(p.schlaf_bis, Some(start + Duration::from_millis(10_500)));
    }

    #[test]
    fn rest_beendet_sofort_ohne_schliessen_und_warten() {
        let mut p = Protokoll {
            schritte: vec![],
            rest: true,
            schlaf_bis: None,
        };
        assert!(beende(&mut p, Instant::now(), Duration::from_secs(10)));
        assert_eq!(p.schritte, ["exited", "kill", "ernte", "rest?"]);
    }
}
