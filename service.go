package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/pkg/errors"
	"github.com/xpzouying/headless_browser"
	"github.com/xpzouying/xiaohongshu-mcp/browser"
	"github.com/xpzouying/xiaohongshu-mcp/configs"
	"github.com/xpzouying/xiaohongshu-mcp/cookies"
	"github.com/xpzouying/xiaohongshu-mcp/pkg/downloader"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// XiaohongshuService 小红书业务服务
type XiaohongshuService struct {
	lastLoginCheck time.Time
	isLoggedIn     bool
	loginCheckLock sync.RWMutex
}

// NewXiaohongshuService 创建小红书服务实例
func NewXiaohongshuService() *XiaohongshuService {
	return &XiaohongshuService{}
}

// PublishRequest 发布请求
type PublishRequest struct {
	Title   string   `json:"title" binding:"required"`
	Content string   `json:"content" binding:"required"`
	Images  []string `json:"images" binding:"required,min=1"`
}

// LoginStatusResponse 登录状态响应
type LoginStatusResponse struct {
	IsLoggedIn bool   `json:"is_logged_in"`
	Username   string `json:"username,omitempty"`
}

// PublishResponse 发布响应
type PublishResponse struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Images  int    `json:"images"`
	Status  string `json:"status"`
	PostID  string `json:"post_id,omitempty"`
}

// FeedsListResponse Feeds列表响应
type FeedsListResponse struct {
	Feeds []xiaohongshu.Feed `json:"feeds"`
	Count int                `json:"count"`
}

// CheckLoginStatus 检查登录状态
func (s *XiaohongshuService) CheckLoginStatus(ctx context.Context) (*LoginStatusResponse, error) {
	// 使用无头模式检查登录状态，避免频繁打开浏览器窗口
	b := browser.NewBrowser(true) // 强制使用无头模式
	defer b.Close()

	page := b.NewPage()
	defer page.Close()

	// 首先尝试通过cookie验证器验证登录状态
	cookieValidator := xiaohongshu.NewCookieValidator(page)
	isLoggedIn, err := cookieValidator.ValidateCookies(ctx)
	if err != nil {
		// 如果cookie验证失败，回退到原有的检查方式
		slog.Warn("Cookie验证失败，回退到常规检查方式", "error", err)
		loginAction := xiaohongshu.NewLogin(page)
		isLoggedIn, err = loginAction.CheckLoginStatus(ctx)
		if err != nil {
			return nil, err
		}
	}

	// 更新缓存
	s.loginCheckLock.Lock()
	s.isLoggedIn = isLoggedIn
	s.lastLoginCheck = time.Now()
	s.loginCheckLock.Unlock()

	response := &LoginStatusResponse{
		IsLoggedIn: isLoggedIn,
		Username:   configs.Username,
	}

	return response, nil
}

// PublishContent 发布内容
func (s *XiaohongshuService) PublishContent(ctx context.Context, req *PublishRequest) (*PublishResponse, error) {
	// 处理图片：下载URL图片或使用本地路径
	imagePaths, err := s.processImages(req.Images)
	if err != nil {
		return nil, err
	}

	// 构建发布内容
	content := xiaohongshu.PublishImageContent{
		Title:      req.Title,
		Content:    req.Content,
		ImagePaths: imagePaths,
	}

	// 执行发布
	if err := s.publishContent(ctx, content); err != nil {
		return nil, err
	}

	response := &PublishResponse{
		Title:   req.Title,
		Content: req.Content,
		Images:  len(imagePaths),
		Status:  "发布完成",
	}

	return response, nil
}

// processImages 处理图片列表，支持URL下载和本地路径
func (s *XiaohongshuService) processImages(images []string) ([]string, error) {
	processor := downloader.NewImageProcessor()
	return processor.ProcessImages(images)
}

