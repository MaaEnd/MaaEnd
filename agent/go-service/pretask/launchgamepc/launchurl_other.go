//go:build !windows

package launchgamepc

// openLaunchURLForRegion 在非 Windows 平台没有提权继承问题，各区服一律直接打开链接
func openLaunchURLForRegion(region, url string) error {
	return openLaunchURL(url)
}
