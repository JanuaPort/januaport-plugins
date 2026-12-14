//! UTF-8-Regeln des Go-Wächters: Ausgabe in Stücken ohne angebrochenes Zeichen
//! (`incompleteTail`) und Reparatur ungültiger Bytes mit U+FFFD je Byte, wie es
//! `json.Marshal` bei einem Go-String tut.

/// Länge von `daten` ohne ein angebrochenes UTF-8-Zeichen am Ende.
pub fn unvollstaendiger_schwanz(_daten: &[u8]) -> usize {
    unimplemented!("S1")
}

/// Ersetzt jedes ungültige Byte durch U+FFFD (nicht je Folge, wie Go).
pub fn repariere(_daten: &[u8]) -> String {
    unimplemented!("S1")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn schwanz_laesst_vollstaendiges_unberuehrt() {
        for d in [
            &b""[..],
            b"abc",
            "äö".as_bytes(),
            "a€".as_bytes(),
            "a😀".as_bytes(),
        ] {
            assert_eq!(unvollstaendiger_schwanz(d), d.len(), "{d:?}");
        }
    }

    #[test]
    fn schwanz_schneidet_angebrochene_zeichen_ab() {
        assert_eq!(unvollstaendiger_schwanz(b"a\xc3"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"a\xe2\x82"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"a\xe2"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"a\xf0\x9f\x98"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"a\xf0\x9f"), 1);
        assert_eq!(unvollstaendiger_schwanz(b"\xc3"), 0);
    }

    #[test]
    fn schwanz_haelt_ungueltiges_fuer_vollstaendig() {
        // Ein ungültiger Anfang wird als Zeichen der Breite 1 repariert, nie zurückgehalten.
        for d in [
            &b"a\xff"[..],
            b"a\xc0",
            b"a\xe0\x80",
            b"a\xed\xa0",
            b"a\xf4\x90",
            b"a\x80",
            b"a\xf5",
        ] {
            assert_eq!(unvollstaendiger_schwanz(d), d.len(), "{d:?}");
        }
    }

    #[test]
    fn repariere_je_byte() {
        assert_eq!(repariere(b"ok"), "ok");
        assert_eq!(repariere("äö€".as_bytes()), "äö€");
        assert_eq!(repariere(b"a\xffb"), "a\u{fffd}b");
        // Abgeschnittenes Dreibytezeichen: zwei Bytes, zwei Ersatzzeichen (Go), nicht eines.
        assert_eq!(repariere(b"\xe2\x82"), "\u{fffd}\u{fffd}");
        assert_eq!(repariere(b"\x80\x80"), "\u{fffd}\u{fffd}");
    }
}
