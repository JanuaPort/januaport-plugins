//! Rahmenprotokoll zum vermittler und zum Bootstrap: 4 Byte Länge big-endian,
//! dann die Nutzlast (UTF-8-JSON). Gegenstück zu `internal/frame` im Go-Wächter.

use std::io::{self, Read, Write};

/// Grenze für jeden Rahmen, den der Wächter liest (Vertrag A.1, `MaxJobFrame`).
pub const MAX_JOB_RAHMEN: usize = 8 << 20;

#[derive(Debug)]
pub enum RahmenFehler {
    /// Länge 0: nie gültiges JSON.
    Leer,
    /// Das Längenfeld übersteigt die Grenze; der Körper wurde nicht gelesen.
    ZuGross,
    /// Der Strom endete sauber vor dem ersten Byte eines Rahmens.
    Eof,
    /// Der Strom endete im Längenfeld oder im Körper.
    Abgeschnitten,
    Io(io::Error),
}

/// Liest einen Rahmen mit höchstens `max` Byte Nutzlast. Die Grenze wird am
/// Längenfeld geprüft, vor jeder Allokation und ohne den Körper zu lesen.
pub fn lies_rahmen<R: Read>(_r: &mut R, _max: usize) -> Result<Vec<u8>, RahmenFehler> {
    unimplemented!("S1")
}

/// Schreibt einen Rahmen mit einem einzigen `write`-Aufruf auf den Strom.
pub fn schreibe_rahmen<W: Write>(_w: &mut W, _nutzlast: &[u8]) -> io::Result<()> {
    unimplemented!("S1")
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Cursor;

    fn mit_kopf(n: u32, rest: &[u8]) -> Vec<u8> {
        let mut v = n.to_be_bytes().to_vec();
        v.extend_from_slice(rest);
        v
    }

    /// Zählt, wie viele Byte tatsächlich gelesen wurden.
    struct Zaehler<R> {
        inner: R,
        gelesen: usize,
    }
    impl<R: Read> Read for Zaehler<R> {
        fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
            let n = self.inner.read(buf)?;
            self.gelesen += n;
            Ok(n)
        }
    }

    #[test]
    fn liest_laenge_und_koerper() {
        let mut r = Cursor::new(mit_kopf(5, b"hallo-und-mehr"));
        assert_eq!(lies_rahmen(&mut r, 64).unwrap(), b"hallo");
        assert_eq!(r.position(), 9);
    }

    #[test]
    fn laenge_null_ist_leer() {
        let mut r = Cursor::new(mit_kopf(0, b"x"));
        assert!(matches!(lies_rahmen(&mut r, 64), Err(RahmenFehler::Leer)));
    }

    #[test]
    fn ueberlaenge_wird_am_laengenfeld_abgelehnt_ohne_den_koerper_zu_lesen() {
        for n in [65u32, 1 << 20, 0xFFFF_FFFF] {
            let mut r = Zaehler {
                inner: Cursor::new(mit_kopf(n, b"")),
                gelesen: 0,
            };
            assert!(
                matches!(lies_rahmen(&mut r, 64), Err(RahmenFehler::ZuGross)),
                "n = {n}"
            );
            assert_eq!(r.gelesen, 4, "nur das Längenfeld darf gelesen sein");
        }
    }

    #[test]
    fn genau_die_grenze_wird_gelesen_eins_mehr_nicht() {
        let mut ok = vec![0u8; 4 + MAX_JOB_RAHMEN];
        ok[..4].copy_from_slice(&(MAX_JOB_RAHMEN as u32).to_be_bytes());
        assert_eq!(
            lies_rahmen(&mut Cursor::new(ok), MAX_JOB_RAHMEN)
                .unwrap()
                .len(),
            MAX_JOB_RAHMEN
        );
        let zu_gross = mit_kopf(MAX_JOB_RAHMEN as u32 + 1, b"");
        assert!(matches!(
            lies_rahmen(&mut Cursor::new(zu_gross), MAX_JOB_RAHMEN),
            Err(RahmenFehler::ZuGross)
        ));
        assert_eq!(MAX_JOB_RAHMEN, 8_388_608);
    }

    #[test]
    fn leerer_strom_ist_eof_abgeschnittenes_ist_abgeschnitten() {
        assert!(matches!(
            lies_rahmen(&mut Cursor::new(Vec::new()), 64),
            Err(RahmenFehler::Eof)
        ));
        assert!(matches!(
            lies_rahmen(&mut Cursor::new(vec![0, 0]), 64),
            Err(RahmenFehler::Abgeschnitten)
        ));
        let kurz = mit_kopf(100, b"0123456789");
        assert!(matches!(
            lies_rahmen(&mut Cursor::new(kurz), 1000),
            Err(RahmenFehler::Abgeschnitten)
        ));
    }

    #[test]
    fn schreibt_kopf_und_koerper_in_einem_write() {
        struct EinWrite(Vec<Vec<u8>>);
        impl Write for EinWrite {
            fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
                self.0.push(buf.to_vec());
                Ok(buf.len())
            }
            fn flush(&mut self) -> io::Result<()> {
                Ok(())
            }
        }
        let mut w = EinWrite(Vec::new());
        schreibe_rahmen(&mut w, br#"{"type":"x"}"#).unwrap();
        assert_eq!(w.0.len(), 1);
        assert_eq!(w.0[0], mit_kopf(12, br#"{"type":"x"}"#));
    }
}
