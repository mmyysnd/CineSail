package app

import "github.com/mmyysnd/CineSail/internal/plugin"

// Version 是程序版本，构建时通过 -ldflags 注入（见 scripts/build.sh）。
// 直接 `go build` 或 `go run` 得到的是开发版本。
var Version = "0.0.0-dev"

// PluginAPIVersion 是插件接口版本，独立于程序版本，规则见 docs/plugin-spec.md。
const PluginAPIVersion = plugin.APIVersion
