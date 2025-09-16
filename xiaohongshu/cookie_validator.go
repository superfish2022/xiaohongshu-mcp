package xiaohongshu

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// CookieValidator 用于验证Cookie有效性的结构体
type CookieValidator struct {
	page *rod.Page
}

// NewCookieValidator 创建新的Cookie验证器实例
func NewCookieValidator(page *rod.Page) *CookieValidator {
	return &CookieValidator{page: page}
}

// ValidateCookies 通过检查Cookie内容验证登录状态，不访问页面
func (cv *CookieValidator) ValidateCookies(ctx context.Context) (bool, error) {
	// 获取所有Cookie
	cookies, err := cv.page.Browser().GetCookies()
	if err != nil {
		slog.Warn("获取Cookie失败", "error", err)
		return false, err
	}

	// 检查是否有Cookie
	if len(cookies) == 0 {
		slog.Debug("没有获取到任何Cookie")
		return false, nil
	}

	// 检查关键Cookie字段
	hasValidSession := false
	currentTime := time.Now()

	// 遍历Cookie，检查关键字段
	for _, cookie := range cookies {
		// 检查是否过期（会话Cookie的Expires值为-1）
		if cookie.Expires != -1 && cookie.Expires.Time().Before(currentTime) {
			continue // 跳过已过期的Cookie
		}

		// 检查小红书的关键Cookie字段
		switch strings.ToLower(cookie.Name) {
		case "sid":
			// sid是小红书会话ID，不为空且长度合理时表示有效登录
			if cookie.Value != "" && len(cookie.Value) > 10 {
				hasValidSession = true
			}
		case "web_session":
			// web_session也是会话标识
			if cookie.Value != "" && len(cookie.Value) > 10 {
				hasValidSession = true
			}
		case "xhs_tracker_id", "xhstrackerid":
			// 用户跟踪ID，登录后通常会生成
			if cookie.Value != "" {
				hasValidSession = true
			}
		}

		// 如果已经找到有效的会话，可以提前退出
		if hasValidSession {
			break
		}
	}

	slog.Info("Cookie验证结果", "is_valid", hasValidSession)
	return hasValidSession, nil
}

// GetUserInfoFromCookies 从Cookie中提取用户信息
func (cv *CookieValidator) GetUserInfoFromCookies() (map[string]string, error) {
	cookies, err := cv.page.Browser().GetCookies()
	if err != nil {
		return nil, err
	}

	userInfo := make(map[string]string)

	for _, cookie := range cookies {
		// 提取可能包含用户信息的Cookie
		switch strings.ToLower(cookie.Name) {
		case "customer_client_id":
			userInfo["client_id"] = cookie.Value
		case "uaid":
			userInfo["device_id"] = cookie.Value
		}
	}

	return userInfo, nil
}

// IsCookieExpired 检查Cookie是否过期
func (cv *CookieValidator) IsCookieExpired(cookie *proto.NetworkCookie) bool {
	// 会话Cookie的Expires值为-1，不会过期
	if cookie.Expires == -1 {
		return false
	}

	return cookie.Expires.Time().Before(time.Now())
}
