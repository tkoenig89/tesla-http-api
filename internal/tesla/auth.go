package tesla

import (
	"encoding/json"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/L480/tesla-http-api/internal/logger"
	"github.com/L480/tesla-http-api/internal/request"
)

type Config struct {
	PrivateKeyFilePath   string
	RefreshTokenFilePath string
	ClientId             string
	RefreshToken         string
}

var (
	Healthy     bool
	AccessToken string

	connect = request.Connect // replaced in tests
)

// refreshTokenCandidates returns the refresh tokens to try, in order: the last
// token saved to disk, then the configured one.
func refreshTokenCandidates(c Config) []string {
	var candidates []string
	if file, err := os.ReadFile(c.RefreshTokenFilePath); err == nil {
		if token := strings.TrimSpace(string(file)); token != "" {
			candidates = append(candidates, token)
		}
	}
	token := strings.TrimSpace(c.RefreshToken)
	if len(candidates) == 0 || (token != "" && token != candidates[0]) {
		candidates = append(candidates, token)
	}
	return candidates
}

// requestToken exchanges a refresh token and returns the status code and body.
func requestToken(clientId string, refreshToken string) (int, []byte, error) {
	form := url.Values{}
	form.Add("grant_type", "refresh_token")
	form.Add("client_id", clientId)
	form.Add("refresh_token", refreshToken)

	resp, err := connect(request.Endpoint{
		Url:                "https://auth.tesla.com/oauth2/v3/token",
		Method:             "POST",
		Headers:            map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		Body:               form.Encode(),
		InsecureSkipVerify: false,
	})
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

// exchangeRefreshToken tries the saved refresh token and falls back to the
// configured one if the saved token is rejected.
func exchangeRefreshToken(c Config) (status int, body []byte, err error) {
	candidates := refreshTokenCandidates(c)
	for i, token := range candidates {
		status, body, err = requestToken(c.ClientId, token)
		rejected := err == nil && (status == 400 || status == 401)
		if !rejected {
			break
		}
		if i < len(candidates)-1 {
			logger.Warning("Saved refresh token was rejected, trying the configured refresh token: %s", string(body))
		}
	}
	return status, body, err
}

func RefreshToken(c Config) {
	tokenTimer := time.NewTimer(0)
	refreshInterval := 6 * time.Hour
	retryInterval := 5 * time.Minute

	type response struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
		ExpiresIn    int    `json:"expires_in"`
		TokenType    string `json:"token_type"`
	}

	for {
		<-tokenTimer.C
		logger.Info("Refreshing access token ...")
		status, body, err := exchangeRefreshToken(c)
		if err != nil {
			Healthy = false
			logger.Error("Failed to request access token: %s", err)
			tokenTimer.Reset(retryInterval)
			continue
		}

		if status == 200 {
			Healthy = true
			logger.Info("Access token refresh successful")
			logger.Info("Next access token refresh scheduled in %s hours", strconv.FormatFloat(refreshInterval.Hours(), 'g', 2, 64))
			tokenTimer.Reset(refreshInterval)
		} else {
			Healthy = false
			logger.Error("Refresh failed: %s", string(body))
			logger.Info("Retrying access token refresh in %s minutes", strconv.FormatFloat(retryInterval.Minutes(), 'g', 2, 64))
			tokenTimer.Reset(retryInterval)
			continue
		}

		var jsonData response
		json.Unmarshal(body, &jsonData)
		AccessToken = jsonData.AccessToken
		RefreshTokenFilePath, err := os.Create(c.RefreshTokenFilePath)
		if err != nil {
			Healthy = false
			logger.Error("Failed to save refresh token: %s", err)
			tokenTimer.Reset(retryInterval)
			continue
		}
		RefreshTokenFilePath.WriteString(jsonData.RefreshToken)
		RefreshTokenFilePath.Close()
	}
}
