package client

import "time"

// elementLeseGrenze ist die Höchstdauer eines Lesevorgangs (#1919).
var elementLeseGrenze = 5 * time.Second

// merkeAufbau hält den Fensteraufbau eines Fehlgriffs im Arbeitsspeicher (#1919 SEC L3).
func (e *Engine) merkeAufbau(pin, key string, aufbau []byte) {}
