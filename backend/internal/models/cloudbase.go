package models

import "time"

// CloudBaseAccount 一个 CloudBase（云开发）账号。
// 每个账号对应一个环境（env_id）和一个控制台 cookie，凭 cookie 换控制台用户 token
// 再调用该环境的 /v1/ai/* 模型接口。
type CloudBaseAccount struct {
	ID      int32  `json:"id" gorm:"primaryKey"`
	Remark  string `json:"remark" gorm:"size:200;not null"`       // 备注，方便区分多个账号
	EnvID   string `json:"env_id" gorm:"size:120;not null;index"` // 环境 ID，例如 miniappai-xxxx
	BaseURL string `json:"base_url" gorm:"size:255;not null"`     // 模型接口地址，例如 https://<env>.api.tcloudbasegateway.com/v1/ai/cloudbase
	Cookie  string `json:"cookie" gorm:"size:2000"`               // 控制台 cookie，用于重新登录换 token

	// 当前持有的控制台用户 token
	AccessToken     string     `json:"-" gorm:"size:2000"`
	RefreshToken    string     `json:"-" gorm:"size:500"`
	TokenExpiresAt  *time.Time `json:"token_expires_at,omitempty"`
	LastTokenSource string     `json:"last_token_source,omitempty" gorm:"size:20"` // refresh / cookie

	// 自定义请求头（JSON 字符串），为空时用默认伪装
	CustomHeaders string `json:"custom_headers" gorm:"size:4000"`

	IsActive bool `json:"is_active" gorm:"default:true"`

	// 运行时统计
	FailCount     int        `json:"fail_count"`
	SuccessCount  int        `json:"success_count"`
	CooldownUntil *time.Time `json:"cooldown_until,omitempty"`
	LastError     string     `json:"last_error,omitempty" gorm:"size:500"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`

	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt time.Time `json:"updated_at" gorm:"autoUpdateTime"`
}

func (CloudBaseAccount) TableName() string {
	return "cloudbase_accounts"
}

// DefaultCloudBaseHeaders 默认的请求头伪装。
// 用户 token 本身不需要伪装，这组头只是让请求更像官方 SDK 的调用。
func DefaultCloudBaseHeaders() map[string]string {
	return map[string]string{
		"User-Agent":    "adapter-node/@cloudbase/js-sdk/3.11.4",
		"X-SDK-Version": "@cloudbase/js-sdk/3.11.4",
		"X-TCB-Source":  ",tencentcloud",
	}
}
