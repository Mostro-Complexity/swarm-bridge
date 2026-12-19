//go:build embedlinux

package install

import _ "embed"

// Windows 版内嵌 Linux 版，安装时放进各个 WSL 发行版。
//
//go:embed payload/swarm-bridge-linux
var linuxPayload []byte
