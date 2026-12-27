package client

// Stilllegen belegt beide Plätze für immer, wenn gerade kein Skript läuft; danach beginnt keines mehr. So beendet das
// Setup (Paket B, #2136) den Läufer, ohne einen Lauf abzubrechen. Alle anderen Stellen nehmen die Plätze nur mit
// TryLock, deshalb hängt das Beenden nicht.
func (e *Engine) Stilllegen() bool {
	if !e.admission.TryLock() {
		return false
	}
	if !e.runMu.TryLock() {
		e.admission.Unlock()
		return false
	}
	return true
}

// Stilllegen gilt für die laufende Anmeldung; ohne Anmeldung läuft nichts.
func (p *Persoenlich) Stilllegen() bool {
	s, _ := p.aktuell()
	return s == nil || s.engine.Stilllegen()
}
