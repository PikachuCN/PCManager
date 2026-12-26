package wechat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/config"
)

// AISummaryService invokes OpenAI-compatible /chat/completions endpoints to summarize WeChat conversations.
// When ApiKey is empty, callers receive a clean configured=false state instead of a server error.
type AISummaryService struct {
	cfg        config.AIConfig
	httpClient *http.Client
}

func NewAISummaryService(cfg config.AIConfig) *AISummaryService {
	return &AISummaryService{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 90 * time.Second,
		},
	}
}

func (a *AISummaryService) IsConfigured() bool {
	return a != nil && strings.TrimSpace(a.cfg.ApiKey) != ""
}

func (a *AISummaryService) ModelName() string {
	if a == nil || strings.TrimSpace(a.cfg.Model) == "" {
		return "gpt-4o-mini"
	}
	return strings.TrimSpace(a.cfg.Model)
}

func (a *AISummaryService) Summarize(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	if !a.IsConfigured() {
		return "", errors.New("AI 概览功能未配置（请设置 PCM_AI_API_KEY 或 config.yaml ai.apiKey）")
	}

	baseURL := strings.TrimRight(strings.TrimSpace(a.cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}

	body := map[string]any{
		"model": a.ModelName(),
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"temperature": 0.3,
		"stream":      false,
	}
	rawReq, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(rawReq))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(a.cfg.ApiKey))
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request AI endpoint: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return "", fmt.Errorf("AI 接口返回 HTTP %d: %s", resp.StatusCode, msg)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode AI response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("AI 返回为空")
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}
