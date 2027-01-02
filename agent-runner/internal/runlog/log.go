// Package runlog records counters, tool names and fixed codes, with no content fields.
package runlog

import (
	"encoding/json"
	"io"
	"sync"
)

type Record struct {
	Steps     int      `json:"steps"`
	ToolCalls int      `json:"tool_calls"`
	Tools     []string `json:"tools"`
	// Suchen des Modells im Läufer (#2382): eine Zahl, nie die Suchwörter.
	Searches int `json:"searches,omitempty"`
	// Aus dem Zwischenspeicher des Modells gelesene und dorthin geschriebene Tokens (#2393).
	CacheReadTokens  int    `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int    `json:"cache_write_tokens,omitempty"`
	End              string `json:"end"`
	Detail           string `json:"detail,omitempty"`
	// Nur in der Container-Zeile, nie im Ergebnis an den Kern (#1650): ein fester Grund
	// des Läufers und der Zahlenstatus des Anbieters aus dem Kern-Umschlag.
	Reason         string `json:"reason,omitempty"`
	ProviderStatus int    `json:"provider_status,omitempty"`
	// Nur bei einem abgewiesenen Responses-Item (#1846): Typ und erster unbekannter Schlüsselname,
	// auf [a-z0-9_] beschränkt, nie ein Wert.
	RejectedItem string `json:"rejected_item,omitempty"`
	RejectedKey  string `json:"rejected_key,omitempty"`
	DurationMS   int64  `json:"duration_ms"`
}
type Writer struct {
	mu  sync.Mutex
	out io.Writer
}

func New(out io.Writer) *Writer {
	if out == nil {
		out = io.Discard
	}
	return &Writer{out: out}
}
func (w *Writer) Write(r Record) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = json.NewEncoder(w.out).Encode(r)
}
