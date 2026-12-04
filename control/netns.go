/*
*  SPDX-License-Identifier: AGPL-3.0-only
*  Copyright (c) 2022-2025, daeuniverse Organization <dae@v2raya.org>
*  Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>
 */

package control

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/LostAttractor/kaguya/common/consts"
	log "github.com/sirupsen/logrus"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
)

const (
	NsName       = "kaguyans"
	hostLinkName = "kaguya0"
	peerLinkName = "kaguya0peer"
)

var (
	kaguyaNetns *KaguyaNetns
	once     sync.Once
)

type KaguyaNetns struct {
	setupDone atomic.Bool
	mu        sync.RWMutex
	closed    bool
	borrowed  atomic.Bool

	kaguya0, kaguya0peer netlink.Link
	hostNs, kaguyaNs  netns.NsHandle
	id             int32
}

func InitKaguyaNetns() {
	once.Do(func() {
		kaguyaNetns = &KaguyaNetns{hostNs: netns.None(), kaguyaNs: netns.None()}
	})
}

func GetKaguyaNetns() *KaguyaNetns {
	return kaguyaNetns
}

func (ns *KaguyaNetns) Kaguya0() netlink.Link {
	return ns.kaguya0
}

func (ns *KaguyaNetns) Kaguya0Peer() netlink.Link {
	return ns.kaguya0peer
}

// ID is relative to the host namespace where ingress classifiers run.
func (ns *KaguyaNetns) ID() int32 { return ns.id }

func (ns *KaguyaNetns) Setup() (err error) {
	if ns.setupDone.Load() {
		return
	}

	ns.mu.Lock()
	defer ns.mu.Unlock()
	if ns.closed {
		return net.ErrClosed
	}
	if ns.setupDone.Load() {
		return
	}
	if err = ns.setup(); err != nil {
		return errors.Join(err, ns.closeHandles())
	}
	ns.setupDone.Store(true)
	log.WithField("link_type", ns.kaguya0.Type()).Info("Kaguya network namespace ready")
	return nil
}

func (ns *KaguyaNetns) Close() (err error) {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if ns.closed {
		return nil
	}
	ns.closed = true
	ready := ns.setupDone.Swap(false)
	if ns.kaguya0 != nil && !ns.borrowed.Load() {
		if nsErr := DeleteNamedNetns(NsName); nsErr != nil && !errors.Is(nsErr, os.ErrNotExist) {
			err = errors.Join(err, nsErr)
		}
		if linkErr := DeleteLink(hostLinkName); linkErr != nil && !onlyLinkDisappearanceErrors(linkErr) {
			err = errors.Join(err, linkErr)
		}
	}
	if ready {
		err = errors.Join(err, ns.closeHandles())
	}
	return err
}

// BorrowKaguyaNetns opens the predecessor's namespace without creating, deleting,
// or reconfiguring its network objects. Ownership changes only after successful startup.
func BorrowKaguyaNetns(hostFD, kaguyaFD int, hostIndex, peerIndex int) error {
	InitKaguyaNetns()
	return GetKaguyaNetns().borrow(hostFD, kaguyaFD, hostIndex, peerIndex)
}

