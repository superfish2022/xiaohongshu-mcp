package xiaohongshu

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/pkg/errors"
)

// PublishImageContent 发布图文内容
type PublishImageContent struct {
	Title      string
	Content    string
	ImagePaths []string
}

type PublishAction struct {
	page *rod.Page
}

const (
	urlOfPublic = `https://creator.xiaohongshu.com/publish/publish?source=official`
)

func NewPublishImageAction(page *rod.Page) (*PublishAction, error) {

	pp := page.Timeout(60 * time.Second)

	pp.MustNavigate(urlOfPublic)

	// 检查是否重定向到登录页面
	if isLoginPage(pp) {
		return nil, errors.New("未登录或登录已过期，请先登录")
	}

	pp.MustElement(`div.upload-content`).MustWaitVisible()
	slog.Info("wait for upload-content visible success")

	// 等待页面完全加载并稳定
	time.Sleep(2 * time.Second)

	// 使用多种选择器查找上传图文按钮（仅关注图文相关选择器）
	uploadSelectors := []string{
		"div.creator-tab",
		"button:contains('上传图文')",
		"[role='tab']:contains('上传图文')",
		".tab-item:contains('上传图文')",
		"a:contains('上传图文')",
		"div:contains('上传图文')",
		"*[role='tab']",
		".creator-tab-item",
		".tab-item",
		"div.creator-tab span.title:contains('上传图文')",
	}

	var clicked bool = false
	for selectorIndex, selector := range uploadSelectors {
		slog.Info("尝试使用选择器查找上传图文按钮", "selector", selector, "index", selectorIndex+1)

		// 等待元素出现并可交互
		elems, err := pp.Elements(selector)
		if err != nil {
			slog.Debug("选择器未找到元素", "selector", selector, "error", err)
			continue
		}

		slog.Info("找到元素数量", "selector", selector, "count", len(elems))
		for elemIndex, elem := range elems {
			slog.Info("检查第几个元素", "index", elemIndex+1)

			// 检查元素是否隐藏
			if isElementHidden(elem) {
				slog.Info("跳过隐藏元素", "selector", selector, "element", elemIndex+1)
				continue
			}

			// 检查元素文本
			text, _ := elem.Text()
			slog.Info("元素文本内容", "text", text)

			// 检查是否包含目标文本（仅关注图文相关文本）
			if strings.Contains(text, "上传图文") || strings.Contains(text, "图文") ||
				strings.Contains(text, "发布") || strings.Contains(text, "创作") {
				// 尝试多种点击方法
				if err := tryClickElement(elem); err == nil {
					clicked = true
					slog.Info("成功点击上传按钮", "selector", selector, "element", elemIndex+1, "text", text)
					break
				} else {
					slog.Error("点击失败", "error", err)
				}
			}

			if clicked {
				break
			}
		}

		if clicked {
			break
		}
	}

	if !clicked {
		slog.Error("未找到或无法点击上传图文按钮")
		return nil, errors.New("未找到或无法点击上传图文按钮")
	}

	// 等待页面响应点击操作
	time.Sleep(2 * time.Second)

	return &PublishAction{
		page: pp,
	}, nil
}

func (p *PublishAction) Publish(ctx context.Context, content PublishImageContent) error {
	if len(content.ImagePaths) == 0 {
		return errors.New("图片不能为空")
	}

	page := p.page.Context(ctx)

	if err := uploadImages(page, content.ImagePaths); err != nil {
		return errors.Wrap(err, "小红书上传图片失败")
	}

	if err := submitPublish(page, content.Title, content.Content); err != nil {
		return errors.Wrap(err, "小红书发布失败")
	}

	return nil
}

func uploadImages(page *rod.Page, imagesPaths []string) error {
	pp := page.Timeout(30 * time.Second)

	// 等待上传输入框出现
	uploadInput := pp.MustElement(".upload-input")

	// 上传多个文件
	uploadInput.MustSetFiles(imagesPaths...)

	// 等待上传完成
	time.Sleep(3 * time.Second)

	return nil
}

func submitPublish(page *rod.Page, title, content string) error {

	titleElem := page.MustElement("div.d-input input")
	titleElem.MustInput(title)

	time.Sleep(1 * time.Second)

	if contentElem, ok := getContentElement(page); ok {
		contentElem.MustInput(content)
	} else {
		return errors.New("没有找到内容输入框")
	}

	time.Sleep(1 * time.Second)

	submitButton := page.MustElement("div.submit div.d-button-content")
	submitButton.MustClick()

	time.Sleep(3 * time.Second)

	return nil
}

