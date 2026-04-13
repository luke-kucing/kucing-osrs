package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Provider is the interface all LLM providers must implement.
type Provider interface {
	// Generate sends a prompt and returns the response text.
	Generate(ctx context.Context, prompt string) (string, error)
	// Name returns the provider name.
	Name() string
}

// Config holds LLM provider configuration.
type Config struct {
	Provider string // "openai", "anthropic", "google", "azure", "ollama", "openrouter", "groq"
	Model    string // model identifier
	APIKey   string
	BaseURL  string // base URL for API (for proxies like ollama, openrouter)
	Timeout  int    // seconds
}

// NewProvider creates a provider from config.
func NewProvider(cfg Config) (Provider, error) {
	timeout := 30
	if cfg.Timeout > 0 {
		timeout = cfg.Timeout
	}

	switch cfg.Provider {
	case "openai":
		return newOpenAI(cfg.Model, cfg.APIKey, timeout), nil
	case "anthropic":
		return newAnthropic(cfg.Model, cfg.APIKey, timeout), nil
	case "google":
		return newGoogle(cfg.Model, cfg.APIKey, cfg.BaseURL, timeout), nil
	case "azure":
		return newAzure(cfg.Model, cfg.APIKey, cfg.BaseURL, timeout), nil
	case "ollama":
		return newOllama(cfg.Model, cfg.BaseURL, timeout), nil
	case "openrouter":
		return newOpenRouter(cfg.Model, cfg.APIKey, cfg.BaseURL, timeout), nil
	case "groq":
		return newGroq(cfg.Model, cfg.APIKey, cfg.BaseURL, timeout), nil
	default:
		return nil, fmt.Errorf("unknown LLM provider: %s", cfg.Provider)
	}
}

// ---------------------------------------------------------------------------
// OpenAI
// ---------------------------------------------------------------------------

type openAIProvider struct {
	model   string
	apiKey  string
	baseURL string
	timeout time.Duration
}

func newOpenAI(model, apiKey string, timeoutSecs int) *openAIProvider {
	return &openAIProvider{
		model:   model,
		apiKey:  apiKey,
		baseURL: "https://api.openai.com/v1",
		timeout: time.Duration(timeoutSecs) * time.Second,
	}
}

func (p *openAIProvider) Name() string { return "openai" }

func (p *openAIProvider) Generate(ctx context.Context, prompt string) (string, error) {
	body := map[string]interface{}{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 1024,
		"temperature": 0.7,
	}
	return p.doRequest(ctx, p.baseURL+"/chat/completions", body)
}

func (p *openAIProvider) doRequest(ctx context.Context, url string, body map[string]interface{}) (string, error) {
	reqBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("OpenAI API error: %d %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("no choices returned")
	}
	return parsed.Choices[0].Message.Content, nil
}

// ---------------------------------------------------------------------------
// Anthropic
// ---------------------------------------------------------------------------

type anthropicProvider struct {
	model   string
	apiKey  string
	timeout time.Duration
}

func newAnthropic(model, apiKey string, timeoutSecs int) *anthropicProvider {
	return &anthropicProvider{
		model:   model,
		apiKey:  apiKey,
		timeout: time.Duration(timeoutSecs) * time.Second,
	}
}

func (p *anthropicProvider) Name() string { return "anthropic" }

func (p *anthropicProvider) Generate(ctx context.Context, prompt string) (string, error) {
	body := map[string]interface{}{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 1024,
	}
	reqBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.anthropic.com/v1/messages", bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", p.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Anthropic API error: %d %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Content) == 0 {
		return "", fmt.Errorf("no content returned")
	}
	return parsed.Content[0].Text, nil
}

// ---------------------------------------------------------------------------
// Google (Gemini)
// ---------------------------------------------------------------------------

type googleProvider struct {
	model   string
	apiKey  string
	baseURL string
	timeout time.Duration
}

func newGoogle(model, apiKey, baseURL string, timeoutSecs int) *googleProvider {
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}
	return &googleProvider{
		model:   model,
		apiKey:  apiKey,
		baseURL: baseURL,
		timeout: time.Duration(timeoutSecs) * time.Second,
	}
}

func (p *googleProvider) Name() string { return "google" }

func (p *googleProvider) Generate(ctx context.Context, prompt string) (string, error) {
	url := fmt.Sprintf("%s/v1beta/models/%s:generateContent?key=%s", p.baseURL, p.model, p.apiKey)
	body := map[string]interface{}{
		"contents": []map[string]interface{}{
			{"parts": []map[string]string{{"text": prompt}}},
		},
	}
	reqBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Google API error: %d %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("no content returned from Google")
	}
	return parsed.Candidates[0].Content.Parts[0].Text, nil
}

