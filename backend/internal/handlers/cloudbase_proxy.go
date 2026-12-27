package handlers

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"api-key-rotator/backend/internal/config"
	"api-key-rotator/backend/internal/logger"
	"api-key-rotator/backend/internal/models"
	"api-key-rotator/backend/internal/services"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// CloudBaseProxyHandler 把 OpenAI 兼容请求转发到账号池里某个 CloudBase 环境。
//
// 入口：POST /cb/v1/chat/completions（或任意 /cb/v1/... 路径原样透传）
// 认证：Authorization: Bearer <PROXY_KEY> 或 body 里的 api_key（与原有 LLM 代理一致）
//
// 换号规则：401/403/429/5xx 自动换下一个账号；流式请求在收到响应头时就判定，
// 不会把已经吐给客户端一半的内容换掉。
type CloudBaseProxyHandler struct {
	cfg    *config.Config
	db     *gorm.DB
	auth   *services.CloudBaseAuth
	pool   *services.CloudBasePool
	client *http.Client
}

func NewCloudBaseProxyHandler(cfg *config.Config, db *gorm.DB, auth *services.CloudBaseAuth, pool *services.CloudBasePool) *CloudBaseProxyHandler {
	return &CloudBaseProxyHandler{
		cfg:  cfg,
		db:   db,
		auth: auth,
		pool: pool,
		// 不设超时：流式请求可能持续很久
		client: &http.Client{},
	}
}

// HandleProxy 处理转发
func (h *CloudBaseProxyHandler) HandleProxy(c *gin.Context) {
	bodyBytes, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": "读取请求体失败: " + err.Error()})
		return
	}

	if !h.authenticate(c, &bodyBytes) {
		c.JSON(http.StatusUnauthorized, gin.H{"detail": "代理密钥不对。请在 Authorization: Bearer <PROXY_KEY> 或请求体 api_key 里带上"})
		return
	}

	accounts, err := h.pool.Pick()
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"detail": err.Error()})
		return
	}

	// 路径：/cb/v1/xxx -> 上游 /v1/ai/cloudbase/xxx
	action := strings.TrimPrefix(c.Param("action"), "/")
	action = strings.TrimPrefix(action, "v1/")

	var lastErr string
	var lastStatus int

	for idx, acc := range accounts {
		if err := h.auth.EnsureToken(acc, false); err != nil {
			h.pool.MarkFail(acc, 401, err.Error())
			lastErr, lastStatus = err.Error(), http.StatusUnauthorized
			continue
		}

		targetURL := strings.TrimSuffix(acc.BaseURL, "/") + "/" + action
		resp, err := h.doUpstream(c, acc, targetURL, bodyBytes)
		if err != nil {
			h.pool.MarkFail(acc, 502, err.Error())
			lastErr, lastStatus = err.Error(), http.StatusBadGateway
			continue
		}

		// 成功：直接回写给客户端
		if resp.StatusCode < 400 {
			h.pool.MarkSuccess(acc)
			h.writeResponse(c, resp, acc)
			return
		}

		// 失败：读出错误体再决定换不换号
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()
		lastStatus = resp.StatusCode
		lastErr = strings.TrimSpace(string(errBody))

		h.pool.MarkFail(acc, resp.StatusCode, lastErr)

		if !services.ShouldFailover(resp.StatusCode) {
			// 不需要换号（比如参数错误），原样把错误返回给客户端
			c.Data(resp.StatusCode, "application/json", errBody)
			return
		}

		// 401/403 可能是 token 刚失效，先强刷一次再试同一个账号
		if resp.StatusCode == http.StatusUnauthorized && idx+1 < len(accounts) {
			if err := h.auth.EnsureToken(acc, true); err == nil {
				resp2, err2 := h.doUpstream(c, acc, targetURL, bodyBytes)
				if err2 == nil && resp2.StatusCode < 400 {
					h.pool.MarkSuccess(acc)
					h.writeResponse(c, resp2, acc)
					return
				}
				if resp2 != nil {
					b, _ := io.ReadAll(io.LimitReader(resp2.Body, 8192))
					resp2.Body.Close()
					lastErr, lastStatus = strings.TrimSpace(string(b)), resp2.StatusCode
				} else {
					lastErr = err2.Error()
				}
			}
		}

		logger.Warningf("CloudBase[%d] %s 返回 %d，换下一个账号（剩余 %d 个）", acc.ID, acc.Remark, lastStatus, len(accounts)-idx-1)
	}

	// 所有账号都失败了
	c.JSON(http.StatusBadGateway, gin.H{
		"detail":      "所有 CloudBase 账号都调用失败",
		"last_status": lastStatus,
		"last_error":  lastErr,
	})
}

