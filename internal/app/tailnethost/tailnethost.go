package tailnethost

import (
	"asx/internal/app"
	"asx/internal/remote"
	"asx/internal/remote/tailnet"
	"asx/internal/store"
)

func New(dir, hostname string, r store.Reader, access *remote.Access) app.RemoteHost {
	return tailnet.New(dir, hostname, r, access)
}