func (ns *KaguyaNetns) borrow(hostFD, kaguyaFD int, hostIndex, peerIndex int) error {
	host, err := unix.FcntlInt(uintptr(hostFD), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return err
	}
	peer, err := unix.FcntlInt(uintptr(kaguyaFD), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		_ = unix.Close(host)
		return err
	}
	ns.hostNs, ns.kaguyaNs, ns.id = netns.NsHandle(host), netns.NsHandle(peer), 0
	ns.borrowed.Store(true)
	named, err := netns.GetFromName(NsName)
	if err != nil {
		return errors.Join(err, ns.closeHandles())
	}
	same := named.Equal(ns.kaguyaNs)
	_ = named.Close()
	if !same {
		return errors.Join(errors.New("kaguyans changed during handoff"), ns.closeHandles())
	}
	// Query host link index and peer nsid relative to the borrowed host namespace.
	if err := func() error {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		original, err := netns.Get()
		if err != nil {
			return err
		}
		defer original.Close()
		if !original.Equal(ns.hostNs) {
			if err := netns.Set(ns.hostNs); err != nil {
				return err
			}
			defer func() { _ = netns.Set(original) }()
		}
		ns.kaguya0, err = netlink.LinkByName(hostLinkName)
		if err != nil {
			return err
		}
		if ns.kaguya0.Attrs().Index != hostIndex {
			return errors.New("kaguya0 changed during handoff")
		}
		return ns.setupNetnsID()
	}(); err != nil {
		return errors.Join(err, ns.closeHandles())
	}
	ns.setupDone.Store(true)
	_, err = ns.With(func() (bool, error) {
		var err error
		ns.kaguya0peer, err = netlink.LinkByName(peerLinkName)
		if err != nil {
			return false, err
		}
		if ns.kaguya0peer.Attrs().Index != peerIndex {
			return false, errors.New("kaguya0peer changed during handoff")
		}
		return true, nil
	})
	if err != nil {
		ns.setupDone.Store(false)
		return errors.Join(err, ns.closeHandles())
	}
	return nil
}

func (ns *KaguyaNetns) SetOwnership(owned bool) {
	ns.borrowed.Store(!owned)
}

func (ns *KaguyaNetns) NamespaceFDs() (int, int) { return int(ns.hostNs), int(ns.kaguyaNs) }

// Rebuild this process's watchdogs and verify shared host sysctls without
// reconfiguring namespace links, addresses, or routes.
func (ns *KaguyaNetns) inheritSysctls() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	original, err := netns.Get()
	if err != nil {
		return err
	}
	defer original.Close()
	defer netns.Set(original)
	if err := netns.Set(ns.hostNs); err != nil {
		return err
	}
	return ns.setupSysctl()
}

func (ns *KaguyaNetns) closeHandles() error {
	var err error
	for _, handle := range []*netns.NsHandle{&ns.kaguyaNs, &ns.hostNs} {
		if handle.IsOpen() {
			err = errors.Join(err, handle.Close())
		}
	}
	return err
}

