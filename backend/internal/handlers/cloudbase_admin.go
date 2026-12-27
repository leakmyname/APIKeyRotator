package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"api-key-rotator/backend/internal/logger"
	"api-key-rotator/backend/internal/models"
	"api-key-rotator/backend/internal/services"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// CloudBaseAdminHandler 账号管理接口
type CloudBaseAdminHandler struct {
	db   *gorm.DB
	auth *services.CloudBaseAuth
	pool *services.CloudBasePool
}

func NewCloudBaseAdminHandler(db *gorm.DB, auth *services.CloudBaseAuth, pool *services.CloudBasePool) *CloudBaseAdminHandler {
	return &CloudBaseAdminHandler{db: db, auth: auth, pool: pool}
}

// CloudBaseAccountRequest 账号增改请求
type CloudBaseAccountRequest struct {
	Remark        string `json:"remark"`
	EnvID         string `json:"env_id"`
	BaseURL       string `json:"base_url"`
	Cookie        string `json:"cookie"`
	CustomHeaders string `json:"custom_headers"`
	IsActive      *bool  `json:"is_active"`
}

// CloudBaseAccountResponse 账号返回（不回传 cookie 明文和 token）
type CloudBaseAccountResponse struct {
	ID              int32             `json:"id"`
	Remark          string            `json:"remark"`
	EnvID           string            `json:"env_id"`
	BaseURL         string            `json:"base_url"`
	HasCookie       bool              `json:"has_cookie"`
	Headers         map[string]string `json:"headers"`
	IsActive        bool              `json:"is_active"`
	TokenExpiresAt  *time.Time        `json:"token_expires_at,omitempty"`
	LastTokenSource string            `json:"last_token_source,omitempty"`
	FailCount       int               `json:"fail_count"`
	SuccessCount    int               `json:"success_count"`
	CooldownUntil   *time.Time        `json:"cooldown_until,omitempty"`
	LastError       string            `json:"last_error,omitempty"`
	LastUsedAt      *time.Time        `json:"last_used_at,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

func toAccountResponse(a *models.CloudBaseAccount) CloudBaseAccountResponse {
	headers := models.DefaultCloudBaseHeaders()
	if a.CustomHeaders != "" {
		var custom map[string]string
		if err := json.Unmarshal([]byte(a.CustomHeaders), &custom); err == nil {
			for k, v := range custom {
				headers[k] = v
			}
		}
	}
	return CloudBaseAccountResponse{
		ID:              a.ID,
		Remark:          a.Remark,
		EnvID:           a.EnvID,
		BaseURL:         a.BaseURL,
		HasCookie:       strings.TrimSpace(a.Cookie) != "",
		Headers:         headers,
		IsActive:        a.IsActive,
		TokenExpiresAt:  a.TokenExpiresAt,
		LastTokenSource: a.LastTokenSource,
		FailCount:       a.FailCount,
		SuccessCount:    a.SuccessCount,
		CooldownUntil:   a.CooldownUntil,
		LastError:       a.LastError,
		LastUsedAt:      a.LastUsedAt,
		CreatedAt:       a.CreatedAt,
		UpdatedAt:       a.UpdatedAt,
	}
}

// List 列出所有账号
func (h *CloudBaseAdminHandler) List(c *gin.Context) {
	var accounts []models.CloudBaseAccount
	if err := h.db.Order("id asc").Find(&accounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	resp := make([]CloudBaseAccountResponse, 0, len(accounts))
	for i := range accounts {
		resp = append(resp, toAccountResponse(&accounts[i]))
	}
	c.JSON(http.StatusOK, resp)
}

// Create 新增账号
func (h *CloudBaseAdminHandler) Create(c *gin.Context) {
	var req CloudBaseAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	envID := strings.TrimSpace(req.EnvID)
	baseURL := strings.TrimSpace(req.BaseURL)
	if envID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写环境 ID"})
		return
	}
	if baseURL == "" {
		baseURL = fmt.Sprintf("https://%s.api.tcloudbasegateway.com/v1/ai/cloudbase", envID)
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "API 地址要以 http:// 或 https:// 开头"})
		return
	}

	// 自定义请求头校验
	if strings.TrimSpace(req.CustomHeaders) != "" {
		var probe map[string]string
		if err := json.Unmarshal([]byte(req.CustomHeaders), &probe); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "自定义请求头必须是合法 JSON 对象，例如 {\"User-Agent\":\"xxx\"}"})
			return
		}
	}

	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	acc := &models.CloudBaseAccount{
		Remark:        strings.TrimSpace(req.Remark),
		EnvID:         envID,
		BaseURL:       strings.TrimSuffix(baseURL, "/"),
		Cookie:        strings.TrimSpace(req.Cookie),
		CustomHeaders: strings.TrimSpace(req.CustomHeaders),
		IsActive:      isActive,
	}
	if err := h.db.Create(acc).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, toAccountResponse(acc))
}

// Update 修改账号
func (h *CloudBaseAdminHandler) Update(c *gin.Context) {
	id, err := h.parseID(c)
	if err != nil {
		return
	}
	var acc models.CloudBaseAccount
	if err := h.db.First(&acc, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "账号不存在"})
		return
	}

	var req CloudBaseAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if strings.TrimSpace(req.Remark) != "" {
		acc.Remark = strings.TrimSpace(req.Remark)
	}
	if strings.TrimSpace(req.EnvID) != "" {
		acc.EnvID = strings.TrimSpace(req.EnvID)
	}
	if strings.TrimSpace(req.BaseURL) != "" {
		base := strings.TrimSpace(req.BaseURL)
		if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "API 地址要以 http:// 或 https:// 开头"})
			return
		}
		acc.BaseURL = strings.TrimSuffix(base, "/")
	}
	// cookie 传空字符串表示不改
	if strings.TrimSpace(req.Cookie) != "" {
		acc.Cookie = strings.TrimSpace(req.Cookie)
	}
	// 自定义请求头：传 "{}" 或空对象表示恢复默认；不传这个字段表示不改动
	if req.CustomHeaders != "" {
		trimmed := strings.TrimSpace(req.CustomHeaders)
		if trimmed == "" || trimmed == "{}" {
			acc.CustomHeaders = ""
		} else {
			var probe map[string]string
			if err := json.Unmarshal([]byte(trimmed), &probe); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "自定义请求头必须是合法 JSON 对象"})
				return
			}
			acc.CustomHeaders = trimmed
		}
	}
	if req.IsActive != nil {
		acc.IsActive = *req.IsActive
	}

	if err := h.db.Save(&acc).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, toAccountResponse(&acc))
}

// Delete 删除账号
func (h *CloudBaseAdminHandler) Delete(c *gin.Context) {
	id, err := h.parseID(c)
	if err != nil {
		return
	}
	if err := h.db.Delete(&models.CloudBaseAccount{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

// Refresh 强制刷新某个账号的 token
func (h *CloudBaseAdminHandler) Refresh(c *gin.Context) {
	id, err := h.parseID(c)
	if err != nil {
		return
	}
	var acc models.CloudBaseAccount
	if err := h.db.First(&acc, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "账号不存在"})
		return
	}
	if err := h.auth.EnsureToken(&acc, true); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	claims := services.TokenClaims(acc.AccessToken)
	c.JSON(http.StatusOK, gin.H{
		"message":          "token 已刷新",
		"source":           acc.LastTokenSource,
		"token_expires_at": acc.TokenExpiresAt,
		"claims":           claims,
	})
}

// Test 实测调一次模型，确认这个账号能用
func (h *CloudBaseAdminHandler) Test(c *gin.Context) {
	id, err := h.parseID(c)
	if err != nil {
		return
	}
	var acc models.CloudBaseAccount
	if err := h.db.First(&acc, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "账号不存在"})
		return
	}

	var req struct {
		Model    string `json:"model"`
		Prompt   string `json:"prompt"`
		ForceNew bool   `json:"force_new_token"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Model == "" {
		req.Model = "hy4-flash"
	}
	if req.Prompt == "" {
		req.Prompt = "说 ok"
	}

	if err := h.auth.EnsureToken(&acc, req.ForceNew); err != nil {
		h.pool.MarkFail(&acc, 401, err.Error())
		c.JSON(http.StatusBadGateway, gin.H{"ok": false, "error": err.Error()})
		return
	}

	payload, _ := json.Marshal(map[string]any{
		"model":    req.Model,
		"messages": []map[string]string{{"role": "user", "content": req.Prompt}},
		"stream":   false,
	})

	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + acc.AccessToken,
	}
	for k, v := range models.DefaultCloudBaseHeaders() {
		headers[k] = v
	}
	if acc.CustomHeaders != "" {
		var custom map[string]string
		if err := json.Unmarshal([]byte(acc.CustomHeaders), &custom); err == nil {
			for k, v := range custom {
				headers[k] = v
			}
		}
	}

	url := strings.TrimSuffix(acc.BaseURL, "/") + "/chat/completions"
	status, body, err := services.SimplePost(url, headers, payload)
	if err != nil {
		h.pool.MarkFail(&acc, 502, err.Error())
		c.JSON(http.StatusBadGateway, gin.H{"ok": false, "error": err.Error()})
		return
	}
	if status >= 400 {
		h.pool.MarkFail(&acc, status, string(body))
		c.JSON(http.StatusBadGateway, gin.H{"ok": false, "status": status, "error": strings.TrimSpace(string(body))})
		return
	}

	h.pool.MarkSuccess(&acc)
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	c.JSON(http.StatusOK, gin.H{
		"ok":       true,
		"status":   status,
		"response": parsed,
	})
}

// DefaultHeaders 返回默认伪装头，前端用来给用户看和复制
func (h *CloudBaseAdminHandler) DefaultHeaders(c *gin.Context) {
	c.JSON(http.StatusOK, models.DefaultCloudBaseHeaders())
}

func (h *CloudBaseAdminHandler) parseID(c *gin.Context) (int32, error) {
	id64, err := strconv.ParseInt(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID 不合法"})
		return 0, err
	}
	return int32(id64), nil
}

var _ = logger.Infof
