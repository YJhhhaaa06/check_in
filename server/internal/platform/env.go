package platform

import (
	"bufio"
	"os"
	"strings"
)

// init 在包初始化阶段加载工作目录下的 .env，保证依赖 EnvOr 的包级变量也能读到。
func init() {
	LoadEnv(".env")
}

// LoadEnv 把 .env 中的 KEY=VALUE 写入进程环境；已存在的环境变量优先，不会被覆盖。
// 文件不存在时静默跳过，便于测试与纯环境变量部署。
func LoadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
}
