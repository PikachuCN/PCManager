package mcms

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
)

// Config represents the runtime MCMS V5 integration configuration.
type Config struct {
	Enabled             bool   `json:"enabled"`
	BaseURL             string `json:"baseUrl"`
	AccessKey           string `json:"accessKey"`
	SecretKey           string `json:"secretKey,omitempty"`
	HasSecretKey        bool   `json:"hasSecretKey"`
	SyncIntervalMinutes int    `json:"syncIntervalMinutes"`
	PushBackHardware    bool   `json:"pushBackHardware"`
	AutoBindAssetCode   bool   `json:"autoBindAssetCode"`
}

// FixedAssetDTO mirrors MCMS V5's FixedAsset entity exposed at /api/open/fixed-asset.
type FixedAssetDTO struct {
	ID                    int    `json:"id"`
	Code                  string `json:"code"`
	Name                  string `json:"name"`
	Hostname              string `json:"hostname"`
	Brand                 string `json:"brand"`
	Model                 string `json:"model"`
	Specs                 string `json:"specs"`
	SerialNumber          string `json:"serialNumber"`
	ExternalSystem        string `json:"externalSystem"`
	ExternalID            string `json:"externalId"`
	AssetStatus           string `json:"assetStatus"`
	Status                string `json:"status"`
	CustodianEmployeeID   int    `json:"custodianEmployeeId"`
	CustodianEmployeeName string `json:"custodianEmployeeName"`
	CustodianName         string `json:"custodianName"`
	Location              string `json:"location"`
	Remark                string `json:"remark"`
}

func (a FixedAssetDTO) EffectiveStatus() string {
	if strings.TrimSpace(a.AssetStatus) != "" {
		return strings.TrimSpace(a.AssetStatus)
	}
	return strings.TrimSpace(a.Status)
}

func (a FixedAssetDTO) EffectiveCustodian() string {
	if strings.TrimSpace(a.CustodianEmployeeName) != "" {
		return strings.TrimSpace(a.CustodianEmployeeName)
	}
	return strings.TrimSpace(a.CustodianName)
}

// Client calls MCMS V5 /api/open/fixed-asset endpoints using X-Access-Key + X-Secret-Key.
type Client struct {
	cfg        Config
	httpClient *http.Client
}

func NewClient(cfg Config) *Client {
	return &Client{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

func (c *Client) doRequest(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	base := strings.TrimRight(strings.TrimSpace(c.cfg.BaseURL), "/")
	if base == "" {
		return nil, 0, errors.New("MCMS V5 BaseURL 未配置")
	}
	if strings.TrimSpace(c.cfg.AccessKey) == "" || strings.TrimSpace(c.cfg.SecretKey) == "" {
		return nil, 0, errors.New("MCMS V5 AccessKey / SecretKey 未配置")
	}

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("X-Access-Key", c.cfg.AccessKey)
	req.Header.Set("X-Secret-Key", c.cfg.SecretKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	return respBytes, resp.StatusCode, err
}

// ListFixedAssets fetches all paginated FixedAsset records from MCMS V5 GET /api/open/fixed-asset.
func (c *Client) ListFixedAssets(ctx context.Context) ([]FixedAssetDTO, error) {
	all := make([]FixedAssetDTO, 0)
	pageSize := 200
	for page := 1; page <= 50; page++ {
		raw, status, err := c.doRequest(ctx, http.MethodGet, fmt.Sprintf("/api/open/fixed-asset?page=%d&pageSize=%d", page, pageSize), nil)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, fmt.Errorf("MCMS /api/open/fixed-asset returned HTTP %d: %s", status, strings.TrimSpace(string(raw)))
		}

		var env struct {
			Code    int             `json:"code"`
			Message string          `json:"message"`
			Total   int             `json:"total"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, fmt.Errorf("parse MCMS response: %w", err)
		}

		var pageItems []FixedAssetDTO
		if err := json.Unmarshal(env.Data, &pageItems); err != nil {
			var nested struct {
				Items []FixedAssetDTO `json:"items"`
				List  []FixedAssetDTO `json:"list"`
				Data  []FixedAssetDTO `json:"data"`
				Total int             `json:"total"`
			}
			if err2 := json.Unmarshal(env.Data, &nested); err2 == nil {
				switch {
				case len(nested.Items) > 0:
					pageItems = nested.Items
				case len(nested.List) > 0:
					pageItems = nested.List
				default:
					pageItems = nested.Data
				}
				if env.Total == 0 {
					env.Total = nested.Total
				}
			}
		}

		all = append(all, pageItems...)
		if len(pageItems) < pageSize || (env.Total > 0 && len(all) >= env.Total) {
			break
		}
	}
	return all, nil
}

// UpdateFixedAsset pushes missing hardware/linkage fields back to MCMS V5 PUT /api/open/fixed-asset/{id}.
func (c *Client) UpdateFixedAsset(ctx context.Context, assetID int, patch map[string]any) error {
	raw, status, err := c.doRequest(ctx, http.MethodPut, fmt.Sprintf("/api/open/fixed-asset/%d", assetID), patch)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("MCMS PUT /api/open/fixed-asset/%d returned HTTP %d: %s", assetID, status, strings.TrimSpace(string(raw)))
	}
	return nil
}

// TestConnection verifies credentials against GET /api/open/fixed-asset?page=1&pageSize=1.
func (c *Client) TestConnection(ctx context.Context) (int, error) {
	raw, status, err := c.doRequest(ctx, http.MethodGet, "/api/open/fixed-asset?page=1&pageSize=1", nil)
	if err != nil {
		return 0, err
	}
	if status < 200 || status >= 300 {
		return 0, fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var env struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(raw, &env)
	return env.Total, nil
}
