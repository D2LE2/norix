package network

import (
	"fmt"
	"net/netip"
	"strings"
)

// maxAllowedAddresses keeps the rules of a node small.
const maxAllowedAddresses = 100

// CleanupNftables removes the table of older versions. Its rules never loaded: they had a syntax
// error (#645). Docker separates the projects of a node, and the agent limits the internet access.
const CleanupNftables = "table inet norix\ndelete table inet norix\n"

// ParseAllowedAddresses accepts IP addresses and CIDR ranges, and returns them in one form.
func ParseAllowedAddresses(items []string) ([]string, error) {
	result := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			address, addressErr := netip.ParseAddr(item)
			if addressErr != nil || address.Zone() != "" {
				return nil, fmt.Errorf("%q is not an IP address or a range", item)
			}
			address = address.Unmap()
			prefix = netip.PrefixFrom(address, address.BitLen())
		}
		text := prefix.Masked().String()
		if prefix.IsSingleIP() {
			text = prefix.Addr().String()
		}
		if !seen[text] {
			seen[text] = true
			result = append(result, text)
		}
	}
	if len(result) > maxAllowedAddresses {
		return nil, fmt.Errorf("an app can have up to %d addresses", maxAllowedAddresses)
	}
	return result, nil
}
