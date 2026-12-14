#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn geruest_endet_mit_exit_1_und_fester_meldung() {
        assert_eq!(lauf(), (1, "nicht implementiert (#1923)"));
    }
}
