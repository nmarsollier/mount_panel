package proto

import "fmt"

// BootIDHex formats a decimal uint32 boot_id as the legacy 8-hex lowercase
// string. It is the lossless bijection that preserves the accessory boot_id
// external representation (and the SQLite TEXT columns) across the JSON→CSV
// migration (AUD02): the accessory JSON protocol reported boot_id as "%08lx".
func BootIDHex(bootID uint32) string {
	return fmt.Sprintf("%08x", bootID)
}
