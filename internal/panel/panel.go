// Package panel 是本地面板的页面。数据接口由中枢提供。
package panel

import _ "embed"

//go:embed panel.html
var Page []byte