func (ns *KaguyaNetns) With[T any](f func() (T, error)) (value T, err error) {
	if err = ns.Setup(); err != nil {
		return value, fmt.Errorf("failed to setup kaguya netns: %w", err)
	}
	// Close waits until callbacks have restored their original namespace.
	ns.mu.RLock()
	defer ns.mu.RUnlock()
	if ns.closed {
		return value, net.ErrClosed
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	original, err := netns.Get()
	if err != nil {
		return value, fmt.Errorf("failed to get current netns: %w", err)
	}
	defer original.Close()
	if err = netns.Set(ns.kaguyaNs); err != nil {
		return value, fmt.Errorf("failed to switch to kaguyans: %w", err)
	}
	defer func() { _ = netns.Set(original) }()

	if value, err = f(); err != nil {
		var zero T
		return zero, fmt.Errorf("failed to run func in kaguya netns: %w", err)
	}
	return value, nil
}

func (ns *KaguyaNetns) setup() (err error) {
	log.Debug("Setting up kaguya network namespace")
	ns.hostNs, ns.kaguyaNs = netns.None(), netns.None()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if ns.hostNs, err = netns.Get(); err != nil {
		return fmt.Errorf("failed to get host netns: %v", err)
	}
	defer netns.Set(ns.hostNs)

	for _, setup := range []func() error{
		ns.setupLinkPair,
		ns.setupNetns,
		ns.setupNetnsID,
		ns.setupSysctl,
		ns.setupIPv4Datapath,
		ns.setupIPv6Datapath,
		ns.setupRoutingPolicy,
	} {
		if err = setup(); err != nil {
			return err
		}
	}
	return nil
}

func (ns *KaguyaNetns) setupRoutingPolicy() (err error) {
	if err = netns.Set(ns.kaguyaNs); err != nil {
		return fmt.Errorf("failed to switch to kaguyans: %v", err)
	}
	defer netns.Set(ns.hostNs)

	/// Insert ip rule / ip route.
	var table = 2023

	/** ip table
	ip route add local default dev lo table 2023
	ip -6 route add local default dev lo table 2023
	*/
	routes := []netlink.Route{{
		Scope:     unix.RT_SCOPE_HOST,
		LinkIndex: consts.LoopbackIfIndex,
		Dst: &net.IPNet{
			IP:   []byte{0, 0, 0, 0},
			Mask: net.CIDRMask(0, 32),
		},
		Table: table,
		Type:  unix.RTN_LOCAL,
	}, {
		Scope:     unix.RT_SCOPE_HOST,
		LinkIndex: consts.LoopbackIfIndex,
		Dst: &net.IPNet{
			IP:   []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
			Mask: net.CIDRMask(0, 128),
		},
		Table: table,
		Type:  unix.RTN_LOCAL,
	}}
	for _, route := range routes {
		if err = netlink.RouteAdd(&route); err != nil {
			if len(route.Dst.IP) == net.IPv6len {
				// ipv6
				log.WithError(err).Warn("IPv6 interception route unavailable; check kernel IPv6 support")
				continue
			}
			return fmt.Errorf("IpRouteAdd: %w", err)
		}
	}

	/** ip rule
	ip rule add fwmark 0x8000000/0x8000000 table 2023
	ip -6 rule add fwmark 0x8000000/0x8000000 table 2023
	*/
	rules := []netlink.Rule{{
		SuppressIfgroup:   -1,
		SuppressPrefixlen: -1,
		Priority:          -1,
		Goto:              -1,
		Flow:              -1,
		Family:            unix.AF_INET,
		Table:             table,
		Mark:              consts.TproxyMark,
		Mask:              new(consts.TproxyMark),
	}, {
		SuppressIfgroup:   -1,
		SuppressPrefixlen: -1,
		Priority:          -1,
		Goto:              -1,
		Flow:              -1,
		Family:            unix.AF_INET6,
		Table:             table,
		Mark:              consts.TproxyMark,
		Mask:              new(consts.TproxyMark),
	}}

	for _, rule := range rules {
		if err = netlink.RuleAdd(&rule); err != nil {
			if rule.Family == unix.AF_INET6 {
				// ipv6
				log.WithError(err).Warn("IPv6 interception rule unavailable; check kernel IPv6 policy routing support (CONFIG_IPV6_MULTIPLE_TABLES)")
				continue
			}
			return fmt.Errorf("IpRuleAdd: %w", err)
		}
	}
	return nil
}

func newNetkitPair(name, peerName string) *netlink.Netkit {
	attrs := netlink.NewLinkAttrs()
	attrs.Name = name
	peerAttrs := netlink.NewLinkAttrs()
	peerAttrs.Name = peerName

	link := &netlink.Netkit{
		LinkAttrs:  attrs,
		Mode:       netlink.NETKIT_MODE_L2,
		Policy:     netlink.NETKIT_POLICY_FORWARD,
		PeerPolicy: netlink.NETKIT_POLICY_FORWARD,
		Scrub:      netlink.NETKIT_SCRUB_DEFAULT,
		PeerScrub:  netlink.NETKIT_SCRUB_DEFAULT,
	}
	link.SetPeerAttrs(&peerAttrs)
	return link
}

// Prefer native Netkit hooks; a kernel without the device uses veth with TCX.
// Permission, resource and name-conflict errors must retain their real cause.
func createKaguyaLinkPair(name, peerName string, add func(netlink.Link) error) error {
	device := newNetkitPair(name, peerName)
	netkitErr := add(device)
	if netkitErr == nil {
		return nil
	}
	if !errors.Is(netkitErr, unix.EOPNOTSUPP) && !errors.Is(netkitErr, unix.ENODEV) {
		return fmt.Errorf("create Netkit pair: %w", netkitErr)
	}
	veth := &netlink.Veth{Name: name, TxQLen: 1000, PeerName: peerName}
	if err := add(veth); err != nil {
		return errors.Join(
			fmt.Errorf("create Netkit pair (CONFIG_NETKIT): %w", netkitErr),
			fmt.Errorf("create veth pair (CONFIG_VETH): %w", err),
		)
	}
	log.WithError(netkitErr).Info("Netkit unavailable; using veth with TCX")
	return nil
}

func (ns *KaguyaNetns) setupLinkPair() (err error) {
	DeleteLink(hostLinkName)
	if err = createKaguyaLinkPair(hostLinkName, peerLinkName, netlink.LinkAdd); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			DeleteLink(hostLinkName)
		}
	}()

	if ns.kaguya0, err = netlink.LinkByName(hostLinkName); err != nil {
		return fmt.Errorf("failed to get link kaguya0: %w", err)
	}
	if ns.kaguya0peer, err = netlink.LinkByName(peerLinkName); err != nil {
		return fmt.Errorf("failed to get link kaguya0peer: %w", err)
	}
	if err = netlink.LinkSetUp(ns.kaguya0); err != nil {
		return fmt.Errorf("failed to set link kaguya0 up: %w", err)
	}
	return nil
}

