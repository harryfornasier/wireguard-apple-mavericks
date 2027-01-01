// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net"

	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/tun"
)

func openTun(mtu int) (tun.Device, error) { return tun.CreateTUN("utun", mtu) }

// watchNetwork reports routing and address changes, coalesced.
func watchNetwork(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{}, 1)
	fd, err := unix.Socket(unix.AF_ROUTE, unix.SOCK_RAW, unix.AF_UNSPEC)
	if err != nil {
		close(ch)
		return ch
	}
	unix.CloseOnExec(fd)
	go func() {
		defer unix.Close(fd)
		defer close(ch)
		buf := make([]byte, 4096)
		for ctx.Err() == nil {
			n, err := unix.Read(fd, buf)
			if err == unix.EINTR || err == unix.ENOBUFS {
				continue
			}
			if err != nil {
				return
			}
			if n < 4 {
				continue
			}
			switch buf[3] { // rtm_type
			case unix.RTM_ADD, unix.RTM_DELETE, unix.RTM_CHANGE, unix.RTM_NEWADDR, unix.RTM_DELADDR, unix.RTM_IFINFO:
				select {
				case ch <- struct{}{}:
				default:
				}
			}
		}
	}()
	return ch
}

// peerUID asks the kernel who is at the other end.
func peerUID(c *net.UnixConn) (uid uint32, err error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, err
	}
	e := raw.Control(func(fd uintptr) {
		var cred *unix.Xucred
		if cred, err = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED); err == nil {
			uid = cred.Uid
		}
	})
	if e != nil {
		err = e
	}
	return uid, err
}
