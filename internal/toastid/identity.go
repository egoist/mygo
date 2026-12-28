// Package toastid shares Windows notification identities with the uninstaller.
package toastid

import (
	"crypto/sha256"
	"fmt"
)

// The shell uses the same app identity across upgrades and restarts.
func Identity(id string) (string, string) {
	sum := sha256.Sum256([]byte("MyGo.Toast." + id))
	return fmt.Sprintf("MyGo.%x", sum[:16]), fmt.Sprintf("%X-%X-%X-%X-%X", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}
