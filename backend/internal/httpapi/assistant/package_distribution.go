package assistant

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DistributedPackageMeta mirrors the signed distribution metadata returned by praxis-plugins (P05).
type DistributedPackageMeta struct {
	PluginKey     string   `json:"plugin_key"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Version       string   `json:"version"`
	PackageSHA256 string   `json:"package_sha256"`
	Signature     string   `json:"signature"`
	UpdatePolicy  string   `json:"update_policy"` // notify | force
	Dependencies  []string `json:"dependencies,omitempty"`
}

// PackageDistributionClient consumes signed enterprise skill/plugin packages from praxis-plugins (P05).
type PackageDistributionClient struct {
	BaseURL      string
	ServiceToken string
	SigningKey   string
	HTTPClient   *http.Client
}

func (c *PackageDistributionClient) ListAuthorizedPackages(ctx context.Context, tenantID, userID string) ([]DistributedPackageMeta, error) {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" {
		return nil, errors.New("praxis-plugins distribution URL is not configured")
	}
	u := fmt.Sprintf("%s/v1/distribution/packages?tenant_id=%s&user_id=%s",
		strings.TrimRight(c.BaseURL, "/"), url.QueryEscape(tenantID), url.QueryEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if c.ServiceToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.ServiceToken)
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("distribution list returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Items []DistributedPackageMeta `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

// DownloadAndVerifyPackage downloads a package from praxis-plugins and strictly verifies BOTH SHA-256 and HMAC signature (P05).
// Fail-closed: missing signing key, missing package_sha256, or missing signature MUST be rejected.
func (c *PackageDistributionClient) DownloadAndVerifyPackage(ctx context.Context, tenantID, userID string, meta DistributedPackageMeta) ([]byte, error) {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" {
		return nil, errors.New("praxis-plugins distribution URL is not configured")
	}
	if strings.TrimSpace(c.SigningKey) == "" {
		return nil, errors.New("package signing key is not configured (fail-closed)")
	}
	if strings.TrimSpace(meta.PackageSHA256) == "" || strings.TrimSpace(meta.Signature) == "" {
		return nil, errors.New("package_sha256 and signature are required (fail-closed)")
	}
	u := fmt.Sprintf("%s/v1/distribution/packages/%s/download?tenant_id=%s&user_id=%s",
		strings.TrimRight(c.BaseURL, "/"), url.PathEscape(meta.PluginKey), url.QueryEscape(tenantID), url.QueryEscape(userID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if c.ServiceToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.ServiceToken)
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("package download refused with HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	actualSHA := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualSHA, strings.TrimSpace(meta.PackageSHA256)) {
		return nil, fmt.Errorf("package SHA-256 mismatch: expected %s got %s", meta.PackageSHA256, actualSHA)
	}
	// Exact server signing format: tenantID|pluginKey|version|pkgSHA
	mac := hmac.New(sha256.New, []byte(c.SigningKey))
	_, _ = mac.Write([]byte(tenantID + "|" + meta.PluginKey + "|" + meta.Version + "|" + actualSHA))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expectedSig), []byte(strings.TrimSpace(meta.Signature))) {
		return nil, errors.New("package HMAC signature verification failed")
	}
	return raw, nil
}
