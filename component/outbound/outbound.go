/*
 * SPDX-License-Identifier: AGPL-3.0-only
 * Copyright (c) 2022-2025, daeuniverse Organization <dae@v2raya.org>
 * Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>
 */

package outbound

import (
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/anytls"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/http"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/hysteria2"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/juicity"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/shadowsocks"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/shadowsocksr"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/socks"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/trojan"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/tuic"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/dialer/v2ray"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/anytls"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/hysteria2"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/juicity"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/shadowsocks"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/shadowsocks_2022"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/shadowsocks_stream"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/trojanc"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/tuic"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/vless"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/protocol/vmess"
	_ "github.com/LostAttractor/kaguya/pkg/outbound/transport/ws"
)
