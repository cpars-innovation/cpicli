//go:build !unix

package graphfetch

import "os"

const openFlags = 0

// ownedByOther: no owner check where there is no Unix owner (the cache folder
// is in the user's profile).
func ownedByOther(os.FileInfo) bool { return false }
