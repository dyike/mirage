// Package privacy provides the policy displayed in the app and exported for the store.
package privacy

import _ "embed"

// Policy is shared by the offline app disclosure and the public policy page.
//
//go:embed policy.txt
var Policy string
