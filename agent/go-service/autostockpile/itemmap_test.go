package autostockpile

import (
	"os"
	"path/filepath"
	"testing"
)

// ASCII 资源名在 macOS 打包和安装复制时不会因 Unicode 规范化而失效。
func TestItemMapTemplatePathsAreASCIIAndExist(t *testing.T) {
	itemMap, err := loadItemMap("zh_cn")
	if err != nil {
		t.Fatalf("loadItemMap: %v", err)
	}

	for name, id := range itemMap.NameToID {
		template := buildTemplatePath(id)
		for _, char := range template {
			if char > 127 {
				t.Errorf("%s maps to non-ASCII template path %q", name, template)
				break
			}
		}

		path := filepath.Join("..", "..", "..", "assets", "resource", "image", filepath.FromSlash(template))
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s mapped template %q is unavailable: %v", name, path, err)
		}
	}
}