func (ns *KaguyaNetns) setupNetns() (err error) {
	// ip netns a kaguyans
	// A leftover entry would only surface as "file exists" from NewNamed.
	if staleErr := DeleteNamedNetns(NsName); staleErr != nil && !errors.Is(staleErr, os.ErrNotExist) {
		return fmt.Errorf("failed to remove stale netns %v: %w", NsName, staleErr)
	}
	ns.kaguyaNs, err = netns.NewNamed(NsName)
	if err != nil {
		return fmt.Errorf("failed to create netns: %v", err)
	}
	// NewNamed() will switch to the new netns, switch back to host netns
	if err = netns.Set(ns.hostNs); err != nil {
		return fmt.Errorf("failed to switch to host netns: %v", err)
	}
	// ip l s kaguya0peer netns kaguyans
	if err = netlink.LinkSetNsFd(ns.kaguya0peer, int(ns.kaguyaNs)); err != nil {
		return fmt.Errorf("failed to move kaguya0peer to kaguyans: %v", err)
	}

	if err = netns.Set(ns.kaguyaNs); err != nil {
		return fmt.Errorf("failed to switch to kaguyans: %v", err)
	}
	defer netns.Set(ns.hostNs)
	// (ip net e kaguyans) ip l s kaguya0peer up
	if err = netlink.LinkSetUp(ns.kaguya0peer); err != nil {
		return fmt.Errorf("failed to set link kaguya0peer up: %v", err)
	}
	// re-fetch kaguya0peer to make sure we have the latest mac address
	if ns.kaguya0peer, err = netlink.LinkByName(peerLinkName); err != nil {
		return fmt.Errorf("failed to get link kaguya0peer: %v", err)
	}
	lo, err := netlink.LinkByName("lo")
	if err != nil {
		return fmt.Errorf("failed to get link lo: %v", err)
	}
	// (ip net e kaguyans) ip l s lo up
	if err = netlink.LinkSetUp(lo); err != nil {
		return fmt.Errorf("failed to set link lo up: %v", err)
	}
	return
}

func (ns *KaguyaNetns) setupNetnsID() error {
	id, err := netlink.GetNetNsIdByFd(int(ns.kaguyaNs))
	if err != nil {
		return fmt.Errorf("get kaguya netns ID: %w", err)
	}
	if id < 0 {
		if err := netlink.SetNetNsIdByFd(int(ns.kaguyaNs), -1); err != nil && !errors.Is(err, unix.EEXIST) {
			return fmt.Errorf("assign kaguya netns ID: %w", err)
		}
		id, err = netlink.GetNetNsIdByFd(int(ns.kaguyaNs))
		if err != nil {
			return fmt.Errorf("get assigned kaguya netns ID: %w", err)
		}
	}
	if id < 0 {
		return errors.New("kaguya netns ID was not assigned")
	}
	ns.id = int32(id)
	return nil
}

