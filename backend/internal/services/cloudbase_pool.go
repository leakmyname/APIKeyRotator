package services

import (
	"fmt"
	"sync"
	"time"

	"api-key-rotator/backend/internal/logger"
	"api-key-rotator/backend/internal/models"

	"gorm.io/gorm"
)

// 触发换号的状态码：429 限流、401 token 失效、403 渠道/权限被拒、5xx 上游故障
var failoverStatus = map[int]bool{
	401: true,
	403: true,
	429: true,
	500: true,
	502: true,
	503: true,
	504: true,
}

// CloudBasePool 账号池：负责挑账号、记成功失败、给被限流的账号降温。
type CloudBasePool struct {
	db    *gorm.DB
	auth  *CloudBaseAuth
	mu    sync.Mutex
	rrIdx int
}

func NewCloudBasePool(db *gorm.DB, auth *CloudBaseAuth) *CloudBasePool {
	return &CloudBasePool{db: db, auth: auth}
}

// Candidate 一个待尝试的账号
type Candidate struct {
	Account *models.CloudBaseAccount
	Headers map[string]string
}

// Pick 按轮询顺序挑出所有当前可用的账号（跳过禁用和冷却中的）。
func (p *CloudBasePool) Pick() ([]*models.CloudBaseAccount, error) {
	var all []models.CloudBaseAccount
	if err := p.db.Where("is_active = ?", true).Order("id asc").Find(&all).Error; err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("没有可用的 CloudBase 账号，请先在页面上添加")
	}

	now := time.Now()
	usable := make([]*models.CloudBaseAccount, 0, len(all))
	for i := range all {
		acc := all[i]
		if acc.CooldownUntil != nil && acc.CooldownUntil.After(now) {
			logger.Infof("CloudBase[%d] %s 冷却中，跳过（到 %s）", acc.ID, acc.Remark, acc.CooldownUntil.Format("15:04:05"))
			continue
		}
		usable = append(usable, &acc)
	}
	if len(usable) == 0 {
		return nil, fmt.Errorf("所有账号都在冷却中，请稍后再试")
	}

	// 轮询起点，保证多请求能分散到不同账号
	p.mu.Lock()
	start := p.rrIdx % len(usable)
	p.rrIdx++
	p.mu.Unlock()

	ordered := make([]*models.CloudBaseAccount, 0, len(usable))
	for i := 0; i < len(usable); i++ {
		ordered = append(ordered, usable[(start+i)%len(usable)])
	}
	return ordered, nil
}

// MarkSuccess 记一次成功，并清掉冷却和错误信息。
func (p *CloudBasePool) MarkSuccess(acc *models.CloudBaseAccount) {
	now := time.Now()
	updates := map[string]any{
		"success_count":  gorm.Expr("success_count + 1"),
		"fail_count":     0,
		"cooldown_until": nil,
		"last_error":     "",
		"last_used_at":   &now,
	}
	if err := p.db.Model(&models.CloudBaseAccount{}).Where("id = ?", acc.ID).Updates(updates).Error; err != nil {
		logger.Errorf("CloudBase[%d] 记录成功状态失败: %v", acc.ID, err)
	}
}

// MarkFail 记一次失败。429 冷却 60 秒（可按失败次数递增），其它错误冷却 20 秒。
func (p *CloudBasePool) MarkFail(acc *models.CloudBaseAccount, status int, reason string) {
	now := time.Now()
	var cooldown time.Duration
	switch {
	case status == 429:
		cooldown = 60 * time.Second
		// 连续失败越多，冷却越久，最多 5 分钟
		if acc.FailCount >= 2 {
			cooldown = time.Duration(min(acc.FailCount, 5)) * time.Minute
		}
	case status == 401 || status == 403:
		cooldown = 30 * time.Second
	default:
		cooldown = 20 * time.Second
	}
	until := now.Add(cooldown)

	updates := map[string]any{
		"fail_count":     gorm.Expr("fail_count + 1"),
		"cooldown_until": &until,
		"last_error":     truncate(fmt.Sprintf("HTTP %d %s", status, reason), 480),
		"last_used_at":   &now,
	}
	if err := p.db.Model(&models.CloudBaseAccount{}).Where("id = ?", acc.ID).Updates(updates).Error; err != nil {
		logger.Errorf("CloudBase[%d] 记录失败状态失败: %v", acc.ID, err)
	}
	logger.Warningf("CloudBase[%d] %s 失败 HTTP %d，冷却 %s：%s", acc.ID, acc.Remark, status, cooldown, truncate(reason, 160))
}

// ShouldFailover 判断这个状态码要不要换下一个账号
func ShouldFailover(status int) bool {
	return failoverStatus[status]
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
