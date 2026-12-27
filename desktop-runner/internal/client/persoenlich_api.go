package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"sync"
	"time"
)

// Die HTTP-Seite der PC-Anmeldung (#2136): Frist der Sitzung, 401 und 429, Abholung des Tokens und der eine Claim je
// Klick.

// persoenlicheFrist gilt je API: das Ende der Sitzung und die Sperre nach 429.
type persoenlicheFrist struct {
	ablauf time.Time
	mu     sync.Mutex
	bis    time.Time
}

// Höchste Wartezeit nach 429: Eine kaputte Angabe legt den Läufer nicht für Stunden still.
const maxRetryAfter = 10 * time.Minute

func (p *persoenlicheFrist) sperre(retryAfter string) {
	n, err := strconv.Atoi(retryAfter)
	if err != nil || n < 1 {
		n = 60
	}
	d := min(time.Duration(n)*time.Second, maxRetryAfter)
	p.mu.Lock()
	p.bis = time.Now().Add(d)
	p.mu.Unlock()
}

func (p *persoenlicheFrist) rest() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Until(p.bis)
}

// Persoenlich macht aus der API die einer PC-Anmeldung. Danach gilt: 401 und der Ablauf beenden die Sitzung (onRevoke),
// und nach dem Ablauf geht keine Anfrage mit dem alten Token mehr hinaus.
func (a *API) Persoenlich(ablauf time.Time) { a.person = &persoenlicheFrist{ablauf: ablauf} }

func (a *API) wartePersoenlich(ctx context.Context, revoke func() error) error {
	if !time.Now().Before(a.person.ablauf) {
		return a.beendePersoenlich(revoke)
	}
	if d := a.person.rest(); d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		if a.revoked.Load() {
			return ErrRevoked
		}
		if !time.Now().Before(a.person.ablauf) {
			return a.beendePersoenlich(revoke)
		}
	}
	return nil
}

func (a *API) beendePersoenlich(revoke func() error) error {
	a.revoked.Store(true)
	if revoke != nil {
		if err := revoke(); err != nil {
			return err
		}
	}
	return ErrRevoked
}

// persoenlicheConfig ergänzt das Konto, das der Kern am PC nicht nennt (#2134), leer vor der strengen Prüfung.
// Nennt er doch eines, ist die Antwort ungültig.
func persoenlicheConfig(b []byte) ([]byte, error) {
	var m map[string]json.RawMessage
	if _, err := canonical(b); err != nil || json.Unmarshal(b, &m) != nil || m == nil {
		return nil, ErrProtocol
	}
	if _, ok := m["expected_account"]; ok {
		return nil, ErrProtocol
	}
	m["expected_account"] = json.RawMessage(`""`)
	return json.Marshal(m)
}

// Abholen holt das Gerätetoken einer PC-Anmeldung (E10): ohne Trägertoken, einmal, mit dem Geheimnis des Läufers. Die
// Antwort hat die Form der Kopplung; ihr Ablauf ist das Ende der Sitzung.
func (a *API) Abholen(ctx context.Context, kennung, geheimnis string) (PairReply, time.Time, error) {
	var out PairReply
	b, status, err := a.request(ctx, "POST", "anmeldung/laeufer", struct {
		Kennung   string `json:"kennung"`
		Geheimnis string `json:"geheimnis"`
	}{kennung, geheimnis}, 0, "", 16<<10)
	if err != nil {
		return out, time.Time{}, err
	}
	if status != 200 || strict(b, &out) != nil {
		return PairReply{}, time.Time{}, ErrProtocol
	}
	ablauf, err := time.Parse(time.RFC3339, out.ExpiresAt)
	if err != nil || !time.Now().Before(ablauf) || !pairFelder(out) {
		return PairReply{}, time.Time{}, ErrProtocol
	}
	out.ExpiresAt = ablauf.UTC().Format(time.RFC3339)
	return out, ablauf, nil
}

// ClaimKlick holt genau den Lauf des Klicks mit dessen Einmalschlüssel; ohne ihn gibt der Kern dem PC keinen Lauf.
func (a *API) ClaimKlick(ctx context.Context, schluessel string) (*Job, error) {
	return a.claim(ctx, struct {
		Einmalschluessel string `json:"einmalschluessel"`
	}{schluessel})
}

// pairFelder prüft die Felder der Antwort wie bei der Kopplung.
func pairFelder(out PairReply) bool {
	key, err := base64.StdEncoding.Strict().DecodeString(out.AnlagePubkey)
	return err == nil && len(key) == 32 && out.DeviceID != "" && hatTokenForm(out.Token) && base64.StdEncoding.EncodeToString(key) != rfc8032TestPublicKey
}
