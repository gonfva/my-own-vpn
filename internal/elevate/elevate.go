// Package elevate makes sure the app runs with the privileges it needs.
//
// On Windows, installing a WireGuard tunnel service (wireguard.exe
// /installtunnelservice) and reading tunnel statistics (wg.exe show) both
// require an elevated process. Rather than ship a manifest, the app checks at
// startup and, if needed, relaunches itself through a UAC prompt.
package elevate

import "errors"

// ErrDeclined is returned when the user declines the elevation prompt.
var ErrDeclined = errors.New("administrator rights were declined")

// requiredMessage explains to the user why elevation is needed.
const requiredMessage = "My Own VPN needs administrator rights to create the WireGuard tunnel.\n\n" +
	"Start it again and choose Yes when Windows asks for permission."
