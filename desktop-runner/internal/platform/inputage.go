package platform

import (
	"errors"
	"time"
)

var errInputAge = errors.New("input_age")

// InputAgeFrom ist das Alter der letzten echten Eingabe (Maus, Tastatur) aus zwei Zählern in Millisekunden: dem Zeitpunkt
// der letzten Eingabe (GetLastInputInfo, dwTime) und der Uhr (GetTickCount). Beide laufen als uint32 nach rund 49 Tagen
// über, die Differenz rechnet deshalb modulo 2^32. Die Eingabezeit wird zuerst gelesen: So ist die Uhr nie älter als
// sie, und das Alter nie negativ. Eine fehlende Naht oder ein Lesefehler ist ein Fehler; die Geste ist dann nie scharf.
func InputAgeFrom(tick func() uint32, last func() (uint32, error)) (time.Duration, error) {
	if tick == nil || last == nil {
		return 0, errInputAge
	}
	at, err := last()
	if err != nil {
		return 0, err
	}
	return time.Duration(tick()-at) * time.Millisecond, nil
}
