package services

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"api-key-rotator/backend/internal/logger"
	"api-key-rotator/backend/internal/models"

	"gorm.io/gorm"
)

// CloudBaseAuth 负责用控制台 cookie 换控制台用户 token（client_user），
// 并在 token 快过期时自动刷新。
//
// 流程（与控制台网页自己做的事一样）：
//  1. refresh_token  -> POST /auth/v1/token            （一次性，换到新的 refresh_token）
//  2. cookie         -> lowcode/GetUserTicket          （控制台 CAPI）
//     -> POST /auth/v1/provider/token
//     -> POST /auth/v1/signin/with/provider
type CloudBaseAuth struct {
	db     *gorm.DB
	client *http.Client

	mu    sync.Mutex
	locks map[int32]*sync.Mutex
}

func NewCloudBaseAuth(db *gorm.DB) *CloudBaseAuth {
	return &CloudBaseAuth{
		db:     db,
		client: &http.Client{Timeout: 30 * time.Second},
		locks:  make(map[int32]*sync.Mutex),
	}
}

func (a *CloudBaseAuth) lockFor(id int32) *sync.Mutex {
	a.mu.Lock()
	defer a.mu.Unlock()
	if m, ok := a.locks[id]; ok {
		return m
	}
	m := &sync.Mutex{}
	a.locks[id] = m
	return m
}

func gatewayOf(account *models.CloudBaseAccount) string {
	return fmt.Sprintf("https://%s.api.tcloudbasegateway.com", account.EnvID)
}

type tokenResult struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

func (a *CloudBaseAuth) doJSON(method, url string, body any, headers map[string]string) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

// refreshWithToken 用 refresh_token 换新 token。refresh_token 是一次性的，
// 成功后必须把新的 refresh_token 存回去，否则下次就换不到了。
func (a *CloudBaseAuth) refreshWithToken(account *models.CloudBaseAccount) (*tokenResult, error) {
	status, data, err := a.doJSON(http.MethodPost, gatewayOf(account)+"/auth/v1/token", map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": account.RefreshToken,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("refresh 请求失败: %w", err)
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return nil, fmt.Errorf("refresh HTTP %d: %s", status, truncate(string(data), 200))
	}
	var res tokenResult
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("refresh 返回非 JSON: %s", truncate(string(data), 200))
	}
	if res.AccessToken == "" {
		return nil, fmt.Errorf("refresh 没给 access_token: %s", truncate(string(data), 200))
	}
	return &res, nil
}