// publishContent 执行内容发布
func (s *XiaohongshuService) publishContent(ctx context.Context, content xiaohongshu.PublishImageContent) error {
	// 首先检查登录状态
	if err := s.ensureLogin(); err != nil {
		return errors.Wrap(err, "登录状态检查失败")
	}

	// 创建浏览器实例并发布内容
	b := browser.NewBrowser(configs.IsHeadless())
	defer b.Close()

	page := b.NewPage()
	defer page.Close()

	// 尝试创建发布动作
	action, err := xiaohongshu.NewPublishImageAction(page)
	if err != nil {
		// 检查是否为登录问题
		if strings.Contains(err.Error(), "未登录或登录已过期") {
			slog.Info("检测到登录问题，尝试重新登录...")
			if loginErr := s.performLogin(b); loginErr != nil {
				return errors.Wrap(loginErr, "重新登录失败")
			}

			// 重新创建页面并尝试发布
			page = b.NewPage()
			defer page.Close()

			action, err = xiaohongshu.NewPublishImageAction(page)
			if err != nil {
				return errors.Wrap(err, "重新创建发布动作失败")
			}
		} else {
			return err
		}
	}

	// 执行发布，添加重试机制
	maxRetries := 3
	var lastErr error
	for i := 0; i < maxRetries; i++ {
		if err := action.Publish(ctx, content); err != nil {
			lastErr = err
			slog.Warn("发布失败，尝试重试", "attempt", i+1, "error", err)
			time.Sleep(2 * time.Second)
			continue
		}
		return nil
	}

	return errors.Wrap(lastErr, "发布失败，已达到最大重试次数")
}

// ensureLogin 确保用户已登录
func (s *XiaohongshuService) ensureLogin() error {
	ctx := context.Background()
	status, err := s.CheckLoginStatus(ctx)
	if err != nil {
		return errors.Wrap(err, "检查登录状态失败")
	}

	if !status.IsLoggedIn {
		slog.Info("检测到未登录状态，等待用户扫码登录...")
		// 创建浏览器实例用于登录
		b := browser.NewBrowser(false) // 登录时需要界面模式
		defer b.Close()

		// 尝试登录
		if err := s.performLogin(b); err != nil {
			// 如果是登录超时错误，提供更友好的提示
			if strings.Contains(err.Error(), "登录超时") {
				slog.Info("登录超时，请确保已扫描二维码完成登录，然后重新运行发布命令")
				return errors.Wrap(err, "登录超时，请确保已扫描二维码完成登录")
			}
			return errors.Wrap(err, "自动登录失败")
		}

		// 登录后再次检查状态
		time.Sleep(3 * time.Second) // 增加等待时间，确保Cookie保存完成
		status, err = s.CheckLoginStatus(ctx)
		if err != nil {
			return errors.Wrap(err, "登录后检查状态失败")
		}

		if !status.IsLoggedIn {
			return errors.New("自动登录完成但状态仍为未登录")
		}

		slog.Info("自动登录成功")
	}

	return nil
}

// performLogin 执行登录操作
func (s *XiaohongshuService) performLogin(b *headless_browser.Browser) error {
	slog.Info("开始执行登录操作...")

	// 创建新的页面用于登录
	loginPage := b.NewPage()
	// 注意：这里不使用 defer loginPage.Close()，而是在登录完成后手动关闭

	// 创建登录动作
	loginAction := xiaohongshu.NewLogin(loginPage)

	slog.Info("开始执行登录流程...")
	// 执行登录
	if err := loginAction.Login(context.Background()); err != nil {
		loginPage.Close() // 确保页面被关闭
		slog.Error("执行登录操作失败", "error", err)
		return errors.Wrap(err, "执行登录操作失败")
	}

	slog.Info("登录流程完成，准备保存Cookie...")

	// 保存新的Cookie
	if err := s.saveCookies(loginPage); err != nil {
		loginPage.Close() // 确保页面被关闭
		slog.Error("保存Cookie失败", "error", err)
		return errors.Wrap(err, "保存Cookie失败")
	}

	slog.Info("Cookie保存成功")
	loginPage.Close() // 确保页面被关闭

	// 清除登录状态缓存，确保下次检查能获取最新状态
	s.loginCheckLock.Lock()
	s.lastLoginCheck = time.Time{} // 重置为零值，强制下次检查
	s.isLoggedIn = true            // 立即更新内存中的登录状态
	s.loginCheckLock.Unlock()

	return nil
}

