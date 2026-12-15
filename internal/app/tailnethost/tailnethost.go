package tailnethost

import (
	"asx/internal/app"
	"asx/internal/remote"
	"asx/internal/remote/tailnet"
)

func New(dir, name string, source remote.Source, access *remote.Access) app.RemoteHost {
	return tailnet.New(dir, name, source, access)
}
