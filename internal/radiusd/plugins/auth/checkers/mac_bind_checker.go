package checkers

import (
	"context"

	"github.com/talkincode/toughradius/v9/internal/radiusd/errors"
	"github.com/talkincode/toughradius/v9/internal/radiusd/plugins/auth"
	vendorparsers "github.com/talkincode/toughradius/v9/internal/radiusd/plugins/vendorparsers"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"layeh.com/radius/rfc2865"
)

// MacBindChecker enforces MAC binding
type MacBindChecker struct{}

func (c *MacBindChecker) Name() string {
	return "mac_bind"
}

func (c *MacBindChecker) Order() int {
	return 20 // Execute after status and expiration checks
}

func (c *MacBindChecker) Check(ctx context.Context, authCtx *auth.AuthContext) error {
	user := authCtx.User

	// Get profile cache from metadata
	var profileCache interface{}
	if authCtx.Metadata != nil {
		profileCache = authCtx.Metadata["profile_cache"]
	}

	// A RADIUS MAC-auth request uses the normalized MAC as User-Name and
	// also carries Calling-Station-Id. Validate both identities even when the
	// subscriber's optional stored-MAC binding flag is disabled.
	vendorReq, ok := authCtx.VendorRequest.(*vendorparsers.VendorRequest)
	if !ok || vendorReq == nil {
		if authCtx.IsMacAuth {
			return errors.NewMacBindError()
		}
		return nil
	}
	if authCtx.IsMacAuth {
		if authCtx.Request == nil || authCtx.Request.Packet == nil {
			return errors.NewMacBindError()
		}
		usernameMAC := common.NormalizeMACAddress(rfc2865.UserName_GetString(authCtx.Request.Packet))
		requestMAC := common.NormalizeMACAddress(rfc2865.CallingStationID_GetString(authCtx.Request.Packet))
		if usernameMAC == "" || requestMAC == "" || usernameMAC != requestMAC {
			return errors.NewMacBindError()
		}
		vendorReq.MacAddr = requestMAC
	}

	// Enforce the account's configured MAC binding when enabled.
	if user.GetBindMac(profileCache) == 0 {
		return nil
	}
	if common.IsNotEmptyAndNA(user.MacAddr) {
		userMAC := common.NormalizeMACAddress(user.MacAddr)
		requestMAC := common.NormalizeMACAddress(vendorReq.MacAddr)
		if userMAC == "" || requestMAC == "" || userMAC != requestMAC {
			return errors.NewMacBindError()
		}
	}

	return nil
}
