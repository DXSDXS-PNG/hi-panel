// Package deploy 把安装 / 卸载脚本编译进二进制，便于控制台直接分发。
package deploy

import _ "embed"

//go:embed install.sh
var installScript []byte

//go:embed uninstall.sh
var uninstallScript []byte

// InstallScript 返回安装脚本内容。
func InstallScript() []byte { return installScript }

// UninstallScript 返回卸载脚本内容。
func UninstallScript() []byte { return uninstallScript }
