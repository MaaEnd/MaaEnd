package legacyaccount

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
)

// readObject 读取 JSON 对象原文。文件不存在、为空或不是对象时返回 nil：
// 这样的文件对应模块自己也读不了，没有可迁移的数据。
func readObject(path string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var fields map[string]json.RawMessage
	if len(data) == 0 || json.Unmarshal(data, &fields) != nil {
		return nil, nil
	}
	return fields, nil
}

// readObjectArray 读取 fields[key] 中的对象数组；不存在或格式不对时返回 nil。
func readObjectArray(fields map[string]json.RawMessage, key string) []map[string]json.RawMessage {
	var items []map[string]json.RawMessage
	if raw, ok := fields[key]; ok && json.Unmarshal(raw, &items) != nil {
		return nil
	}
	return items
}

func stringField(fields map[string]json.RawMessage, key string) string {
	var value string
	if raw, ok := fields[key]; ok {
		_ = json.Unmarshal(raw, &value)
	}
	return value
}

// setField 写入的是字符串或刚解析出来的 JSON，序列化不会失败。
func setField(fields map[string]json.RawMessage, key string, value any) {
	fields[key], _ = json.Marshal(value)
}

// writeObject 原子写回；格式与模块自己的写法不同也不影响读取，模块下次写入时会整份重写。
func writeObject(path string, fields map[string]json.RawMessage) error {
	content, err := json.MarshalIndent(fields, "", "    ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(path, append(content, '\n'), 0644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
