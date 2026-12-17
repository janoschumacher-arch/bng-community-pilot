package main

import (
	"bngpilot/pc-helper/internal/clientapp"
	"bngpilot/pc-helper/internal/portal"
)

// Community exposes only typed, allowlisted operations. Credentials and
// waiting leases never come from JavaScript. The two one-time code views
// are returned to the caller only and are not broadcast to other views.
func (b *Bridge) Community(request portal.CommunityRequest) clientapp.CommunityReply {
	return b.controller.Community(request)
}
