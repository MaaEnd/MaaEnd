// Package openurl 用系统默认程序打开链接，不依赖 PATH 查找外部命令。
package openurl

// Open 用系统默认的协议处理程序打开 url（网页链接或自定义协议链接）。
// 只负责发起打开，不等待目标程序退出。
func Open(url string) error {
	return open(url)
}
