package cookies

import (
	"log/slog"
	"os"
	"path/filepath"

	"github.com/pkg/errors"
)

type Cookier interface {
	LoadCookies() ([]byte, error)
	SaveCookies(data []byte) error
}

type localCookie struct {
	path string
}

func NewLoadCookie(path string) Cookier {
	if path == "" {
		panic("path is required")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		panic(err)
	}

	return &localCookie{
		path: path,
	}
}

// LoadCookies 从文件中加载 cookies。
func (c *localCookie) LoadCookies() ([]byte, error) {

	data, err := os.ReadFile(c.path)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read cookies from tmp file")
	}

	return data, nil
}

// SaveCookies 保存 cookies 到文件中。
func (c *localCookie) SaveCookies(data []byte) error {
	return os.WriteFile(c.path, data, 0600)
}

// GetCookiesFilePath 获取 cookies 文件路径。
func GetCookiesFilePath() string {
	// 使用用户数据目录而不是临时目录
	userProfile := os.Getenv("USERPROFILE")
	slog.Info("获取用户配置目录", "USERPROFILE", userProfile)

	if userProfile == "" {
		slog.Warn("USERPROFILE环境变量为空，使用临时目录")
		tmpDir := os.TempDir()
		tmpPath := filepath.Join(tmpDir, "cookies.json")
		slog.Info("使用临时目录", "path", tmpPath)
		return tmpPath
	}

	userDataDir := filepath.Join(userProfile, "xiaohongshu-mcp")
	slog.Info("尝试创建用户数据目录", "path", userDataDir)
	if err := os.MkdirAll(userDataDir, 0755); err != nil {
		slog.Error("创建用户数据目录失败，回退到临时目录", "path", userDataDir, "error", err)
		// 失败时回退到临时目录
		tmpDir := os.TempDir()
		tmpPath := filepath.Join(tmpDir, "cookies.json")
		slog.Info("使用临时目录", "path", tmpPath)
		return tmpPath
	}

	// 验证目录是否创建成功
	if _, err := os.Stat(userDataDir); os.IsNotExist(err) {
		slog.Warn("用户数据目录不存在，尝试再次创建", "path", userDataDir)
		if err := os.MkdirAll(userDataDir, 0755); err != nil {
			slog.Error("再次创建用户数据目录失败，回退到临时目录", "path", userDataDir, "error", err)
			tmpDir := os.TempDir()
			tmpPath := filepath.Join(tmpDir, "cookies.json")
			slog.Info("使用临时目录", "path", tmpPath)
			return tmpPath
		}
	}

	finalPath := filepath.Join(userDataDir, "cookies.json")
	slog.Info("使用用户数据目录", "path", finalPath)
	return finalPath
}
