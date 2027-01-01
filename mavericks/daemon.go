// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/ipc"
	"golang.zx2c4.com/wireguard/tun"
)

// Daemon owns one tunnel for as long as it runs.
type Daemon struct {
	net     *Network
	cfg     *Config
	log     *device.Logger
	openTun func(mtu int) (tun.Device, error)
	watch   func(context.Context) <-chan struct{} // network changes
	uapi    bool
	resolve func(ctx context.Context, host string) ([]netip.Addr, error)
}

func lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func (d *Daemon) resolveEndpoint(ctx context.Context) (netip.AddrPort, error) {
	if a, err := netip.ParseAddr(d.cfg.EndpointHost); err == nil {
		return netip.AddrPortFrom(a.Unmap(), d.cfg.EndpointPort), nil
	}
	for first := true; ; first = false {
		addrs, err := d.resolve(ctx, d.cfg.EndpointHost)
		var v6 netip.Addr
		for _, a := range addrs {
			if a = a.Unmap(); a.Is4() {
				return netip.AddrPortFrom(a, d.cfg.EndpointPort), nil
			}
			v6 = a
		}
		if v6.IsValid() {
			return netip.AddrPortFrom(v6, d.cfg.EndpointPort), nil
		}
		if first {
			d.log.Errorf("cannot look up %s yet: %v", d.cfg.EndpointHost, err)
		}
		select {
		case <-ctx.Done():
			return netip.AddrPort{}, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// Run brings the tunnel up and keeps it up until ctx ends. When it returns an
// error, the firewall is left in place on purpose, so that a failure never
// sends traffic out unprotected. Only an orderly stop removes it.
func (d *Daemon) Run(ctx context.Context) error {
	err := d.runTunnel(ctx)
	if ctx.Err() != nil {
		return d.net.Cleanup()
	}
	return err
}

func (d *Daemon) runTunnel(ctx context.Context) error {
	n := d.net
	n.removeDNS() // a crash may have left it, and it would break the lookup
	if a, err := netip.ParseAddr(d.cfg.EndpointHost); err == nil {
		n.endpoint = netip.AddrPortFrom(a.Unmap(), d.cfg.EndpointPort)
	}
	if !d.cfg.FullTunnel() && n.st.PFToken != "" { // left by a full tunnel
		if err := n.removeFirewall(); err != nil {
			return err
		}
		if err := n.saveState(); err != nil {
			return err
		}
	}
	// Block first, then connect.
	if err := n.ensureFirewall(); err != nil {
		return err
	}
	ep, err := d.resolveEndpoint(ctx)
	if err != nil {
		return err
	}
	n.endpoint = ep

	tdev, err := d.openTun(d.cfg.MTU)
	if err != nil {
		return fmt.Errorf("creating the tunnel interface: %w", err)
	}
	if n.tun, err = tdev.Name(); err != nil {
		tdev.Close()
		return err
	}
	dev := device.NewDevice(tdev, conn.NewDefaultBind(), d.log)
	defer dev.Close()
	if err := dev.IpcSet(d.cfg.UAPI(ep)); err != nil {
		return fmt.Errorf("configuring WireGuard: %w", err)
	}
	if d.uapi {
		l, err := listenUAPI(n.tun)
		if err != nil {
			return err
		}
		defer l.Close()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go dev.IpcHandle(c)
			}
		}()
	}
	if err := n.configureInterface(); err != nil {
		return err
	}
	changes := d.watch(ctx)
	if err := n.Converge(); err != nil {
		return err
	}
	if err := dev.Up(); err != nil {
		return err
	}
	key, _ := hex.DecodeString(d.cfg.PublicKey)
	peer := dev.LookupPeer(device.NoisePublicKey(key))
	if peer == nil {
		return errors.New("WireGuard did not accept the peer")
	}
	// Connect now rather than at the first packet, so status means something.
	if err := peer.SendHandshakeInitiation(false); err != nil {
		d.log.Errorf("first handshake: %v", err)
	}
	d.log.Verbosef("tunnel %s is up", n.tun)

	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	last := time.Now()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-dev.Wait():
			return errors.New("the tunnel interface went away")
		case _, ok := <-changes:
			if !ok {
				return errors.New("lost track of network changes")
			}
			time.Sleep(500 * time.Millisecond) // let a burst of changes settle
		case <-tick.C:
		}
		// The monotonic clock stops during sleep and the wall clock does not.
		now := time.Now()
		if slept := now.Round(0).Sub(last.Round(0)) - now.Sub(last); slept > 20*time.Second {
			d.log.Verbosef("woke up; reconnecting")
			peer.ExpireCurrentKeypairs()
			if err := peer.SendHandshakeInitiation(false); err != nil {
				d.log.Errorf("handshake after sleep: %v", err)
			}
		}
		last = now
		if err := n.Converge(); err != nil {
			d.log.Errorf("%v", err)
			if failures++; failures >= 4 {
				return err
			}
		} else {
			failures = 0
		}
		// Our own changes are reported too: drop what piled up meanwhile.
		select {
		case <-changes:
		default:
		}
	}
}

func listenUAPI(name string) (net.Listener, error) {
	f, err := ipc.UAPIOpen(name)
	if err != nil {
		return nil, err
	}
	return ipc.UAPIListen(name, f)
}