// loginWithCookie 用控制台 cookie 重新登录拿 token。
func (a *CloudBaseAuth) loginWithCookie(account *models.CloudBaseAccount) (*tokenResult, error) {
	if strings.TrimSpace(account.Cookie) == "" {
		return nil, fmt.Errorf("没有配置 cookie，无法重新登录")
	}

	capi := "https://weda-api.cloud.tencent.com/qcloud-weida/v1/capi?i=lowcode/GetUserTicket"
	body := map[string]any{
		"raw":         true,
		"actionParam": map[string]any{"EnvId": account.EnvID},
		"signVersion": "v3",
		"serviceType": "lowcode",
		"actionName":  "GetUserTicket",
		"region":      "ap-shanghai",
	}
	headers := map[string]string{
		"Cookie":  account.Cookie,
		"Origin":  "https://tcb.cloud.tencent.com",
		"Referer": "https://tcb.cloud.tencent.com/",
	}
	status, data, err := a.doJSON(http.MethodPost, capi, body, headers)
	if err != nil {
		return nil, fmt.Errorf("GetUserTicket 请求失败: %w", err)
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return nil, fmt.Errorf("GetUserTicket HTTP %d: %s", status, truncate(string(data), 200))
	}
	var ticket struct {
		Code   string `json:"code"`
		Msg    string `json:"msg"`
		Result struct {
			Data string `json:"Data"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &ticket); err != nil {
		return nil, fmt.Errorf("GetUserTicket 非 JSON: %s", truncate(string(data), 200))
	}
	if ticket.Code != "NORMAL" {
		return nil, fmt.Errorf("GetUserTicket code=%s msg=%s（cookie 可能已失效）", ticket.Code, ticket.Msg)
	}
	if ticket.Result.Data == "" {
		return nil, fmt.Errorf("GetUserTicket 没有返回 Data")
	}

	// 第二步：换 provider_token
	status, data, err = a.doJSON(http.MethodPost, gatewayOf(account)+"/auth/v1/provider/token", map[string]string{
		"provider_id":           "weda",
		"provider_access_token": fmt.Sprintf("%s %s", account.EnvID, ticket.Result.Data),
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("provider/token 请求失败: %w", err)
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return nil, fmt.Errorf("provider/token HTTP %d: %s", status, truncate(string(data), 200))
	}
	var provider struct {
		ProviderToken string `json:"provider_token"`
	}
	if err := json.Unmarshal(data, &provider); err != nil || provider.ProviderToken == "" {
		return nil, fmt.Errorf("provider/token 没给 token: %s", truncate(string(data), 200))
	}

	// 第三步：签到，拿 access_token
	status, data, err = a.doJSON(http.MethodPost, gatewayOf(account)+"/auth/v1/signin/with/provider", map[string]string{
		"provider_token": provider.ProviderToken,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("signin 请求失败: %w", err)
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return nil, fmt.Errorf("signin HTTP %d: %s", status, truncate(string(data), 200))
	}
	var res tokenResult
	if err := json.Unmarshal(data, &res); err != nil || res.AccessToken == "" {
		return nil, fmt.Errorf("signin 没给 access_token: %s", truncate(string(data), 200))
	}
	return &res, nil
}

func (a *CloudBaseAuth) persist(account *models.CloudBaseAccount, res *tokenResult, source string) {
	expires := int(res.ExpiresIn)
	if expires <= 0 {
		expires = 7200
	}
	expireAt := time.Now().Add(time.Duration(expires) * time.Second)
	account.AccessToken = res.AccessToken
	if res.RefreshToken != "" {
		account.RefreshToken = res.RefreshToken
	}
	account.TokenExpiresAt = &expireAt
	account.LastTokenSource = source

	updates := map[string]any{
		"access_token":      account.AccessToken,
		"refresh_token":     account.RefreshToken,
		"token_expires_at":  expireAt,
		"last_token_source": source,
	}
	if err := a.db.Model(&models.CloudBaseAccount{}).Where("id = ?", account.ID).Updates(updates).Error; err != nil {
		logger.Errorf("CloudBase[%d] 保存 token 失败: %v", account.ID, err)
	}
}

// EnsureToken 保证 account 手里有一份可用的 access_token。
// force=true 时无视有效期强制重新获取。
func (a *CloudBaseAuth) EnsureToken(account *models.CloudBaseAccount, force bool) error {
	lock := a.lockFor(account.ID)
	lock.Lock()
	defer lock.Unlock()

	// 拿到锁之后重新读一遍，避免并发时用的是旧数据
	var fresh models.CloudBaseAccount
	if err := a.db.First(&fresh, account.ID).Error; err == nil {
		*account = fresh
	}

	if !force && account.AccessToken != "" && account.TokenExpiresAt != nil {
		if time.Until(*account.TokenExpiresAt) > 5*time.Minute {
			return nil
		}
	}

	// 先试 refresh_token
	if account.RefreshToken != "" {
		if res, err := a.refreshWithToken(account); err == nil {
			a.persist(account, res, "refresh")
			logger.Infof("CloudBase[%d] %s: token 已刷新", account.ID, account.Remark)
			return nil
		} else {
			logger.Warningf("CloudBase[%d] %s: refresh 不可用（%v），改用 cookie 登录", account.ID, account.Remark, err)
		}
	}

	res, err := a.loginWithCookie(account)
	if err != nil {
		return fmt.Errorf("cookie 登录失败: %w", err)
	}
	a.persist(account, res, "cookie")
	logger.Infof("CloudBase[%d] %s: 用 cookie 重新登录成功", account.ID, account.Remark)
	return nil
}

// TokenClaims 从 JWT 里读出关键信息（不校验签名，只用于展示和排查）。
func TokenClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil
	}
	payload := parts[1]
	if pad := len(payload) % 4; pad != 0 {
		payload += strings.Repeat("=", 4-pad)
	}
	raw, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return nil
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil
	}
	return claims
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// SimplePost 一个简单的带 JSON 请求体的 POST，用于管理接口的连通性测试。
func SimplePost(url string, headers map[string]string, payload []byte) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}
