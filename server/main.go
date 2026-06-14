package main

import (
	"github.com/mattermost/mattermost-server/v6/plugin"
	pluginpkg "github.com/yountlabs/mattermost-socket-mode/server/plugin"
)

func main() {
	plugin.ClientMain(&pluginpkg.Plugin{})
}