func (ns *KaguyaNetns) setupSysctl() (err error) {
	// Raw IPv4 DNS replies re-enter the host through kaguya0 with a remote source.
	// Include its socket mark in loose reverse-path validation without
	// weakening filtering on unrelated host interfaces.
	for _, setting := range rawUDPHostSysctlSettings() {
		if err = sysctl.Keyf(setting.key).Set(setting.value, true); err != nil {
			return fmt.Errorf("failed to set %s: %v", setting.name, err)
		}
	}

	// sysctl net.ipv6.conf.kaguya0.disable_ipv6=0
	if err = sysctl.Keyf("net.ipv6.conf.%s.disable_ipv6", hostLinkName).Set("0", true); err != nil {
		return fmt.Errorf("failed to set disable_ipv6 for kaguya0: %v", err)
	}
	// sysctl net.ipv6.conf.kaguya0.forwarding=1
	if err = sysctl.Keyf("net.ipv6.conf.%s.forwarding", hostLinkName).Set("1", true); err != nil {
		return fmt.Errorf("failed to set forwarding for kaguya0: %v", err)
	}

	if err = netns.Set(ns.kaguyaNs); err != nil {
		return fmt.Errorf("failed to switch to kaguyans: %v", err)
	}
	defer netns.Set(ns.hostNs)

	// Reverse-path filtering in kaguyans can reject locally generated proxied IPv4
	// traffic before the TProxy socket receives it. Linux uses the stricter of
	// conf/all and conf/<interface>, so both values must be disabled here.
	if err = sysctl.Keyf("net.ipv4.conf.all.rp_filter").Set("0", false); err != nil {
		return fmt.Errorf("failed to set rp_filter for all in kaguyans: %v", err)
	}
	if err = sysctl.Keyf("net.ipv4.conf.%s.rp_filter", peerLinkName).Set("0", false); err != nil {
		return fmt.Errorf("failed to set rp_filter for kaguya0peer: %v", err)
	}

	// (ip net e kaguyans) sysctl net.ipv4.conf.kaguya0peer.accept_local=1
	// This is to prevent kernel from dropping skb due to "martian source" check: https://elixir.bootlin.com/linux/v6.6/source/net/ipv4/fib_frontend.c#L381
	if err = sysctl.Keyf("net.ipv4.conf.%s.accept_local", peerLinkName).Set("1", false); err != nil {
		return fmt.Errorf("failed to set accept_local for kaguya0peer: %v", err)
	}
	return
}

type netnsSysctlSetting struct {
	key, value, name string
}

func rawUDPHostSysctlSettings() []netnsSysctlSetting {
	return []netnsSysctlSetting{
		{fmt.Sprintf("net.ipv4.conf.%s.rp_filter", hostLinkName), "2", "rp_filter for kaguya0"},
		{fmt.Sprintf("net.ipv4.conf.%s.src_valid_mark", hostLinkName), "1", "src_valid_mark for kaguya0"},
		{fmt.Sprintf("net.ipv4.conf.%s.accept_local", hostLinkName), "1", "accept_local for kaguya0"},
	}
}

