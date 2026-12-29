//go:build linux && !android && amd64 && hppet_remote

package remote

// Keep the registration key separate from settings.json. This protects a
// settings backup, not a compromised desktop account or a full home backup.
func protect(data []byte, encrypt bool) ([]byte, error) {
	return protectFor(data, encrypt, []byte("hppet/remote/registration/v1"))
}
