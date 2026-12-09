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

func setField(fields map[string]json.RawMessage, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	fields[key] = raw
	return nil
}

// writeObject 原子写回。indent 与对应模块自己的写法一致，模块下次写入时不会产生格式差异。
func writeObject(path string, fields map[string]json.RawMessage, indent bool) error {
	var content []byte
	var err error
	if indent {
		content, err = json.MarshalIndent(fields, "", "    ")
		content = append(content, '\n')
	} else {
		content, err = json.Marshal(fields)
	}
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(path, content, 0644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