// authenticate 校验代理密钥，同时把 body 里的 api_key 字段摘掉
func (h *CloudBaseProxyHandler) authenticate(c *gin.Context, body *[]byte) bool {
	valid := h.cfg.GetGlobalProxyKeys()

	authHeader := c.GetHeader("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		token := strings.TrimPrefix(authHeader, "Bearer ")
		for _, k := range valid {
			if token == k {
				return true
			}
		}
	}

	var bodyJSON map[string]any
	if err := json.Unmarshal(*body, &bodyJSON); err == nil {
		if v, ok := bodyJSON["api_key"].(string); ok {
			for _, k := range valid {
				if v == k {
					delete(bodyJSON, "api_key")
					if newBody, err := json.Marshal(bodyJSON); err == nil {
						*body = newBody
					}
					return true
				}
			}
		}
	}
	return false
}

// buildHeaders 合并默认伪装、自定义请求头，以及 token
func (h *CloudBaseProxyHandler) buildHeaders(c *gin.Context, acc *models.CloudBaseAccount, bodyLen int) map[string]string {
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Accept":        c.GetHeader("Accept"),
		"Authorization": "Bearer " + acc.AccessToken,
	}
	if headers["Accept"] == "" {
		headers["Accept"] = "application/json"
	}

	// 客户端自己带的 x-* 头也透传（比如 x-request-id），其余忽略
	for k, vals := range c.Request.Header {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "x-") && !strings.HasPrefix(lk, "x-proxy-key") {
			if len(vals) > 0 {
				headers[k] = vals[0]
			}
		}
	}

	// 默认伪装
	for k, v := range models.DefaultCloudBaseHeaders() {
		headers[k] = v
	}
	// 账号自定义的覆盖默认
	if acc.CustomHeaders != "" {
		var custom map[string]string
		if err := json.Unmarshal([]byte(acc.CustomHeaders), &custom); err == nil {
			for k, v := range custom {
				if strings.TrimSpace(k) == "" {
					continue
				}
				headers[k] = v
			}
		} else {
			logger.Warningf("CloudBase[%d] 自定义请求头不是合法 JSON，已忽略", acc.ID)
		}
	}
	return headers
}

func (h *CloudBaseProxyHandler) doUpstream(c *gin.Context, acc *models.CloudBaseAccount, targetURL string, body []byte) (*http.Response, error) {
	req, err := http.NewRequest(c.Request.Method, targetURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	// 带上查询参数
	if raw := c.Request.URL.RawQuery; raw != "" {
		req.URL.RawQuery = raw
	}
	for k, v := range h.buildHeaders(c, acc, len(body)) {
		req.Header.Set(k, v)
	}
	// 流式请求必须告诉上游要 SSE
	if isStreamRequest(body) {
		req.Header.Set("Accept", "text/event-stream")
	}

	logger.Infof("CloudBase[%d] %s -> %s", acc.ID, acc.Remark, targetURL)
	return h.client.Do(req)
}

func isStreamRequest(body []byte) bool {
	var b struct {
		Stream bool `json:"stream"`
	}
	if err := json.Unmarshal(body, &b); err != nil {
		return false
	}
	return b.Stream
}

// writeResponse 把上游响应写回客户端，流式的话逐块转发
func (h *CloudBaseProxyHandler) writeResponse(c *gin.Context, resp *http.Response, acc *models.CloudBaseAccount) {
	defer resp.Body.Close()

	contentType := resp.Header.Get("Content-Type")
	streaming := strings.Contains(contentType, "text/event-stream")

	// 透传少量有用响应头
	if rid := resp.Header.Get("X-Request-Id"); rid != "" {
		c.Header("X-Request-Id", rid)
	}
	c.Header("X-CloudBase-Account", fmt.Sprintf("%d", acc.ID))

	if !streaming {
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			logger.Errorf("CloudBase[%d] 读取响应失败: %v", acc.ID, err)
			c.JSON(http.StatusBadGateway, gin.H{"detail": "读取上游响应失败"})
			return
		}
		if contentType == "" {
			contentType = "application/json"
		}
		c.Data(resp.StatusCode, contentType, data)
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(resp.StatusCode)

	c.Stream(func(w io.Writer) bool {
		reader := bufio.NewReaderSize(resp.Body, 32*1024)
		buf := make([]byte, 32*1024)
		n, err := reader.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return false
			}
		}
		if err != nil {
			if err != io.EOF {
				logger.Errorf("CloudBase[%d] 流式读取出错: %v", acc.ID, err)
			}
			return false
		}
		return true
	})
}
