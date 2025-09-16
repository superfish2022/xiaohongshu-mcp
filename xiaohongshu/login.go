package xiaohongshu

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/pkg/errors"
)

type LoginAction struct {
	page *rod.Page
}

func NewLogin(page *rod.Page) *LoginAction {
	return &LoginAction{page: page}
}

func (a *LoginAction) CheckLoginStatus(ctx context.Context) (bool, error) {
	// 首先尝试通过cookie验证器验证登录状态
	isValid, err := a.ValidateCookie(ctx)
	if err == nil && isValid {
		return true, nil
	}

	// 如果cookie验证失败，回退到页面元素检查
	pp := a.page.Context(ctx)
	pp.MustNavigate("https://www.xiaohongshu.com/explore").MustWaitLoad()

	time.Sleep(1 * time.Second)

	exists, _, err := pp.Has(`.main-container .user .link-wrapper .channel`)
	if err != nil {
		// 检查是否为登录页面
		if isLoginPage(pp) {
			return false, nil
		}
		return false, errors.Wrap(err, "check login status failed")
	}

	if !exists {
		// 检查是否为登录页面
		if isLoginPage(pp) {
			return false, nil
		}
		return false, nil
	}

	return true, nil
}

// isLoginPage 检查当前页面是否为登录页面
func isLoginPage(page *rod.Page) bool {
	// 获取当前页面URL
	info, err := page.Info()
	if err != nil {
		slog.Error("获取页面信息失败", "error", err)
		return false
	}

	// 检查URL是否包含登录相关路径
	if strings.Contains(info.URL, "/login") {
		slog.Info("检测到未登录状态，需要重新登录", "url", info.URL)
		return true
	}

	// 检查URL是否包含401重定向
	if strings.Contains(info.URL, "redirectReason=401") ||
		strings.Contains(info.URL, "401") {
		slog.Info("检测到401重定向，需要重新登录", "url", info.URL)
		return true
	}

	// 检查页面元素是否存在登录相关元素
	exists, _, err := page.Has("#loginContainer")
	if err == nil && exists {
		slog.Info("检测到登录容器元素")
		return true
	}

	// 检查其他可能的登录元素
	loginElements := []string{
		".login-container",
		".login-wrap",
		".login-box",
		"form[action*='login']",
		"button.login",
		".qrcode-main", // 二维码登录
		".qrcode",      // 兼容另一种二维码选择器
	}

	for _, selector := range loginElements {
		exists, _, err := page.Has(selector)
		if err == nil && exists {
			slog.Info("检测到登录相关元素", "selector", selector)
			return true
		}
	}

	// 检查是否包含"请登录"文本
	element, err := page.Element("body")
	if err != nil {
		slog.Error("获取页面body元素失败", "error", err)
		return false
	}

	text, err := element.Text()
	if err == nil && (strings.Contains(text, "请登录") ||
		strings.Contains(text, "Please login") ||
		strings.Contains(text, "登录") ||
		strings.Contains(text, "Sign in")) {
		slog.Info("检测到请登录文本")
		return true
	}

	return false
}

// ValidateCookie 通过检查Cookie内容验证cookie是否有效，如果失败则回退到页面访问验证
func (a *LoginAction) ValidateCookie(ctx context.Context) (bool, error) {
	// 首先尝试使用CookieValidator进行快速验证，不访问页面
	cookieValidator := NewCookieValidator(a.page)
	isValid, err := cookieValidator.ValidateCookies(ctx)
	if err == nil {
		// 如果Cookie验证成功，直接返回结果
		if isValid {
			slog.Debug("通过Cookie内容验证，用户已登录")
			return true, nil
		}
		// 如果Cookie验证失败但无错误，说明Cookie无效
		slog.Debug("通过Cookie内容验证，用户未登录")
		return false, nil
	} else {
		// 如果Cookie验证出错，记录日志但继续回退到页面访问验证
		slog.Warn("Cookie验证出错，回退到页面访问验证", "error", err)
	}

	// 回退到原有的页面访问验证方式
	pp := a.page.Context(ctx)

	// 先尝试访问用户主页
	err = pp.Navigate("https://www.xiaohongshu.com/user/profile")
	if err != nil {
		// 如果导航失败，尝试导航到首页
		err = pp.Navigate("https://www.xiaohongshu.com/explore")
		if err != nil {
			return false, errors.Wrap(err, "导航到首页失败")
		}
	} else {
		pp.MustWaitLoad()
		time.Sleep(1 * time.Second)

		// 检查是否被重定向到登录页
		if isLoginPage(pp) {
			// 回退到首页检查
			err = pp.Navigate("https://www.xiaohongshu.com/explore")
			if err != nil {
				return false, errors.Wrap(err, "导航到首页失败")
			}
		}
	}

	pp.MustWaitLoad()
	time.Sleep(1 * time.Second)

	// 检查是否存在用户相关元素
	exists, _, err := pp.Has(`.main-container .user .link-wrapper .channel`)
	if err != nil {
		return false, errors.Wrap(err, "validate cookie failed")
	}

	return exists, nil
}

