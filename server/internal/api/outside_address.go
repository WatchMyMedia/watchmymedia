package api

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/settings"
)

// outsideAddressUpdate reads the outside address an admin typed: the origin
// it means, and whether that differs from the one kept. One that names no
// server is refused before anything else in the request is saved.
func outsideAddressUpdate(ctx context.Context, deps Deps, typed *string) (address string, changed bool, err error) {
	if typed == nil {
		return "", false, nil
	}
	if deps.Settings == nil {
		return "", false, huma.Error503ServiceUnavailable("settings are not available")
	}
	address, err = settings.ParseAddress(*typed)
	if err != nil {
		return "", false, huma.Error422UnprocessableEntity(err.Error())
	}
	return address, address != deps.Settings.OutsideAddress(ctx), nil
}

// saveOutsideAddress keeps the address for people away from home, or
// forgets it when it is empty. The log says who changed where the links
// people are sent go.
func saveOutsideAddress(ctx context.Context, deps Deps, address string) error {
	if err := deps.Settings.Set(ctx, settings.KeyOutsideAddress, address); err != nil {
		return err
	}
	u, _ := auth.UserFrom(ctx)
	ip, network := clientForLog(ctx)
	msg := "address for people away from home saved"
	if address == "" {
		msg = "address for people away from home removed"
	}
	deps.Log.InfoContext(ctx, msg, "address", address, "user", u.Name, "user_id", u.ID, "operation", "updateSettings", "ip", ip, "network", network)
	return nil
}