func (ns *KaguyaNetns) setupIPv4Datapath() (err error) {
	if err = netns.Set(ns.kaguyaNs); err != nil {
		return fmt.Errorf("failed to switch to kaguyans: %v", err)
	}
	defer netns.Set(ns.hostNs)

	// (ip net e kaguyans) ip a a 169.254.0.11 dev kaguya0peer
	// Although transparent UDP socket doesn't use this IP, it's still needed to make proper L3 header
	ip, ipNet, err := net.ParseCIDR("169.254.0.11/32")
	ipNet.IP = ip
	if err != nil {
		return fmt.Errorf("failed to parse ip 169.254.0.11: %v", err)
	}
	if err = netlink.AddrAdd(ns.kaguya0peer, &netlink.Addr{IPNet: ipNet}); err != nil {
		return fmt.Errorf("failed to add v4 addr to kaguya0peer: %v", err)
	}
	// (ip net e kaguyans) ip r a 169.254.0.1 dev kaguya0peer
	// 169.254.0.1 is the link-local address used for ARP caching
	if err = netlink.RouteAdd(&netlink.Route{
		LinkIndex: ns.kaguya0peer.Attrs().Index,
		Dst:       &net.IPNet{IP: net.ParseIP("169.254.0.1"), Mask: net.CIDRMask(32, 32)},
		Gw:        nil,
		Scope:     netlink.SCOPE_LINK,
	}); err != nil {
		return fmt.Errorf("failed to add v4 route1 to kaguya0peer: %v", err)
	}
	// (ip net e kaguyans) ip r a default via 169.254.0.1 dev kaguya0peer
	if err = netlink.RouteAdd(&netlink.Route{
		LinkIndex: ns.kaguya0peer.Attrs().Index,
		Dst:       &net.IPNet{IP: net.IPv4(0, 0, 0, 0), Mask: net.CIDRMask(0, 32)},
		Gw:        net.ParseIP("169.254.0.1"),
	}); err != nil {
		return fmt.Errorf("failed to add v4 route2 to kaguya0peer: %v", err)
	}
	// (ip net e kaguyans) ip n r 169.254.0.1 dev kaguya0peer lladdr $mac_kaguya0 nud permanent
	if err = netlink.NeighSet(&netlink.Neigh{
		IP:           net.ParseIP("169.254.0.1"),
		HardwareAddr: ns.kaguya0.Attrs().HardwareAddr,
		LinkIndex:    ns.kaguya0peer.Attrs().Index,
		State:        netlink.NUD_PERMANENT,
	}); err != nil {
		return fmt.Errorf("failed to add neigh to kaguya0peer: %v", err)
	}
	return
}

func (ns *KaguyaNetns) setupIPv6Datapath() (err error) {
	// ip -6 a a fe80::ecee:eeff:feee:eeee/128 dev kaguya0 scope link
	// fe80::ecee:eeff:feee:eeee/128 is the link-local address used for L2 NDP addressing
	if err = netlink.AddrAdd(ns.kaguya0, &netlink.Addr{
		IPNet: &net.IPNet{
			IP:   net.ParseIP("fe80::ecee:eeff:feee:eeee"),
			Mask: net.CIDRMask(128, 128),
		},
	}); err != nil {
		return fmt.Errorf("failed to add v6 addr to kaguya0: %v", err)
	}

	if err = netns.Set(ns.kaguyaNs); err != nil {
		return fmt.Errorf("failed to switch to kaguyans: %v", err)
	}
	defer netns.Set(ns.hostNs)

	// (ip net e kaguyans) ip -6 r a default via fe80::ecee:eeff:feee:eeee dev kaguya0peer
	if err = netlink.RouteAdd(&netlink.Route{
		LinkIndex: ns.kaguya0peer.Attrs().Index,
		Dst:       &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)},
		Gw:        net.ParseIP("fe80::ecee:eeff:feee:eeee"),
	}); err != nil {
		return fmt.Errorf("failed to add v6 route to kaguya0peer: %v", err)
	}
	// (ip net e kaguyans) ip n r fe80::ecee:eeff:feee:eeee dev kaguya0peer lladdr $mac_kaguya0 nud permanent
	if err = netlink.NeighSet(&netlink.Neigh{
		IP:           net.ParseIP("fe80::ecee:eeff:feee:eeee"),
		HardwareAddr: ns.kaguya0.Attrs().HardwareAddr,
		LinkIndex:    ns.kaguya0peer.Attrs().Index,
		State:        netlink.NUD_PERMANENT,
	}); err != nil {
		return fmt.Errorf("failed to add neigh to kaguya0peer: %v", err)
	}
	return
}

func DeleteNamedNetns(name string) error {
	namedPath := path.Join("/run/netns", name)
	unmountErr := unix.Unmount(namedPath, unix.MNT_DETACH|unix.MNT_FORCE)
	err := os.Remove(namedPath)
	if err != nil && unmountErr != nil && !errors.Is(err, os.ErrNotExist) {
		// The unmount errno explains why the mount point survives, e.g.
		// EINVAL for a mount the kernel locked in a user namespace.
		err = fmt.Errorf("unmount %v: %w; %w", namedPath, unmountErr, err)
	}
	return err
}

func DeleteLink(name string) error {
	link, err := netlink.LinkByName(name)
	if err == nil {
		return netlink.LinkDel(link)
	}
	return err
}
