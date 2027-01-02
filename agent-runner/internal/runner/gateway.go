package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"

	"github.com/januaport/januaport-plugins/agent-runner/internal/anthropic"
	"github.com/januaport/januaport-plugins/agent-runner/internal/openai"
	"github.com/januaport/januaport-plugins/agent-runner/internal/openairesponses"
)

type bearer struct {
	token   string
	base    http.RoundTripper
	revoked *atomic.Bool
	scope   context.Context
}

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithCancel(req.Context())
	stop := func() bool { return false }
	if b.scope != nil {
		stop = context.AfterFunc(b.scope, cancel)
		if b.scope.Err() != nil {
			cancel()
		}
	}
	cleanup := func() { stop(); cancel() }
	req = req.Clone(ctx)
	req.Header.Set("Authorization", "Bearer "+b.token)
	res, e := b.base.RoundTrip(req)
	if e != nil {
		cleanup()
		return nil, e
	}
	res.Body = &boundedBody{ReadCloser: &scopedBody{ReadCloser: res.Body, cleanup: cleanup}, remaining: maxBody}
	if b.revoked != nil && (res.StatusCode == 401 || res.StatusCode == 403) {
		b.revoked.Store(true)
	}
	return res, nil
}

type scopedBody struct {
	io.ReadCloser
	cleanup func()
}

func (b *scopedBody) Close() error { defer b.cleanup(); return b.ReadCloser.Close() }

type boundedBody struct {
	io.ReadCloser
	remaining int
}