func (a *LoginAction) Login(ctx context.Context) error {
	println("开始执行登录流程...")

	pp := a.page.Context(ctx)

	// 导航到小红书首页，这会触发二维码弹窗
	pp.MustNavigate("https://www.xiaohongshu.com/explore").MustWaitLoad()
	println("已导航到小红书首页")

	// 等待一小段时间让页面完全加载
	time.Sleep(2 * time.Second)

	// 检查是否已经登录
	if exists, _, _ := pp.Has(".main-container .user .link-wrapper .channel"); exists {
		println("检测到已登录状态，直接返回")
		return nil
	}

	// 等待二维码元素出现，兼容不同的二维码选择器
	fmt.Println("正在查找二维码元素...")
	var qrElement *rod.Element
	var err error

	// 首先检查.qrcode-main元素是否存在
	fmt.Println("检查.qrcode-main元素是否存在...")
	exists, elem, err := pp.Has(".qrcode-main")
	if exists && err == nil {
		qrElement = elem
		fmt.Println("成功找到.qrcode-main元素")
	} else {
		fmt.Printf(".qrcode-main元素不存在或查找失败: %v\n", err)
		// 然后检查.qrcode元素是否存在
		fmt.Println("检查.qrcode元素是否存在...")
		exists, elem, err := pp.Has(".qrcode")
		if exists && err == nil {
			qrElement = elem
			fmt.Println("成功找到.qrcode元素")
		} else {
			fmt.Printf(".qrcode元素不存在或查找失败: %v\n", err)
			// 如果两种选择器都找不到，尝试点击登录按钮
			fmt.Println("尝试查找登录按钮...")
			loginBtn, btnErr := pp.Element(".login-btn")
			if btnErr == nil {
				fmt.Println("找到登录按钮，点击登录按钮...")
				loginBtn.MustClick()
				time.Sleep(1 * time.Second)
				// 重新尝试两种选择器
				fmt.Println("重新查找二维码元素...")
				exists, elem, err := pp.Has(".qrcode-main")
				if exists && err == nil {
					qrElement = elem
					fmt.Println("重新查找成功找到.qrcode-main元素")
				} else {
					fmt.Printf("重新查找.qrcode-main元素失败: %v\n", err)
					exists, elem, err := pp.Has(".qrcode")
					if exists && err == nil {
						qrElement = elem
						fmt.Println("重新查找成功找到.qrcode元素")
					} else {
						fmt.Printf("重新查找.qrcode元素失败: %v\n", err)
						println("点击登录按钮后仍未找到二维码元素")
						return errors.New("无法找到登录二维码")
					}
				}
			} else {
				fmt.Printf("未找到登录按钮: %v\n", btnErr)
				println("未找到登录按钮")
				return errors.New("无法找到登录元素")
			}
		}
	}

	if qrElement != nil {
		println("二维码已显示，请扫描登录")
	}

	// 等待扫码成功提示或者登录完成
	// 增加等待时间，并提供更友好的提示
	maxWait := 180 // 最大等待180秒（3分钟）

	// 添加初始日志，确认进入循环
	fmt.Println("开始等待扫码登录...")

	for i := 0; i < maxWait; i++ {
		// 每秒都打印一次等待状态
		fmt.Printf("等待扫码登录中... (已等待 %d 秒)\n", i)
		time.Sleep(30 * time.Second)
		// 每5秒检查一次Cookie状态（使用快速的Cookie内容验证，无需访问页面）
		if i%5 == 0 {
			fmt.Printf("正在循环检查Cookie状态... (已等待 %d 秒)\n", i)
			isValid, err := a.ValidateCookie(ctx)
			if err != nil {
				fmt.Printf("Cookie验证出错: %v\n", err)
			} else if isValid {
				println("检测到Cookie登录成功！")
				// 不直接返回，继续执行后续的Cookie保存流程
				break
			} else {
				println("Cookie验证失败，用户可能尚未扫码登录")
			}
		}

		// 检查是否已经登录成功
		fmt.Printf("检查登录状态... (已等待 %d 秒)\n", i)
		if exists, _, _ := pp.Has(".main-container .user .link-wrapper .channel"); exists {
			println("登录成功！")
			// 不直接返回，继续执行后续的Cookie保存流程
			break
		}

		// 添加额外的调试信息
		fmt.Printf("检查页面元素... (已等待 %d 秒)\n", i)

		// 检查是否仍然显示二维码页面，兼容不同的二维码选择器
		fmt.Printf("检查二维码元素... (已等待 %d 秒)\n", i)
		qrExistsMain, _, _ := pp.Has(".qrcode-main")
		qrExists, _, _ := pp.Has(".qrcode")
		if qrExistsMain || qrExists {
			fmt.Printf("二维码元素仍然存在... (已等待 %d 秒)\n", i)
			// 每10秒打印一次提示信息
			if i%10 == 0 {
				println(fmt.Sprintf("请扫描二维码登录小红书... (已等待 %d 秒)", i))
			}
			// 添加额外的登录成功检查 - 检查用户头像或其他登录标志
			if userExists, _, _ := pp.Has(".user-avatar,.user-name,.user-info"); userExists {
				println("检测到用户信息，登录可能已成功！")
				break
			}
		} else {
			println("二维码页面已消失，等待登录完成...")
			// 如果二维码页面消失但仍未登录成功，可能是其他问题
			// 再等待一小段时间看看是否能登录成功
			time.Sleep(3 * time.Second)
			if exists, _, _ := pp.Has(".main-container .user .link-wrapper .channel"); exists {
				println("登录成功！")
				// 不直接返回，继续执行后续的Cookie保存流程
				break
			}
			// 添加额外的登录成功检查
			if userExists, _, _ := pp.Has(".user-avatar,.user-name,.user-info"); userExists {
				println("检测到用户信息，登录已成功！")
				break
			}
			println("等待登录完成超时")
			break
		}

		// 		time.Sleep(30 * time.Second)
	}

	// 登录成功，返回nil
	println("登录流程完成，准备保存Cookie...")
	return nil
}