// saveCookies 保存Cookie到文件
func (s *XiaohongshuService) saveCookies(page *rod.Page) error {
	slog.Info("开始保存Cookie...")

	cks, err := page.Browser().GetCookies()
	if err != nil {
		slog.Error("获取浏览器Cookie失败", "error", err)
		return err
	}

	slog.Info("获取到浏览器Cookie", "count", len(cks))

	// 检查是否有Cookie
	if len(cks) == 0 {
		slog.Warn("没有获取到任何Cookie")
		return errors.New("没有获取到任何Cookie")
	}

	// 打印部分Cookie信息用于调试（避免敏感信息泄露）
	for i, ck := range cks {
		if i >= 3 { // 只打印前3个Cookie的信息
			break
		}
		slog.Info("Cookie信息", "name", ck.Name, "domain", ck.Domain, "path", ck.Path, "httpOnly", ck.HTTPOnly, "secure", ck.Secure)
	}

	data, err := json.Marshal(cks)
	if err != nil {
		slog.Error("序列化Cookie失败", "error", err)
		return err
	}

	slog.Info("Cookie序列化成功", "data_length", len(data))

	cookiePath := cookies.GetCookiesFilePath()
	slog.Info("保存Cookie到文件", "path", cookiePath)

	// 确保目录存在
	dir := filepath.Dir(cookiePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		slog.Error("创建Cookie目录失败", "dir", dir, "error", err)
		return errors.Wrap(err, "创建Cookie目录失败")
	}

	cookieLoader := cookies.NewLoadCookie(cookiePath)
	slog.Info("创建Cookie加载器", "path", cookiePath)
	if err := cookieLoader.SaveCookies(data); err != nil {
		slog.Error("保存Cookie文件失败", "path", cookiePath, "error", err)
		// 尝试手动写入文件
		slog.Info("尝试手动写入Cookie文件", "path", cookiePath)
		if writeErr := os.WriteFile(cookiePath, data, 0600); writeErr != nil {
			slog.Error("手动写入Cookie文件失败", "path", cookiePath, "error", writeErr)
			// 尝试检查文件权限
			if _, statErr := os.Stat(cookiePath); statErr == nil {
				slog.Info("Cookie文件已存在，尝试删除后重新创建", "path", cookiePath)
				if removeErr := os.Remove(cookiePath); removeErr != nil {
					slog.Error("删除现有Cookie文件失败", "path", cookiePath, "error", removeErr)
				} else {
					// 再次尝试写入
					if retryErr := os.WriteFile(cookiePath, data, 0600); retryErr != nil {
						slog.Error("重试写入Cookie文件失败", "path", cookiePath, "error", retryErr)
						return errors.Wrap(retryErr, "重试写入Cookie文件失败")
					}
					slog.Info("重试写入Cookie文件成功", "path", cookiePath)
					return nil
				}
			}
			return errors.Wrap(writeErr, "手动写入Cookie文件失败")
		}
		slog.Info("手动写入Cookie文件成功", "path", cookiePath)
		return nil
	}

	slog.Info("Cookie文件保存成功", "path", cookiePath, "file_size", len(data))
	return nil
}

// ListFeeds 获取Feeds列表
func (s *XiaohongshuService) ListFeeds(ctx context.Context) (*FeedsListResponse, error) {
	b := browser.NewBrowser(configs.IsHeadless())
	defer b.Close()

	page := b.NewPage()
	defer page.Close()

	// 创建 Feeds 列表 action
	action := xiaohongshu.NewFeedsListAction(page)

	// 获取 Feeds 列表
	feeds, err := action.GetFeedsList(ctx)
	if err != nil {
		return nil, err
	}

	response := &FeedsListResponse{
		Feeds: feeds,
		Count: len(feeds),
	}

	return response, nil
}

func (s *XiaohongshuService) SearchFeeds(ctx context.Context, keyword string) (*FeedsListResponse, error) {
	b := browser.NewBrowser(configs.IsHeadless())
	defer b.Close()

	page := b.NewPage()
	defer page.Close()

	action := xiaohongshu.NewSearchAction(page)

	feeds, err := action.Search(ctx, keyword)
	if err != nil {
		return nil, err
	}

	response := &FeedsListResponse{
		Feeds: feeds,
		Count: len(feeds),
	}

	return response, nil
}
