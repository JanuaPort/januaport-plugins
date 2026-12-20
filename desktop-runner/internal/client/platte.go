package client

import "encoding/json"

type serverHeartbeat struct {
	Heartbeat
	Limits  LocalLimits   `json:"local_limits"`
	Runtime string        `json:"container_runtime,omitempty"`
	Stand   *plattenstand `json:"plattenstand,omitempty"`
}

type plattenstand struct {
	Platte   []plattenbereich `json:"platte"`
	Belegt   uint64           `json:"belegt"`
	Gesperrt string           `json:"gesperrt"`
}

type plattenbereich struct {
	Bereich string `json:"bereich"`
	Frei    uint64 `json:"frei"`
	Gesamt  uint64 `json:"gesamt"`
}

// Nur die Server-Antwort kennt das Feld. Config im lokalen Bundle und
// der strikte Windows-Decoder bleiben unverändert. Vor der Map Duplikate prüfen.
func serverPlatteConfig(b []byte) ([]byte, bool, error) {
	var fields map[string]json.RawMessage
	if _, err := canonical(b); err != nil || json.Unmarshal(b, &fields) != nil {
		return nil, false, ErrProtocol
	}
	raw, ok := fields["plattenstand"]
	if !ok {
		return b, false, nil
	}
	if string(raw) != "true" && string(raw) != "false" {
		return nil, false, ErrProtocol
	}
	delete(fields, "plattenstand")
	rest, err := json.Marshal(fields)
	return rest, string(raw) == "true", err
}

func imageRoot(raw []byte, podman bool) (string, error) {
	var info struct {
		DockerRootDir string
		Store         struct{ GraphRoot string }
	}
	if json.Unmarshal(raw, &info) != nil {
		return "", ErrRuntime
	}
	if podman {
		return info.Store.GraphRoot, nil
	}
	return info.DockerRootDir, nil
}
