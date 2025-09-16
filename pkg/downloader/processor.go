package downloader

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/h2non/filetype"
	"github.com/xpzouying/xiaohongshu-mcp/configs"
)

// ImageProcessor 图片处理器
type ImageProcessor struct {
	downloader *ImageDownloader
}

// NewImageProcessor 创建图片处理器
func NewImageProcessor() *ImageProcessor {
	return &ImageProcessor{
		downloader: NewImageDownloader(configs.GetImagesPath()),
	}
}

// ProcessImages 处理图片列表，返回本地文件路径
// 支持两种输入格式：
// 1. URL格式 (http/https开头) - 自动下载到本地
// 2. 本地文件路径 - 直接使用
func (p *ImageProcessor) ProcessImages(images []string) ([]string, error) {
	var localPaths []string
	var urlsToDownload []string
	var errorMessages []string

	// 分离URL和本地路径
	for _, image := range images {
		if IsImageURL(image) {
			urlsToDownload = append(urlsToDownload, image)
		} else {
			// 验证本地文件是否存在
			if _, err := os.Stat(image); err != nil {
				errorMessages = append(errorMessages, fmt.Sprintf("文件不存在: %s", image))
				continue
			}
			// 验证是否为图片文件
			if !isImageFile(image) {
				errorMessages = append(errorMessages, fmt.Sprintf("不是有效的图片文件: %s", image))
				continue
			}
			// 本地路径直接添加
			localPaths = append(localPaths, image)
		}
	}

	// 批量下载URL图片
	if len(urlsToDownload) > 0 {
		downloadedPaths, err := p.downloader.DownloadImages(urlsToDownload)
		if err != nil {
			errorMessages = append(errorMessages, fmt.Sprintf("下载图片失败: %v", err))
		} else {
			localPaths = append(localPaths, downloadedPaths...)
		}
	}

	if len(localPaths) == 0 {
		if len(errorMessages) > 0 {
			return nil, fmt.Errorf("所有图片文件处理失败: %v", errorMessages)
		}
		return nil, fmt.Errorf("no valid images found")
	}

	// 如果有部分文件处理失败，记录警告但继续处理
	if len(errorMessages) > 0 {
		fmt.Printf("警告: 部分文件处理失败: %v\n", errorMessages)
	}

	return localPaths, nil
}

// isImageFile 检查文件是否为有效的图片文件
func isImageFile(filePath string) bool {
	// 检查文件扩展名
	ext := strings.ToLower(filepath.Ext(filePath))
	imageExts := []string{".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp"}
	isImageExt := false
	for _, allowedExt := range imageExts {
		if ext == allowedExt {
			isImageExt = true
			break
		}
	}
	if !isImageExt {
		return false
	}

	// 检查文件内容
	data, err := os.ReadFile(filePath)
	if err != nil {
		return false
	}

	return filetype.IsImage(data)
}
