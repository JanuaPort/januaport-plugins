//! Begrenzter Puffer für den ausdrücklichen Lauf-Log des Skripts (M4/M6, SEC B2),
//! Gegenstück zu `internal/runlog`: 64 KiB samt Marke, nie ein geteiltes
//! UTF-8-Zeichen, nach dem Kürzen werden weitere Texte verworfen.

pub const MAX_BYTES: usize = 64 << 10;
pub const MARKE: &str = "\n[gekürzt]\n";

pub struct LogPuffer {
    belegt: usize,
    gekuerzt: bool,
}

impl LogPuffer {
    pub fn neu() -> Self {
        LogPuffer {
            belegt: 0,
            gekuerzt: false,
        }
    }

    /// Übernimmt `text` und liefert genau die neu akzeptierten Bytes (bei
    /// Überlauf samt Marke) zur sofortigen Weitergabe; nach dem Kürzen leer.
    pub fn anhaengen(&mut self, text: &str) -> String {
        if self.gekuerzt {
            return String::new();
        }
        let grenze = MAX_BYTES - MARKE.len();
        let mut angenommen = String::new();
        for zeichen in text.chars() {
            let breite = zeichen.len_utf8();
            if self.belegt + breite > grenze {
                angenommen.push_str(MARKE);
                self.belegt += MARKE.len();
                self.gekuerzt = true;
                break;
            }
            angenommen.push(zeichen);
            self.belegt += breite;
        }
        angenommen
    }

    pub fn gekuerzt(&self) -> bool {
        self.gekuerzt
    }

    #[cfg(test)]
    pub fn belegt(&self) -> usize {
        self.belegt
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn kurzer_text_wird_unveraendert_zurueckgegeben() {
        let mut p = LogPuffer::neu();
        assert_eq!(p.anhaengen("hallo\n"), "hallo\n");
        assert_eq!(p.anhaengen("welt\n"), "welt\n");
        assert!(!p.gekuerzt());
        assert_eq!(p.belegt(), 11);
    }

    #[test]
    fn ueberlauf_kuerzt_mit_marke_innerhalb_von_64_kib() {
        let mut p = LogPuffer::neu();
        let frei = MAX_BYTES - MARKE.len();
        let aus = p.anhaengen(&"a".repeat(MAX_BYTES + 100));
        assert!(p.gekuerzt());
        assert_eq!(aus.len(), MAX_BYTES);
        assert!(aus.ends_with(MARKE));
        assert_eq!(&aus[..frei], "a".repeat(frei));
        assert_eq!(p.belegt(), MAX_BYTES);
        assert_eq!(p.anhaengen("mehr"), "");
        assert_eq!(p.belegt(), MAX_BYTES);
    }

    #[test]
    fn genau_die_nutzkapazitaet_kuerzt_noch_nicht() {
        let mut p = LogPuffer::neu();
        let frei = MAX_BYTES - MARKE.len();
        assert_eq!(p.anhaengen(&"a".repeat(frei)).len(), frei);
        assert!(!p.gekuerzt());
        assert!(p.anhaengen("b").ends_with(MARKE));
        assert!(p.gekuerzt());
    }

    #[test]
    fn mehrbytezeichen_wird_nie_geteilt() {
        let mut p = LogPuffer::neu();
        let frei = MAX_BYTES - MARKE.len();
        // Ein Byte vor der Kapazität beginnt ein Zweibytezeichen: es passt nicht mehr.
        let aus = p.anhaengen(&format!("{}{}", "a".repeat(frei - 1), "ä"));
        assert!(p.gekuerzt());
        assert!(aus.starts_with(&"a".repeat(frei - 1)));
        assert_eq!(&aus[frei - 1..], MARKE);
        assert!(std::str::from_utf8(aus.as_bytes()).is_ok());
    }

    #[test]
    fn marke_hat_zwoelf_byte() {
        assert_eq!(MARKE.len(), 12);
    }
}