func (b *boundedBody) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		// Genau die Grenze ist erlaubt: erst ein weiteres Byte ist zu groß.
		var probe [1]byte
		n, e := b.ReadCloser.Read(probe[:])
		if n > 0 {
			return 0, errors.New("antwort ist zu groß")
		}
		return 0, e
	}
	if len(p) > b.remaining {
		p = p[:b.remaining]
	}
	n, e := b.ReadCloser.Read(p)
	b.remaining -= n
	return n, e
}
func (r *Runner) client(token string) *http.Client {
	return &http.Client{Transport: bearer{token: token, base: r.transport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type modelResponse struct {
	Content    json.RawMessage `json:"content"`
	StopReason string          `json:"stop_reason"`
	TokensOut  int             `json:"-"`
	Cache      cacheUsage      `json:"-"`
	// Nur bei einem Anbieterfehler gesetzt, siehe modelEnvelope.ProviderStatus.
	ProviderStatus int `json:"-"`
}

// cacheUsage sind die Zwischenspeicher-Tokens einer Antwort von Claude (#2393), nur für die
// Container-Zeile. Grenzen und Tagesdeckel rechnet der Kern, dort zählen sie voll mit.
type cacheUsage struct{ Read, Write int }

// readCacheUsage ist nachsichtig: Eine fehlende oder unlesbare Zahl ist 0 und beendet nie den Lauf.
func readCacheUsage(response json.RawMessage) cacheUsage {
	var r struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	_ = json.Unmarshal(response, &r)
	count := func(field string) int {
		var n int
		if json.Unmarshal(r.Usage[field], &n) != nil {
			return 0
		}
		return max(0, n)
	}
	return cacheUsage{Read: count("cache_read_input_tokens"), Write: count("cache_creation_input_tokens")}
}

type openAIResponse struct {
	openai.Response
	TokensOut      int
	ProviderStatus int
}

type responsesResponse struct {
	openairesponses.Response
	TokensOut      int
	ProviderStatus int
	Rejected       *openairesponses.ItemError
}

type modelEnvelope struct {
	Response json.RawMessage `json:"response"`
	Usage    struct {
		TokensOut int `json:"tokens_out"`
	} `json:"usage"`
	Error *struct {
		Class          string `json:"class"`
		Detail         string `json:"detail"`
		ProviderStatus int    `json:"provider_status"`
	} `json:"error"`
	// Der Kern gibt den Text des Anbieters nicht weiter (AG8); nur dessen HTTP-Status
	// ist eine feste Zahl und taugt für die Container-Zeile (#1650).
	ProviderStatus int `json:"-"`
}

func (r *Runner) model(ctx context.Context, c *http.Client, request anthropic.Request) (modelResponse, string, string) {
	var response modelResponse
	b, e := json.Marshal(request)
	if e != nil || anthropic.Validate(b) != nil {
		return response, "error", "rejected"
	}
	raw, end, detail := r.modelBody(ctx, c, b)
	if end != "" {
		response.ProviderStatus = raw.ProviderStatus
		return response, end, detail
	}
	if json.Unmarshal(raw.Response, &response) != nil || anthropic.ValidateContent(response.Content) != nil {
		return response, "error", "gateway"
	}
	response.TokensOut = raw.Usage.TokensOut
	response.Cache = readCacheUsage(raw.Response)
	return response, "", ""
}

func (r *Runner) openAIModel(ctx context.Context, c *http.Client, request any) (openAIResponse, string, string) {
	var response openAIResponse
	b, e := json.Marshal(request)
	if e != nil || openai.Validate(b) != nil {
		return response, "error", "rejected"
	}
	raw, end, detail := r.modelBody(ctx, c, b)
	if end != "" {
		response.ProviderStatus = raw.ProviderStatus
		return response, end, detail
	}
	response.Response, e = openai.ParseResponse(raw.Response)
	if e != nil {
		return response, "error", "gateway"
	}
	response.TokensOut = raw.Usage.TokensOut
	return response, "", ""
}

func (r *Runner) responsesModel(ctx context.Context, c *http.Client, request openairesponses.Request) (responsesResponse, string, string) {
	var response responsesResponse
	b, e := json.Marshal(request)
	if e != nil || openairesponses.Validate(b) != nil {
		return response, "error", "rejected"
	}
	raw, end, detail := r.modelBody(ctx, c, b)
	if end != "" {
		response.ProviderStatus = raw.ProviderStatus
		return response, end, detail
	}
	response.Response, e = openairesponses.ParseResponse(raw.Response)
	if errors.Is(e, openairesponses.ErrItem) {
		_ = errors.As(e, &response.Rejected)
		return response, "error", "rejected"
	}
	if e != nil {
		return response, "error", "gateway"
	}
	response.TokensOut = raw.Usage.TokensOut
	return response, "", ""
}

// All adapters use the same envelope, transport and fixed error classification.
func (r *Runner) modelBody(ctx context.Context, c *http.Client, b []byte) (modelEnvelope, string, string) {
	var response modelEnvelope
	req, e := http.NewRequestWithContext(ctx, "POST", r.cfg.GatewayURL+ModelPath, bytes.NewReader(b))
	if e != nil {
		return response, "error", "gateway"
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := c.Do(req)
	if e != nil {
		return response, "error", "gateway"
	}
	defer func() { _ = res.Body.Close() }()
	var envelope modelEnvelope
	d := json.NewDecoder(res.Body)
	if d.Decode(&envelope) != nil || d.Decode(new(any)) != io.EOF {
		return response, "error", "gateway"
	}
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return response, "revoked", ""
	}
	if envelope.Error != nil {
		switch envelope.Error.Class {
		case "limit":
			detail := "gateway"
			switch envelope.Error.Detail {
			case "steps", "tool_calls", "wall", "tokens_in", "tokens_out":
				detail = envelope.Error.Detail
			}
			return response, "limit", detail
		case "cancelled":
			return response, "cancelled", ""
		case "revoked":
			return response, "revoked", ""
		case "provider":
			if s := envelope.Error.ProviderStatus; s >= 100 && s <= 599 {
				response.ProviderStatus = s
			}
			return response, "error", "provider"
		case "rejected":
			return response, "error", "rejected"
		}
		return response, "error", "gateway"
	}
	if res.StatusCode != 200 {
		return response, "error", "gateway"
	}
	return envelope, "", ""
}
