//go:build !linux

/*
 * SPDX-License-Identifier: AGPL-3.0-only
 * Copyright (c) 2022-2026, kaguyauniverse Organization <kaguya@v2raya.org>
 */

package control

import (
	"fmt"
	"net/netip"
)

func sendUDPv4RawInKaguyaNetns(_ []byte, from, to netip.AddrPort, _ uint32, _ []byte) error {
	return fmt.Errorf("raw IPv4 UDP fallback unsupported on this platform: from=%v to=%v", from, to)
}

func sendUDPv6RawInKaguyaNetns(_ []byte, from, to netip.AddrPort, _ uint32, _ []byte) error {
	return fmt.Errorf("raw IPv6 UDP fallback unsupported on this platform: from=%v to=%v", from, to)
}
