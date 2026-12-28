//go:build !linux || android

package ziplineimport

// Register 在 Windows、macOS 和 Android 留空，ZiplineImport 由 cpp-algo 注册。
func Register() {}
