//go:build !linux

/*
 * SPDX-License-Identifier: AGPL-3.0-only
 * Copyright (c) 2022-2026, kaguyauniverse Organization <kaguya@v2raya.org>
 */

package netutils

import (
	"errors"
	"net"
)

func newMarkedDialer(uint32) (*net.Dialer, error) {
	return nil, errors.New("marked resolver requires Linux SO_MARK support")
}