// 查找内容输入框 - 使用Race方法处理两种样式
func getContentElement(page *rod.Page) (*rod.Element, bool) {
	var foundElement *rod.Element
	var found bool

	page.Race().
		Element("div.ql-editor").MustHandle(func(e *rod.Element) {
		foundElement = e
		found = true
	}).
		ElementFunc(func(page *rod.Page) (*rod.Element, error) {
			return findTextboxByPlaceholder(page)
		}).MustHandle(func(e *rod.Element) {
		foundElement = e
		found = true
	}).
		MustDo()

	if found {
		return foundElement, true
	}

	slog.Warn("no content element found by any method")
	return nil, false
}

func findTextboxByPlaceholder(page *rod.Page) (*rod.Element, error) {
	elements := page.MustElements("p")
	if elements == nil {
		return nil, errors.New("no p elements found")
	}

	// 查找包含指定placeholder的元素
	placeholderElem := findPlaceholderElement(elements, "输入正文描述")
	if placeholderElem == nil {
		return nil, errors.New("no placeholder element found")
	}

	// 向上查找textbox父元素
	textboxElem := findTextboxParent(placeholderElem)
	if textboxElem == nil {
		return nil, errors.New("no textbox parent found")
	}

	return textboxElem, nil
}

func findPlaceholderElement(elements []*rod.Element, searchText string) *rod.Element {
	for _, elem := range elements {
		placeholder, err := elem.Attribute("data-placeholder")
		if err != nil || placeholder == nil {
			continue
		}

		if strings.Contains(*placeholder, searchText) {
			return elem
		}
	}
	return nil
}

func findTextboxParent(elem *rod.Element) *rod.Element {
	currentElem := elem
	for i := 0; i < 5; i++ {
		parent, err := currentElem.Parent()
		if err != nil {
			break
		}

		role, err := parent.Attribute("role")
		if err != nil || role == nil {
			currentElem = parent
			continue
		}

		if *role == "textbox" {
			return parent
		}

		currentElem = parent
	}
	return nil
}

// isElementHidden 检查元素是否隐藏（通过CSS样式判断）
func isElementHidden(element *rod.Element) bool {
	// 获取元素的CSS样式
	style, err := element.Eval(`() => {
		const styles = window.getComputedStyle(this);
		return {
			display: styles.display,
			visibility: styles.visibility,
			position: styles.position,
			left: styles.left,
			top: styles.top,
			opacity: styles.opacity
		};
	}`)

	if err != nil {
		slog.Debug("获取元素样式失败", "error", err)
		return false
	}

	// 检查常见的隐藏样式
	if style.Value.Get("display").String() == "none" {
		return true
	}

	if style.Value.Get("visibility").String() == "hidden" {
		return true
	}

	// 检查是否通过绝对定位隐藏（如left: -9999px）
	if style.Value.Get("position").String() == "absolute" {
		left := style.Value.Get("left").String()
		top := style.Value.Get("top").String()

		// 检查是否在屏幕外
		if strings.Contains(left, "-9999") || strings.Contains(top, "-9999") {
			return true
		}
	}

	// 检查透明度
	if style.Value.Get("opacity").String() == "0" {
		return true
	}

	return false
}

// tryClickElement 尝试多种方法点击元素
func tryClickElement(elem *rod.Element) error {
	// 方法1: 直接点击
	if err := elem.Click(proto.InputMouseButtonLeft, 1); err == nil {
		return nil
	}

	// 方法2: 滚动到元素后点击
	if err := elem.ScrollIntoView(); err == nil {
		time.Sleep(500 * time.Millisecond)
		if err := elem.Click(proto.InputMouseButtonLeft, 1); err == nil {
			return nil
		}
	}

	// 方法3: 使用JavaScript点击
	if _, err := elem.Eval("() => { this.click(); return true; }"); err == nil {
		time.Sleep(500 * time.Millisecond)
		return nil
	}

	// 方法4: 模拟鼠标事件
	if err := elem.Hover(); err == nil {
		time.Sleep(200 * time.Millisecond)
		if err := elem.Click(proto.InputMouseButtonLeft, 1); err == nil {
			return nil
		}
	}

	return errors.New("所有点击方法都失败")
}