// ---------------------------------------------------------------------------
// Azure OpenAI
// ---------------------------------------------------------------------------

type azureProvider struct {
	model   string
	apiKey  string
	baseURL string
	deploy  string // deployment name
	timeout time.Duration
}

func newAzure(model, apiKey, baseURL string, timeoutSecs int) *azureProvider {
	return &azureProvider{
		model:   model,
		apiKey:  apiKey,
		baseURL: baseURL,
		deploy:  model, // for Azure, "model" is the deployment name
		timeout: time.Duration(timeoutSecs) * time.Second,
	}
}

func (p *azureProvider) Name() string { return "azure" }

func (p *azureProvider) Generate(ctx context.Context, prompt string) (string, error) {
	url := fmt.Sprintf("%s/openai/deployments/%s/chat/completions?api-version=2024-02-01", p.baseURL, p.deploy)
	body := map[string]interface{}{
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 1024,
	}
	reqBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api-key", p.apiKey)

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Azure API error: %d %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("no choices returned")
	}
	return parsed.Choices[0].Message.Content, nil
}

// ---------------------------------------------------------------------------
// Ollama (local)
// ---------------------------------------------------------------------------

type ollamaProvider struct {
	model   string
	baseURL string
	timeout time.Duration
}

func newOllama(model, baseURL string, timeoutSecs int) *ollamaProvider {
	if baseURL == "" {
		baseURL = "http://localhost:11434"
	}
	return &ollamaProvider{
		model:   model,
		baseURL: baseURL,
		timeout: time.Duration(timeoutSecs) * time.Second,
	}
}

func (p *ollamaProvider) Name() string { return "ollama" }

func (p *ollamaProvider) Generate(ctx context.Context, prompt string) (string, error) {
	url := p.baseURL + "/api/generate"
	body := map[string]interface{}{
		"model": p.model,
		"prompt": prompt,
		"stream": false,
	}
	reqBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Ollama error: %d %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		Response string `json:"response"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	return parsed.Response, nil
}

// ---------------------------------------------------------------------------
// OpenRouter
// ---------------------------------------------------------------------------

type openRouterProvider struct {
	model   string
	apiKey  string
	baseURL string
	timeout time.Duration
}

func newOpenRouter(model, apiKey, baseURL string, timeoutSecs int) *openRouterProvider {
	if baseURL == "" {
		baseURL = "https://openrouter.ai/api/v1"
	}
	return &openRouterProvider{
		model:   model,
		apiKey:  apiKey,
		baseURL: baseURL,
		timeout: time.Duration(timeoutSecs) * time.Second,
	}
}

func (p *openRouterProvider) Name() string { return "openrouter" }

func (p *openRouterProvider) Generate(ctx context.Context, prompt string) (string, error) {
	body := map[string]interface{}{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 1024,
		"temperature": 0.7,
	}
	return p.doRequest(ctx, p.baseURL+"/chat/completions", body)
}

func (p *openRouterProvider) doRequest(ctx context.Context, url string, body map[string]interface{}) (string, error) {
	reqBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("HTTP-Referer", "https://github.com/luke-kucing/kucing-osrs")
	req.Header.Set("X-Title", "kucing-osrs")

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("OpenRouter API error: %d %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("no choices returned")
	}
	return parsed.Choices[0].Message.Content, nil
}

// ---------------------------------------------------------------------------
// Groq
// ---------------------------------------------------------------------------

type groqProvider struct {
	model   string
	apiKey  string
	baseURL string
	timeout time.Duration
}

func newGroq(model, apiKey, baseURL string, timeoutSecs int) *groqProvider {
	if baseURL == "" {
		baseURL = "https://api.groq.com/openai/v1"
	}
	return &groqProvider{
		model:   model,
		apiKey:  apiKey,
		baseURL: baseURL,
		timeout: time.Duration(timeoutSecs) * time.Second,
	}
}

func (p *groqProvider) Name() string { return "groq" }

func (p *groqProvider) Generate(ctx context.Context, prompt string) (string, error) {
	body := map[string]interface{}{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 1024,
		"temperature": 0.7,
	}
	return p.doRequest(ctx, p.baseURL+"/chat/completions", body)
}

func (p *groqProvider) doRequest(ctx context.Context, url string, body map[string]interface{}) (string, error) {
	reqBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	client := &http.Client{Timeout: p.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Groq API error: %d %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("no choices returned")
	}
	return parsed.Choices[0].Message.Content, nil
}
